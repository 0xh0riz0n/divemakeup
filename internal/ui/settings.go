package ui

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

// SettingsTab selects the active section inside Dive Makeup's Unified Control Center.
type SettingsTab int

const (
	TabGeneral SettingsTab = iota
	TabModels
	TabScreenPerms
	TabVoice
	TabPrivacyBudget
	TabPracticeReplay
	TabAbout
)

// ModelsSubTab selects which tier is shown inside Control Center -> Models & Keys.
type ModelsSubTab int

const (
	ModelsSubRealtime ModelsSubTab = iota
	ModelsSubDecision
	ModelsSubGrounding
	ModelsSubPlanner
	ModelsSubSpeech
)

// DisplayChoice represents one live display presented for explicit opt-in in Control Center.
type DisplayChoice struct {
	ID      string
	Label   string
	Primary bool
}

// CustomModelPreset describes one 1-click preset for the Custom Multimodal Model provider.
type CustomModelPreset struct {
	ID       string
	Label    string
	Protocol config.CustomProtocol
	BaseURL  string
	Model    string
}

// CustomModelPresets returns the 5 built-in quick presets for OpenAI/Anthropic-compatible endpoints.
func CustomModelPresets(c Copy) []CustomModelPreset {
	return []CustomModelPreset{
		{ID: "openai", Label: "OpenAI", Protocol: config.CustomProtocolOpenAI, BaseURL: "https://api.openai.com/v1", Model: "gpt-5.4"},
		{ID: "claude", Label: "Claude", Protocol: config.CustomProtocolAnthropic, BaseURL: "https://api.anthropic.com/v1", Model: "claude-sonnet-4-6"},
		{ID: "deepseek", Label: "DeepSeek", Protocol: config.CustomProtocolOpenAI, BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"},
		{ID: "openrouter", Label: "OpenRouter", Protocol: config.CustomProtocolOpenAI, BaseURL: "https://openrouter.ai/api/v1", Model: "google/gemini-2.5-pro"},
		{ID: "ollama", Label: c.PresetOllamaLabel, Protocol: config.CustomProtocolOpenAI, BaseURL: "http://127.0.0.1:11434/v1", Model: "qwen2.5vl:7b"},
	}
}

// PlannerPresets returns 5 built-in presets for the independent L3 General Planner LLM.
func PlannerPresets(c Copy) []CustomModelPreset {
	return []CustomModelPreset{
		{ID: "deepseek", Label: "DeepSeek", Protocol: config.CustomProtocolOpenAI, BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"},
		{ID: "deepseek_r1", Label: c.PresetDeepSeekR1Label, Protocol: config.CustomProtocolOpenAI, BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-reasoner"},
		{ID: "openai", Label: "OpenAI", Protocol: config.CustomProtocolOpenAI, BaseURL: "https://api.openai.com/v1", Model: "gpt-5.4"},
		{ID: "claude", Label: "Claude", Protocol: config.CustomProtocolAnthropic, BaseURL: "https://api.anthropic.com/v1", Model: "claude-sonnet-4-6"},
		{ID: "ollama", Label: c.PresetOllamaLabel, Protocol: config.CustomProtocolOpenAI, BaseURL: "http://127.0.0.1:11434/v1", Model: "qwen2.5:14b"},
	}
}

// DecisionStructuredPresets returns 4 quick presets for fast L1/L2 OpenAI-compatible structured deciders.
func DecisionStructuredPresets(c Copy) []CustomModelPreset {
	return []CustomModelPreset{
		{ID: "deepseek", Label: "DeepSeek", Protocol: config.CustomProtocolOpenAI, BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"},
		{ID: "opencode", Label: "OpenCode Flash", Protocol: config.CustomProtocolOpenAI, BaseURL: "https://opencode.ai/zen/go/v1", Model: "deepseek-v4.1-flash"},
		{ID: "openrouter", Label: "OpenRouter", Protocol: config.CustomProtocolOpenAI, BaseURL: "https://openrouter.ai/api/v1", Model: "nvidia/nemotron-3.5-decision-8b"},
		{ID: "ollama", Label: c.PresetOllamaLabel, Protocol: config.CustomProtocolOpenAI, BaseURL: "http://127.0.0.1:11434/v1", Model: "qwen2.5:7b"},
	}
}

// SettingsState holds reactive Signals for the 100% Native GPU Control Center (zero WebView).
// API key drafts are strictly write-only: TextInput uses Password(true), Save copies into a
// temporary []byte zeroed by config.ZeroBytes, and KeyDraft.Set("") immediately drops UI reference.
type SettingsState struct {
	Lang         *ui.Signal[Language] // Always concrete resolved language (zh/en/zh-TW/ja/de/ko/es/fr).
	LangPref     *ui.Signal[Language] // User preference ("system" or one of the 8 concrete languages).
	Theme        *ui.Signal[ThemeMode]
	ActiveTab    *ui.Signal[SettingsTab]
	ModelsSub    *ui.Signal[ModelsSubTab]
	ReduceMotion *ui.Signal[bool]

	// Tier 1: Realtime / Primary Tutor Model
	Provider        *ui.Signal[string]
	QwenRegion      *ui.Signal[string]
	QwenModel       *ui.Signal[string]
	WorkspaceID     *ui.Signal[string]
	GeminiModel     *ui.Signal[string]
	OpenAIModel     *ui.Signal[string]
	CustomProtocol  *ui.Signal[string]
	CustomBaseURL   *ui.Signal[string]
	CustomModel     *ui.Signal[string]
	KeyDraft        *ui.Signal[string]
	KeyConfigured   *ui.Signal[bool]
	TestingConn     *ui.Signal[bool]
	ConnResultText  *ui.Signal[string]
	ConnResultError *ui.Signal[bool]

	// Tier 2: L1 Decision Model
	DecisionStrategy        *ui.Signal[string]
	DecisionBackend         *ui.Signal[string]
	DecisionGeminiModel     *ui.Signal[string]
	DecisionClefAccountID   *ui.Signal[string]
	DecisionClefModel       *ui.Signal[string]
	DecisionStructuredURL   *ui.Signal[string]
	DecisionStructuredModel *ui.Signal[string]
	DecisionKeyDraft        *ui.Signal[string]
	DecisionKeyConfigured   *ui.Signal[bool]
	DecisionTesting         *ui.Signal[bool]
	DecisionConnText        *ui.Signal[string]
	DecisionConnError       *ui.Signal[bool]

	// Tier 3: L3 General Planner LLM (DeepSeek / Claude / GPT / OpenRouter / Ollama)
	PlannerEnabled       *ui.Signal[bool]
	PlannerProtocol      *ui.Signal[string]
	PlannerBaseURL       *ui.Signal[string]
	PlannerModel         *ui.Signal[string]
	PlannerKeyDraft      *ui.Signal[string]
	PlannerKeyConfigured *ui.Signal[bool]
	PlannerTesting       *ui.Signal[bool]
	PlannerConnText      *ui.Signal[string]
	PlannerConnError     *ui.Signal[bool]
	V030                 *V030ModelSection
	V041                 *V041ControlSection
	Displays             *ui.Signal[*[]DisplayChoice]
	ShareConfig          *ui.Signal[*config.ShareConfig]
	MicEnabled           *ui.Signal[bool]
	HandsFree            *ui.Signal[bool]
	OutputRoute          *ui.Signal[string]
	ToggleMaxSecs        *ui.Signal[string]
	ProtectTerminal      *ui.Signal[bool]
	MaxSessionMin        *ui.Signal[string]
	SoftCostUSD          *ui.Signal[string]
	HardCostUSD          *ui.Signal[string]
	FeedbackText         *ui.Signal[string]
	FeedbackError        *ui.Signal[bool]
	Saving               *ui.Signal[bool]

	// Live permissions & sandbox completion state surfaced cleanly inside Control Center tabs.
	ScreenPermStatus   *ui.Signal[string]
	MicPermStatus      *ui.Signal[string]
	ShowRestartButton  *ui.Signal[bool]
	PermStatusMsg      *ui.Signal[string]
	CompletedSandboxes *ui.Signal[*[]string]

	OnLangChange             func(lang Language)
	OnLangPrefChange         func(pref Language)
	OnThemeChange            func(mode ThemeMode)
	OnShowLiveBar            func()
	OnSaveKey                func(key config.SecretKey, rawBytes []byte) error
	OnClearKey               func(key config.SecretKey) error
	OnProviderChanged        func(key config.SecretKey) bool
	OnTestConnection         func(cfg config.Config, draftKey []byte) (time.Duration, error)
	OnTestDecisionConnection func(cfg config.Config, draftKey []byte) (time.Duration, error)
	OnTestPlannerConnection  func(cfg config.Config, draftKey []byte) (time.Duration, error)
	OnSaveConfig             func(cfg config.Config) error
	OnOpenScreenSetting      func()
	OnOpenMicSetting         func()
	OnRecheckPerms           func()
	OnRestartAfterTCC        func()
	OnRunSandbox             func(sandboxID string)
	OnOpenReplay             func()
	OnOpenURL                func(url string)
	OnClose                  func()
	OnContext                func(ctx *ui.Context)

	baseCfg        config.Config
	displaysEdited bool
	saveGen        atomic.Uint64
	syncGen        atomic.Uint64
	probeGen       atomic.Uint64
	decProbeGen    atomic.Uint64
	planProbeGen   atomic.Uint64
	credRev        atomic.Uint64 // Non-secret credential revision counter (zero plaintext key in signatures; Astra P2-5/P2-6).
	decCredRev     atomic.Uint64
	planCredRev    atomic.Uint64
}

// NewSettingsState initializes SettingsState from initialCfg sharing langSig.
func NewSettingsState(langSig *ui.Signal[Language], initialCfg config.Config, keyConfigured bool, displays []DisplayChoice) *SettingsState {
	langPref := NormalizeLanguagePref(initialCfg.UI.Language)
	if langSig == nil {
		langSig = ui.NewSignal(ResolveEffectiveLanguage(langPref))
	}
	cfg := initialCfg.Clone()
	route := string(cfg.Audio.OutputRoute)
	if route == "" {
		route = string(config.AudioRouteUnknown)
	}
	qwenModel := strings.TrimSpace(cfg.Provider.QwenModel)
	if qwenModel == "" {
		qwenModel = config.DefaultQwenModel
	}
	geminiModel := strings.TrimSpace(cfg.Provider.GeminiModel)
	if geminiModel == "" {
		geminiModel = config.DefaultGeminiModel
	}
	openaiModel := strings.TrimSpace(cfg.Provider.OpenAIModel)
	if openaiModel == "" {
		openaiModel = config.DefaultOpenAIModel
	}
	customProto := string(cfg.Provider.EffectiveCustomProtocol())
	customURL := strings.TrimSpace(cfg.Provider.CustomBaseURL)
	if customURL == "" {
		customURL = config.DefaultCustomBaseURL
	}
	customModel := strings.TrimSpace(cfg.Provider.CustomModel)
	if customModel == "" {
		customModel = config.DefaultCustomModel
	}
	decGeminiModel := strings.TrimSpace(cfg.Decision.GeminiModel)
	if decGeminiModel == "" {
		decGeminiModel = config.DefaultDecisionGeminiModel
	}
	decClefModel := strings.TrimSpace(cfg.Decision.ClefModel)
	if decClefModel == "" {
		decClefModel = config.DefaultDecisionClefModel
	}
	decStructURL := strings.TrimSpace(cfg.Decision.StructuredURL)
	if decStructURL == "" {
		decStructURL = config.DefaultDecisionStructuredURL
	}
	decStructModel := strings.TrimSpace(cfg.Decision.StructuredModel)
	if decStructModel == "" {
		decStructModel = config.DefaultDecisionStructuredModel
	}
	planURL := strings.TrimSpace(cfg.Planner.BaseURL)
	if planURL == "" {
		planURL = config.DefaultPlannerBaseURL
	}
	planModel := strings.TrimSpace(cfg.Planner.Model)
	if planModel == "" {
		planModel = config.DefaultPlannerModel
	}
	dispCopy := append([]DisplayChoice(nil), displays...)
	shareCopy := cfg.Share
	emptySB := []string{}
	return &SettingsState{
		Lang:                    langSig,
		LangPref:                ui.NewSignal(langPref),
		Theme:                   ui.NewSignal(NormalizeThemeMode(cfg.UI.Theme)),
		ActiveTab:               ui.NewSignal(TabModels),
		ModelsSub:               ui.NewSignal(ModelsSubRealtime),
		Provider:                ui.NewSignal(string(cfg.Provider.Active)),
		QwenRegion:              ui.NewSignal(string(cfg.Provider.QwenRegion)),
		QwenModel:               ui.NewSignal(qwenModel),
		WorkspaceID:             ui.NewSignal(cfg.Provider.WorkspaceID),
		GeminiModel:             ui.NewSignal(geminiModel),
		OpenAIModel:             ui.NewSignal(openaiModel),
		CustomProtocol:          ui.NewSignal(customProto),
		CustomBaseURL:           ui.NewSignal(customURL),
		CustomModel:             ui.NewSignal(customModel),
		KeyDraft:                ui.NewSignal(""),
		KeyConfigured:           ui.NewSignal(keyConfigured),
		TestingConn:             ui.NewSignal(false),
		ConnResultText:          ui.NewSignal(""),
		ConnResultError:         ui.NewSignal(false),
		DecisionStrategy:        ui.NewSignal(string(cfg.Decision.EffectiveStrategy())),
		DecisionBackend:         ui.NewSignal(string(cfg.Decision.EffectiveBackend())),
		DecisionGeminiModel:     ui.NewSignal(decGeminiModel),
		DecisionClefAccountID:   ui.NewSignal(cfg.Decision.ClefAccountID),
		DecisionClefModel:       ui.NewSignal(decClefModel),
		DecisionStructuredURL:   ui.NewSignal(decStructURL),
		DecisionStructuredModel: ui.NewSignal(decStructModel),
		DecisionKeyDraft:        ui.NewSignal(""),
		DecisionKeyConfigured:   ui.NewSignal(false),
		DecisionTesting:         ui.NewSignal(false),
		DecisionConnText:        ui.NewSignal(""),
		DecisionConnError:       ui.NewSignal(false),
		PlannerEnabled:          ui.NewSignal(cfg.Planner.Enabled),
		PlannerProtocol:         ui.NewSignal(string(cfg.Planner.EffectiveProtocol())),
		PlannerBaseURL:          ui.NewSignal(planURL),
		PlannerModel:            ui.NewSignal(planModel),
		PlannerKeyDraft:         ui.NewSignal(""),
		PlannerKeyConfigured:    ui.NewSignal(false),
		PlannerTesting:          ui.NewSignal(false),
		PlannerConnText:         ui.NewSignal(""),
		PlannerConnError:        ui.NewSignal(false),
		V030:                    NewV030ModelSection(cfg),
		V041:                    NewV041ControlSection(cfg),
		Displays:                ui.NewSignal(&dispCopy),
		ShareConfig:             ui.NewSignal(&shareCopy),
		MicEnabled:              ui.NewSignal(cfg.Audio.MicEnabled),
		HandsFree:               ui.NewSignal(false), // Disabled until M2.5 continuous capture wiring.
		OutputRoute:             ui.NewSignal(route),
		ToggleMaxSecs:           ui.NewSignal(strconv.Itoa(cfg.Audio.MaxTogglePTTDurationSec)),
		ProtectTerminal:         ui.NewSignal(cfg.Privacy.ProtectTerminals),
		MaxSessionMin:           ui.NewSignal(strconv.Itoa(cfg.Budget.MaxSessionMinutes)),
		SoftCostUSD:             ui.NewSignal(fmt.Sprintf("%.2f", cfg.Budget.SoftCostWarningUSD)),
		HardCostUSD:             ui.NewSignal(fmt.Sprintf("%.2f", cfg.Budget.HardCostLimitUSD)),
		ReduceMotion:            ui.NewSignal(cfg.UI.ReduceMotion),
		FeedbackText:            ui.NewSignal(""),
		FeedbackError:           ui.NewSignal(false),
		Saving:                  ui.NewSignal(false),
		ScreenPermStatus:        ui.NewSignal("unknown"),
		MicPermStatus:           ui.NewSignal("unknown"),
		ShowRestartButton:       ui.NewSignal(false),
		PermStatusMsg:           ui.NewSignal(""),
		CompletedSandboxes:      ui.NewSignal(&emptySB),
		baseCfg:                 cfg,
	}
}

// SetDisplays updates the live display list pointer Signal on the UI thread.
func (st *SettingsState) SetDisplays(choices []DisplayChoice) {
	cp := append([]DisplayChoice(nil), choices...)
	st.Displays.Set(&cp)
}

// SetCompletedSandboxes safely updates the completed-sandboxes pointer Signal on the UI thread.
func (st *SettingsState) SetCompletedSandboxes(ids []string) {
	if st.CompletedSandboxes == nil {
		return
	}
	cp := slices.Clone(ids)
	st.CompletedSandboxes.Set(&cp)
}

// ClearDraft immediately clears any unsaved API key draft, invalidates in-flight probes,
// and resets transient feedback on close/hide (Astra R06).
func (st *SettingsState) ClearDraft() {
	st.KeyDraft.Set("")
	if st.DecisionKeyDraft != nil {
		st.DecisionKeyDraft.Set("")
	}
	if st.PlannerKeyDraft != nil {
		st.PlannerKeyDraft.Set("")
	}
	st.FeedbackText.Set("")
	if st.FeedbackError != nil {
		st.FeedbackError.Set(false)
	}
	st.invalidateAllProbes()
}

func (st *SettingsState) invalidateProviderProbe() {
	st.probeGen.Add(1)
	if st.TestingConn != nil {
		st.TestingConn.Set(false)
	}
	st.setConnResult("", false)
}

func (st *SettingsState) invalidateDecisionProbe() {
	st.decProbeGen.Add(1)
	if st.DecisionTesting != nil {
		st.DecisionTesting.Set(false)
	}
	st.setDecisionConnResult("", false)
}

func (st *SettingsState) invalidatePlannerProbe() {
	st.planProbeGen.Add(1)
	if st.PlannerTesting != nil {
		st.PlannerTesting.Set(false)
	}
	st.setPlannerConnResult("", false)
}

func (st *SettingsState) invalidateAllProbes() {
	st.invalidateProviderProbe()
	st.invalidateDecisionProbe()
	st.invalidatePlannerProbe()
}

func signalStr(sig *ui.Signal[string]) string {
	if sig == nil {
		return ""
	}
	return sig.Get()
}

func (st *SettingsState) providerProbeSignature() string {
	return strings.Join([]string{
		signalStr(st.Provider),
		signalStr(st.QwenRegion),
		signalStr(st.QwenModel),
		signalStr(st.WorkspaceID),
		signalStr(st.GeminiModel),
		signalStr(st.OpenAIModel),
		signalStr(st.CustomProtocol),
		signalStr(st.CustomBaseURL),
		signalStr(st.CustomModel),
		strconv.FormatUint(st.credRev.Load(), 10),
	}, "\x00")
}

func (st *SettingsState) decisionProbeSignature() string {
	return strings.Join([]string{
		signalStr(st.DecisionStrategy),
		signalStr(st.DecisionBackend),
		signalStr(st.DecisionGeminiModel),
		signalStr(st.DecisionClefAccountID),
		signalStr(st.DecisionClefModel),
		signalStr(st.DecisionStructuredURL),
		signalStr(st.DecisionStructuredModel),
		strconv.FormatUint(st.decCredRev.Load(), 10),
	}, "\x00")
}

func (st *SettingsState) plannerProbeSignature() string {
	enabled := "0"
	if st.PlannerEnabled != nil && st.PlannerEnabled.Get() {
		enabled = "1"
	}
	return strings.Join([]string{
		enabled,
		signalStr(st.PlannerProtocol),
		signalStr(st.PlannerBaseURL),
		signalStr(st.PlannerModel),
		strconv.FormatUint(st.planCredRev.Load(), 10),
	}, "\x00")
}

func (st *SettingsState) setFeedback(msg string, isErr bool) {
	if st.FeedbackError != nil {
		st.FeedbackError.Set(isErr)
	}
	st.FeedbackText.Set(msg)
}

func (st *SettingsState) setConnResult(msg string, isErr bool) {
	if st.ConnResultError != nil {
		st.ConnResultError.Set(isErr)
	}
	if st.ConnResultText != nil {
		st.ConnResultText.Set(msg)
	}
}

func (st *SettingsState) setDecisionConnResult(msg string, isErr bool) {
	if st.DecisionConnError != nil {
		st.DecisionConnError.Set(isErr)
	}
	if st.DecisionConnText != nil {
		st.DecisionConnText.Set(msg)
	}
}

func (st *SettingsState) setPlannerConnResult(msg string, isErr bool) {
	if st.PlannerConnError != nil {
		st.PlannerConnError.Set(isErr)
	}
	if st.PlannerConnText != nil {
		st.PlannerConnText.Set(msg)
	}
}

// SyncFromConfig refreshes SettingsState from the latest authoritative SessionCore config on open
// so background fields like UI.OnboardingCompleted are never overwritten by a stale baseCfg.
func (st *SettingsState) SyncFromConfig(cfg config.Config, keyConfigured bool) {
	clean := cfg.Clone()
	st.baseCfg = clean
	st.displaysEdited = false
	if st.LangPref != nil {
		st.LangPref.Set(NormalizeLanguagePref(clean.UI.Language))
	}
	if st.Theme != nil {
		st.Theme.Set(NormalizeThemeMode(clean.UI.Theme))
	}
	st.Provider.Set(string(clean.Provider.Active))
	st.QwenRegion.Set(string(clean.Provider.QwenRegion))
	if st.QwenModel != nil {
		m := strings.TrimSpace(clean.Provider.QwenModel)
		if m == "" {
			m = config.DefaultQwenModel
		}
		st.QwenModel.Set(m)
	}
	st.WorkspaceID.Set(clean.Provider.WorkspaceID)
	if st.GeminiModel != nil {
		m := strings.TrimSpace(clean.Provider.GeminiModel)
		if m == "" {
			m = config.DefaultGeminiModel
		}
		st.GeminiModel.Set(m)
	}
	if st.OpenAIModel != nil {
		m := strings.TrimSpace(clean.Provider.OpenAIModel)
		if m == "" {
			m = config.DefaultOpenAIModel
		}
		st.OpenAIModel.Set(m)
	}
	if st.CustomProtocol != nil {
		st.CustomProtocol.Set(string(clean.Provider.EffectiveCustomProtocol()))
	}
	if st.CustomBaseURL != nil {
		u := strings.TrimSpace(clean.Provider.CustomBaseURL)
		if u == "" {
			u = config.DefaultCustomBaseURL
		}
		st.CustomBaseURL.Set(u)
	}
	if st.CustomModel != nil {
		m := strings.TrimSpace(clean.Provider.CustomModel)
		if m == "" {
			m = config.DefaultCustomModel
		}
		st.CustomModel.Set(m)
	}
	st.KeyDraft.Set("")
	st.KeyConfigured.Set(keyConfigured)
	st.invalidateAllProbes()

	// Sync L1 Decision Model & L3 General Planner fields
	if st.DecisionStrategy != nil {
		st.DecisionStrategy.Set(string(clean.Decision.EffectiveStrategy()))
	}
	if st.DecisionBackend != nil {
		st.DecisionBackend.Set(string(clean.Decision.EffectiveBackend()))
	}
	if st.DecisionGeminiModel != nil {
		m := strings.TrimSpace(clean.Decision.GeminiModel)
		if m == "" {
			m = config.DefaultDecisionGeminiModel
		}
		st.DecisionGeminiModel.Set(m)
	}
	if st.DecisionClefAccountID != nil {
		st.DecisionClefAccountID.Set(clean.Decision.ClefAccountID)
	}
	if st.DecisionClefModel != nil {
		m := strings.TrimSpace(clean.Decision.ClefModel)
		if m == "" {
			m = config.DefaultDecisionClefModel
		}
		st.DecisionClefModel.Set(m)
	}
	if st.DecisionStructuredURL != nil {
		u := strings.TrimSpace(clean.Decision.StructuredURL)
		if u == "" {
			u = config.DefaultDecisionStructuredURL
		}
		st.DecisionStructuredURL.Set(u)
	}
	if st.DecisionStructuredModel != nil {
		m := strings.TrimSpace(clean.Decision.StructuredModel)
		if m == "" {
			m = config.DefaultDecisionStructuredModel
		}
		st.DecisionStructuredModel.Set(m)
	}
	if st.DecisionKeyDraft != nil {
		st.DecisionKeyDraft.Set("")
	}
	if st.DecisionKeyConfigured != nil && st.OnProviderChanged != nil {
		sk := clean.Decision.ActiveSecretKey()
		configured := sk != "" && st.OnProviderChanged(sk)
		if !configured && clean.Decision.EffectiveBackend() == config.DecisionBackendGemini {
			configured = st.OnProviderChanged(config.SecretKeyGeminiAPIKey)
		}
		st.DecisionKeyConfigured.Set(configured)
	}
	st.setDecisionConnResult("", false)

	if st.PlannerEnabled != nil {
		st.PlannerEnabled.Set(clean.Planner.Enabled)
	}
	if st.PlannerProtocol != nil {
		st.PlannerProtocol.Set(string(clean.Planner.EffectiveProtocol()))
	}
	if st.PlannerBaseURL != nil {
		u := strings.TrimSpace(clean.Planner.BaseURL)
		if u == "" {
			u = config.DefaultPlannerBaseURL
		}
		st.PlannerBaseURL.Set(u)
	}
	if st.PlannerModel != nil {
		m := strings.TrimSpace(clean.Planner.Model)
		if m == "" {
			m = config.DefaultPlannerModel
		}
		st.PlannerModel.Set(m)
	}
	if st.PlannerKeyDraft != nil {
		st.PlannerKeyDraft.Set("")
	}
	if st.PlannerKeyConfigured != nil && st.OnProviderChanged != nil {
		st.PlannerKeyConfigured.Set(st.OnProviderChanged(config.SecretKeyPlannerAPIKey))
	}
	if st.V030 != nil {
		st.V030.SyncFromConfig(clean)
	}
	if st.V041 != nil {
		st.V041.SyncFromConfig(clean)
	}
	st.setPlannerConnResult("", false)
	shareCopy := clean.Share
	st.ShareConfig.Set(&shareCopy)
	st.MicEnabled.Set(clean.Audio.MicEnabled)
	st.HandsFree.Set(false)
	route := string(clean.Audio.OutputRoute)
	if route == "" {
		route = string(config.AudioRouteUnknown)
	}
	st.OutputRoute.Set(route)
	st.ToggleMaxSecs.Set(strconv.Itoa(clean.Audio.MaxTogglePTTDurationSec))
	st.ProtectTerminal.Set(clean.Privacy.ProtectTerminals)
	st.MaxSessionMin.Set(strconv.Itoa(clean.Budget.MaxSessionMinutes))
	st.SoftCostUSD.Set(fmt.Sprintf("%.2f", clean.Budget.SoftCostWarningUSD))
	st.HardCostUSD.Set(fmt.Sprintf("%.2f", clean.Budget.HardCostLimitUSD))
	st.ReduceMotion.Set(clean.UI.ReduceMotion)
	st.setFeedback("", false)
	// Never clear Saving while an async OnSaveConfig is still in flight; bump syncGen
	// so any older in-flight completion will not clobber freshly synced edits.
	st.syncGen.Add(1)
}

func (st *SettingsState) currentDisplays() []DisplayChoice {
	if ptr := st.Displays.Get(); ptr != nil {
		return *ptr
	}
	return nil
}

func (st *SettingsState) currentShareConfig() config.ShareConfig {
	if ptr := st.ShareConfig.Get(); ptr != nil {
		return *ptr
	}
	return config.ShareConfig{AuthorizedDisplayIDs: []string{}}
}

func (st *SettingsState) isDisplaySelected(displayID string) bool {
	share := st.currentShareConfig()
	if share.DefaultShareMode == domain.ShareFollowActive && share.AuthorizedDisplayIDs == nil {
		return true
	}
	for _, id := range share.AuthorizedDisplayIDs {
		if id == displayID {
			return true
		}
	}
	return false
}

// ActiveSecretKey returns the allowlisted OS SecretKey for the currently selected provider.
func (st *SettingsState) ActiveSecretKey() config.SecretKey {
	switch config.ProviderID(st.Provider.Get()) {
	case config.ProviderQwen:
		return config.SecretKeyQwenAPIKey
	case config.ProviderGemini:
		return config.SecretKeyGeminiAPIKey
	case config.ProviderOpenAI:
		return config.SecretKeyOpenAIAPIKey
	case config.ProviderCustom:
		return config.SecretKeyCustomAPIKey
	default:
		return ""
	}
}

// ActiveDecisionSecretKey returns the OS Keychain slot for the selected L1 Decision backend.
func (st *SettingsState) ActiveDecisionSecretKey() config.SecretKey {
	if st.DecisionBackend == nil {
		return ""
	}
	switch config.DecisionBackend(st.DecisionBackend.Get()) {
	case config.DecisionBackendGemini:
		return config.SecretKeyDecisionGeminiAPIKey
	case config.DecisionBackendClef:
		return config.SecretKeyDecisionClefAPIKey
	case config.DecisionBackendStructured:
		return config.SecretKeyDecisionCustomAPIKey
	default:
		return ""
	}
}

// ApplyCustomPreset fills CustomProtocol, CustomBaseURL, and CustomModel from a quick preset.
func (st *SettingsState) ApplyCustomPreset(p CustomModelPreset) {
	st.ClearStaleKeyIfHostChanged(config.SecretKeyCustomAPIKey, p.BaseURL)
	if st.CustomProtocol != nil {
		st.CustomProtocol.Set(string(p.Protocol))
	}
	if st.CustomBaseURL != nil {
		st.CustomBaseURL.Set(p.BaseURL)
	}
	if st.CustomModel != nil {
		st.CustomModel.Set(p.Model)
	}
	st.setConnResult("", false)
}

// ApplyDecisionStructuredPreset fills DecisionStructuredURL and DecisionStructuredModel from a quick preset.
func (st *SettingsState) ApplyDecisionStructuredPreset(p CustomModelPreset) {
	if st.DecisionStructuredURL != nil {
		st.DecisionStructuredURL.Set(p.BaseURL)
	}
	if st.DecisionStructuredModel != nil {
		st.DecisionStructuredModel.Set(p.Model)
	}
	st.setDecisionConnResult("", false)
}

// ApplyPlannerPreset fills PlannerProtocol, PlannerBaseURL, and PlannerModel from a quick preset.
func (st *SettingsState) ApplyPlannerPreset(p CustomModelPreset) {
	st.ClearStaleKeyIfHostChanged(config.SecretKeyPlannerAPIKey, p.BaseURL)
	if st.PlannerProtocol != nil {
		st.PlannerProtocol.Set(string(p.Protocol))
	}
	if st.PlannerBaseURL != nil {
		st.PlannerBaseURL.Set(p.BaseURL)
	}
	if st.PlannerModel != nil {
		st.PlannerModel.Set(p.Model)
	}
	st.setPlannerConnResult("", false)
}

func targetVendorForSecretKey(st *SettingsState, sk config.SecretKey) string {
	switch sk {
	case config.SecretKeyOpenAIAPIKey, config.SecretKeyDecisionOpenAIAPIKey:
		return "openai"
	case config.SecretKeyGeminiAPIKey, config.SecretKeyDecisionGeminiAPIKey:
		return "gemini"
	case config.SecretKeyQwenAPIKey:
		return "qwen"
	case config.SecretKeyDecisionJevAPIKey:
		return "openrouter"
	case config.SecretKeyCustomAPIKey:
		if st != nil && st.CustomProtocol != nil && config.CustomProtocol(st.CustomProtocol.Get()) == config.CustomProtocolAnthropic {
			return "anthropic"
		}
	case config.SecretKeyPlannerAPIKey:
		if st != nil && st.PlannerProtocol != nil && config.CustomProtocol(st.PlannerProtocol.Get()) == config.CustomProtocolAnthropic {
			return "anthropic"
		}
	}
	return ""
}

func (st *SettingsState) saveDraftSecret(sk config.SecretKey, draftSig *ui.Signal[string], configuredSig *ui.Signal[bool]) error {
	c := copyFor(st.Lang.Get())
	if draftSig == nil {
		return nil
	}
	raw := []byte(strings.TrimSpace(draftSig.Get()))
	draftSig.Set("")
	defer config.ZeroBytes(raw)

	if sk == "" || len(raw) == 0 {
		st.setFeedback(c.SettingsKeyEmpty, true)
		return nil
	}
	if vendor := targetVendorForSecretKey(st, sk); vendor != "" {
		if mismatch := config.CheckAPIKeyPrefix(vendor, raw); mismatch != nil {
			st.setFeedback(v030Label(st.Lang.Get(), "prefix_mismatch"), true)
			return config.ErrInvalidConfig
		}
	}
	if st.OnSaveKey != nil {
		if err := st.OnSaveKey(sk, raw); err != nil {
			st.setFeedback(localizedSettingsError(st.Lang.Get(), err), true)
			return err
		}
	}
	if configuredSig != nil {
		configuredSig.Set(true)
	}
	if draftSig == st.DecisionKeyDraft {
		st.decCredRev.Add(1)
		st.invalidateDecisionProbe()
	} else if draftSig == st.PlannerKeyDraft {
		st.planCredRev.Add(1)
		st.invalidatePlannerProbe()
	}
	st.setFeedback(c.SettingsKeySaved, false)
	return nil
}

// ToggleDisplay updates ShareConfig strictly through config.ApplyDisplaySelection so nil
// ShareFollowActive privilege escalation and SharePinnedDisplay silent ignores are impossible.
func (st *SettingsState) ToggleDisplay(displayID string, selected bool) config.ShareConfig {
	choices := st.currentDisplays()
	visibleIDs := make([]string, 0, len(choices))
	for _, ch := range choices {
		visibleIDs = append(visibleIDs, ch.ID)
	}
	st.displaysEdited = true
	next, _ := config.ApplyDisplaySelection(st.currentShareConfig(), visibleIDs, displayID, selected)
	st.ShareConfig.Set(&next)
	return next
}

// SaveAPIKeyFromDraft copies the write-only KeyDraft into a temporary []byte, invokes OnSaveKey,
// zeroes the []byte buffer, and immediately clears KeyDraft Signal on the UI thread.
func (st *SettingsState) SaveAPIKeyFromDraft() error {
	c := copyFor(st.Lang.Get())
	sk := st.ActiveSecretKey()
	raw := []byte(strings.TrimSpace(st.KeyDraft.Get()))
	// Always clear Signal reference immediately even on validation/store failure.
	st.KeyDraft.Set("")
	defer config.ZeroBytes(raw)

	if sk == "" || len(raw) == 0 {
		st.setFeedback(c.SettingsKeyEmpty, true)
		return nil
	}
	if vendor := targetVendorForSecretKey(st, sk); vendor != "" {
		if mismatch := config.CheckAPIKeyPrefix(vendor, raw); mismatch != nil {
			st.setFeedback(v030Label(st.Lang.Get(), "prefix_mismatch"), true)
			return config.ErrInvalidConfig
		}
	}
	if st.OnSaveKey != nil {
		if err := st.OnSaveKey(sk, raw); err != nil {
			st.setFeedback(localizedSettingsError(st.Lang.Get(), err), true)
			return err
		}
	}
	st.KeyConfigured.Set(true)
	st.credRev.Add(1)
	st.invalidateProviderProbe()
	st.setFeedback(c.SettingsKeySaved, false)
	return nil
}

// BuildConfig constructs a validated config.Config snapshot from current UI Signals.
// Rejects malformed numeric strings explicitly instead of silently preserving stale values.
func (st *SettingsState) BuildConfig() (config.Config, error) {
	cfg := st.baseCfg.Clone()
	cfg.Provider.Active = config.ProviderID(strings.TrimSpace(st.Provider.Get()))
	cfg.Provider.QwenRegion = config.QwenRegion(strings.TrimSpace(st.QwenRegion.Get()))
	if st.QwenModel != nil {
		cfg.Provider.QwenModel = strings.TrimSpace(st.QwenModel.Get())
	}
	cfg.Provider.WorkspaceID = strings.TrimSpace(st.WorkspaceID.Get())
	if st.GeminiModel != nil {
		cfg.Provider.GeminiModel = strings.TrimSpace(st.GeminiModel.Get())
	}
	if st.OpenAIModel != nil {
		cfg.Provider.OpenAIModel = strings.TrimSpace(st.OpenAIModel.Get())
	}
	if st.CustomProtocol != nil {
		cfg.Provider.CustomProtocol = config.CustomProtocol(strings.TrimSpace(st.CustomProtocol.Get()))
	}
	if st.CustomBaseURL != nil {
		cfg.Provider.CustomBaseURL = strings.TrimSpace(st.CustomBaseURL.Get())
	}
	if st.CustomModel != nil {
		cfg.Provider.CustomModel = strings.TrimSpace(st.CustomModel.Get())
	}

	if st.DecisionStrategy != nil {
		cfg.Decision.Strategy = config.DecisionStrategy(strings.TrimSpace(st.DecisionStrategy.Get()))
	}
	if st.DecisionBackend != nil {
		cfg.Decision.Backend = config.DecisionBackend(strings.TrimSpace(st.DecisionBackend.Get()))
	}
	if st.DecisionGeminiModel != nil {
		cfg.Decision.GeminiModel = strings.TrimSpace(st.DecisionGeminiModel.Get())
	}
	if st.DecisionClefAccountID != nil {
		cfg.Decision.ClefAccountID = strings.TrimSpace(st.DecisionClefAccountID.Get())
	}
	if st.DecisionClefModel != nil {
		cfg.Decision.ClefModel = strings.TrimSpace(st.DecisionClefModel.Get())
	}
	if st.DecisionStructuredURL != nil {
		cfg.Decision.StructuredURL = strings.TrimSpace(st.DecisionStructuredURL.Get())
	}
	if st.DecisionStructuredModel != nil {
		cfg.Decision.StructuredModel = strings.TrimSpace(st.DecisionStructuredModel.Get())
	}

	if st.PlannerEnabled != nil {
		cfg.Planner.Enabled = st.PlannerEnabled.Get()
	}
	if st.PlannerProtocol != nil {
		cfg.Planner.Protocol = config.CustomProtocol(strings.TrimSpace(st.PlannerProtocol.Get()))
	}
	if st.PlannerBaseURL != nil {
		cfg.Planner.BaseURL = strings.TrimSpace(st.PlannerBaseURL.Get())
	}
	if st.PlannerModel != nil {
		cfg.Planner.Model = strings.TrimSpace(st.PlannerModel.Get())
	}
	if st.V030 != nil {
		st.V030.ApplyToConfig(&cfg)
	}
	if st.V041 != nil {
		st.V041.ApplyToConfig(&cfg)
	}

	share := st.currentShareConfig()
	if share.AuthorizedDisplayIDs == nil && (st.displaysEdited || share.DefaultShareMode != domain.ShareFollowActive) {
		share.AuthorizedDisplayIDs = []string{}
	}
	cfg.Share = share

	cfg.Audio.MicEnabled = st.MicEnabled.Get()
	cfg.Audio.HandsFreeEnabled = false // Disabled until M2.5 continuous capture wiring.
	cfg.Audio.OutputRoute = config.AudioOutputRoute(strings.TrimSpace(st.OutputRoute.Get()))

	secs, err := strconv.Atoi(strings.TrimSpace(st.ToggleMaxSecs.Get()))
	if err != nil {
		return config.Config{}, errInvalidNumericInput
	}
	cfg.Audio.MaxTogglePTTDurationSec = secs

	cfg.Privacy.ProtectTerminals = st.ProtectTerminal.Get()
	mins, err := strconv.Atoi(strings.TrimSpace(st.MaxSessionMin.Get()))
	if err != nil {
		return config.Config{}, errInvalidNumericInput
	}
	cfg.Budget.MaxSessionMinutes = mins

	soft, err := strconv.ParseFloat(strings.TrimSpace(st.SoftCostUSD.Get()), 64)
	if err != nil {
		return config.Config{}, errInvalidNumericInput
	}
	cfg.Budget.SoftCostWarningUSD = soft

	hard, err := strconv.ParseFloat(strings.TrimSpace(st.HardCostUSD.Get()), 64)
	if err != nil {
		return config.Config{}, errInvalidNumericInput
	}
	cfg.Budget.HardCostLimitUSD = hard

	if st.LangPref != nil {
		cfg.UI.Language = string(NormalizeLanguagePref(string(st.LangPref.Get())))
	} else {
		cfg.UI.Language = string(st.Lang.Get())
	}
	if st.Theme != nil {
		cfg.UI.Theme = string(NormalizeThemeMode(string(st.Theme.Get())))
	}
	cfg.UI.ReduceMotion = st.ReduceMotion.Get()
	if err := cfg.Validate(); err != nil {
		return config.Config{}, err
	}
	st.ReconcileHostBoundSecrets(cfg)
	return cfg, nil
}

var errInvalidNumericInput = errors.New("settings: invalid numeric input")

func localizedSettingsError(lang Language, err error) string {
	if err == nil {
		return ""
	}
	c := copyFor(lang)
	if errors.Is(err, errInvalidNumericInput) {
		return c.SettingsInvalidNum
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "workspace_id"):
		return c.ErrWorkspaceID
	case strings.Contains(msg, "qwen region"):
		return c.ErrQwenRegion
	case strings.Contains(msg, "plain http://"):
		return c.ErrPlainHTTP
	case strings.Contains(msg, "clef_account_id"):
		return c.ErrClefAccountID
	case strings.Contains(msg, "custom_base_url") || strings.Contains(msg, "planner.base_url") || strings.Contains(msg, "structured_base_url"):
		return c.ErrInvalidBaseURL
	case strings.Contains(msg, "custom_model") || strings.Contains(msg, "qwen_model") || strings.Contains(msg, "gemini_model") || strings.Contains(msg, "openai_model") || strings.Contains(msg, "clef_model") || strings.Contains(msg, "planner.model") || strings.Contains(msg, "structured_model"):
		return c.ErrInvalidModelID
	case errors.Is(err, config.ErrSecretNotFound) || strings.Contains(msg, "secret not found") || strings.Contains(msg, "empty api key"):
		return c.ErrSecretMissing
	case strings.Contains(msg, "unauthorized") || strings.Contains(msg, "401") || strings.Contains(msg, "403"):
		return c.ErrAuthFailed
	case strings.Contains(msg, "404"):
		return c.ErrEndpointNotFound
	case strings.Contains(msg, "429"):
		return c.ErrRateLimited
	case strings.Contains(msg, "max_toggle_ptt"):
		return c.ErrTogglePTTBounds
	case strings.Contains(msg, "max_session_minutes"):
		return c.ErrSessionMinBounds
	case strings.Contains(msg, "soft_cost"):
		return c.ErrSoftCostExceeds
	case errors.Is(err, config.ErrSecretStoreUnsupported) || strings.Contains(msg, "secret store") || strings.Contains(msg, "keychain") || strings.Contains(msg, "credential"):
		return c.ErrKeychainLocked
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "timed out") || strings.Contains(msg, "deadline exceeded"):
		return c.ErrProbeTimeout
	case strings.Contains(msg, "unreachable") || strings.Contains(msg, "tls") || strings.Contains(msg, "dial"):
		return c.ErrNetworkUnreachable
	default:
		return c.ErrGenericSettings
	}
}

// SettingsWindowOptions builds the unified native Glacier Control Center window.
// Caller MUST apply win.SetContentProtection(true) immediately upon creation.
func SettingsWindowOptions(state *SettingsState) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:         copyFor(state.Lang.Get()).SettingsTitle,
		Width:         780,
		Height:        560,
		Hidden:        true,
		DisableResize: false,
		Content:       ui.View(func() { RenderSettings(state) }),
	}
}

