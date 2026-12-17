package tutor

import (
	"image"
	"image/draw"
	"strings"
	"sync"
	"time"
)

// WatchKind enumerates pure-local $0 screen-monitoring triggers (zero cloud cost until triggered).
type WatchKind string

const (
	WatchROIChanged   WatchKind = "roi_changed"
	WatchROISettled   WatchKind = "roi_settled"
	WatchLabelPresent WatchKind = "label_present"
)

// WatchCondition specifies when LocalWatcher should wake the agent.
type WatchCondition struct {
	Kind           WatchKind
	ROI            image.Rectangle
	MinDeltaRatio  float64
	StableDuration time.Duration
	ExpectedLabel  string
}

// LocalWatcher evaluates screen/AX conditions locally at $0 cloud cost so waiting for builds,
// downloads, or disabled buttons to enable consumes ZERO model tokens until the condition fires.
type LocalWatcher struct {
	mu            sync.Mutex
	cond          WatchCondition
	baseline      *image.RGBA
	lastFrame     *image.RGBA
	stableSince   time.Time
	triggered     bool
	framesChecked int
}

// NewLocalWatcher constructs a $0 local screen condition watcher.
func NewLocalWatcher(cond WatchCondition, baseline *image.RGBA) *LocalWatcher {
	if cond.MinDeltaRatio <= 0 {
		cond.MinDeltaRatio = 0.02
	}
	if cond.StableDuration <= 0 {
		cond.StableDuration = 800 * time.Millisecond
	}
	return &LocalWatcher{
		cond:      cond,
		baseline:  cloneRGBA(baseline),
		lastFrame: cloneRGBA(baseline),
	}
}

// Observe inspects a new local frame/label at timestamp now and returns true once the condition triggers.
func (w *LocalWatcher) Observe(frame *image.RGBA, axLabel string, now time.Time) (triggered bool, reason string) {
	if now.IsZero() {
		now = time.Now()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.triggered {
		return true, "already_triggered"
	}
	w.framesChecked++

	switch w.cond.Kind {
	case WatchLabelPresent:
		exp := strings.ToLower(strings.TrimSpace(w.cond.ExpectedLabel))
		if exp != "" && strings.Contains(strings.ToLower(axLabel), exp) {
			w.triggered = true
			return true, "local_label_present"
		}
		return false, "waiting_label"

	case WatchROIChanged:
		if w.baseline == nil || frame == nil {
			return false, "no_frame"
		}
		roi := w.cond.ROI
		if roi.Empty() {
			roi = frame.Bounds()
		}
		if localROIDeltaRatio(w.baseline, frame, roi) >= w.cond.MinDeltaRatio {
			w.triggered = true
			return true, "local_roi_changed"
		}
		return false, "waiting_roi_change"

	case WatchROISettled:
		if frame == nil {
			return false, "no_frame"
		}
		roi := w.cond.ROI
		if roi.Empty() {
			roi = frame.Bounds()
		}
		if w.lastFrame == nil || localROIDeltaRatio(w.lastFrame, frame, roi) >= w.cond.MinDeltaRatio {
			w.lastFrame = cloneRGBA(frame)
			w.stableSince = now
			return false, "still_changing"
		}
		if w.stableSince.IsZero() {
			w.stableSince = now
			return false, "settling"
		}
		if now.Sub(w.stableSince) >= w.cond.StableDuration {
			w.triggered = true
			return true, "local_roi_settled"
		}
		return false, "settling"

	default:
		return false, "unknown_watch_kind"
	}
}

// FramesChecked returns how many local frames were inspected at $0 cloud cost.
func (w *LocalWatcher) FramesChecked() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.framesChecked
}

func cloneRGBA(src *image.RGBA) *image.RGBA {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, src, b.Min, draw.Src)
	return dst
}
