package control

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestStopCoordinatorDeterministicOrderPhaseMatrixAndAsyncCancel(t *testing.T) {
	ec := domain.NewEpochController()
	sm := NewStateMachine(ec.Current())
	bus := NewEventBus(ec, sm, 8, 8)

	var mu sync.Mutex
	var callOrder []string
	blockCancel := make(chan struct{})
	cancelStarted := make(chan struct{}, 16)
	var playedReturn time.Duration = 420 * time.Millisecond

	hooks := StopHooks{
		ReadPlayedDuration: func() time.Duration {
			mu.Lock()
			callOrder = append(callOrder, "read_played")
			mu.Unlock()
			return playedReturn
		},
		CutInputs: func(mode StopMode, phase SessionPhase) {
			mu.Lock()
			callOrder = append(callOrder, "cut_inputs:"+string(mode)+":"+string(phase))
			mu.Unlock()
		},
		MuteAudio: func(newEpoch uint64) {
			mu.Lock()
			callOrder = append(callOrder, "mute_audio")
			mu.Unlock()
		},
		ClearOverlay: func(newEpoch uint64) {
			mu.Lock()
			callOrder = append(callOrder, "clear_overlay")
			mu.Unlock()
		},
		CancelProvider: func(prevEp, newEp uint64, mode StopMode) {
			select {
			case cancelStarted <- struct{}{}:
			default:
			}
			<-blockCancel
		},
	}

	sc := NewStopCoordinator(ec, sm, bus, hooks, time.Now)
	if !sc.StartSession(ec.Current()) || sc.Phase() != SessionPhaseActive {
		t.Fatalf("expected Active phase after StartSession, got %s", sc.Phase())
	}

	// Put state machine into speaking + pending approval and enqueue frame/audio for epoch 1.
	sm.SetMedia(MediaSpeaking)
	sm.SetApproval(ApprovalPending)
	bus.PublishFrame(domain.ObservationSnapshot{ObservationID: "f1", Epoch: 1, EncodedJPEG: []byte{1}})
	_ = bus.PushAudioForEpoch(1, []byte{1, 2})

	// 1. InterruptReply MUST finish synchronously even while CancelProvider blocks, run hooks in exact
	// order, capture played duration BEFORE mute, and transition to Paused.
	done := make(chan StopReport, 1)
	go func() {
		done <- sc.Stop(StopRequest{
			Source: StopSourceDoubleEsc,
			Mode:   StopModeInterruptReply,
			Detail: "double escape interrupt",
		})
	}()

	var rep StopReport
	select {
	case rep = <-done:
	case <-time.After(time.Second):
		t.Fatal("Stop() blocked on slow CancelProvider hook")
	}

	if rep.PrevEpoch != 1 || rep.NewEpoch != 2 || rep.ResultPhase != SessionPhasePaused || rep.PlayedBeforeStop != 420*time.Millisecond || !rep.ProviderCancelScheduled {
		t.Fatalf("unexpected interrupt report: %+v", rep)
	}
	wantOrder := []string{"read_played", "cut_inputs:interrupt_reply:paused", "mute_audio", "clear_overlay"}
	mu.Lock()
	gotOrder := slices.Clone(callOrder)
	mu.Unlock()
	if !slices.Equal(gotOrder, wantOrder) {
		t.Fatalf("stop hook execution order wrong: got %v want %v", gotOrder, wantOrder)
	}
	snap := sm.Snapshot()
	if snap.Media != MediaMuted || snap.Approval != ApprovalExpired || snap.Epoch != 2 {
		t.Fatalf("unexpected StateMachine after stop: %+v", snap)
	}

	// ResumeFromPause rejects stale epoch 1 and succeeds for fresh epoch 2.
	if sc.ResumeFromPause(1) {
		t.Fatal("ResumeFromPause must reject stale epoch 1")
	}
	if !sc.ResumeFromPause(2) || sc.Phase() != SessionPhaseActive {
		t.Fatalf("ResumeFromPause(2) failed, phase=%s", sc.Phase())
	}

	// 2. EndSession -> Stopped: MUST NOT resume via ResumeFromPause and MUST NOT downgrade to Paused!
	repEnd := sc.Stop(StopRequest{Source: StopSourceLiveBarButton, Mode: StopModeEndSession})
	if repEnd.ResultPhase != SessionPhaseStopped || sc.ResumeFromPause(repEnd.NewEpoch) {
		t.Fatalf("Stopped session must not auto-resume via ResumeFromPause: %+v", repEnd)
	}
	repAfterEnd := sc.Stop(StopRequest{Source: StopSourceNewPTT, Mode: StopModeInterruptReply})
	if repAfterEnd.ResultPhase != SessionPhaseStopped {
		t.Fatalf("InterruptReply must not downgrade Stopped to Paused, got %s", repAfterEnd.ResultPhase)
	}

	// 3. SafetyPause -> StoppedForSafety: neither ResumeFromPause nor EndSession may downgrade it.
	if !sc.StartSession(ec.Current()) {
		t.Fatal("explicit StartSession with current epoch should succeed")
	}
	repSafe := sc.Stop(StopRequest{Source: StopSourceSensitiveWindow, Mode: StopModeSafetyPause})
	if repSafe.ResultPhase != SessionPhaseStoppedForSafety || sc.ResumeFromPause(repSafe.NewEpoch) {
		t.Fatalf("expected sticky StoppedForSafety, got %+v", repSafe)
	}
	repEndAfterSafe := sc.Stop(StopRequest{Source: StopSourceTrayQuit, Mode: StopModeEndSession})
	if repEndAfterSafe.ResultPhase != SessionPhaseStoppedForSafety {
		t.Fatalf("EndSession must not downgrade StoppedForSafety, got %s", repEndAfterSafe.ResultPhase)
	}

	// Verify counters reflect every stop class cleanly.
	m := sc.Metrics()
	if m.EscInterruptCount != 1 || m.SteeringInterruptCount != 1 || m.SafetyStopCount != 1 || m.SessionEndCount != 2 || m.TotalStops != 5 {
		t.Fatalf("unexpected StopMetrics: %+v", m)
	}

	// 4. Re-entrant Stop() / Phase() / Metrics() inside CutInputs hook MUST NOT deadlock,
	// safety source MUST override InterruptReply mode, Idle interrupt MUST stay Idle,
	// and nil epochs with non-nil bus MUST derive shared epoch authority from bus.
	ec2 := domain.NewEpochController()
	sm2 := NewStateMachine(ec2.Current())
	bus2 := NewEventBus(ec2, sm2, 8, 8)
	var sc2 *StopCoordinator
	var reentrantRan atomic.Bool
	sc2 = NewStopCoordinator(nil, nil, bus2, StopHooks{
		CutInputs: func(mode StopMode, phase SessionPhase) {
			_ = sc2.Phase()
			_ = sc2.Metrics()
			if !reentrantRan.Swap(true) {
				sc2.Stop(StopRequest{Source: StopSourceSensitiveWindow, Mode: StopModeInterruptReply})
			}
		},
	}, time.Now)

	// Idle + InterruptReply MUST stay Idle (cannot enable ResumeFromPause without StartSession).
	// Here the re-entrant StopSourceSensitiveWindow escalates to StoppedForSafety without deadlocking!
	reDone := make(chan StopReport, 1)
	go func() {
		reDone <- sc2.Stop(StopRequest{Source: StopSourceDoubleEsc, Mode: StopModeInterruptReply})
	}()
	select {
	case <-reDone:
	case <-time.After(time.Second):
		t.Fatal("re-entrant Stop/Phase/Metrics inside hook deadlocked")
	}
	if sc2.Phase() != SessionPhaseStoppedForSafety {
		t.Fatalf("safety source must override InterruptReply into StoppedForSafety, got %s", sc2.Phase())
	}
	// Derived bus epochs: StartSession with bus2's current epoch MUST succeed!
	if !sc2.StartSession(bus2.Epochs().Current()) {
		t.Fatal("StopCoordinator derived from bus must share bus EpochController")
	}

	// Standalone Idle interrupt without safety trigger MUST stay Idle (never Paused).
	scIdle := NewStopCoordinator(domain.NewEpochController(), nil, nil, StopHooks{}, time.Now)
	repIdle := scIdle.Stop(StopRequest{Source: StopSourceDoubleEsc, Mode: StopModeInterruptReply})
	if repIdle.ResultPhase != SessionPhaseIdle || scIdle.ResumeFromPause(repIdle.NewEpoch) {
		t.Fatalf("InterruptReply from Idle must remain Idle and reject ResumeFromPause, got %+v", repIdle)
	}

	// Unblock async cancel goroutines and ensure clean join.
	close(blockCancel)
	sc.WaitAsyncCancels()
}

