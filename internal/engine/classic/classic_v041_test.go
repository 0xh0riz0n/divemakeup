package classic

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

func encodeTestJPEG(w, h int, bg color.RGBA, borderAccent color.RGBA, interiorBlock bool) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := bg
			if y < 6 { // outer <8% top bar (clock/menu bar)
				c = borderAccent
			}
			if interiorBlock && x >= w/3 && x <= 2*w/3 && y >= h/3 && y <= 2*h/3 {
				c = color.RGBA{R: 37, G: 99, B: 235, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
	return buf.Bytes()
}

type seqObserver struct {
	frames [][]byte
	idx    int
}

func (o *seqObserver) Displays(context.Context) ([]domain.DisplayInfo, error) { return nil, nil }
func (o *seqObserver) ActiveWindow(context.Context, int) (domain.WindowIdentity, error) {
	return domain.WindowIdentity{}, nil
}
func (o *seqObserver) Capture(_ context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	var frame []byte
	if len(o.frames) > 0 {
		i := o.idx
		if i >= len(o.frames) {
			i = len(o.frames) - 1
		}
		frame = o.frames[i]
		o.idx++
	}
	return domain.ObservationSnapshot{
		ObservationID: "obs",
		SessionID:     req.SessionID,
		Epoch:         req.Epoch,
		EncodedJPEG:   frame,
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "win-1",
			AppID:                "com.example.app",
			Title:                "Work",
			PID:                  101,
			ProcessStartUnixNano: 1000,
			Integrity:            domain.IntegrityMedium,
		},
	}, nil
}

type seqPlanner struct {
	decisions []PlanDecision
	seenHints []string
	idx       int
}

func (p *seqPlanner) Name() string { return "seq-planner" }
func (p *seqPlanner) Plan(_ context.Context, req PlanRequest) (PlanDecision, error) {
	p.seenHints = append(p.seenHints, req.AdvisoryHint)
	i := p.idx
	if i >= len(p.decisions) {
		i = len(p.decisions) - 1
	}
	p.idx++
	return p.decisions[i], nil
}

type outcomeProposer struct {
	outcome domain.Outcome
	calls   int
}

func (p *outcomeProposer) Propose(_ context.Context, prop domain.ActionProposal) (domain.ActionResult, error) {
	p.calls++
	return domain.ActionResult{
		ActionID: prop.ActionID,
		Epoch:    prop.Epoch,
		Outcome:  p.outcome,
	}, nil
}

