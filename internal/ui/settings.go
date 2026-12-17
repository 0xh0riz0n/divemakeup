package ui

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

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
)

// DisplayChoice represents one live display presented for explicit opt-in in Control Center.
type DisplayChoice struct {
	ID      string
	Label   string
	Primary bool
}

// SettingsState holds reactive Signals for the 100% Native GPU Control Center (zero WebView).
// API key drafts are strictly write-only: TextInput uses Password(true), Save copies into a
// temporary []byte zeroed by config.ZeroBytes, and KeyDraft.Set("") immediately drops UI reference.
type SettingsState struct {
	Lang         *ui.Signal[Language]
	Theme        *ui.Signal[ThemeMode]
	ActiveTab    *ui.Signal[SettingsTab]
	ReduceMotion *ui.Signal[bool]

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
	FeedbackText    *ui.Signal[string]
	FeedbackError   *ui.Signal[bool]
	Saving          *ui.Signal[bool]

	// Live permissions & sandbox completion state surfaced cleanly inside Control Center tabs.
	ScreenPermStatus   *ui.Signal[string]
	MicPermStatus      *ui.Signal[string]
	ShowRestartButton  *ui.Signal[bool]
	PermStatusMsg      *ui.Signal[string]
	CompletedSandboxes *ui.Signal[*[]string]

	OnLangChange        func(lang Language)
	OnThemeChange       func(mode ThemeMode)
	OnSaveKey           func(key config.SecretKey, rawBytes []byte) error
	OnClearKey          func(key config.SecretKey) error
	OnProviderChanged   func(key config.SecretKey) bool
	OnSaveConfig        func(cfg config.Config) error
	OnOpenScreenSetting func()
	OnOpenMicSetting    func()
	OnRecheckPerms      func()
	OnRestartAfterTCC   func()
	OnRunSandbox        func(sandboxID string)
	OnOpenReplay        func()
	OnClose             func()
	OnContext           func(ctx *ui.Context)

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
	emptySB := []string{}
	return &SettingsState{
		Lang:               langSig,
		Theme:              ui.NewSignal(NormalizeThemeMode(cfg.UI.Theme)),
		ActiveTab:          ui.NewSignal(TabModels),
		Provider:           ui.NewSignal(string(cfg.Provider.Active)),
		QwenRegion:         ui.NewSignal(string(cfg.Provider.QwenRegion)),
		WorkspaceID:        ui.NewSignal(cfg.Provider.WorkspaceID),
		KeyDraft:           ui.NewSignal(""),
		KeyConfigured:      ui.NewSignal(keyConfigured),
		Displays:           ui.NewSignal(&dispCopy),
		ShareConfig:        ui.NewSignal(&shareCopy),
		MicEnabled:         ui.NewSignal(cfg.Audio.MicEnabled),
		HandsFree:          ui.NewSignal(false), // Disabled until M2.5 continuous capture wiring.
		OutputRoute:        ui.NewSignal(route),
		ToggleMaxSecs:      ui.NewSignal(strconv.Itoa(cfg.Audio.MaxTogglePTTDurationSec)),
		ProtectTerminal:    ui.NewSignal(cfg.Privacy.ProtectTerminals),
		MaxSessionMin:      ui.NewSignal(strconv.Itoa(cfg.Budget.MaxSessionMinutes)),
		SoftCostUSD:        ui.NewSignal(fmt.Sprintf("%.2f", cfg.Budget.SoftCostWarningUSD)),
		HardCostUSD:        ui.NewSignal(fmt.Sprintf("%.2f", cfg.Budget.HardCostLimitUSD)),
		ReduceMotion:       ui.NewSignal(cfg.UI.ReduceMotion),
		FeedbackText:       ui.NewSignal(""),
		FeedbackError:      ui.NewSignal(false),
		Saving:             ui.NewSignal(false),
		ScreenPermStatus:   ui.NewSignal("unknown"),
		MicPermStatus:      ui.NewSignal("unknown"),
		ShowRestartButton:  ui.NewSignal(false),
		PermStatusMsg:      ui.NewSignal(""),
		CompletedSandboxes: ui.NewSignal(&emptySB),
		baseCfg:            cfg,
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

// ClearDraft immediately clears any unsaved API key draft and transient feedback on close/hide.
func (st *SettingsState) ClearDraft() {
	st.KeyDraft.Set("")
	st.FeedbackText.Set("")
	if st.FeedbackError != nil {
		st.FeedbackError.Set(false)
	}
}

func (st *SettingsState) setFeedback(msg string, isErr bool) {
	if st.FeedbackError != nil {
		st.FeedbackError.Set(isErr)
	}
	st.FeedbackText.Set(msg)
}

// SyncFromConfig refreshes SettingsState from the latest authoritative SessionCore config on open
// so background fields like UI.OnboardingCompleted are never overwritten by a stale baseCfg.
func (st *SettingsState) SyncFromConfig(cfg config.Config, keyConfigured bool) {
	clean := cfg.Clone()
	st.baseCfg = clean
	st.displaysEdited = false
	if st.Theme != nil {
		st.Theme.Set(NormalizeThemeMode(clean.UI.Theme))
	}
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
		st.setFeedback(c.SettingsKeyEmpty, true)
		return nil
	}
	if st.OnSaveKey != nil {
		if err := st.OnSaveKey(sk, raw); err != nil {
			st.setFeedback(localizedSettingsError(st.Lang.Get(), err), true)
			return err
		}
	}
	st.KeyConfigured.Set(true)
	st.setFeedback(c.SettingsKeySaved, false)
	return nil
}

// BuildConfig constructs a validated config.Config snapshot from current UI Signals.
// Rejects malformed numeric strings explicitly instead of silently preserving stale values.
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
	cfg.Audio.HandsFreeEnabled = false // Disabled until M2.5 continuous capture wiring.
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
	if st.Theme != nil {
		cfg.UI.Theme = string(NormalizeThemeMode(string(st.Theme.Get())))
	}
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
			return "Workspace ID may contain only letters, digits, and hyphens, or stay empty."
		case strings.Contains(msg, "qwen region"):
			return "Selected region is unsupported for Qwen Realtime — choose China or Global."
		case strings.Contains(msg, "max_toggle_ptt"):
			return "Max voice clip length must be between 5 and 120 seconds."
		case strings.Contains(msg, "max_session_minutes"):
			return "Max session duration must be between 1 and 480 minutes."
		case strings.Contains(msg, "soft_cost"):
			return "Cost warning threshold cannot exceed the hard limit."
		case strings.Contains(msg, "secret store") || strings.Contains(msg, "keychain") || strings.Contains(msg, "credential"):
			return "OS credential store is locked — unlock Keychain / Credential Manager and retry."
		default:
			return err.Error()
		}
	}
	switch {
	case strings.Contains(msg, "workspace_id"):
		return "工作区 ID 仅支持字母、数字与短横线，或留空使用默认服务。"
	case strings.Contains(msg, "qwen region"):
		return "所选区域暂不支持当前实时模型，请选择「中国内地」或「国际 / 新加坡」。"
	case strings.Contains(msg, "max_toggle_ptt"):
		return "单次语音上限需在 5 到 120 秒之间。"
	case strings.Contains(msg, "max_session_minutes"):
		return "最长会话时长需在 1 到 480 分钟之间。"
	case strings.Contains(msg, "soft_cost"):
		return "提醒阈值不能高于费用上限。"
	case strings.Contains(msg, "secret store") || strings.Contains(msg, "keychain") || strings.Contains(msg, "credential"):
		return "系统凭据库已锁定或不可用，请解锁钥匙串后重试。"
	default:
		return err.Error()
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
		s.Gap(18),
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
	// Strip parenthesized tags (e.g. "(Primary)" or "(2560x1600)"), preserving resolution if present.
	if idx := strings.LastIndex(lbl, "("); idx > 0 && strings.HasSuffix(lbl, ")") {
		inner := strings.TrimSpace(lbl[idx+1 : len(lbl)-1])
		if parsed, ok := parseResolutionToken(inner); ok {
			res = parsed
		}
		lbl = strings.TrimSpace(lbl[:idx])
	}
	// Extract trailing or embedded WxH resolution token cleanly from display name.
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

	// Refresh KeyConfigured and clear stale draft/feedback whenever selected Provider changes.
	ui.Watch(state.Provider.Get, func(_, _ string) {
		state.KeyDraft.Set("")
		state.setFeedback("", false)
		if state.OnProviderChanged != nil {
			state.KeyConfigured.Set(state.OnProviderChanged(state.ActiveSecretKey()))
		}
	})

	reduceFn := func() bool {
		return state.ReduceMotion != nil && state.ReduceMotion.Get()
	}

	ui.Row().Style(ccShell).Children(func() {
		// 1. Left Glacier Ceramic Navigation Sidebar (204px).
		ui.Column().Style(ccSidebar).Children(func() {
			// Brand Header
			ui.Row().Style(s.Width(s.Fill), s.Padding(s.Pad(2, 8, 16, 8)), s.Gap(10), s.Align(s.Center)).Children(func() {
				RenderGlacierOrb(26, nil, reduceFn)
				ui.Text(func() string { return copyFor(state.Lang.Get()).AppTitle }).Style(
					s.FontSize(15),
					s.FontWeight(s.Semibold),
					s.TextColor(tokInkPrimary),
					s.LetterSpacing(-0.2),
				)
			})

			// 6 Clean Navigation Pills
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
							renderModelsTab(state, c)
						case TabScreenPerms:
							renderScreenPermsTab(state, lang, c)
						case TabVoice:
							renderVoiceTab(state, c)
						case TabPrivacyBudget:
							renderPrivacyBudgetTab(state, c)
						case TabPracticeReplay:
							renderPracticeReplayTab(state, lang, c)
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
					// Auto-save any typed API key draft so users who click "Save Changes" never lose it.
					if strings.TrimSpace(state.KeyDraft.Get()) != "" && state.ActiveSecretKey() != "" {
						if err := state.SaveAPIKeyFromDraft(); err != nil {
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
		// Language
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(c.SettingsLangLabel).Style(styleBodyLabel)
			ui.Spacer()
			renderSegmentedControl([]struct{ Value, Label string }{
				{string(LangZH), "简体中文"},
				{string(LangEN), "English"},
			}, string(state.Lang.Get()), func(val string) {
				next := NormalizeLanguage(val)
				if state.Lang.Get() != next {
					state.Lang.Set(next)
					if state.OnLangChange != nil {
						state.OnLangChange(next)
					}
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

		// Reduce Motion
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text(c.SettingsReduceMotion).Style(styleBodyLabel)
			ui.Spacer()
			ui.Switch(state.ReduceMotion, "").Label(c.SettingsReduceMotion)
		})
	})

	// Global Shortcuts Card
	ui.Text(c.SettingsShortcutsSec).Style(styleSectionTitle)
	ui.Column().Style(styleCard).Children(func() {
		renderShortcutRow(c.ShortcutVoiceLabel, []string{"Cmd / Ctrl", "Shift", "Space"})
		renderGlacierDivider()
		renderShortcutRow(c.ShortcutStopLabel, []string{"Cmd / Ctrl", "Alt", "Shift", "E"})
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

func renderModelsTab(state *SettingsState, c Copy) {
	ui.Text(c.SettingsProviderSec).Style(stylePageTitle)

	activeProv := config.ProviderID(state.Provider.Get())
	providers := []struct {
		ID   config.ProviderID
		Name string
		Tag  string
		Icon *ui.SVG
		Tint s.Color
		Fg   s.Color
	}{
		{config.ProviderQwen, c.ProviderQwenName, c.ProviderQwenTag, iconQwenMark, tokAccentSoft, tokAccent},
		{config.ProviderGemini, c.ProviderGeminiName, c.ProviderGeminiTag, iconSparkles, tokAccentSoft, tokAccentStrong},
		{config.ProviderMock, c.ProviderMockName, c.ProviderMockTag, iconCloudOff, tokSurfaceSubtle, tokInkSecondary},
	}

	// 3 Tactile Horizontal Provider Cards
	ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		for _, p := range providers {
			prov := p
			selected := prov.ID == activeProv
			cardStyle := s.Of(
				s.Grow(1),
				s.Padding(14),
				s.Gap(10),
				s.Radius(14),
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
			ui.Column().Style(cardStyle).Label(prov.Name).OnClick(func() {
				state.Provider.Set(string(prov.ID))
			}).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					renderIconTile(prov.Icon, prov.Tint, prov.Fg)
					ui.Spacer()
					renderCheckCircle(selected)
				})
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text(prov.Name).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.NoWrap(true))
					ui.Text(prov.Tag).Style(styleMutedCaption)
				})
			})
		}
	})

	// Conditional Provider Configuration Card
	if activeProv == config.ProviderMock {
		ui.Row().Style(styleCard, s.Align(s.Center)).Children(func() {
			renderIconTile(iconCloudOff, tokAccentSoft, tokAccent)
			ui.Text(c.ProviderOfflineNote).Style(s.FontSize(13), s.TextColor(tokInkSecondary), s.Grow(1))
		})
		return
	}

	ui.Column().Style(styleCard).Children(func() {
		// Qwen Region Segmented Control (only for Qwen)
		if activeProv == config.ProviderQwen {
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
		}

		// Write-Only Keychain API Key Section
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(c.SettingsAPIKey).Style(styleBodyLabel)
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
				// Password(true) hides plaintext from screen/IME/AT channels.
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
							state.setFeedback(c.SettingsKeyNotSet, false)
						}
					}
				}).Children(func() {
					ui.Text(c.SettingsClearKey).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
				})
			})
			ui.Text(c.SettingsKeyNotice).Style(styleMutedCaption)
		})

		// Optional Qwen Workspace ID
		if activeProv == config.ProviderQwen {
			renderGlacierDivider()
			ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(c.SettingsWorkspaceID).Style(styleBodyLabel)
					ui.Box().Style(s.Padding(s.Pad(2, 7)), s.Radius(6), s.Background(tokSurfaceSubtle)).Children(func() {
						ui.Text(c.SettingsWorkspaceOptional).Style(s.FontSize(11), s.TextColor(tokInkMuted))
					})
				})
				ui.TextInput(state.WorkspaceID).Placeholder("ws-your-workspace").Style(ccInputStyle, s.Grow(1)).Label(c.SettingsWorkspaceID)
			})
		}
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
				// Tactile Miniature Monitor Graphic with soft desktop silhouette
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
						// Tiny translucent mock app card silhouette
						ui.Box().Style(s.Width(42), s.Height(14), s.Radius(4), s.Background(s.RGBA(255, 255, 255, 0.72)))
						ui.Spacer()
						renderCheckCircle(selected)
					})
					ui.Spacer()
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
						// Tiny translucent dock pill silhouette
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

		// Output Route Segmented Control (no raw "unknown" label)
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

		// Max Toggle-PTT Seconds with crisp quick presets + manual input.
		// Isolate preset highlighting inside its own ui.Dynamic so typing into TextInput never
		// rebuilds the Voice tab or steals focus (Codex P1-2).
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

		// Hands-Free (cleanly marked M2.5, never confusing)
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

	// Built-in Offline Practice Sandboxes Card
	ui.Column().Style(styleCard).Children(func() {
		all := tutor.AllSandboxes()
		for i, sb := range all {
			spec := sb
			title := spec.TitleZH
			if lang == LangEN {
				title = spec.TitleEN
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
