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

// Copy holds localized strings for bilingual (ZH/EN) M0/M1 native surfaces.
// Issue titles, summaries, and action labels live exclusively in internal/control/issues.go
// as the single i18n source of truth (Pi P2-3).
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
	OpenSettings       string
	OpenOnboarding     string
	OpenReplay         string
	SwitchToExec       string
	SwitchToTutor      string
	ExecConsentPrompt  string
	ExecConsentConfirm string
	ExecConsentCancel  string
	SwitchLang         string
	InputTitle         string
	InputHint          string
	Submit             string
	Cancel             string
	OverlayMarker      string

	// Settings window
	SettingsTitle        string
	SettingsProviderSec  string
	SettingsProvider     string
	SettingsQwenRegion   string
	SettingsWorkspaceID  string
	SettingsAPIKey       string
	SettingsKeySaved     string
	SettingsKeyNotSet    string
	SettingsSaveKey      string
	SettingsClearKey     string
	SettingsKeyNotice    string
	SettingsDisplaysSec  string
	SettingsNoDisplays   string
	SettingsAudioSec     string
	SettingsMicEnable    string
	SettingsHandsFree    string
	SettingsOutputRoute  string
	SettingsToggleMaxSec string
	SettingsPrivacySec   string
	SettingsProtectTerm  string
	SettingsHardFloor    string
	SettingsBudgetSec    string
	SettingsReduceMotion string
	SettingsSaveBtn      string
	SettingsCloseBtn     string

	// Onboarding window
	OnbTitle            string
	OnbWelcomeHeading   string
	OnbWelcomeBody      string
	OnbStartBtn         string
	OnbPermHeading      string
	OnbPermBody         string
	OnbScreenStatus     string
	OnbMicStatus        string
	OnbOpenScreenBtn    string
	OnbOpenMicBtn       string
	OnbRecheckBtn       string
	OnbRestartBtn       string
	OnbSkipOfflineBtn   string
	OnbNextBtn          string
	OnbProviderHeading  string
	OnbProviderBody     string
	OnbConfigureBYOKBtn string
	OnbSkipProviderBtn  string
	OnbPracticeHeading  string
	OnbPracticeBody     string
	OnbRunSandboxBtn    string
	OnbSandboxPassed    string
	OnbSandboxPending   string
	OnbFinishHeading    string
	OnbFinishBody       string
	OnbFinishBtn        string

	// Tray menu
	TrayTooltip        string
	TrayShowLiveBar    string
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
			AppTitle:           "Dive Makeup · Tutor",
			ModeTutor:          "Tutor (Read-Only)",
			ModeExec:           "Controlled Exec",
			ModePaused:         "Paused",
			ModeStopped:        "Stopped",
			ModeSafetyStop:     "Safety Paused",
			PTTIdle:            "Hold to Talk",
			PTTListening:       "Listening…",
			ScopeActiveDisp:    "Pinned Display",
			ScopeSingleWinSoon: "Window (Soon)",
			OpenInput:          "Type",
			StartLive:          "Start Live",
			Interrupt:          "Pause",
			Stop:               "Stop",
			OpenSettings:       "Settings",
			OpenOnboarding:     "Guide",
			OpenReplay:         "Replay",
			SwitchToExec:       "Enable Exec…",
			SwitchToTutor:      "Back to Tutor",
			ExecConsentPrompt:  "Start controlled execution (requires approval dialog & takeover guard)?",
			ExecConsentConfirm: "Confirm Exec",
			ExecConsentCancel:  "Cancel",
			SwitchLang:         "中文",
			InputTitle:         "Ask Dive Makeup",
			InputHint:          "Ask a question or request screen guidance…",
			Submit:             "Send",
			Cancel:             "Close",
			OverlayMarker:      "M0-SELF-POLLUTION-MARKER",

			SettingsTitle:        "Dive Makeup Settings",
			SettingsProviderSec:  "Realtime Model Provider (BYOK)",
			SettingsProvider:     "Active Provider",
			SettingsQwenRegion:   "Qwen Region",
			SettingsWorkspaceID:  "Qwen3.8 Workspace ID (DNS label)",
			SettingsAPIKey:       "API Key (write-only -> OS Keychain)",
			SettingsKeySaved:     "Saved in OS Credential Store",
			SettingsKeyNotSet:    "Not configured",
			SettingsSaveKey:      "Save Key",
			SettingsClearKey:     "Clear Key",
			SettingsKeyNotice:    "Keys are never stored in config.json. Input clears immediately on save.",
			SettingsDisplaysSec:  "Authorized Displays (Explicit Opt-In)",
			SettingsNoDisplays:   "No displays reported yet",
			SettingsAudioSec:     "Audio & Optional Hands-Free",
			SettingsMicEnable:    "Enable Microphone (Optional)",
			SettingsHandsFree:    "Enable Hands-Free VAD + EchoGate (Opt-In)",
			SettingsOutputRoute:  "Audio Output Route (Conservative default)",
			SettingsToggleMaxSec: "Global Toggle-PTT Max Seconds (5-120)",
			SettingsPrivacySec:   "Privacy Floors",
			SettingsProtectTerm:  "Protect Terminal Windows",
			SettingsHardFloor:    "Password managers, OS auth/lock, SecureInput & self-pollution checks cannot be disabled.",
			SettingsBudgetSec:    "BYOK Session Budget Guardrails",
			SettingsReduceMotion: "Reduce Motion",
			SettingsSaveBtn:      "Save Settings",
			SettingsCloseBtn:     "Close",

			OnbTitle:            "Welcome to Dive Makeup",
			OnbWelcomeHeading:   "Read-Only Real-Time Screen Tutor",
			OnbWelcomeBody:      "Dive Makeup M1 observes only the display(s) you authorize and draws visual guidance overlays. It NEVER clicks, types, or requests Accessibility / Input Monitoring permissions.",
			OnbStartBtn:         "Get Started",
			OnbPermHeading:      "Step 1 · Minimal Permissions",
			OnbPermBody:         "Screen Recording is needed for live desktop observation; Microphone is optional (text mode always works). Accessibility is never requested in M1.",
			OnbScreenStatus:     "Screen Recording",
			OnbMicStatus:        "Microphone (Optional)",
			OnbOpenScreenBtn:    "Open Screen Recording Settings",
			OnbOpenMicBtn:       "Open Microphone Settings",
			OnbRecheckBtn:       "Recheck Permissions",
			OnbRestartBtn:       "Restart to Apply",
			OnbSkipOfflineBtn:   "Skip -> Offline Sandboxes",
			OnbNextBtn:          "Continue",
			OnbProviderHeading:  "Step 2 · Model Setup (BYOK or Offline)",
			OnbProviderBody:     "Connect your own Qwen3.8 or Gemini Live API key via the OS credential store, or skip straight to zero-network offline practice sandboxes.",
			OnbConfigureBYOKBtn: "Open Settings (BYOK)",
			OnbSkipProviderBtn:  "Skip & Practice Offline",
			OnbPracticeHeading:  "Step 3 · Zero-Risk Offline Practice",
			OnbPracticeBody:     "Try Dive Makeup's 3 built-in Clean-Room sandboxes with deterministic annotation verification — zero API keys, zero network, zero OS risk.",
			OnbRunSandboxBtn:    "Run Sandbox",
			OnbSandboxPassed:    "Passed",
			OnbSandboxPending:   "Not run yet",
			OnbFinishHeading:    "You're Ready!",
			OnbFinishBody:       "Use Hold-to-Talk, Quick Type, or Global Hotkeys anytime. Press End or Emergency Stop to halt audio and clear overlays immediately.",
			OnbFinishBtn:        "Start Using Dive Makeup",

			TrayTooltip:        "Dive Makeup · Read-Only Tutor",
			TrayShowLiveBar:    "Show LiveBar",
			TrayStartLive:      "Start Desktop Tutor",
			TrayTogglePTT:      "Toggle Voice Input",
			TrayInterrupt:      "Interrupt Reply",
			TrayStopSession:    "End Session",
			TrayOpenSettings:   "Settings…",
			TrayOpenOnboarding: "Onboarding & Sandboxes…",
			TrayOpenReplay:     "Task Replay…",
			TrayQuit:           "Quit Dive Makeup",
		}
	}
	return Copy{
		AppTitle:           "Dive Makeup · 实时引导",
		ModeTutor:          "教学模式（只读）",
		ModeExec:           "受控执行模式",
		ModePaused:         "已暂停回答",
		ModeStopped:        "会话已结束",
		ModeSafetyStop:     "安全已暂停",
		PTTIdle:            "按住说话",
		PTTListening:       "聆听中…",
		ScopeActiveDisp:    "锁定屏幕",
		ScopeSingleWinSoon: "单窗(敬请期待)",
		OpenInput:          "输入",
		StartLive:          "开始教学",
		Interrupt:          "打断",
		Stop:               "停止",
		OpenSettings:       "设置",
		OpenOnboarding:     "引导",
		OpenReplay:         "回放",
		SwitchToExec:       "开启执行…",
		SwitchToTutor:      "切回只读",
		ExecConsentPrompt:  "将启动受控执行（需独立审批弹窗与接管监控），确认开启？",
		ExecConsentConfirm: "确认开启",
		ExecConsentCancel:  "取消",
		SwitchLang:         "EN",
		InputTitle:         "向 Dive Makeup 提问",
		InputHint:          "输入你的问题或需要屏幕画圈指引的操作…",
		Submit:             "发送",
		Cancel:             "关闭",
		OverlayMarker:      "M0-SELF-POLLUTION-MARKER",

		SettingsTitle:        "Dive Makeup 设置",
		SettingsProviderSec:  "实时模型提供方（BYOK）",
		SettingsProvider:     "当前提供方",
		SettingsQwenRegion:   "Qwen 区域",
		SettingsWorkspaceID:  "Qwen3.8 Workspace ID（单段 DNS 标签）",
		SettingsAPIKey:       "API Key（只写 -> 系统凭据库）",
		SettingsKeySaved:     "已安全存入系统凭据库",
		SettingsKeyNotSet:    "未配置",
		SettingsSaveKey:      "保存密钥",
		SettingsClearKey:     "清除密钥",
		SettingsKeyNotice:    "密钥绝不写入 config.json，点击保存后输入框立即清空。",
		SettingsDisplaysSec:  "共享显示器（显式勾选授权）",
		SettingsNoDisplays:   "暂未检测到显示器",
		SettingsAudioSec:     "音频与可选免提模式",
		SettingsMicEnable:    "启用麦克风（可选）",
		SettingsHandsFree:    "启用免提 VAD + EchoGate（显式开启）",
		SettingsOutputRoute:  "音频输出路由（默认保守外放防回声）",
		SettingsToggleMaxSec: "全局切换录音最长秒数（5-120）",
		SettingsPrivacySec:   "隐私安全下限",
		SettingsProtectTerm:  "保护终端窗口（默认开启）",
		SettingsHardFloor:    "密码管理器、系统认证/锁屏、安全输入与自污染阻断为不可关闭的安全下限。",
		SettingsBudgetSec:    "BYOK 费用与时长护栏",
		SettingsReduceMotion: "减少动态效果（Reduce Motion）",
		SettingsSaveBtn:      "保存设置",
		SettingsCloseBtn:     "关闭",

		OnbTitle:            "欢迎使用 Dive Makeup",
		OnbWelcomeHeading:   "只读实时屏幕教学伙伴",
		OnbWelcomeBody:      "Dive Makeup M1 仅观察您显式授权的屏幕并通过透明悬浮层画圈指引，绝不执行鼠标点击或键盘输入，也不申请辅助功能 / 输入监控权限。",
		OnbStartBtn:         "开始设置",
		OnbPermHeading:      "第 1 步 · 最小权限授权",
		OnbPermBody:         "仅需“屏幕录制”用于实时画面观察；“麦克风”为可选（不授权也能随时文字提问）。M1 严禁申请辅助功能权限。",
		OnbScreenStatus:     "屏幕录制权限",
		OnbMicStatus:        "麦克风权限（可选）",
		OnbOpenScreenBtn:    "打开屏幕录制设置",
		OnbOpenMicBtn:       "打开麦克风设置",
		OnbRecheckBtn:       "重新检查权限",
		OnbRestartBtn:       "重启以生效",
		OnbSkipOfflineBtn:   "跳过 -> 离线沙盒体验",
		OnbNextBtn:          "下一步",
		OnbProviderHeading:  "第 2 步 · 模型配置（BYOK 或离线）",
		OnbProviderBody:     "可配置您自己的 Qwen3.8 或 Gemini Live API Key（写入系统凭据库），或直接跳过先体验零网络离线练习沙盒。",
		OnbConfigureBYOKBtn: "打开设置（BYOK）",
		OnbSkipProviderBtn:  "跳过并离线练习",
		OnbPracticeHeading:  "第 3 步 · 零风险离线练习",
		OnbPracticeBody:     "体验 Dive Makeup 内置的 3 个原创零风险沙盒，采用确定性几何评分器校验标注，无需密钥、无需网络。",
		OnbRunSandboxBtn:    "运行沙盒",
		OnbSandboxPassed:    "已通过",
		OnbSandboxPending:   "未完成",
		OnbFinishHeading:    "准备就绪！",
		OnbFinishBody:       "随时通过按住说话、快捷输入或全局热键提问；点击“打断”可暂停当前回答，点击“结束”立即清空标注并结束会话。",
		OnbFinishBtn:        "开始使用 Dive Makeup",

		TrayTooltip:        "Dive Makeup · 只读实时教学",
		TrayShowLiveBar:    "显示悬浮控制栏",
		TrayStartLive:      "开始桌面教学",
		TrayTogglePTT:      "切换语音录音",
		TrayInterrupt:      "打断当前回答",
		TrayStopSession:    "结束当前会话",
		TrayOpenSettings:   "打开设置…",
		TrayOpenOnboarding: "引导与离线沙盒…",
		TrayOpenReplay:     "任务回放…",
		TrayQuit:           "退出 Dive Makeup",
	}
}
