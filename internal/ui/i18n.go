package ui

import "strings"

// Language selects the active UI localization.
type Language string

const (
	LangZH Language = "zh"
	LangEN Language = "en"
)

// NormalizeLanguage maps a config/CLI string to LangZH or LangEN.
func NormalizeLanguage(s string) Language {
	if strings.EqualFold(strings.TrimSpace(s), "en") {
		return LangEN
	}
	return LangZH
}

// Copy holds clean, concise, jargon-free localized strings for bilingual (ZH/EN) Glacier UI surfaces.
// Issue titles, summaries, and action labels live exclusively in internal/control/issues.go.
type Copy struct {
	AppTitle           string
	ModeTutor          string
	ModeExec           string
	ModePaused         string
	ModeStopped        string
	ModeSafetyStop     string
	PTTIdle            string
	PTTListening       string
	ScopeActiveDisp    string
	ScopeSingleWinSoon string
	OpenInput          string
	StartLive          string
	Interrupt          string
	Stop               string
	MoreMenu           string
	OpenSettings       string
	OpenOnboarding     string
	OpenReplay         string
	HideLiveBar        string
	SwitchToExec       string
	SwitchToTutor      string
	ExecStarting       string
	ExecConsentPrompt  string
	ExecConsentConfirm string
	ExecConsentCancel  string
	SwitchLang         string
	MenuControlCenter  string
	MenuPermissions    string
	MenuSandboxes      string
	MenuReplay         string
	MenuHide           string
	MenuSwitchLang     string
	InputTitle         string
	InputHint          string
	Submit             string
	Cancel             string
	OverlayMarker      string
	TranscriptPrefix   string

	// Localized permission statuses
	PermGranted       string
	PermNeedsRestart  string
	PermDenied        string
	PermNotDetermined string
	PermNotRequired   string
	PermUnknown       string

	// Exec diagnostics
	ExecErrInputMonitoring string
	ExecErrAccessibility   string
	ExecErrOSPermissions   string
	ExecErrStoreLocked     string
	ExecErrUnsafeDBPath    string
	ExecErrTicketMissing   string
	ExecErrAuth            string
	ExecErrClosed          string
	ExecErrCleanup         string
	ExecErrEmergencyStop   string
	ExecErrGeneric         string

	// Unified Control Center (Settings)
	SettingsTitle             string
	NavGeneral                string
	NavModels                 string
	NavScreenPerms            string
	NavVoice                  string
	NavPrivacyBudget          string
	NavPracticeReplay         string
	SettingsLangLabel         string
	SettingsAppearanceLabel   string
	ThemeLightLabel           string
	ThemeDarkLabel            string
	ThemeSystemLabel          string
	SettingsShortcutsSec      string
	ShortcutVoiceLabel        string
	ShortcutStopLabel         string
	ProviderQwenName          string
	ProviderQwenTag           string
	ProviderGeminiName        string
	ProviderGeminiTag         string
	ProviderMockName          string
	ProviderMockTag           string
	ProviderOfflineNote       string
	RegionCNLabel             string
	RegionIntlLabel           string
	SettingsProviderSec       string
	SettingsProvider          string
	SettingsQwenRegion        string
	SettingsWorkspaceID       string
	SettingsWorkspaceOptional string
	SettingsAPIKey            string
	SettingsKeySaved          string
	SettingsKeyNotSet         string
	SettingsKeyEmpty          string
	SettingsSaveKey           string
	SettingsClearKey          string
	SettingsKeyNotice         string
	SettingsDisplaysSec       string
	SettingsNoDisplays        string
	SettingsNoDisplayWarn     string
	SettingsSystemSettingsBtn string
	DisplayPrimaryLabel       string
	DisplayExternalLabel      string
	SettingsAudioSec          string
	SettingsMicEnable         string
	SettingsHandsFree         string
	SettingsHandsFreeBadge    string
	SettingsOutputRoute       string
	RouteAutoLabel            string
	RouteHeadphonesLabel      string
	RouteSpeakerLabel         string
	SettingsToggleMaxSec      string
	SettingsPrivacySec        string
	SettingsProtectTerm       string
	SettingsHardFloor         string
	SettingsBudgetSec         string
	SettingsBudgetMin         string
	SettingsBudgetSoft        string
	SettingsBudgetHard        string
	SettingsReduceMotion      string
	SettingsSaveBtn           string
	SettingsSavedOK           string
	SettingsInvalidNum        string
	SettingsCloseBtn          string
	SettingsReplayCardTitle   string
	SettingsOpenReplayBtn     string

	// Onboarding wizard
	OnbTitle               string
	OnbWelcomeHeading      string
	OnbWelcomeBody         string
	OnbValueReadOnly       string
	OnbValueOffline        string
	OnbValueInstantStop    string
	OnbStartBtn            string
	OnbBackBtn             string
	OnbPermHeading         string
	OnbPermBody            string
	OnbScreenStatus        string
	OnbMicStatus           string
	OnbOpenScreenBtn       string
	OnbOpenMicBtn          string
	OnbRecheckBtn          string
	OnbRestartBtn          string
	OnbSkipOfflineBtn      string
	OnbNextBtn             string
	OnbRecheckGranted      string
	OnbRecheckNeedsRestart string
	OnbRecheckStillDenied  string
	OnbMicRequestedHint    string
	OnbScreenRequestedHint string
	OnbProviderHeading     string
	OnbProviderBody        string
	OnbProviderReadyHint   string
	OnbConfigureBYOKBtn    string
	OnbSkipProviderBtn     string
	OnbPracticeHeading     string
	OnbPracticeBody        string
	OnbRunSandboxBtn       string
	OnbSandboxPassed       string
	OnbSandboxPending      string
	OnbSandboxWindowTitle  string
	OnbSandboxTargetLegend string
	OnbFinishHeading       string
	OnbFinishBody          string
	OnbResetGuideBtn       string
	OnbFinishBtn           string

	// Replay window
	ReplayTitle         string
	ReplayPrev          string
	ReplayNext          string
	ReplayReset         string
	ReplayClose         string
	ReplayNoSteps       string
	ReplayExclusionWarn string
	ReplayHiddenTitle   string
	ReplayHiddenDetail  string
	ReplayOfflineTitle  string
	ReplayBrokerUnavail string
	ReplayLoadFailed    string
	ReplayVerified      string
	ReplayUnverified    string

	// Tray menu
	TrayTooltip        string
	TrayShowLiveBar    string
	TrayHideLiveBar    string
	TrayStartLive      string
	TrayTogglePTT      string
	TrayInterrupt      string
	TrayStopSession    string
	TrayOpenSettings   string
	TrayOpenOnboarding string
	TrayOpenReplay     string
	TrayQuit           string
}

