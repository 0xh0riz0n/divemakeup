package ui

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
)

// V042KeyVault holds one single reactive draft & configured Signal per config.SecretKey
// shared across Primary, Role Routing, and API Keys Vault (eliminating duplicate drafts; Codex P1-5).
// Temporary []byte buffers are zeroed via config.ZeroBytes on every exit; UI string Signals are
// cleared immediately on save, validation failure, cancel, hide, or close.
type V042KeyVault struct {
	Drafts               map[config.SecretKey]*ui.Signal[string]
	Configured           map[config.SecretKey]*ui.Signal[bool]
	CloudDecisionEnabled *ui.Signal[bool]
	KeyRev               *ui.Signal[int]

	// Last non-local decision backend remembered when the user toggles Cloud Fast Decisions off/on.
	lastCloudBackend config.DecisionBackend
	// Last non-local-only decision strategy remembered when toggling Cloud Fast Decisions off/on.
	lastCloudStrategy config.DecisionStrategy
}

type stagedKeyEntry struct {
	Key config.SecretKey
	Raw []byte
}

func zeroStagedKeys(entries []stagedKeyEntry) {
	for i := range entries {
		config.ZeroBytes(entries[i].Raw)
		entries[i].Raw = nil
	}
}

type roleCredKind int

const (
	credMissing roleCredKind = iota
	credDedicated
	credReused
	credUnavailable
)

type roleCredStatus struct {
	Kind         roleCredKind
	ReusedVendor config.SecretKey
}

func (s roleCredStatus) HasKey() bool {
	return s.Kind == credDedicated || s.Kind == credReused
}

var hostBoundSecretSlotOrder = []config.SecretKey{
	config.SecretKeyCustomAPIKey,
	config.SecretKeyPlannerAPIKey,
	config.SecretKeyDecisionCustomAPIKey,
	config.SecretKeyDecisionOpenAIAPIKey,
	config.SecretKeyDecisionJevAPIKey,
	config.SecretKeySTTAPIKey,
	config.SecretKeyTTSAPIKey,
}

var allTrackedDraftSecretKeys = []config.SecretKey{
	config.SecretKeyQwenAPIKey,
	config.SecretKeyGeminiAPIKey,
	config.SecretKeyOpenAIAPIKey,
	config.SecretKeyCustomAPIKey,
	config.SecretKeyDecisionGeminiAPIKey,
	config.SecretKeyDecisionClefAPIKey,
	config.SecretKeyDecisionCustomAPIKey,
	config.SecretKeyDecisionOpenAIAPIKey,
	config.SecretKeyDecisionJevAPIKey,
	config.SecretKeyPlannerAPIKey,
	config.SecretKeySTTAPIKey,
	config.SecretKeyTTSAPIKey,
}

type vendorVaultEntry struct {
	Key   config.SecretKey
	Icon  *ui.SVG
	Tint  s.Color
	Fg    s.Color
	ID    string // localization key
	Roles string // localization key for roles served by this vendor
}

var canonicalVendorVaultEntries = []vendorVaultEntry{
	{Key: config.SecretKeyQwenAPIKey, Icon: iconQwenMark, Tint: tokAccentSoft, Fg: tokAccent, ID: "vendor_qwen", Roles: "roles_qwen"},
	{Key: config.SecretKeyGeminiAPIKey, Icon: iconSparkles, Tint: tokAccentSoft, Fg: tokAccentStrong, ID: "vendor_gemini", Roles: "roles_gemini"},
	{Key: config.SecretKeyOpenAIAPIKey, Icon: iconCpu, Tint: tokAccentSoft, Fg: tokAccent, ID: "vendor_openai", Roles: "roles_openai"},
	{Key: config.SecretKeyDecisionClefAPIKey, Icon: iconZap, Tint: tokAccentSoft, Fg: tokAccentStrong, ID: "vendor_clef", Roles: "roles_clef"},
	{Key: config.SecretKeyPlannerAPIKey, Icon: iconLayers, Tint: tokAccentSoft, Fg: tokAccent, ID: "vendor_planner", Roles: "roles_planner"},
	{Key: config.SecretKeyCustomAPIKey, Icon: iconGlobe, Tint: tokAccentSoft, Fg: tokAccentStrong, ID: "vendor_custom", Roles: "roles_custom"},
}

// NewV042KeyVault initializes one unified draft Signal per config.SecretKey from initialCfg.
func NewV042KeyVault(initialCfg config.Config, activeKeyConfigured bool) *V042KeyVault {
	cloudOn := initialCfg.Decision.EffectiveStrategy() != config.DecisionStrategyLocalOnly &&
		initialCfg.Decision.EffectiveBackend() != config.DecisionBackendLocal
	v := &V042KeyVault{
		Drafts:               make(map[config.SecretKey]*ui.Signal[string], len(allTrackedDraftSecretKeys)),
		Configured:           make(map[config.SecretKey]*ui.Signal[bool], len(allTrackedDraftSecretKeys)),
		CloudDecisionEnabled: ui.NewSignal(cloudOn),
		KeyRev:               ui.NewSignal(0),
		lastCloudBackend:     config.DecisionBackendGemini,
		lastCloudStrategy:    config.DecisionStrategyLocalFirst,
	}
	activeSK := secretKeyForProvider(initialCfg.Provider.Active)
	for _, sk := range allTrackedDraftSecretKeys {
		v.Drafts[sk] = ui.NewSignal("")
		v.Configured[sk] = ui.NewSignal(activeKeyConfigured && sk == activeSK)
	}
	v.rememberCloudDecision(initialCfg)
	return v
}

// DraftFor returns the single shared reactive draft Signal for sk (never allocates inside render).
func (v *V042KeyVault) DraftFor(sk config.SecretKey) *ui.Signal[string] {
	if v == nil || sk == "" {
		return nil
	}
	return v.Drafts[sk]
}

