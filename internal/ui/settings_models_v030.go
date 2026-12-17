package ui

import (
	"net/url"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
)

// V030ModelSection modularizes all Phase 1 (v0.3.0) multi-tier model signals (Profile,
// L2 Grounding, Standalone STT/TTS, VerifyMode, DisableThinking, ReasoningEffort,
// OpenRouter Realtime, Realtime Text-Only, Planner CLI Bridge, and BaseURL host tracking)
// outside the monolithic SettingsState file (Pi P2-3 / ZCode P2-6).
type V030ModelSection struct {
	Profile            *ui.Signal[string]
	DisableThinking    *ui.Signal[bool]
	ReasoningEffort    *ui.Signal[string]
	OpenRouterRealtime *ui.Signal[bool]
	RealtimeTextOnly   *ui.Signal[bool]
	DecisionVerifyMode *ui.Signal[string]
	DecisionOpenAIURL  *ui.Signal[string]
	DecisionOpenAIMod  *ui.Signal[string]
	DecisionJevURL     *ui.Signal[string]
	DecisionJevMod     *ui.Signal[string]

	// L2 Grounding
	GroundingEnabled *ui.Signal[bool]
	GroundingMode    *ui.Signal[string]
	GroundingBaseURL *ui.Signal[string]
	GroundingModel   *ui.Signal[string]

	// Standalone Speech STT/TTS
	STTEnabled  *ui.Signal[bool]
	STTProvider *ui.Signal[string]
	STTBaseURL  *ui.Signal[string]
	STTModel    *ui.Signal[string]
	TTSEnabled  *ui.Signal[bool]
	TTSProvider *ui.Signal[string]
	TTSBaseURL  *ui.Signal[string]
	TTSModel    *ui.Signal[string]
	TTSVoice    *ui.Signal[string]

	// Planner CLI Bridge (ADR-0006, executed solely in cmd/dive-runtime)
	PlannerCLIBridge *ui.Signal[string]
	FallbackEnabled  *ui.Signal[bool]

	// Track last normalized BaseURL hosts so switching hosts clears stale credentials (ZCode P2-4).
	lastCustomHost  string
	lastPlannerHost string
}

// NewV030ModelSection creates reactive signals initialized from cfg.
func NewV030ModelSection(cfg config.Config) *V030ModelSection {
	sec := &V030ModelSection{
		Profile:            ui.NewSignal(string(cfg.Profile)),
		DisableThinking:    ui.NewSignal(cfg.Provider.DisableThinking),
		ReasoningEffort:    ui.NewSignal(cfg.Provider.ReasoningEffort),
		OpenRouterRealtime: ui.NewSignal(cfg.Provider.OpenRouterRealtime),
		RealtimeTextOnly:   ui.NewSignal(cfg.Speech.RealtimeTextOnly),
		DecisionVerifyMode: ui.NewSignal(string(cfg.Decision.EffectiveVerifyMode())),
		DecisionOpenAIURL:  ui.NewSignal(defaultIfEmpty(cfg.Decision.OpenAIURL, config.DefaultDecisionOpenAIURL)),
		DecisionOpenAIMod:  ui.NewSignal(defaultIfEmpty(cfg.Decision.OpenAIModel, config.DefaultDecisionOpenAIModel)),
		DecisionJevURL:     ui.NewSignal(defaultIfEmpty(cfg.Decision.JevURL, config.DefaultDecisionJevURL)),
		DecisionJevMod:     ui.NewSignal(defaultIfEmpty(cfg.Decision.JevModel, config.DefaultDecisionJevModel)),
		GroundingEnabled:   ui.NewSignal(cfg.Grounding.Enabled),
		GroundingMode:      ui.NewSignal(string(cfg.Grounding.EffectiveMode())),
		GroundingBaseURL:   ui.NewSignal(defaultIfEmpty(cfg.Grounding.BaseURL, config.DefaultGroundingBaseURL)),
		GroundingModel:     ui.NewSignal(defaultIfEmpty(cfg.Grounding.Model, config.DefaultGroundingModel)),
		STTEnabled:         ui.NewSignal(cfg.Speech.STTEnabled),
		STTProvider:        ui.NewSignal(string(cfg.Speech.EffectiveSTTProvider())),
		STTBaseURL:         ui.NewSignal(defaultIfEmpty(cfg.Speech.STTBaseURL, config.DefaultSTTBaseURL)),
		STTModel:           ui.NewSignal(defaultIfEmpty(cfg.Speech.STTModel, config.DefaultSTTModel)),
		TTSEnabled:         ui.NewSignal(cfg.Speech.TTSEnabled),
		TTSProvider:        ui.NewSignal(string(cfg.Speech.EffectiveTTSProvider())),
		TTSBaseURL:         ui.NewSignal(defaultIfEmpty(cfg.Speech.TTSBaseURL, config.DefaultTTSBaseURL)),
		TTSModel:           ui.NewSignal(defaultIfEmpty(cfg.Speech.TTSModel, config.DefaultTTSModel)),
		TTSVoice:           ui.NewSignal(defaultIfEmpty(cfg.Speech.TTSVoice, config.DefaultTTSVoice)),
		PlannerCLIBridge:   ui.NewSignal(string(cfg.Planner.CLIBridge)),
		FallbackEnabled:    ui.NewSignal(cfg.Fallback.Enabled),
		lastCustomHost:     normalizedHostFromURL(cfg.Provider.CustomBaseURL),
		lastPlannerHost:    normalizedHostFromURL(cfg.Planner.BaseURL),
	}
	return sec
}

