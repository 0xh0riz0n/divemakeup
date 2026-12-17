package privacy

import (
	"strings"
	"unicode"

	"github.com/web-casa/divemakeup/internal/domain"
)

// SensitiveCategory classifies why a window is blocked or masked without revealing raw window titles.
type SensitiveCategory string

const (
	CategoryNone               SensitiveCategory = ""
	CategoryPasswordManager    SensitiveCategory = "password_manager"
	CategorySystemAuthAndLock  SensitiveCategory = "system_auth_lock"
	CategoryTerminal           SensitiveCategory = "terminal"
	CategoryBrowserAuthPayment SensitiveCategory = "browser_auth_payment"
	CategoryCustomKeyword      SensitiveCategory = "custom_keyword"
)

// SensitiveClassification is a redacted, structured classification result safe for telemetry and UI banners.
type SensitiveClassification struct {
	Matched    bool
	Category   SensitiveCategory
	HardFloor  bool // True when category is non-disableable (password manager / OS auth / SecureInput).
	ReasonCode string
}

// Hard-floor password manager substrings (non-disableable in M1/M1.5).
var passwordManagerKeywords = []string{
	"1password",
	"bitwarden",
	"keepass",
	"keepassxc",
	"lastpass",
	"dashlane",
	"nordpass",
	"proton pass",
	"enpass",
	"keychain access",
	"keychain",
	"apple passwords",
	"com.apple.passwords",
	"credential",
	"passkey",
}

// Exact macOS CGWindowOwnerName / executable basenames for hard-floor password managers.
var passwordManagerExactApps = map[string]struct{}{
	"passwords":       {}, // macOS 15+ Apple Passwords CGWindowOwnerName
	"passwords.app":   {},
	"keychain access": {},
	"1password":       {},
	"bitwarden":       {},
	"keepassxc":       {},
	"proton pass":     {},
	"dashlane":        {},
	"lastpass":        {},
	"nordpass":        {},
	"enpass":          {},
}

// Hard-floor OS authentication, lock-screen, and UAC elevation substrings (non-disableable).
var systemAuthAndLockKeywords = []string{
	"securityagent",
	"localauthentication",
	"useraccountcontrol",
	"user account control",
	"consent.exe",
	"logonui",
	"lockapp",
	"loginwindow",
	"screensaverengine",
	"credentialui",
	"com.apple.security",
}

// Default-protected terminal emulators & shells (user may explicitly opt out via AllowTerminals).
var terminalAppKeywords = []string{
	"com.apple.terminal",
	"terminal.app",
	"iterm2",
	"com.googlecode.iterm2",
	"dev.warp.warp",
	"wezterm",
	"ghostty",
	"net.kovidgoyal.kitty",
	"alacritty",
	"windowsterminal",
	"wt.exe",
	"powershell",
	"pwsh.exe",
	"cmd.exe",
}

// Browser login, banking, 2FA/OTP, and checkout/payment window title signals.
var browserAuthPaymentKeywords = []string{
	"sign in", "log in", "login", "two-factor", "2fa", "verification code", "one-time password", "otp",
	"checkout", "billing", "credit card", "payment method", "online banking", "paypal", "stripe checkout",
	"oauth", "authorize application", "security verification",
	"登录", "登陆", "收银台", "支付确认", "验证码", "银行卡", "信用卡", "安全验证",
}

// Exact macOS CGWindowOwnerName / executable basenames for terminal apps (avoids false positives
// on browser tabs mentioning "warp" or "kitty" in titles while accurately catching darwin AppIDs).
var terminalExactApps = map[string]struct{}{
	"terminal":        {},
	"iterm2":          {},
	"warp":            {},
	"kitty":           {},
	"wezterm":         {},
	"wezterm-gui":     {},
	"ghostty":         {},
	"alacritty":       {},
	"windowsterminal": {},
	"powershell":      {},
	"pwsh":            {},
	"cmd":             {},
}