func secretKeyForProvider(p config.ProviderID) config.SecretKey {
	switch p {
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

// SyncFromConfig updates the CloudDecisionEnabled toggle, remembered cloud backend/strategy,
// and clears any unsaved vendor key drafts.
func (v *V042KeyVault) SyncFromConfig(cfg config.Config) {
	if v == nil {
		return
	}
	v.rememberCloudDecision(cfg)
	cloudOn := cfg.Decision.EffectiveStrategy() != config.DecisionStrategyLocalOnly &&
		cfg.Decision.EffectiveBackend() != config.DecisionBackendLocal
	if v.CloudDecisionEnabled != nil && v.CloudDecisionEnabled.Peek() != cloudOn {
		v.CloudDecisionEnabled.Set(cloudOn)
	}
	v.ClearDrafts()
}

func (v *V042KeyVault) rememberCloudDecision(cfg config.Config) {
	if v == nil {
		return
	}
	if cfg.Decision.Backend != "" && cfg.Decision.Backend != config.DecisionBackendLocal {
		v.lastCloudBackend = cfg.Decision.Backend
	}
	if cfg.Decision.Strategy != "" && cfg.Decision.Strategy != config.DecisionStrategyLocalOnly {
		v.lastCloudStrategy = cfg.Decision.Strategy
	}
}

// ClearDrafts zeroes all pending vendor key drafts in UI state.
func (v *V042KeyVault) ClearDrafts() {
	if v == nil {
		return
	}
	for _, sig := range v.Drafts {
		if sig != nil && sig.Peek() != "" {
			sig.Set("")
		}
	}
}

// RefreshConfigured queries hasFn for every tracked slot and updates all configured badges.
func (v *V042KeyVault) RefreshConfigured(hasFn func(config.SecretKey) bool) {
	if v == nil || hasFn == nil {
		return
	}
	for _, sk := range allTrackedDraftSecretKeys {
		if sig := v.Configured[sk]; sig != nil {
			sig.Set(hasFn(sk))
		}
	}
}

func (st *SettingsState) clearDraftForSlot(sk config.SecretKey) {
	if st == nil || sk == "" {
		return
	}
	if st.KeyVault != nil {
		if sig := st.KeyVault.Drafts[sk]; sig != nil && sig.Peek() != "" {
			sig.Set("")
		}
	}
	if st.KeyDraft != nil && sk == st.ActiveSecretKey() && st.KeyDraft.Peek() != "" {
		st.KeyDraft.Set("")
	}
	if st.DecisionKeyDraft != nil && sk == st.ActiveDecisionSecretKey() && st.DecisionKeyDraft.Peek() != "" {
		st.DecisionKeyDraft.Set("")
	}
}

func (st *SettingsState) clearAllDraftsOnly() {
	if st == nil {
		return
	}
	if st.KeyDraft != nil && st.KeyDraft.Peek() != "" {
		st.KeyDraft.Set("")
	}
	if st.DecisionKeyDraft != nil && st.DecisionKeyDraft.Peek() != "" {
		st.DecisionKeyDraft.Set("")
	}
	if st.PlannerKeyDraft != nil && st.PlannerKeyDraft.Peek() != "" {
		st.PlannerKeyDraft.Set("")
	}
	if st.KeyVault != nil {
		st.KeyVault.ClearDrafts()
	}
}

// querySecretSlot checks sk via OnCheckKey (preserving OS store errors), falling back to
// OnProviderChanged or KeyVault.Configured. Subscribes reactively to KeyVault.KeyRev.
func (st *SettingsState) querySecretSlot(sk config.SecretKey) (present bool, unavailable bool) {
	if st == nil || sk == "" {
		return false, false
	}
	if st.KeyVault != nil && st.KeyVault.KeyRev != nil {
		_ = st.KeyVault.KeyRev.Get()
	}
	if st.OnCheckKey != nil {
		ok, err := st.OnCheckKey(sk)
		if err != nil {
			return false, true
		}
		return ok, false
	}
	if st.OnProviderChanged != nil {
		return st.OnProviderChanged(sk), false
	}
	if st.KeyVault != nil {
		if sig := st.KeyVault.Configured[sk]; sig != nil {
			return sig.Get(), false
		}
	}
	return false, false
}

// refreshAllKeyStatuses synchronizes every configured badge (Primary, Decision, Planner, Vendor Vault)
// against the authoritative SecretStore callback (or local configured signals when nil; Codex P2-5).
func (st *SettingsState) refreshAllKeyStatuses() {
	if st == nil {
		return
	}
	if st.OnCheckKey != nil || st.OnProviderChanged != nil {
		hasFn := st.OnProviderChanged
		if st.OnCheckKey != nil {
			hasFn = func(k config.SecretKey) bool {
				ok, err := st.OnCheckKey(k)
				return err == nil && ok
			}
		}
		if st.KeyVault != nil {
			st.KeyVault.RefreshConfigured(hasFn)
		}
		if st.KeyConfigured != nil {
			st.KeyConfigured.Set(st.effectivePrimaryKeyStatus().HasKey())
		}
		if st.DecisionKeyConfigured != nil {
			st.DecisionKeyConfigured.Set(st.effectiveDecisionKeyStatus().HasKey())
		}
		if st.PlannerKeyConfigured != nil {
			st.PlannerKeyConfigured.Set(st.effectivePlannerKeyStatus().HasKey())
		}
	} else if st.KeyVault != nil {
		if sk := st.ActiveSecretKey(); sk != "" && st.KeyConfigured != nil {
			if sig := st.KeyVault.Configured[sk]; sig != nil {
				st.KeyConfigured.Set(sig.Peek())
			}
		}
		if st.DecisionKeyConfigured != nil {
			st.DecisionKeyConfigured.Set(st.effectiveDecisionKeyStatus().HasKey())
		}
		if st.PlannerKeyConfigured != nil {
			st.PlannerKeyConfigured.Set(st.effectivePlannerKeyStatus().HasKey())
		}
	}
	if st.KeyVault != nil && st.KeyVault.KeyRev != nil {
		st.KeyVault.KeyRev.Set(st.KeyVault.KeyRev.Peek() + 1)
	}
}

func (st *SettingsState) vendorKeySaved(sk config.SecretKey) bool {
	present, _ := st.querySecretSlot(sk)
	return present
}

func (st *SettingsState) effectivePrimaryKeyStatus() roleCredStatus {
	if st == nil {
		return roleCredStatus{Kind: credMissing}
	}
	sk := st.ActiveSecretKey()
	if sk == "" {
		return roleCredStatus{Kind: credMissing}
	}
	if st.OnCheckKey == nil && st.OnProviderChanged == nil {
		if st.KeyConfigured != nil && st.KeyConfigured.Get() {
			return roleCredStatus{Kind: credDedicated}
		}
		return roleCredStatus{Kind: credMissing}
	}
	// If Custom BaseURL was edited to a new host, treat the old host's dedicated Custom key as stale.
	hostChanged := sk == config.SecretKeyCustomAPIKey && st.CustomBaseURL != nil && st.hasHostChangedForSlot(sk, st.CustomBaseURL.Get())
	if !hostChanged {
		present, unavail := st.querySecretSlot(sk)
		if unavail {
			return roleCredStatus{Kind: credUnavailable}
		}
		if present {
			return roleCredStatus{Kind: credDedicated}
		}
	}
	if sk == config.SecretKeyCustomAPIKey && st.CustomBaseURL != nil {
		fb := config.FallbackSecretKeyForCustomPrimary(config.ProviderConfig{CustomBaseURL: st.CustomBaseURL.Get()})
		if fb != "" {
			present, unavail := st.querySecretSlot(fb)
			if unavail {
				return roleCredStatus{Kind: credUnavailable}
			}
			if present {
				return roleCredStatus{Kind: credReused, ReusedVendor: fb}
			}
		}
	}
	return roleCredStatus{Kind: credMissing}
}

// effectiveDecisionKeyStatus computes the authoritative credential status for the selected cloud
// decision backend using the exact same config.FallbackSecretKeyForDecision policy as runtime (Codex P0-1 / P1-4).
func (st *SettingsState) effectiveDecisionKeyStatus() roleCredStatus {
	if st == nil || st.DecisionBackend == nil {
		return roleCredStatus{Kind: credMissing}
	}
	decCfg := config.DecisionConfig{
		Backend:       config.DecisionBackend(st.DecisionBackend.Get()),
		StructuredURL: signalStr(st.DecisionStructuredURL),
	}
	if st.V030 != nil {
		decCfg.OpenAIURL = signalStr(st.V030.DecisionOpenAIURL)
		decCfg.JevURL = signalStr(st.V030.DecisionJevURL)
	}
	sk := decCfg.ActiveSecretKey()
	hostChanged := false
	switch decCfg.EffectiveBackend() {
	case config.DecisionBackendStructured:
		hostChanged = st.hasHostChangedForSlot(sk, decCfg.StructuredURL)
	case config.DecisionBackendOpenAI:
		hostChanged = st.hasHostChangedForSlot(sk, decCfg.OpenAIURL)
	case config.DecisionBackendJev:
		hostChanged = st.hasHostChangedForSlot(sk, decCfg.JevURL)
	}
	if sk != "" && !hostChanged {
		present, unavail := st.querySecretSlot(sk)
		if unavail {
			return roleCredStatus{Kind: credUnavailable}
		}
		if present {
			return roleCredStatus{Kind: credDedicated}
		}
	}
	if fb := config.FallbackSecretKeyForDecision(decCfg); fb != "" {
		present, unavail := st.querySecretSlot(fb)
		if unavail {
			return roleCredStatus{Kind: credUnavailable}
		}
		if present {
			return roleCredStatus{Kind: credReused, ReusedVendor: fb}
		}
	}
	return roleCredStatus{Kind: credMissing}
}

// effectivePlannerKeyStatus computes the authoritative credential status for the Planner using
// config.FallbackSecretKeyForPlanner and host-change awareness (Codex P1-4 / P2-5).
func (st *SettingsState) effectivePlannerKeyStatus() roleCredStatus {
	if st == nil {
		return roleCredStatus{Kind: credMissing}
	}
	planURL := signalStr(st.PlannerBaseURL)
	if !st.hasHostChangedForSlot(config.SecretKeyPlannerAPIKey, planURL) {
		present, unavail := st.querySecretSlot(config.SecretKeyPlannerAPIKey)
		if unavail {
			return roleCredStatus{Kind: credUnavailable}
		}
		if present {
			return roleCredStatus{Kind: credDedicated}
		}
	}
	if fb := config.FallbackSecretKeyForPlanner(config.PlannerConfig{BaseURL: planURL}); fb != "" {
		present, unavail := st.querySecretSlot(fb)
		if unavail {
			return roleCredStatus{Kind: credUnavailable}
		}
		if present {
			return roleCredStatus{Kind: credReused, ReusedVendor: fb}
		}
	}
	return roleCredStatus{Kind: credMissing}
}

// stageAllPendingKeyDrafts collects, deduplicates, and pre-validates EVERY non-empty draft before
// any store or config write occurs, clearing all UI draft signals immediately (Codex P1-1 / P1-5 / P2-2).
func (st *SettingsState) stageAllPendingKeyDrafts(cfg config.Config) ([]stagedKeyEntry, string, error) {
	if st == nil {
		return nil, "", nil
	}
	bySlot := make(map[config.SecretKey][]byte)
	addCandidate := func(sk config.SecretKey, rawVal string) (string, error) {
		trimmed := strings.TrimSpace(rawVal)
		if sk == "" || trimmed == "" {
			return "", nil
		}
		raw := []byte(trimmed)
		if existing, exists := bySlot[sk]; exists {
			if string(existing) != string(raw) {
				config.ZeroBytes(raw)
				return modelsV042Label(st.Lang.Get(), "err_conflicting_drafts"), config.ErrInvalidConfig
			}
			config.ZeroBytes(raw)
			return "", nil
		}
		bySlot[sk] = raw
		return "", nil
	}

	cleanup := func() {
		for k, v := range bySlot {
			config.ZeroBytes(v)
			delete(bySlot, k)
		}
		st.clearAllDraftsOnly()
	}

	if st.KeyDraft != nil {
		if msg, err := addCandidate(cfg.Provider.ActiveSecretKey(), st.KeyDraft.Get()); err != nil {
			cleanup()
			return nil, msg, err
		}
	}
	if st.DecisionKeyDraft != nil {
		if msg, err := addCandidate(cfg.Decision.ActiveSecretKey(), st.DecisionKeyDraft.Get()); err != nil {
			cleanup()
			return nil, msg, err
		}
	}
	if st.KeyVault != nil {
		for _, sk := range allTrackedDraftSecretKeys {
			if sig := st.KeyVault.Drafts[sk]; sig != nil {
				if msg, err := addCandidate(sk, sig.Get()); err != nil {
					cleanup()
					return nil, msg, err
				}
			}
		}
	}

	// Always clear all UI draft signals (including whitespace-only drafts) once captured into []byte.
	st.clearAllDraftsOnly()

	entries := make([]stagedKeyEntry, 0, len(bySlot))
	for _, sk := range allTrackedDraftSecretKeys {
		raw, ok := bySlot[sk]
		if !ok {
			continue
		}
		if vendor := targetVendorForSecretKey(st, sk); vendor != "" {
			if mismatch := config.CheckAPIKeyPrefix(vendor, raw); mismatch != nil {
				zeroStagedKeys(entries)
				for k, v := range bySlot {
					config.ZeroBytes(v)
					delete(bySlot, k)
				}
				return nil, v030Label(st.Lang.Get(), "prefix_mismatch"), config.ErrInvalidConfig
			}
		}
		entries = append(entries, stagedKeyEntry{Key: sk, Raw: raw})
		delete(bySlot, sk)
	}
	for k, v := range bySlot {
		config.ZeroBytes(v)
		delete(bySlot, k)
	}
	return entries, "", nil
}

// isCloudDecisionActive reports whether cloud L1 decision assistance is turned on.
func (st *SettingsState) isCloudDecisionActive() bool {
	if st == nil {
		return false
	}
	strat := config.DecisionStrategyLocalOnly
	if st.DecisionStrategy != nil {
		strat = config.DecisionStrategy(st.DecisionStrategy.Get())
	}
	backend := config.DecisionBackendLocal
	if st.DecisionBackend != nil {
		backend = config.DecisionBackend(st.DecisionBackend.Get())
	}
	return strat != config.DecisionStrategyLocalOnly && backend != config.DecisionBackendLocal
}

// setCloudDecisionEnabled cleanly toggles between pure local rules (OFF) and cloud fast decision (ON),
// eliminating contradictory "Local-First strategy + Local-Only backend" states.
func (st *SettingsState) setCloudDecisionEnabled(on bool) {
	if st == nil {
		return
	}
	if !on {
		if st.KeyVault != nil {
			if st.DecisionBackend != nil {
				if b := config.DecisionBackend(st.DecisionBackend.Get()); b != "" && b != config.DecisionBackendLocal {
					st.KeyVault.lastCloudBackend = b
				}
			}
			if st.DecisionStrategy != nil {
				if sVal := config.DecisionStrategy(st.DecisionStrategy.Get()); sVal != "" && sVal != config.DecisionStrategyLocalOnly {
					st.KeyVault.lastCloudStrategy = sVal
				}
			}
		}
		if st.DecisionStrategy != nil {
			st.DecisionStrategy.Set(string(config.DecisionStrategyLocalOnly))
		}
		if st.DecisionBackend != nil {
			st.DecisionBackend.Set(string(config.DecisionBackendLocal))
		}
		if st.KeyVault != nil && st.KeyVault.CloudDecisionEnabled != nil && st.KeyVault.CloudDecisionEnabled.Peek() {
			st.KeyVault.CloudDecisionEnabled.Set(false)
		}
		return
	}
	targetBackend := config.DecisionBackendGemini
	targetStrategy := config.DecisionStrategyLocalFirst
	if st.KeyVault != nil {
		if st.KeyVault.lastCloudBackend != "" && st.KeyVault.lastCloudBackend != config.DecisionBackendLocal {
			targetBackend = st.KeyVault.lastCloudBackend
		}
		if st.KeyVault.lastCloudStrategy != "" && st.KeyVault.lastCloudStrategy != config.DecisionStrategyLocalOnly {
			targetStrategy = st.KeyVault.lastCloudStrategy
		}
	}
	if st.DecisionStrategy != nil {
		st.DecisionStrategy.Set(string(targetStrategy))
	}
	if st.DecisionBackend != nil {
		st.DecisionBackend.Set(string(targetBackend))
	}
	if st.KeyVault != nil && st.KeyVault.CloudDecisionEnabled != nil && !st.KeyVault.CloudDecisionEnabled.Peek() {
		st.KeyVault.CloudDecisionEnabled.Set(true)
	}
	st.refreshAllKeyStatuses()
}

// detectedProfileID derives the active scene preset directly from the effective configuration
// via config.DetectProfile (single source of truth; true two-way sync; Codex P2-3).
func detectedProfileID(st *SettingsState) config.ProfileID {
	if st == nil {
		return ""
	}
	cfg := st.baseCfg.Clone()
	cfg.Provider.Active = config.ProviderID(strings.TrimSpace(signalStr(st.Provider)))
	cfg.Provider.QwenModel = strings.TrimSpace(signalStr(st.QwenModel))
	cfg.Provider.GeminiModel = strings.TrimSpace(signalStr(st.GeminiModel))
	cfg.Provider.OpenAIModel = strings.TrimSpace(signalStr(st.OpenAIModel))
	cfg.Provider.CustomProtocol = config.CustomProtocol(strings.TrimSpace(signalStr(st.CustomProtocol)))
	cfg.Provider.CustomBaseURL = strings.TrimSpace(signalStr(st.CustomBaseURL))
	cfg.Provider.CustomModel = strings.TrimSpace(signalStr(st.CustomModel))
	cfg.Decision.Strategy = config.DecisionStrategy(strings.TrimSpace(signalStr(st.DecisionStrategy)))
	cfg.Decision.Backend = config.DecisionBackend(strings.TrimSpace(signalStr(st.DecisionBackend)))
	cfg.Decision.StructuredURL = strings.TrimSpace(signalStr(st.DecisionStructuredURL))
	cfg.Decision.StructuredModel = strings.TrimSpace(signalStr(st.DecisionStructuredModel))
	if st.PlannerEnabled != nil {
		cfg.Planner.Enabled = st.PlannerEnabled.Get()
	}
	cfg.Planner.Protocol = config.CustomProtocol(strings.TrimSpace(signalStr(st.PlannerProtocol)))
	cfg.Planner.BaseURL = strings.TrimSpace(signalStr(st.PlannerBaseURL))
	cfg.Planner.Model = strings.TrimSpace(signalStr(st.PlannerModel))
	if st.V030 != nil {
		st.V030.ApplyToConfig(&cfg)
	}
	return config.DetectProfile(cfg)
}

func modelsV042Label(lang Language, key string) string {
	switch key {
	case "tab_primary":
		switch lang {
		case LangZH:
			return "主模型"
		case LangZHTW:
			return "主模型"
		case LangJA:
			return "メインモデル"
		case LangDE:
			return "Primär"
		case LangKO:
			return "기본 모델"
		case LangES:
			return "Principal"
		case LangFR:
			return "Principal"
		default:
			return "Primary"
		}
	case "tab_routing":
		switch lang {
		case LangZH:
			return "进阶分工"
		case LangZHTW:
			return "進階分工"
		case LangJA:
			return "役割分担"
		case LangDE:
			return "Rollen"
		case LangKO:
			return "역할 분담"
		case LangES:
			return "Roles"
		case LangFR:
			return "Rôles"
		default:
			return "Role Routing"
		}
	case "tab_keys":
		switch lang {
		case LangZH:
			return "服务商密钥"
		case LangZHTW:
			return "服務商金鑰"
		case LangJA:
			return "API キー"
		case LangDE:
			return "API-Schlüssel"
		case LangKO:
			return "API 키"
		case LangES:
			return "Claves API"
		case LangFR:
			return "Clés API"
		default:
			return "API Keys"
		}
	case "preset_custom":
		switch lang {
		case LangZH:
			return "自定义"
		case LangZHTW:
			return "自訂"
		case LangJA:
			return "カスタム"
		case LangDE:
			return "Benutzerdefiniert"
		case LangKO:
			return "사용자 지정"
		case LangES:
			return "Personalizado"
		case LangFR:
			return "Personnalisé"
		default:
			return "Custom"
		}
	case "key_unavailable":
		if lang == LangZH {
			return "凭据库不可用"
		}
		if lang == LangZHTW {
			return "憑證庫不可用"
		}
		return "Keychain unavailable"
	case "key_cleared_reusing":
		if lang == LangZH {
			return "已清除独立密钥，继续复用"
		}
		if lang == LangZHTW {
			return "已清除獨立金鑰，繼續複用"
		}
		return "Dedicated key cleared; reusing"
	case "err_conflicting_drafts":
		if lang == LangZH {
			return "同一服务商填写了冲突的密钥草稿，请重新输入。"
		}
		if lang == LangZHTW {
			return "同一服務商填寫了衝突的金鑰草稿，請重新輸入。"
		}
		return "Conflicting API key drafts for the same provider; please re-enter."
	}

	if lang == LangZHTW {
		switch key {
		case "key_saved_placeholder":
			return "已儲存（輸入新金鑰可替換）"
		case "key_reused_placeholder":
			return "已自動複用廠商金鑰（可選單獨覆蓋）"
		case "key_enter_placeholder":
			return "輸入 API 金鑰，點右下角「儲存變更」生效"
		case "save_footer_hint":
			return "金鑰僅存系統憑證庫，點擊右下角「儲存變更」統一生效。"
		case "reusing_vendor_prefix":
			return "已複用"
		case "custom_voice_tip":
			return "純文字視覺模式 · 可在「進階分工」開啟獨立語音轉寫"
		case "open_routing_btn":
			return "調整分工"
		case "summary_title":
			return "進階模型分工"
		case "role_planner_title":
			return "複雜任務規劃"
		case "role_planner_off":
			return "用 DeepSeek / Claude / GPT / Ollama 處理多步規劃；關閉時僅用主模型"
		case "role_decision_title":
			return "雲端快速狀態判斷"
		case "role_decision_off":
			return "目前使用本機確定性規則（<1 ms，零費用）；開啟後可由雲端小模型輔助判斷"
		case "role_grounding_title":
			return "獨立視覺定位模型"
		case "role_grounding_off":
			return "預設優先使用系統輔助功能樹定位元件；僅在複雜自繪介面時按需開啟"
		case "role_speech_title":
			return "獨立語音模型與推理選項"
		case "role_speech_hint":
			return "麥克風與揚聲器硬體請在左側「語音」頁設定；此處僅為純文字模型補充轉寫與播報。"
		case "field_base_url":
			return "服務位址"
		case "field_vision_model":
			return "視覺模型"
		case "field_stt_provider":
			return "轉寫服務"
		case "field_tts_provider":
			return "播報服務"
		case "field_model":
			return "模型名稱"
		case "field_voice":
			return "音色"
		case "keys_intro":
			return "每個服務商只需設定一次金鑰，適用角色自動複用；點右下角「儲存變更」寫入系統憑證庫。"
		case "vendor_qwen":
			return "通義千問 (Qwen)"
		case "roles_qwen":
			return "即時對話"
		case "roles_gemini":
			return "即時對話 · 快速判斷"
		case "roles_openai":
			return "即時對話 · 複雜規劃 · 獨立語音"
		case "roles_clef":
			return "快速判斷 (Clef)"
		case "vendor_planner":
			return "通用規劃（DeepSeek / Claude）"
		case "roles_planner":
			return "複雜任務規劃"
		case "vendor_custom":
			return "自訂相容介面"
		case "roles_custom":
			return "自訂主模型"
		case "status_on":
			return "已開啟"
		case "status_off":
			return "關閉"
		case "status_local_rules":
			return "本機規則"
		case "status_os_ax":
			return "輔助功能"
		case "summary_speech":
			return "獨立語音"
		}
	}

	isZH := lang == LangZH
	switch key {
	case "key_saved_placeholder":
		if isZH {
			return "已保存（输入新密钥可替换）"
		}
		return "Saved (enter new key to replace)"
	case "key_reused_placeholder":
		if isZH {
			return "已自动复用厂商密钥（可选单独覆盖）"
		}
		return "Reusing vendor key (optional override)"
	case "key_enter_placeholder":
		if isZH {
			return "输入 API 密钥，点右下角「保存更改」生效"
		}
		return "Enter API key, then click Save Changes"
	case "save_footer_hint":
		if isZH {
			return "密钥仅存系统凭据库，点击右下角「保存更改」统一生效。"
		}
		return "Stored securely in OS Keychain when you click Save Changes."
	case "reusing_vendor_prefix":
		if isZH {
			return "已复用"
		}
		return "Reusing"
	case "custom_voice_tip":
		if isZH {
			return "纯文本视觉模式 · 可在「进阶分工」开启独立语音转写"
		}
		return "Screenshot + text · enable standalone Speech in Role Routing for voice"
	case "open_routing_btn":
		if isZH {
			return "调整分工"
		}
		return "Configure"
	case "summary_title":
		if isZH {
			return "进阶模型分工"
		}
		return "Optional Role Helpers"
	case "role_planner_title":
		if isZH {
			return "复杂任务规划"
		}
		return "Complex Task Planner"
	case "role_planner_off":
		if isZH {
			return "用 DeepSeek / Claude / GPT / Ollama 处理多步规划；关闭时仅用主模型"
		}
		return "Use DeepSeek, Claude, GPT, or Ollama for multi-step planning; off uses primary model only"
	case "role_decision_title":
		if isZH {
			return "云端快速状态判断"
		}
		return "Cloud Fast Decision"
	case "role_decision_off":
		if isZH {
			return "当前使用本地确定性规则（<1 ms，零费用）；开启后可由云端小模型辅助判断"
		}
		return "Using deterministic local rules (<1 ms, zero cost); enable for cloud fast-decision assist"
	case "role_grounding_title":
		if isZH {
			return "独立视觉定位模型"
		}
		return "Dedicated Visual Grounding"
	case "role_grounding_off":
		if isZH {
			return "默认优先用系统辅助功能树定位控件；仅在复杂自绘界面时按需开启"
		}
		return "Uses OS Accessibility tree by default; enable a local VLM only for custom-drawn UIs"
	case "role_speech_title":
		if isZH {
			return "独立语音模型与推理选项"
		}
		return "Standalone Speech & Inference"
	case "role_speech_hint":
		if isZH {
			return "麦克风与扬声器硬件请在左侧「语音」页设置；此处仅给纯文本模型补充转写与播报。"
		}
		return "Hardware mic & speakers live in the Voice sidebar tab; enable STT/TTS here for text-only models."
	case "field_base_url":
		if isZH {
			return "服务地址"
		}
		return "Base URL"
	case "field_vision_model":
		if isZH {
			return "视觉模型"
		}
		return "Vision Model"
	case "field_stt_provider":
		if isZH {
			return "转写服务"
		}
		return "STT Service"
	case "field_tts_provider":
		if isZH {
			return "播报服务"
		}
		return "TTS Service"
	case "field_model":
		if isZH {
			return "模型名称"
		}
		return "Model"
	case "field_voice":
		if isZH {
			return "音色"
		}
		return "Voice"
	case "keys_intro":
		if isZH {
			return "每个服务商只需配置一次密钥，适用角色自动复用；点右下角「保存更改」写入系统凭据库。"
		}
		return "Enter each vendor key once to share across roles, then click Save Changes to store in OS Keychain."
	case "vendor_qwen":
		if isZH {
			return "通义千问 (Qwen)"
		}
		return "Qwen (DashScope)"
	case "roles_qwen":
		if isZH {
			return "实时对话"
		}
		return "Realtime"
	case "vendor_gemini":
		return "Google Gemini"
	case "roles_gemini":
		if isZH {
			return "实时对话 · 快速判断"
		}
		return "Realtime · Fast Decision"
	case "vendor_openai":
		return "OpenAI"
	case "roles_openai":
		if isZH {
			return "实时对话 · 复杂规划 · 独立语音"
		}
		return "Realtime · Planner · Speech"
	case "vendor_clef":
		return "Cloudflare AI"
	case "roles_clef":
		if isZH {
			return "快速判断 (Clef)"
		}
		return "Fast Decision (Clef)"
	case "vendor_planner":
		if isZH {
			return "通用规划（DeepSeek / Claude）"
		}
		return "General Planner (DeepSeek / Claude)"
	case "roles_planner":
		if isZH {
			return "复杂任务规划"
		}
		return "Complex Task Planner"
	case "vendor_custom":
		if isZH {
			return "自定义兼容接口"
		}
		return "Custom Compatible Endpoint"
	case "roles_custom":
		if isZH {
			return "自定义主模型"
		}
		return "Custom Primary Model"
	case "status_on":
		if isZH {
			return "已开启"
		}
		return "On"
	case "status_off":
		if isZH {
			return "关闭"
		}
		return "Off"
	case "status_local_rules":
		if isZH {
			return "本地规则"
		}
		return "Local Rules"
	case "status_os_ax":
		if isZH {
			return "辅助功能"
		}
		return "OS AX"
	case "summary_speech":
		if isZH {
			return "独立语音"
		}
		return "Speech"
	default:
		return key
	}
}

func decisionBackendDisplayName(c Copy, b config.DecisionBackend) string {
	switch b {
	case config.DecisionBackendGemini:
		return c.DecisionGeminiName
	case config.DecisionBackendOpenAI:
		return "OpenAI Decisions"
	case config.DecisionBackendClef:
		return c.DecisionClefName
	case config.DecisionBackendStructured:
		return c.DecisionStructuredName
	default:
		return string(b)
	}
}

func vendorDisplayName(lang Language, sk config.SecretKey) string {
	switch sk {
	case config.SecretKeyOpenAIAPIKey:
		return "OpenAI"
	case config.SecretKeyGeminiAPIKey:
		return "Gemini"
	case config.SecretKeyQwenAPIKey:
		if lang == LangZH || lang == LangZHTW {
			return "通义千问"
		}
		return "Qwen"
	default:
		return ""
	}
}

// renderModelsTabV042 renders the redesigned 3-tab A+B Fusion Models & Keys workspace:
//   - Primary (主模型): 1-click scene presets + real-time model + unified Key input & model version + role summary
//   - Role Routing (进阶分工): 4 progressively disclosed role cards (collapsed to 1 row when OFF)
//   - API Keys (服务商密钥): centralized vendor key vault with automatic cross-role reuse
func renderModelsTabV042(ctx *ui.Context, state *SettingsState, c Copy) {
	lang := state.Lang.Get()
	sub := ModelsSubRealtime
	if state.ModelsSub != nil {
		sub = state.ModelsSub.Get()
	}

	ui.Text(c.SettingsProviderSec).Style(stylePageTitle)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		renderSegmentedControl([]struct{ Value, Label string }{
			{"primary", modelsV042Label(lang, "tab_primary")},
			{"routing", modelsV042Label(lang, "tab_routing")},
			{"keys", modelsV042Label(lang, "tab_keys")},
		}, modelsSubValueV042(sub), func(val string) {
			if state.ModelsSub == nil {
				return
			}
			switch val {
			case "routing":
				state.ModelsSub.Set(ModelsSubDecision)
			case "keys":
				state.ModelsSub.Set(ModelsSubKeys)
			default:
				state.ModelsSub.Set(ModelsSubRealtime)
			}
		})
	})

	switch modelsSubValueV042(sub) {
	case "routing":
		renderRoleRoutingSubTab(ctx, state, c)
	case "keys":
		renderVendorKeyVaultSubTab(state, c)
	default:
		renderPrimaryModelSubTab(ctx, state, c)
	}
}

