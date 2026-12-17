package control

import (
	"bytes"
	"context"
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestEmergencyStopNeverBlocksOnFullControlChannel(t *testing.T) {
	ec := domain.NewEpochController()
	sm := NewStateMachine(ec.Current())
	sm.SetControl(ControlExecuting)
	sm.SetApproval(ApprovalPending)
	sm.SetMedia(MediaListening)

	bus := NewEventBus(ec, sm, 2, 1)
	// Saturate controlCh completely.
	if err := bus.EmitControl(context.Background(), ControlEvent{Kind: EventProposal, Epoch: ec.Current()}); err != nil {
		t.Fatalf("fill controlCh: %v", err)
	}

	// Publish a frame and audio for epoch 1 before emergency stop.
	bus.PublishFrame(domain.ObservationSnapshot{ObservationID: "old-f", Epoch: 1, EncodedJPEG: []byte{1, 2, 3}})
	if err := bus.PushAudioForEpoch(1, []byte{9, 9}); err != nil {
		t.Fatalf("PushAudioForEpoch: %v", err)
	}

	var hookCalled atomic.Bool
	bus.SetEmergencyStopHook(func(domain.RevocationReason, string) {
		hookCalled.Store(true)
	})

	// Use timeout to detect deadlock rather than flaky microsecond wall-clock checks.
	done := make(chan domain.EpochEvent, 1)
	go func() {
		done <- bus.TriggerEmergencyStop(domain.RevokeHumanTakeover, "physical mouse move")
	}()

	var ev domain.EpochEvent
	select {
	case ev = <-done:
	case <-time.After(time.Second):
		t.Fatal("emergency stop blocked on full control channel")
	}

	if ev.NewEpoch != 2 {
		t.Fatalf("expected epoch 2, got %d", ev.NewEpoch)
	}
	if !hookCalled.Load() {
		t.Fatal("expected emergency stop hook to run")
	}
	snap := sm.Snapshot()
	if snap.Control != ControlSuspended || snap.Approval != ApprovalExpired || snap.Media != MediaMuted {
		t.Fatalf("unexpected orthogonal state after revoke (MediaListening must become MediaMuted): %+v", snap)
	}

	// Stale frame from revoked epoch 1 MUST NOT be accepted after revoke.
	bus.PublishFrame(domain.ObservationSnapshot{ObservationID: "stale-f", Epoch: 1})
	bus.PublishFrame(domain.ObservationSnapshot{ObservationID: "fresh-f", Epoch: 2})
	gotFrame, err := bus.WaitValidFrame(context.Background())
	if err != nil || gotFrame.ObservationID != "fresh-f" {
		t.Fatalf("expected fresh-f for epoch 2, got obs=%q epoch=%d err=%v", gotFrame.ObservationID, gotFrame.Epoch, err)
	}

	// Stale audio from epoch 1 was drained; epoch 2 chunk is delivered.
	if err := bus.PushAudioForEpoch(2, []byte{4, 5}); err != nil {
		t.Fatalf("push epoch 2 audio: %v", err)
	}
	gotAudio, err := bus.WaitValidAudio(context.Background())
	if err != nil || gotAudio.Epoch != 2 || !bytes.Equal(gotAudio.PCM, []byte{4, 5}) {
		t.Fatalf("expected epoch 2 audio (len=2), got epoch=%d len=%d err=%v", gotAudio.Epoch, len(gotAudio.PCM), err)
	}
}

func TestStateMachineHealthUnsafeAndEpochGuards(t *testing.T) {
	sm := NewStateMachine(1)
	sm.SetHealth(HealthUnsafe)
	if sm.SetControl(ControlExecuting) {
		t.Fatal("SetControl(ControlExecuting) MUST be blocked while HealthUnsafe")
	}
	if sm.SetControl(ControlArmed) {
		t.Fatal("SetControl(ControlArmed) MUST be blocked while HealthUnsafe")
	}

	sm.SetHealth(HealthHealthy)
	if !sm.SetControlForEpoch(1, ControlExecuting) {
		t.Fatal("expected SetControlForEpoch(1) to succeed")
	}
	sm.OnEpochRevoked(2)
	// Stale epoch callback MUST NOT overwrite epoch 2 state.
	if sm.SetControlForEpoch(1, ControlExecuting) {
		t.Fatal("stale epoch 1 callback must not mutate epoch 2 state")
	}
	if sm.SetMediaForEpoch(1, MediaSpeaking) {
		t.Fatal("stale epoch 1 media callback must not mutate epoch 2 state")
	}
	if sm.Snapshot().Control != ControlSuspended || sm.Snapshot().Media != MediaMuted {
		t.Fatalf("unexpected state: %+v", sm.Snapshot())
	}
}

func TestSessionBudgetValidationOverflowReserveAndRotation(t *testing.T) {
	now := time.Now()
	clock := func() time.Time { return now }

	limits := DefaultGeminiLiveLimits()
	limits.SlidingContextWindow = false // Exercise hard non-sliding token ceiling in this reservation test.
	limits.MaxInputTokens = 100
	limits.MaxEstimatedCostUSD = 1.0
	b := NewSessionBudgetWithClock(limits, clock)

	// Reject negative, NaN, and Inf deltas.
	if err := b.RecordTokens(-1, 0, 0); !errors.Is(err, ErrInvalidBudgetDelta) {
		t.Fatalf("expected ErrInvalidBudgetDelta for negative tokens, got %v", err)
	}
	if err := b.RecordTokens(0, 0, math.NaN()); !errors.Is(err, ErrInvalidBudgetDelta) {
		t.Fatalf("expected ErrInvalidBudgetDelta for NaN cost, got %v", err)
	}
	if err := b.RecordMedia(math.Inf(1), 0, 0); !errors.Is(err, ErrInvalidBudgetDelta) {
		t.Fatalf("expected ErrInvalidBudgetDelta for Inf audio, got %v", err)
	}
	if err := b.RecordMedia(0, 0, -5); !errors.Is(err, ErrInvalidBudgetDelta) {
		t.Fatalf("expected ErrInvalidBudgetDelta for negative frames, got %v", err)
	}

	// Atomic Reserve prevents concurrent overspend past 100 tokens.
	var okCount atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := b.Reserve(60, 0, 0.2); err == nil {
				okCount.Add(1)
			}
		}()
	}
	wg.Wait()
	if okCount.Load() != 1 {
		t.Fatalf("expected exactly 1 reservation of 60 tokens within limit 100, got %d", okCount.Load())
	}

	// Connection rotation resets independently of session start time.
	now = now.Add(9*time.Minute + 30*time.Second)
	if !b.NeedsConnectionRotation(1 * time.Minute) {
		t.Fatal("expected connection rotation needed near 10m Gemini limit")
	}
	b.MarkConnectionRotated()
	if b.NeedsConnectionRotation(1 * time.Minute) {
		t.Fatal("connection rotation should NOT still be requested immediately after rotation")
	}

	// Integer overflow triggers exhaustion cleanly.
	b2 := NewSessionBudget(BudgetLimits{MaxInputTokens: math.MaxInt64})
	_ = b2.RecordTokens(math.MaxInt64-10, 0, 0)
	if err := b2.RecordTokens(100, 0, 0); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("expected ErrBudgetExhausted on int64 overflow, got %v", err)
	}
}

