package qwen

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

// TestQwenLiveSmokeHandshakeAudioImageAndTool is an OPTIONAL live cloud integration test gated
// strictly behind DIVEMAKEUP_LIVE_QWEN_API_KEY and DIVEMAKEUP_LIVE_QWEN_WORKSPACE (skipped by default
// in CI/local runs; never prints API keys, workspace secrets, or raw upstream error text).
//
// Manual usage:
//
//	DIVEMAKEUP_LIVE_QWEN_API_KEY=... DIVEMAKEUP_LIVE_QWEN_WORKSPACE=... DIVEMAKEUP_LIVE_QWEN_REGION=cn \
//	  go test -v -run TestQwenLiveSmoke ./internal/adapters/realtime/qwen
func TestQwenLiveSmokeHandshakeAudioImageAndTool(t *testing.T) {
	apiKey := strings.TrimSpace(os.Getenv("DIVEMAKEUP_LIVE_QWEN_API_KEY"))
	workspaceID := strings.TrimSpace(os.Getenv("DIVEMAKEUP_LIVE_QWEN_WORKSPACE"))
	if apiKey == "" {
		t.Skip("DIVEMAKEUP_LIVE_QWEN_API_KEY not set; skipping optional live Qwen smoke test")
	}

	region := config.QwenRegion(strings.ToLower(strings.TrimSpace(os.Getenv("DIVEMAKEUP_LIVE_QWEN_REGION"))))
	if region == "" {
		region = config.QwenRegionCN
	}

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderQwen
	cfg.Provider.QwenRegion = region
	cfg.Provider.WorkspaceID = workspaceID
	if m := strings.TrimSpace(os.Getenv("DIVEMAKEUP_LIVE_QWEN_MODEL")); m != "" {
		cfg.Provider.QwenModel = m
	}

	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "live-smoke-qwen",
		Epoch:           1,
		PinnedDisplayID: tutor.SandboxFlyerDisplayID,
		MicAllowed:      false,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy failed for region=%s", region)
	}

	secrets := config.NewMemorySecretStore()
	if err := secrets.Set(config.SecretKeyQwenAPIKey, []byte(apiKey)); err != nil {
		t.Fatal("failed to store secret in memory store")
	}
	defer func() { _ = secrets.Delete(config.SecretKeyQwenAPIKey) }()

	prov, err := NewProvider(Options{
		Secrets:          secrets,
		DialTimeout:      15 * time.Second,
		HandshakeTimeout: 15 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewProvider failed: %v", err)
	}
	defer func() { _ = prov.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	if err := prov.Connect(ctx, pol); err != nil {
		t.Fatalf("Connect to verified region=%s failed: %v", region, err)
	}

	// Exercise the real audio-preamble + synthetic flyer JPEG + commit + committed + response.create flow.
	obs, err := tutor.BuildFlyerSyntheticObservation(tutor.FlyerObservationOptions{
		ObservationID:   "obs-live-smoke-1",
		SessionID:       pol.SessionID(),
		Epoch:           1,
		DisplayRevision: 1,
		TargetRevision:  1,
	})
	if err != nil {
		t.Fatalf("BuildFlyerSyntheticObservation failed: %v", err)
	}

	if err := prov.SubmitTurn(ctx, realtime.TurnInput{
		SessionID:   pol.SessionID(),
		Epoch:       1,
		TurnID:      "live-turn-1",
		Text:        "Briefly describe this flyer and call annotate_screen on one mistake.",
		Observation: &obs,
	}); err != nil {
		t.Fatalf("SubmitTurn failed: %v", err)
	}

	gotReady := false
	gotAnyContent := false
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for live Qwen reply (ready=%v content=%v)", gotReady, gotAnyContent)
		case ev, ok := <-prov.Events():
			if !ok {
				t.Fatalf("event channel closed early (ready=%v content=%v)", gotReady, gotAnyContent)
			}
			switch ev.Kind {
			case realtime.EventSessionReady:
				gotReady = true
			case realtime.EventTranscriptDelta, realtime.EventTranscriptDone, realtime.EventAudioDelta, realtime.EventAnnotationBatch:
				gotAnyContent = true
			case realtime.EventError:
				t.Fatalf("live Qwen server error reason=%s", ev.ReasonCode)
			case realtime.EventTurnComplete:
				if !gotReady || !gotAnyContent {
					t.Fatalf("turn completed without ready/content: ready=%v content=%v", gotReady, gotAnyContent)
				}
				return
			}
		}
	}
}
