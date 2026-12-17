package tutor

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func makeFrame(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func TestGuideModeZeroCostProgression(t *testing.T) {
	gm := NewGuideModeController([]GuideStep{
		{Index: 0, Instruction: "Click Export", TargetRect: domain.Rect{X: 20, Y: 20, Width: 80, Height: 40}, MinPixelDelta: 0.05},
		{Index: 1, Instruction: "Choose PDF", ExpectedAXChange: "PDF Options"},
	})

	before := makeFrame(200, 120, color.RGBA{R: 50, G: 50, B: 50, A: 255})
	after := makeFrame(200, 120, color.RGBA{R: 50, G: 50, B: 50, A: 255})
	for y := 25; y < 55; y++ {
		for x := 25; x < 90; x++ {
			after.SetRGBA(x, y, color.RGBA{R: 220, G: 220, B: 220, A: 255})
		}
	}

	// Click outside target rect does not advance.
	outside := domain.Point{X: 180, Y: 100}
	if _, adv := gm.EvaluateLocalProgress(&outside, before, after, ""); adv {
		t.Fatalf("click outside target rect must not advance GuideMode")
	}

	// Click inside target rect + local pixel delta advances at $0 cloud cost!
	inside := domain.Point{X: 50, Y: 35}
	ev, adv := gm.EvaluateLocalProgress(&inside, before, after, "")
	if !adv || ev.CompletedIndex != 0 || ev.NextIndex != 1 || ev.AllDone || ev.CloudCallsUsed != 0 {
		t.Fatalf("unexpected step 0 advance: %+v adv=%v", ev, adv)
	}

	// Step 1 advances via local AX label match at $0 cloud cost!
	ev2, adv2 := gm.EvaluateLocalProgress(nil, nil, nil, "Export PDF Options Dialog")
	if !adv2 || !ev2.AllDone || ev2.CloudCallsUsed != 0 {
		t.Fatalf("unexpected step 1 completion: %+v adv=%v", ev2, adv2)
	}
}

func TestLocalWatcherZeroCostAndLiveSteeringEpochFencing(t *testing.T) {
	base := makeFrame(100, 100, color.RGBA{R: 30, G: 30, B: 30, A: 255})
	w := NewLocalWatcher(WatchCondition{
		Kind:          WatchROIChanged,
		ROI:           image.Rect(10, 10, 50, 50),
		MinDeltaRatio: 0.05,
	}, base)
	t0 := time.Now()
	if trig, _ := w.Observe(base, "", t0); trig {
		t.Fatalf("identical frame must not trigger WatchROIChanged")
	}
	changed := makeFrame(100, 100, color.RGBA{R: 30, G: 30, B: 30, A: 255})
	for y := 15; y < 40; y++ {
		for x := 15; x < 40; x++ {
			changed.SetRGBA(x, y, color.RGBA{R: 250, G: 250, B: 250, A: 255})
		}
	}
	if trig, _ := w.Observe(changed, "", t0.Add(time.Second)); !trig || w.FramesChecked() != 2 {
		t.Fatalf("ROI change must trigger LocalWatcher cleanly")
	}

	// ReplanCheck triggers when >2% of screen mutates.
	if replan, ratio := ShouldTriggerReplanCheck(base, changed, 0.02); !replan || ratio <= 0.02 {
		t.Fatalf("expected replan trigger for >2%% change, got replan=%v ratio=%v", replan, ratio)
	}

	// LiveSteeringQueue discards stale-epoch notes fail-safe.
	q := NewLiveSteeringQueue(4)
	q.Push(1, "stale note from epoch 1")
	q.Push(2, "switch to dark chart")
	notes := q.DrainForEpoch(2)
	if len(notes) != 1 || notes[0].Text != "switch to dark chart" {
		t.Fatalf("expected only epoch-2 steering note, got %+v", notes)
	}
}