func TestLatestSlotDeepCopyAndAudioByteCaps(t *testing.T) {
	ec := domain.NewEpochController()
	bus := NewEventBus(ec, nil, 4, 4)
	bus.maxAudioTotalByte = 8

	raw := []byte{1, 2, 3, 4}
	bus.PublishFrame(domain.ObservationSnapshot{ObservationID: "f1", Epoch: 1, EncodedJPEG: raw})
	raw[0] = 99 // Mutating caller buffer must not mutate published frame.

	got, err := bus.WaitValidFrame(context.Background())
	if err != nil || len(got.EncodedJPEG) != 4 || got.EncodedJPEG[0] != 1 {
		t.Fatalf("frame JPEG was not cloned: len=%d err=%v", len(got.EncodedJPEG), err)
	}

	// Audio byte cap enforced even when queue slot count has room.
	if err := bus.PushAudioForEpoch(1, []byte{1, 2, 3, 4, 5}); err != nil {
		t.Fatalf("first audio chunk failed: %v", err)
	}
	if err := bus.PushAudioForEpoch(1, []byte{6, 7, 8, 9}); !errors.Is(err, ErrAudioOverflow) {
		t.Fatalf("expected ErrAudioOverflow when total bytes exceed cap, got %v", err)
	}
}

func TestEventBusRejectsZeroEpochAndPreservesFIFOOnDrain(t *testing.T) {
	ec := domain.NewEpochController()
	bus := NewEventBus(ec, nil, 8, 4)

	// Zero-epoch frames and audio MUST be discarded (even when no EpochController were attached).
	bus.PublishFrame(domain.ObservationSnapshot{ObservationID: "zero-f", Epoch: 0, EncodedJPEG: []byte{1}})
	bus.PublishFrame(domain.ObservationSnapshot{ObservationID: "valid-f", Epoch: 1, EncodedJPEG: []byte{2}})
	gotF, err := bus.WaitValidFrame(context.Background())
	if err != nil || gotF.ObservationID != "valid-f" {
		t.Fatalf("expected valid-f after zero-epoch drop, got obs=%q epoch=%d err=%v", gotF.ObservationID, gotF.Epoch, err)
	}

	if err := bus.PushAudioForEpoch(0, []byte{0}); err != nil {
		t.Fatalf("zero-epoch audio drop returned unexpected err: %v", err)
	}

	// Enqueue stale epoch-1 chunks, revoke to epoch 2 without clearing queue first, enqueue ordered
	// epoch-2 chunks [A, B, C], then call DrainStaleAudio and verify strict FIFO preservation with zero drops.
	if err := bus.PushAudioForEpoch(1, []byte{'1'}); err != nil {
		t.Fatalf("push stale 1: %v", err)
	}
	if err := bus.PushAudioForEpoch(1, []byte{'2'}); err != nil {
		t.Fatalf("push stale 2: %v", err)
	}
	ec.Revoke(domain.RevokeEscPause, "advance epoch to 2")
	for _, b := range [][]byte{{'A'}, {'B'}, {'C'}} {
		if err := bus.PushAudioForEpoch(2, b); err != nil {
			t.Fatalf("push epoch 2 chunk: %v", err)
		}
	}
	bus.DrainStaleAudio()

	for _, want := range []byte{'A', 'B', 'C'} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		got, err := bus.WaitValidAudio(ctx)
		cancel()
		if err != nil || got.Epoch != 2 || len(got.PCM) != 1 || got.PCM[0] != want {
			t.Fatalf("FIFO order broken after DrainStaleAudio: want epoch=2 len=1 byte match=%v, got epoch=%d len=%d err=%v",
				len(got.PCM) == 1 && got.PCM[0] == want, got.Epoch, len(got.PCM), err)
		}
	}

	// Lower-epoch frame MUST NOT overwrite a higher-epoch frame already in LatestSlot,
	// and ClearIf preserves frames belonging to the new epoch.
	busNoEC := NewEventBus(nil, nil, 4, 4)
	busNoEC.PublishFrame(domain.ObservationSnapshot{ObservationID: "epoch-3", Epoch: 3, EncodedJPEG: []byte{3}})
	busNoEC.PublishFrame(domain.ObservationSnapshot{ObservationID: "delayed-epoch-2", Epoch: 2, EncodedJPEG: []byte{2}})
	busNoEC.Frames().ClearIf(func(cur domain.ObservationSnapshot) bool { return cur.Epoch < 3 })
	gotNewest, err := busNoEC.WaitValidFrame(context.Background())
	if err != nil || gotNewest.ObservationID != "epoch-3" || gotNewest.Epoch != 3 {
		t.Fatalf("delayed lower-epoch frame overwrote or cleared epoch-3 frame: obs=%q epoch=%d err=%v",
			gotNewest.ObservationID, gotNewest.Epoch, err)
	}
}

func TestStateMachineConcurrentRace(t *testing.T) {
	ec := domain.NewEpochController()
	sm := NewStateMachine(ec.Current())
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				sm.SetConnection(ConnReady)
				sm.SetMedia(MediaListening)
				sm.SetHealth(HealthHealthy)
				_ = sm.Snapshot()
				ev := ec.Revoke(domain.RevokeEscPause, "race test")
				sm.OnEpochRevoked(ev.NewEpoch)
			}
		}()
	}
	wg.Wait()
}