var (
	ccShell = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(tokCanvas),
	)
	ccSidebar = s.Of(
		s.Width(216),
		s.Height(s.Fill),
		s.NoShrink(true),
		s.Background(tokSidebar),
		s.BorderWidth(0, 1, 0, 0),
		s.BorderColor(tokBorder),
		s.Padding(s.Pad(20, 12, 16, 12)),
		s.Gap(4),
	)
	ccNavItemBase = s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(9, 12)),
		s.Gap(10),
		s.Align(s.Center),
		s.Radius(10),
		s.Cursor(s.CursorPointer),
	)
	ccContentScroll = s.Of(
		s.Width(s.Fill),
		s.Grow(1),
		s.Background(tokCanvas),
	)
	ccContentInner = s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(24, 28, 24, 28)),
		s.Gap(16),
	)
	ccFooter = s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(14, 28)),
		s.Gap(10),
		s.Align(s.Center),
		s.Background(tokSurface),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(tokBorder),
	)
	ccSegmentTrack = s.Of(
		s.Padding(3),
		s.Gap(3),
		s.Align(s.Center),
		s.Radius(10),
		s.Background(tokSurfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
	)
	ccInputStyle = s.Of(
		s.Radius(10),
		s.Padding(s.Pad(8, 12)),
		s.FontSize(13),
		s.Background(tokSurfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.TextColor(tokInkPrimary),
		s.PlaceholderColor(tokInkMuted),
	)
)

// renderSegmentedControl renders a crisp Apple/Glacier segmented selector.
func renderSegmentedControl(options []struct{ Value, Label string }, activeVal string, onSelect func(string)) {
	ui.Row().Style(ccSegmentTrack).Children(func() {
		for _, opt := range options {
			o := opt
			selected := o.Value == activeVal
			itemStyle := s.Of(
				s.Padding(s.Pad(6, 14)),
				s.Radius(7),
				s.Cursor(s.CursorPointer),
				s.Align(s.Center),
				s.Justify(s.Center),
			)
			txtColor := tokInkSecondary
			txtWeight := s.Medium
			if selected {
				itemStyle = s.Of(
					itemStyle,
					s.Background(tokSurface),
					s.Shadow(shadowCard),
				)
				txtColor = tokInkPrimary
				txtWeight = s.Semibold
			} else {
				itemStyle = s.Of(itemStyle, s.Background(s.Transparent), s.Hover(s.Background(tokSurfaceHover)))
			}
			ui.Row().Style(itemStyle).Label(o.Label).OnClick(func() {
				if onSelect != nil {
					onSelect(o.Value)
				}
			}).Children(func() {
				ui.Text(o.Label).Style(s.FontSize(13), s.FontWeight(txtWeight), s.TextColor(txtColor), s.NoWrap(true))
			})
		}
	})
}

func renderCompactChip(label string, selected bool, onClick func()) {
	chipStyle := s.Of(
		s.Padding(s.Pad(5, 11)),
		s.Radius(8),
		s.Cursor(s.CursorPointer),
		s.Align(s.Center),
		s.Justify(s.Center),
	)
	txtCol := tokInkSecondary
	txtWt := s.Medium
	if selected {
		chipStyle = s.Of(
			chipStyle,
			s.Background(tokAccentSoft),
			s.BorderWidth(1),
			s.BorderColor(tokAccent),
		)
		txtCol = tokAccentInk
		txtWt = s.Semibold
	} else {
		chipStyle = s.Of(
			chipStyle,
			s.Background(tokSurfaceSubtle),
			s.BorderWidth(1),
			s.BorderColor(tokBorder),
			s.Hover(s.Background(tokSurfaceHover)),
		)
	}
	ui.Row().Style(chipStyle).Label(label).OnClick(func() {
		if onClick != nil {
			onClick()
		}
	}).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(txtWt), s.TextColor(txtCol), s.NoWrap(true))
	})
}

