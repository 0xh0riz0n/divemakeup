package grounding

import (
	"context"
	"errors"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

type spyVLM struct {
	calls int
	pt    domain.Point
	conf  float64
	err   error
}

func (s *spyVLM) Resolve(_ context.Context, _ string, _ []byte) (domain.Point, float64, error) {
	s.calls++
	return s.pt, s.conf, s.err
}

func TestResolveTargetHybridAndAXOnlyFailClosed(t *testing.T) {
	disp := domain.Rect{X: 100, Y: 50, Width: 2000, Height: 1000}
	els := []Element{
		{ID: "btn-save", Role: "Button", Name: "Save", Bounds: domain.Rect{X: 300, Y: 250, Width: 200, Height: 100}, Enabled: true},
		{ID: "btn-dup1", Role: "Button", Name: "OK", Bounds: domain.Rect{X: 500, Y: 250, Width: 80, Height: 40}, Enabled: true},
		{ID: "btn-dup2", Role: "Button", Name: "OK", Bounds: domain.Rect{X: 700, Y: 250, Width: 80, Height: 40}, Enabled: true},
		{ID: "pwd", Role: "SecureTextField", Name: "Password", Bounds: domain.Rect{X: 900, Y: 250, Width: 200, Height: 40}, Enabled: true, Sensitive: true},
	}

	vlm := &spyVLM{pt: domain.Point{X: 50, Y: 60}, conf: 0.91}

	// 1. Unique AX exact match snaps cleanly without invoking VLM or uploading image.
	res, err := ResolveTarget(context.Background(), vlm, ResolveRequest{
		Mode:          ModeHybrid,
		Target:        `@"Save"`,
		Elements:      els,
		FrameJPEG:     []byte{0xff, 0xd8, 0xff},
		DisplayBounds: disp,
		FrameWidth:    1000,
		FrameHeight:   500,
	})
	if err != nil {
		t.Fatalf("unique AX resolve failed: %v", err)
	}
	if res.Source != "ax_exact" || res.UploadedImage || vlm.calls != 0 {
		t.Fatalf("expected local ax_exact with 0 VLM calls, got %+v calls=%d", res, vlm.calls)
	}
	// Expected projected rect: X=(300-100)*0.5=100, W=100 -> center X=150; Y=(250-50)*0.5=100, H=50 -> center Y=125.
	if res.Point.X != 150 || res.Point.Y != 125 {
		t.Fatalf("unexpected projected center: %+v", res.Point)
	}

	// 2. ax_only mode MUST fail closed on missing or ambiguous targets with ZERO image uploads!
	_, err = ResolveTarget(context.Background(), vlm, ResolveRequest{
		Mode:          ModeAXOnly,
		Target:        "Nonexistent",
		Elements:      els,
		FrameJPEG:     []byte{0xff, 0xd8, 0xff},
		DisplayBounds: disp,
		FrameWidth:    1000,
		FrameHeight:   500,
	})
	if !errors.Is(err, ErrAXTargetNotFound) || vlm.calls != 0 {
		t.Fatalf("ax_only must fail closed with ErrAXTargetNotFound and 0 VLM calls, got err=%v calls=%d", err, vlm.calls)
	}

	_, err = ResolveTarget(context.Background(), vlm, ResolveRequest{
		Mode:          ModeAXOnly,
		Target:        "OK",
		Elements:      els,
		FrameJPEG:     []byte{0xff, 0xd8, 0xff},
		DisplayBounds: disp,
		FrameWidth:    1000,
		FrameHeight:   500,
	})
	if !errors.Is(err, ErrAXTargetAmbiguous) || vlm.calls != 0 {
		t.Fatalf("ax_only ambiguous target must fail closed with 0 VLM calls, got err=%v calls=%d", err, vlm.calls)
	}

	// 3. Hybrid falls back to L2 VLM on ambiguous name.
	res, err = ResolveTarget(context.Background(), vlm, ResolveRequest{
		Mode:          ModeHybrid,
		Target:        "OK",
		Elements:      els,
		FrameJPEG:     []byte{0xff, 0xd8, 0xff},
		DisplayBounds: disp,
		FrameWidth:    1000,
		FrameHeight:   500,
	})
	if err != nil || res.Source != "vlm" || !res.UploadedImage || vlm.calls != 1 {
		t.Fatalf("expected hybrid VLM fallback, got res=%+v err=%v calls=%d", res, err, vlm.calls)
	}

	// 4. HitTest refuses coordinates landing inside a sensitive/password element.
	vlmPwd := &spyVLM{pt: domain.Point{X: 450, Y: 110}, conf: 0.99} // inside projected pwd (400..500, 100..120)
	_, err = ResolveTarget(context.Background(), vlmPwd, ResolveRequest{
		Mode:          ModeVLMOnly,
		Target:        "Login",
		Elements:      els,
		FrameJPEG:     []byte{0xff, 0xd8, 0xff},
		DisplayBounds: disp,
		FrameWidth:    1000,
		FrameHeight:   500,
	})
	if !errors.Is(err, ErrHitTestSensitiveTarget) {
		t.Fatalf("expected ErrHitTestSensitiveTarget, got %v", err)
	}

	// 5. Unknown grounding mode MUST fail closed.
	_, err = ResolveTarget(context.Background(), vlm, ResolveRequest{
		Mode:      "bogus_mode",
		Target:    "Save",
		Elements:  els,
		FrameJPEG: []byte{0xff, 0xd8, 0xff},
	})
	if !errors.Is(err, ErrInvalidGroundingMode) {
		t.Fatalf("expected ErrInvalidGroundingMode, got %v", err)
	}
}

func TestRenderSoMOverlayDenseAndTinyCanvas(t *testing.T) {
	// Dense 16 overlapping controls on 400x300 canvas should separate cleanly without overlap.
	base := image.NewRGBA(image.Rect(0, 0, 400, 300))
	els := make([]Element, 0, 16)
	for i := 0; i < 16; i++ {
		els = append(els, Element{
			ID:      "dense",
			Name:    "Item",
			Bounds:  domain.Rect{X: 160, Y: 120, Width: 30, Height: 20},
			Enabled: true,
		})
	}
	_, badges := RenderSoMOverlay(base, els, 48)
	if len(badges) != 16 {
		t.Fatalf("expected 16 badges, got %d", len(badges))
	}
	for i := 0; i < len(badges); i++ {
		for j := i + 1; j < len(badges); j++ {
			if badges[i].BadgeRect.Overlaps(badges[j].BadgeRect) {
				t.Fatalf("dense badges %d and %d overlapped: %v vs %v", i, j, badges[i].BadgeRect, badges[j].BadgeRect)
			}
		}
	}

	// Tiny canvas smaller than badge must clamp strictly inside canvas bounds without panic.
	tiny := image.NewRGBA(image.Rect(0, 0, 8, 8))
	_, tinyBadges := RenderSoMOverlay(tiny, els[:1], 48)
	if len(tinyBadges) != 1 || !tinyBadges[0].BadgeRect.In(tiny.Bounds()) {
		t.Fatalf("expected badge strictly clamped within tiny canvas, got %+v", tinyBadges)
	}
}

func TestRenderSoMOverlayPureGoAntiOverlap(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 240, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 240; x++ {
			base.SetRGBA(x, y, color.RGBA{R: 245, G: 245, B: 245, A: 255})
		}
	}
	els := []Element{
		{ID: "1", Name: "A", Bounds: domain.Rect{X: 20, Y: 20, Width: 50, Height: 30}, Enabled: true},
		{ID: "2", Name: "B", Bounds: domain.Rect{X: 22, Y: 22, Width: 50, Height: 30}, Enabled: true},
		{ID: "3", Name: "Pwd", Bounds: domain.Rect{X: 100, Y: 20, Width: 50, Height: 30}, Enabled: true, Sensitive: true},
	}
	out, badges := RenderSoMOverlay(base, els, 48)
	if out == nil || len(badges) != 2 {
		t.Fatalf("expected 2 non-sensitive SoM badges, got %d", len(badges))
	}
	if badges[0].BadgeRect.Overlaps(badges[1].BadgeRect) {
		t.Fatalf("expected anti-overlap nudging, rects overlapped: %v vs %v", badges[0].BadgeRect, badges[1].BadgeRect)
	}
}

