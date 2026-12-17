package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
)

// DisplayChoice represents one live display presented for explicit opt-in in Settings.
type DisplayChoice struct {
	ID      string
	Label   string
	Primary bool
}

// SettingsState holds reactive Signals for the 100% Native GPU Settings panel (zero WebView).
// API key drafts are strictly write-only: TextInput uses Password(true), Save copies into a
// temporary []byte zeroed by config.ZeroBytes, and KeyDraft.Set("") immediately drops UI reference
// (Pi P1-5, ZCode P1-4).
type SettingsState struct {
	Lang *ui.Signal[Language]

	Provider        *ui.Signal[string]
	QwenRegion      *ui.Signal[string]
	WorkspaceID     *ui.Signal[string]
	KeyDraft        *ui.Signal[string]
	KeyConfigured   *ui.Signal[bool]
	Displays        *ui.Signal[*[]DisplayChoice]
	ShareConfig     *ui.Signal[*config.ShareConfig]
	MicEnabled      *ui.Signal[bool]
	HandsFree       *ui.Signal[bool]
	OutputRoute     *ui.Signal[string]
	ToggleMaxSecs   *ui.Signal[string]
	ProtectTerminal *ui.Signal[bool]
	MaxSessionMin   *ui.Signal[string]
	SoftCostUSD     *ui.Signal[string]
	HardCostUSD     *ui.Signal[string]
	ReduceMotion    *ui.Signal[bool]
	FeedbackText    *ui.Signal[string]
	Saving          *ui.Signal[bool]

	OnSaveKey         func(key config.SecretKey, rawBytes []byte) error
	OnClearKey        func(key config.SecretKey) error
	OnProviderChanged func(key config.SecretKey) bool
	OnSaveConfig      func(cfg config.Config) error
	OnClose           func()
	OnContext         func(ctx *ui.Context)

	baseCfg        config.Config
	displaysEdited bool
	saveGen        atomic.Uint64
	syncGen        atomic.Uint64
}

// NewSettingsState initializes SettingsState from initialCfg sharing langSig.
func NewSettingsState(langSig *ui.Signal[Language], initialCfg config.Config, keyConfigured bool, displays []DisplayChoice) *SettingsState {
	if langSig == nil {
		langSig = ui.NewSignal(NormalizeLanguage(initialCfg.UI.Language))
	}
	cfg := initialCfg.Clone()
	route := string(cfg.Audio.OutputRoute)
	if route == "" {
		route = string(config.AudioRouteUnknown)
	}
	dispCopy := append([]DisplayChoice(nil), displays...)
	shareCopy := cfg.Share
	return &SettingsState{
		Lang:            langSig,
		Provider:        ui.NewSignal(string(cfg.Provider.Active)),
		QwenRegion:      ui.NewSignal(string(cfg.Provider.QwenRegion)),
		WorkspaceID:     ui.NewSignal(cfg.Provider.WorkspaceID),
		KeyDraft:        ui.NewSignal(""),
		KeyConfigured:   ui.NewSignal(keyConfigured),
		Displays:        ui.NewSignal(&dispCopy),
		ShareConfig:     ui.NewSignal(&shareCopy),
		MicEnabled:      ui.NewSignal(cfg.Audio.MicEnabled),
		HandsFree:       ui.NewSignal(false), // Disabled until M2.5 continuous capture wiring (Audit P1-3 Option A).
		OutputRoute:     ui.NewSignal(route),
		ToggleMaxSecs:   ui.NewSignal(strconv.Itoa(cfg.Audio.MaxTogglePTTDurationSec)),
		ProtectTerminal: ui.NewSignal(cfg.Privacy.ProtectTerminals),
		MaxSessionMin:   ui.NewSignal(strconv.Itoa(cfg.Budget.MaxSessionMinutes)),
		SoftCostUSD:     ui.NewSignal(fmt.Sprintf("%.2f", cfg.Budget.SoftCostWarningUSD)),
		HardCostUSD:     ui.NewSignal(fmt.Sprintf("%.2f", cfg.Budget.HardCostLimitUSD)),
		ReduceMotion:    ui.NewSignal(cfg.UI.ReduceMotion),
		FeedbackText:    ui.NewSignal(""),
		Saving:          ui.NewSignal(false),
		baseCfg:         cfg,
	}
}

