package dsl

import (
	"errors"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestInferAnnotationFromMapAndWhiteboardCanvas(t *testing.T) {
	// 1. Lightweight model omits "op", provides circle attributes -> inferred as circle.
	c1, err := InferAnnotationFromMap(map[string]any{
		"id": "c1", "cx": 120.0, "cy": 80.0, "radius": 24.0, "color": "blue",
	})
	if err != nil || c1.Op != AnnotCircle || c1.Radius != 24 {
		t.Fatalf("failed to infer circle: cmd=%+v err=%v", c1, err)
	}

	// 2. Omit "op", provide rect attributes -> inferred as rect.
	r1, err := InferAnnotationFromMap(map[string]any{
		"id": "r1", "x": 300.0, "y": 200.0, "width": 120.0, "height": 40.0,
	})
	if err != nil || r1.Op != AnnotRect || len(r1.Points) != 2 {
		t.Fatalf("failed to infer rect: cmd=%+v err=%v", r1, err)
	}

	// 3. Ambiguous / empty map MUST fail closed.
	if _, err := InferAnnotationFromMap(map[string]any{"foo": "bar"}); !errors.Is(err, ErrCannotInferAnnotationOp) {
		t.Fatalf("expected ErrCannotInferAnnotationOp, got %v", err)
	}

	// 4. WhiteboardCanvas password-rect ban, #N anchor, incremental EraseIDs & ExportBBoxes.
	wb := NewWhiteboardCanvas()
	pwdRects := []domain.Rect{{X: 500, Y: 500, Width: 200, Height: 40}}

	if _, err := wb.Upsert(c1, 3, pwdRects); err != nil {
		t.Fatalf("Upsert c1 failed: %v", err)
	}
	if _, err := wb.Upsert(r1, 0, pwdRects); err != nil {
		t.Fatalf("Upsert r1 failed: %v", err)
	}
	// Annotation overlapping password box MUST be rejected!
	badPwd := AnnotationCommand{
		Op:     AnnotRect,
		ID:     "bad-pwd",
		Points: []domain.Point{{X: 510, Y: 505}, {X: 600, Y: 530}},
	}
	if _, err := wb.Upsert(badPwd, 0, pwdRects); !errors.Is(err, ErrAnnotationOverPasswordRect) {
		t.Fatalf("expected ErrAnnotationOverPasswordRect, got %v", err)
	}

	boxes := wb.ExportBBoxes()
	if len(boxes) != 2 || boxes[0].AnchorBadge != 3 {
		t.Fatalf("unexpected exported bboxes: %+v", boxes)
	}

	// Incremental erase removes only r1, preserving c1.
	if removed := wb.EraseIDs([]string{"r1"}); removed != 1 {
		t.Fatalf("expected 1 erased, got %d", removed)
	}
	if err := CheckExpectation(wb, ExpectAssertion{
		MustExistID:    "c1",
		MustNotExist:   "r1",
		MaxObjectCount: 1,
		ForbidOverlap:  true,
	}); err != nil {
		t.Fatalf("CheckExpectation failed: %v", err)
	}

	// Computed non-overlapping step card avoids existing rects inside canvas.
	existing := []domain.Rect{{X: 110, Y: 10, Width: 230, Height: 90}}
	card := ComputeNonOverlappingStepCard(domain.Point{X: 100, Y: 90}, 200, 60, existing, domain.Rect{X: 0, Y: 0, Width: 800, Height: 600})
	if rectsIntersect(card, existing[0]) {
		t.Fatalf("computed step card overlapped existing annotation: %+v vs %+v", card, existing[0])
	}
}
