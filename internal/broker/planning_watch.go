package broker

import (
	"image"
	"sync"
)

const (
	// DefaultPatchWidth & DefaultPatchHeight match the 240x108 RGB local verification patch around target clicks.
	DefaultPatchWidth         = 240
	DefaultPatchHeight        = 108
	DefaultPatchChannelDelta  = 24
	DefaultPatchMaxDriftRatio = 0.008 // >0.8% drifted pixels (~200px in 240x108) invalidates pending click/approval
)

// PatchMatches compares a 240x108 RGB local patch centered at target between before and after frames.
// Fails closed if either image is nil or dimensions mismatch.
func PatchMatches(before, after *image.RGBA, target image.Point, maxChannelDelta int) (matched bool, maxObservedDelta int, changedRatio float64) {
	if before == nil || after == nil {
		return false, 255, 1.0
	}
	if before.Bounds() != after.Bounds() {
		return false, 255, 1.0
	}
	if maxChannelDelta <= 0 {
		maxChannelDelta = DefaultPatchChannelDelta
	}
	b := before.Bounds()
	halfW := DefaultPatchWidth / 2
	halfH := DefaultPatchHeight / 2
	patch := image.Rect(target.X-halfW, target.Y-halfH, target.X+halfW, target.Y+halfH).Intersect(b)
	if patch.Empty() {
		return false, 255, 1.0
	}

	total := 0
	changed := 0
	for y := patch.Min.Y; y < patch.Max.Y; y++ {
		for x := patch.Min.X; x < patch.Max.X; x++ {
			off1 := before.PixOffset(x, y)
			off2 := after.PixOffset(x, y)
			dr := absInt(int(before.Pix[off1]) - int(after.Pix[off2]))
			dg := absInt(int(before.Pix[off1+1]) - int(after.Pix[off2+1]))
			db := absInt(int(before.Pix[off1+2]) - int(after.Pix[off2+2]))
			d := max(dr, max(dg, db))
			if d > maxObservedDelta {
				maxObservedDelta = d
			}
			if d > maxChannelDelta {
				changed++
			}
			total++
		}
	}
	if total == 0 {
		return false, 255, 1.0
	}
	changedRatio = float64(changed) / float64(total)
	return changedRatio <= DefaultPatchMaxDriftRatio, maxObservedDelta, changedRatio
}

// PlanningWatch detects unexpected popups/screen mutations during model planning by comparing against
// a FIXED baseline image while excluding the outer 8% clock/status margin and masking own UI panels.
type PlanningWatch struct {
	mu          sync.RWMutex
	bounds      image.Rectangle
	excludeMask []image.Rectangle
	marginPct   float64
	gridCols    int
	gridRows    int
	baseBuckets []uint8
	activeMask  []bool
}

// NewPlanningWatch constructs a fixed-baseline screen sentinel using 8x8 downsampled bucketing
// (64 buckets to catch small popups/dialogs), excluding the outer 8% margin and own-window rects.
func NewPlanningWatch(baseline *image.RGBA, ownPanels []image.Rectangle) *PlanningWatch {
	pw := &PlanningWatch{
		marginPct: 0.08,
		gridCols:  8,
		gridRows:  8,
	}
	if baseline != nil {
		pw.ResetBaseline(baseline, ownPanels)
	}
	return pw
}

// ResetBaseline captures a fresh fixed baseline snapshot (called once at plan start).
func (w *PlanningWatch) ResetBaseline(baseline *image.RGBA, ownPanels []image.Rectangle) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if baseline == nil || baseline.Bounds().Empty() {
		w.baseBuckets = nil
		w.activeMask = nil
		return
	}
	w.bounds = baseline.Bounds()
	w.excludeMask = append([]image.Rectangle(nil), ownPanels...)
	w.baseBuckets, w.activeMask = computePlanningBuckets(baseline, w.marginPct, w.excludeMask, w.gridCols, w.gridRows)
}

// HasUnexpectedMutation compares current against the fixed planning baseline, returning true
// if any unmasked interior 4x4 bucket drifted by >= bucketDeltaThreshold (default 18 luma levels).
func (w *PlanningWatch) HasUnexpectedMutation(current *image.RGBA, bucketDeltaThreshold int) (mutated bool, maxDelta int) {
	if bucketDeltaThreshold <= 0 {
		bucketDeltaThreshold = 18
	}
	w.mu.RLock()
	base := w.baseBuckets
	mask := w.activeMask
	b := w.bounds
	margin := w.marginPct
	excl := w.excludeMask
	cols, rows := w.gridCols, w.gridRows
	w.mu.RUnlock()

	if len(base) == 0 || current == nil || current.Bounds() != b {
		return true, 255 // fail-closed on missing baseline or display resize
	}
	cur, curMask := computePlanningBuckets(current, margin, excl, cols, rows)
	for i := range base {
		if !mask[i] || !curMask[i] {
			continue
		}
		d := absInt(int(base[i]) - int(cur[i]))
		if d > maxDelta {
			maxDelta = d
		}
		if d >= bucketDeltaThreshold {
			mutated = true
		}
	}
	return mutated, maxDelta
}

func computePlanningBuckets(img *image.RGBA, marginPct float64, ownPanels []image.Rectangle, cols, rows int) ([]uint8, []bool) {
	b := img.Bounds()
	mx := int(float64(b.Dx()) * marginPct)
	my := int(float64(b.Dy()) * marginPct)
	inner := image.Rect(b.Min.X+mx, b.Min.Y+my, b.Max.X-mx, b.Max.Y-my)
	if inner.Empty() {
		inner = b
	}

	buckets := make([]uint8, cols*rows)
	active := make([]bool, cols*rows)
	cellW := max(inner.Dx()/cols, 1)
	cellH := max(inner.Dy()/rows, 1)

	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			x0 := inner.Min.X + c*cellW
			y0 := inner.Min.Y + r*cellH
			x1 := x0 + cellW
			y1 := y0 + cellH
			if c == cols-1 {
				x1 = inner.Max.X
			}
			if r == rows-1 {
				y1 = inner.Max.Y
			}
			var sum uint64
			var count uint64
			stepX := max((x1-x0)/16, 1)
			stepY := max((y1-y0)/16, 1)
			for y := y0; y < y1; y += stepY {
				for x := x0; x < x1; x += stepX {
					if pointInAnyRect(image.Pt(x, y), ownPanels) {
						continue
					}
					off := img.PixOffset(x, y)
					luma := (uint64(img.Pix[off])*77 + uint64(img.Pix[off+1])*150 + uint64(img.Pix[off+2])*29) >> 8
					sum += luma
					count++
				}
			}
			idx := r*cols + c
			if count > 0 {
				buckets[idx] = uint8(sum / count)
				active[idx] = true
			}
		}
	}
	return buckets, active
}

func pointInAnyRect(pt image.Point, rects []image.Rectangle) bool {
	for _, r := range rects {
		if pt.In(r) {
			return true
		}
	}
	return false
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