func permStatusTone(raw string) statusTone {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "granted", "not_required":
		return toneOK
	case "denied", "not_determined":
		return toneWarn
	default:
		return toneNeutral
	}
}

func parseResolutionToken(tok string) (string, bool) {
	clean := strings.Trim(strings.ToLower(strings.TrimSpace(tok)), "()[]")
	parts := strings.Split(clean, "x")
	if len(parts) != 2 {
		return "", false
	}
	w, err1 := strconv.Atoi(parts[0])
	h, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return "", false
	}
	return fmt.Sprintf("%d × %d", w, h), true
}

func splitDisplayMeta(choice DisplayChoice, c Copy) (name, meta string) {
	lbl := strings.TrimSpace(choice.Label)
	var res string
	if idx := strings.LastIndex(lbl, "("); idx > 0 && strings.HasSuffix(lbl, ")") {
		inner := strings.TrimSpace(lbl[idx+1 : len(lbl)-1])
		if parsed, ok := parseResolutionToken(inner); ok {
			res = parsed
		}
		lbl = strings.TrimSpace(lbl[:idx])
	}
	if fields := strings.Fields(lbl); len(fields) >= 2 {
		kept := make([]string, 0, len(fields))
		for _, f := range fields {
			if parsed, ok := parseResolutionToken(f); ok {
				if res == "" {
					res = parsed
				}
				continue
			}
			kept = append(kept, f)
		}
		if len(kept) > 0 {
			lbl = strings.Join(kept, " ")
		}
	}
	if lbl == "" || strings.HasPrefix(strings.ToLower(lbl), "display ") || strings.HasPrefix(lbl, `\\.\DISPLAY`) {
		if choice.Primary {
			name = c.DisplayPrimaryLabel
		} else {
			name = c.DisplayExternalLabel
		}
	} else {
		name = lbl
	}
	role := c.DisplayExternalLabel
	if choice.Primary {
		role = c.DisplayPrimaryLabel
	}
	if res != "" {
		return name, role + " · " + res
	}
	return name, role
}

