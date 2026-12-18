package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/domain"
)

func TestV030SettingsSymmetryProfileSwitchPrefixGuardAndHostClear(t *testing.T) {
	cfg := config.ApplyProfile(config.DefaultConfig(), config.ProfileLocalPrivacy)
	st := NewSettingsState(ui.NewSignal(LangEN), cfg, false, nil)

	built, err := st.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig after NewSettingsState(ProfileLocalPrivacy): %v", err)
	}
	if built.Profile != config.ProfileLocalPrivacy || !built.Provider.DisableThinking || !built.Speech.STTEnabled || !built.Grounding.Enabled {
		t.Fatalf("v0.3.0 fields lost in BuildConfig symmetry: %+v", built)
	}

	// Switching Custom preset to a different host MUST NOT delete persisted OS credentials during
	// preview (Codex P1-1), must immediately stop showing the old key as active, and MUST clear the
	// stale credential when host reconciliation runs on Save Changes (ZCode P2-4 / Codex P0-2).
	clearedKey := config.SecretKey("")
	st.OnClearKey = func(k config.SecretKey) error {
		clearedKey = k
		return nil
	}
	st.KeyConfigured.Set(true)
	st.ApplyCustomPreset(CustomModelPreset{
		ID:       "deepseek",
		Label:    "DeepSeek",
		Protocol: config.CustomProtocolOpenAI,
		BaseURL:  "https://api.deepseek.com/v1",
		Model:    "deepseek-chat",
	})
	if clearedKey != "" || st.KeyConfigured.Get() {
		t.Fatalf("expected preview preset switch to defer deletion while clearing active status, cleared=%q configured=%v", clearedKey, st.KeyConfigured.Get())
	}
	built2, err := st.BuildConfig()
	if err != nil {
		t.Fatalf("BuildConfig after DeepSeek preset: %v", err)
	}
	if err := st.ReconcileHostBoundSecrets(built2); err != nil {
		t.Fatalf("ReconcileHostBoundSecrets: %v", err)
	}
	if clearedKey != config.SecretKeyCustomAPIKey {
		t.Fatalf("expected stale custom key cleared on Save reconciliation, cleared=%q", clearedKey)
	}

	// Anti-footgun API key prefix check blocks saving Anthropic key under OpenAI provider.
	st.Provider.Set(string(config.ProviderOpenAI))
	st.KeyDraft.Set("sk-ant-api03-wrong-vendor")
	saved := false
	st.OnSaveKey = func(config.SecretKey, []byte) error {
		saved = true
		return nil
	}
	if err := st.SaveAPIKeyFromDraft(); err == nil || saved {
		t.Fatalf("expected prefix mismatch to block save, err=%v saved=%v", err, saved)
	}
}

func TestV030BuildDecisionRouterOpenAIAndJev(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/decisions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"decisions": []map[string]any{
					{"name": "route", "value": "guide", "confidence": 0.91},
				},
			})
		case "/api/v1/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]string{"content": `{"route":{"value":"guide","confidence":0.89}}`}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	secrets := config.NewMemorySecretStore()
	_ = secrets.Set(config.SecretKeyDecisionOpenAIAPIKey, []byte("sk-proj-test"))
	_ = secrets.Set(config.SecretKeyDecisionJevAPIKey, []byte("sk-or-v1-test"))

	q := []decision.Question{{
		Name:         "route",
		Kind:         decision.KindChoice,
		Instructions: "pick route",
		Choices:      []decision.ChoiceOption{{Value: "guide"}, {Value: "act"}},
	}}
	obs := &domain.ObservationSnapshot{
		ObservationID: "obs-v030",
		Epoch:         1,
		ActiveWindow:  domain.WindowIdentity{AppID: "com.example.App", Title: "Editor", Integrity: domain.IntegrityMedium},
	}

	oaRouter, err := BuildDecisionRouter(config.DecisionConfig{
		Strategy:    config.DecisionStrategyHybrid,
		Backend:     config.DecisionBackendOpenAI,
		OpenAIURL:   srv.URL + "/v1",
		OpenAIModel: "gpt-6-luna",
	}, secrets)
	if err != nil {
		t.Fatalf("BuildDecisionRouter(OpenAI): %v", err)
	}
	ans, err := oaRouter.Decide(context.Background(), obs, q)
	if err != nil || ans["route"].Choice == nil || *ans["route"].Choice != "guide" {
		t.Fatalf("OpenAI decisions router failed: ans=%+v err=%v", ans, err)
	}

	jevRouter, err := BuildDecisionRouter(config.DecisionConfig{
		Strategy: config.DecisionStrategyHybrid,
		Backend:  config.DecisionBackendJev,
		JevURL:   srv.URL + "/api/v1",
		JevModel: "typesafe/jev-1.14",
	}, secrets)
	if err != nil {
		t.Fatalf("BuildDecisionRouter(Jev): %v", err)
	}
	ans2, err := jevRouter.Decide(context.Background(), obs, q)
	if err != nil || ans2["route"].Choice == nil || *ans2["route"].Choice != "guide" {
		t.Fatalf("Jev router failed: ans=%+v err=%v", ans2, err)
	}
}