// SetDisplays updates the live display list pointer Signal on the UI thread.
func (st *SettingsState) SetDisplays(choices []DisplayChoice) {
	cp := append([]DisplayChoice(nil), choices...)
	st.Displays.Set(&cp)
}

// ClearDraft immediately clears any unsaved API key draft and transient feedback on close/hide (Pi P2-5).
func (st *SettingsState) ClearDraft() {
	st.KeyDraft.Set("")
	st.FeedbackText.Set("")
}

// SyncFromConfig refreshes SettingsState from the latest authoritative SessionCore config on open
// so background fields like UI.OnboardingCompleted are never overwritten by a stale baseCfg (Pi P2-9).
func (st *SettingsState) SyncFromConfig(cfg config.Config, keyConfigured bool) {
	clean := cfg.Clone()
	st.baseCfg = clean
	st.displaysEdited = false
	st.Provider.Set(string(clean.Provider.Active))
	st.QwenRegion.Set(string(clean.Provider.QwenRegion))
	st.WorkspaceID.Set(clean.Provider.WorkspaceID)
	st.KeyDraft.Set("")
	st.KeyConfigured.Set(keyConfigured)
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
	st.FeedbackText.Set("")
	// Codex P2-7: Never clear Saving while an async OnSaveConfig is still in flight; bump syncGen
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

// ActiveSecretKey returns the allowlisted OS SecretKey for the currently selected provider.
func (st *SettingsState) ActiveSecretKey() config.SecretKey {
	switch config.ProviderID(st.Provider.Get()) {
	case config.ProviderQwen:
		return config.SecretKeyQwenAPIKey
	case config.ProviderGemini:
		return config.SecretKeyGeminiAPIKey
	default:
		return ""
	}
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
		st.FeedbackText.Set(c.SettingsKeyEmpty)
		return nil
	}
	if st.OnSaveKey != nil {
		if err := st.OnSaveKey(sk, raw); err != nil {
			st.FeedbackText.Set(localizedSettingsError(st.Lang.Get(), err))
			return err
		}
	}
	st.KeyConfigured.Set(true)
	st.FeedbackText.Set(c.SettingsKeySaved)
	return nil
}

// BuildConfig constructs a validated config.Config snapshot from current UI Signals.
// Rejects malformed numeric strings explicitly instead of silently preserving stale values (Audit P1-3).
func (st *SettingsState) BuildConfig() (config.Config, error) {
	c := copyFor(st.Lang.Get())
	cfg := st.baseCfg.Clone()
	cfg.Provider.Active = config.ProviderID(strings.TrimSpace(st.Provider.Get()))
	cfg.Provider.QwenRegion = config.QwenRegion(strings.TrimSpace(st.QwenRegion.Get()))
	cfg.Provider.WorkspaceID = strings.TrimSpace(st.WorkspaceID.Get())

	share := st.currentShareConfig()
	if share.AuthorizedDisplayIDs == nil && (st.displaysEdited || share.DefaultShareMode != domain.ShareFollowActive) {
		share.AuthorizedDisplayIDs = []string{}
	}
	cfg.Share = share

	cfg.Audio.MicEnabled = st.MicEnabled.Get()
	cfg.Audio.HandsFreeEnabled = false // Option A: disabled in M1/M2 until continuous capture stream lands in M2.5.
	cfg.Audio.OutputRoute = config.AudioOutputRoute(strings.TrimSpace(st.OutputRoute.Get()))

	secs, err := strconv.Atoi(strings.TrimSpace(st.ToggleMaxSecs.Get()))
	if err != nil {
		return config.Config{}, errors.New(c.SettingsInvalidNum)
	}
	cfg.Audio.MaxTogglePTTDurationSec = secs

	cfg.Privacy.ProtectTerminals = st.ProtectTerminal.Get()
	mins, err := strconv.Atoi(strings.TrimSpace(st.MaxSessionMin.Get()))
	if err != nil {
		return config.Config{}, errors.New(c.SettingsInvalidNum)
	}
	cfg.Budget.MaxSessionMinutes = mins

	soft, err := strconv.ParseFloat(strings.TrimSpace(st.SoftCostUSD.Get()), 64)
	if err != nil {
		return config.Config{}, errors.New(c.SettingsInvalidNum)
	}
	cfg.Budget.SoftCostWarningUSD = soft

	hard, err := strconv.ParseFloat(strings.TrimSpace(st.HardCostUSD.Get()), 64)
	if err != nil {
		return config.Config{}, errors.New(c.SettingsInvalidNum)
	}
	cfg.Budget.HardCostLimitUSD = hard

	cfg.UI.Language = string(st.Lang.Get())
	cfg.UI.ReduceMotion = st.ReduceMotion.Get()
	if err := cfg.Validate(); err != nil {
		return config.Config{}, err
	}
	return cfg, nil
}