func defaultIfEmpty(v, fallback string) string {
	if s := strings.TrimSpace(v); s != "" {
		return s
	}
	return fallback
}

func normalizedHostFromURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// SyncFromConfig updates all v0.3.0 signals symmetrically from cfg.
func (m *V030ModelSection) SyncFromConfig(cfg config.Config) {
	if m == nil {
		return
	}
	m.Profile.Set(string(cfg.Profile))
	m.DisableThinking.Set(cfg.Provider.DisableThinking)
	m.ReasoningEffort.Set(cfg.Provider.ReasoningEffort)
	m.OpenRouterRealtime.Set(cfg.Provider.OpenRouterRealtime)
	m.RealtimeTextOnly.Set(cfg.Speech.RealtimeTextOnly)
	m.DecisionVerifyMode.Set(string(cfg.Decision.EffectiveVerifyMode()))
	m.DecisionOpenAIURL.Set(defaultIfEmpty(cfg.Decision.OpenAIURL, config.DefaultDecisionOpenAIURL))
	m.DecisionOpenAIMod.Set(defaultIfEmpty(cfg.Decision.OpenAIModel, config.DefaultDecisionOpenAIModel))
	m.DecisionJevURL.Set(defaultIfEmpty(cfg.Decision.JevURL, config.DefaultDecisionJevURL))
	m.DecisionJevMod.Set(defaultIfEmpty(cfg.Decision.JevModel, config.DefaultDecisionJevModel))
	m.GroundingEnabled.Set(cfg.Grounding.Enabled)
	m.GroundingMode.Set(string(cfg.Grounding.EffectiveMode()))
	m.GroundingBaseURL.Set(defaultIfEmpty(cfg.Grounding.BaseURL, config.DefaultGroundingBaseURL))
	m.GroundingModel.Set(defaultIfEmpty(cfg.Grounding.Model, config.DefaultGroundingModel))
	m.STTEnabled.Set(cfg.Speech.STTEnabled)
	m.STTProvider.Set(string(cfg.Speech.EffectiveSTTProvider()))
	m.STTBaseURL.Set(defaultIfEmpty(cfg.Speech.STTBaseURL, config.DefaultSTTBaseURL))
	m.STTModel.Set(defaultIfEmpty(cfg.Speech.STTModel, config.DefaultSTTModel))
	m.TTSEnabled.Set(cfg.Speech.TTSEnabled)
	m.TTSProvider.Set(string(cfg.Speech.EffectiveTTSProvider()))
	m.TTSBaseURL.Set(defaultIfEmpty(cfg.Speech.TTSBaseURL, config.DefaultTTSBaseURL))
	m.TTSModel.Set(defaultIfEmpty(cfg.Speech.TTSModel, config.DefaultTTSModel))
	m.TTSVoice.Set(defaultIfEmpty(cfg.Speech.TTSVoice, config.DefaultTTSVoice))
	m.PlannerCLIBridge.Set(string(cfg.Planner.CLIBridge))
	m.FallbackEnabled.Set(cfg.Fallback.Enabled)
	m.lastCustomHost = normalizedHostFromURL(cfg.Provider.CustomBaseURL)
	m.lastPlannerHost = normalizedHostFromURL(cfg.Planner.BaseURL)
}