// RenderSettings builds the 100% Native Signals Glacier Ceramic Control Center.
func RenderSettings(state *SettingsState) {
	ctx := ui.Current()
	mode := ThemeLight
	if state.Theme != nil {
		mode = state.Theme.Peek()
	}
	applyGlacierTheme(ctx, mode, false)
	if state.Theme != nil {
		ui.Watch(func() ThemeMode { return state.Theme.Get() }, func(next, _ ThemeMode) {
			applyGlacierTheme(ctx, next, false)
		})
	}
	if state.OnContext != nil {
		state.OnContext(ctx)
	}

	// Refresh KeyConfigured and invalidate in-flight probes whenever any model/preset/key field changes (Astra R06).
	ui.Watch(state.Provider.Get, func(_, _ string) {
		state.KeyDraft.Set("")
		state.setFeedback("", false)
		state.invalidateProviderProbe()
		if state.OnProviderChanged != nil {
			state.KeyConfigured.Set(state.OnProviderChanged(state.ActiveSecretKey()))
		}
	})
	ui.Watch(state.providerProbeSignature, func(_, _ string) {
		state.invalidateProviderProbe()
	})
	ui.Watch(state.KeyDraft.Get, func(_, _ string) {
		state.credRev.Add(1)
		state.invalidateProviderProbe()
	})
	if state.DecisionBackend != nil {
		ui.Watch(state.DecisionBackend.Get, func(_, _ string) {
			if state.DecisionKeyDraft != nil {
				state.DecisionKeyDraft.Set("")
			}
			state.invalidateDecisionProbe()
			if state.DecisionKeyConfigured != nil && state.OnProviderChanged != nil {
				sk := state.ActiveDecisionSecretKey()
				configured := sk != "" && state.OnProviderChanged(sk)
				if !configured && config.DecisionBackend(state.DecisionBackend.Get()) == config.DecisionBackendGemini {
					configured = state.OnProviderChanged(config.SecretKeyGeminiAPIKey)
				}
				state.DecisionKeyConfigured.Set(configured)
			}
		})
	}
	ui.Watch(state.decisionProbeSignature, func(_, _ string) {
		state.invalidateDecisionProbe()
	})
	if state.DecisionKeyDraft != nil {
		ui.Watch(state.DecisionKeyDraft.Get, func(_, _ string) {
			state.decCredRev.Add(1)
			state.invalidateDecisionProbe()
		})
	}
	ui.Watch(state.plannerProbeSignature, func(_, _ string) {
		state.invalidatePlannerProbe()
	})
	if state.PlannerKeyDraft != nil {
		ui.Watch(state.PlannerKeyDraft.Get, func(_, _ string) {
			state.planCredRev.Add(1)
			state.invalidatePlannerProbe()
		})
	}

	reduceFn := func() bool {
		return state.ReduceMotion != nil && state.ReduceMotion.Get()
	}

	openURL := func(target string) {
		if state.OnOpenURL != nil {
			state.OnOpenURL(target)
			return
		}
		if ctx != nil {
			ctx.OpenURL(target)
		}
	}

	ui.Row().Style(ccShell).Children(func() {
		// 1. Left Glacier Ceramic Navigation Sidebar (216px).
		ui.Column().Style(ccSidebar).Children(func() {
			// Brand Header
			ui.Row().Style(s.Width(s.Fill), s.Padding(s.Pad(2, 8, 14, 8)), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Image(iconBrandLogo).Style(s.Width(30), s.Height(30), s.NoShrink(true))
				ui.Text(func() string { return copyFor(state.Lang.Get()).AppTitle }).Style(
					s.FontSize(15),
					s.FontWeight(s.Semibold),
					s.TextColor(tokInkPrimary),
					s.LetterSpacing(-0.2),
				)
			})

			// 7 Clean Navigation Pills
			ui.Dynamic(func() {
				c := copyFor(state.Lang.Get())
				active := TabModels
				if state.ActiveTab != nil {
					active = state.ActiveTab.Get()
				}
				navItems := []struct {
					Tab   SettingsTab
					Icon  *ui.SVG
					Label string
				}{
					{TabGeneral, iconSliders, c.NavGeneral},
					{TabModels, iconSparkles, c.NavModels},
					{TabScreenPerms, iconMonitor, c.NavScreenPerms},
					{TabVoice, iconMic, c.NavVoice},
					{TabPrivacyBudget, iconLock, c.NavPrivacyBudget},
					{TabPracticeReplay, iconPlay, c.NavPracticeReplay},
					{TabAbout, iconInfo, c.NavAbout},
				}
				for _, item := range navItems {
					it := item
					isActive := it.Tab == active
					rowStyle := ccNavItemBase
					iconCol := tokInkMuted
					txtCol := tokInkSecondary
					txtWt := s.Medium
					if isActive {
						rowStyle = s.Of(
							ccNavItemBase,
							s.Background(tokSurface),
							s.BorderWidth(1),
							s.BorderColor(tokBorder),
							s.Shadow(shadowCard),
						)
						iconCol = tokAccent
						txtCol = tokInkPrimary
						txtWt = s.Semibold
					} else {
						rowStyle = s.Of(ccNavItemBase, s.Background(s.Transparent), s.Hover(s.Background(tokSurfaceHover)))
					}
					ui.Row().Style(rowStyle).Label(it.Label).OnClick(func() {
						if state.ActiveTab != nil {
							state.ActiveTab.Set(it.Tab)
						}
					}).Children(func() {
						ui.Icon(it.Icon).Style(s.Width(16), s.Height(16), s.TextColor(iconCol), s.NoShrink(true))
						ui.Text(it.Label).Style(s.FontSize(13), s.FontWeight(txtWt), s.TextColor(txtCol), s.NoWrap(true))
					})
				}
			})

			ui.Spacer()

			// Calm Read-Only Safety Indicator at sidebar base
			ui.Row().Style(s.Padding(s.Pad(8, 10)), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconShield).Style(s.Width(14), s.Height(14), s.TextColor(tokStatusOKFg))
				ui.Text(func() string { return copyFor(state.Lang.Get()).ModeTutor }).Style(styleMutedCaption)
			})
		})

		// 2. Right Workspace Column (Scrollable Content + Sticky Footer).
		ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Background(tokCanvas)).Children(func() {
			ui.ScrollView().Style(ccContentScroll).Children(func() {
				ui.Column().Style(ccContentInner).Children(func() {
					ui.Dynamic(func() {
						lang := state.Lang.Get()
						c := copyFor(lang)
						tab := TabModels
						if state.ActiveTab != nil {
							tab = state.ActiveTab.Get()
						}

						switch tab {
						case TabGeneral:
							renderGeneralTab(state, c)
						case TabModels:
							renderModelsTab(ctx, state, c)
						case TabScreenPerms:
							renderScreenPermsTab(state, lang, c)
						case TabVoice:
							renderVoiceTab(state, c)
						case TabPrivacyBudget:
							renderPrivacyBudgetTab(state, c)
						case TabPracticeReplay:
							renderPracticeReplayTab(state, lang, c)
						case TabAbout:
							renderAboutTab(ctx, state, c, reduceFn, openURL)
						}
					})
				})
			})

			// Sticky Bottom Action Bar (Feedback + Close + Primary Save Changes)
			ui.Row().Style(ccFooter).Children(func() {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center)).Children(func() {
					ui.Dynamic(func() {
						msg := strings.TrimSpace(state.FeedbackText.Get())
						if msg == "" {
							return
						}
						col := tokStatusOKFg
						if state.FeedbackError != nil && state.FeedbackError.Get() {
							col = tokStatusDangerFg
						}
						ui.Text(msg).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(col), s.MaxLines(2), s.Grow(1), s.MinWidth(0))
					})
				})
				ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(func() string {
					return copyFor(state.Lang.Get()).SettingsCloseBtn
				}).OnClick(func() {
					state.ClearDraft()
					if state.OnClose != nil {
						state.OnClose()
					}
				}).Children(func() {
					ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsCloseBtn }).Style(
						s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true),
					)
				})

				ui.Row().Style(stylePrimaryPillBtn, s.NoShrink(true)).Label(func() string {
					return copyFor(state.Lang.Get()).SettingsSaveBtn
				}).Disabled(func() bool {
					return state.Saving != nil && state.Saving.Get()
				}).OnClick(func() {
					// Auto-save any typed API key drafts so users who click "Save Changes" never lose them.
					if strings.TrimSpace(state.KeyDraft.Get()) != "" && state.ActiveSecretKey() != "" {
						if err := state.SaveAPIKeyFromDraft(); err != nil {
							return
						}
					}
					if state.DecisionKeyDraft != nil && strings.TrimSpace(state.DecisionKeyDraft.Get()) != "" && state.ActiveDecisionSecretKey() != "" {
						if err := state.saveDraftSecret(state.ActiveDecisionSecretKey(), state.DecisionKeyDraft, state.DecisionKeyConfigured); err != nil {
							return
						}
					}
					if state.PlannerKeyDraft != nil && strings.TrimSpace(state.PlannerKeyDraft.Get()) != "" {
						if err := state.saveDraftSecret(config.SecretKeyPlannerAPIKey, state.PlannerKeyDraft, state.PlannerKeyConfigured); err != nil {
							return
						}
					}
					cfg, err := state.BuildConfig()
					if err != nil {
						state.setFeedback(localizedSettingsError(state.Lang.Get(), err), true)
						return
					}
					if state.OnSaveConfig != nil {
						if state.Saving != nil {
							state.Saving.Set(true)
						}
						mySaveGen := state.saveGen.Add(1)
						mySyncGen := state.syncGen.Load()
						go func(nextCfg config.Config, sGen, yGen uint64) {
							saveErr := state.OnSaveConfig(nextCfg)
							ctx.Post(func() {
								if state.saveGen.Load() == sGen && state.Saving != nil {
									state.Saving.Set(false)
								}
								if state.saveGen.Load() != sGen || state.syncGen.Load() != yGen {
									return
								}
								if saveErr != nil {
									state.setFeedback(localizedSettingsError(state.Lang.Get(), saveErr), true)
									return
								}
								state.baseCfg = nextCfg.Clone()
								c := copyFor(state.Lang.Get())
								if nextCfg.Provider.Active != config.ProviderMock && len(nextCfg.Share.AuthorizedDisplayIDs) == 0 && nextCfg.Share.DefaultShareMode != domain.ShareFollowActive {
									state.setFeedback(c.SettingsNoDisplayWarn, false)
								} else {
									state.setFeedback(c.SettingsSavedOK, false)
								}
							})
						}(cfg, mySaveGen, mySyncGen)
						return
					}
					state.baseCfg = cfg.Clone()
					state.setFeedback(copyFor(state.Lang.Get()).SettingsSavedOK, false)
				}).Children(func() {
					ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsSaveBtn }).Style(
						s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true),
					)
				})
			})
		})
	})
}