func localizedSettingsError(lang Language, err error) string {
	if err == nil {
		return ""
	}
	msg := strings.ToLower(err.Error())
	if lang == LangEN {
		switch {
		case strings.Contains(msg, "workspace_id"):
			return "Invalid Qwen3.8 Workspace ID (use a single DNS label or leave empty)."
		case strings.Contains(msg, "qwen region"):
			return "Selected Qwen region is unsupported for the active model."
		case strings.Contains(msg, "max_toggle_ptt"):
			return "Toggle-PTT max seconds must be between 5 and 120."
		case strings.Contains(msg, "max_session_minutes"):
			return "Max session minutes must be between 1 and 480."
		case strings.Contains(msg, "soft_cost"):
			return "Soft cost warning cannot exceed hard cost limit."
		case strings.Contains(msg, "secret store") || strings.Contains(msg, "keychain") || strings.Contains(msg, "credential"):
			return "OS credential store unavailable or locked — unlock Keychain / Credential Manager and retry."
		default:
			return err.Error()
		}
	}
	switch {
	case strings.Contains(msg, "workspace_id"):
		return "Workspace ID 格式无效（请填写单段 DNS 标签，或留空使用默认公共节点）。"
	case strings.Contains(msg, "qwen region"):
		return "当前所选 Qwen 区域不支持该实时模型（qwen3.8 请选 cn 或 intl）。"
	case strings.Contains(msg, "max_toggle_ptt"):
		return "切换录音时长上限必须在 5 到 120 秒之间。"
	case strings.Contains(msg, "max_session_minutes"):
		return "最长会话时长必须在 1 到 480 分钟之间。"
	case strings.Contains(msg, "soft_cost"):
		return "费用提醒阈值不能高于硬上限。"
	case strings.Contains(msg, "secret store") || strings.Contains(msg, "keychain") || strings.Contains(msg, "credential"):
		return "系统凭据库不可用或已锁定，请解锁钥匙串 / 凭据管理器后重试。"
	default:
		return err.Error()
	}
}

// SettingsWindowOptions builds the native Settings window. Caller MUST also apply
// win.SetContentProtection(true) immediately upon creation (Pi P1-5).
func SettingsWindowOptions(state *SettingsState) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:         copyFor(state.Lang.Get()).SettingsTitle,
		Width:         660,
		Height:        600,
		Hidden:        true,
		DisableResize: false,
		Content:       ui.View(func() { RenderSettings(state) }),
	}
}

var (
	settingsRoot = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(18),
		s.Gap(12),
		s.Background(s.Hex("#0F172A")),
	)
	settingsHeading = s.Of(
		s.FontSize(14),
		s.TextColor(s.Hex("#93C5FD")),
	)
	settingsLabel = s.Of(
		s.FontSize(12),
		s.TextColor(s.Hex("#E2E8F0")),
	)
	settingsHint = s.Of(
		s.FontSize(11),
		s.TextColor(s.Hex("#94A3B8")),
	)
	settingsRow = s.Of(
		s.Width(s.Fill),
		s.Gap(8),
		s.Align(s.Center),
	)
)

