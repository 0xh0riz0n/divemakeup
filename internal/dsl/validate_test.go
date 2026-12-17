package dsl

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestValidateAnnotationAllReadOnlyOpsAndColorNormalization(t *testing.T) {
	pts := []domain.Point{{X: 100, Y: 200}}
	cases := []struct {
		name      string
		cmd       AnnotationCommand
		wantColor string
	}{
		{
			name:      "circle default color",
			cmd:       AnnotationCommand{Op: AnnotCircle, ID: "c1", Points: pts, Radius: 32},
			wantColor: DefaultAnnotationColor,
		},
		{
			name:      "rect named color strips unused fields",
			cmd:       AnnotationCommand{Op: AnnotRect, ID: "r1", Points: []domain.Point{{X: 10, Y: 20}, {X: 120, Y: 80}}, Radius: 99, StartAngle: 10, Text: "ignored", Color: "red"},
			wantColor: "#EF4444",
		},
		{
			name:      "line hex lowercase",
			cmd:       AnnotationCommand{Op: AnnotLine, ID: "l1", Points: []domain.Point{{X: 10, Y: 10}, {X: 90, Y: 50}}, Color: "#00ffaa"},
			wantColor: "#00FFAA",
		},
		{
			name:      "polyline 3 points",
			cmd:       AnnotationCommand{Op: AnnotPolyline, Points: []domain.Point{{X: 0, Y: 0}, {X: 20, Y: 20}, {X: 40, Y: 10}}, Color: "cyan"},
			wantColor: "#06B6D4",
		},
		{
			name:      "arc valid angles",
			cmd:       AnnotationCommand{Op: AnnotArc, Points: []domain.Point{{X: 50, Y: 50}}, Radius: 24, StartAngle: -45, EndAngle: 135, Color: "amber"},
			wantColor: "#F59E0B",
		},
		{
			name:      "label trimmed text",
			cmd:       AnnotationCommand{Op: AnnotLabel, ID: "lbl", Points: []domain.Point{{X: 20, Y: 30}}, Text: "  Click here  ", Color: "green"},
			wantColor: "#10B981",
		},
		{
			name:      "platter hex8 visible alpha",
			cmd:       AnnotationCommand{Op: AnnotPlatter, Points: []domain.Point{{X: 20, Y: 30}}, Text: "Note\t1\nLine 2", Color: "#112233cc"},
			wantColor: "#112233CC",
		},
		{
			name:      "clear",
			cmd:       AnnotationCommand{Op: AnnotClear},
			wantColor: DefaultAnnotationColor,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateAnnotation(tc.cmd)
			if err != nil {
				t.Fatalf("ValidateAnnotation(%s) failed: %v", tc.name, err)
			}
			if got.Color != tc.wantColor {
				t.Fatalf("color = %q, want %q", got.Color, tc.wantColor)
			}
			if tc.cmd.Op == AnnotRect && (got.Radius != 0 || got.StartAngle != 0 || got.Text != "") {
				t.Fatalf("expected unused rect fields scrubbed, got %+v", got)
			}
		})
	}

	// Verify deep copy of Points.
	got, err := ValidateAnnotation(AnnotationCommand{Op: AnnotCircle, Points: pts, Radius: 10})
	if err != nil {
		t.Fatalf("ValidateAnnotation circle failed: %v", err)
	}
	pts[0].X = 9999
	if got.Points[0].X != 100 {
		t.Fatalf("expected cloned Points, got %+v", got.Points)
	}
}