func TestStopCoordinatorAllSourcesAndConcurrentRace(t *testing.T) {
	ec := domain.NewEpochController()
	sm := NewStateMachine(ec.Current())
	bus := NewEventBus(ec, sm, 16, 16)

	var muteCount atomic.Int64
	var lastMutedEpoch atomic.Uint64
	sc := NewStopCoordinator(ec, sm, bus, StopHooks{
		MuteAudio: func(ep uint64) {
			muteCount.Add(1)
			lastMutedEpoch.Store(ep)
		},
	}, time.Now)

	sources := []StopSource{
		StopSourceLiveBarButton,
		StopSourceGlobalHotkey,
		StopSourceDoubleEsc,
		StopSourceNewPTT,
		StopSourceTrayQuit,
		StopSourceSensitiveWindow,
		StopSourceSelfPollution,
		StopSourcePermissionRevoked,
		StopSourceDisconnect,
		StopSourceBudgetExhausted,
		StopSourceHumanTakeover,
	}

	var wg sync.WaitGroup
	for _, src := range sources {
		wg.Add(1)
		go func(s StopSource) {
			defer wg.Done()
			sc.Stop(StopRequest{Source: s})
		}(src)
	}
	wg.Wait()
	sc.WaitAsyncCancels()

	if muteCount.Load() < 1 || lastMutedEpoch.Load() != ec.Current() {
		t.Fatalf("coalesced stops must end muted at final epoch %d: muteCount=%d lastMutedEpoch=%d",
			ec.Current(), muteCount.Load(), lastMutedEpoch.Load())
	}
	if sc.Phase() != SessionPhaseStoppedForSafety {
		t.Fatalf("highest safety severity must win across concurrent stops, got %s", sc.Phase())
	}
	if gotTotal := sc.Metrics().TotalStops; gotTotal != uint64(len(sources)) {
		t.Fatalf("expected TotalStops=%d, got %d", len(sources), gotTotal)
	}
	if ec.Current() < uint64(1+len(sources)) {
		t.Fatalf("expected monotonic epoch >= %d, got %d", 1+len(sources), ec.Current())
	}
}

