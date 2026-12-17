package custom

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/media/speech"
)

func TestCustomSTTAndTTSAndDisableThinking(t *testing.T) {
	var sawThinkFalse bool
	var sawTranscribedPrompt bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/audio/transcriptions"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"text":"guide me to preferences"}`))
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if v, ok := body["think"].(bool); ok && !v {
				sawThinkFalse = true
			}
			raw, _ := json.Marshal(body["messages"])
			if strings.Contains(string(raw), "guide me to preferences") {
				sawTranscribedPrompt = true
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Click Settings on the left."}}],"usage":{"prompt_tokens":10,"completion_tokens":6}}`))
		case strings.HasSuffix(r.URL.Path, "/audio/speech"):
			_, _ = w.Write([]byte{0x10, 0x00, 0x20, 0x00, 0x30, 0x00})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	stt, err := speech.NewSTTClient(speech.STTConfig{BaseURL: srv.URL + "/v1", Model: "whisper-1"})
	if err != nil {
		t.Fatalf("NewSTTClient: %v", err)
	}
	defer stt.Close()
	tts, err := speech.NewTTSClient(speech.TTSConfig{BaseURL: srv.URL + "/v1", Model: "kokoro", Voice: "alloy"})
	if err != nil {
		t.Fatalf("NewTTSClient: %v", err)
	}
	defer tts.Close()

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolOpenAI
	cfg.Provider.CustomBaseURL = srv.URL + "/v1"
	cfg.Provider.CustomModel = "qwen3:8b"
	cfg.Provider.DisableThinking = true
	policy, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-v030",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	p, err := NewProvider(Options{
		Secrets:         config.NewMemorySecretStore(),
		DisableThinking: true,
		ReasoningEffort: "none",
		STT:             stt,
		TTS:             tts,
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = p.Close() }()

	if !p.Capabilities().SupportsAudioInput || !p.Capabilities().SupportsAudioOutput {
		t.Fatalf("expected STT+TTS custom provider to advertise audio input & output, got %+v", p.Capabilities())
	}
	if err := p.Connect(context.Background(), policy); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	// Drain EventSessionReady
	<-p.Events()

	if err := p.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID:  "sess-v030",
		Epoch:      1,
		TurnID:     "t-audio-1",
		AudioPCM16: [][]byte{make([]byte, 3200)},
	}); err != nil {
		t.Fatalf("SubmitTurn with STT audio failed: %v", err)
	}

	var gotAudio, gotDone bool
	deadline := time.After(3 * time.Second)
	for !gotDone {
		select {
		case ev := <-p.Events():
			if ev.Kind == realtime.EventAudioDelta && len(ev.AudioPCM16) == 6 {
				gotAudio = true
			}
			if ev.Kind == realtime.EventTurnComplete {
				gotDone = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for custom STT+TTS turn completion")
		}
	}
	if !sawThinkFalse || !sawTranscribedPrompt || !gotAudio {
		t.Fatalf("assertions failed: thinkFalse=%v transcribed=%v gotAudio=%v", sawThinkFalse, sawTranscribedPrompt, gotAudio)
	}
}