func modelsSubValueV042(sub ModelsSubTab) string {
	switch sub {
	case ModelsSubDecision, ModelsSubGrounding, ModelsSubPlanner, ModelsSubSpeech:
		return "routing"
	case ModelsSubKeys:
		return "keys"
	default:
		return "primary"
	}
}

// renderPrimaryModelSubTab is the 90%-user home: synced scene presets, 2x2 primary selector,
// unified Key + Test + Model version above the fold, and a compact summary jumping to Role Routing.
func renderPrimaryModelSubTab(ctx *ui.Context, state *SettingsState, c Copy) {
	lang := state.Lang.Get()
	activeProv := config.ProviderID(state.Provider.Get())

	// 1. Unified Scene Presets strip (true two-way sync with live signals, wraps cleanly at compact width).
	if state.V030 != nil {
		matched := detectedProfileID(state)
		ui.Row().Style(styleCard, s.Padding(s.Pad(12, 16)), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
			ui.Text(profileLabel(lang, "title")).Style(styleBodyLabel)
			if matched == "" {
				ui.Box().Style(s.Padding(s.Pad(2, 8)), s.Radius(999), s.Background(tokSurfaceSubtle)).Children(func() {
					ui.Text(modelsV042Label(lang, "preset_custom")).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
				})
			}
			ui.Spacer()
			for _, pid := range []config.ProfileID{
				config.ProfileOfflineTutor,
				config.ProfileLocalPrivacy,
				config.ProfileHybridValue,
				config.ProfileCloudFlagship,
			} {
				p := pid
				renderCompactChip(profileLabel(lang, string(p)), matched == p, func() {
					state.ApplyProfilePreset(p)
				})
			}
		})
	}

	// 2. Compact 2x2 Primary Real-Time Provider Grid.
	type providerCardDef struct {
		ID      config.ProviderID
		Name    string
		Version func() string
		Icon    *ui.SVG
		Tint    s.Color
		Fg      s.Color
	}
	renderProvCard := func(prov providerCardDef) {
		selected := prov.ID == activeProv
		cardStyle := s.Of(
			s.Grow(1),
			s.Basis(0),
			s.MinWidth(0),
			s.Padding(s.Pad(12, 14)),
			s.Gap(12),
			s.Align(s.Center),
			s.Radius(14),
			s.Background(tokSurface),
			s.Cursor(s.CursorPointer),
			motionState,
		)
		if selected {
			cardStyle = s.Of(cardStyle, s.BorderWidth(2), s.BorderColor(tokAccent), s.Shadow(shadowSelected))
		} else {
			cardStyle = s.Of(cardStyle, s.BorderWidth(1), s.BorderColor(tokBorder), s.Hover(s.BorderColor(s.LightDark(s.Hex("#C3D2E5"), s.Hex("#34486B"))), s.Shadow(shadowCard)))
		}
		ui.Row().Style(cardStyle).Label(prov.Name).AccessSelected(selected).OnClick(func() {
			state.Provider.Set(string(prov.ID))
		}).Children(func() {
			renderIconTile(prov.Icon, prov.Tint, prov.Fg)
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(prov.Name).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.SingleLine(true), s.Ellipsis("…"))
				ui.Text(prov.Version).Style(s.FontSize(13), s.TextColor(tokInkMuted), s.SingleLine(true), s.Ellipsis("…"))
			})
			renderCheckCircle(selected)
		})
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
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
				Icon: iconQwenMark, Tint: tokAccentSoft, Fg: tokAccent,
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
				Icon: iconSparkles, Tint: tokAccentSoft, Fg: tokAccentStrong,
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
				Icon: iconCpu, Tint: tokAccentSoft, Fg: tokAccent,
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
				Icon: iconGlobe, Tint: tokAccentSoft, Fg: tokAccentStrong,
			})
		})
	})

	// Lightweight Built-in Sandbox row.
	mockSelected := activeProv == config.ProviderMock
	mockStyle := s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(10, 14)),
		s.Gap(10),
		s.Align(s.Center),
		s.Radius(14),
		s.Background(tokSurface),
		s.Cursor(s.CursorPointer),
		motionState,
	)
	if mockSelected {
		mockStyle = s.Of(mockStyle, s.BorderWidth(2), s.BorderColor(tokAccent), s.Shadow(shadowSelected))
	} else {
		mockStyle = s.Of(mockStyle, s.BorderWidth(1), s.BorderColor(tokBorder), s.Hover(s.BorderColor(s.LightDark(s.Hex("#C3D2E5"), s.Hex("#34486B")))))
	}
	ui.Row().Style(mockStyle).Label(c.ProviderMockName).AccessSelected(mockSelected).OnClick(func() {
		state.Provider.Set(string(config.ProviderMock))
	}).Children(func() {
		renderNavIcon(icoValSandbox, 22)
		ui.Text(c.ProviderMockName).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.NoWrap(true))
		ui.Text(c.ProviderMockTag).Style(s.FontSize(13), s.TextColor(tokInkMuted), s.NoWrap(true))
		ui.Spacer()
		renderCheckCircle(mockSelected)
	})

	if mockSelected {
		ui.Row().Style(styleCard, s.Align(s.Center), s.Gap(18)).Children(func() {
			renderArt(artSandboxFlyer, 136, 88)
			ui.Text(c.ProviderOfflineNote).Style(s.FontSize(14), s.TextColor(tokInkSecondary), s.Grow(1), s.LineHeight(1.5))
		})
		renderRoleSummaryStrip(state, c)
		return
	}

	// 3. Active Primary Model Configuration Card (API Key + Test + Model Version all above the fold).
	primaryStatus := state.effectivePrimaryKeyStatus()
	activeSK := state.ActiveSecretKey()
	primaryDraftSig := state.KeyDraft
	if state.KeyVault != nil && activeSK != "" {
		if vs := state.KeyVault.DraftFor(activeSK); vs != nil {
			primaryDraftSig = vs
		}
	}
	ui.Column().Style(styleCard, s.Gap(14)).Children(func() {
		capText := c.CapabilityRealtimeAudio
		if activeProv == config.ProviderCustom {
			capText = modelsV042Label(lang, "custom_voice_tip")
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(c.SettingsAPIKey).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary))
				ui.Text(capText).Style(s.FontSize(12), s.TextColor(tokInkMuted), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0))
				renderStatusPill(func() string {
					return credStatusText(lang, c, state.effectivePrimaryKeyStatus())
				}, func() statusTone {
					return credStatusTone(state.effectivePrimaryKeyStatus())
				})
			})

			// Single-save-CTA key row: Input + lightweight Test Connection + optional Clear (no duplicate blue Save!).
			placeholder := credStatusPlaceholder(lang, primaryStatus)
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.TextInput(primaryDraftSig).Password(true).Placeholder(placeholder).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsAPIKey)
				ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(c.SettingsTestConnBtn).Disabled(func() bool {
					return state.TestingConn != nil && state.TestingConn.Get()
				}).OnClick(func() {
					runPrimaryConnectionProbe(ctx, state, c)
				}).Children(func() {
					ui.Icon(iconZap).Style(s.Width(14), s.Height(14), s.TextColor(tokAccent))
					ui.Text(func() string {
						curC := copyFor(state.Lang.Get())
						if state.TestingConn != nil && state.TestingConn.Get() {
							return curC.SettingsTestingConn
						}
						return curC.SettingsTestConnBtn
					}).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})
				ui.Dynamic(func() {
					stNow := state.effectivePrimaryKeyStatus()
					hasDraft := (primaryDraftSig != nil && strings.TrimSpace(primaryDraftSig.Get()) != "") ||
						(state.KeyDraft != nil && strings.TrimSpace(state.KeyDraft.Get()) != "")
					if stNow.Kind != credDedicated && !hasDraft {
						return
					}
					ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(c.SettingsClearKey).OnClick(func() {
						sk := state.ActiveSecretKey()
						state.clearDraftForSlot(sk)
						if sk == "" {
							return
						}
						if state.OnClearKey != nil && stNow.Kind == credDedicated {
							if err := state.OnClearKey(sk); err != nil {
								state.setFeedback(localizedSettingsError(state.Lang.Get(), err), true)
								return
							}
							if state.KeyVault != nil {
								if sig := state.KeyVault.Configured[sk]; sig != nil {
									sig.Set(false)
								}
							}
							state.credRev.Add(1)
							state.decCredRev.Add(1)
							state.planCredRev.Add(1)
							state.invalidateAllProbes()
							state.refreshAllKeyStatuses()
							nextSt := state.effectivePrimaryKeyStatus()
							state.setFeedback(clearKeyFeedback(state.Lang.Get(), c, nextSt), false)
						}
					}).Children(func() {
						ui.Text(c.SettingsClearKey).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary), s.NoWrap(true))
					})
				})
			})

			ui.Dynamic(func() {
				if state.ConnResultText != nil {
					if res := strings.TrimSpace(state.ConnResultText.Get()); res != "" {
						col := tokStatusOKFg
						if state.ConnResultError != nil && state.ConnResultError.Get() {
							col = tokStatusDangerFg
						}
						ui.Text(res).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(col), s.MaxLines(2))
						return
					}
				}
				hint := modelsV042Label(lang, "save_footer_hint")
				if activeProv == config.ProviderCustom {
					hint = c.SettingsKeyOptionalLoopback
				}
				ui.Text(hint).Style(styleMutedCaption)
			})
		})

		renderGlacierDivider()

		switch activeProv {
		case config.ProviderQwen:
			renderModelVersionWithChips(c.SettingsModelVersion, state.QwenModel, config.DefaultQwenModel, []string{"qwen3.8-omni-flash-realtime", "qwen3-omni-flash-realtime"})
			renderGlacierDivider()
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
				}, curRegion, func(val string) { state.QwenRegion.Set(val) })
			})
			renderGlacierDivider()
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(c.SettingsWorkspaceID).Style(styleBodyLabel)
					ui.Box().Style(s.Padding(s.Pad(2, 7)), s.Radius(6), s.Background(tokSurfaceSubtle)).Children(func() {
						ui.Text(c.SettingsWorkspaceOptional).Style(s.FontSize(12), s.TextColor(tokInkMuted))
					})
				})
				ui.TextInput(state.WorkspaceID).Placeholder("ws-your-workspace").Style(ccInputStyle, s.Grow(1)).Label(c.SettingsWorkspaceID)
			})

		case config.ProviderGemini:
			renderModelVersionWithChips(c.SettingsModelVersion, state.GeminiModel, config.DefaultGeminiModel, []string{"gemini-4-live", "gemini-2.5-flash-native-audio-preview"})

		case config.ProviderOpenAI:
			renderModelVersionWithChips(c.SettingsModelVersion, state.OpenAIModel, config.DefaultOpenAIModel, []string{"gpt-realtime-2.1", "gpt-realtime", "gpt-4o-realtime-preview"})

		case config.ProviderCustom:
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text(c.SettingsCustomPresets).Style(styleBodyLabel)
				ui.Dynamic(func() {
					curURL := strings.TrimRight(strings.TrimSpace(state.CustomBaseURL.Get()), "/")
					ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
						for _, pr := range CustomModelPresets(c) {
							p := pr
							renderCompactChip(p.Label, strings.EqualFold(curURL, p.BaseURL), func() {
								state.ApplyCustomPreset(p)
							})
						}
					})
				})
			})
			renderGlacierDivider()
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
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(c.SettingsCustomBaseURL).Style(styleBodyLabel)
				ui.TextInput(state.CustomBaseURL).Placeholder(config.DefaultCustomBaseURL).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsCustomBaseURL)
			})
			renderGlacierDivider()
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
				ui.TextInput(state.CustomModel).Placeholder(config.DefaultCustomModel).Style(ccInputStyle, s.Grow(1)).Label(c.SettingsModelVersion)
			})
		}
	})

	// 4. Compact Role Routing Summary Strip (1-click jump into Role Routing).
	renderRoleSummaryStrip(state, c)
}