// ApplyToConfig writes all v0.3.0 signals symmetrically into cfg.
func (m *V030ModelSection) ApplyToConfig(cfg *config.Config) {
	if m == nil || cfg == nil {
		return
	}
	cfg.Profile = config.ProfileID(strings.TrimSpace(m.Profile.Get()))
	cfg.Provider.DisableThinking = m.DisableThinking.Get()
	cfg.Provider.ReasoningEffort = strings.TrimSpace(m.ReasoningEffort.Get())
	cfg.Provider.OpenRouterRealtime = m.OpenRouterRealtime.Get()
	cfg.Speech.RealtimeTextOnly = m.RealtimeTextOnly.Get()
	cfg.Decision.VerifyMode = config.VerifyMode(strings.TrimSpace(m.DecisionVerifyMode.Get()))
	cfg.Decision.OpenAIURL = strings.TrimSpace(m.DecisionOpenAIURL.Get())
	cfg.Decision.OpenAIModel = strings.TrimSpace(m.DecisionOpenAIMod.Get())
	cfg.Decision.JevURL = strings.TrimSpace(m.DecisionJevURL.Get())
	cfg.Decision.JevModel = strings.TrimSpace(m.DecisionJevMod.Get())
	cfg.Grounding.Enabled = m.GroundingEnabled.Get()
	cfg.Grounding.Mode = config.GroundingMode(strings.TrimSpace(m.GroundingMode.Get()))
	cfg.Grounding.BaseURL = strings.TrimSpace(m.GroundingBaseURL.Get())
	cfg.Grounding.Model = strings.TrimSpace(m.GroundingModel.Get())
	cfg.Speech.STTEnabled = m.STTEnabled.Get()
	cfg.Speech.STTProvider = config.SpeechSTTProvider(strings.TrimSpace(m.STTProvider.Get()))
	cfg.Speech.STTBaseURL = strings.TrimSpace(m.STTBaseURL.Get())
	cfg.Speech.STTModel = strings.TrimSpace(m.STTModel.Get())
	cfg.Speech.TTSEnabled = m.TTSEnabled.Get()
	ttsProv := config.SpeechTTSProvider(strings.TrimSpace(m.TTSProvider.Get()))
	if cfg.Speech.TTSEnabled && (ttsProv == "" || ttsProv == config.SpeechTTSNone) {
		ttsProv = config.SpeechTTSOpenAICompat
		m.TTSProvider.Set(string(ttsProv))
	}
	cfg.Speech.TTSProvider = ttsProv
	cfg.Speech.TTSBaseURL = strings.TrimSpace(m.TTSBaseURL.Get())
	cfg.Speech.TTSModel = strings.TrimSpace(m.TTSModel.Get())
	cfg.Speech.TTSVoice = strings.TrimSpace(m.TTSVoice.Get())
	cfg.Planner.CLIBridge = config.CLIBridgeKind(strings.TrimSpace(m.PlannerCLIBridge.Get()))
	cfg.Fallback.Enabled = m.FallbackEnabled.Get()
}

// ApplyProfilePreset applies a 1-click multi-tier profile onto SettingsState, clearing any stale
// Custom/Planner credentials if the profile changes their destination host (Pi P1-1).
func (st *SettingsState) ApplyProfilePreset(id config.ProfileID) {
	if st == nil {
		return
	}
	base, err := st.BuildConfig()
	if err != nil {
		base = st.baseCfg.Clone()
	}
	next := config.ApplyProfile(base, id)
	st.ClearStaleKeyIfHostChanged(config.SecretKeyCustomAPIKey, next.Provider.CustomBaseURL)
	st.ClearStaleKeyIfHostChanged(config.SecretKeyPlannerAPIKey, next.Planner.BaseURL)
	configured := st.KeyConfigured != nil && st.KeyConfigured.Get()
	st.SyncFromConfig(next, configured)
}

