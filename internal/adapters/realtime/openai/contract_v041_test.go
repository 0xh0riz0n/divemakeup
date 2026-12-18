package openai

import (
	"context"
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

func TestV041GPTRealtime21FullContractVisionTextToolDisconnectAndZeroSecretEcho(t *testing.T) {
	// 1. Verify model capability catalog classifies gpt-realtime-2.1 and unsupported GLM video FC accurately.
	capMeta, ok := config.LookupModelCapability("gpt-realtime-2.1")
	if !ok {
		t.Fatal("expected gpt-realtime-2.1 in KnownRealtimeCatalog")
	}
	if capMeta.TypedTextInput != config.CapSupported || capMeta.FunctionCalling != config.CapSupported ||
		capMeta.ScreenVision != config.CapSupported || capMeta.AudioInOut != config.CapSupported {
		t.Fatalf("unexpected gpt-realtime-2.1 capability metadata: %+v", capMeta)
	}
	glmMeta, ok := config.LookupModelCapability("glm-realtime-flash")
	if !ok || glmMeta.FunctionCalling != config.CapUnsupported || glmMeta.VideoFCWarning == "" {
		t.Fatalf("expected GLM video FC unsupported warning, got %+v ok=%v", glmMeta, ok)
	}
	unkMeta, ok := config.LookupModelCapability("custom-unknown-realtime-v9")
	if ok || unkMeta.FunctionCalling != config.CapUnknown {
		t.Fatalf("expected unknown model to default to CapUnknown, got %+v ok=%v", unkMeta, ok)
	}

	const testSecret = "sk-v041-supersecret-never-echo-99999"
	var sawModelQuery, sawSessionUpdate, sawPointerInSchema, sawImageFrame, sawUserText bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("model") == "gpt-realtime-2.1" {
			sawModelQuery = true
		}
		if r.Header.Get("Authorization") != "Bearer "+testSecret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.created","session":{"id":"sess_rt21"}}`))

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
				sawSessionUpdate = true
				if strings.Contains(string(data), `"pointer"`) {
					sawPointerInSchema = true
				}
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.updated","session":{"id":"sess_rt21","type":"realtime"}}`))
			case "conversation.item.create":
				item, _ := ev["item"].(map[string]any)
				content, _ := item["content"].([]any)
				for _, c := range content {
					cm, _ := c.(map[string]any)
					if cm["type"] == "input_image" {
						sawImageFrame = true
					}
					if cm["type"] == "input_text" {
						sawUserText = true
					}
				}
			case "response.create":
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.created","response":{"id":"resp_rt21","metadata":{"dive_turn_id":"turn-rt21"}}}`))
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.output_audio_transcript.delta","response_id":"resp_rt21","delta":"Click the Export button."}`))
				args := `{"observation_id":"obs-rt21","space":"frame_px","annotations":[{"op":"pointer","id":"p1","points":[{"x":420,"y":310}],"color":"blue"}]}`
				fnMsg, _ := json.Marshal(map[string]any{
					"type":        "response.function_call_arguments.done",
					"response_id": "resp_rt21",
					"name":        AnnotateScreenToolName,
					"call_id":     "call_ptr",
					"arguments":   args,
				})
				_ = conn.Write(ctx, websocket.MessageText, fnMsg)
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.done","response":{"id":"resp_rt21","status":"completed","usage":{"input_tokens":120,"output_tokens":34}}}`))
			}
		}
	}))
	defer srv.Close()

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyOpenAIAPIKey, []byte(testSecret))
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI
	cfg.Provider.OpenAIModel = "gpt-realtime-2.1"
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-rt21",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	prov, err := NewProvider(Options{
		Secrets:     secrets,
		testDialURL: "ws" + strings.TrimPrefix(srv.URL, "http") + "?model=gpt-realtime-2.1",
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := prov.Connect(ctx, pol); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	obs := &domain.ObservationSnapshot{
		ObservationID:   "obs-rt21",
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
		TurnID:      "turn-rt21",
		Text:        "Point to Export",
		Observation: obs,
	}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	var gotText string
	var gotPtr bool
	var gotDone bool
	deadline := time.After(3 * time.Second)
	for !gotDone {
		select {
		case ev := <-prov.Events():
			errStr := ""
			if ev.Err != nil {
				errStr = ev.Err.Error()
			}
			if strings.Contains(ev.Text, testSecret) || strings.Contains(ev.ReasonCode, testSecret) || strings.Contains(errStr, testSecret) {
				t.Fatalf("SECRET LEAK in event: %+v", ev)
			}
			switch ev.Kind {
			case realtime.EventTranscriptDelta:
				gotText += ev.Text
			case realtime.EventAnnotationBatch:
				for _, cmd := range ev.Annotations {
					if cmd.Op == dsl.AnnotPointer && cmd.ID == "p1" && cmd.Points[0] == (domain.Point{X: 420, Y: 310}) {
						gotPtr = true
					}
				}
			case realtime.EventTurnComplete:
				gotDone = true
			case realtime.EventError:
				t.Fatalf("unexpected error event: %+v", ev)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for gpt-realtime-2.1 turn completion (text=%q ptr=%v)", gotText, gotPtr)
		}
	}

	if !sawModelQuery || !sawSessionUpdate || !sawPointerInSchema || !sawImageFrame || !sawUserText {
		t.Fatalf("missing contract stages: model=%v sessionUpdate=%v pointerSchema=%v image=%v text=%v", sawModelQuery, sawSessionUpdate, sawPointerInSchema, sawImageFrame, sawUserText)
	}
	if !strings.Contains(gotText, "Export") || !gotPtr {
		t.Fatalf("expected text + pointer annotation, got text=%q ptr=%v", gotText, gotPtr)
	}
	if err := prov.Close(); err != nil {
		t.Fatalf("graceful Close failed: %v", err)
	}
}