func renderModelVersionWithChips(label string, sig *ui.Signal[string], placeholder string, presets []string) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(label).Style(styleBodyLabel)
			ui.TextInput(sig).Placeholder(placeholder).Style(ccInputStyle, s.Grow(1)).Label(label)
		})
		ui.Dynamic(func() {
			cur := strings.TrimSpace(sig.Get())
			ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
				for _, ver := range presets {
					v := ver
					renderCompactChip(v, cur == v, func() { sig.Set(v) })
				}
			})
		})
	})
}

func renderRoleSummaryStrip(state *SettingsState, c Copy) {
	lang := state.Lang.Get()
	plannerText := modelsV042Label(lang, "status_off")
	plannerTone := toneNeutral
	if state.PlannerEnabled != nil && state.PlannerEnabled.Get() {
		plannerText = defaultIfEmpty(signalStr(state.PlannerModel), modelsV042Label(lang, "status_on"))
		plannerTone = toneAccent
	}
	decText := modelsV042Label(lang, "status_local_rules")
	decTone := toneOK
	if state.isCloudDecisionActive() {
		decText = decisionBackendDisplayName(c, config.DecisionBackend(signalStr(state.DecisionBackend)))
		decTone = toneAccent
	}
	groundText := modelsV042Label(lang, "status_os_ax")
	groundTone := toneNeutral
	if state.V030 != nil && state.V030.GroundingEnabled.Get() {
		groundText = defaultIfEmpty(signalStr(state.V030.GroundingModel), modelsV042Label(lang, "status_on"))
		groundTone = toneAccent
	}
	speechText := modelsV042Label(lang, "status_off")
	speechTone := toneNeutral
	if state.V030 != nil && (state.V030.STTEnabled.Get() || state.V030.TTSEnabled.Get()) {
		speechText = modelsV042Label(lang, "status_on")
		speechTone = toneAccent
	}

	renderEllipsizedSummaryPill := func(label string, tone statusTone) {
		bg := tokSurfaceSubtle
		fg := tokInkSecondary
		switch tone {
		case toneOK:
			bg = tokStatusOKBg
			fg = tokStatusOKFg
		case toneAccent:
			bg = tokAccentSoft
			fg = tokAccentInk
		}
		ui.Row().Style(s.Padding(s.Pad(4, 10)), s.Radius(999), s.Background(bg), s.Align(s.Center), s.MaxWidth(210)).Children(func() {
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(fg), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
		})
	}

	ui.Row().Style(styleCard, s.Padding(s.Pad(14, 18)), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Column().Style(s.Gap(6), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(modelsV042Label(lang, "summary_title")).Style(styleBodyLabel)
			ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
				renderEllipsizedSummaryPill(modelsV042Label(lang, "role_planner_title")+": "+plannerText, plannerTone)
				renderEllipsizedSummaryPill(modelsV042Label(lang, "role_decision_title")+": "+decText, decTone)
				renderEllipsizedSummaryPill(modelsV042Label(lang, "role_grounding_title")+": "+groundText, groundTone)
				renderEllipsizedSummaryPill(modelsV042Label(lang, "summary_speech")+": "+speechText, speechTone)
			})
		})
		ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(modelsV042Label(lang, "open_routing_btn")).OnClick(func() {
			if state.ModelsSub != nil {
				state.ModelsSub.Set(ModelsSubDecision)
			}
		}).Children(func() {
			ui.Text(modelsV042Label(lang, "open_routing_btn")).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
		})
	})
}