func TestNumberedNavSessionZeroCostAndTTL(t *testing.T) {
	sess := NewNumberedNavSession(20*time.Second, 48)
	t0 := time.Now()
	badges := sess.Activate([]Element{
		{ID: "a", Name: "Open", Bounds: domain.Rect{X: 10, Y: 10, Width: 40, Height: 20}, Enabled: true},
		{ID: "b", Name: "Save", Bounds: domain.Rect{X: 60, Y: 10, Width: 40, Height: 20}, Enabled: true},
		{ID: "c", Name: "Export", Bounds: domain.Rect{X: 110, Y: 10, Width: 40, Height: 20}, Enabled: true},
	}, t0)
	if len(badges) != 3 {
		t.Fatalf("expected 3 badges, got %d", len(badges))
	}

	cases := []struct {
		cmd  string
		want string
	}{
		{"click 1", "Open"},
		{"点2", "Save"},
		{"点击编号三", "Export"},
		{"select #2", "Save"},
	}
	for _, tc := range cases {
		el, matched, err := sess.ResolveCommand(tc.cmd, t0.Add(5*time.Second))
		if err != nil || !matched || el.Name != tc.want {
			t.Fatalf("cmd=%q got el=%+v matched=%v err=%v want=%s", tc.cmd, el, matched, err, tc.want)
		}
	}

	// Non-number utterance passes through unmatched.
	if _, matched, err := sess.ResolveCommand("explain this chart", t0.Add(5*time.Second)); matched || err != nil {
		t.Fatalf("expected normal sentence unmatched, got matched=%v err=%v", matched, err)
	}

	// Expired after >20s TTL.
	if _, matched, err := sess.ResolveCommand("click 1", t0.Add(21*time.Second)); !matched || !errors.Is(err, ErrNumberNavExpired) {
		t.Fatalf("expected ErrNumberNavExpired after 21s, got matched=%v err=%v", matched, err)
	}
}

func TestResolveDeicticReferenceAndSensitiveRedaction(t *testing.T) {
	els := []Element{
		{ID: "btn", Role: "Button", Name: "Submit", Bounds: domain.Rect{X: 100, Y: 100, Width: 100, Height: 40}, Enabled: true},
		{ID: "pwd", Role: "SecureTextField", Name: "Secret", Bounds: domain.Rect{X: 300, Y: 100, Width: 120, Height: 40}, Enabled: true, Sensitive: true},
	}

	r1 := ResolveDeicticReference("帮我看看这个按钮是什么意思", domain.Point{X: 150, Y: 120}, els)
	if !r1.HasDeictic || !r1.Resolved || r1.Element == nil || r1.Element.Name != "Submit" || !strings.Contains(r1.EnrichedPrompt, `Button "Submit"`) {
		t.Fatalf("unexpected ZH deictic resolution: %+v", r1)
	}

	r2 := ResolveDeicticReference("What is this?", domain.Point{X: 350, Y: 120}, els)
	if !r2.HasDeictic || r2.Resolved || !r2.RedactedSensitive || strings.Contains(r2.EnrichedPrompt, "Secret") {
		t.Fatalf("sensitive element under cursor MUST be redacted, got %+v", r2)
	}
}