func renderGeneralTab(state *SettingsState, c Copy) {
	ui.Text(c.NavGeneral).Style(stylePageTitle)

	ui.Column().Style(styleCard).Children(func() {
		// Language Picker (Follow System + 8 native languages, clean wrapped grid)
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Text(c.SettingsLangLabel).Style(styleBodyLabel)
			curPref := state.Lang.Get()
			if state.LangPref != nil {
				curPref = state.LangPref.Get()
			}
			opts := SupportedLanguageOptions(c)
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
				for _, opt := range opts {
					o := opt
					renderCompactChip(o.NativeLabel, o.Code == curPref, func() {
						if state.LangPref != nil {
							state.LangPref.Set(o.Code)
						}
						if state.OnLangPrefChange != nil {
							state.OnLangPrefChange(o.Code)
							return
						}
						resolved := ResolveEffectiveLanguage(o.Code)
						if state.Lang.Get() != resolved {
							state.Lang.Set(resolved)
							if state.OnLangChange != nil {
								state.OnLangChange(resolved)
							}
						}
					})
				}
			})
		})

		renderGlacierDivider()

		// Appearance Theme
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(c.SettingsAppearanceLabel).Style(styleBodyLabel)
			ui.Spacer()
			curTheme := ThemeLight
			if state.Theme != nil {
				curTheme = state.Theme.Get()
			}
			renderSegmentedControl([]struct{ Value, Label string }{
				{string(ThemeLight), c.ThemeLightLabel},
				{string(ThemeDark), c.ThemeDarkLabel},
				{string(ThemeSystem), c.ThemeSystemLabel},
			}, string(curTheme), func(val string) {
				next := NormalizeThemeMode(val)
				if state.Theme != nil && state.Theme.Get() != next {
					state.Theme.Set(next)
					if state.OnThemeChange != nil {
						state.OnThemeChange(next)
					}
				}
			})
		})

		renderGlacierDivider()

		// Floating LiveBar 1-click Restore Row
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(c.SettingsLiveBarRow).Style(styleBodyLabel)
			ui.Spacer()
			ui.Row().Style(styleGhostPillBtn).Label(c.SettingsShowLiveBarBtn).OnClick(func() {
				if state.OnShowLiveBar != nil {
					state.OnShowLiveBar()
				}
			}).Children(func() {
				ui.Icon(iconEye).Style(s.Width(14), s.Height(14), s.TextColor(tokAccent))
				ui.Text(c.SettingsShowLiveBarBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
		})

		renderGlacierDivider()

		// Reduce Motion
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(c.SettingsReduceMotion).Style(styleBodyLabel)
			ui.Spacer()
			ui.Switch(state.ReduceMotion, "").Label(c.SettingsReduceMotion)
		})
	})

	// Global Shortcuts Card (MyGo beta.14 interactive ShortcutRecorder + conflict guard)
	ui.Text(c.SettingsShortcutsSec).Style(styleSectionTitle)
	ui.Column().Style(styleCard).Children(func() {
		renderInteractiveShortcutsCard(state, c)
	})
}

func renderShortcutRow(label string, keys []string) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text(label).Style(styleBodyLabel)
		ui.Spacer()
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			for _, k := range keys {
				ui.Box().Style(styleKeycap).Children(func() {
					ui.Text(k).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary), s.NoWrap(true))
				})
			}
		})
	})
}

func renderModelsTab(ctx *ui.Context, state *SettingsState, c Copy) {
	sub := ModelsSubRealtime
	if state.ModelsSub != nil {
		sub = state.ModelsSub.Get()
	}

	// Title + Top Multi-Tier Segmented Switcher on the SAME row
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Text(c.SettingsProviderSec).Style(stylePageTitle)
		ui.Spacer()
		renderSegmentedControl([]struct{ Value, Label string }{
			{"realtime", c.ModelsSubRealtimeLabel},
			{"decision", c.ModelsSubDecisionLabel},
			{"grounding", v030Label(state.Lang.Get(), "sub_grounding")},
			{"planner", c.ModelsSubPlannerLabel},
			{"speech", v030Label(state.Lang.Get(), "sub_speech")},
		}, modelsSubValue(sub), func(val string) {
			if state.ModelsSub == nil {
				return
			}
			switch val {
			case "decision":
				state.ModelsSub.Set(ModelsSubDecision)
			case "grounding":
				state.ModelsSub.Set(ModelsSubGrounding)
			case "planner":
				state.ModelsSub.Set(ModelsSubPlanner)
			case "speech":
				state.ModelsSub.Set(ModelsSubSpeech)
			default:
				state.ModelsSub.Set(ModelsSubRealtime)
			}
		})
	})

	switch sub {
	case ModelsSubDecision:
		renderDecisionModelSubTab(ctx, state, c)
		return
	case ModelsSubGrounding:
		renderProfileStrip(state, c)
		renderGroundingSubTab(ctx, state, c)
		return
	case ModelsSubPlanner:
		renderPlannerModelSubTab(ctx, state, c)
		return
	case ModelsSubSpeech:
		renderProfileStrip(state, c)
		renderSpeechSubTab(ctx, state, c)
		return
	}

	renderRealtimeModelSubTab(ctx, state, c)
}

func modelsSubValue(sub ModelsSubTab) string {
	switch sub {
	case ModelsSubDecision:
		return "decision"
	case ModelsSubGrounding:
		return "grounding"
	case ModelsSubPlanner:
		return "planner"
	case ModelsSubSpeech:
		return "speech"
	default:
		return "realtime"
	}
}

func renderDecisionModelSubTab(ctx *ui.Context, state *SettingsState, c Copy) {
	curStrat := string(config.DecisionStrategyLocalFirst)
	if state.DecisionStrategy != nil {
		curStrat = state.DecisionStrategy.Get()
	}
	curBackend := config.DecisionBackendLocal
	if state.DecisionBackend != nil {
		curBackend = config.DecisionBackend(state.DecisionBackend.Get())
	}

	// Routing Strategy Selector Card
	ui.Row().Style(styleCard, s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Text(c.DecisionStrategyLabel).Style(styleBodyLabel)
		ui.Spacer()
		renderSegmentedControl([]struct{ Value, Label string }{
			{string(config.DecisionStrategyLocalOnly), c.StrategyLocalOnlyLabel},
			{string(config.DecisionStrategyLocalFirst), c.StrategyLocalFirstLabel},
			{string(config.DecisionStrategyHybrid), c.StrategyHybridLabel},
		}, curStrat, func(val string) {
			if state.DecisionStrategy != nil {
				state.DecisionStrategy.Set(val)
			}
		})
	})

	type decCardDef struct {
		ID      config.DecisionBackend
		Name    string
		Version func() string
		Icon    *ui.SVG
		Tint    s.Color
		Fg      s.Color
	}

	renderDecCard := func(def decCardDef) {
		selected := def.ID == curBackend
		cardStyle := s.Of(
			s.Grow(1),
			s.Padding(s.Pad(10, 12)),
			s.Gap(10),
			s.Align(s.Center),
			s.Radius(12),
			s.Background(tokSurface),
			s.Cursor(s.CursorPointer),
		)
		if selected {
			cardStyle = s.Of(cardStyle, s.BorderWidth(2), s.BorderColor(tokAccent), s.Shadow(shadowCard))
		} else {
			cardStyle = s.Of(cardStyle, s.BorderWidth(1), s.BorderColor(tokBorder), s.Hover(s.Background(tokSurfaceSubtle)))
		}
		ui.Row().Style(cardStyle).Label(def.Name).OnClick(func() {
			if state.DecisionBackend != nil {
				state.DecisionBackend.Set(string(def.ID))
			}
			// Auto-upgrade from local_only -> local_first when user deliberately picks a cloud L1 decider.
			if def.ID != config.DecisionBackendLocal && state.DecisionStrategy != nil && state.DecisionStrategy.Get() == string(config.DecisionStrategyLocalOnly) {
				state.DecisionStrategy.Set(string(config.DecisionStrategyLocalFirst))
			}
		}).Children(func() {
			renderIconTile(def.Icon, def.Tint, def.Fg)
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(def.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.NoWrap(true))
				ui.Text(def.Version).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(tokAccentInk), s.NoWrap(true))
			})
			renderCheckCircle(selected)
		})
	}

	// 2x2 Decision Backend Grid (L0 Local / Gemini Decision 2 / Cloudflare Clef / Fast Structured LLM)
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			renderDecCard(decCardDef{
				ID:      config.DecisionBackendLocal,
				Name:    c.DecisionLocalName,
				Version: func() string { return "L0 · <1 ms" },
				Icon:    iconShield,
				Tint:    tokStatusOKBg,
				Fg:      tokStatusOKFg,
			})
			renderDecCard(decCardDef{
				ID:   config.DecisionBackendGemini,
				Name: c.DecisionGeminiName,
				Version: func() string {
					if state.DecisionGeminiModel != nil && strings.TrimSpace(state.DecisionGeminiModel.Get()) != "" {
						return strings.TrimSpace(state.DecisionGeminiModel.Get())
					}
					return config.DefaultDecisionGeminiModel
				},
				Icon: iconSparkles,
				Tint: tokAccentSoft,
				Fg:   tokAccent,
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			renderDecCard(decCardDef{
				ID:   config.DecisionBackendClef,
				Name: c.DecisionClefName,
				Version: func() string {
					if state.DecisionClefModel != nil && strings.TrimSpace(state.DecisionClefModel.Get()) != "" {
						return strings.TrimSpace(state.DecisionClefModel.Get())
					}
					return config.DefaultDecisionClefModel
				},
				Icon: iconZap,
				Tint: tokAccentSoft,
				Fg:   tokAccentStrong,
			})
			renderDecCard(decCardDef{
				ID:   config.DecisionBackendStructured,
				Name: c.DecisionStructuredName,
				Version: func() string {
					if state.DecisionStructuredModel != nil && strings.TrimSpace(state.DecisionStructuredModel.Get()) != "" {
						return strings.TrimSpace(state.DecisionStructuredModel.Get())
					}
					return config.DefaultDecisionStructuredModel
				},
				Icon: iconCpu,
				Tint: tokAccentSoft,
				Fg:   tokAccent,
			})
		})
	})

	if curBackend == config.DecisionBackendLocal || curStrat == string(config.DecisionStrategyLocalOnly) {
		ui.Row().Style(styleCard, s.Align(s.Center)).Children(func() {
			renderIconTile(iconShield, tokStatusOKBg, tokStatusOKFg)
			ui.Text(c.DecisionLocalNote).Style(s.FontSize(13), s.TextColor(tokInkSecondary), s.Grow(1))
		})
		return
	}

	// Cloud L1 Decision Configuration Card
	ui.Column().Style(styleCard).Children(func() {
		// API Key + Test Connection
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(c.SettingsAPIKey).Style(styleBodyLabel)
				ui.Spacer()
				renderStatusPill(func() string {
					if state.DecisionKeyConfigured != nil && state.DecisionKeyConfigured.Get() {
						return c.SettingsKeySaved
					}
					return c.SettingsKeyNotSet
				}, func() statusTone {
					if state.DecisionKeyConfigured != nil && state.DecisionKeyConfigured.Get() {
						return toneOK
					}
					return toneWarn
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.TextInput(state.DecisionKeyDraft).Password(true).Placeholder("••••••••••••").Style(ccInputStyle, s.Grow(1)).Label(c.SettingsAPIKey)
				ui.Row().Style(stylePrimaryPillBtn).Label(c.SettingsSaveKey).OnClick(func() {
					_ = state.saveDraftSecret(state.ActiveDecisionSecretKey(), state.DecisionKeyDraft, state.DecisionKeyConfigured)
				}).Children(func() {
					ui.Text(c.SettingsSaveKey).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				})
				ui.Row().Style(styleGhostPillBtn).Label(c.SettingsClearKey).OnClick(func() {
					state.DecisionKeyDraft.Set("")
					sk := state.ActiveDecisionSecretKey()
					if sk == "" {
						return
					}
					if state.OnClearKey != nil {
						if err := state.OnClearKey(sk); err != nil {
							state.setFeedback(localizedSettingsError(state.Lang.Get(), err), true)
						} else if state.DecisionKeyConfigured != nil {
							state.DecisionKeyConfigured.Set(false)
							state.decCredRev.Add(1)
							state.invalidateDecisionProbe()
							state.setFeedback(c.SettingsKeyNotSet, false)
						}
					}
				}).Children(func() {
					ui.Text(c.SettingsClearKey).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})
			})

			// Test Connection Row
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(c.SettingsTestConnBtn).Disabled(func() bool {
					return state.DecisionTesting != nil && state.DecisionTesting.Get()
				}).OnClick(func() {
					cfg, err := state.BuildConfig()
					if err != nil {
						state.setDecisionConnResult(localizedSettingsError(state.Lang.Get(), err), true)
						return
					}
					if state.OnTestDecisionConnection == nil {
						state.setDecisionConnResult(c.SettingsTestConnOK, false)
						return
					}
					draftCopy := []byte(strings.TrimSpace(state.DecisionKeyDraft.Get()))
					if state.DecisionTesting != nil {
						state.DecisionTesting.Set(true)
					}
					state.setDecisionConnResult(c.SettingsTestingConn, false)
					myGen := state.decProbeGen.Add(1)
					expectedSig := state.decisionProbeSignature()
					go func(probeCfg config.Config, keyBuf []byte, gen uint64, sig string) {
						defer config.ZeroBytes(keyBuf)
						lat, probeErr := state.OnTestDecisionConnection(probeCfg, keyBuf)
						ctx.Post(func() {
							if state.decProbeGen.Load() != gen || state.decisionProbeSignature() != sig {
								return
							}
							if state.DecisionTesting != nil {
								state.DecisionTesting.Set(false)
							}
							curC := copyFor(state.Lang.Get())
							if probeErr != nil {
								state.setDecisionConnResult(curC.SettingsTestConnFail+": "+localizedSettingsError(state.Lang.Get(), probeErr), true)
								return
							}
							state.setDecisionConnResult(fmt.Sprintf("✓ %s (%d ms)", curC.SettingsTestConnOK, lat.Milliseconds()), false)
						})
					}(cfg, draftCopy, myGen, expectedSig)
				}).Children(func() {
					ui.Icon(iconZap).Style(s.Width(14), s.Height(14), s.TextColor(tokAccent))
					ui.Text(func() string {
						curC := copyFor(state.Lang.Get())
						if state.DecisionTesting != nil && state.DecisionTesting.Get() {
							return curC.SettingsTestingConn
						}
						return curC.SettingsTestConnBtn
					}).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})

				ui.Dynamic(func() {
					if state.DecisionConnText != nil {
						if res := strings.TrimSpace(state.DecisionConnText.Get()); res != "" {
							col := tokStatusOKFg
							if state.DecisionConnError != nil && state.DecisionConnError.Get() {
								col = tokStatusDangerFg
							}
							ui.Text(res).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(col), s.Grow(1), s.MaxLines(2))
							return
						}
					}
					hint := c.SettingsKeyNotice
					if curBackend == config.DecisionBackendGemini {
						hint = c.DecisionGeminiKeyReuse
					} else if curBackend == config.DecisionBackendStructured {
						hint = c.SettingsKeyOptionalLoopback
					}
					ui.Text(hint).Style(styleMutedCaption, s.Grow(1))
				})
			})
		})

		renderGlacierDivider()

		switch curBackend {
		case config.DecisionBackendGemini:
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
				ui.TextInput(state.DecisionGeminiModel).Placeholder(config.DefaultDecisionGeminiModel).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsModelVersion)
			})
		case config.DecisionBackendClef:
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(c.DecisionClefAccountID).Style(styleBodyLabel)
				ui.TextInput(state.DecisionClefAccountID).Placeholder("cloudflare-account-id").Style(ccInputStyle, s.Grow(1)).Label(c.DecisionClefAccountID)
			})
			renderGlacierDivider()
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
					ui.TextInput(state.DecisionClefModel).Placeholder(config.DefaultDecisionClefModel).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsModelVersion)
				})
				ui.Dynamic(func() {
					cur := strings.TrimSpace(state.DecisionClefModel.Get())
					ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
						for _, ver := range []string{"@cf/cloudflare/clef-flash", "@cf/cloudflare/clef-2"} {
							v := ver
							renderCompactChip(v, cur == v, func() { state.DecisionClefModel.Set(v) })
						}
					})
				})
			})
		case config.DecisionBackendStructured:
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text(c.SettingsCustomPresets).Style(styleBodyLabel)
				ui.Dynamic(func() {
					curURL := strings.TrimRight(strings.TrimSpace(state.DecisionStructuredURL.Get()), "/")
					ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
						for _, pr := range DecisionStructuredPresets(c) {
							p := pr
							renderCompactChip(p.Label, strings.EqualFold(curURL, p.BaseURL), func() {
								state.ApplyDecisionStructuredPreset(p)
							})
						}
					})
				})
			})
			renderGlacierDivider()
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(c.SettingsCustomBaseURL).Style(styleBodyLabel)
				ui.TextInput(state.DecisionStructuredURL).Placeholder(config.DefaultDecisionStructuredURL).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsCustomBaseURL)
			})
			renderGlacierDivider()
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
				ui.TextInput(state.DecisionStructuredModel).Placeholder(config.DefaultDecisionStructuredModel).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsModelVersion)
			})
		}
	})
}