// RenderSettings builds the 100% Native Signals UI Settings panel.
func RenderSettings(state *SettingsState) {
	ctx := ui.Current()
	ctx.SetTheme(ui.DarkTheme())
	if state.OnContext != nil {
		state.OnContext(ctx)
	}

	// Refresh KeyConfigured and clear stale draft/feedback whenever selected Provider changes (Pi P2-5, Audit P2-2).
	ui.Watch(state.Provider.Get, func(_, _ string) {
		state.KeyDraft.Set("")
		state.FeedbackText.Set("")
		if state.OnProviderChanged != nil {
			state.KeyConfigured.Set(state.OnProviderChanged(state.ActiveSecretKey()))
		}
	})

	ui.ScrollView().Style(settingsRoot).Children(func() {
		ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(12))).Children(func() {
			// Section 1: Provider & Write-Only Keychain API Key
			ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsProviderSec }).Style(settingsHeading)
			ui.Row().Style(settingsRow).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsProvider }).Style(settingsLabel)
				ui.Select(state.Provider, []string{string(config.ProviderMock), string(config.ProviderQwen), string(config.ProviderGemini)})
				ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsQwenRegion }).Style(settingsLabel)
				ui.Select(state.QwenRegion, []string{string(config.QwenRegionCN), string(config.QwenRegionIntl), string(config.QwenRegionUS)})
			})

			ui.Row().Style(settingsRow).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsWorkspaceID }).Style(settingsLabel)
				ui.TextInput(state.WorkspaceID).Placeholder("ws-your-workspace").Style(s.Of(s.Grow(1)))
			})

			ui.Row().Style(settingsRow).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsAPIKey }).Style(settingsLabel)
				// Password(true) hides plaintext from screen/IME/AT channels (Pi P1-5).
				ui.TextInput(state.KeyDraft).Password(true).Placeholder("••••••••••••").Style(s.Of(s.Grow(1)))
				ui.PrimaryButton(func() string { return copyFor(state.Lang.Get()).SettingsSaveKey }).OnClick(func() {
					_ = state.SaveAPIKeyFromDraft()
				})
				ui.Button(func() string { return copyFor(state.Lang.Get()).SettingsClearKey }).OnClick(func() {
					state.KeyDraft.Set("")
					sk := state.ActiveSecretKey()
					if sk == "" {
						state.FeedbackText.Set(copyFor(state.Lang.Get()).SettingsKeyEmpty)
						return
					}
					if state.OnClearKey != nil {
						if err := state.OnClearKey(sk); err != nil {
							state.FeedbackText.Set(localizedSettingsError(state.Lang.Get(), err))
						} else {
							state.KeyConfigured.Set(false)
							state.FeedbackText.Set(copyFor(state.Lang.Get()).SettingsKeyNotSet)
						}
					}
				})
			})
			ui.Text(func() string {
				c := copyFor(state.Lang.Get())
				status := c.SettingsKeyNotSet
				if state.KeyConfigured.Get() {
					status = c.SettingsKeySaved
				}
				return status + " · " + c.SettingsKeyNotice
			}).Style(settingsHint)

			// Section 2: Authorized Displays (Explicit Opt-In)
			// Only rebuild checkbox tree when physical display list changes (not on every toggle; Audit P2-2).
			ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsDisplaysSec }).Style(settingsHeading)
			ui.Dynamic(func() {
				choices := state.currentDisplays()
				if len(choices) == 0 {
					ui.Text(copyFor(state.Lang.Get()).SettingsNoDisplays).Style(settingsHint)
					return
				}
				for _, ch := range choices {
					choice := ch
					isSelected := func(share config.ShareConfig) bool {
						if share.DefaultShareMode == domain.ShareFollowActive && share.AuthorizedDisplayIDs == nil {
							return true
						}
						for _, id := range share.AuthorizedDisplayIDs {
							if id == choice.ID {
								return true
							}
						}
						return false
					}
					checked := ui.NewSignal(isSelected(state.currentShareConfig()))
					label := choice.Label
					if label == "" {
						label = choice.ID
					}
					var syncingFromShare bool
					ui.Watch(state.ShareConfig.Get, func(nextPtr, _ *config.ShareConfig) {
						var sh config.ShareConfig
						if nextPtr != nil {
							sh = *nextPtr
						}
						want := isSelected(sh)
						if checked.Get() != want {
							syncingFromShare = true
							checked.Set(want)
							syncingFromShare = false
						}
					})
					initialized := false
					ui.Watch(checked.Get, func(v, _ bool) {
						if !initialized {
							initialized = true
							return
						}
						if syncingFromShare {
							return
						}
						state.ToggleDisplay(choice.ID, v)
					})
					ui.Checkbox(checked, label)
				}
			})

			// Section 3: Audio & Voice Input (split into two non-overflowing rows; Audit P1-10)
			ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsAudioSec }).Style(settingsHeading)
			ui.Dynamic(func() { ui.Switch(state.MicEnabled, copyFor(state.Lang.Get()).SettingsMicEnable) })
			ui.Dynamic(func() { ui.Switch(state.HandsFree, copyFor(state.Lang.Get()).SettingsHandsFree).Disabled(true) })
			ui.Row().Style(settingsRow).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsOutputRoute }).Style(settingsLabel)
				ui.Select(state.OutputRoute, []string{string(config.AudioRouteUnknown), string(config.AudioRouteSpeaker), string(config.AudioRouteHeadphones)})
				ui.Spacer()
			})
			ui.Row().Style(settingsRow).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsToggleMaxSec }).Style(settingsLabel)
				ui.TextInput(state.ToggleMaxSecs).Style(s.Of(s.Width(76)))
				ui.Spacer()
			})

			// Section 4: Privacy Floors & Budget Guardrails
			ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsPrivacySec }).Style(settingsHeading)
			ui.Dynamic(func() { ui.Switch(state.ProtectTerminal, copyFor(state.Lang.Get()).SettingsProtectTerm) })
			ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsHardFloor }).Style(settingsHint)

			ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsBudgetSec }).Style(settingsHeading)
			ui.Row().Style(settingsRow).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsBudgetMin }).Style(settingsLabel)
				ui.TextInput(state.MaxSessionMin).Style(s.Of(s.Width(64)))
				ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsBudgetSoft }).Style(settingsLabel)
				ui.TextInput(state.SoftCostUSD).Style(s.Of(s.Width(72)))
				ui.Text(func() string { return copyFor(state.Lang.Get()).SettingsBudgetHard }).Style(settingsLabel)
				ui.TextInput(state.HardCostUSD).Style(s.Of(s.Width(72)))
			})
			ui.Dynamic(func() { ui.Switch(state.ReduceMotion, copyFor(state.Lang.Get()).SettingsReduceMotion) })

			ui.Text(state.FeedbackText).Style(onbStatusInfo)

			ui.Row().Style(settingsRow).Children(func() {
				ui.Spacer()
				ui.Button(func() string { return copyFor(state.Lang.Get()).SettingsCloseBtn }).OnClick(func() {
					state.ClearDraft()
					if state.OnClose != nil {
						state.OnClose()
					}
				})
				ui.PrimaryButton(func() string { return copyFor(state.Lang.Get()).SettingsSaveBtn }).Disabled(func() bool {
					return state.Saving != nil && state.Saving.Get()
				}).OnClick(func() {
					// Auto-save any typed API key draft so users who click "Save Settings" directly never lose it (Audit P1-3).
					if strings.TrimSpace(state.KeyDraft.Get()) != "" && state.ActiveSecretKey() != "" {
						if err := state.SaveAPIKeyFromDraft(); err != nil {
							return
						}
					}
					cfg, err := state.BuildConfig()
					if err != nil {
						state.FeedbackText.Set(localizedSettingsError(state.Lang.Get(), err))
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
								// If window was re-synced or a newer save started, do not overwrite newer baseCfg/feedback.
								if state.saveGen.Load() != sGen || state.syncGen.Load() != yGen {
									return
								}
								if saveErr != nil {
									state.FeedbackText.Set(localizedSettingsError(state.Lang.Get(), saveErr))
									return
								}
								state.baseCfg = nextCfg.Clone()
								c := copyFor(state.Lang.Get())
								if nextCfg.Provider.Active != config.ProviderMock && len(nextCfg.Share.AuthorizedDisplayIDs) == 0 && nextCfg.Share.DefaultShareMode != domain.ShareFollowActive {
									state.FeedbackText.Set(c.SettingsNoDisplayWarn)
								} else {
									state.FeedbackText.Set(c.SettingsSavedOK)
								}
							})
						}(cfg, mySaveGen, mySyncGen)
						return
					}
					state.baseCfg = cfg.Clone()
					state.FeedbackText.Set(copyFor(state.Lang.Get()).SettingsSavedOK)
				})
			})
		})
	})
}
