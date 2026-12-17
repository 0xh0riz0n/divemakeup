package tutor

import (
	"image"
	"strings"
	"sync"

	"github.com/web-casa/divemakeup/internal/domain"
)

// GuideStep defines one step of a $0-cost local guided walkthrough planned upfront in a single turn.
type GuideStep struct {
	Index            int
	Instruction      string
	TargetRect       domain.Rect
	InitialAXLabel   string  // Baseline AX label prior to user action (prevents immediate auto-skip)
	ExpectedAXChange string  // Optional AX focus/label substring confirming user completed step
	MinPixelDelta    float64 // Minimum local changed pixel ratio inside TargetRect (default 0.03)
}

// GuideAdvanceEvent reports local $0 step progression without invoking any cloud LLM.
type GuideAdvanceEvent struct {
	CompletedIndex int
	NextIndex      int
	AllDone        bool
	CloudCallsUsed int // Always 0 for local GuideMode advancement!
	Reason         string
}

// GuideModeController runs a multi-step hands-on walkthrough where the user clicks in the real app
// and Dive Makeup advances automatically via local click hit + local pixel/AX delta at $0 cloud cost.
type GuideModeController struct {
	mu      sync.Mutex
	steps   []GuideStep
	current int
	active  bool
}

// NewGuideModeController initializes a GuideMode walkthrough with steps.
func NewGuideModeController(steps []GuideStep) *GuideModeController {
	cp := append([]GuideStep(nil), steps...)
	return &GuideModeController{
		steps:  cp,
		active: len(cp) > 0,
	}
}

// CurrentStep returns the active step and whether GuideMode is still in progress.
func (g *GuideModeController) CurrentStep() (GuideStep, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.active || g.current < 0 || g.current >= len(g.steps) {
		return GuideStep{}, false
	}
	return g.steps[g.current], true
}

// EvaluateLocalProgress checks whether a local physical click + local pixel/AX delta satisfied
// the current step, advancing immediately at $0 extra cloud calls.
func (g *GuideModeController) EvaluateLocalProgress(
	clickPt *domain.Point,
	beforeImg, afterImg *image.RGBA,
	observedAXLabel string,
) (GuideAdvanceEvent, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.active || g.current >= len(g.steps) {
		return GuideAdvanceEvent{}, false
	}
	step := g.steps[g.current]
	matched := false
	reason := ""

	// Path 1: Expected AX label appeared (must differ from initial baseline label to avoid auto-skipping).
	if exp := strings.ToLower(strings.TrimSpace(step.ExpectedAXChange)); exp != "" &&
		observedAXLabel != "" &&
		!strings.EqualFold(strings.TrimSpace(observedAXLabel), strings.TrimSpace(step.InitialAXLabel)) &&
		strings.Contains(strings.ToLower(observedAXLabel), exp) {
		matched = true
		reason = "local_ax_change_matched"
	}

	// Path 2: Physical click landed inside TargetRect AND local ROI pixels visibly changed (fail-closed if images missing; Pi P2-1).
	if !matched && clickPt != nil && step.TargetRect.Valid() && step.TargetRect.Contains(*clickPt) && beforeImg != nil && afterImg != nil {
		minDelta := step.MinPixelDelta
		if minDelta <= 0 {
			minDelta = 0.03
		}
		roi := image.Rect(
			int(step.TargetRect.X),
			int(step.TargetRect.Y),
			int(step.TargetRect.X+step.TargetRect.Width),
			int(step.TargetRect.Y+step.TargetRect.Height),
		)
		if localROIDeltaRatio(beforeImg, afterImg, roi) >= minDelta {
			matched = true
			reason = "local_click_and_pixel_delta_matched"
		}
	}

	if !matched {
		return GuideAdvanceEvent{}, false
	}

	completed := g.current
	g.current++
	done := g.current >= len(g.steps)
	if done {
		g.active = false
	}
	return GuideAdvanceEvent{
		CompletedIndex: completed,
		NextIndex:      g.current,
		AllDone:        done,
		CloudCallsUsed: 0,
		Reason:         reason,
	}, true
}

func localROIDeltaRatio(a, b *image.RGBA, roi image.Rectangle) float64 {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return 0
	}
	box := roi.Intersect(a.Bounds())
	if box.Empty() {
		return 0
	}
	total, changed := 0, 0
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			o1 := a.PixOffset(x, y)
			o2 := b.PixOffset(x, y)
			dr := absIntTutor(int(a.Pix[o1]) - int(b.Pix[o2]))
			dg := absIntTutor(int(a.Pix[o1+1]) - int(b.Pix[o2+1]))
			db := absIntTutor(int(a.Pix[o1+2]) - int(b.Pix[o2+2]))
			if dr > 20 || dg > 20 || db > 20 {
				changed++
			}
			total++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(changed) / float64(total)
}

func absIntTutor(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
