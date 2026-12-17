package ui

import (
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestDodgePositionStrokeInterpolationAndAccessibilityTokens(t *testing.T) {
	work := domain.Rect{X: 0, Y: 0, Width: 1440, Height: 900}
	panel := domain.Rect{X: 500, Y: 24, Width: 360, Height: 56}

	// Click far away keeps panel stationary.
	stay := ComputeDodgePosition(panel, domain.Point{X: 700, Y: 600}, work)
	if stay.X != panel.X || stay.Y != panel.Y {
		t.Fatalf("far click should not move panel: got %+v", stay)
	}
	// Click near top panel dodges smoothly to bottom of workArea.
	dodged := ComputeDodgePosition(panel, domain.Point{X: 600, Y: 40}, work)
	if dodged.Y < 700 {
		t.Fatalf("expected panel to dodge toward bottom away from top click, got %+v", dodged)
	}

	// Progressive 60fps stroke interpolation vs reduceMotion.
	pts := []domain.Point{{X: 0, Y: 0}, {X: 100, Y: 0}, {X: 100, Y: 100}}
	half := InterpolatePolylineProgress(pts, 0.5, false)
	if len(half) != 2 || half[1].X != 100 || half[1].Y != 0 {
		t.Fatalf("expected 50%% stroke at corner (100,0), got %+v", half)
	}
	rm := InterpolatePolylineProgress(pts, 0.1, true)
	if len(rm) != 3 {
		t.Fatalf("reduceMotion must return complete stroke immediately, got %+v", rm)
	}

	// Accessibility tokens & announce-then-reveal.
	hc := ResolveAccessibilityTokens(true, false)
	if hc.BorderWidthPx < 2 || hc.Opacity != 1.0 {
		t.Fatalf("expected high-contrast opaque 2px border tokens, got %+v", hc)
	}
	hidden := FormatAnnounceThenReveal("Banking tab", "Account #1234", false)
	if strings.Contains(hidden, "1234") {
		t.Fatalf("unrevealed announce-then-reveal must not leak detail: %q", hidden)
	}
}
