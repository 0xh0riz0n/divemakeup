package domain

import (
	"math"
	"testing"
)

func almostEqual(a, b, eps float64) bool {
	return math.Abs(a-b) <= eps
}

func TestRotationGroundTruthAllFourOrientations(t *testing.T) {
	// Independent mathematical ground truth (Codex P1-12):
	// Unrotated panel 1200x800, CropRect (100, 40, 400, 200), model normalized (0.25, 0.75).
	cases := []struct {
		rot           int
		dispW, dispH  float64
		wantPanel     Point
		wantDispLocal Point
	}{
		{rot: 0, dispW: 1200, dispH: 800, wantPanel: Point{200, 190}, wantDispLocal: Point{200, 190}},
		{rot: 90, dispW: 800, dispH: 1200, wantPanel: Point{400, 190}, wantDispLocal: Point{610, 400}},
		{rot: 180, dispW: 1200, dispH: 800, wantPanel: Point{400, 90}, wantDispLocal: Point{800, 710}},
		{rot: 270, dispW: 800, dispH: 1200, wantPanel: Point{200, 90}, wantDispLocal: Point{90, 1000}},
	}

	for _, tc := range cases {
		layout := CompositionLayout{
			TopologyRevision: 1,
			EncodedSize:      Size{Width: 1000, Height: 1000},
			Tiles: []DisplayTransform{
				{
					DisplayID:          "rot-test",
					Authorized:         true,
					TileRect:           Rect{X: 100, Y: 200, Width: 400, Height: 200},
					UnrotatedPanelSize: Size{Width: 1200, Height: 800},
					CropRect:           Rect{X: 100, Y: 40, Width: 400, Height: 200},
					PhysicalBounds:     Rect{X: -tc.dispW, Y: -tc.dispH, Width: tc.dispW, Height: tc.dispH},
					LogicalBounds:      Rect{X: -tc.dispW / 1.25, Y: -tc.dispH / 1.25, Width: tc.dispW / 1.25, Height: tc.dispH / 1.25},
					ScaleFactor:        1.25,
					RotationDegrees:    tc.rot,
					OverlayOrigin:      Point{X: -tc.dispW / 1.25, Y: -tc.dispH / 1.25},
				},
			},
		}

		// Model point corresponding to (u=0.25, v=0.75) inside TileRect (100,200,400,200) -> (200, 350).
		modelPt := Point{X: 100 + 0.25*400, Y: 200 + 0.75*200}
		mapped, err := layout.MapModelPoint(modelPt)
		if err != nil {
			t.Fatalf("rot=%d MapModelPoint failed: %v", tc.rot, err)
		}
		if !almostEqual(mapped.PanelPhysical.X, tc.wantPanel.X, 1e-6) || !almostEqual(mapped.PanelPhysical.Y, tc.wantPanel.Y, 1e-6) {
			t.Fatalf("rot=%d panel mismatch: got %+v want %+v", tc.rot, mapped.PanelPhysical, tc.wantPanel)
		}
		if !almostEqual(mapped.DisplayLocalPhysical.X, tc.wantDispLocal.X, 1e-6) || !almostEqual(mapped.DisplayLocalPhysical.Y, tc.wantDispLocal.Y, 1e-6) {
			t.Fatalf("rot=%d display-local mismatch: got %+v want %+v", tc.rot, mapped.DisplayLocalPhysical, tc.wantDispLocal)
		}

		// Inverse round-trip must recover exact model point.
		back, err := layout.MapDesktopLogicalToModel("rot-test", mapped.DesktopLogical)
		if err != nil {
			t.Fatalf("rot=%d inverse failed: %v", tc.rot, err)
		}
		if !almostEqual(back.X, modelPt.X, 1e-6) || !almostEqual(back.Y, modelPt.Y, 1e-6) {
			t.Fatalf("rot=%d round-trip mismatch: got %+v want %+v", tc.rot, back, modelPt)
		}
	}
}

