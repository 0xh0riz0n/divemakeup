package privacy

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

func makeMagentaDesktopImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	// Paint a large normal magenta (#FF00FF) graphic block (e.g. Figma design artwork) on screen.
	for y := 40; y < 120; y++ {
		for x := 40; x < 160; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 0xFF, G: 0x00, B: 0xFF, A: 0xFF})
		}
	}
	return img
}

func TestProductionOSExclusionOnlyHealthLifecycleAndNoMagentaFalsePositive(t *testing.T) {
	disp := domain.DisplayInfo{
		ID:             "disp-main",
		IsPrimary:      true,
		PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 640, Height: 360},
		LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 640, Height: 360},
		ScaleFactor:    1.0,
	}
	req := ports.CaptureRequest{
		SessionID:            "sess-prod-excl",
		Epoch:                1,
		ShareMode:            domain.SharePinnedDisplay,
		AuthorizedDisplayIDs: []string{"disp-main"},
	}
	win := domain.WindowIdentity{WindowID: "w1", PID: 99, AppID: "com.example.figma", Title: "Brand Poster"}

	// 1. Production mode (MarkerScanOSExclusionOnly): normal magenta artwork MUST NOT trigger false SafetyStop
	// when OS exact-WindowID exclusion reports ExclusionConfigured -> ExclusionHealthMachine reaches HealthHealthy!
	prodPol := DefaultPolicy()
	prodPol.MarkerScanMode = MarkerScanOSExclusionOnly

	health := NewExclusionHealthMachine(time.Now)
	if health.CanUpload() {
		t.Fatal("fresh ExclusionHealthMachine must fail closed before verification")
	}
	probeGen, ok := health.BeginVerifying()
	if !ok {
		t.Fatal("BeginVerifying failed")
	}

	snap, scan, err := prodPol.FilterAndCompose(req, 1, 1, win, nil, []RawDisplayFrame{
		{
			Display:         disp,
			Image:           makeMagentaDesktopImage(640, 360),
			IsActiveDisplay: true,
			Exclusion:       ExclusionConfigured,
		},
	}, time.Now())
	if err != nil {
		t.Fatalf("MarkerScanOSExclusionOnly falsely rejected normal magenta artwork: %v", err)
	}
	if len(snap.EncodedJPEG) == 0 || scan.Polluted {
		t.Fatalf("expected clean encoded JPEG and Polluted=false, got jpeg=%d scan=%+v", len(snap.EncodedJPEG), scan)
	}
	if st := health.RecordObservation(probeGen, 1, ExclusionConfigured, scan, err); st != HealthHealthy || !health.CanUpload() {
		t.Fatalf("expected HealthHealthy & CanUpload=true, got state=%s canUpload=%v", st, health.CanUpload())
	}

	// 2. Partial own-window exclusion fallback still masks OwnWindowRegions & enters HealthDegraded.
	probeGen2, _ := health.BeginVerifying()
	_, scan2, err2 := prodPol.FilterAndCompose(req, 1, 1, win, nil, []RawDisplayFrame{
		{
			Display:          disp,
			Image:            makeMagentaDesktopImage(640, 360),
			IsActiveDisplay:  true,
			OwnWindowRegions: []image.Rectangle{image.Rect(0, 0, 120, 40)},
			Exclusion:        ExclusionFallbackMasked,
		},
	}, time.Now())
	if err2 != nil {
		t.Fatalf("ExclusionFallbackMasked should succeed with masking, got %v", err2)
	}
	if st := health.RecordObservation(probeGen2, 1, ExclusionFallbackMasked, scan2, err2); st != HealthDegraded || !health.RequiresWarning() {
		t.Fatalf("expected HealthDegraded with warning, got %s", st)
	}

	// 3. Fullscreen ExclusionFailed STILL fails closed immediately -> ErrExclusionFailed + sticky HealthBlocked!
	_, scan3, err3 := prodPol.FilterAndCompose(req, 1, 1, win, nil, []RawDisplayFrame{
		{
			Display:         disp,
			Image:           makeMagentaDesktopImage(640, 360),
			IsActiveDisplay: true,
			Exclusion:       ExclusionFailed,
		},
	}, time.Now())
	if err3 != ErrExclusionFailed {
		t.Fatalf("expected ErrExclusionFailed, got %v", err3)
	}
	if st := health.RecordObservation(probeGen2, 1, ExclusionFailed, scan3, err3); st != HealthBlocked || health.CanUpload() {
		t.Fatalf("expected sticky HealthBlocked & CanUpload=false, got %s", st)
	}

	// 4. MarkerScanDefault (--self-pollution-marker=true / M0 probe) STILL catches #FF00FF leakage!
	probePol := DefaultPolicy()
	if _, probeScan, probeErr := probePol.FilterAndCompose(req, 1, 1, win, nil, []RawDisplayFrame{
		{
			Display:         disp,
			Image:           makeMagentaDesktopImage(640, 360),
			IsActiveDisplay: true,
			Exclusion:       ExclusionConfigured,
		},
	}, time.Now()); probeErr != ErrSelfPollutedCapture || !probeScan.Polluted {
		t.Fatalf("MarkerScanDefault failed to detect #FF00FF marker: scan=%+v err=%v", probeScan, probeErr)
	}
}