// renderRoleRoutingSubTab presents 4 clean progressively disclosed role cards.
// Every disabled role collapses to a single calm row (zero exposed form fields until turned ON).
func renderRoleRoutingSubTab(ctx *ui.Context, state *SettingsState, c Copy) {
	lang := state.Lang.Get()

	// Card 1: Complex Task Planner (L3 General LLM)
	plannerOn := state.PlannerEnabled != nil && state.PlannerEnabled.Get()
	ui.Column().Style(styleCard, s.Gap(14)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			renderIconTile(iconLayers, tokAccentSoft, tokAccent)
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(modelsV042Label(lang, "role_planner_title")).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary))
				ui.Text(modelsV042Label(lang, "role_planner_off")).Style(styleMutedCaption)
			})
			ui.Switch(state.PlannerEnabled, "").Label(modelsV042Label(lang, "role_planner_title"))
		})
		if plannerOn {
			renderGlacierDivider()
			renderPlannerExpandedBody(ctx, state, c)
		}
	})

	// Card 2: Cloud Fast Decision (L1 — OFF = pure <1ms deterministic local rules)
	cloudDecOn := state.isCloudDecisionActive()
	ui.Column().Style(styleCard, s.Gap(14)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			iconBg, iconFg := tokStatusOKBg, tokStatusOKFg
			if cloudDecOn {
				iconBg, iconFg = tokAccentSoft, tokAccent
			}
			renderIconTile(iconZap, iconBg, iconFg)
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(modelsV042Label(lang, "role_decision_title")).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary))
				ui.Text(modelsV042Label(lang, "role_decision_off")).Style(styleMutedCaption)
			})
			if state.KeyVault != nil && state.KeyVault.CloudDecisionEnabled != nil {
				ui.Switch(state.KeyVault.CloudDecisionEnabled, "").Label(modelsV042Label(lang, "role_decision_title"))
			}
		})
		if cloudDecOn {
			renderGlacierDivider()
			renderCloudDecisionExpandedBody(ctx, state, c)
		}
	})

	// Card 3: Dedicated Visual Grounding (L2 — OFF = OS Accessibility Tree)
	if state.V030 != nil {
		groundOn := state.V030.GroundingEnabled.Get()
		ui.Column().Style(styleCard, s.Gap(14)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
				renderIconTile(iconEye, tokAccentSoft, tokAccent)
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(modelsV042Label(lang, "role_grounding_title")).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary))
					ui.Text(modelsV042Label(lang, "role_grounding_off")).Style(styleMutedCaption)
				})
				ui.Switch(state.V030.GroundingEnabled, "").Label(modelsV042Label(lang, "role_grounding_title"))
			})
			if groundOn {
				renderGlacierDivider()
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
					ui.Text(v030Label(lang, "grounding_mode")).Style(styleBodyLabel)
					ui.Spacer()
					curMode := state.V030.GroundingMode.Get()
					if curMode != string(config.GroundingModeAXThenVLM) {
						curMode = string(config.GroundingModeVLMOnly)
					}
					renderSegmentedControl([]struct{ Value, Label string }{
						{string(config.GroundingModeVLMOnly), "VLM"},
						{string(config.GroundingModeAXThenVLM), "AX → VLM"},
					}, curMode, func(v string) { state.V030.GroundingMode.Set(v) })
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(modelsV042Label(lang, "field_base_url")).Style(styleBodyLabel)
					ui.TextInput(state.V030.GroundingBaseURL).Placeholder(config.DefaultGroundingBaseURL).Style(ccInputStyle, s.Grow(1)).Label(modelsV042Label(lang, "field_base_url"))
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(modelsV042Label(lang, "field_vision_model")).Style(styleBodyLabel)
					ui.TextInput(state.V030.GroundingModel).Placeholder(config.DefaultGroundingModel).Style(ccInputStyle, s.Grow(1)).Label(modelsV042Label(lang, "field_vision_model"))
				})
			}
		})

		// Card 4: Standalone Speech Models (STT / TTS) & Inference Options
		sttOn := state.V030.STTEnabled.Get()
		ttsOn := state.V030.TTSEnabled.Get()
		ui.Column().Style(styleCard, s.Gap(14)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
				renderIconTile(iconMic, tokAccentSoft, tokAccent)
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(modelsV042Label(lang, "role_speech_title")).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary))
					ui.Text(modelsV042Label(lang, "role_speech_hint")).Style(styleMutedCaption)
				})
			})
			renderGlacierDivider()

			// STT row (collapsed when OFF)
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(v030Label(lang, "stt_title")).Style(styleBodyLabel)
				ui.Spacer()
				ui.Switch(state.V030.STTEnabled, "").Label(v030Label(lang, "stt_title"))
			})
			if sttOn {
				curSTT := state.V030.STTProvider.Get()
				if curSTT != string(config.SpeechSTTOpenAICompat) {
					curSTT = string(config.SpeechSTTLocalWhisper)
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(modelsV042Label(lang, "field_stt_provider")).Style(styleBodyLabel)
					ui.Spacer()
					renderSegmentedControl([]struct{ Value, Label string }{
						{string(config.SpeechSTTLocalWhisper), "Local Whisper"},
						{string(config.SpeechSTTOpenAICompat), "OpenAI STT"},
					}, curSTT, func(v string) {
						state.V030.STTProvider.Set(v)
						if v == string(config.SpeechSTTOpenAICompat) && config.IsLoopbackEndpoint(state.V030.STTBaseURL.Get()) {
							state.V030.STTBaseURL.Set("https://api.openai.com/v1")
						} else if v == string(config.SpeechSTTLocalWhisper) && strings.Contains(state.V030.STTBaseURL.Get(), "api.openai.com") {
							state.V030.STTBaseURL.Set(config.DefaultSTTBaseURL)
						}
					})
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(modelsV042Label(lang, "field_base_url")).Style(styleBodyLabel)
					ui.TextInput(state.V030.STTBaseURL).Placeholder(config.DefaultSTTBaseURL).Style(ccInputStyle, s.Grow(1)).Label("STT URL")
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(modelsV042Label(lang, "field_model")).Style(styleBodyLabel)
					ui.TextInput(state.V030.STTModel).Placeholder(config.DefaultSTTModel).Style(ccInputStyle, s.Grow(1)).Label("STT Model")
				})
			}

			renderGlacierDivider()

			// TTS row (collapsed when OFF)
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(v030Label(lang, "tts_title")).Style(styleBodyLabel)
				ui.Spacer()
				ui.Switch(state.V030.TTSEnabled, "").Label(v030Label(lang, "tts_title"))
			})
			if ttsOn {
				curTTS := state.V030.TTSProvider.Get()
				if curTTS != string(config.SpeechTTSLocalHTTP) {
					curTTS = string(config.SpeechTTSOpenAICompat)
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(modelsV042Label(lang, "field_tts_provider")).Style(styleBodyLabel)
					ui.Spacer()
					renderSegmentedControl([]struct{ Value, Label string }{
						{string(config.SpeechTTSOpenAICompat), "OpenAI TTS"},
						{string(config.SpeechTTSLocalHTTP), "Local HTTP"},
					}, curTTS, func(v string) {
						state.V030.TTSProvider.Set(v)
						if v == string(config.SpeechTTSLocalHTTP) && strings.Contains(state.V030.TTSBaseURL.Get(), "api.openai.com") {
							state.V030.TTSBaseURL.Set("http://127.0.0.1:8880/v1")
						} else if v == string(config.SpeechTTSOpenAICompat) && config.IsLoopbackEndpoint(state.V030.TTSBaseURL.Get()) {
							state.V030.TTSBaseURL.Set(config.DefaultTTSBaseURL)
						}
					})
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(modelsV042Label(lang, "field_base_url")).Style(styleBodyLabel)
					ui.TextInput(state.V030.TTSBaseURL).Placeholder(config.DefaultTTSBaseURL).Style(ccInputStyle, s.Grow(1)).Label("TTS URL")
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					ui.Text(modelsV042Label(lang, "field_voice")).Style(styleBodyLabel)
					ui.TextInput(state.V030.TTSVoice).Placeholder(config.DefaultTTSVoice).Style(ccInputStyle, s.Grow(1)).Label("TTS Voice")
				})
			}

			renderGlacierDivider()

			// Inference options
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(v030Label(lang, "text_only_mute")).Style(styleBodyLabel)
				ui.Spacer()
				ui.Switch(state.V030.RealtimeTextOnly, "").Label(v030Label(lang, "text_only_mute"))
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(v030Label(lang, "disable_thinking")).Style(styleBodyLabel)
				ui.Spacer()
				ui.Switch(state.V030.DisableThinking, "").Label(v030Label(lang, "disable_thinking"))
			})
		})
	}
}