func renderPlannerModelSubTab(ctx *ui.Context, state *SettingsState, c Copy) {
	// Toggle Card: Enable Independent L3 General Planner LLM
	ui.Column().Style(styleCard).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text(c.PlannerEnableLabel).Style(styleBodyLabel)
				ui.Text(c.PlannerEnableHint).Style(styleMutedCaption)
			})
			ui.Switch(state.PlannerEnabled, "").Label(c.PlannerEnableLabel)
		})
	})

	// Configuration Card (always editable so users can pre-configure DeepSeek / Claude / GPT / Ollama cleanly!)
	ui.Column().Style(styleCard).Children(func() {
		// 5 One-Click Presets (DeepSeek, DeepSeek R1, OpenAI, Claude, Local Ollama)
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Text(c.SettingsCustomPresets).Style(styleBodyLabel)
			ui.Dynamic(func() {
				curURL := strings.TrimRight(strings.TrimSpace(state.PlannerBaseURL.Get()), "/")
				curModel := strings.TrimSpace(state.PlannerModel.Get())
				ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
					for _, pr := range PlannerPresets(c) {
						p := pr
						active := strings.EqualFold(curURL, p.BaseURL) && curModel == p.Model
						renderCompactChip(p.Label, active, func() {
							state.ApplyPlannerPreset(p)
							if state.PlannerEnabled != nil && !state.PlannerEnabled.Get() {
								state.PlannerEnabled.Set(true)
							}
						})
					}
				})
			})
		})

		renderGlacierDivider()

		// Dedicated OS Keychain API Key + Save + Clear + Test Connection
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(c.SettingsAPIKey).Style(styleBodyLabel)
				ui.Spacer()
				renderStatusPill(func() string {
					if state.PlannerKeyConfigured != nil && state.PlannerKeyConfigured.Get() {
						return c.SettingsKeySaved
					}
					return c.SettingsKeyNotSet
				}, func() statusTone {
					if state.PlannerKeyConfigured != nil && state.PlannerKeyConfigured.Get() {
						return toneOK
					}
					return toneWarn
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.TextInput(state.PlannerKeyDraft).Password(true).Placeholder("••••••••••••").Style(ccInputStyle, s.Grow(1)).Label(c.SettingsAPIKey)
				ui.Row().Style(stylePrimaryPillBtn).Label(c.SettingsSaveKey).OnClick(func() {
					_ = state.saveDraftSecret(config.SecretKeyPlannerAPIKey, state.PlannerKeyDraft, state.PlannerKeyConfigured)
				}).Children(func() {
					ui.Text(c.SettingsSaveKey).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				})
				ui.Row().Style(styleGhostPillBtn).Label(c.SettingsClearKey).OnClick(func() {
					state.PlannerKeyDraft.Set("")
					if state.OnClearKey != nil {
						if err := state.OnClearKey(config.SecretKeyPlannerAPIKey); err != nil {
							state.setFeedback(localizedSettingsError(state.Lang.Get(), err), true)
						} else if state.PlannerKeyConfigured != nil {
							state.PlannerKeyConfigured.Set(false)
							state.planCredRev.Add(1)
							state.invalidatePlannerProbe()
							state.setFeedback(c.SettingsKeyNotSet, false)
						}
					}
				}).Children(func() {
					ui.Text(c.SettingsClearKey).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(c.SettingsTestConnBtn).Disabled(func() bool {
					return state.PlannerTesting != nil && state.PlannerTesting.Get()
				}).OnClick(func() {
					cfg, err := state.BuildConfig()
					if err != nil {
						state.setPlannerConnResult(localizedSettingsError(state.Lang.Get(), err), true)
						return
					}
					if state.OnTestPlannerConnection == nil {
						state.setPlannerConnResult(c.SettingsTestConnOK, false)
						return
					}
					draftCopy := []byte(strings.TrimSpace(state.PlannerKeyDraft.Get()))
					if state.PlannerTesting != nil {
						state.PlannerTesting.Set(true)
					}
					state.setPlannerConnResult(c.SettingsTestingConn, false)
					myGen := state.planProbeGen.Add(1)
					expectedSig := state.plannerProbeSignature()
					go func(probeCfg config.Config, keyBuf []byte, gen uint64, sig string) {
						defer config.ZeroBytes(keyBuf)
						lat, probeErr := state.OnTestPlannerConnection(probeCfg, keyBuf)
						ctx.Post(func() {
							if state.planProbeGen.Load() != gen || state.plannerProbeSignature() != sig {
								return
							}
							if state.PlannerTesting != nil {
								state.PlannerTesting.Set(false)
							}
							curC := copyFor(state.Lang.Get())
							if probeErr != nil {
								state.setPlannerConnResult(curC.SettingsTestConnFail+": "+localizedSettingsError(state.Lang.Get(), probeErr), true)
								return
							}
							state.setPlannerConnResult(fmt.Sprintf("✓ %s (%d ms)", curC.SettingsTestConnOK, lat.Milliseconds()), false)
						})
					}(cfg, draftCopy, myGen, expectedSig)
				}).Children(func() {
					ui.Icon(iconZap).Style(s.Width(14), s.Height(14), s.TextColor(tokAccent))
					ui.Text(func() string {
						curC := copyFor(state.Lang.Get())
						if state.PlannerTesting != nil && state.PlannerTesting.Get() {
							return curC.SettingsTestingConn
						}
						return curC.SettingsTestConnBtn
					}).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})

				ui.Dynamic(func() {
					if state.PlannerConnText != nil {
						if res := strings.TrimSpace(state.PlannerConnText.Get()); res != "" {
							col := tokStatusOKFg
							if state.PlannerConnError != nil && state.PlannerConnError.Get() {
								col = tokStatusDangerFg
							}
							ui.Text(res).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(col), s.Grow(1), s.MaxLines(2))
							return
						}
					}
					ui.Text(c.SettingsKeyOptionalLoopback).Style(styleMutedCaption, s.Grow(1))
				})
			})
		})

		renderGlacierDivider()

		// API Protocol
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(c.SettingsCustomProtocol).Style(styleBodyLabel)
			ui.Spacer()
			ui.Dynamic(func() {
				curProto := string(config.CustomProtocolOpenAI)
				if state.PlannerProtocol != nil && state.PlannerProtocol.Get() == string(config.CustomProtocolAnthropic) {
					curProto = string(config.CustomProtocolAnthropic)
				}
				renderSegmentedControl([]struct{ Value, Label string }{
					{string(config.CustomProtocolOpenAI), c.ProtocolOpenAILabel},
					{string(config.CustomProtocolAnthropic), c.ProtocolAnthropicLabel},
				}, curProto, func(val string) {
					if state.PlannerProtocol != nil {
						state.PlannerProtocol.Set(val)
					}
				})
			})
		})

		renderGlacierDivider()

		// Base URL
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(c.SettingsCustomBaseURL).Style(styleBodyLabel)
			ui.TextInput(state.PlannerBaseURL).Placeholder(config.DefaultPlannerBaseURL).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsCustomBaseURL)
		})

		renderGlacierDivider()

		// Model Version ID
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
			ui.TextInput(state.PlannerModel).Placeholder(config.DefaultPlannerModel).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsModelVersion)
		})
	})
}