func TestCompositionLayoutMultiDisplayMixedDPINegativeCoordsAndSharedBorder(t *testing.T) {
	// Primary 4K @ 200% (0..1280) adjacent to left portrait 90° CW @ 125% (1280..1600).
	// Portrait physical dimensions after 90° CW rotation: 1440x2560 (from 2560x1440 panel).
	layout := CompositionLayout{
		TopologyRevision: 7,
		EncodedSize:      Size{Width: 1600, Height: 720},
		Tiles: []DisplayTransform{
			{
				DisplayID:       "primary-4k",
				Authorized:      true,
				IsPrimaryActive: true,
				TileRect:        Rect{X: 0, Y: 0, Width: 1280, Height: 720},
				CropRect:        Rect{X: 0, Y: 0, Width: 3840, Height: 2160},
				PhysicalBounds:  Rect{X: 0, Y: 0, Width: 3840, Height: 2160},
				LogicalBounds:   Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:     2.0,
				RotationDegrees: 0,
				OverlayOrigin:   Point{X: 0, Y: 0},
			},
			{
				DisplayID:          "left-portrait-125",
				Authorized:         true,
				IsPrimaryActive:    false,
				TileRect:           Rect{X: 1280, Y: 0, Width: 320, Height: 568},
				Padding:            Insets{Top: 10, Right: 10, Bottom: 10, Left: 10},
				UnrotatedPanelSize: Size{Width: 2560, Height: 1440},
				CropRect:           Rect{X: 0, Y: 0, Width: 2560, Height: 1440},
				PhysicalBounds:     Rect{X: -1440, Y: 0, Width: 1440, Height: 2560},
				LogicalBounds:      Rect{X: -1152, Y: 0, Width: 1152, Height: 2048},
				ScaleFactor:        1.25,
				RotationDegrees:    90,
				OverlayOrigin:      Point{X: -1152, Y: 0},
			},
		},
	}

	// Half-open boundary at X=1280 must NOT belong to primary-4k [0, 1280).
	if _, err := layout.MapModelPoint(Point{X: 1280, Y: 100}); err == nil {
		t.Fatal("point on padding border at x=1280 should not match primary-4k or padded secondary content")
	}

	// 4K subpixel round-trip check.
	origPrimary := Point{X: 1437.5, Y: 811.25}
	modelPt, err := layout.MapDesktopLogicalToModel("primary-4k", origPrimary)
	if err != nil {
		t.Fatalf("MapDesktopLogicalToModel primary: %v", err)
	}
	mapped, err := layout.MapModelPoint(modelPt)
	if err != nil {
		t.Fatalf("MapModelPoint primary: %v", err)
	}
	if !almostEqual(mapped.DesktopLogical.X, origPrimary.X, 1e-6) || !almostEqual(mapped.DesktopLogical.Y, origPrimary.Y, 1e-6) {
		t.Fatalf("primary round-trip mismatch: got %+v want %+v", mapped.DesktopLogical, origPrimary)
	}

	// Portrait rotated negative coordinate round-trip.
	origLeft := Point{X: -512.4, Y: 1400.8}
	leftModelPt, err := layout.MapDesktopLogicalToModel("left-portrait-125", origLeft)
	if err != nil {
		t.Fatalf("MapDesktopLogicalToModel left: %v", err)
	}
	leftMapped, err := layout.MapModelPoint(leftModelPt)
	if err != nil {
		t.Fatalf("MapModelPoint left: %v", err)
	}
	if leftMapped.DisplayID != "left-portrait-125" {
		t.Fatalf("expected left-portrait-125, got %s", leftMapped.DisplayID)
	}
	if !almostEqual(leftMapped.DesktopLogical.X, origLeft.X, 1e-6) || !almostEqual(leftMapped.DesktopLogical.Y, origLeft.Y, 1e-6) {
		t.Fatalf("left round-trip mismatch: got %+v want %+v", leftMapped.DesktopLogical, origLeft)
	}
}