func TestValidateAnnotationRejectsWriteOpsPathologicalAnglesAndUnboundedMetadata(t *testing.T) {
	badCases := []struct {
		name string
		cmd  AnnotationCommand
	}{
		{"write op click", AnnotationCommand{Op: AnnotationOp("click"), Points: []domain.Point{{X: 10, Y: 10}}}},
		{"write op hotkey", AnnotationCommand{Op: AnnotationOp("hotkey"), Text: "cmd+q"}},
		{"write op text", AnnotationCommand{Op: AnnotationOp("text"), Text: "rm -rf /"}},
		{"oversized op", AnnotationCommand{Op: AnnotationOp(strings.Repeat("x", MaxOpBytes+1))}},
		{"empty op", AnnotationCommand{Op: ""}},
		{"circle missing point", AnnotationCommand{Op: AnnotCircle, Radius: 10}},
		{"circle zero radius", AnnotationCommand{Op: AnnotCircle, Points: []domain.Point{{X: 1, Y: 1}}, Radius: 0}},
		{"circle inf radius", AnnotationCommand{Op: AnnotCircle, Points: []domain.Point{{X: 1, Y: 1}}, Radius: math.Inf(1)}},
		{"circle huge radius", AnnotationCommand{Op: AnnotCircle, Points: []domain.Point{{X: 1, Y: 1}}, Radius: MaxAnnotationRadius + 1}},
		{"rect zero width", AnnotationCommand{Op: AnnotRect, Points: []domain.Point{{X: 10, Y: 10}, {X: 10, Y: 50}}}},
		{"rect unused NaN radius (P2-02)", AnnotationCommand{Op: AnnotRect, Points: []domain.Point{{X: 10, Y: 10}, {X: 50, Y: 50}}, Radius: math.NaN()}},
		{"rect wrong points", AnnotationCommand{Op: AnnotRect, Points: []domain.Point{{X: 10, Y: 10}}}},
		{"line wrong points", AnnotationCommand{Op: AnnotLine, Points: []domain.Point{{X: 10, Y: 10}}}},
		{"polyline single point", AnnotationCommand{Op: AnnotPolyline, Points: []domain.Point{{X: 10, Y: 10}}}},
		{"arc NaN angle", AnnotationCommand{Op: AnnotArc, Points: []domain.Point{{X: 10, Y: 10}}, Radius: 10, StartAngle: math.NaN(), EndAngle: 90}},
		{"arc 1e308 pathological angle (P2-02)", AnnotationCommand{Op: AnnotArc, Points: []domain.Point{{X: 10, Y: 10}}, Radius: 10, StartAngle: 0, EndAngle: 1e308}},
		{"arc zero sweep (P2-02/P2-09)", AnnotationCommand{Op: AnnotArc, Points: []domain.Point{{X: 10, Y: 10}}, Radius: 20, StartAngle: 45, EndAngle: 45}},
		{"label empty text", AnnotationCommand{Op: AnnotLabel, Points: []domain.Point{{X: 10, Y: 10}}, Text: "   "}},
		{"label missing anchor", AnnotationCommand{Op: AnnotLabel, Text: "hi"}},
		{"clear with points", AnnotationCommand{Op: AnnotClear, Points: []domain.Point{{X: 1, Y: 1}}}},
		{"NaN point", AnnotationCommand{Op: AnnotCircle, Points: []domain.Point{{X: math.NaN(), Y: 1}}, Radius: 10}},
		{"out of range point", AnnotationCommand{Op: AnnotCircle, Points: []domain.Point{{X: maxCoordAbs + 1, Y: 1}}, Radius: 10}},
		{"control char in text", AnnotationCommand{Op: AnnotLabel, Points: []domain.Point{{X: 10, Y: 10}}, Text: "hi\x1b[31m"}},
		{"control char in id", AnnotationCommand{Op: AnnotCircle, ID: "bad\x00id", Points: []domain.Point{{X: 10, Y: 10}}, Radius: 10}},
		{"whitespace-padded oversized id (P2-01)", AnnotationCommand{Op: AnnotCircle, ID: strings.Repeat(" ", MaxAnnotationIDBytes) + "a", Points: []domain.Point{{X: 10, Y: 10}}, Radius: 10}},
		{"oversized color (P2-01)", AnnotationCommand{Op: AnnotCircle, Points: []domain.Point{{X: 10, Y: 10}}, Radius: 10, Color: strings.Repeat(" ", MaxColorBytes+1) + "red"}},
		{"invisible alpha color (P2-09)", AnnotationCommand{Op: AnnotCircle, Points: []domain.Point{{X: 10, Y: 10}}, Radius: 10, Color: "#EF444400"}},
		{"invalid color", AnnotationCommand{Op: AnnotCircle, Points: []domain.Point{{X: 10, Y: 10}}, Radius: 10, Color: "rgb(255,0,0)"}},
		{"invalid hex", AnnotationCommand{Op: AnnotCircle, Points: []domain.Point{{X: 10, Y: 10}}, Radius: 10, Color: "#12345Z"}},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidateAnnotation(tc.cmd); !errors.Is(err, ErrInvalidAnnotationCommand) {
				t.Fatalf("ValidateAnnotation(%s) err = %v, want ErrInvalidAnnotationCommand", tc.name, err)
			}
		})
	}
}