// ClassifyWindow evaluates win against Dive Makeup's tiered privacy rules:
//  1. Hard floors (SecureInput, SensitiveApp flag, password managers, OS auth/lock/UAC) ALWAYS match.
//  2. Terminal emulators match by default unless p.AllowTerminals is explicitly true.
//  3. Caller-supplied extra SensitiveKeywords match as CategoryCustomKeyword.
//
// Returned ReasonCode contains only fixed category tokens — never raw window titles or app paths.
func (p Policy) ClassifyWindow(win domain.WindowIdentity) SensitiveClassification {
	if win.IsSecureInput {
		return SensitiveClassification{
			Matched:    true,
			Category:   CategorySystemAuthAndLock,
			HardFloor:  true,
			ReasonCode: "secure_input_active",
		}
	}
	if win.SensitiveApp {
		return SensitiveClassification{
			Matched:    true,
			Category:   CategoryPasswordManager,
			HardFloor:  true,
			ReasonCode: "os_marked_sensitive_app",
		}
	}

	appLower := normalizeAppName(win.AppID)
	haystack := strings.ToLower(win.AppID + " " + win.Title)

	if _, ok := passwordManagerExactApps[appLower]; ok || containsAnyKeyword(haystack, passwordManagerKeywords) {
		return SensitiveClassification{
			Matched:    true,
			Category:   CategoryPasswordManager,
			HardFloor:  true,
			ReasonCode: "password_manager_matched",
		}
	}
	if containsAnyKeyword(haystack, systemAuthAndLockKeywords) || containsWord(haystack, "uac") {
		return SensitiveClassification{
			Matched:    true,
			Category:   CategorySystemAuthAndLock,
			HardFloor:  true,
			ReasonCode: "system_auth_or_lock_matched",
		}
	}

	if !p.AllowTerminals {
		if _, ok := terminalExactApps[appLower]; ok || containsAnyKeyword(haystack, terminalAppKeywords) {
			return SensitiveClassification{
				Matched:    true,
				Category:   CategoryTerminal,
				HardFloor:  false,
				ReasonCode: "terminal_protected",
			}
		}
	}

	if containsAnyKeyword(haystack, browserAuthPaymentKeywords) {
		return SensitiveClassification{
			Matched:    true,
			Category:   CategoryBrowserAuthPayment,
			HardFloor:  true,
			ReasonCode: "browser_auth_or_payment_matched",
		}
	}

	for _, kw := range p.SensitiveKeywords {
		kw = strings.ToLower(strings.TrimSpace(kw))
		if kw != "" && strings.Contains(haystack, kw) {
			return SensitiveClassification{
				Matched:    true,
				Category:   CategoryCustomKeyword,
				HardFloor:  false,
				ReasonCode: "custom_keyword_matched",
			}
		}
	}

	return SensitiveClassification{Category: CategoryNone}
}

func normalizeAppName(appID string) string {
	s := strings.ToLower(strings.TrimSpace(appID))
	s = strings.TrimSuffix(s, ".exe")
	return s
}

func containsAnyKeyword(haystack string, keywords []string) bool {
	for _, kw := range keywords {
		if kw != "" && strings.Contains(haystack, kw) {
			return true
		}
	}
	return false
}

// containsWord matches an ASCII/Unicode word token bounded by non-alphanumeric delimiters
// so "UAC Prompt" matches "uac" while ordinary words like "evacuate" do not false-positive.
func containsWord(haystack, word string) bool {
	if word == "" || len(haystack) < len(word) {
		return false
	}
	for i := 0; i <= len(haystack)-len(word); {
		idx := strings.Index(haystack[i:], word)
		if idx < 0 {
			return false
		}
		start := i + idx
		end := start + len(word)
		leftOK := start == 0 || !isWordChar(rune(haystack[start-1]))
		rightOK := end == len(haystack) || !isWordChar(rune(haystack[end]))
		if leftOK && rightOK {
			return true
		}
		i = start + 1
	}
	return false
}

func isWordChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