func TestCompositionLayoutRejectsInvalidOverlappingOutOfBoundsAndNonFinite(t *testing.T) {
	baseTile := func(id string, tile Rect) DisplayTransform {
		return DisplayTransform{
			DisplayID:       id,
			Authorized:      true,
			TileRect:        tile,
			CropRect:        Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
			PhysicalBounds:  Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
			LogicalBounds:   Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
			ScaleFactor:     1.0,
			RotationDegrees: 0,
		}
	}

	// Overlapping tiles.
	overlapping := CompositionLayout{
		EncodedSize: Size{Width: 1280, Height: 720},
		Tiles: []DisplayTransform{
			baseTile("d1", Rect{X: 0, Y: 0, Width: 700, Height: 720}),
			baseTile("d2", Rect{X: 600, Y: 0, Width: 680, Height: 720}),
		},
	}
	if err := overlapping.Validate(); err == nil {
		t.Fatal("expected overlapping tiles to be rejected")
	}

	// Out of encoded bounds.
	oob := CompositionLayout{
		EncodedSize: Size{Width: 1280, Height: 720},
		Tiles:       []DisplayTransform{baseTile("d1", Rect{X: 100, Y: 0, Width: 1280, Height: 720})},
	}
	if err := oob.Validate(); err == nil {
		t.Fatal("expected tile exceeding EncodedSize to be rejected")
	}

	// Negative padding.
	negPad := baseTile("d1", Rect{X: 0, Y: 0, Width: 1280, Height: 720})
	negPad.Padding = Insets{Left: -1}
	if err := negPad.Validate(); err == nil {
		t.Fatal("expected negative padding to be rejected")
	}

	// Non-finite Inf / NaN checks.
	if (Rect{X: 0, Y: 0, Width: math.Inf(1), Height: 100}).Valid() {
		t.Fatal("Inf width rect must be invalid")
	}
	if (Size{Width: math.NaN(), Height: 100}).Valid() {
		t.Fatal("NaN width size must be invalid")
	}
	infScale := baseTile("d1", Rect{X: 0, Y: 0, Width: 1280, Height: 720})
	infScale.ScaleFactor = math.Inf(1)
	if err := infScale.Validate(); err == nil {
		t.Fatal("Inf ScaleFactor must be rejected")
	}
}

func TestEpochControllerNonBlockingSubscribeAndUnsubscribe(t *testing.T) {
	ec := NewEpochController()
	ch, unsub := ec.Subscribe()
	defer unsub()

	// Multiple revokes without reading MUST NOT block and MUST coalesce to latest epoch.
	ec.Revoke(RevokeEscPause, "1")
	ev2 := ec.Revoke(RevokeHumanTakeover, "2")

	select {
	case got := <-ch:
		if got.NewEpoch != ev2.NewEpoch || got.Reason != RevokeHumanTakeover {
			t.Fatalf("expected coalesced latest event %+v, got %+v", ev2, got)
		}
	default:
		t.Fatal("expected coalesced event on subscriber channel")
	}

	unsub()
	ec.Revoke(RevokeDisplayTopology, "after unsub")
	select {
	case extra := <-ch:
		t.Fatalf("received event after unsubscribe: %+v", extra)
	default:
	}
}

func TestWindowIdentitySameInstanceRequiresValidPIDAndStartTime(t *testing.T) {
	w := WindowIdentity{WindowID: "w1", PID: 0, ProcessStartUnixNano: 0}
	if w.SameInstance(w) {
		t.Fatal("zero PID/startTime must not be considered same instance")
	}
	valid := WindowIdentity{WindowID: "w1", PID: 123, ProcessStartUnixNano: 99999}
	if !valid.SameInstance(valid) {
		t.Fatal("valid identical WindowIdentity should match")
	}
}

