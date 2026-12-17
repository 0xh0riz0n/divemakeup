package decision

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"sync"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	DirtyGridCols = 64
	DirtyGridRows = 36
)

// DirtyRect describes a normalized [0,1] changed screen region detected by 64x36 grid BFS.
type DirtyRect struct {
	X0, Y0, X1, Y1 float64
	CellCount      int
}

// GridDiffResult summarizes the visual delta between two frames using a 64x36 grayscale grid
// (inspired by icode-dive BFS dirty-rect detector + BOT-HARI-01 Done Verifier).
type GridDiffResult struct {
	IsBaseline   bool
	ChangedCells int
	TotalCells   int
	ChangedRatio float64
	DirtyRects   []DirtyRect
	StallCount   int
	LoopBroken   bool
}

// ComputeLumaGrid64x36 downsamples a decoded image or encoded JPEG/PNG into a 64x36 grayscale grid.
func ComputeLumaGrid64x36(img image.Image) [DirtyGridRows * DirtyGridCols]uint8 {
	var grid [DirtyGridRows * DirtyGridCols]uint8
	if img == nil {
		return grid
	}
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w <= 0 || h <= 0 {
		return grid
	}
	for row := 0; row < DirtyGridRows; row++ {
		sy := b.Min.Y + (row*h+h/2)/DirtyGridRows
		if sy >= b.Max.Y {
			sy = b.Max.Y - 1
		}
		for col := 0; col < DirtyGridCols; col++ {
			sx := b.Min.X + (col*w+w/2)/DirtyGridCols
			if sx >= b.Max.X {
				sx = b.Max.X - 1
			}
			r, g, bl, _ := img.At(sx, sy).RGBA()
			// Fast integer Rec.601 luma (0..255).
			y := (299*(r>>8) + 587*(g>>8) + 114*(bl>>8)) / 1000
			grid[row*DirtyGridCols+col] = uint8(y)
		}
	}
	return grid
}

// ComputeLumaGridFromEncoded decodes JPEG/PNG bytes into a 64x36 grayscale grid.
func ComputeLumaGridFromEncoded(encoded []byte) ([DirtyGridRows * DirtyGridCols]uint8, error) {
	var zero [DirtyGridRows * DirtyGridCols]uint8
	if len(encoded) == 0 {
		return zero, nil
	}
	img, _, err := image.Decode(bytes.NewReader(encoded))
	if err != nil {
		return zero, err
	}
	return ComputeLumaGrid64x36(img), nil
}

// DiffLumaGrids computes changed cells and connected BFS dirty rectangles between prev and curr.
// lumaThreshold defaults to 12 (out of 255) to ignore minor JPEG quantization noise.
func DiffLumaGrids(prev, curr [DirtyGridRows * DirtyGridCols]uint8, lumaThreshold uint8) GridDiffResult {
	if lumaThreshold == 0 {
		lumaThreshold = 12
	}
	var changed [DirtyGridRows * DirtyGridCols]bool
	changedCount := 0
	for i := range prev {
		var diff uint8
		if curr[i] >= prev[i] {
			diff = curr[i] - prev[i]
		} else {
			diff = prev[i] - curr[i]
		}
		if diff >= lumaThreshold {
			changed[i] = true
			changedCount++
		}
	}

	var visited [DirtyGridRows * DirtyGridCols]bool
	var rects []DirtyRect
	queue := make([]int, 0, 64)

	for row := 0; row < DirtyGridRows; row++ {
		for col := 0; col < DirtyGridCols; col++ {
			idx := row*DirtyGridCols + col
			if !changed[idx] || visited[idx] {
				continue
			}
			visited[idx] = true
			queue = queue[:0]
			queue = append(queue, idx)
			minR, maxR := row, row
			minC, maxC := col, col
			cells := 0

			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cr := cur / DirtyGridCols
				cc := cur % DirtyGridCols
				cells++
				if cr < minR {
					minR = cr
				}
				if cr > maxR {
					maxR = cr
				}
				if cc < minC {
					minC = cc
				}
				if cc > maxC {
					maxC = cc
				}
				for _, d := range [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
					nr, nc := cr+d[0], cc+d[1]
					if nr < 0 || nr >= DirtyGridRows || nc < 0 || nc >= DirtyGridCols {
						continue
					}
					nidx := nr*DirtyGridCols + nc
					if changed[nidx] && !visited[nidx] {
						visited[nidx] = true
						queue = append(queue, nidx)
					}
				}
			}
			rects = append(rects, DirtyRect{
				X0:        float64(minC) / float64(DirtyGridCols),
				Y0:        float64(minR) / float64(DirtyGridRows),
				X1:        float64(maxC+1) / float64(DirtyGridCols),
				Y1:        float64(maxR+1) / float64(DirtyGridRows),
				CellCount: cells,
			})
		}
	}

	total := DirtyGridRows * DirtyGridCols
	return GridDiffResult{
		ChangedCells: changedCount,
		TotalCells:   total,
		ChangedRatio: float64(changedCount) / float64(total),
		DirtyRects:   rects,
	}
}