// ReconcileHostBoundSecrets clears stale stored Custom/Planner keys whenever the user manually
// edited BaseURL to a different host before saving (Pi P1-1 / ZCode P2-4).
func (st *SettingsState) ReconcileHostBoundSecrets(cfg config.Config) {
	if st == nil {
		return
	}
	st.ClearStaleKeyIfHostChanged(config.SecretKeyCustomAPIKey, cfg.Provider.CustomBaseURL)
	st.ClearStaleKeyIfHostChanged(config.SecretKeyPlannerAPIKey, cfg.Planner.BaseURL)
}

// ClearStaleKeyIfHostChanged clears a stored custom/planner credential whenever the user switches
// to a different endpoint host, preventing accidental key exfiltration to a third-party domain (ZCode P2-4).
func (st *SettingsState) ClearStaleKeyIfHostChanged(sk config.SecretKey, newURL string) bool {
	if st == nil || st.V030 == nil {
		return false
	}
	newHost := normalizedHostFromURL(newURL)
	var prevHost *string
	var configuredSig *ui.Signal[bool]
	switch sk {
	case config.SecretKeyCustomAPIKey:
		prevHost = &st.V030.lastCustomHost
		configuredSig = st.KeyConfigured
	case config.SecretKeyPlannerAPIKey:
		prevHost = &st.V030.lastPlannerHost
		configuredSig = st.PlannerKeyConfigured
	default:
		return false
	}
	if *prevHost == "" || newHost == "" || *prevHost == newHost {
		*prevHost = newHost
		return false
	}
	*prevHost = newHost
	if st.OnClearKey != nil {
		_ = st.OnClearKey(sk)
	}
	if configuredSig != nil {
		configuredSig.Set(false)
	}
	if sk == config.SecretKeyCustomAPIKey {
		st.credRev.Add(1)
		st.setConnResult("", false)
	} else {
		st.planCredRev.Add(1)
		st.setPlannerConnResult("", false)
	}
	return true
}

func renderProfileStrip(state *SettingsState, c Copy) {
	if state == nil || state.V030 == nil {
		return
	}
	cur := state.V030.Profile.Get()
	ui.Row().Style(styleCard, s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(profileLabel(state.Lang.Get(), "title")).Style(styleBodyLabel)
		ui.Spacer()
		for _, pid := range []config.ProfileID{
			config.ProfileOfflineTutor,
			config.ProfileLocalPrivacy,
			config.ProfileHybridValue,
			config.ProfileCloudFlagship,
		} {
			p := pid
			renderCompactChip(profileLabel(state.Lang.Get(), string(p)), cur == string(p), func() {
				state.ApplyProfilePreset(p)
			})
		}
	})
}

func renderGroundingSubTab(_ *ui.Context, state *SettingsState, c Copy) {
	if state == nil || state.V030 == nil {
		return
	}
	lang := state.Lang.Get()
	ui.Column().Style(styleCard, s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(v030Label(lang, "grounding_title")).Style(styleBodyLabel)
			ui.Spacer()
			ui.Switch(state.V030.GroundingEnabled, "")
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(v030Label(lang, "grounding_mode")).Style(styleBodyLabel)
			ui.Spacer()
			renderSegmentedControl([]struct{ Value, Label string }{
				{string(config.GroundingModeVLMOnly), "VLM"},
				{string(config.GroundingModeAXThenVLM), "AX → VLM"},
			}, state.V030.GroundingMode.Get(), func(v string) {
				state.V030.GroundingMode.Set(v)
			})
		})
		ui.TextInput(state.V030.GroundingBaseURL).Placeholder(config.DefaultGroundingBaseURL).Style(ccInputStyle, s.Width(s.Fill)).Label(c.SettingsCustomBaseURL)
		ui.TextInput(state.V030.GroundingModel).Placeholder(config.DefaultGroundingModel).Style(ccInputStyle, s.Width(s.Fill)).Label("L2 Model")
	})
}

