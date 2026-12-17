package custom

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestCustomOpenAICompatLoopbackVisionAndAnnotations(t *testing.T) {
	var sawImage bool
	var sawAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		if r.URL.Path == "/v1/models" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"qwen2.5vl:7b"}]}`))
			return
		}
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		rawBody, _ := json.Marshal(body)
		if strings.Contains(string(rawBody), "data:image/jpeg;base64,") {
			sawImage = true
		}
		reply := "Look at the top-left export button.\n```dive-annotations\n{\"observation_id\":\"obs-c1\",\"space\":\"frame_px\",\"annotations\":[{\"op\":\"rect\",\"points\":[{\"x\":10,\"y\":20},{\"x\":120,\"y\":70}],\"color\":\"#3566F0\"}]}\n```"
		resp := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": reply}},
			},
			"usage": map[string]any{"prompt_tokens": 210, "completion_tokens": 55},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	baseURL := srv.URL + "/v1"

	// Loopback Ollama/LM Studio allows empty API key!
	lat, err := ProbeConnection(context.Background(), config.CustomProtocolOpenAI, baseURL, "qwen2.5vl:7b", nil)
	if err != nil {
		t.Fatalf("ProbeConnection loopback empty key failed: %v", err)
	}
	if lat < 0 {
		t.Fatalf("invalid latency %v", lat)
	}

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolOpenAI
	cfg.Provider.CustomBaseURL = baseURL
	cfg.Provider.CustomModel = "qwen2.5vl:7b"

	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-custom-1",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}
	if !pol.CustomAPIKeyOptional() {
		t.Fatal("expected CustomAPIKeyOptional=true for loopback endpoint")
	}

	prov, err := NewProvider(Options{Secrets: config.NewMemorySecretStore()})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	defer func() { _ = prov.Close() }()

	caps := prov.Capabilities()
	if caps.SupportsAudioOutput || caps.SupportsContinuousVideo || !caps.SupportsOnDemandTurnImage || !caps.SupportsStructuredAnnotations {
		t.Fatalf("unexpected custom capabilities (must be honest): %+v", caps)
	}

	if err := prov.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect loopback without key: %v", err)
	}

	obs := &domain.ObservationSnapshot{
		ObservationID:   "obs-c1",
		DisplayRevision: 1,
		TargetRevision:  1,
		Layout: domain.CompositionLayout{
			EncodedSize: domain.Size{Width: 1280, Height: 720},
			Tiles:       []domain.DisplayTransform{{DisplayID: "disp-1"}},
		},
		EncodedJPEG: []byte{0xff, 0xd8, 0xff, 0xd9},
	}
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{
		SessionID:   pol.SessionID(),
		Epoch:       1,
		TurnID:      "turn-1",
		Text:        "Where is export?",
		Observation: obs,
	}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	var gotCleanText, gotAnnot, gotComplete bool
	deadline := time.After(3 * time.Second)
	for !gotComplete {
		select {
		case ev := <-prov.Events():
			switch ev.Kind {
			case realtime.EventTranscriptDone:
				if strings.Contains(ev.Text, "export button") && !strings.Contains(ev.Text, "dive-annotations") {
					gotCleanText = true
				}
			case realtime.EventAnnotationBatch:
				if len(ev.Annotations) == 1 && ev.Annotations[0].Op == dsl.AnnotRect {
					gotAnnot = true
				}
			case realtime.EventTurnComplete:
				gotComplete = true
			case realtime.EventError:
				t.Fatalf("unexpected EventError: %v", ev.Err)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for custom turn events")
		}
	}
	if !sawImage || sawAuth != "" || !gotCleanText || !gotAnnot {
		t.Fatalf("unexpected results: sawImage=%v sawAuth=%q cleanText=%v annot=%v", sawImage, sawAuth, gotCleanText, gotAnnot)
	}
}

func TestCustomAnthropicCompatAndProbeFallback(t *testing.T) {
	var sawAPIKey, sawVersion string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAPIKey = r.Header.Get("x-api-key")
		sawVersion = r.Header.Get("anthropic-version")
		if r.URL.Path == "/v1/models" {
			http.NotFound(w, r) // Force fallback to POST /v1/messages!
			return
		}
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"Click Save on the right."}],"usage":{"input_tokens":80,"output_tokens":12}}`))
	}))
	defer srv.Close()

	baseURL := srv.URL + "/v1"
	if _, err := ProbeConnection(context.Background(), config.CustomProtocolAnthropic, baseURL, "claude-sonnet-4-6", []byte("sk-ant-test")); err != nil {
		t.Fatalf("Anthropic fallback probe failed: %v", err)
	}
	if sawAPIKey != "sk-ant-test" || sawVersion != anthropicAPIVersion {
		t.Fatalf("unexpected anthropic headers: key=%q ver=%q", sawAPIKey, sawVersion)
	}

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyCustomAPIKey, []byte("sk-ant-test"))

	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolAnthropic
	cfg.Provider.CustomBaseURL = baseURL
	cfg.Provider.CustomModel = "claude-sonnet-4-6"
	pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
		Config:          cfg,
		SessionID:       "sess-ant-1",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy: %v", err)
	}

	prov, _ := NewProvider(Options{Secrets: secrets})
	defer func() { _ = prov.Close() }()
	if err := prov.Connect(context.Background(), pol); err != nil {
		t.Fatalf("Connect anthropic: %v", err)
	}
	if err := prov.SubmitTurn(context.Background(), realtime.TurnInput{Epoch: 1, TurnID: "t1", Text: "Help"}); err != nil {
		t.Fatalf("SubmitTurn anthropic: %v", err)
	}

	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-prov.Events():
			if ev.Kind == realtime.EventTranscriptDone && strings.Contains(ev.Text, "Click Save") {
				return
			}
			if ev.Kind == realtime.EventError {
				t.Fatalf("unexpected error: %v", ev.Err)
			}
		case <-deadline:
			t.Fatal("timed out waiting for anthropic reply")
		}
	}
}

func TestCustomEndpointSecurityGuards(t *testing.T) {
	// Plain HTTP to remote host MUST be rejected fail-closed.
	if _, err := ProbeConnection(context.Background(), config.CustomProtocolOpenAI, "http://api.example.com/v1", "m1", []byte("sk-1")); !errors.Is(err, config.ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint for remote http://, got %v", err)
	}
	// Remote HTTPS without API key MUST fail closed with ErrSecretNotFound.
	if _, err := ProbeConnection(context.Background(), config.CustomProtocolOpenAI, "https://api.example.com/v1", "m1", nil); !errors.Is(err, config.ErrSecretNotFound) {
		t.Fatalf("expected ErrSecretNotFound for remote https without key, got %v", err)
	}
}