func renderRealtimeModelSubTab(ctx *ui.Context, state *SettingsState, c Copy) {

	activeProv := config.ProviderID(state.Provider.Get())

	type providerCardDef struct {
		ID      config.ProviderID
		Name    string
		Version func() string
		Icon    *ui.SVG
		Tint    s.Color
		Fg      s.Color
	}

	// Sleek horizontal 2x2 provider tiles (~56px tall each) keep API Key + Save + Test Connection
	// comfortably above the fold at 780x560 while surfacing exact model version IDs cleanly.
	renderProvCard := func(prov providerCardDef) {
		selected := prov.ID == activeProv
		cardStyle := s.Of(
			s.Grow(1),
			s.Padding(s.Pad(10, 12)),
			s.Gap(10),
			s.Align(s.Center),
			s.Radius(12),
			s.Background(tokSurface),
			s.Cursor(s.CursorPointer),
		)
		if selected {
			cardStyle = s.Of(
				cardStyle,
				s.BorderWidth(2),
				s.BorderColor(tokAccent),
				s.Shadow(shadowCard),
			)
		} else {
			cardStyle = s.Of(
				cardStyle,
				s.BorderWidth(1),
				s.BorderColor(tokBorder),
				s.Hover(s.Background(tokSurfaceSubtle)),
			)
		}
		ui.Row().Style(cardStyle).Label(prov.Name).OnClick(func() {
			state.Provider.Set(string(prov.ID))
		}).Children(func() {
			renderIconTile(prov.Icon, prov.Tint, prov.Fg)
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(prov.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.NoWrap(true))
				ui.Text(prov.Version).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(tokAccentInk), s.NoWrap(true))
			})
			renderCheckCircle(selected)
		})
	}

	// 2x2 Grid of Real AI Providers (each card shows its exact model version ID)
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			renderProvCard(providerCardDef{
				ID:   config.ProviderQwen,
				Name: c.ProviderQwenName,
				Version: func() string {
					if state.QwenModel != nil && strings.TrimSpace(state.QwenModel.Get()) != "" {
						return strings.TrimSpace(state.QwenModel.Get())
					}
					return config.DefaultQwenModel
				},
				Icon: iconQwenMark,
				Tint: tokAccentSoft,
				Fg:   tokAccent,
			})
			renderProvCard(providerCardDef{
				ID:   config.ProviderGemini,
				Name: c.ProviderGeminiName,
				Version: func() string {
					if state.GeminiModel != nil && strings.TrimSpace(state.GeminiModel.Get()) != "" {
						return strings.TrimSpace(state.GeminiModel.Get())
					}
					return config.DefaultGeminiModel
				},
				Icon: iconSparkles,
				Tint: tokAccentSoft,
				Fg:   tokAccentStrong,
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			renderProvCard(providerCardDef{
				ID:   config.ProviderOpenAI,
				Name: c.ProviderOpenAIName,
				Version: func() string {
					if state.OpenAIModel != nil && strings.TrimSpace(state.OpenAIModel.Get()) != "" {
						return strings.TrimSpace(state.OpenAIModel.Get())
					}
					return config.DefaultOpenAIModel
				},
				Icon: iconCpu,
				Tint: tokAccentSoft,
				Fg:   tokAccent,
			})
			renderProvCard(providerCardDef{
				ID:   config.ProviderCustom,
				Name: c.ProviderCustomName,
				Version: func() string {
					if state.CustomModel != nil && strings.TrimSpace(state.CustomModel.Get()) != "" {
						return strings.TrimSpace(state.CustomModel.Get())
					}
					return config.DefaultCustomModel
				},
				Icon: iconGlobe,
				Tint: tokAccentSoft,
				Fg:   tokAccentStrong,
			})
		})
	})

	// Clearly separated compact bar for Built-in Sandbox Simulator (No Key)
	mockSelected := activeProv == config.ProviderMock
	mockStyle := s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(9, 12)),
		s.Gap(10),
		s.Align(s.Center),
		s.Radius(12),
		s.Background(tokSurface),
		s.Cursor(s.CursorPointer),
	)
	if mockSelected {
		mockStyle = s.Of(mockStyle, s.BorderWidth(2), s.BorderColor(tokAccent), s.Shadow(shadowCard))
	} else {
		mockStyle = s.Of(mockStyle, s.BorderWidth(1), s.BorderColor(tokBorder), s.Hover(s.Background(tokSurfaceSubtle)))
	}
	ui.Row().Style(mockStyle).Label(c.ProviderMockName).OnClick(func() {
		state.Provider.Set(string(config.ProviderMock))
	}).Children(func() {
		ui.Icon(iconCloudOff).Style(s.Width(16), s.Height(16), s.TextColor(tokInkSecondary), s.NoShrink(true))
		ui.Text(c.ProviderMockName).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.NoWrap(true))
		ui.Text("· " + c.ProviderMockTag).Style(styleMutedCaption)
		ui.Spacer()
		renderCheckCircle(mockSelected)
	})

	if mockSelected {
		ui.Row().Style(styleCard, s.Align(s.Center)).Children(func() {
			renderIconTile(iconCloudOff, tokAccentSoft, tokAccent)
			ui.Text(c.ProviderOfflineNote).Style(s.FontSize(13), s.TextColor(tokInkSecondary), s.Grow(1))
		})
		return
	}

	// Configuration Card for the Active Real AI Model:
	// Place API Key + Save + Test Connection FIRST so the primary action is always visible above the fold.
	ui.Column().Style(styleCard).Children(func() {
		// Write-Only Keychain API Key Section + Capability Badge
		capText := c.CapabilityRealtimeAudio
		if activeProv == config.ProviderCustom {
			capText = c.CapabilityScreenshotText
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(c.SettingsAPIKey).Style(styleBodyLabel)
				ui.Box().Style(s.Padding(s.Pad(2, 8)), s.Radius(999), s.Background(tokAccentSoft)).Children(func() {
					ui.Text(capText).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(tokAccentInk), s.NoWrap(true))
				})
				ui.Spacer()
				renderStatusPill(func() string {
					if state.KeyConfigured.Get() {
						return c.SettingsKeySaved
					}
					return c.SettingsKeyNotSet
				}, func() statusTone {
					if state.KeyConfigured.Get() {
						return toneOK
					}
					return toneWarn
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.TextInput(state.KeyDraft).Password(true).Placeholder("••••••••••••").Style(ccInputStyle, s.Grow(1)).Label(c.SettingsAPIKey)
				ui.Row().Style(stylePrimaryPillBtn).Label(c.SettingsSaveKey).OnClick(func() {
					_ = state.SaveAPIKeyFromDraft()
				}).Children(func() {
					ui.Text(c.SettingsSaveKey).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				})
				ui.Row().Style(styleGhostPillBtn).Label(c.SettingsClearKey).OnClick(func() {
					state.KeyDraft.Set("")
					sk := state.ActiveSecretKey()
					if sk == "" {
						state.setFeedback(c.SettingsKeyEmpty, true)
						return
					}
					if state.OnClearKey != nil {
						if err := state.OnClearKey(sk); err != nil {
							state.setFeedback(localizedSettingsError(state.Lang.Get(), err), true)
						} else {
							state.KeyConfigured.Set(false)
							state.credRev.Add(1)
							state.invalidateProviderProbe()
							state.setFeedback(c.SettingsKeyNotSet, false)
						}
					}
				}).Children(func() {
					ui.Text(c.SettingsClearKey).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})
			})

			// One-Click Connectivity Test Row + Keychain Notice
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(c.SettingsTestConnBtn).Disabled(func() bool {
					return state.TestingConn != nil && state.TestingConn.Get()
				}).OnClick(func() {
					cfg, err := state.BuildConfig()
					if err != nil {
						state.setConnResult(localizedSettingsError(state.Lang.Get(), err), true)
						return
					}
					if state.OnTestConnection == nil {
						state.setConnResult(c.SettingsTestConnOK, false)
						return
					}
					draftCopy := []byte(strings.TrimSpace(state.KeyDraft.Get()))
					if state.TestingConn != nil {
						state.TestingConn.Set(true)
					}
					state.setConnResult(c.SettingsTestingConn, false)
					myGen := state.probeGen.Add(1)
					expectedSig := state.providerProbeSignature()
					go func(probeCfg config.Config, keyBuf []byte, gen uint64, sig string) {
						defer config.ZeroBytes(keyBuf)
						lat, probeErr := state.OnTestConnection(probeCfg, keyBuf)
						ctx.Post(func() {
							if state.probeGen.Load() != gen || state.providerProbeSignature() != sig {
								return
							}
							if state.TestingConn != nil {
								state.TestingConn.Set(false)
							}
							curC := copyFor(state.Lang.Get())
							if probeErr != nil {
								state.setConnResult(curC.SettingsTestConnFail+": "+localizedSettingsError(state.Lang.Get(), probeErr), true)
								return
							}
							state.setConnResult(fmt.Sprintf("✓ %s (%d ms)", curC.SettingsTestConnOK, lat.Milliseconds()), false)
						})
					}(cfg, draftCopy, myGen, expectedSig)
				}).Children(func() {
					ui.Icon(iconZap).Style(s.Width(14), s.Height(14), s.TextColor(tokAccent))
					ui.Text(func() string {
						curC := copyFor(state.Lang.Get())
						if state.TestingConn != nil && state.TestingConn.Get() {
							return curC.SettingsTestingConn
						}
						return curC.SettingsTestConnBtn
					}).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})

				ui.Dynamic(func() {
					if state.ConnResultText != nil {
						if res := strings.TrimSpace(state.ConnResultText.Get()); res != "" {
							col := tokStatusOKFg
							if state.ConnResultError != nil && state.ConnResultError.Get() {
								col = tokStatusDangerFg
							}
							ui.Text(res).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(col), s.Grow(1), s.MaxLines(2))
							return
						}
					}
					noticeText := c.SettingsKeyNotice
					if activeProv == config.ProviderCustom {
						noticeText = c.SettingsKeyOptionalLoopback
					}
					ui.Text(noticeText).Style(styleMutedCaption, s.Grow(1))
				})
			})
		})

		renderGlacierDivider()

		switch activeProv {
		case config.ProviderQwen:
			// Qwen Model Version ID + Quick Version Chips
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
					ui.TextInput(state.QwenModel).Placeholder(config.DefaultQwenModel).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsModelVersion)
				})
				ui.Dynamic(func() {
					cur := strings.TrimSpace(state.QwenModel.Get())
					ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
						for _, ver := range []string{"qwen3.8-omni-flash-realtime", "qwen3-omni-flash-realtime"} {
							v := ver
							renderCompactChip(v, cur == v, func() { state.QwenModel.Set(v) })
						}
					})
				})
			})
			renderGlacierDivider()

			// Qwen Region Segmented Control
			curRegion := state.QwenRegion.Get()
			if curRegion != string(config.QwenRegionIntl) {
				curRegion = string(config.QwenRegionCN)
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Text(c.SettingsQwenRegion).Style(styleBodyLabel)
				ui.Spacer()
				renderSegmentedControl([]struct{ Value, Label string }{
					{string(config.QwenRegionCN), c.RegionCNLabel},
					{string(config.QwenRegionIntl), c.RegionIntlLabel},
				}, curRegion, func(val string) {
					state.QwenRegion.Set(val)
				})
			})
			renderGlacierDivider()

			// Optional Qwen Workspace ID
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(c.SettingsWorkspaceID).Style(styleBodyLabel)
					ui.Box().Style(s.Padding(s.Pad(2, 7)), s.Radius(6), s.Background(tokSurfaceSubtle)).Children(func() {
						ui.Text(c.SettingsWorkspaceOptional).Style(s.FontSize(11), s.TextColor(tokInkMuted))
					})
				})
				ui.TextInput(state.WorkspaceID).Placeholder("ws-your-workspace").Style(ccInputStyle, s.Grow(1)).Label(c.SettingsWorkspaceID)
			})

		case config.ProviderGemini:
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
					ui.TextInput(state.GeminiModel).Placeholder(config.DefaultGeminiModel).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsModelVersion)
				})
				ui.Dynamic(func() {
					cur := strings.TrimSpace(state.GeminiModel.Get())
					ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
						for _, ver := range []string{"gemini-4-live", "gemini-2.5-flash-native-audio-preview"} {
							v := ver
							renderCompactChip(v, cur == v, func() { state.GeminiModel.Set(v) })
						}
					})
				})
			})

		case config.ProviderOpenAI:
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
					ui.TextInput(state.OpenAIModel).Placeholder(config.DefaultOpenAIModel).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsModelVersion)
				})
				ui.Dynamic(func() {
					cur := strings.TrimSpace(state.OpenAIModel.Get())
					ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
						for _, ver := range []string{"gpt-realtime", "gpt-4o-realtime-preview"} {
							v := ver
							renderCompactChip(v, cur == v, func() { state.OpenAIModel.Set(v) })
						}
					})
				})
			})

		case config.ProviderCustom:
			// 5 One-Click Quick Presets (OpenAI, Claude, DeepSeek, OpenRouter, Local Ollama)
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text(c.SettingsCustomPresets).Style(styleBodyLabel)
				ui.Dynamic(func() {
					curURL := strings.TrimRight(strings.TrimSpace(state.CustomBaseURL.Get()), "/")
					presets := CustomModelPresets(c)
					ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
						for _, pr := range presets {
							p := pr
							renderCompactChip(p.Label, strings.EqualFold(curURL, p.BaseURL), func() {
								state.ApplyCustomPreset(p)
							})
						}
					})
				})
			})
			renderGlacierDivider()

			// API Protocol Segmented Control
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
				ui.Text(c.SettingsCustomProtocol).Style(styleBodyLabel)
				ui.Spacer()
				ui.Dynamic(func() {
					curProto := string(config.CustomProtocolOpenAI)
					if state.CustomProtocol != nil && state.CustomProtocol.Get() == string(config.CustomProtocolAnthropic) {
						curProto = string(config.CustomProtocolAnthropic)
					}
					renderSegmentedControl([]struct{ Value, Label string }{
						{string(config.CustomProtocolOpenAI), c.ProtocolOpenAILabel},
						{string(config.CustomProtocolAnthropic), c.ProtocolAnthropicLabel},
					}, curProto, func(val string) {
						if state.CustomProtocol != nil {
							state.CustomProtocol.Set(val)
						}
					})
				})
			})
			renderGlacierDivider()

			// Base URL
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(c.SettingsCustomBaseURL).Style(styleBodyLabel)
				ui.TextInput(state.CustomBaseURL).Placeholder(config.DefaultCustomBaseURL).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsCustomBaseURL)
			})
			renderGlacierDivider()

			// Custom Model Version ID
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
				ui.TextInput(state.CustomModel).Placeholder(config.DefaultCustomModel).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsModelVersion)
			})
		}
	})
}

