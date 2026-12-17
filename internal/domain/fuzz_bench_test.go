package domain

import (
	"math"
	"testing"
)

func FuzzCoordinateRotationAndRect(f *testing.F) {
	f.Add(100.0, 200.0, 0, 2.0, 1920.0, 1080.0, 0.0, 0.0)
	f.Add(960.0, 540.0, 90, 1.5, 2560.0, 1440.0, 10.0, 20.0)
	f.Add(1.0, 1.0, 180, 1.25, 3840.0, 2160.0, 0.0, 0.0)
	f.Add(500.5, 300.25, 270, 1.0, 1440.0, 900.0, 4.0, 8.0)
	f.Add(math.NaN(), math.Inf(1), 45, -1.0, 0.0, -50.0, -1.0, 0.0)

	f.Fuzz(func(t *testing.T, px, py float64, rot int, scale, panelW, panelH, padL, padT float64) {
		// Half-open Rect.Contains invariant: right/bottom boundary is strictly excluded.
		r := Rect{X: padL, Y: padT, Width: panelW, Height: panelH}
		if r.Valid() {
			if r.Contains(Point{X: r.X + r.Width, Y: r.Y}) {
				t.Fatalf("Rect.Contains violated half-open right edge for %+v", r)
			}
			if r.Contains(Point{X: r.X, Y: r.Y + r.Height}) {
				t.Fatalf("Rect.Contains violated half-open bottom edge for %+v", r)
			}
		} else {
			if r.Contains(Point{X: px, Y: py}) {
				t.Fatalf("invalid rect %+v returned Contains=true", r)
			}
		}

		// Normalize rotation into valid set {0, 90, 180, 270} half the time to exercise valid round-trips.
		rotations := []int{0, 90, 180, 270}
		chosenRot := rot
		if rot >= 0 && rot < 1000 {
			chosenRot = rotations[rot%len(rotations)]
		}

		physW, physH := panelW, panelH
		if chosenRot == 90 || chosenRot == 270 {
			physW, physH = panelH, panelW
		}

		dt := DisplayTransform{
			DisplayID:          "disp-fuzz",
			Authorized:         true,
			IsPrimaryActive:    true,
			TileRect:           Rect{X: 0, Y: 0, Width: 1000, Height: 1000},
			Padding:            Insets{Top: padT, Right: 0, Bottom: 0, Left: padL},
			UnrotatedPanelSize: Size{Width: panelW, Height: panelH},
			CropRect:           Rect{X: 0, Y: 0, Width: panelW, Height: panelH},
			PhysicalBounds:     Rect{X: 0, Y: 0, Width: physW, Height: physH},
			LogicalBounds:      Rect{X: 0, Y: 0, Width: physW / scale, Height: physH / scale},
			ScaleFactor:        scale,
			RotationDegrees:    chosenRot,
			OverlayOrigin:      Point{X: 0, Y: 0},
		}

		if err := dt.Validate(); err == nil {
			// Cap extreme exponents so float64 division precision stays meaningful for round-trip check.
			if panelW > 1 && panelW < 1e7 && panelH > 1 && panelH < 1e7 {
				pt := Point{X: px, Y: py}
				panelPt, err := dt.ModelToPanelPhysical(pt)
				if err == nil {
					if !panelPt.Valid() {
						t.Fatalf("ModelToPanelPhysical returned non-finite point: %+v", panelPt)
					}
					back, err := dt.PanelPhysicalToModel(panelPt)
					if err != nil {
						t.Fatalf("PanelPhysicalToModel failed on valid output %+v: %v", panelPt, err)
					}
					if math.Abs(back.X-pt.X) > 1e-4 || math.Abs(back.Y-pt.Y) > 1e-4 {
						t.Fatalf("round-trip drift rot=%d: in=%+v panel=%+v back=%+v", chosenRot, pt, panelPt, back)
					}
				}
			}
		}

		// Matrix3x3 inversion safety.
		m := Matrix3x3{scale, 0, px, 0, scale, py, 0, 0, 1}
		if inv, err := m.Invert(); err == nil {
			for _, v := range inv {
				if !finite(v) {
					t.Fatalf("Invert returned non-finite element")
				}
			}
		}
	})
}

func BenchmarkTransformPoint(b *testing.B) {
	layout := CompositionLayout{
		TopologyRevision: 1,
		EncodedSize:      Size{Width: 1920, Height: 1080},
		Tiles: []DisplayTransform{
			{
				DisplayID:          "main",
				Authorized:         true,
				IsPrimaryActive:    true,
				TileRect:           Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				UnrotatedPanelSize: Size{Width: 3840, Height: 2160},
				CropRect:           Rect{X: 0, Y: 0, Width: 3840, Height: 2160},
				PhysicalBounds:     Rect{X: 0, Y: 0, Width: 3840, Height: 2160},
				LogicalBounds:      Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:        2.0,
				RotationDegrees:    0,
				OverlayOrigin:      Point{X: 0, Y: 0},
			},
		},
	}
	if err := layout.Validate(); err != nil {
		b.Fatalf("layout.Validate: %v", err)
	}
	pt := Point{X: 960, Y: 540}
	logical := Size{Width: 1920, Height: 1080}
	inset := Point{X: 0, Y: 25}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := layout.MapModelPointToOverlay(pt, logical, inset); err != nil {
			b.Fatalf("MapModelPointToOverlay: %v", err)
		}
	}
}