// DirtyGridTracker tracks frame-to-frame deltas across a session and trips LoopBroken after
// MaxStallSteps (default 2) consecutive zero-change action steps to prevent infinite token burn.
type DirtyGridTracker struct {
	mu            sync.Mutex
	hasPrev       bool
	prevGrid      [DirtyGridRows * DirtyGridCols]uint8
	lumaThreshold uint8
	maxStallSteps int
	stallCount    int
}

// NewDirtyGridTracker creates a thread-safe 64x36 dirty-grid tracker with stall-loop circuit breaker.
func NewDirtyGridTracker(lumaThreshold uint8, maxStallSteps int) *DirtyGridTracker {
	if lumaThreshold == 0 {
		lumaThreshold = 12
	}
	if maxStallSteps <= 0 {
		maxStallSteps = 2
	}
	return &DirtyGridTracker{
		lumaThreshold: lumaThreshold,
		maxStallSteps: maxStallSteps,
	}
}

// Reset clears previous frame state and stall counters (called on new session/task).
func (t *DirtyGridTracker) Reset() {
	t.mu.Lock()
	t.hasPrev = false
	t.stallCount = 0
	t.mu.Unlock()
}

// ObserveGrid compares grid against the previous grid and updates consecutive stall count.
func (t *DirtyGridTracker) ObserveGrid(grid [DirtyGridRows * DirtyGridCols]uint8) GridDiffResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.hasPrev {
		t.prevGrid = grid
		t.hasPrev = true
		t.stallCount = 0
		return GridDiffResult{
			IsBaseline:   true,
			ChangedCells: 0,
			TotalCells:   DirtyGridRows * DirtyGridCols,
			ChangedRatio: 0,
		}
	}
	res := DiffLumaGrids(t.prevGrid, grid, t.lumaThreshold)
	t.prevGrid = grid
	if res.ChangedCells == 0 {
		t.stallCount++
	} else {
		t.stallCount = 0
	}
	res.StallCount = t.stallCount
	res.LoopBroken = t.stallCount >= t.maxStallSteps
	return res
}

// DoneEvidence captures deterministic post-action evidence for verifying a model's "done" claim.
type DoneEvidence struct {
	BeforeWindow domain.WindowIdentity
	AfterWindow  domain.WindowIdentity
	PixelDiff    GridDiffResult
	AXChanged    bool
	ReadOnlyTask bool // Pure Q&A / explanation tasks without OS mutations are allowed with 0 screen delta.
}

// DoneVerdict reports whether a model's completion claim is backed by real observed change.
type DoneVerdict struct {
	Accepted bool
	Reason   string
}

// VerifyDoneClaim enforces BOT-HARI-01's anti-hallucination Done Verifier invariant:
// for any action-bearing task, a "completed" claim is REJECTED unless at least one deterministic
// signal (pixel dirty cells > 0, foreground window/title changed, or AX state changed) corroborates it.
func VerifyDoneClaim(ev DoneEvidence) DoneVerdict {
	if ev.ReadOnlyTask {
		return DoneVerdict{Accepted: true, Reason: "read_only_tutor_response"}
	}
	if !ev.PixelDiff.IsBaseline && ev.PixelDiff.ChangedCells > 0 {
		return DoneVerdict{Accepted: true, Reason: "pixel_delta_verified"}
	}
	if ev.AXChanged {
		return DoneVerdict{Accepted: true, Reason: "ax_state_verified"}
	}
	if ev.BeforeWindow.WindowID != ev.AfterWindow.WindowID ||
		ev.BeforeWindow.AppID != ev.AfterWindow.AppID ||
		ev.BeforeWindow.Title != ev.AfterWindow.Title ||
		ev.BeforeWindow.PID != ev.AfterWindow.PID ||
		ev.BeforeWindow.ProcessStartUnixNano != ev.AfterWindow.ProcessStartUnixNano {
		return DoneVerdict{Accepted: true, Reason: "window_focus_verified"}
	}
	return DoneVerdict{
		Accepted: false,
		Reason:   "done_rejected_no_observed_change",
	}
}
