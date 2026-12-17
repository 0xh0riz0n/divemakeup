package privacy

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

func solidImage(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func drawBox(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	clipped := r.Intersect(img.Bounds())
	for y := clipped.Min.Y; y < clipped.Max.Y; y++ {
		for x := clipped.Min.X; x < clipped.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func TestDetectSelfPollutionConnectedComponentRejectsScatteredNoise(t *testing.T) {
	cfg := DefaultSelfPollutionConfig()

	// 12-pixel strip PLUS 60 disconnected magenta pixels scattered across the screen
	// MUST NOT trigger pollution because no single connected cluster reaches MinClusterPixels (64).
	scattered := solidImage(320, 180, color.RGBA{R: 30, G: 40, B: 60, A: 255})
	drawBox(scattered, image.Rect(10, 10, 22, 11), color.RGBA{R: 255, G: 0, B: 255, A: 255}) // 12px strip
	for i := 0; i < 60; i++ {
		x := (i * 11) % 300
		y := 30 + (i/20)*20
		scattered.SetRGBA(x, y, color.RGBA{R: 255, G: 0, B: 255, A: 255})
	}
	resScat := DetectSelfPollutionMarker(scattered, cfg)
	if resScat.Polluted {
		t.Fatalf("disconnected scattered pixels must not falsely trigger connected cluster pollution: %+v", resScat)
	}

	// Semi-transparent NRGBA alpha=0 pixels MUST be ignored.
	transparent := image.NewNRGBA(image.Rect(10, 20, 110, 120))
	for y := 20; y < 120; y++ {
		for x := 10; x < 110; x++ {
			transparent.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 255, A: 0})
		}
	}
	if res := DetectSelfPollutionMarker(transparent, cfg); res.Polluted {
		t.Fatalf("transparent magenta pixels must not trigger pollution: %+v", res)
	}

	// True contiguous 24x12 overlay badge with non-zero image origin MUST trigger and report exact bounds.
	shifted := image.NewRGBA(image.Rect(50, 40, 370, 220))
	drawBox(shifted, image.Rect(66, 56, 90, 68), color.RGBA{R: 252, G: 4, B: 250, A: 255})
	resPoll := DetectSelfPollutionMarker(shifted, cfg)
	if !resPoll.Polluted || resPoll.MatchedPixels != 24*12 || resPoll.LongestRun != 24 {
		t.Fatalf("expected exact connected cluster detection, got %+v", resPoll)
	}
	wantBounds := image.Rect(66, 56, 90, 68)
	if resPoll.FirstHitBounds != wantBounds {
		t.Fatalf("FirstHitBounds = %v, want %v", resPoll.FirstHitBounds, wantBounds)
	}
}

func TestPrivacyPipelineAuthorizationSingleWindowModalSensitiveAndPartialOverrides(t *testing.T) {
	// Partial Policy specifying ONLY JPEGQuality MUST NOT disable default sensitive keywords or self-pollution!
	pol := Policy{JPEGQuality: 75}

	primaryImg := solidImage(800, 600, color.RGBA{R: 40, G: 80, B: 120, A: 255})
	secondaryImg := solidImage(800, 600, color.RGBA{R: 240, G: 10, B: 10, A: 255})

	baseRaw := func() []RawDisplayFrame {
		return []RawDisplayFrame{
			{
				Display: domain.DisplayInfo{
					ID:             "disp-primary",
					Name:           "Built-in",
					PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
					LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
					ScaleFactor:    1.0,
					IsPrimary:      true,
				},
				Image:           primaryImg,
				IsActiveDisplay: true,
				Exclusion:       ExclusionConfigured,
			},
			{
				Display: domain.DisplayInfo{
					ID:             "disp-secondary",
					Name:           "External",
					PhysicalBounds: domain.Rect{X: 800, Y: 0, Width: 800, Height: 600},
					LogicalBounds:  domain.Rect{X: 800, Y: 0, Width: 800, Height: 600},
					ScaleFactor:    1.0,
					IsPrimary:      false,
				},
				Image:           secondaryImg,
				IsActiveDisplay: false,
				Exclusion:       ExclusionConfigured,
			},
		}
	}

	normalWin := domain.WindowIdentity{
		WindowID:             "win-notes",
		PID:                  100,
		ProcessStartUnixNano: 1000,
		AppID:                "com.example.notes",
		Title:                "Meeting Notes",
		Bounds:               domain.Rect{X: 100, Y: 100, Width: 400, Height: 300},
		Integrity:            domain.IntegrityMedium,
	}

	// 0. Zero-value ShareMode (ShareDisabled) MUST fail closed immediately.
	if _, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID: "sess-1",
		Epoch:     1,
	}, 1, 1, normalWin, nil, baseRaw(), time.Now()); !errors.Is(err, ErrShareDisabled) {
		t.Fatalf("expected ErrShareDisabled on zero ShareMode, got %v", err)
	}

	// 1. Strict SingleWindowID MUST fail closed until native window capture is implemented.
	if _, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID:      "sess-1",
		Epoch:          1,
		ShareMode:      domain.ShareSingleWindow,
		SingleWindowID: "win-notes",
	}, 1, 1, normalWin, nil, baseRaw(), time.Now()); !errors.Is(err, ErrSingleWindowUnsupported) {
		t.Fatalf("expected ErrSingleWindowUnsupported, got %v", err)
	}

	// 2. ShareFollowActive with AuthorizedDisplayIDs=[]string{"disp-secondary"} MUST fail closed
	// rather than silently substituting secondary when active window is on disp-primary.
	if _, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID:            "sess-1",
		Epoch:                1,
		ShareMode:            domain.ShareFollowActive,
		AuthorizedDisplayIDs: []string{"disp-secondary"},
		IncludeSecondaryTile: false,
	}, 1, 1, normalWin, nil, baseRaw(), time.Now()); !errors.Is(err, ErrNoAuthorizedDisplay) {
		t.Fatalf("expected ErrNoAuthorizedDisplay when active display not authorized, got %v", err)
	}

	// 2b. SharePinnedDisplay with AuthorizedDisplayIDs=[]string{"disp-secondary"} MUST capture ONLY
	// disp-secondary even while active window is on disp-primary, MUST omit unshared disp-primary's
	// active window/modal metadata from the outbound snapshot, and empty pinned slice fails closed.
	unsharedModal := &domain.WindowIdentity{
		WindowID: "win-modal-unshared",
		AppID:    "com.example.notes",
		Title:    "Private Notes Export Dialog",
		IsModal:  true,
	}
	pinnedSnap, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID:            "sess-1",
		Epoch:                1,
		ShareMode:            domain.SharePinnedDisplay,
		AuthorizedDisplayIDs: []string{"disp-secondary"},
	}, 1, 1, normalWin, unsharedModal, baseRaw(), time.Now())
	if err != nil {
		t.Fatalf("SharePinnedDisplay failed: %v", err)
	}
	if len(pinnedSnap.Layout.Tiles) != 1 || pinnedSnap.Layout.Tiles[0].DisplayID != "disp-secondary" {
		t.Fatalf("expected pinned disp-secondary only, got %+v", pinnedSnap.Layout.Tiles)
	}
	if pinnedSnap.ActiveWindow.WindowID != "off-display" || pinnedSnap.ActiveWindow.Title != "" ||
		pinnedSnap.ActiveWindow.AppID != "" || pinnedSnap.TopModalWindow != nil {
		t.Fatalf("pinned snapshot leaked unshared display metadata: winID=%q hasTitle=%v hasApp=%v hasModal=%v",
			pinnedSnap.ActiveWindow.WindowID, pinnedSnap.ActiveWindow.Title != "",
			pinnedSnap.ActiveWindow.AppID != "", pinnedSnap.TopModalWindow != nil)
	}
	if _, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID:            "sess-1",
		Epoch:                1,
		ShareMode:            domain.SharePinnedDisplay,
		AuthorizedDisplayIDs: []string{},
	}, 1, 1, normalWin, nil, baseRaw(), time.Now()); !errors.Is(err, ErrNoAuthorizedDisplay) {
		t.Fatalf("expected ErrNoAuthorizedDisplay on empty SharePinnedDisplay, got %v", err)
	}

	// 3. Explicit empty or blank AuthorizedDisplayIDs ([]string{} / []string{""}) under ShareFollowActive MUST fail closed.
	if _, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID:            "sess-1",
		Epoch:                1,
		ShareMode:            domain.ShareFollowActive,
		AuthorizedDisplayIDs: []string{},
	}, 1, 1, normalWin, nil, baseRaw(), time.Now()); !errors.Is(err, ErrNoAuthorizedDisplay) {
		t.Fatalf("expected ErrNoAuthorizedDisplay on explicit empty []string{}, got %v", err)
	}
	if _, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID:            "sess-1",
		Epoch:                1,
		ShareMode:            domain.ShareFollowActive,
		AuthorizedDisplayIDs: []string{""},
	}, 1, 1, normalWin, nil, baseRaw(), time.Now()); !errors.Is(err, ErrNoAuthorizedDisplay) {
		t.Fatalf("expected ErrNoAuthorizedDisplay on []string{\"\"}, got %v", err)
	}

	// 4. Sensitive TopModalWindow over a normal foreground window MUST block capture.
	sensModal := &domain.WindowIdentity{
		WindowID: "win-modal-pw",
		AppID:    "SecurityAgent",
		Title:    "Enter Keychain Password",
		IsModal:  true,
	}
	if _, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID: "sess-1",
		Epoch:     1,
		ShareMode: domain.ShareFollowActive,
	}, 1, 1, normalWin, sensModal, baseRaw(), time.Now()); !errors.Is(err, ErrCaptureBlockedSensitive) {
		t.Fatalf("expected ErrCaptureBlockedSensitive on sensitive modal, got %v", err)
	}

	// 5. Partial Policy{JPEGQuality:75} MUST STILL detect self-pollution and mask own/sensitive regions.
	pollRaw := baseRaw()
	pollImg := solidImage(800, 600, color.RGBA{R: 40, G: 80, B: 120, A: 255})
	drawBox(pollImg, image.Rect(10, 10, 120, 30), color.RGBA{R: 255, G: 0, B: 255, A: 255})
	pollRaw[0].Image = pollImg
	if _, _, err := pol.FilterAndCompose(ports.CaptureRequest{SessionID: "sess-1", Epoch: 1, ShareMode: domain.ShareFollowActive}, 1, 1, normalWin, nil, pollRaw, time.Now()); !errors.Is(err, ErrSelfPollutedCapture) {
		t.Fatalf("partial Policy must still catch self-pollution, got %v", err)
	}

	// 6. Background sensitive window region MUST be masked out in final JPEG, and two images differing
	// ONLY inside SensitiveRegions MUST produce byte-identical EncodedJPEG output (no pixel leakage).
	makeMaskedRaw := func(secretFill color.RGBA) []RawDisplayFrame {
		r := baseRaw()
		bg := solidImage(400, 300, color.RGBA{R: 240, G: 240, B: 240, A: 255})
		drawBox(bg, image.Rect(10, 10, 110, 110), secretFill)
		r[0].Image = bg
		r[0].Display.PhysicalBounds = domain.Rect{X: 0, Y: 0, Width: 400, Height: 300}
		r[0].Display.LogicalBounds = domain.Rect{X: 0, Y: 0, Width: 400, Height: 300}
		r[0].SensitiveRegions = []image.Rectangle{image.Rect(0, 0, 120, 120)}
		return r
	}
	fixedNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	snapMaskedA, _, err := pol.FilterAndCompose(ports.CaptureRequest{SessionID: "sess-1", Epoch: 1, ShareMode: domain.ShareFollowActive}, 1, 1, normalWin, nil, makeMaskedRaw(color.RGBA{R: 255, G: 255, B: 255, A: 255}), fixedNow)
	if err != nil {
		t.Fatalf("FilterAndCompose masked A: %v", err)
	}
	snapMaskedB, _, err := pol.FilterAndCompose(ports.CaptureRequest{SessionID: "sess-1", Epoch: 1, ShareMode: domain.ShareFollowActive}, 1, 1, normalWin, nil, makeMaskedRaw(color.RGBA{R: 15, G: 220, B: 45, A: 255}), fixedNow)
	if err != nil {
		t.Fatalf("FilterAndCompose masked B: %v", err)
	}
	if !bytes.Equal(snapMaskedA.EncodedJPEG, snapMaskedB.EncodedJPEG) {
		t.Fatal("images differing ONLY inside masked SensitiveRegions MUST produce byte-identical EncodedJPEG")
	}
	decoded, err := jpeg.Decode(bytes.NewReader(snapMaskedA.EncodedJPEG))
	if err != nil {
		t.Fatalf("decode JPEG: %v", err)
	}
	r, _, _, _ := decoded.At(40, 40).RGBA()
	if r>>8 > 40 {
		t.Fatalf("expected sensitive region masked dark, got R=%d", r>>8)
	}
}