func TestSessionBudgetThreeWaySplitAndResponseIDIdempotency(t *testing.T) {
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	limits := DefaultGeminiLiveLimits()
	limits.MaxInputTokens = 1000
	limits.SoftCostWarningUSD = 0.50
	limits.MaxEstimatedCostUSD = 1.50
	b := NewSessionBudgetWithClock(limits, clock)

	// 1. Sliding provider context window warns WITHOUT killing the session.
	applied, err := b.RecordResponseUsage("resp-1", 1200, 100, 0.60)
	if err != nil || !applied {
		t.Fatalf("RecordResponseUsage resp-1 under sliding window should warn not exhaust: applied=%v err=%v", applied, err)
	}
	u := b.Snapshot()
	if !u.ContextWindowWarning || !u.SoftCostWarning || u.Exhausted {
		t.Fatalf("expected ContextWindowWarning=true SoftCostWarning=true Exhausted=false, got %+v", u)
	}
	if u.ConfirmedCostUSD != 0.60 || u.EstimatedCostUSD != 0.60 {
		t.Fatalf("expected confirmed=estimated=0.60, got %+v", u)
	}

	// 2. Duplicate ResponseID MUST be idempotent (zero double billing!).
	appliedDup, err := b.RecordResponseUsage("resp-1", 1200, 100, 0.60)
	if err != nil || appliedDup {
		t.Fatalf("duplicate resp-1 must return applied=false err=nil, got applied=%v err=%v", appliedDup, err)
	}
	if got := b.Snapshot().ConfirmedCostUSD; got != 0.60 {
		t.Fatalf("duplicate resp-1 double-billed cost: got %.2f want 0.60", got)
	}

	// 3. Connection rotation resets ONLY ConnectionElapsed, preserving spend & ResponseID dedup!
	now = now.Add(9 * time.Minute)
	if !b.NeedsConnectionRotation(2 * time.Minute) {
		t.Fatal("expected NeedsConnectionRotation near 10m limit")
	}
	b.MarkConnectionRotated()
	uRot := b.Snapshot()
	if uRot.ConnectionElapsed != 0 || uRot.ConnectionRotations != 1 || uRot.ConfirmedCostUSD != 0.60 || uRot.SessionElapsed != 9*time.Minute {
		t.Fatalf("MarkConnectionRotated altered session spend or failed to reset connection timer: %+v", uRot)
	}
	// Duplicate resp-1 STILL deduplicated after reconnect!
	if appliedAfterRot, err := b.RecordResponseUsage("resp-1", 1200, 100, 0.60); err != nil || appliedAfterRot {
		t.Fatalf("resp-1 dedup lost after connection rotation: applied=%v err=%v", appliedAfterRot, err)
	}

	// 4. Empty responseID rejected; double-committing a reservation rejected; atomic
	// CommitReservationForResponse settles reservation AND deduplicates responseID in one step.
	if appliedEmpty, err := b.RecordResponseUsage("", 10, 10, 0.01); appliedEmpty || !errors.Is(err, ErrInvalidResponseID) {
		t.Fatalf("empty responseID must return ErrInvalidResponseID, got applied=%v err=%v", appliedEmpty, err)
	}
	resLive, err := b.Reserve(100, 50, 0.25)
	if err != nil {
		t.Fatalf("Reserve live: %v", err)
	}
	appliedRes, err := b.CommitReservationForResponse(resLive, "resp-res-1", 100, 50, 0.25)
	if !appliedRes || err != nil {
		t.Fatalf("CommitReservationForResponse: applied=%v err=%v", appliedRes, err)
	}
	// Re-committing same reservation MUST fail with ErrReservationNotFound (zero double count).
	if err := b.CommitReservation(resLive, 100, 50, 0.25); !errors.Is(err, ErrReservationNotFound) {
		t.Fatalf("expected ErrReservationNotFound on duplicate CommitReservation, got %v", err)
	}
	// Replaying resp-res-1 via RecordResponseUsage MUST be idempotent (applied=false, zero double count).
	if appliedDupRes, err := b.RecordResponseUsage("resp-res-1", 100, 50, 0.25); appliedDupRes || err != nil {
		t.Fatalf("expected idempotent no-op for resp-res-1, got applied=%v err=%v", appliedDupRes, err)
	}

	// 5. Crossing hard user spending limit exhausts session and blocks further paid requests.
	applied2, err := b.RecordResponseUsage("resp-2", 500, 100, 0.95)
	if !applied2 || !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("expected hard spending limit exhaustion on resp-2, got applied=%v err=%v", applied2, err)
	}
	if err := b.AllowPaidRequest(); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("AllowPaidRequest must fail closed after hard spend exhaustion, got %v", err)
	}
}
