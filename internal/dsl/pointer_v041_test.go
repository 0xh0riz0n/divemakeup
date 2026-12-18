package dsl

import (
	"errors"
	"math"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestV041AnnotPointerAndCanonicalHotkeyParsing(t *testing.T) {
	// 1. Streaming parser supports both "pointer X,Y" and "pointer X Y" in TutorOnly mode.
	p := NewStreamingCommandParser(ModeTutorOnly)
	cmds, err := p.Feed("pointer 320,180 blue id ptr1\npointer 480 240 #2563EB id ptr2\n")
	if err != nil {
		t.Fatalf("Feed pointer: %v", err)
	}
	if len(cmds) != 2 {
		t.Fatalf("expected 2 pointer commands, got %d", len(cmds))
	}
	if cmds[0].Annotation.Op != AnnotPointer || cmds[0].Annotation.Points[0] != (domain.Point{X: 320, Y: 180}) || cmds[0].Annotation.ID != "ptr1" {
		t.Fatalf("unexpected pointer[0]: %+v", cmds[0].Annotation)
	}
	if cmds[1].Annotation.Op != AnnotPointer || cmds[1].Annotation.Points[0] != (domain.Point{X: 480, Y: 240}) || cmds[1].Annotation.Color != "#2563EB" {
		t.Fatalf("unexpected pointer[1]: %+v", cmds[1].Annotation)
	}

	// 2. ValidateAnnotation rejects invalid point counts and non-finite coords.
	if _, err := ValidateAnnotation(AnnotationCommand{Op: AnnotPointer}); err == nil {
		t.Fatal("expected error for pointer without points")
	}
	if _, err := ValidateAnnotation(AnnotationCommand{Op: AnnotPointer, Points: []domain.Point{{X: math.NaN(), Y: 10}}}); err == nil {
		t.Fatal("expected error for NaN pointer")
	}

	// 3. InferAnnotationFromMap supports pointer with x/y.
	inferred, err := InferAnnotationFromMap(map[string]any{"op": "pointer", "x": 150.0, "y": 220.0, "color": "blue"})
	if err != nil || inferred.Op != AnnotPointer || inferred.Points[0] != (domain.Point{X: 150, Y: 220}) {
		t.Fatalf("InferAnnotationFromMap pointer failed: %+v err=%v", inferred, err)
	}

	// 4. Password-box exclusion MUST block AnnotPointer overlapping password rect.
	pwRect := []domain.Rect{{X: 140, Y: 210, Width: 200, Height: 40}}
	if err := ValidateNotOverPasswordRects(inferred, pwRect); !errors.Is(err, ErrAnnotationOverPasswordRect) {
		t.Fatalf("expected ErrAnnotationOverPasswordRect for overlapping pointer, got %v", err)
	}
	safePtr := AnnotationCommand{Op: AnnotPointer, Points: []domain.Point{{X: 600, Y: 500}}}
	if err := ValidateNotOverPasswordRects(safePtr, pwRect); err != nil {
		t.Fatalf("non-overlapping pointer should pass password-box exclusion, got %v", err)
	}

	// 5. ControlledExecution parser splits "+"-joined hotkeys and parses horizontal scroll DY,DX.
	pExec := NewStreamingCommandParser(ModeControlledExecution)
	execCmds, err := pExec.Feed("hotkey primary+x\nhotkey shift+enter\nscroll 60,-120\n")
	if err != nil {
		t.Fatalf("Feed exec cmds: %v", err)
	}
	if len(execCmds) != 3 {
		t.Fatalf("expected 3 exec commands, got %d", len(execCmds))
	}
	if len(execCmds[0].Action.Keys) != 2 || execCmds[0].Action.Keys[0] != "primary" || execCmds[0].Action.Keys[1] != "x" {
		t.Fatalf("expected split [primary x], got %v", execCmds[0].Action.Keys)
	}
	if len(execCmds[1].Action.Keys) != 2 || execCmds[1].Action.Keys[0] != "shift" || execCmds[1].Action.Keys[1] != "enter" {
		t.Fatalf("expected split [shift enter], got %v", execCmds[1].Action.Keys)
	}
	if execCmds[2].Action.DeltaX != -120 || execCmds[2].Action.DeltaY != 60 {
		t.Fatalf("expected DeltaX=-120 DeltaY=60, got %+v", execCmds[2].Action)
	}
}