func TestMaxLongEdgeStrictCeilingAndScopedTargetDigest(t *testing.T) {
	pol := DefaultPolicy()
	win := domain.WindowIdentity{
		WindowID:             "win-1",
		PID:                  100,
		ProcessStartUnixNano: 1000,
		Bounds:               domain.Rect{X: 1400, Y: 800, Width: 300, Height: 200},
		Integrity:            domain.IntegrityMedium,
	}

	// Two 1920x1080 displays with MaxLongEdgePx=1920 MUST yield final width <= 1920 (never 1922!).
	img1 := solidImage(1920, 1080, color.RGBA{R: 20, G: 30, B: 40, A: 255})
	img2 := solidImage(1920, 1080, color.RGBA{R: 30, G: 40, B: 50, A: 255})
	raw := []RawDisplayFrame{
		{
			Display: domain.DisplayInfo{
				ID:             "d1",
				PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:    1.0,
				IsPrimary:      true,
			},
			Image:           img1,
			IsActiveDisplay: true,
			Exclusion:       ExclusionVerified,
		},
		{
			Display: domain.DisplayInfo{
				ID:             "d2",
				PhysicalBounds: domain.Rect{X: 1920, Y: 0, Width: 1920, Height: 1080},
				LogicalBounds:  domain.Rect{X: 1920, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:    1.0,
			},
			Image:           img2,
			IsActiveDisplay: false,
			Exclusion:       ExclusionVerified,
		},
	}

	snap, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID:            "s1",
		Epoch:                1,
		ShareMode:            domain.ShareExplicitDisplays,
		AuthorizedDisplayIDs: []string{"d1", "d2"},
		IncludeSecondaryTile: true,
		MaxLongEdgePx:        1920,
	}, 1, 1, win, nil, raw, time.Now())
	if err != nil {
		t.Fatalf("FilterAndCompose 2x1920: %v", err)
	}
	if snap.Layout.EncodedSize.Width > 1920 || snap.Layout.EncodedSize.Height > 1920 {
		t.Fatalf("encoded size exceeded MaxLongEdgePx=1920: %+v", snap.Layout.EncodedSize)
	}
	decImg, err := jpeg.Decode(bytes.NewReader(snap.EncodedJPEG))
	if err != nil {
		t.Fatalf("jpeg decode: %v", err)
	}
	if decImg.Bounds().Dx() > 1920 || decImg.Bounds().Dy() > 1920 {
		t.Fatalf("actual JPEG dimensions %v exceeded 1920", decImg.Bounds())
	}

	// Target digest reflects actual active window position (1550, 900) rather than display center (960, 540).
	dBefore := snap.TargetRegionDigest
	if dBefore == "" {
		t.Fatal("expected non-empty target region digest for active window inside display")
	}
	drawBox(img1, image.Rect(1540, 890, 1570, 920), color.RGBA{R: 250, G: 200, B: 10, A: 255})
	snapAfter, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID:            "s1",
		Epoch:                1,
		ShareMode:            domain.ShareExplicitDisplays,
		AuthorizedDisplayIDs: []string{"d1", "d2"},
		IncludeSecondaryTile: true,
		MaxLongEdgePx:        1920,
	}, 1, 1, win, nil, raw, time.Now())
	if err != nil {
		t.Fatalf("FilterAndCompose after edit: %v", err)
	}
	if snapAfter.TargetRegionDigest == dBefore {
		t.Fatal("modifying non-center active window region MUST change TargetRegionDigest")
	}

	// Reject NaN/Inf/out-of-bounds target coordinates and prevent flat-color position collisions.
	if got := ComputeTargetRegionDigest(img2, domain.Point{X: math.NaN(), Y: 10}, 16); got != "" {
		t.Fatalf("expected empty digest for NaN coord, got %q", got)
	}
	if got := ComputeTargetRegionDigest(img2, domain.Point{X: 5000, Y: 10}, 16); got != "" {
		t.Fatalf("expected empty digest for out-of-bounds coord, got %q", got)
	}
	flat := solidImage(200, 200, color.RGBA{R: 100, G: 100, B: 100, A: 255})
	da := ComputeScopedTargetDigest(flat, "d1", win, 1, domain.Point{X: 40, Y: 40}, 12)
	db := ComputeScopedTargetDigest(flat, "d1", win, 1, domain.Point{X: 120, Y: 120}, 12)
	if da == "" || db == "" || da == db {
		t.Fatalf("identical flat color at different coordinates must produce distinct scoped digests: %q vs %q", da, db)
	}

	// Explicit WindowBoundsInPhysical=true disambiguates Windows high-DPI physical bounds (200% scale):
	// active window physical center (1200, 600) lies outside logical [0,800)x[0,450) but inside physical [0,1600)x[0,900).
	hiDPIImg := solidImage(1600, 900, color.RGBA{R: 50, G: 60, B: 70, A: 255})
	hiDPIWin := domain.WindowIdentity{
		WindowID:             "win-hi",
		PID:                  200,
		ProcessStartUnixNano: 2000,
		Bounds:               domain.Rect{X: 1100, Y: 550, Width: 200, Height: 100}, // center physical (1200, 600)
		Integrity:            domain.IntegrityMedium,
	}
	hiDPIRaw := []RawDisplayFrame{
		{
			Display: domain.DisplayInfo{
				ID:             "win-200",
				PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1600, Height: 900},
				LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 800, Height: 450},
				ScaleFactor:    2.0,
				IsPrimary:      true,
			},
			Image:                  hiDPIImg,
			IsActiveDisplay:        true,
			Exclusion:              ExclusionVerified,
			WindowBoundsInPhysical: true,
		},
	}
	hiSnapBefore, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID: "s-hidpi",
		Epoch:     1,
		ShareMode: domain.ShareFollowActive,
	}, 1, 1, hiDPIWin, nil, hiDPIRaw, time.Now())
	if err != nil {
		t.Fatalf("FilterAndCompose hiDPI before: %v", err)
	}
	drawBox(hiDPIImg, image.Rect(1190, 590, 1210, 610), color.RGBA{R: 250, G: 180, B: 20, A: 255})
	hiSnapAfter, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID: "s-hidpi",
		Epoch:     1,
		ShareMode: domain.ShareFollowActive,
	}, 1, 1, hiDPIWin, nil, hiDPIRaw, time.Now())
	if err != nil {
		t.Fatalf("FilterAndCompose hiDPI after: %v", err)
	}
	if hiSnapBefore.TargetRegionDigest == "" || hiSnapAfter.TargetRegionDigest == hiSnapBefore.TargetRegionDigest {
		t.Fatal("WindowBoundsInPhysical=true must sample physical center (1200,600) rather than logical fallback")
	}
}