func renderSpeechSubTab(_ *ui.Context, state *SettingsState, c Copy) {
	if state == nil || state.V030 == nil {
		return
	}
	lang := state.Lang.Get()
	ui.Column().Style(styleCard, s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(v030Label(lang, "stt_title")).Style(styleBodyLabel)
			ui.Spacer()
			ui.Switch(state.V030.STTEnabled, "")
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			renderSegmentedControl([]struct{ Value, Label string }{
				{string(config.SpeechSTTLocalWhisper), "Local Whisper"},
				{string(config.SpeechSTTOpenAICompat), "OpenAI STT"},
			}, state.V030.STTProvider.Get(), func(v string) {
				state.V030.STTProvider.Set(v)
			})
		})
		ui.TextInput(state.V030.STTBaseURL).Placeholder(config.DefaultSTTBaseURL).Style(ccInputStyle, s.Width(s.Fill)).Label("STT URL")
		ui.TextInput(state.V030.STTModel).Placeholder(config.DefaultSTTModel).Style(ccInputStyle, s.Width(s.Fill)).Label("STT Model")

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(v030Label(lang, "tts_title")).Style(styleBodyLabel)
			ui.Spacer()
			ui.Switch(state.V030.TTSEnabled, "")
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			renderSegmentedControl([]struct{ Value, Label string }{
				{string(config.SpeechTTSOpenAICompat), "OpenAI TTS"},
				{string(config.SpeechTTSLocalHTTP), "Local HTTP"},
			}, state.V030.TTSProvider.Get(), func(v string) {
				state.V030.TTSProvider.Set(v)
			})
		})
		ui.TextInput(state.V030.TTSBaseURL).Placeholder(config.DefaultTTSBaseURL).Style(ccInputStyle, s.Width(s.Fill)).Label("TTS URL")
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(v030Label(lang, "text_only_mute")).Style(styleBodyLabel)
			ui.Spacer()
			ui.Switch(state.V030.RealtimeTextOnly, "")
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(v030Label(lang, "disable_thinking")).Style(styleBodyLabel)
			ui.Spacer()
			ui.Switch(state.V030.DisableThinking, "")
		})
	})
}

func profileLabel(lang Language, key string) string {
	isZH := lang == LangZH || lang == LangZHTW
	switch key {
	case "title":
		if isZH {
			return "场景画像"
		}
		return "Profile"
	case string(config.ProfileOfflineTutor):
		if isZH {
			return "离线练习"
		}
		return "Offline"
	case string(config.ProfileLocalPrivacy):
		if isZH {
			return "本地隐私"
		}
		return "Local"
	case string(config.ProfileHybridValue):
		if isZH {
			return "混合推荐"
		}
		return "Hybrid"
	case string(config.ProfileCloudFlagship):
		if isZH {
			return "云端旗舰"
		}
		return "Flagship"
	default:
		return key
	}
}

func v030Label(lang Language, key string) string {
	isZH := lang == LangZH || lang == LangZHTW
	switch key {
	case "sub_grounding":
		return "L2"
	case "sub_speech":
		return "STT"
	case "grounding_title":
		if isZH {
			return "启用独立 L2 视觉定位模型"
		}
		return "Enable L2 Grounding Model"
	case "grounding_mode":
		if isZH {
			return "定位解析模式"
		}
		return "Grounding Mode"
	case "stt_title":
		if isZH {
			return "独立语音转写 (STT，解锁自定义模型语音)"
		}
		return "Standalone STT (unlocks voice for Custom LLMs)"
	case "tts_title":
		if isZH {
			return "独立语音播报 (TTS)"
		}
		return "Standalone TTS Playback"
	case "text_only_mute":
		if isZH {
			return "Realtime 静音纯文本模式"
		}
		return "Realtime Text-Only Mute Mode"
	case "disable_thinking":
		if isZH {
			return "关闭思考链 (think: false，加速操控)"
		}
		return "Disable Thinking (think: false)"
	case "prefix_mismatch":
		if isZH {
			return "密钥前缀与当前所选厂商不匹配，已阻止误保存"
		}
		return "API key prefix does not match selected provider; save blocked"
	default:
		return key
	}
}