func copyFor(lang Language) Copy {
	if lang == LangEN {
		return Copy{
			AppTitle:           "Dive Makeup",
			ModeTutor:          "Tutor",
			ModeExec:           "Controlled Exec",
			ModePaused:         "Paused",
			ModeStopped:        "Stopped",
			ModeSafetyStop:     "Safety Paused",
			PTTIdle:            "Hold to Talk",
			PTTListening:       "Listening",
			ScopeActiveDisp:    "Pinned Display",
			ScopeSingleWinSoon: "Window",
			OpenInput:          "Ask",
			StartLive:          "Start Live",
			Interrupt:          "Pause Reply",
			Stop:               "Stop",
			MoreMenu:           "More",
			OpenSettings:       "Settings",
			OpenOnboarding:     "Guide",
			OpenReplay:         "Replay",
			HideLiveBar:        "Hide",
			SwitchToExec:       "Enable Exec…",
			SwitchToTutor:      "Back to Tutor",
			ExecStarting:       "Starting…",
			ExecConsentPrompt:  "Enable controlled execution with approval dialogs?",
			ExecConsentConfirm: "Confirm Exec",
			ExecConsentCancel:  "Cancel",
			SwitchLang:         "中文",
			MenuControlCenter:  "Control Center",
			MenuPermissions:    "Screen & Permissions",
			MenuSandboxes:      "Practice Sandboxes",
			MenuReplay:         "Task Replay",
			MenuHide:           "Hide LiveBar",
			MenuSwitchLang:     "切换为中文",
			InputTitle:         "Ask Dive Makeup",
			InputHint:          "Ask what you want AI to guide on screen…",
			Submit:             "Send",
			Cancel:             "Close",
			OverlayMarker:      "M0-SELF-POLLUTION-MARKER",
			TranscriptPrefix:   "AI",

			PermGranted:       "Granted",
			PermNeedsRestart:  "Restart Needed",
			PermDenied:        "Not Granted",
			PermNotDetermined: "Not Set",
			PermNotRequired:   "Ready",
			PermUnknown:       "Unknown",

			ExecErrInputMonitoring: "Grant macOS Input Monitoring in System Settings -> Privacy & Security, then retry.",
			ExecErrAccessibility:   "Grant macOS Accessibility in System Settings -> Privacy & Security, then retry.",
			ExecErrOSPermissions:   "Grant OS Input Monitoring & Accessibility permissions, then retry.",
			ExecErrStoreLocked:     "Another Dive Makeup instance holds the database lock.",
			ExecErrUnsafeDBPath:    "State directory contains an unsafe symlink and was rejected.",
			ExecErrTicketMissing:   "Execution failed: broker read ticket missing.",
			ExecErrAuth:            "Execution failed: broker authentication error.",
			ExecErrClosed:          "Broker disconnected — switched back to Tutor mode.",
			ExecErrCleanup:         "Cleanup unconfirmed — check broker process.",
			ExecErrEmergencyStop:   "Emergency stop unconfirmed — verify broker stopped.",
			ExecErrGeneric:         "Controlled execution unavailable — check permissions.",

			SettingsTitle:             "Dive Makeup Control Center",
			NavGeneral:                "General",
			NavModels:                 "Models & Keys",
			NavScreenPerms:            "Screen & Permissions",
			NavVoice:                  "Voice",
			NavPrivacyBudget:          "Privacy & Budget",
			NavPracticeReplay:         "Practice & Replay",
			SettingsLangLabel:         "Language",
			SettingsAppearanceLabel:   "Appearance",
			ThemeLightLabel:           "Light",
			ThemeDarkLabel:            "Dark",
			ThemeSystemLabel:          "System",
			SettingsShortcutsSec:      "Global Shortcuts",
			ShortcutVoiceLabel:        "Toggle Voice Input",
			ShortcutStopLabel:         "Emergency Stop",
			ProviderQwenName:          "Qwen Realtime",
			ProviderQwenTag:           "Live Multimodal",
			ProviderGeminiName:        "Gemini Live",
			ProviderGeminiTag:         "Google AI",
			ProviderMockName:          "Offline Practice",
			ProviderMockTag:           "No Key Needed",
			ProviderOfflineNote:       "Offline Practice runs locally with zero network and zero API keys.",
			RegionCNLabel:             "China",
			RegionIntlLabel:           "Global",
			SettingsProviderSec:       "Models & Keys",
			SettingsProvider:          "Provider",
			SettingsQwenRegion:        "Region",
			SettingsWorkspaceID:       "Workspace ID",
			SettingsWorkspaceOptional: "Optional",
			SettingsAPIKey:            "API Key",
			SettingsKeySaved:          "Saved",
			SettingsKeyNotSet:         "Not Set",
			SettingsKeyEmpty:          "Enter an API key first.",
			SettingsSaveKey:           "Save",
			SettingsClearKey:          "Clear",
			SettingsKeyNotice:         "Stored securely in OS Keychain.",
			SettingsDisplaysSec:       "Authorized Displays",
			SettingsNoDisplays:        "No displays detected yet",
			SettingsNoDisplayWarn:     "Saved — select a display in Screen & Permissions before live tutoring.",
			SettingsSystemSettingsBtn: "Settings",
			DisplayPrimaryLabel:       "Primary Display",
			DisplayExternalLabel:      "External Display",
			SettingsAudioSec:          "Voice",
			SettingsMicEnable:         "Enable Microphone",
			SettingsHandsFree:         "Hands-Free Voice",
			SettingsHandsFreeBadge:    "M2.5",
			SettingsOutputRoute:       "Audio Output",
			RouteAutoLabel:            "Auto",
			RouteHeadphonesLabel:      "Headphones",
			RouteSpeakerLabel:         "Speaker",
			SettingsToggleMaxSec:      "Max Voice Clip (sec)",
			SettingsPrivacySec:        "Privacy & Budget",
			SettingsProtectTerm:       "Protect Terminal Windows",
			SettingsHardFloor:         "Password managers, lock screens & secure inputs are always protected.",
			SettingsBudgetSec:         "Session Guardrails",
			SettingsBudgetMin:         "Max Min",
			SettingsBudgetSoft:        "Warn ($)",
			SettingsBudgetHard:        "Limit ($)",
			SettingsReduceMotion:      "Reduce Motion",
			SettingsSaveBtn:           "Save Changes",
			SettingsSavedOK:           "Changes saved",
			SettingsInvalidNum:        "Enter valid numbers for voice clip and budget limits.",
			SettingsCloseBtn:          "Close",
			SettingsReplayCardTitle:   "Task Replay",
			SettingsOpenReplayBtn:     "Open Replay",

			OnbTitle:               "Welcome to Dive Makeup",
			OnbWelcomeHeading:      "Real-Time Visual Screen Tutor",
			OnbWelcomeBody:         "Observes only the display you authorize and guides with crisp visual overlays.",
			OnbValueReadOnly:       "Read-Only Overlays",
			OnbValueOffline:        "Offline Sandboxes",
			OnbValueInstantStop:    "Instant Stop",
			OnbStartBtn:            "Get Started",
			OnbBackBtn:             "Back",
			OnbPermHeading:         "Enable Screen Recording",
			OnbPermBody:            "Used only to observe your authorized screen — never controls mouse or keyboard.",
			OnbScreenStatus:        "Screen Recording",
			OnbMicStatus:           "Microphone",
			OnbOpenScreenBtn:       "Open Settings",
			OnbOpenMicBtn:          "Authorize",
			OnbRecheckBtn:          "Recheck",
			OnbRestartBtn:          "Restart to Apply",
			OnbSkipOfflineBtn:      "Try Offline First",
			OnbNextBtn:             "Continue",
			OnbRecheckGranted:      "Screen Recording is granted — click Continue.",
			OnbRecheckNeedsRestart: "Enabled in macOS Settings? Click Restart to Apply.",
			OnbRecheckStillDenied:  "Still not granted — enable Dive Makeup in System Settings.",
			OnbMicRequestedHint:    "Microphone prompt sent — allow access or enable in System Settings.",
			OnbScreenRequestedHint: "Opened Screen Recording settings — toggle Dive Makeup, then restart.",
			OnbProviderHeading:     "Connect Your AI Model",
			OnbProviderBody:        "Add your Qwen or Gemini API key in Control Center, or practice offline right away.",
			OnbProviderReadyHint:   "Model and API key are ready.",
			OnbConfigureBYOKBtn:    "Open Models & Keys",
			OnbSkipProviderBtn:     "Practice Offline",
			OnbPracticeHeading:     "Try an Offline Sandbox",
			OnbPracticeBody:        "Test live screen annotations risk-free with built-in interactive scenes.",
			OnbRunSandboxBtn:       "Try Now",
			OnbSandboxPassed:       "Completed",
			OnbSandboxPending:      "Ready",
			OnbSandboxWindowTitle:  "Dive Makeup · Practice Sandbox",
			OnbSandboxTargetLegend: "Live vector annotations drawn directly over the practice workspace.",
			OnbFinishHeading:       "You're Ready",
			OnbFinishBody:          "Use the floating LiveBar or global shortcuts anytime.",
			OnbResetGuideBtn:       "Restart Guide",
			OnbFinishBtn:           "Start Using Dive Makeup",

			ReplayTitle:         "Task Replay",
			ReplayPrev:          "Prev",
			ReplayNext:          "Next",
			ReplayReset:         "Reset",
			ReplayClose:         "Close",
			ReplayNoSteps:       "No steps recorded yet",
			ReplayExclusionWarn: "Capture exclusion unverified — screen sharing paused",
			ReplayHiddenTitle:   "Replay (Hidden)",
			ReplayHiddenDetail:  "Replay hidden while capture exclusion is unverified",
			ReplayOfflineTitle:  "Offline Sandbox Replay",
			ReplayBrokerUnavail: "Replay Unavailable",
			ReplayLoadFailed:    "Failed to Load Steps",
			ReplayVerified:      "verified",
			ReplayUnverified:    "unverified",

			TrayTooltip:        "Dive Makeup",
			TrayShowLiveBar:    "Show LiveBar",
			TrayHideLiveBar:    "Hide LiveBar",
			TrayStartLive:      "Start Live Tutor",
			TrayTogglePTT:      "Toggle Voice Input",
			TrayInterrupt:      "Pause Reply",
			TrayStopSession:    "Stop Session",
			TrayOpenSettings:   "Control Center…",
			TrayOpenOnboarding: "Setup Guide…",
			TrayOpenReplay:     "Task Replay…",
			TrayQuit:           "Quit Dive Makeup",
		}
	}
	return Copy{
		AppTitle:           "Dive Makeup",
		ModeTutor:          "教学模式",
		ModeExec:           "受控执行",
		ModePaused:         "已暂停",
		ModeStopped:        "已停止",
		ModeSafetyStop:     "安全已暂停",
		PTTIdle:            "按住说话",
		PTTListening:       "聆听中",
		ScopeActiveDisp:    "当前屏幕",
		ScopeSingleWinSoon: "单窗",
		OpenInput:          "提问",
		StartLive:          "开始教学",
		Interrupt:          "打断回答",
		Stop:               "停止",
		MoreMenu:           "更多",
		OpenSettings:       "设置",
		OpenOnboarding:     "引导",
		OpenReplay:         "回放",
		HideLiveBar:        "隐藏",
		SwitchToExec:       "开启受控执行…",
		SwitchToTutor:      "切回只读教学",
		ExecStarting:       "启动中…",
		ExecConsentPrompt:  "将启用受控执行（每步操作均需独立审批确认），确定开启？",
		ExecConsentConfirm: "确认开启",
		ExecConsentCancel:  "取消",
		SwitchLang:         "EN",
		MenuControlCenter:  "控制中心与设置",
		MenuPermissions:    "屏幕与权限",
		MenuSandboxes:      "练习沙盒",
		MenuReplay:         "任务回放",
		MenuHide:           "隐藏悬浮条",
		MenuSwitchLang:     "Switch to English",
		InputTitle:         "向 Dive Makeup 提问",
		InputHint:          "输入你想让 AI 指引的操作…",
		Submit:             "发送",
		Cancel:             "关闭",
		OverlayMarker:      "M0-SELF-POLLUTION-MARKER",
		TranscriptPrefix:   "AI",

		PermGranted:       "已授权",
		PermNeedsRestart:  "需重启生效",
		PermDenied:        "未授权",
		PermNotDetermined: "未授权",
		PermNotRequired:   "已就绪",
		PermUnknown:       "未检测",

		ExecErrInputMonitoring: "请在「系统设置 → 隐私与安全性 → 输入监控」开启 Dive Makeup 后重试。",
		ExecErrAccessibility:   "请在「系统设置 → 隐私与安全性 → 辅助功能」开启 Dive Makeup 后重试。",
		ExecErrOSPermissions:   "请先授予系统「输入监控」与「辅助功能」权限后重试。",
		ExecErrStoreLocked:     "另一个 Dive Makeup 实例正在使用本地任务库。",
		ExecErrUnsafeDBPath:    "数据目录包含不安全的符号链接，已拒绝启动。",
		ExecErrTicketMissing:   "启动失败：缺少后台只读票据。",
		ExecErrAuth:            "启动失败：后台双向身份校验未通过。",
		ExecErrClosed:          "后台执行连接已断开，已切回教学模式。",
		ExecErrCleanup:         "停止清理未确认，请检查后台状态。",
		ExecErrEmergencyStop:   "紧急停止未收到确认，请检查后台进程。",
		ExecErrGeneric:         "受控执行暂不可用，请检查系统权限。",

		SettingsTitle:             "Dive Makeup 控制中心",
		NavGeneral:                "通用",
		NavModels:                 "模型与密钥",
		NavScreenPerms:            "屏幕与权限",
		NavVoice:                  "语音",
		NavPrivacyBudget:          "隐私与预算",
		NavPracticeReplay:         "练习与回放",
		SettingsLangLabel:         "界面语言",
		SettingsAppearanceLabel:   "外观主题",
		ThemeLightLabel:           "浅色",
		ThemeDarkLabel:            "深色",
		ThemeSystemLabel:          "跟随系统",
		SettingsShortcutsSec:      "全局快捷键",
		ShortcutVoiceLabel:        "切换语音输入",
		ShortcutStopLabel:         "紧急停止",
		ProviderQwenName:          "通义千问",
		ProviderQwenTag:           "实时多模态",
		ProviderGeminiName:        "Gemini Live",
		ProviderGeminiTag:         "Google AI",
		ProviderMockName:          "离线练习",
		ProviderMockTag:           "无需密钥",
		ProviderOfflineNote:       "离线练习完全在本地运行，无需联网与密钥。",
		RegionCNLabel:             "中国内地",
		RegionIntlLabel:           "国际 / 新加坡",
		SettingsProviderSec:       "模型与密钥",
		SettingsProvider:          "模型提供方",
		SettingsQwenRegion:        "服务区域",
		SettingsWorkspaceID:       "工作区 ID",
		SettingsWorkspaceOptional: "选填",
		SettingsAPIKey:            "API 密钥",
		SettingsKeySaved:          "已安全保存",
		SettingsKeyNotSet:         "未配置",
		SettingsKeyEmpty:          "请先输入 API 密钥。",
		SettingsSaveKey:           "保存",
		SettingsClearKey:          "清除",
		SettingsKeyNotice:         "密钥安全存入系统凭据库。",
		SettingsDisplaysSec:       "选择允许 AI 观察的屏幕",
		SettingsNoDisplays:        "暂未检测到显示器",
		SettingsNoDisplayWarn:     "已保存 · 请在「屏幕与权限」勾选至少一块屏幕。",
		SettingsSystemSettingsBtn: "系统设置",
		DisplayPrimaryLabel:       "主显示器",
		DisplayExternalLabel:      "外接显示器",
		SettingsAudioSec:          "语音设置",
		SettingsMicEnable:         "启用麦克风",
		SettingsHandsFree:         "免提连续对话",
		SettingsHandsFreeBadge:    "M2.5",
		SettingsOutputRoute:       "音频输出设备",
		RouteAutoLabel:            "自动",
		RouteHeadphonesLabel:      "耳机",
		RouteSpeakerLabel:         "扬声器",
		SettingsToggleMaxSec:      "单次语音上限（秒）",
		SettingsPrivacySec:        "隐私与预算",
		SettingsProtectTerm:       "自动保护终端窗口",
		SettingsHardFloor:         "密码管理器、系统锁屏与安全输入已始终受保护。",
		SettingsBudgetSec:         "费用与时长护栏",
		SettingsBudgetMin:         "最长（分钟）",
		SettingsBudgetSoft:        "提醒 ($)",
		SettingsBudgetHard:        "上限 ($)",
		SettingsReduceMotion:      "减少动态效果",
		SettingsSaveBtn:           "保存更改",
		SettingsSavedOK:           "更改已保存",
		SettingsInvalidNum:        "请检查语音时长或费用护栏数字格式。",
		SettingsCloseBtn:          "关闭",
		SettingsReplayCardTitle:   "任务回放",
		SettingsOpenReplayBtn:     "打开回放",

		OnbTitle:               "欢迎使用 Dive Makeup",
		OnbWelcomeHeading:      "实时视觉屏幕引导助手",
		OnbWelcomeBody:         "仅观察你授权的画面并用屏幕标注指引，绝不擅自操作鼠标键盘。",
		OnbValueReadOnly:       "只读屏幕标注",
		OnbValueOffline:        "离线零风险沙盒",
		OnbValueInstantStop:    "随时一键停止",
		OnbStartBtn:            "开始使用",
		OnbBackBtn:             "上一步",
		OnbPermHeading:         "开启屏幕录制权限",
		OnbPermBody:            "仅用于观察你授权的画面，绝不操作鼠标键盘。",
		OnbScreenStatus:        "屏幕录制",
		OnbMicStatus:           "麦克风",
		OnbOpenScreenBtn:       "前往设置",
		OnbOpenMicBtn:          "前往授权",
		OnbRecheckBtn:          "重新检查",
		OnbRestartBtn:          "重启以生效",
		OnbSkipOfflineBtn:      "先试离线沙盒",
		OnbNextBtn:             "继续",
		OnbRecheckGranted:      "屏幕录制已授权，点击「继续」即可下一步。",
		OnbRecheckNeedsRestart: "已在 macOS 开启开关？请点击「重启以生效」。",
		OnbRecheckStillDenied:  "暂未检测到授权，请在系统设置开启后重试。",
		OnbMicRequestedHint:    "已发起麦克风授权请求，请在系统弹窗中允许。",
		OnbScreenRequestedHint: "已打开录屏设置，勾选 Dive Makeup 后点击「重启以生效」。",
		OnbProviderHeading:     "连接你的实时模型",
		OnbProviderBody:        "在控制中心填入通义千问或 Gemini 密钥，或先体验离线沙盒。",
		OnbProviderReadyHint:   "模型与密钥已就绪。",
		OnbConfigureBYOKBtn:    "前往配置密钥",
		OnbSkipProviderBtn:     "先试离线练习",
		OnbPracticeHeading:     "体验内置练习沙盒",
		OnbPracticeBody:        "无需联网与密钥，直接感受实时屏幕矢量标注效果。",
		OnbRunSandboxBtn:       "立即体验",
		OnbSandboxPassed:       "已完成",
		OnbSandboxPending:      "待体验",
		OnbSandboxWindowTitle:  "Dive Makeup · 练习沙盒",
		OnbSandboxTargetLegend: "实时矢量标注直接绘制在练习画布上方。",
		OnbFinishHeading:       "准备就绪",
		OnbFinishBody:          "随时通过悬浮灵动条或全局快捷键唤醒引导。",
		OnbResetGuideBtn:       "重新引导",
		OnbFinishBtn:           "开始使用 Dive Makeup",

		ReplayTitle:         "任务回放",
		ReplayPrev:          "上一步",
		ReplayNext:          "下一步",
		ReplayReset:         "重置",
		ReplayClose:         "关闭",
		ReplayNoSteps:       "暂无回放步骤",
		ReplayExclusionWarn: "采集排除未验证，已暂停屏幕共享",
		ReplayHiddenTitle:   "任务回放（已隐藏）",
		ReplayHiddenDetail:  "采集排除未验证且共享暂停未确认，已隐藏回放内容",
		ReplayOfflineTitle:  "离线沙盒回放",
		ReplayBrokerUnavail: "回放暂不可用",
		ReplayLoadFailed:    "加载步骤失败",
		ReplayVerified:      "已验证",
		ReplayUnverified:    "未验证",

		TrayTooltip:        "Dive Makeup",
		TrayShowLiveBar:    "显示悬浮条",
		TrayHideLiveBar:    "隐藏悬浮条",
		TrayStartLive:      "开始实时教学",
		TrayTogglePTT:      "切换语音输入",
		TrayInterrupt:      "打断当前回答",
		TrayStopSession:    "结束会话",
		TrayOpenSettings:   "控制中心…",
		TrayOpenOnboarding: "使用引导…",
		TrayOpenReplay:     "任务回放…",
		TrayQuit:           "退出 Dive Makeup",
	}
}