func credStatusText(lang Language, c Copy, st roleCredStatus) string {
	switch st.Kind {
	case credDedicated:
		return c.SettingsKeySaved
	case credReused:
		return modelsV042Label(lang, "reusing_vendor_prefix") + " " + vendorDisplayName(lang, st.ReusedVendor)
	case credUnavailable:
		return modelsV042Label(lang, "key_unavailable")
	default:
		return c.SettingsKeyNotSet
	}
}

func credStatusTone(st roleCredStatus) statusTone {
	switch st.Kind {
	case credDedicated, credReused:
		return toneOK
	case credUnavailable:
		return toneDanger
	default:
		return toneWarn
	}
}

func credStatusPlaceholder(lang Language, st roleCredStatus) string {
	switch st.Kind {
	case credReused:
		return modelsV042Label(lang, "key_reused_placeholder")
	case credDedicated:
		return modelsV042Label(lang, "key_saved_placeholder")
	default:
		return modelsV042Label(lang, "key_enter_placeholder")
	}
}

func clearKeyFeedback(lang Language, c Copy, nextSt roleCredStatus) string {
	if nextSt.Kind == credReused && nextSt.ReusedVendor != "" {
		return modelsV042Label(lang, "key_cleared_reusing") + " " + vendorDisplayName(lang, nextSt.ReusedVendor)
	}
	return c.SettingsKeyNotSet
}

func renderPlannerExpandedBody(ctx *ui.Context, state *SettingsState, c Copy) {
	lang := state.Lang.Get()
	plannerSt := state.effectivePlannerKeyStatus()
	plannerRole := modelsV042Label(lang, "role_planner_title")

	// Quick Presets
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
					})
				}
			})
		})
	})

	// API Key + Test Connection + Clear (unified save via bottom-right Save Changes)
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(c.SettingsAPIKey).Style(styleBodyLabel)
			ui.Spacer()
			renderStatusPill(func() string {
				return credStatusText(lang, c, state.effectivePlannerKeyStatus())
			}, func() statusTone {
				return credStatusTone(state.effectivePlannerKeyStatus())
			})
		})
		placeholder := credStatusPlaceholder(lang, plannerSt)
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.TextInput(state.PlannerKeyDraft).Password(true).Placeholder(placeholder).Style(ccInputStyle, s.Grow(1)).Label(plannerRole + " · " + c.SettingsAPIKey)
			ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(plannerRole + " · " + c.SettingsTestConnBtn).Disabled(func() bool {
				return state.PlannerTesting != nil && state.PlannerTesting.Get()
			}).OnClick(func() {
				runPlannerConnectionProbe(ctx, state, c)
			}).Children(func() {
				ui.Icon(iconZap).Style(s.Width(14), s.Height(14), s.TextColor(tokAccent))
				ui.Text(func() string {
					curC := copyFor(state.Lang.Get())
					if state.PlannerTesting != nil && state.PlannerTesting.Get() {
						return curC.SettingsTestingConn
					}
					return curC.SettingsTestConnBtn
				}).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
			ui.Dynamic(func() {
				stNow := state.effectivePlannerKeyStatus()
				hasDraft := state.PlannerKeyDraft != nil && strings.TrimSpace(state.PlannerKeyDraft.Get()) != ""
				if stNow.Kind != credDedicated && !hasDraft {
					return
				}
				ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(plannerRole + " · " + c.SettingsClearKey).OnClick(func() {
					state.clearDraftForSlot(config.SecretKeyPlannerAPIKey)
					if state.OnClearKey != nil && stNow.Kind == credDedicated {
						if err := state.OnClearKey(config.SecretKeyPlannerAPIKey); err != nil {
							state.setFeedback(localizedSettingsError(state.Lang.Get(), err), true)
							return
						}
						if state.KeyVault != nil {
							if sig := state.KeyVault.Configured[config.SecretKeyPlannerAPIKey]; sig != nil {
								sig.Set(false)
							}
						}
						state.credRev.Add(1)
						state.decCredRev.Add(1)
						state.planCredRev.Add(1)
						state.invalidateAllProbes()
						state.refreshAllKeyStatuses()
						state.setFeedback(clearKeyFeedback(state.Lang.Get(), c, state.effectivePlannerKeyStatus()), false)
					}
				}).Children(func() {
					ui.Text(c.SettingsClearKey).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary), s.NoWrap(true))
				})
			})
		})
		ui.Dynamic(func() {
			if state.PlannerConnText != nil {
				if res := strings.TrimSpace(state.PlannerConnText.Get()); res != "" {
					col := tokStatusOKFg
					if state.PlannerConnError != nil && state.PlannerConnError.Get() {
						col = tokStatusDangerFg
					}
					ui.Text(res).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(col), s.MaxLines(2))
					return
				}
			}
			ui.Text(c.SettingsKeyOptionalLoopback).Style(styleMutedCaption)
		})
	})

	// Protocol + Base URL + Model ID (role-qualified accessibility labels; Codex P2-6)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Text(c.SettingsCustomProtocol).Style(styleBodyLabel)
		ui.Spacer()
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
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(c.SettingsCustomBaseURL).Style(styleBodyLabel)
		ui.TextInput(state.PlannerBaseURL).Placeholder(config.DefaultPlannerBaseURL).Style(ccInputStyle, s.Grow(1)).Label(plannerRole + " · " + c.SettingsCustomBaseURL)
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
		ui.TextInput(state.PlannerModel).Placeholder(config.DefaultPlannerModel).Style(ccInputStyle, s.Grow(1)).Label(plannerRole + " · " + c.SettingsModelVersion)
	})
}

