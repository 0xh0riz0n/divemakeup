package config

import (
	"errors"
	"testing"
)

func TestV030BackwardCompatibilityWithV026ConfigJSON(t *testing.T) {
	// Exact v0.2.6 JSON lacking profile, grounding, speech, fallback, and new decision/planner fields.
	v026JSON := []byte(`{
		"schema_version": 1,
		"provider": {
			"active": "openai",
			"qwen_region": "cn",
			"qwen_model": "qwen3.8-omni-flash-realtime",
			"gemini_model": "gemini-4-live",
			"openai_model": "gpt-realtime"
		},
		"decision": {
			"strategy": "local_first",
			"backend": "local"
		},
		"share": {
			"default_share_mode": 1,
			"authorized_display_ids": ["disp-1"],
			"include_secondary_tile": false
		},
		"audio": {
			"mic_enabled": true,
			"hands_free_enabled": false,
			"max_toggle_ptt_duration_sec": 45,
			"chime_enabled": true
		},
		"privacy": {
			"protect_terminals": true,
			"max_jpeg_bytes": 196608
		},
		"budget": {
			"max_session_minutes": 60,
			"soft_cost_warning_usd": 1.0,
			"hard_cost_limit_usd": 5.0
		},
		"ui": {
			"language": "zh",
			"theme": "light"
		}
	}`)
	cfg, err := ParseStrictJSON(v026JSON)
	if err != nil {
		t.Fatalf("v0.2.6 config must remain 100%% compatible under schema v1: %v", err)
	}
	if cfg.Grounding.EffectiveMode() != GroundingModeVLMOnly {
		t.Fatalf("expected default grounding mode vlm_only, got %q", cfg.Grounding.EffectiveMode())
	}
	if cfg.Decision.EffectiveVerifyMode() != VerifyModeOSOnly {
		t.Fatalf("expected default verify mode os_only, got %q", cfg.Decision.EffectiveVerifyMode())
	}
	if cfg.Provider.AllowOllamaRemote {
		t.Fatal("AllowOllamaRemote must default to false (fail-closed)")
	}
}

func TestV030ProfilesGroundingSpeechValidationAndPrefixGuard(t *testing.T) {
	base := DefaultConfig()
	for _, pid := range []ProfileID{ProfileLocalPrivacy, ProfileHybridValue, ProfileCloudFlagship, ProfileOfflineTutor} {
		cfg := ApplyProfile(base, pid)
		if err := cfg.Validate(); err != nil {
			t.Fatalf("ApplyProfile(%q) produced invalid config: %v", pid, err)
		}
	}

	// Pi P1-8: ax_only MUST be rejected before Phase 2 native AX support lands.
	axCfg := DefaultConfig()
	axCfg.Grounding.Enabled = true
	axCfg.Grounding.Mode = GroundingModeAXOnly
	if err := axCfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for ax_only before Phase 2, got %v", err)
	}

	// local_whisper MUST reject remote URLs.
	sttCfg := DefaultConfig()
	sttCfg.Speech.STTEnabled = true
	sttCfg.Speech.STTProvider = SpeechSTTLocalWhisper
	sttCfg.Speech.STTBaseURL = "https://remote.example.com/v1"
	if err := sttCfg.Validate(); !errors.Is(err, ErrDisallowedEndpoint) {
		t.Fatalf("expected ErrDisallowedEndpoint for non-loopback local_whisper, got %v", err)
	}

	// OpenRouter Realtime & OpenAI Responses WS are rejected fail-closed until full transport wiring (Pi P2-2).
	orCfg := DefaultConfig()
	orCfg.Provider.Active = ProviderGemini
	orCfg.Provider.OpenRouterRealtime = true
	if err := orCfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for unimplemented OpenRouterRealtime, got %v", err)
	}
	wsCfg := DefaultConfig()
	wsCfg.Provider.Active = ProviderOpenAI
	wsCfg.Provider.OpenAIResponsesWS = true
	if err := wsCfg.Validate(); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for unimplemented OpenAIResponsesWS, got %v", err)
	}

	// Anti-footgun API key prefix check (zero secret echo).
	if m := CheckAPIKeyPrefix("openai", []byte("sk-ant-api03-dummy")); m == nil || m.DetectedVendor != "anthropic" {
		t.Fatalf("expected anthropic mismatch for openai, got %+v", m)
	}
	if m := CheckAPIKeyPrefix("anthropic", []byte("sk-ant-api03-dummy")); m != nil {
		t.Fatalf("valid anthropic prefix should pass, got %+v", m)
	}
	if m := CheckAPIKeyPrefix("qwen", []byte("AIzaSyDummyKey123456")); m == nil || m.DetectedVendor != "google" {
		t.Fatalf("expected google mismatch for qwen, got %+v", m)
	}

	// New inline secret keys must be rejected by ParseStrictJSON.
	if _, err := ParseStrictJSON([]byte(`{"schema_version":1,"stt_path_token":"deadbeef"}`)); !errors.Is(err, ErrInlineSecretForbidden) {
		t.Fatalf("expected ErrInlineSecretForbidden for stt_path_token, got %v", err)
	}
}
