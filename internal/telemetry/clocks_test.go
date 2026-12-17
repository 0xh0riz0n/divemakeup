package telemetry

import (
	"testing"
	"time"
)

func TestSixClockTrackerPercentilesAndRingCap(t *testing.T) {
	tr := NewSixClockTracker(10)
	for i := 1; i <= 20; i++ {
		tr.RecordTurn(
			time.Duration(i)*time.Millisecond,
			time.Duration(i*2)*time.Millisecond,
			time.Duration(i*10)*time.Millisecond,
			time.Duration(i)*time.Millisecond,
			time.Duration(i)*time.Millisecond,
			time.Duration(i*3)*time.Millisecond,
		)
	}
	sum := tr.Summary()
	obs := sum[ClockObs]
	if obs.Count != 10 {
		t.Fatalf("expected ring cap 10, got %d", obs.Count)
	}
	// Last 10 samples are 11..20 ms.
	if obs.P50Ms < 14 || obs.P50Ms > 16 || obs.P95Ms < 19 || obs.MaxMs != 20 {
		t.Fatalf("unexpected obs summary: %+v", obs)
	}
	if sum[ClockInf].MaxMs != 200 {
		t.Fatalf("expected inf max 200ms, got %+v", sum[ClockInf])
	}
}