func TestValidateAnnotationBatchEnvelopesBoundsAndTileNorm(t *testing.T) {
	validEnv := AnnotationEnvelope{
		SessionID:       "sess-1",
		Epoch:           1,
		TurnID:          "turn-1",
		ObservationID:   "obs-1",
		DisplayRevision: 1,
		TargetRevision:  1,
		Space:           SpaceFramePx,
	}
	validCmd := AnnotationCommand{Op: AnnotCircle, Points: []domain.Point{{X: 50, Y: 50}}, Radius: 20}

	// Missing, zero-revision, or oversized envelope fields fail closed with ErrInvalidAnnotationEnvelope.
	badEnvs := []AnnotationEnvelope{
		{},
		{SessionID: "s", Epoch: 0, TurnID: "t", ObservationID: "o", DisplayRevision: 1, TargetRevision: 1, Space: SpaceFramePx},
		{SessionID: "s", Epoch: 1, TurnID: "", ObservationID: "o", DisplayRevision: 1, TargetRevision: 1, Space: SpaceFramePx},
		{SessionID: "s", Epoch: 1, TurnID: "t", ObservationID: "", DisplayRevision: 1, TargetRevision: 1, Space: SpaceFramePx},
		{SessionID: "s", Epoch: 1, TurnID: "t", ObservationID: "o", DisplayRevision: 0, TargetRevision: 1, Space: SpaceFramePx},
		{SessionID: "s", Epoch: 1, TurnID: "t", ObservationID: "o", DisplayRevision: 1, TargetRevision: 0, Space: SpaceFramePx},
		{SessionID: strings.Repeat("a", MaxEnvelopeFieldBytes+1), Epoch: 1, TurnID: "t", ObservationID: "o", DisplayRevision: 1, TargetRevision: 1, Space: SpaceFramePx},
		{SessionID: "s", Epoch: 1, TurnID: "t", ObservationID: "o", DisplayRevision: 1, TargetRevision: 1, Space: SpaceTileNorm, TileID: ""},
		{SessionID: "s", Epoch: 1, TurnID: "t", ObservationID: "o", DisplayRevision: 1, TargetRevision: 1, Space: CoordSpace("bad")},
	}
	for i, env := range badEnvs {
		if _, err := ValidateAnnotationBatch(env, []AnnotationCommand{validCmd}); !errors.Is(err, ErrInvalidAnnotationEnvelope) {
			t.Fatalf("badEnv[%d]: got err=%v, want ErrInvalidAnnotationEnvelope", i, err)
		}
	}

	// Empty batch rejected.
	if _, err := ValidateAnnotationBatch(validEnv, nil); !errors.Is(err, ErrInvalidAnnotationCommand) {
		t.Fatalf("expected error on empty batch, got %v", err)
	}

	// Batch count overflow rejected.
	tooMany := make([]AnnotationCommand, MaxBatchAnnotations+1)
	for i := range tooMany {
		tooMany[i] = validCmd
	}
	if _, err := ValidateAnnotationBatch(validEnv, tooMany); !errors.Is(err, ErrInvalidAnnotationCommand) {
		t.Fatalf("expected error on oversized batch, got %v", err)
	}

	// Total vertex overflow rejected.
	polyPts := make([]domain.Point, 200)
	for i := range polyPts {
		polyPts[i] = domain.Point{X: float64(i), Y: float64(i)}
	}
	heavyBatch := make([]AnnotationCommand, 6) // 1200 > MaxBatchTotalPoints (1024)
	for i := range heavyBatch {
		heavyBatch[i] = AnnotationCommand{Op: AnnotPolyline, Points: polyPts}
	}
	if _, err := ValidateAnnotationBatch(validEnv, heavyBatch); !errors.Is(err, ErrInvalidAnnotationCommand) {
		t.Fatalf("expected error on total vertex budget overflow, got %v", err)
	}

	// SpaceTileNorm enforces [0, 1000] bounds and radius <= 1000.
	tileEnv := validEnv
	tileEnv.Space = SpaceTileNorm
	tileEnv.TileID = "display-1"

	if _, err := ValidateAnnotationBatch(tileEnv, []AnnotationCommand{
		{Op: AnnotCircle, Points: []domain.Point{{X: 0, Y: 1000}}, Radius: 50},
	}); err != nil {
		t.Fatalf("expected valid boundary tile_norm_1000 batch, got %v", err)
	}
	if _, err := ValidateAnnotationBatch(tileEnv, []AnnotationCommand{
		{Op: AnnotCircle, Points: []domain.Point{{X: 1000.1, Y: 500}}, Radius: 50},
	}); !errors.Is(err, ErrInvalidAnnotationCommand) {
		t.Fatalf("expected out-of-range tile_norm_1000 point error, got %v", err)
	}
	if _, err := ValidateAnnotationBatch(tileEnv, []AnnotationCommand{
		{Op: AnnotCircle, Points: []domain.Point{{X: 500, Y: 500}}, Radius: 1001},
	}); !errors.Is(err, ErrInvalidAnnotationCommand) {
		t.Fatalf("expected out-of-range tile_norm_1000 radius error, got %v", err)
	}
}
