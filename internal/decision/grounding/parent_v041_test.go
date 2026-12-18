package grounding

import (
	"context"
	"errors"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestV041ParentTitleDisambiguationAndTruncatedFailClosed(t *testing.T) {
	els := []Element{
		{ID: "row1-del", Role: "Button", Name: "Delete", ParentTitle: "Invoice #41", Bounds: domain.Rect{X: 100, Y: 100, Width: 80, Height: 30}, Enabled: true},
		{ID: "row2-del", Role: "Button", Name: "Delete", ParentTitle: "Invoice #42", Bounds: domain.Rect{X: 100, Y: 200, Width: 80, Height: 30}, Enabled: true},
		{ID: "btn-save", Role: "Button", Name: "Save", ParentTitle: "Toolbar", Bounds: domain.Rect{X: 300, Y: 50, Width: 80, Height: 30}, Enabled: true},
	}

	// 1. Unqualified "Delete" is ambiguous in ax_only.
	_, err := ResolveTarget(context.Background(), nil, ResolveRequest{
		Mode:     ModeAXOnly,
		Target:   "Delete",
		Elements: els,
	})
	if !errors.Is(err, ErrAXTargetAmbiguous) {
		t.Fatalf("expected ErrAXTargetAmbiguous for unqualified Delete, got %v", err)
	}

	// 2. Qualified "Invoice #42 > Delete" resolves uniquely with 0 VLM calls!
	res, err := ResolveTarget(context.Background(), nil, ResolveRequest{
		Mode:     ModeAXOnly,
		Target:   `@"Invoice #42 > Delete"`,
		Elements: els,
	})
	if err != nil {
		t.Fatalf("qualified parent>name resolve failed: %v", err)
	}
	if res.Source != "ax_exact" || res.MatchedElement == nil || res.MatchedElement.ID != "row2-del" {
		t.Fatalf("expected row2-del, got %+v", res)
	}
	if res.Point.X != 140 || res.Point.Y != 215 {
		t.Fatalf("unexpected point %+v", res.Point)
	}

	// 3. Truncated AX snapshot fails closed on unqualified ax_only target (could hide duplicate sibling).
	_, err = ResolveTarget(context.Background(), nil, ResolveRequest{
		Mode:              ModeAXOnly,
		Target:            "Save",
		Elements:          els,
		SnapshotTruncated: true,
	})
	if !errors.Is(err, ErrAXTargetAmbiguous) {
		t.Fatalf("expected ErrAXTargetAmbiguous on truncated unqualified ax_only snapshot, got %v", err)
	}

	// 4. Qualified target on truncated snapshot propagates SnapshotTruncated=true.
	res, err = ResolveTarget(context.Background(), nil, ResolveRequest{
		Mode:              ModeAXOnly,
		Target:            "Toolbar > Save",
		Elements:          els,
		SnapshotTruncated: true,
	})
	if err != nil || !res.SnapshotTruncated || res.MatchedElement.ID != "btn-save" {
		t.Fatalf("expected qualified match with SnapshotTruncated=true, got res=%+v err=%v", res, err)
	}

	// 5. Pi Shard 2 P2-1: Control whose literal Name contains ">" (e.g. "File > Export") MUST still match!
	elsWithArrow := append(els, Element{
		ID: "menu-export", Role: "MenuItem", Name: "File > Export", ParentTitle: "MenuBar",
		Bounds: domain.Rect{X: 400, Y: 20, Width: 100, Height: 24}, Enabled: true,
	})
	resArrow, err := ResolveTarget(context.Background(), nil, ResolveRequest{
		Mode:     ModeAXOnly,
		Target:   "File > Export",
		Elements: elsWithArrow,
	})
	if err != nil || resArrow.MatchedElement == nil || resArrow.MatchedElement.ID != "menu-export" {
		t.Fatalf("literal Name containing '>' must match cleanly without split regression: res=%+v err=%v", resArrow, err)
	}
}