func TestProjectPhysicalToOverlayLocalWindowsMixedDPIAndMacOSWorkArea(t *testing.T) {
	// Case 1 (Windows mixed-DPI): Primary 1920x1080@100% + Secondary 2560x1440@150% at physical X=1920.
	// Naive global phys/scale puts secondary LogicalBounds.X at 1920/1.5 = 1280, whereas Windows virtual
	// desktop origin starts at X=1920 (640-DIP global drift!). Projecting DisplayLocalPhysical directly
	// into per-display local DIP space MUST yield 0 DIP error regardless of global LogicalBounds.X.
	winLayout := CompositionLayout{
		TopologyRevision: 2,
		EncodedSize:      Size{Width: 1600, Height: 720},
		Tiles: []DisplayTransform{
			{
				DisplayID:       "win-primary-100",
				Authorized:      true,
				IsPrimaryActive: true,
				TileRect:        Rect{X: 0, Y: 0, Width: 1280, Height: 720},
				CropRect:        Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				PhysicalBounds:  Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				LogicalBounds:   Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:     1.0,
				RotationDegrees: 0,
				OverlayOrigin:   Point{X: 0, Y: 0},
			},
			{
				DisplayID:      "win-secondary-150",
				Authorized:     true,
				TileRect:       Rect{X: 1280, Y: 0, Width: 320, Height: 180},
				CropRect:       Rect{X: 0, Y: 0, Width: 2560, Height: 1440},
				PhysicalBounds: Rect{X: 1920, Y: 0, Width: 2560, Height: 1440},
				// Deliberately drifted naive logical origin (1280 instead of 1920) to prove immunity.
				LogicalBounds:   Rect{X: 1280, Y: 0, Width: 2560.0 / 1.5, Height: 1440.0 / 1.5},
				ScaleFactor:     1.5,
				RotationDegrees: 0,
				OverlayOrigin:   Point{X: 1920, Y: 0},
			},
		},
	}

	// Center of secondary tile -> DisplayLocalPhysical (1280, 720) -> local DIP (1280/1.5, 720/1.5).
	secCenterModel := Point{X: 1280 + 160, Y: 90}
	mygoSecLogical := Size{Width: 2560.0 / 1.5, Height: 1440.0 / 1.5}
	mappedWin, err := winLayout.MapModelPointToOverlay(secCenterModel, mygoSecLogical, Point{X: 0, Y: 0})
	if err != nil {
		t.Fatalf("MapModelPointToOverlay win mixed-DPI: %v", err)
	}
	wantWinX := 1280.0 / 1.5
	wantWinY := 720.0 / 1.5
	if !almostEqual(mappedWin.OverlayLocal.X, wantWinX, 1e-6) || !almostEqual(mappedWin.OverlayLocal.Y, wantWinY, 1e-6) {
		t.Fatalf("Windows mixed-DPI overlay projection error: got %+v want (%.6f, %.6f)", mappedWin.OverlayLocal, wantWinX, wantWinY)
	}

	// Case 2 (macOS WorkArea menu bar offset): Retina 2560x1600@2x (1280x800pt), Overlay covers
	// WorkArea starting at Y=25pt (overlayInset = (0, 25)). Center physical (1280, 800) -> local (640, 400)
	// MUST project to OverlayLocal (640, 375) with exact 0pt error.
	macLayout := CompositionLayout{
		TopologyRevision: 3,
		EncodedSize:      Size{Width: 1280, Height: 800},
		Tiles: []DisplayTransform{
			{
				DisplayID:       "mac-retina",
				Authorized:      true,
				IsPrimaryActive: true,
				TileRect:        Rect{X: 0, Y: 0, Width: 1280, Height: 800},
				CropRect:        Rect{X: 0, Y: 0, Width: 2560, Height: 1600},
				PhysicalBounds:  Rect{X: 0, Y: 0, Width: 2560, Height: 1600},
				LogicalBounds:   Rect{X: 0, Y: 0, Width: 1280, Height: 800},
				ScaleFactor:     2.0,
				RotationDegrees: 0,
				OverlayOrigin:   Point{X: 0, Y: 25},
			},
		},
	}
	mappedMac, err := macLayout.MapModelPointToOverlay(Point{X: 640, Y: 400}, Size{Width: 1280, Height: 800}, Point{X: 0, Y: 25})
	if err != nil {
		t.Fatalf("MapModelPointToOverlay mac WorkArea: %v", err)
	}
	if !almostEqual(mappedMac.OverlayLocal.X, 640, 1e-6) || !almostEqual(mappedMac.OverlayLocal.Y, 375, 1e-6) {
		t.Fatalf("macOS WorkArea overlay projection error: got %+v want (640, 375)", mappedMac.OverlayLocal)
	}

	// Reject non-finite projection inputs.
	if _, err := ProjectPhysicalToOverlayLocal(Point{X: math.NaN(), Y: 0}, Size{Width: 100, Height: 100}, Size{Width: 100, Height: 100}, Point{}); err == nil {
		t.Fatal("expected NaN projection input to fail")
	}
}