func renderCloudDecisionExpandedBody(ctx *ui.Context, state *SettingsState, c Copy) {
	lang := state.Lang.Get()
	curStrat := string(config.DecisionStrategyLocalFirst)
	if state.DecisionStrategy != nil && state.DecisionStrategy.Get() == string(config.DecisionStrategyHybrid) {
		curStrat = string(config.DecisionStrategyHybrid)
	}
	curBackend := config.DecisionBackendGemini
	if state.DecisionBackend != nil {
		if b := config.DecisionBackend(state.DecisionBackend.Get()); b != "" && b != config.DecisionBackendLocal {
			curBackend = b
		}
	}

	// Routing mode (only Local-First vs Hybrid — Local-Only is handled cleanly by the top toggle!).
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Text(c.DecisionStrategyLabel).Style(styleBodyLabel)
		ui.Spacer()
		renderSegmentedControl([]struct{ Value, Label string }{
			{string(config.DecisionStrategyLocalFirst), c.StrategyLocalFirstLabel},
			{string(config.DecisionStrategyHybrid), c.StrategyHybridLabel},
		}, curStrat, func(val string) {
			if state.DecisionStrategy != nil {
				state.DecisionStrategy.Set(val)
			}
		})
	})

	// 4 Clean Cloud Decision Backend Tiles in a balanced 2x2 grid (zero contradictory Local Rules tile here).
	type decOpt struct {
		ID      config.DecisionBackend
		Name    string
		Version string
		Icon    *ui.SVG
	}
	openaiDecVer := config.DefaultDecisionOpenAIModel
	if state.V030 != nil {
		openaiDecVer = defaultIfEmpty(signalStr(state.V030.DecisionOpenAIMod), config.DefaultDecisionOpenAIModel)
	}
	renderDecTile := func(o decOpt) {
		selected := o.ID == curBackend
		tileStyle := s.Of(
			s.Grow(1), s.Basis(0), s.MinWidth(0),
			s.Padding(s.Pad(10, 12)), s.Gap(8), s.Align(s.Center),
			s.Radius(12), s.Background(tokSurfaceSubtle), s.Cursor(s.CursorPointer), motionState,
		)
		if selected {
			tileStyle = s.Of(tileStyle, s.Background(tokSurface), s.BorderWidth(2), s.BorderColor(tokAccent), s.Shadow(shadowCard))
		} else {
			tileStyle = s.Of(tileStyle, s.BorderWidth(1), s.BorderColor(tokBorder), s.Hover(s.Background(tokSurfaceHover)))
		}
		ui.Row().Style(tileStyle).Label(o.Name).AccessSelected(selected).OnClick(func() {
			if state.DecisionBackend != nil {
				state.DecisionBackend.Set(string(o.ID))
			}
			state.refreshAllKeyStatuses()
		}).Children(func() {
			ui.Icon(o.Icon).Style(s.Width(16), s.Height(16), s.TextColor(tokAccent), s.NoShrink(true))
			ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(o.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.SingleLine(true), s.Ellipsis("…"))
				ui.Text(o.Version).Style(s.FontSize(12), s.TextColor(tokInkMuted), s.SingleLine(true), s.Ellipsis("…"))
			})
			renderCheckCircle(selected)
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			renderDecTile(decOpt{ID: config.DecisionBackendGemini, Name: c.DecisionGeminiName, Version: defaultIfEmpty(signalStr(state.DecisionGeminiModel), config.DefaultDecisionGeminiModel), Icon: iconSparkles})
			renderDecTile(decOpt{ID: config.DecisionBackendOpenAI, Name: "OpenAI Decisions", Version: openaiDecVer, Icon: iconCpu})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			renderDecTile(decOpt{ID: config.DecisionBackendClef, Name: c.DecisionClefName, Version: defaultIfEmpty(signalStr(state.DecisionClefModel), config.DefaultDecisionClefModel), Icon: iconZap})
			renderDecTile(decOpt{ID: config.DecisionBackendStructured, Name: c.DecisionStructuredName, Version: defaultIfEmpty(signalStr(state.DecisionStructuredModel), config.DefaultDecisionStructuredModel), Icon: iconGlobe})
		})
	})

	// API Key + Test Connection + Clear (unified single draft per config.SecretKey; Codex P1-5)
	decSt := state.effectiveDecisionKeyStatus()
	decRole := modelsV042Label(lang, "role_decision_title")
	activeDecSK := state.ActiveDecisionSecretKey()
	decDraftSig := state.DecisionKeyDraft
	if state.KeyVault != nil && activeDecSK != "" {
		if vs := state.KeyVault.DraftFor(activeDecSK); vs != nil {
			decDraftSig = vs
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(c.SettingsAPIKey).Style(styleBodyLabel)
			ui.Spacer()
			renderStatusPill(func() string {
				return credStatusText(lang, c, state.effectiveDecisionKeyStatus())
			}, func() statusTone {
				return credStatusTone(state.effectiveDecisionKeyStatus())
			})
		})
		placeholder := credStatusPlaceholder(lang, decSt)
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.TextInput(decDraftSig).Password(true).Placeholder(placeholder).Style(ccInputStyle, s.Grow(1)).Label(decRole + " · " + c.SettingsAPIKey)
			ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(decRole + " · " + c.SettingsTestConnBtn).Disabled(func() bool {
				return state.DecisionTesting != nil && state.DecisionTesting.Get()
			}).OnClick(func() {
				runDecisionConnectionProbe(ctx, state, c)
			}).Children(func() {
				ui.Icon(iconZap).Style(s.Width(14), s.Height(14), s.TextColor(tokAccent))
				ui.Text(func() string {
					curC := copyFor(state.Lang.Get())
					if state.DecisionTesting != nil && state.DecisionTesting.Get() {
						return curC.SettingsTestingConn
					}
					return curC.SettingsTestConnBtn
				}).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
			ui.Dynamic(func() {
				sk := state.ActiveDecisionSecretKey()
				stNow := state.effectiveDecisionKeyStatus()
				hasDraft := (decDraftSig != nil && strings.TrimSpace(decDraftSig.Get()) != "") ||
					(state.DecisionKeyDraft != nil && strings.TrimSpace(state.DecisionKeyDraft.Get()) != "")
				if stNow.Kind != credDedicated && !hasDraft {
					return
				}
				ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(decRole + " · " + c.SettingsClearKey).OnClick(func() {
					state.clearDraftForSlot(sk)
					if sk == "" {
						return
					}
					if state.OnClearKey != nil && stNow.Kind == credDedicated {
						if err := state.OnClearKey(sk); err != nil {
							state.setFeedback(localizedSettingsError(state.Lang.Get(), err), true)
							return
						}
						if state.KeyVault != nil {
							if sig := state.KeyVault.Configured[sk]; sig != nil {
								sig.Set(false)
							}
						}
						state.credRev.Add(1)
						state.decCredRev.Add(1)
						state.planCredRev.Add(1)
						state.invalidateAllProbes()
						state.refreshAllKeyStatuses()
						state.setFeedback(clearKeyFeedback(state.Lang.Get(), c, state.effectiveDecisionKeyStatus()), false)
					}
				}).Children(func() {
					ui.Text(c.SettingsClearKey).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary), s.NoWrap(true))
				})
			})
		})
		ui.Dynamic(func() {
			if state.DecisionConnText != nil {
				if res := strings.TrimSpace(state.DecisionConnText.Get()); res != "" {
					col := tokStatusOKFg
					if state.DecisionConnError != nil && state.DecisionConnError.Get() {
						col = tokStatusDangerFg
					}
					ui.Text(res).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(col), s.MaxLines(2))
					return
				}
			}
			hint := modelsV042Label(lang, "save_footer_hint")
			if curBackend == config.DecisionBackendGemini {
				hint = c.DecisionGeminiKeyReuse
			} else if curBackend == config.DecisionBackendStructured || curBackend == config.DecisionBackendOpenAI {
				hint = c.SettingsKeyOptionalLoopback
			}
			ui.Text(hint).Style(styleMutedCaption)
		})
	})

	// Backend-specific fields (role-qualified accessibility labels; Codex P2-6)
	switch curBackend {
	case config.DecisionBackendGemini:
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
			ui.TextInput(state.DecisionGeminiModel).Placeholder(config.DefaultDecisionGeminiModel).Style(ccInputStyle, s.Grow(1)).Label(decRole + " · " + c.SettingsModelVersion)
		})
	case config.DecisionBackendOpenAI:
		if state.V030 != nil {
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(c.SettingsCustomBaseURL).Style(styleBodyLabel)
				ui.TextInput(state.V030.DecisionOpenAIURL).Placeholder(config.DefaultDecisionOpenAIURL).Style(ccInputStyle, s.Grow(1)).Label(decRole + " · " + c.SettingsCustomBaseURL)
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
				ui.TextInput(state.V030.DecisionOpenAIMod).Placeholder(config.DefaultDecisionOpenAIModel).Style(ccInputStyle, s.Grow(1)).Label(decRole + " · " + c.SettingsModelVersion)
			})
		}
	case config.DecisionBackendClef:
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(c.DecisionClefAccountID).Style(styleBodyLabel)
			ui.TextInput(state.DecisionClefAccountID).Placeholder("cloudflare-account-id").Style(ccInputStyle, s.Grow(1)).Label(c.DecisionClefAccountID)
		})
		renderModelVersionWithChips(decRole+" · "+c.SettingsModelVersion, state.DecisionClefModel, config.DefaultDecisionClefModel, []string{"@cf/cloudflare/clef-flash", "@cf/cloudflare/clef-2"})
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
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(c.SettingsCustomBaseURL).Style(styleBodyLabel)
			ui.TextInput(state.DecisionStructuredURL).Placeholder(config.DefaultDecisionStructuredURL).Style(ccInputStyle, s.Grow(1)).Label(decRole + " · " + c.SettingsCustomBaseURL)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(c.SettingsModelVersion).Style(styleBodyLabel)
			ui.TextInput(state.DecisionStructuredModel).Placeholder(config.DefaultDecisionStructuredModel).Style(ccInputStyle, s.Grow(1)).Label(decRole + " · " + c.SettingsModelVersion)
		})
	}
}

