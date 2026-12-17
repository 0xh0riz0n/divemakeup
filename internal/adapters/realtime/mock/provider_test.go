package mock

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

func buildMockPolicy(t *testing.T) config.SessionPolicy {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-mock-1",
		Epoch:           1,
		PinnedDisplayID: tutor.SandboxFlyerDisplayID,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy failed: %v", err)
	}
	return pol
}

func TestMockProviderDefaultFlyerScriptAndUsage(t *testing.T) {
	pol := buildMockPolicy(t)
	p := NewProvider(Options{})
	defer func() { _ = p.Close() }()

	if err := p.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}

	obs, err := tutor.BuildFlyerSyntheticObservation(tutor.FlyerObservationOptions{
		SessionID:       pol.SessionID(),
		Epoch:           1,
		DisplayRevision: 1,
		TargetRevision:  1,
	})
	if err != nil {
		t.Fatalf("BuildFlyerSyntheticObservation failed: %v", err)
	}

	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID:   pol.SessionID(),
		Epoch:       1,
		TurnID:      "turn-1",
		Text:        "Mark flyer mistakes",
		Observation: &obs,
	}); err != nil {
		t.Fatalf("SubmitTurn failed: %v", err)
	}

	var gotReady, gotDone, gotAudioDone, gotUsage, gotComplete bool
	var spaces []dsl.CoordSpace
	var audioChunks int
	deadline := time.After(3 * time.Second)
	for !gotComplete {
		select {
		case <-deadline:
			t.Fatal("timed out waiting for mock turn completion")
		case ev, ok := <-p.Events():
			if !ok {
				t.Fatal("events channel closed early")
			}
			switch ev.Kind {
			case realtime.EventSessionReady:
				gotReady = true
			case realtime.EventTranscriptDone:
				gotDone = true
			case realtime.EventAnnotationBatch:
				spaces = append(spaces, ev.AnnotationEnv.Space)
			case realtime.EventAudioDelta:
				if len(ev.AudioPCM16) > 0 {
					audioChunks++
				}
			case realtime.EventAudioDone:
				gotAudioDone = true
			case realtime.EventUsage:
				if ev.Usage != nil && ev.Usage.ResponseID == "mock-resp-turn-1" {
					gotUsage = true
				}
			case realtime.EventTurnComplete:
				gotComplete = true
			}
		}
	}

	if !gotReady || !gotDone || !gotAudioDone || !gotUsage {
		t.Fatalf("missing expected lifecycle events: ready=%v done=%v audioDone=%v usage=%v", gotReady, gotDone, gotAudioDone, gotUsage)
	}
	if audioChunks != 3 {
		t.Fatalf("expected 3 audio chunks, got %d", audioChunks)
	}
	if len(spaces) != 2 || spaces[0] != dsl.SpaceFramePx || spaces[1] != dsl.SpaceTileNorm {
		t.Fatalf("expected both SpaceFramePx and SpaceTileNorm batches, got %+v", spaces)
	}
}

func TestMockProviderCancelTurnPersistsRevokedEpochAndCloseIsRaceFree(t *testing.T) {
	pol := buildMockPolicy(t)
	p := NewProvider(Options{ChunkDelay: 40 * time.Millisecond})

	if err := p.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	<-p.Events()

	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(),
		Epoch:     1,
		TurnID:    "turn-slow",
		Text:      "Slow reply",
	}); err != nil {
		t.Fatalf("SubmitTurn failed: %v", err)
	}

	ev := <-p.Events()
	if ev.Kind != realtime.EventTranscriptDelta {
		t.Fatalf("expected transcript delta, got %s", ev.Kind)
	}
	if err := p.CancelTurn(context.Background(), 1, 2); err != nil {
		t.Fatalf("CancelTurn failed: %v", err)
	}

	// Persisted revocation MUST reject late SubmitTurn for revoked epoch 1 (Codex P0-02).
	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID: pol.SessionID(),
		Epoch:     1,
		TurnID:    "turn-revoked",
		Text:      "Must fail",
	}); !errors.Is(err, ErrEpochRevoked) {
		t.Fatalf("expected ErrEpochRevoked for late epoch-1 SubmitTurn, got %v", err)
	}

	if err := p.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	for rem := range p.Events() {
		if rem.Kind == realtime.EventTurnComplete {
			t.Fatal("cancelled turn unexpectedly emitted EventTurnComplete")
		}
	}
}

// Regression for Codex P1-06: concurrent Connect() and Close() must NEVER panic with send on closed channel.
func TestMockProviderConcurrentConnectAndCloseNeverPanics(t *testing.T) {
	pol := buildMockPolicy(t)
	for i := 0; i < 64; i++ {
		p := NewProvider(Options{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = p.Connect(context.Background(), pol)
		}()
		go func() {
			defer wg.Done()
			_ = p.Close()
		}()
		wg.Wait()
	}
}