func renderAboutTab(ctx *ui.Context, state *SettingsState, c Copy, reduceFn func() bool, openURL func(string)) {
	ui.Text(c.NavAbout).Style(stylePageTitle)

	// Brand Hero Card
	ui.Column().Style(styleCard, s.Align(s.Center), s.Padding(s.Pad(24, 24))).Children(func() {
		ui.Image(iconBrandLogo).Style(s.Width(64), s.Height(64), s.NoShrink(true))
		ui.Text(c.AppTitle).Style(
			s.FontSize(20),
			s.FontWeight(s.Semibold),
			s.TextColor(tokInkPrimary),
			s.LetterSpacing(-0.3),
		)
		ui.Text(c.AboutTagline).Style(s.FontSize(13), s.TextColor(tokInkSecondary), s.TextAlign(s.Center))

		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.Center)).Children(func() {
			for _, badge := range []string{
				c.AboutVersionLabel + " v" + AppVersion,
				runtime.GOOS + "/" + runtime.GOARCH,
				"Apache-2.0",
			} {
				b := badge
				ui.Box().Style(
					s.Padding(s.Pad(4, 11)),
					s.Radius(999),
					s.Background(tokSurfaceSubtle),
					s.BorderWidth(1),
					s.BorderColor(tokBorder),
				).Children(func() {
					ui.Text(b).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary), s.NoWrap(true))
				})
			}
		})
	})

	// Official Links Card (https://dive.makeup + GitHub)
	ui.Column().Style(styleCard).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			renderIconTile(iconGlobe, tokAccentSoft, tokAccent)
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(c.AboutWebsiteLabel).Style(styleBodyLabel)
				ui.Text(OfficialWebsiteURL).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokAccentInk))
			})
			ui.Row().Style(stylePrimaryPillBtn, s.NoShrink(true)).Label(c.AboutVisitWebsiteBtn).OnClick(func() {
				openURL(OfficialWebsiteURL)
			}).Children(func() {
				ui.Icon(iconExternalLink).Style(s.Width(13), s.Height(13), s.TextColor(s.Hex("#FFFFFF")))
				ui.Text(c.AboutVisitWebsiteBtn).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
			})
		})

		renderGlacierDivider()

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			renderIconTile(iconLayers, tokSurfaceSubtle, tokInkSecondary)
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(c.AboutRepoLabel).Style(styleBodyLabel)
				ui.Text(GitHubRepoURL).Style(styleMutedCaption)
			})
			ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(c.AboutOpenGitHubBtn).OnClick(func() {
				openURL(GitHubRepoURL)
			}).Children(func() {
				ui.Icon(iconExternalLink).Style(s.Width(13), s.Height(13), s.TextColor(tokInkSecondary))
				ui.Text(c.AboutOpenGitHubBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
		})
	})

	// Opt-In Software Updates Card
	renderAboutUpdateCard(ctx, state, openURL)

	// Clean-Room & Security Notice
	ui.Row().Style(styleCard, s.Align(s.Center), s.Gap(12)).Children(func() {
		renderIconTile(iconShield, tokStatusOKBg, tokStatusOKFg)
		ui.Text(c.AboutCleanRoomNote).Style(s.FontSize(12), s.TextColor(tokInkSecondary), s.Grow(1))
	})
}

func renderScreenPermsTab(state *SettingsState, lang Language, c Copy) {
	// Header Row + Right Recheck Ghost Button
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Text(c.NavScreenPerms).Style(stylePageTitle)
		ui.Spacer()
		ui.Row().Style(styleGhostPillBtn).Label(c.OnbRecheckBtn).OnClick(func() {
			if state.OnRecheckPerms != nil {
				state.OnRecheckPerms()
			}
		}).Children(func() {
			ui.Icon(iconRefresh).Style(s.Width(14), s.Height(14), s.TextColor(tokInkSecondary))
			ui.Text(c.OnbRecheckBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
		})
	})

	// Permissions Card
	srRaw := "unknown"
	micRaw := "unknown"
	if state.ScreenPermStatus != nil {
		srRaw = state.ScreenPermStatus.Get()
	}
	if state.MicPermStatus != nil {
		micRaw = state.MicPermStatus.Get()
	}
	srNotRequired := strings.EqualFold(strings.TrimSpace(srRaw), "not_required")
	srGranted := strings.EqualFold(strings.TrimSpace(srRaw), "granted") || srNotRequired
	micGranted := strings.EqualFold(strings.TrimSpace(micRaw), "granted") || strings.EqualFold(strings.TrimSpace(micRaw), "not_required")
	showRestart := !srGranted && ((state.ShowRestartButton != nil && state.ShowRestartButton.Get()) || runtime.GOOS == "darwin")

	srPillText := localizedPermissionStatus(lang, srRaw)
	if showRestart {
		srPillText = c.PermNeedsRestart
	}

	ui.Column().Style(styleCard).Children(func() {
		// Row 1: Screen Recording
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			renderIconTile(iconMonitor, tokAccentSoft, tokAccent)
			ui.Column().Style(s.Gap(4), s.Align(s.Start)).Children(func() {
				ui.Text(c.OnbScreenStatus).Style(styleBodyLabel)
				renderStatusPill(func() string { return srPillText }, func() statusTone {
					if showRestart {
						return toneWarn
					}
					return permStatusTone(srRaw)
				})
			})
			ui.Spacer()
			if showRestart {
				ui.Row().Style(stylePrimaryPillBtn).Label(c.OnbRestartBtn).OnClick(func() {
					if state.OnRestartAfterTCC != nil {
						state.OnRestartAfterTCC()
					}
				}).Children(func() {
					ui.Text(c.OnbRestartBtn).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				})
			}
			if !srNotRequired {
				ui.Row().Style(styleGhostPillBtn).Label(c.SettingsSystemSettingsBtn).OnClick(func() {
					if state.OnOpenScreenSetting != nil {
						state.OnOpenScreenSetting()
					}
				}).Children(func() {
					ui.Text(c.SettingsSystemSettingsBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})
			}
		})

		renderGlacierDivider()

		// Row 2: Microphone
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			micBg := tokAccentSoft
			micFg := tokAccent
			if micGranted {
				micBg = tokStatusOKBg
				micFg = tokStatusOKFg
			}
			renderIconTile(iconMic, micBg, micFg)
			ui.Column().Style(s.Gap(4), s.Align(s.Start)).Children(func() {
				ui.Text(c.OnbMicStatus).Style(styleBodyLabel)
				renderStatusPill(func() string { return localizedPermissionStatus(lang, micRaw) }, func() statusTone {
					return permStatusTone(micRaw)
				})
			})
			ui.Spacer()
			if micGranted {
				ui.Box().Style(s.Width(28), s.Height(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.Background(tokStatusOKBg)).Children(func() {
					ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(tokStatusOKFg))
				})
			} else {
				ui.Row().Style(styleGhostPillBtn).Label(c.OnbOpenMicBtn).OnClick(func() {
					if state.OnOpenMicSetting != nil {
						state.OnOpenMicSetting()
					}
				}).Children(func() {
					ui.Text(c.OnbOpenMicBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})
			}
		})

		if state.PermStatusMsg != nil {
			if msg := strings.TrimSpace(state.PermStatusMsg.Get()); msg != "" {
				renderGlacierDivider()
				ui.Text(msg).Style(s.FontSize(12), s.TextColor(tokAccentInk))
			}
		}
	})

	// Visual Display Picker Section
	ui.Text(c.SettingsDisplaysSec).Style(styleSectionTitle)
	choices := state.currentDisplays()
	if len(choices) == 0 {
		ui.Row().Style(styleCard, s.Align(s.Center)).Children(func() {
			renderIconTile(iconMonitor, tokSurfaceSubtle, tokInkMuted)
			ui.Text(c.SettingsNoDisplays).Style(styleBodySub)
		})
		return
	}

	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Wrap(true)).Children(func() {
		for _, ch := range choices {
			choice := ch
			selected := state.isDisplaySelected(choice.ID)
			dispName, dispRes := splitDisplayMeta(choice, c)
			clickLabel := choice.Label
			if clickLabel == "" {
				clickLabel = dispName
			}
			cardStyle := s.Of(
				s.MinWidth(210),
				s.Grow(1),
				s.Padding(12),
				s.Gap(10),
				s.Radius(14),
				s.Background(tokSurface),
				s.Cursor(s.CursorPointer),
			)
			if selected {
				cardStyle = s.Of(cardStyle, s.BorderWidth(2), s.BorderColor(tokAccent), s.Shadow(shadowCard))
			} else {
				cardStyle = s.Of(cardStyle, s.BorderWidth(1), s.BorderColor(tokBorder), s.Hover(s.Background(tokSurfaceSubtle)))
			}

			ui.Column().Style(cardStyle).Label(clickLabel).OnClick(func() {
				state.ToggleDisplay(choice.ID, !selected)
			}).Children(func() {
				screenGrad := gradMonitorNeutral
				screenBorder := tokBorder
				if selected {
					screenGrad = gradMonitorSelected
					screenBorder = tokAccent
				}
				ui.Column().Style(
					s.Width(s.Fill),
					s.Height(68),
					s.Padding(8),
					s.Radius(8),
					ui.GradientFill(screenGrad),
					s.BorderWidth(1),
					s.BorderColor(screenBorder),
				).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
						ui.Box().Style(s.Width(42), s.Height(14), s.Radius(4), s.Background(s.RGBA(255, 255, 255, 0.72)))
						ui.Spacer()
						renderCheckCircle(selected)
					})
					ui.Spacer()
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
						ui.Box().Style(s.Width(54), s.Height(6), s.Radius(3), s.Background(s.RGBA(255, 255, 255, 0.78)))
					})
				})

				ui.Column().Style(s.Gap(2), s.Align(s.Start)).Children(func() {
					ui.Text(dispName).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.NoWrap(true))
					ui.Text(dispRes).Style(styleMutedCaption)
				})
			})
		}
	})
}

func renderVoiceTab(state *SettingsState, c Copy) {
	ui.Text(c.SettingsAudioSec).Style(stylePageTitle)

	ui.Column().Style(styleCard).Children(func() {
		// Mic Enable
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(c.SettingsMicEnable).Style(styleBodyLabel)
			ui.Spacer()
			ui.Switch(state.MicEnabled, "").Label(c.SettingsMicEnable)
		})

		renderGlacierDivider()

		// Output Route Segmented Control
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(c.SettingsOutputRoute).Style(styleBodyLabel)
			ui.Spacer()
			renderSegmentedControl([]struct{ Value, Label string }{
				{string(config.AudioRouteUnknown), c.RouteAutoLabel},
				{string(config.AudioRouteHeadphones), c.RouteHeadphonesLabel},
				{string(config.AudioRouteSpeaker), c.RouteSpeakerLabel},
			}, state.OutputRoute.Get(), func(val string) {
				state.OutputRoute.Set(val)
			})
		})

		renderGlacierDivider()

		// Max Toggle-PTT Seconds with crisp quick presets + manual input (isolated in ui.Dynamic).
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(c.SettingsToggleMaxSec).Style(styleBodyLabel)
			ui.Spacer()
			ui.Dynamic(func() {
				renderSegmentedControl([]struct{ Value, Label string }{
					{"15", "15s"},
					{"45", "45s"},
					{"90", "90s"},
				}, strings.TrimSpace(state.ToggleMaxSecs.Get()), func(val string) {
					state.ToggleMaxSecs.Set(val)
				})
			})
			ui.TextInput(state.ToggleMaxSecs).Style(ccInputStyle, s.Width(64)).Label(c.SettingsToggleMaxSec)
		})

		renderGlacierDivider()

		// Hands-Free (cleanly marked M2.5)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(c.SettingsHandsFree).Style(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(tokInkMuted))
			ui.Box().Style(s.Padding(s.Pad(2, 8)), s.Radius(999), s.Background(tokSurfaceSubtle), s.BorderWidth(1), s.BorderColor(tokBorder)).Children(func() {
				ui.Text(c.SettingsHandsFreeBadge).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(tokInkMuted))
			})
			ui.Spacer()
			ui.Switch(ui.NewSignal(false), "").Label(c.SettingsHandsFree).Disabled(true)
		})
	})
}

func renderPrivacyBudgetTab(state *SettingsState, c Copy) {
	ui.Text(c.SettingsPrivacySec).Style(stylePageTitle)

	// Privacy Protection Card
	ui.Column().Style(styleCard).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(c.SettingsProtectTerm).Style(styleBodyLabel)
			ui.Spacer()
			ui.Switch(state.ProtectTerminal, "").Label(c.SettingsProtectTerm)
		})

		renderGlacierDivider()

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			renderIconTile(iconShield, tokStatusOKBg, tokStatusOKFg)
			ui.Text(c.SettingsHardFloor).Style(s.FontSize(13), s.TextColor(tokInkSecondary), s.Grow(1))
		})
	})

	// Budget Guardrails Card
	ui.Text(c.SettingsBudgetSec).Style(styleSectionTitle)
	ui.Column().Style(styleCard).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
				ui.Text(c.SettingsBudgetMin).Style(styleBodySub)
				ui.TextInput(state.MaxSessionMin).Style(ccInputStyle, s.Width(s.Fill)).Label(c.SettingsBudgetMin)
			})
			ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
				ui.Text(c.SettingsBudgetSoft).Style(styleBodySub)
				ui.TextInput(state.SoftCostUSD).Style(ccInputStyle, s.Width(s.Fill)).Label(c.SettingsBudgetSoft)
			})
			ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
				ui.Text(c.SettingsBudgetHard).Style(styleBodySub)
				ui.TextInput(state.HardCostUSD).Style(ccInputStyle, s.Width(s.Fill)).Label(c.SettingsBudgetHard)
			})
		})
	})
}

func renderPracticeReplayTab(state *SettingsState, lang Language, c Copy) {
	ui.Text(c.NavPracticeReplay).Style(stylePageTitle)

	var completed []string
	if state.CompletedSandboxes != nil {
		if ptr := state.CompletedSandboxes.Get(); ptr != nil {
			completed = *ptr
		}
	}

	// Built-in Practice Sandboxes Card
	ui.Column().Style(styleCard).Children(func() {
		all := tutor.AllSandboxes()
		for i, sb := range all {
			spec := sb
			title := spec.TitleEN
			if lang == LangZH || lang == LangZHTW {
				title = spec.TitleZH
			}
			passed := slices.Contains(completed, spec.ID)
			if i > 0 {
				renderGlacierDivider()
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
				renderIconTile(iconLayers, tokAccentSoft, tokAccent)
				ui.Column().Style(s.Gap(4), s.Grow(1), s.Align(s.Start)).Children(func() {
					ui.Text(title).Style(styleBodyLabel)
					renderStatusPill(func() string {
						if passed {
							return c.OnbSandboxPassed
						}
						return c.OnbSandboxPending
					}, func() statusTone {
						if passed {
							return toneOK
						}
						return toneNeutral
					})
				})
				ui.Row().Style(stylePrimaryPillBtn).Label(c.OnbRunSandboxBtn).OnClick(func() {
					if state.OnRunSandbox != nil {
						state.OnRunSandbox(spec.ID)
					}
				}).Children(func() {
					ui.Text(c.OnbRunSandboxBtn).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
				})
			})
		}
	})

	// Task Replay Card
	ui.Row().Style(styleCard, s.Align(s.Center)).Children(func() {
		renderIconTile(iconPlay, tokAccentSoft, tokAccent)
		ui.Text(c.SettingsReplayCardTitle).Style(styleBodyLabel)
		ui.Spacer()
		ui.Row().Style(styleGhostPillBtn).Label(c.SettingsOpenReplayBtn).OnClick(func() {
			if state.OnOpenReplay != nil {
				state.OnOpenReplay()
			}
		}).Children(func() {
			ui.Text(c.SettingsOpenReplayBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
		})
	})
}