func TestV041ClarificationRefusalBreakerUnchangedScreenAndCheckpointResume(t *testing.T) {
	t.Run("ClarificationPauseProducesSafeCheckpoint", func(t *testing.T) {
		proposer := &outcomeProposer{outcome: domain.OutcomeVerified}
		planner := &seqPlanner{
			decisions: []PlanDecision{
				{ClarifyQuestion: "Should I export as CSV or PDF?", Summary: "Need format"},
			},
		}
		eng, err := NewEngine(Config{
			SessionID: "sess-c1",
			ShareMode: domain.ShareFollowActive,
			Observer:  &seqObserver{},
			Proposer:  proposer,
			Planner:   planner,
		})
		if err != nil {
			t.Fatalf("NewEngine: %v", err)
		}
		res, err := eng.Run(context.Background(), "task-1", "Export report", 1)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != RunPausedClarification || res.ClarifyQuestion != "Should I export as CSV or PDF?" || proposer.calls != 0 {
			t.Fatalf("unexpected clarification result: %+v calls=%d", res, proposer.calls)
		}
		if err := res.Checkpoint.ValidateForResume(); err != nil {
			t.Fatalf("clarification checkpoint should be safe to resume: %v", err)
		}
	})

	t.Run("ThreeConsecutiveUnsubmittedRefusalsTripCircuitBreaker", func(t *testing.T) {
		proposer := &outcomeProposer{outcome: domain.OutcomeVerified}
		planner := &seqPlanner{
			decisions: []PlanDecision{
				{Refused: true, Summary: "unsure 1"},
				{Refused: true, Summary: "unsure 2"},
				{Refused: true, Summary: "unsure 3"},
			},
		}
		eng, _ := NewEngine(Config{
			SessionID:              "sess-c2",
			ShareMode:              domain.ShareFollowActive,
			MaxConsecutiveRefusals: 3,
			Observer:               &seqObserver{},
			Proposer:               proposer,
			Planner:                planner,
		})
		res, err := eng.Run(context.Background(), "task-2", "Do task", 1)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != RunPausedConsecutiveRefusals || proposer.calls != 0 {
			t.Fatalf("expected RunPausedConsecutiveRefusals with 0 OS proposals, got %+v calls=%d", res, proposer.calls)
		}
	})

	t.Run("InteriorMaskedUnchangedScreenIgnoresTopBarClockAndPausesAfterVerifiedSteps", func(t *testing.T) {
		// Frame 0 and Frame 1 differ ONLY in top 6px clock bar (<8% margin) -> interior is unchanged!
		f0 := encodeTestJPEG(200, 160, color.RGBA{R: 240, G: 240, B: 245, A: 255}, color.RGBA{R: 10, G: 10, B: 10, A: 255}, false)
		f1 := encodeTestJPEG(200, 160, color.RGBA{R: 240, G: 240, B: 245, A: 255}, color.RGBA{R: 250, G: 20, B: 20, A: 255}, false)
		f2 := encodeTestJPEG(200, 160, color.RGBA{R: 240, G: 240, B: 245, A: 255}, color.RGBA{R: 20, G: 250, B: 20, A: 255}, false)

		proposer := &outcomeProposer{outcome: domain.OutcomeVerified}
		clickAct := &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 100, Y: 80}, Summary: "Click Refresh"}
		planner := &seqPlanner{
			decisions: []PlanDecision{
				{Action: clickAct, Summary: "Step 1"},
				{Action: clickAct, Summary: "Step 2"},
				{Action: clickAct, Summary: "Step 3"},
			},
		}
		eng, _ := NewEngine(Config{
			SessionID:            "sess-c3",
			ShareMode:            domain.ShareFollowActive,
			UnchangedScreenLimit: 2,
			Observer:             &seqObserver{frames: [][]byte{f0, f1, f2}},
			Proposer:             proposer,
			Planner:              planner,
		})
		res, err := eng.Run(context.Background(), "task-3", "Refresh list", 1)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if res.Status != RunPausedUnchangedScreen {
			t.Fatalf("expected RunPausedUnchangedScreen, got %+v", res)
		}
		if len(planner.seenHints) < 2 || !strings.Contains(planner.seenHints[1], "unchanged") {
			t.Fatalf("expected advisory hint on second turn before pausing, got hints=%v", planner.seenHints)
		}

		// Verify real interior mutation resets unchanged counter!
		fChanged := encodeTestJPEG(200, 160, color.RGBA{R: 240, G: 240, B: 245, A: 255}, color.RGBA{R: 10, G: 10, B: 10, A: 255}, true)
		planner2 := &seqPlanner{
			decisions: []PlanDecision{
				{Action: clickAct, Summary: "Step 1"},
				{Done: true, Summary: "Finished after UI updated"},
			},
		}
		eng2, _ := NewEngine(Config{
			SessionID:            "sess-c3b",
			ShareMode:            domain.ShareFollowActive,
			UnchangedScreenLimit: 2,
			Observer:             &seqObserver{frames: [][]byte{f0, fChanged}},
			Proposer:             &outcomeProposer{outcome: domain.OutcomeVerified},
			Planner:              planner2,
		})
		res2, err := eng2.Run(context.Background(), "task-3b", "Open panel", 1)
		if err != nil || res2.Status != RunCompleted {
			t.Fatalf("expected completion on real interior screen change, got %+v err=%v", res2, err)
		}
	})

	t.Run("CheckpointResumeFailsClosedOnAmbiguousOrUnverifiedStepsAndResumesSafeState", func(t *testing.T) {
		// 1. OutcomeSubmitted without PostVerifier pauses unverified AND marks checkpoint unsafe!
		engUnver, _ := NewEngine(Config{
			SessionID: "sess-c4",
			ShareMode: domain.ShareFollowActive,
			Observer:  &seqObserver{},
			Proposer:  &outcomeProposer{outcome: domain.OutcomeSubmitted},
			Planner:   &seqPlanner{decisions: []PlanDecision{{Action: &domain.Action{Kind: domain.ActionMove}}}},
		})
		resUnver, err := engUnver.Run(context.Background(), "task-4", "Move cursor", 1)
		if err != nil || resUnver.Status != RunPausedUnverified {
			t.Fatalf("expected RunPausedUnverified, got %+v err=%v", resUnver, err)
		}
		if _, rErr := engUnver.ResumeFromCheckpoint(context.Background(), resUnver.Checkpoint, 2); !errors.Is(rErr, ErrCheckpointAmbiguousPending) {
			t.Fatalf("expected ErrCheckpointAmbiguousPending on unverified checkpoint, got %v", rErr)
		}

		// Even if caller tampers SafeToResume=true, transcript scan MUST still fail closed!
		tampered := resUnver.Checkpoint
		tampered.HasAmbiguousPending = false
		tampered.SafeToResume = true
		if _, rErr := engUnver.ResumeFromCheckpoint(context.Background(), tampered, 2); !errors.Is(rErr, ErrCheckpointAmbiguousPending) {
			t.Fatalf("tampered unverified checkpoint MUST still fail closed, got %v", rErr)
		}

		// 2. Safe checkpoint after verified step resumes cleanly at NextSeq=2!
		engSafe, _ := NewEngine(Config{
			SessionID: "sess-c5",
			ShareMode: domain.ShareFollowActive,
			MaxSteps:  1,
			Observer:  &seqObserver{},
			Proposer:  &outcomeProposer{outcome: domain.OutcomeVerified},
			Planner:   &seqPlanner{decisions: []PlanDecision{{Action: &domain.Action{Kind: domain.ActionMove, Summary: "Move 1"}}}},
		})
		part1, err := engSafe.Run(context.Background(), "task-5", "Two step task", 1)
		if err != nil || part1.Status != RunPausedMaxSteps || part1.Checkpoint.NextSeq != 2 {
			t.Fatalf("expected safe max-steps checkpoint at NextSeq=2, got %+v err=%v", part1, err)
		}

		engResume, _ := NewEngine(Config{
			SessionID: "sess-c5",
			ShareMode: domain.ShareFollowActive,
			MaxSteps:  2,
			Observer:  &seqObserver{},
			Proposer:  &outcomeProposer{outcome: domain.OutcomeVerified},
			Planner:   &seqPlanner{decisions: []PlanDecision{{Done: true, Summary: "Completed after resume"}}},
		})
		part2, err := engResume.ResumeFromCheckpoint(context.Background(), part1.Checkpoint, 2)
		if err != nil || part2.Status != RunCompleted || len(part2.Transcript) != 1 {
			t.Fatalf("expected clean resume preserving prior transcript, got %+v err=%v", part2, err)
		}

		// 3. Pi Shard 2 P1-3: ValidateForResume fails closed on corrupt/empty outcome, unverified "verified", and regressed NextSeq!
		badCases := []CheckpointState{
			{TaskID: "t", Prompt: "p", NextSeq: 2, SafeToResume: true, Transcript: []StepTranscript{{Seq: 1, Outcome: ""}}},
			{TaskID: "t", Prompt: "p", NextSeq: 2, SafeToResume: true, Transcript: []StepTranscript{{Seq: 1, Outcome: "corrupt_state"}}},
			{TaskID: "t", Prompt: "p", NextSeq: 2, SafeToResume: true, Transcript: []StepTranscript{{Seq: 1, Outcome: "verified", Verified: false}}},
			{TaskID: "t", Prompt: "p", NextSeq: 1, SafeToResume: true, Transcript: []StepTranscript{{Seq: 1, Outcome: "verified", Verified: true}}},
		}
		for i, bc := range badCases {
			if err := bc.ValidateForResume(); !errors.Is(err, ErrCheckpointAmbiguousPending) {
				t.Fatalf("bad checkpoint[%d] MUST fail closed with ErrCheckpointAmbiguousPending, got %v", i, err)
			}
		}
	})

	t.Run("RefusalsDoNotGapSeqOrInflateStepsRunAndAXSnapshotTruncatedFailsClosed", func(t *testing.T) {
		proposer := &outcomeProposer{outcome: domain.OutcomeVerified}
		planner := &seqPlanner{
			decisions: []PlanDecision{
				{Refused: true, Summary: "unsure 1"},
				{Action: &domain.Action{Kind: domain.ActionMove, Summary: "Move 1"}, Summary: "Move 1"},
				{Done: true, Summary: "Done"},
			},
		}
		eng, _ := NewEngine(Config{
			SessionID: "sess-ref-seq",
			ShareMode: domain.ShareFollowActive,
			Observer:  &seqObserver{},
			Proposer:  proposer,
			Planner:   planner,
		})
		res, err := eng.Run(context.Background(), "task-seq", "Test seq", 1)
		if err != nil || res.Status != RunCompleted || res.StepsRun != 1 || len(res.Transcript) != 1 || res.Transcript[0].Seq != 1 || res.Transcript[0].ActionID != "task-seq-s001" {
			t.Fatalf("refusal must not inflate StepsRun or gap Seq: %+v err=%v", res, err)
		}

		// Pi Shard 2 P1-1 & P2-4: AXSnapshotFn truncated=true fails closed in ax_only AND populates Checkpoint!
		engAX, _ := NewEngine(Config{
			SessionID:     "sess-ax-trunc",
			ShareMode:     domain.ShareFollowActive,
			GroundingMode: "ax_only",
			AXSnapshotFn: func(context.Context, int) ([]grounding.Element, bool) {
				return []grounding.Element{{
					ID: "b1", Role: "Button", Name: "Save",
					Bounds: domain.Rect{X: 10, Y: 10, Width: 80, Height: 30}, Enabled: true,
				}}, true
			},
			Observer: &seqObserver{},
			Proposer: &outcomeProposer{outcome: domain.OutcomeVerified},
			Planner: &seqPlanner{decisions: []PlanDecision{
				{Action: &domain.Action{Kind: domain.ActionClick, Summary: "Save"}},
			}},
		})
		resAX, axErr := engAX.Run(context.Background(), "task-ax", "Click Save", 1)
		if axErr == nil || resAX.Status != RunPausedRejected || resAX.Checkpoint.TaskID != "task-ax" || !resAX.Checkpoint.SafeToResume {
			t.Fatalf("truncated ax_only must fail closed and populate safe Checkpoint: res=%+v err=%v", resAX, axErr)
		}
	})
}