// renderVendorKeyVaultSubTab renders the B-style centralized Vendor API Keys vault.
// Enter each vendor's key once and every matching role automatically reuses it.
func renderVendorKeyVaultSubTab(state *SettingsState, c Copy) {
	lang := state.Lang.Get()
	if state.KeyVault == nil {
		return
	}

	ui.Text(modelsV042Label(lang, "keys_intro")).Style(styleBodySub)

	ui.Column().Style(styleCard, s.Gap(14)).Children(func() {
		for i, entry := range canonicalVendorVaultEntries {
			e := entry
			if i > 0 {
				renderGlacierDivider()
			}
			draftSig := state.KeyVault.Drafts[e.Key]
			vendorName := modelsV042Label(lang, e.ID)
			rolesText := modelsV042Label(lang, e.Roles)
			isSaved := state.vendorKeySaved(e.Key)

			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					renderIconTile(e.Icon, e.Tint, e.Fg)
					ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text(vendorName).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary))
						ui.Text(rolesText).Style(styleMutedCaption)
					})
					renderStatusPill(func() string {
						if state.vendorKeySaved(e.Key) {
							return c.SettingsKeySaved
						}
						return c.SettingsKeyNotSet
					}, func() statusTone {
						if state.vendorKeySaved(e.Key) {
							return toneOK
						}
						return toneNeutral
					})
				})

				placeholder := modelsV042Label(lang, "key_enter_placeholder")
				if isSaved {
					placeholder = modelsV042Label(lang, "key_saved_placeholder")
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.TextInput(draftSig).Password(true).Placeholder(placeholder).Style(ccInputStyle, s.Grow(1)).Label(vendorName)
					ui.Dynamic(func() {
						hasSaved := state.vendorKeySaved(e.Key)
						hasDraft := draftSig != nil && strings.TrimSpace(draftSig.Get()) != ""
						if !hasSaved && !hasDraft {
							return
						}
						ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(c.SettingsClearKey + " " + vendorName).OnClick(func() {
							state.clearDraftForSlot(e.Key)
							if state.OnClearKey != nil && hasSaved {
								if err := state.OnClearKey(e.Key); err != nil {
									state.setFeedback(localizedSettingsError(state.Lang.Get(), err), true)
									return
								}
								if sig := state.KeyVault.Configured[e.Key]; sig != nil {
									sig.Set(false)
								}
								state.credRev.Add(1)
								state.decCredRev.Add(1)
								state.planCredRev.Add(1)
								state.invalidateAllProbes()
								state.refreshAllKeyStatuses()
								state.setFeedback(c.SettingsKeyNotSet, false)
							}
						}).Children(func() {
							ui.Text(c.SettingsClearKey).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary), s.NoWrap(true))
						})
					})
				})
			})
		}
	})
}

func readDraftBytesForSlot(state *SettingsState, sk config.SecretKey) []byte {
	if state == nil || sk == "" {
		return nil
	}
	if state.KeyVault != nil {
		if vs := state.KeyVault.DraftFor(sk); vs != nil {
			if t := strings.TrimSpace(vs.Get()); t != "" {
				return []byte(t)
			}
		}
	}
	if sk == state.ActiveSecretKey() && state.KeyDraft != nil {
		if t := strings.TrimSpace(state.KeyDraft.Get()); t != "" {
			return []byte(t)
		}
	}
	if sk == state.ActiveDecisionSecretKey() && state.DecisionKeyDraft != nil {
		if t := strings.TrimSpace(state.DecisionKeyDraft.Get()); t != "" {
			return []byte(t)
		}
	}
	return nil
}

func runPrimaryConnectionProbe(ctx *ui.Context, state *SettingsState, c Copy) {
	cfg, err := state.BuildConfig()
	if err != nil {
		state.setConnResult(localizedSettingsError(state.Lang.Get(), err), true)
		return
	}
	if state.OnTestConnection == nil && state.OnTestConnectionWithDraft == nil {
		state.setConnResult(c.SettingsTestConnOK, false)
		return
	}
	sk := cfg.Provider.ActiveSecretKey()
	draftSlot := sk
	draftCopy := readDraftBytesForSlot(state, sk)
	if len(draftCopy) == 0 && cfg.Provider.Active == config.ProviderCustom {
		if fb := config.FallbackSecretKeyForCustomPrimary(cfg.Provider); fb != "" {
			if v := readDraftBytesForSlot(state, fb); len(v) > 0 {
				draftSlot = fb
				draftCopy = v
			}
		}
	}
	excludeDedicated := cfg.Provider.Active == config.ProviderCustom && state.hasHostChangedForSlot(config.SecretKeyCustomAPIKey, cfg.Provider.CustomBaseURL)
	if state.TestingConn != nil {
		state.TestingConn.Set(true)
	}
	state.setConnResult(c.SettingsTestingConn, false)
	myGen := state.probeGen.Add(1)
	expectedSig := state.providerProbeSignature()
	go func(probeCfg config.Config, slot config.SecretKey, keyBuf []byte, excl bool, gen uint64, sig string) {
		defer config.ZeroBytes(keyBuf)
		var lat time.Duration
		var probeErr error
		if state.OnTestConnectionWithDraft != nil {
			lat, probeErr = state.OnTestConnectionWithDraft(probeCfg, slot, keyBuf, excl)
		} else {
			lat, probeErr = state.OnTestConnection(probeCfg, keyBuf)
		}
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
	}(cfg, draftSlot, draftCopy, excludeDedicated, myGen, expectedSig)
}

func runDecisionConnectionProbe(ctx *ui.Context, state *SettingsState, c Copy) {
	cfg, err := state.BuildConfig()
	if err != nil {
		state.setDecisionConnResult(localizedSettingsError(state.Lang.Get(), err), true)
		return
	}
	if state.OnTestDecisionConnection == nil && state.OnTestDecisionConnectionWithDraft == nil {
		state.setDecisionConnResult(c.SettingsTestConnOK, false)
		return
	}
	sk := cfg.Decision.ActiveSecretKey()
	draftSlot := sk
	draftCopy := readDraftBytesForSlot(state, sk)
	// Codex P0-1: ONLY consider a vendor fallback draft when FallbackSecretKeyForDecision verifies
	// the exact canonical official HTTPS origin; preserve slot provenance so it can never be promoted.
	if len(draftCopy) == 0 {
		if fb := config.FallbackSecretKeyForDecision(cfg.Decision); fb != "" {
			if v := readDraftBytesForSlot(state, fb); len(v) > 0 {
				draftSlot = fb
				draftCopy = v
			}
		}
	}
	excludeDedicated := false
	switch cfg.Decision.EffectiveBackend() {
	case config.DecisionBackendStructured:
		excludeDedicated = state.hasHostChangedForSlot(sk, cfg.Decision.StructuredURL)
	case config.DecisionBackendOpenAI:
		excludeDedicated = state.hasHostChangedForSlot(sk, cfg.Decision.OpenAIURL)
	case config.DecisionBackendJev:
		excludeDedicated = state.hasHostChangedForSlot(sk, cfg.Decision.JevURL)
	}
	if state.DecisionTesting != nil {
		state.DecisionTesting.Set(true)
	}
	state.setDecisionConnResult(c.SettingsTestingConn, false)
	myGen := state.decProbeGen.Add(1)
	expectedSig := state.decisionProbeSignature()
	go func(probeCfg config.Config, slot config.SecretKey, keyBuf []byte, excl bool, gen uint64, sig string) {
		defer config.ZeroBytes(keyBuf)
		var lat time.Duration
		var probeErr error
		if state.OnTestDecisionConnectionWithDraft != nil {
			lat, probeErr = state.OnTestDecisionConnectionWithDraft(probeCfg, slot, keyBuf, excl)
		} else {
			lat, probeErr = state.OnTestDecisionConnection(probeCfg, keyBuf)
		}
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
	}(cfg, draftSlot, draftCopy, excludeDedicated, myGen, expectedSig)
}

func runPlannerConnectionProbe(ctx *ui.Context, state *SettingsState, c Copy) {
	cfg, err := state.BuildConfig()
	if err != nil {
		state.setPlannerConnResult(localizedSettingsError(state.Lang.Get(), err), true)
		return
	}
	if state.OnTestPlannerConnection == nil && state.OnTestPlannerConnectionWithDraft == nil {
		state.setPlannerConnResult(c.SettingsTestConnOK, false)
		return
	}
	draftSlot := config.SecretKeyPlannerAPIKey
	draftCopy := readDraftBytesForSlot(state, config.SecretKeyPlannerAPIKey)
	if len(draftCopy) == 0 {
		if fb := config.FallbackSecretKeyForPlanner(cfg.Planner); fb != "" {
			if v := readDraftBytesForSlot(state, fb); len(v) > 0 {
				draftSlot = fb
				draftCopy = v
			}
		}
	}
	excludeDedicated := state.hasHostChangedForSlot(config.SecretKeyPlannerAPIKey, cfg.Planner.BaseURL)
	if state.PlannerTesting != nil {
		state.PlannerTesting.Set(true)
	}
	state.setPlannerConnResult(c.SettingsTestingConn, false)
	myGen := state.planProbeGen.Add(1)
	expectedSig := state.plannerProbeSignature()
	go func(probeCfg config.Config, slot config.SecretKey, keyBuf []byte, excl bool, gen uint64, sig string) {
		defer config.ZeroBytes(keyBuf)
		var lat time.Duration
		var probeErr error
		if state.OnTestPlannerConnectionWithDraft != nil {
			lat, probeErr = state.OnTestPlannerConnectionWithDraft(probeCfg, slot, keyBuf, excl)
		} else {
			lat, probeErr = state.OnTestPlannerConnection(probeCfg, keyBuf)
		}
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
	}(cfg, draftSlot, draftCopy, excludeDedicated, myGen, expectedSig)
}
