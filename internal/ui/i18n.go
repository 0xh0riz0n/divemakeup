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
	HideLiveBar        string
	SwitchToExec       string
	SwitchToTutor      string
	ExecStarting       string
	ExecConsentPrompt  string
	ExecConsentConfirm string
	ExecConsentCancel  string
	SwitchLang         string
	InputTitle         string
	InputHint          string
	Submit             string
	Cancel             string
	OverlayMarker      string
	TranscriptPrefix   string

	// Localized permission statuses
	PermGranted       string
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

	// Settings window
	SettingsTitle         string
	SettingsProviderSec   string
	SettingsProvider      string
	SettingsQwenRegion    string
	SettingsWorkspaceID   string
	SettingsAPIKey        string
	SettingsKeySaved      string
	SettingsKeyNotSet     string
	SettingsKeyEmpty      string
	SettingsSaveKey       string
	SettingsClearKey      string
	SettingsKeyNotice     string
	SettingsDisplaysSec   string
	SettingsNoDisplays    string
	SettingsNoDisplayWarn string
	SettingsAudioSec      string
	SettingsMicEnable     string
	SettingsHandsFree     string
	SettingsOutputRoute   string
	SettingsToggleMaxSec  string
	SettingsPrivacySec    string
	SettingsProtectTerm   string
	SettingsHardFloor     string
	SettingsBudgetSec     string
	SettingsBudgetMin     string
	SettingsBudgetSoft    string
	SettingsBudgetHard    string
	SettingsReduceMotion  string
	SettingsSaveBtn       string
	SettingsSavedOK       string
	SettingsInvalidNum    string
	SettingsCloseBtn      string

	// Onboarding window
	OnbTitle               string
	OnbWelcomeHeading      string
	OnbWelcomeBody         string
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
			HideLiveBar:        "Hide",
			SwitchToExec:       "Enable Exec…",
			SwitchToTutor:      "Back to Tutor",
			ExecStarting:       "Starting…",
			ExecConsentPrompt:  "Start controlled execution (requires approval dialog & takeover guard)?",
			ExecConsentConfirm: "Confirm Exec",
			ExecConsentCancel:  "Cancel",
			SwitchLang:         "中文",
			InputTitle:         "Ask Dive Makeup",
			InputHint:          "Ask a question or request screen guidance… (Esc to close)",
			Submit:             "Send",
			Cancel:             "Close",
			OverlayMarker:      "M0-SELF-POLLUTION-MARKER",
			TranscriptPrefix:   "AI",

			PermGranted:       "Granted",
			PermDenied:        "Not Granted",
			PermNotDetermined: "Not Requested Yet",
			PermNotRequired:   "Not Required on OS",
			PermUnknown:       "Unknown",

			ExecErrInputMonitoring: "Cannot enable Exec: grant macOS Input Monitoring in System Settings -> Privacy & Security, then retry.",
			ExecErrAccessibility:   "Cannot enable Exec: grant macOS Accessibility in System Settings -> Privacy & Security, then retry.",
			ExecErrOSPermissions:   "Cannot enable Exec: grant OS Input Monitoring & Accessibility permissions, then retry.",
			ExecErrStoreLocked:     "Cannot enable Exec: another Dive Makeup instance holds the local task database lock.",
			ExecErrUnsafeDBPath:    "Cannot enable Exec: state directory contains an unsafe symlink/reparse point.",
			ExecErrTicketMissing:   "Execution failed: broker read ticket missing.",
			ExecErrAuth:            "Execution failed: broker mutual authentication error.",
			ExecErrClosed:          "Broker connection closed — verify status.",
			ExecErrCleanup:         "Stop/cleanup unconfirmed — check broker process.",
			ExecErrEmergencyStop:   "Emergency stop unconfirmed — verify broker process stopped.",
			ExecErrGeneric:         "Controlled execution unavailable — check OS permissions and logs.",

			SettingsTitle:         "Dive Makeup Settings",
			SettingsProviderSec:   "Realtime Model Provider (BYOK)",
			SettingsProvider:      "Active Provider",
			SettingsQwenRegion:    "Qwen Region",
			SettingsWorkspaceID:   "Qwen3.8 Workspace ID (optional DNS label)",
			SettingsAPIKey:        "API Key (write-only -> OS Keychain)",
			SettingsKeySaved:      "Saved in OS Credential Store",
			SettingsKeyNotSet:     "Not configured",
			SettingsKeyEmpty:      "Enter an API key (and choose Qwen or Gemini) before saving.",
			SettingsSaveKey:       "Save Key",
			SettingsClearKey:      "Clear Key",
			SettingsKeyNotice:     "Keys are never stored in config.json. Input clears immediately on save.",
			SettingsDisplaysSec:   "Authorized Displays (Explicit Opt-In)",
			SettingsNoDisplays:    "No displays reported yet",
			SettingsNoDisplayWarn: "Saved — select at least 1 display above before starting live desktop tutoring.",
			SettingsAudioSec:      "Audio & Voice Input",
			SettingsMicEnable:     "Enable Microphone (Optional)",
			SettingsHandsFree:     "Hands-Free VAD + EchoGate (Coming in M2.5)",
			SettingsOutputRoute:   "Audio Output Route",
			SettingsToggleMaxSec:  "Toggle-PTT Max (5-120s)",
			SettingsPrivacySec:    "Privacy Floors",
			SettingsProtectTerm:   "Protect Terminal Windows",
			SettingsHardFloor:     "Password managers, OS auth/lock, SecureInput & self-pollution checks cannot be disabled.",
			SettingsBudgetSec:     "BYOK Session Budget Guardrails",
			SettingsBudgetMin:     "Max Min",
			SettingsBudgetSoft:    "Soft $",
			SettingsBudgetHard:    "Hard $",
			SettingsReduceMotion:  "Reduce Motion",
			SettingsSaveBtn:       "Save Settings",
			SettingsSavedOK:       "Settings saved",
			SettingsInvalidNum:    "Please enter valid numbers for Toggle-PTT max seconds and budget limits.",
			SettingsCloseBtn:      "Close",

			OnbTitle:               "Welcome to Dive Makeup",
			OnbWelcomeHeading:      "Read-Only Real-Time Screen Tutor",
			OnbWelcomeBody:         "Dive Makeup M1 observes only the display(s) you authorize and draws visual guidance overlays. It NEVER clicks, types, or requests Accessibility / Input Monitoring permissions.",
			OnbStartBtn:            "Get Started",
			OnbBackBtn:             "Back",
			OnbPermHeading:         "Step 1 · Minimal Permissions",
			OnbPermBody:            "Screen Recording is needed for live desktop observation; Microphone is optional (text mode always works). Accessibility is never requested in M1.",
			OnbScreenStatus:        "Screen Recording",
			OnbMicStatus:           "Microphone (Optional)",
			OnbOpenScreenBtn:       "Request / Open Screen Settings",
			OnbOpenMicBtn:          "Request / Open Mic Settings",
			OnbRecheckBtn:          "Recheck Permissions",
			OnbRestartBtn:          "Restart to Apply",
			OnbSkipOfflineBtn:      "Skip -> Offline Sandboxes",
			OnbNextBtn:             "Continue",
			OnbRecheckGranted:      "Screen Recording is granted — click Continue to proceed.",
			OnbRecheckNeedsRestart: "Checked: if you enabled Screen Recording in macOS System Settings, macOS requires relaunching Dive Makeup to apply it — click Restart to Apply.",
			OnbRecheckStillDenied:  "Checked: Screen Recording is still not granted. Enable Dive Makeup in System Settings, then restart the app.",
			OnbMicRequestedHint:    "Triggered OS Microphone authorization — accept the system dialog or enable Dive Makeup in System Settings.",
			OnbScreenRequestedHint: "Opened Screen Recording settings — enable Dive Makeup, then click Restart to Apply.",
			OnbProviderHeading:     "Step 2 · Model Setup (BYOK or Offline)",
			OnbProviderBody:        "Connect your own Qwen3.8 or Gemini Live API key via the OS credential store, or skip straight to zero-network offline practice sandboxes.",
			OnbProviderReadyHint:   "Provider & API key configured — click Continue to practice or finish setup.",
			OnbConfigureBYOKBtn:    "Open Settings (BYOK)",
			OnbSkipProviderBtn:     "Skip & Practice Offline",
			OnbPracticeHeading:     "Step 3 · Zero-Risk Offline Practice",
			OnbPracticeBody:        "Try Dive Makeup's 3 built-in Clean-Room sandboxes in a visual preview window with live vector annotations — zero API keys, zero network, zero OS risk.",
			OnbRunSandboxBtn:       "Run Sandbox",
			OnbSandboxPassed:       "Passed",
			OnbSandboxPending:      "Not run yet",
			OnbSandboxWindowTitle:  "Dive Makeup · Offline Practice Sandbox",
			OnbSandboxTargetLegend: "Live vector annotations are drawn directly over the offline practice workspace.",
			OnbFinishHeading:       "You're Ready!",
			OnbFinishBody:          "Use Hold-to-Talk, Quick Type, or Global Hotkeys (Toggle Voice: CmdOrCtrl+Shift+Space · Emergency Stop: CmdOrCtrl+Alt+Shift+E).",
			OnbResetGuideBtn:       "Re-run Permissions & Sandboxes",
			OnbFinishBtn:           "Start Using Dive Makeup",

			ReplayTitle:         "Dive Makeup Replay",
			ReplayPrev:          "Prev",
			ReplayNext:          "Next",
			ReplayReset:         "Reset",
			ReplayClose:         "Close",
			ReplayNoSteps:       "No steps loaded",
			ReplayExclusionWarn: "Capture exclusion unverified — screen sharing paused",
			ReplayHiddenTitle:   "Dive Makeup Replay (Hidden)",
			ReplayHiddenDetail:  "Replay hidden: capture exclusion unverified and sharing suspension unconfirmed",
			ReplayOfflineTitle:  "Offline Sandboxes (Read-Only Replay)",
			ReplayBrokerUnavail: "Replay (Broker Unavailable)",
			ReplayLoadFailed:    "Replay (Failed to Load Steps)",
			ReplayVerified:      "verified",
			ReplayUnverified:    "unverified",

			TrayTooltip:        "Dive Makeup · Read-Only Tutor",
			TrayShowLiveBar:    "Show LiveBar",
			TrayHideLiveBar:    "Hide LiveBar",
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
		HideLiveBar:        "隐藏",
		SwitchToExec:       "开启执行…",
		SwitchToTutor:      "切回只读",
		ExecStarting:       "启动中…",
		ExecConsentPrompt:  "将启动受控执行（需独立审批弹窗与接管监控），确认开启？",
		ExecConsentConfirm: "确认开启",
		ExecConsentCancel:  "取消",
		SwitchLang:         "EN",
		InputTitle:         "向 Dive Makeup 提问",
		InputHint:          "输入你的问题或需要屏幕画圈指引的操作…（Esc 关闭）",
		Submit:             "发送",
		Cancel:             "关闭",
		OverlayMarker:      "M0-SELF-POLLUTION-MARKER",
		TranscriptPrefix:   "AI",

		PermGranted:       "已授权",
		PermDenied:        "未授权",
		PermNotDetermined: "尚未请求",
		PermNotRequired:   "当前系统无需授权",
		PermUnknown:       "未知状态",

		ExecErrInputMonitoring: "无法开启执行：请在 macOS「系统设置 → 隐私与安全性 → 输入监控」开启 Dive Makeup 后重试。",
		ExecErrAccessibility:   "无法开启执行：请在 macOS「系统设置 → 隐私与安全性 → 辅助功能」开启 Dive Makeup 后重试。",
		ExecErrOSPermissions:   "无法开启执行：请确认系统已授予「输入监控」与「辅助功能」权限后重试。",
		ExecErrStoreLocked:     "无法开启执行：检测到另一个 Dive Makeup 实例正在占用本地任务数据库。",
		ExecErrUnsafeDBPath:    "无法开启执行：数据目录包含不安全的符号链接或重定向点，已安全拒绝。",
		ExecErrTicketMissing:   "启动执行失败：缺少 Broker 只读票据。",
		ExecErrAuth:            "启动执行失败：Broker 双向身份认证未通过。",
		ExecErrClosed:          "Broker 连接已断开，已切回只读教学模式。",
		ExecErrCleanup:         "停止清理未确认，请检查后台 Broker 进程状态。",
		ExecErrEmergencyStop:   "紧急停止未收到确认，请检查后台执行进程是否已退出。",
		ExecErrGeneric:         "受控执行暂不可用，请检查系统权限或运行日志。",

		SettingsTitle:         "Dive Makeup 设置",
		SettingsProviderSec:   "实时模型提供方（BYOK）",
		SettingsProvider:      "当前提供方",
		SettingsQwenRegion:    "Qwen 区域",
		SettingsWorkspaceID:   "Qwen3.8 Workspace ID（选填，单段 DNS 标签）",
		SettingsAPIKey:        "API Key（只写 -> 系统凭据库）",
		SettingsKeySaved:      "已安全存入系统凭据库",
		SettingsKeyNotSet:     "未配置",
		SettingsKeyEmpty:      "请先选择 Qwen 或 Gemini 并输入 API Key 后再点击保存。",
		SettingsSaveKey:       "保存密钥",
		SettingsClearKey:      "清除密钥",
		SettingsKeyNotice:     "密钥绝不写入 config.json，点击保存后输入框立即清空。",
		SettingsDisplaysSec:   "共享显示器（显式勾选授权）",
		SettingsNoDisplays:    "暂未检测到显示器",
		SettingsNoDisplayWarn: "配置已保存（提示：请在上方至少勾选 1 个显示器后再点「开始教学」）。",
		SettingsAudioSec:      "音频与语音输入",
		SettingsMicEnable:     "启用麦克风（可选）",
		SettingsHandsFree:     "免提 VAD + EchoGate（M2.5 开发中，敬请期待）",
		SettingsOutputRoute:   "音频输出路由",
		SettingsToggleMaxSec:  "切换录音上限（5-120秒）",
		SettingsPrivacySec:    "隐私安全下限",
		SettingsProtectTerm:   "保护终端窗口（默认开启）",
		SettingsHardFloor:     "密码管理器、系统认证/锁屏、安全输入与自污染阻断为不可关闭的安全下限。",
		SettingsBudgetSec:     "BYOK 费用与时长护栏",
		SettingsBudgetMin:     "最长分钟",
		SettingsBudgetSoft:    "提醒 $",
		SettingsBudgetHard:    "上限 $",
		SettingsReduceMotion:  "减少动态效果（Reduce Motion）",
		SettingsSaveBtn:       "保存设置",
		SettingsSavedOK:       "设置已保存",
		SettingsInvalidNum:    "请输入有效的数字（切换录音秒数、时长与预算上限）。",
		SettingsCloseBtn:      "关闭",

		OnbTitle:               "欢迎使用 Dive Makeup",
		OnbWelcomeHeading:      "只读实时屏幕教学伙伴",
		OnbWelcomeBody:         "Dive Makeup M1 仅观察您显式授权的屏幕并通过透明悬浮层画圈指引，绝不执行鼠标点击或键盘输入，也不申请辅助功能 / 输入监控权限。",
		OnbStartBtn:            "开始设置",
		OnbBackBtn:             "上一步",
		OnbPermHeading:         "第 1 步 · 最小权限授权",
		OnbPermBody:            "仅需“屏幕录制”用于实时画面观察；“麦克风”为可选（不授权也能随时文字提问）。M1 严禁申请辅助功能权限。",
		OnbScreenStatus:        "屏幕录制权限",
		OnbMicStatus:           "麦克风权限（可选）",
		OnbOpenScreenBtn:       "请求 / 打开录屏设置",
		OnbOpenMicBtn:          "请求 / 打开麦克风设置",
		OnbRecheckBtn:          "重新检查权限",
		OnbRestartBtn:          "重启以生效",
		OnbSkipOfflineBtn:      "跳过 -> 离线沙盒体验",
		OnbNextBtn:             "下一步",
		OnbRecheckGranted:      "已检测到屏幕录制权限生效，请点击「下一步」继续。",
		OnbRecheckNeedsRestart: "已重新检查：如果您刚在 macOS「系统设置 → 录屏与系统录音」中打开开关，macOS 要求退出并重新打开应用才会刷新权限，请点击「重启以生效」。",
		OnbRecheckStillDenied:  "已重新检查：当前尚未检测到屏幕录制权限。请在系统设置勾选 Dive Makeup 后重启应用。",
		OnbMicRequestedHint:    "已触发系统麦克风授权请求，请在弹窗中点击允许或在系统设置中开启。",
		OnbScreenRequestedHint: "已注册并打开录屏设置：勾选 Dive Makeup 后，请点击「重启以生效」。",
		OnbProviderHeading:     "第 2 步 · 模型配置（BYOK 或离线）",
		OnbProviderBody:        "可配置您自己的 Qwen3.8 或 Gemini Live API Key（写入系统凭据库），或直接跳过先体验零网络离线练习沙盒。",
		OnbProviderReadyHint:   "已检测到模型与 API Key 配置就绪，可点击「下一步」体验沙盒或完成设置。",
		OnbConfigureBYOKBtn:    "打开设置（BYOK）",
		OnbSkipProviderBtn:     "跳过并离线练习",
		OnbPracticeHeading:     "第 3 步 · 零风险离线练习",
		OnbPracticeBody:        "在可视化练习窗中体验 3 个原创零风险沙盒，直观查看矢量画圈标注与确定性评分，无需密钥、无需网络。",
		OnbRunSandboxBtn:       "运行沙盒",
		OnbSandboxPassed:       "已通过",
		OnbSandboxPending:      "未完成",
		OnbSandboxWindowTitle:  "Dive Makeup · 离线可视化练习沙盒",
		OnbSandboxTargetLegend: "AI 标注将直接绘制在当前离线练习画布之上，零风险验证画圈定位效果。",
		OnbFinishHeading:       "准备就绪！",
		OnbFinishBody:          "随时通过按住说话、快捷输入或全局热键提问（切换录音：CmdOrCtrl+Shift+Space · 紧急停止：CmdOrCtrl+Alt+Shift+E）。",
		OnbResetGuideBtn:       "重新查看权限与练习沙盒",
		OnbFinishBtn:           "开始使用 Dive Makeup",

		ReplayTitle:         "Dive Makeup 任务回放",
		ReplayPrev:          "上一步",
		ReplayNext:          "下一步",
		ReplayReset:         "重置",
		ReplayClose:         "关闭",
		ReplayNoSteps:       "暂无可回放步骤",
		ReplayExclusionWarn: "采集排除尚未验证，已安全暂停屏幕共享",
		ReplayHiddenTitle:   "Dive Makeup 任务回放（已隐藏）",
		ReplayHiddenDetail:  "为防自污染泄漏，采集排除未验证且共享暂停未确认时已隐藏回放内容",
		ReplayOfflineTitle:  "离线练习沙盒（只读回放）",
		ReplayBrokerUnavail: "任务回放（Broker 未连接）",
		ReplayLoadFailed:    "任务回放（步骤加载失败）",
		ReplayVerified:      "已验证",
		ReplayUnverified:    "未验证",

		TrayTooltip:        "Dive Makeup · 只读实时教学",
		TrayShowLiveBar:    "显示悬浮控制栏",
		TrayHideLiveBar:    "隐藏悬浮控制栏",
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
