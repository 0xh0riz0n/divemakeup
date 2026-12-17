package executor

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestInterpolatePathLogarithmicPacingAndEndpoints(t *testing.T) {
	from := domain.Point{X: 100, Y: 100}
	to := domain.Point{X: 900, Y: 500}

	ptsDelib, dDelib := InterpolatePath(from, to, domain.SpeedDeliberate)
	ptsBal, dBal := InterpolatePath(from, to, domain.SpeedBalanced)
	ptsFast, dFast := InterpolatePath(from, to, domain.SpeedFast)

	if len(ptsDelib) <= len(ptsFast) {
		t.Fatalf("expected deliberate steps (%d) > fast steps (%d)", len(ptsDelib), len(ptsFast))
	}
	if dDelib <= 0 || dBal <= 0 || dFast <= 0 {
		t.Fatalf("expected positive step delays, got %v %v %v", dDelib, dBal, dFast)
	}
	for _, pts := range [][]domain.Point{ptsDelib, ptsBal, ptsFast} {
		last := pts[len(pts)-1]
		if last != to {
			t.Fatalf("path must end exactly at target %+v, got %+v", to, last)
		}
	}
}

func TestPeriodSubstitutionSegmentsSplitsConsecutiveSpaces(t *testing.T) {
	got := PeriodSubstitutionSegments("hello  world   test")
	// Expected split before every 2nd+ consecutive space so auto-period substitution never triggers.
	if len(got) != 4 {
		t.Fatalf("expected 4 segments, got %d: %q", len(got), got)
	}
	joined := ""
	for _, s := range got {
		joined += s
	}
	if joined != "hello  world   test" {
		t.Fatalf("round-trip text mismatch: %q", joined)
	}
}

func TestNormalizeVirtualDesktopCoordsNegativeMultiMonitor(t *testing.T) {
	// Secondary monitor left of primary: virtual desktop [-1920, 0] width 3840 height 1080.
	x0, y0, err := NormalizeVirtualDesktopCoords(domain.Point{X: -1920, Y: 0}, -1920, 0, 3840, 1080)
	if err != nil || x0 != 0 || y0 != 0 {
		t.Fatalf("expected (0,0), got (%d,%d) err=%v", x0, y0, err)
	}
	xMid, yMid, err := NormalizeVirtualDesktopCoords(domain.Point{X: 0, Y: 540}, -1920, 0, 3840, 1080)
	if err != nil || xMid < 32700 || xMid > 32850 || yMid < 32700 || yMid > 32850 {
		t.Fatalf("expected center ~32768, got (%d,%d) err=%v", xMid, yMid, err)
	}
	if _, _, err := NormalizeVirtualDesktopCoords(domain.Point{X: math.NaN(), Y: 0}, 0, 0, 1920, 1080); err == nil {
		t.Fatal("expected error on NaN coordinate")
	}
}

func TestReleaseOnlyExecutorForbidsExecute(t *testing.T) {
	ex := NewReleaseOnly(0x1234)
	out, err := ex.Execute(context.Background(), domain.Action{Kind: domain.ActionClick})
	if !errors.Is(err, ErrReleaseOnly) || out != domain.OutcomeRejected {
		t.Fatalf("expected ErrReleaseOnly/OutcomeRejected, got %v / %v", out, err)
	}
}
