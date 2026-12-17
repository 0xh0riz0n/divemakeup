package telemetry

import (
	"slices"
	"sync"
	"time"
)

// Six-clock per-stage latency names (obs -> net -> inf -> line -> disp -> app).
const (
	ClockObs  = "obs_ms"
	ClockNet  = "net_ms"
	ClockInf  = "inf_ms"
	ClockLine = "line_ms"
	ClockDisp = "disp_ms"
	ClockApp  = "app_ms"
)

// SixClocks lists the canonical six pipeline latency stages in execution order.
var SixClocks = []string{
	ClockObs,
	ClockNet,
	ClockInf,
	ClockLine,
	ClockDisp,
	ClockApp,
}

// ClockSummary reports percentile statistics and sample counts for one latency clock.
// Always emits sample counts alongside p50/p95 so tail latencies are never masked by averages.
type ClockSummary struct {
	Stage string  `json:"stage"`
	Count int     `json:"count"`
	P50Ms float64 `json:"p50_ms"`
	P95Ms float64 `json:"p95_ms"`
	MaxMs float64 `json:"max_ms"`
}

// SixClockTracker records bounded rolling samples across the 6 pipeline stages.
type SixClockTracker struct {
	mu      sync.RWMutex
	maxSize int
	samples map[string][]float64
}

// NewSixClockTracker creates a thread-safe six-clock percentile tracker.
func NewSixClockTracker(maxSamplesPerStage int) *SixClockTracker {
	if maxSamplesPerStage <= 0 {
		maxSamplesPerStage = 512
	}
	return &SixClockTracker{
		maxSize: maxSamplesPerStage,
		samples: make(map[string][]float64, len(SixClocks)),
	}
}

// Record records a single duration measurement for one clock stage.
func (t *SixClockTracker) Record(stage string, d time.Duration) {
	if t == nil || stage == "" || d < 0 {
		return
	}
	ms := float64(d.Microseconds()) / 1000.0
	t.mu.Lock()
	defer t.mu.Unlock()
	buf := t.samples[stage]
	if len(buf) >= t.maxSize {
		copy(buf, buf[1:])
		buf[len(buf)-1] = ms
	} else {
		buf = append(buf, ms)
	}
	t.samples[stage] = buf
}

// RecordTurn records all non-negative stage durations from a completed interaction turn.
func (t *SixClockTracker) RecordTurn(obs, net, inf, line, disp, app time.Duration) {
	if obs >= 0 {
		t.Record(ClockObs, obs)
	}
	if net >= 0 {
		t.Record(ClockNet, net)
	}
	if inf >= 0 {
		t.Record(ClockInf, inf)
	}
	if line >= 0 {
		t.Record(ClockLine, line)
	}
	if disp >= 0 {
		t.Record(ClockDisp, disp)
	}
	if app >= 0 {
		t.Record(ClockApp, app)
	}
}

// Summary computes p50, p95, max, and sample count for each of the 6 canonical clocks.
func (t *SixClockTracker) Summary() map[string]ClockSummary {
	out := make(map[string]ClockSummary, len(SixClocks))
	if t == nil {
		return out
	}
	t.mu.RLock()
	defer t.mu.RUnlock()

	for _, stage := range SixClocks {
		raw := t.samples[stage]
		if len(raw) == 0 {
			out[stage] = ClockSummary{Stage: stage}
			continue
		}
		cp := make([]float64, len(raw))
		copy(cp, raw)
		slices.Sort(cp)
		out[stage] = ClockSummary{
			Stage: stage,
			Count: len(cp),
			P50Ms: percentileSorted(cp, 0.50),
			P95Ms: percentileSorted(cp, 0.95),
			MaxMs: cp[len(cp)-1],
		}
	}
	return out
}

func percentileSorted(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if q <= 0 {
		return sorted[0]
	}
	if q >= 1 {
		return sorted[len(sorted)-1]
	}
	idx := int(float64(len(sorted)-1) * q)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
