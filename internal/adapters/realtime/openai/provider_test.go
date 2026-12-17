package openai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestOpenAIRealtimeConnectTurnAnnotationsAndCancel(t *testing.T) {
	var gotAuth, gotBeta string
	gotSessionUpdate := make(chan map[string]any, 1)
	gotFuncOutput := make(chan string, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotBeta = r.Header.Get("OpenAI-Beta")
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		ctx := r.Context()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.created","session":{"id":"sess_1"}}`))

		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var ev map[string]any
			if json.Unmarshal(data, &ev) != nil {
				continue
			}
			switch ev["type"] {
			case "session.update":
				select {
				case gotSessionUpdate <- ev:
				default:
				}
			case "conversation.item.create":
				if item, ok := ev["item"].(map[string]any); ok && item["type"] == "function_call_output" {
					if out, ok := item["output"].(string); ok {
						select {
						case gotFuncOutput <- out:
						default:
						}
					}
				}
			case "response.create":
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.audio_transcript.delta","response_id":"resp_1","delta":"Click the blue button."}`))
				pcmB64 := base64.StdEncoding.EncodeToString([]byte{1, 2, 3, 4})
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.audio.delta","response_id":"resp_1","delta":"`+pcmB64+`"}`))
				args := `{"observation_id":"obs-1","space":"frame_px","annotations":[{"op":"circle","points":[{"x":120,"y":240}],"radius":24,"color":"#3566F0"}]}`
				fnMsg, _ := json.Marshal(map[string]any{
					"type":        "response.function_call_arguments.done",
					"response_id": "resp_1",
					"name":        AnnotateScreenToolName,
					"call_id":     "call_1",
					"arguments":   args,
				})
				_ = conn.Write(ctx, websocket.MessageText, fnMsg)
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.done","response":{"id":"resp_1","usage":{"input_tokens":120,"output_tokens":45}}}`))
			}
		}
	}))
	defer srv.Close()

	secrets := config.NewMemorySecretStore()
	if err := secrets.Set(config.SecretKeyOpenAIAPIKey, []byte("sk-openai-test-canary")); err != nil {
		t.Fatalf("Set secret: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI
	cfg.Provider.OpenAIModel = "gpt-realtime"
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-oai-1",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	prov, err := NewProvider(Options{
		Secrets:     secrets,
		testDialURL: wsURL,
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()

	if !prov.Capabilities().SupportsAudioOutput || !prov.Capabilities().SupportsStructuredAnnotations {
		t.Fatalf("unexpected capabilities: %+v", prov.Capabilities())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := prov.Connect(ctx, pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if gotAuth != "Bearer sk-openai-test-canary" || gotBeta != "realtime=v1" {
		t.Fatalf("unexpected headers: auth=%q beta=%q", gotAuth, gotBeta)
	}

	select {
	case su := <-gotSessionUpdate:
		sess := su["session"].(map[string]any)
		if sess["turn_detection"] != nil {
			t.Fatalf("expected manual turn_detection: null, got %v", sess["turn_detection"])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for session.update")
	}

	obs := &domain.ObservationSnapshot{
		ObservationID:   "obs-1",
		DisplayRevision: 1,
		TargetRevision:  1,
		Layout: domain.CompositionLayout{
			EncodedSize: domain.Size{Width: 1280, Height: 720},
			Tiles:       []domain.DisplayTransform{{DisplayID: "disp-1"}},
		},
		EncodedJPEG: []byte{0xff, 0xd8, 0xff, 0xd9},
	}
	if err := prov.SubmitTurn(ctx, realtime.TurnInput{
		SessionID:   pol.SessionID(),
		Epoch:       1,
		TurnID:      "turn-1",
		Text:        "Where do I click?",
		Observation: obs,
	}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	var gotText, gotAudio, gotAnnot, gotDone bool
	deadline := time.After(3 * time.Second)
	for !gotDone {
		select {
		case ev, ok := <-prov.Events():
			if !ok {
				t.Fatal("event channel closed prematurely")
			}
			switch ev.Kind {
			case realtime.EventTranscriptDelta:
				if strings.Contains(ev.Text, "blue button") {
					gotText = true
				}
			case realtime.EventAudioDelta:
				if len(ev.AudioPCM16) == 4 {
					gotAudio = true
				}
			case realtime.EventAnnotationBatch:
				if len(ev.Annotations) == 1 && ev.Annotations[0].Op == dsl.AnnotCircle {
					gotAnnot = true
				}
			case realtime.EventTurnComplete:
				gotDone = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for events: text=%v audio=%v annot=%v done=%v", gotText, gotAudio, gotAnnot, gotDone)
		}
	}
	if !gotText || !gotAudio || !gotAnnot {
		t.Fatalf("missing expected realtime events: text=%v audio=%v annot=%v", gotText, gotAudio, gotAnnot)
	}

	select {
	case out := <-gotFuncOutput:
		if !strings.Contains(out, `"ok":true`) {
			t.Fatalf("expected ok function_call_output, got %s", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected function_call_output acknowledgment")
	}

	// CancelTurn advances revoked epoch so stale SubmitTurn is rejected.
	if err := prov.CancelTurn(ctx, 1, 2); err != nil {
		t.Fatalf("CancelTurn: %v", err)
	}
	if err := prov.SubmitTurn(ctx, realtime.TurnInput{Epoch: 1, TurnID: "stale"}); err != ErrEpochRevoked {
		t.Fatalf("expected ErrEpochRevoked for epoch 1, got %v", err)
	}
}

func TestOpenAIRealtimeAuthFailureRedactsSecret(t *testing.T) {
	const canary = "sk-secret-never-leak-9911"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "invalid api key "+canary, http.StatusUnauthorized)
	}))
	defer srv.Close()

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyOpenAIAPIKey, []byte(canary))

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-401",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	prov, err := NewProvider(Options{
		Secrets:     secrets,
		testDialURL: "ws" + strings.TrimPrefix(srv.URL, "http"),
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()

	err = prov.Connect(context.Background(), pol)
	if err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("expected unauthorized error, got %v", err)
	}
	if strings.Contains(err.Error(), canary) {
		t.Fatal("error leaked secret canary")
	}
}
