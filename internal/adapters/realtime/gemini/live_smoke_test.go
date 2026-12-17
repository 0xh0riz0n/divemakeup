package gemini

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

// TestGeminiLiveSmokeHandshakeAndTextTurn is an OPTIONAL live cloud integration test gated by
// DIVEMAKEUP_LIVE_GEMINI_API_KEY (and optional DIVEMAKEUP_LIVE_GEMINI_MODEL). It is skipped by default
// during offline CI/gates, bounds the ENTIRE receive loop to ctx.Done(), and NEVER prints credentials.
func TestGeminiLiveSmokeHandshakeAndTextTurn(t *testing.T) {
	apiKey := strings.TrimSpace(os.Getenv("DIVEMAKEUP_LIVE_GEMINI_API_KEY"))
	if apiKey == "" {
		t.Skip("DIVEMAKEUP_LIVE_GEMINI_API_KEY not set; skipping optional live Gemini Live smoke test")
	}

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderGemini
	if m := strings.TrimSpace(os.Getenv("DIVEMAKEUP_LIVE_GEMINI_MODEL")); m != "" {
		cfg.Provider.GeminiModel = m
	}

	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-live-gemini-smoke",
		Epoch:           1,
		PinnedDisplayID: "disp-main",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy failed: %v", err)
	}

	secrets := config.NewMemorySecretStore()
	if err := secrets.Set(config.SecretKeyGeminiAPIKey, []byte(apiKey)); err != nil {
		t.Fatal("failed to load live API key into memory store")
	}

	prov, err := NewProvider(Options{
		Secrets:          secrets,
		DialTimeout:      20 * time.Second,
		HandshakeTimeout: 15 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewProvider failed: %v", err)
	}
	defer func() { _ = prov.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()

	if err := prov.Connect(ctx, pol); err != nil {
		t.Fatalf("live Gemini Connect failed: %v", err)
	}

	select {
	case ev, ok := <-prov.Events():
		if !ok || ev.Kind != realtime.EventSessionReady {
			t.Fatalf("expected EventSessionReady, got kind=%q ok=%v", ev.Kind, ok)
		}
	case <-ctx.Done():
		t.Fatalf("overall smoke timeout waiting for EventSessionReady: %v", ctx.Err())
	}

	if err := prov.SubmitTurn(ctx, realtime.TurnInput{
		SessionID: pol.SessionID(),
		Epoch:     1,
		TurnID:    "live-turn-1",
		Text:      "Say hello in one short sentence without calling any tools.",
	}); err != nil {
		t.Fatalf("live SubmitTurn failed: %v", err)
	}

	var gotAudioBytes int
	var gotTranscript bool
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("overall smoke timeout before turn completion: %v", ctx.Err())
		case ev, ok := <-prov.Events():
			if !ok {
				t.Fatal("live Gemini event stream closed before turn completion")
			}
			switch ev.Kind {
			case realtime.EventAudioDelta:
				gotAudioBytes += len(ev.AudioPCM16)
			case realtime.EventTranscriptDelta, realtime.EventTranscriptDone:
				if strings.TrimSpace(ev.Text) != "" {
					gotTranscript = true
				}
			case realtime.EventError:
				t.Fatalf("live Gemini turn returned error code=%q", ev.ReasonCode)
			case realtime.EventDisconnected:
				t.Fatalf("live Gemini disconnected early reason=%q", ev.ReasonCode)
			case realtime.EventTurnComplete:
				if gotAudioBytes == 0 && !gotTranscript {
					t.Fatal("live Gemini turn completed with neither audio nor transcript output")
				}
				return
			}
		}
	}
}
