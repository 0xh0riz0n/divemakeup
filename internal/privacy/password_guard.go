package privacy

import (
	"image"
	"strings"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

// PasswordGuardMode governs fail-closed protection when password/secure input fields are present.
type PasswordGuardMode string

const (
	PasswordModeSend     PasswordGuardMode = "send"
	PasswordModeRedact   PasswordGuardMode = "redact"
	PasswordModeWithhold PasswordGuardMode = "withhold"
)

// PasswordGuardVerdict dictates whether a frame may be sent, locally black-masked, or completely withheld.
type PasswordGuardVerdict struct {
	EffectiveMode       PasswordGuardMode
	WithholdFrame       bool
	MaskRects           []image.Rectangle
	RequireEnterConfirm bool
	Reason              string
}

// EvaluatePasswordGuard enforces the 3-state fail-closed password guard:
//   - If OS SecureInput is active or requestedMode == withhold -> full-frame withhold + mandatory Enter confirm.
//   - If any sensitive/password rect is present -> NEVER allow PasswordModeSend; upgrade to PasswordModeRedact
//     (local black mask) or PasswordModeWithhold, and always require physical Enter confirmation.
func EvaluatePasswordGuard(win domain.WindowIdentity, passwordRects []image.Rectangle, requestedMode PasswordGuardMode) PasswordGuardVerdict {
	if win.IsSecureInput {
		return PasswordGuardVerdict{
			EffectiveMode:       PasswordModeWithhold,
			WithholdFrame:       true,
			RequireEnterConfirm: true,
			Reason:              "secure_input_withhold_floor",
		}
	}
	if len(passwordRects) > 0 {
		if requestedMode == PasswordModeWithhold {
			return PasswordGuardVerdict{
				EffectiveMode:       PasswordModeWithhold,
				WithholdFrame:       true,
				MaskRects:           append([]image.Rectangle(nil), passwordRects...),
				RequireEnterConfirm: true,
				Reason:              "password_field_withhold",
			}
		}
		// Never allow PasswordModeSend while a password box is visible; fail closed to redact.
		return PasswordGuardVerdict{
			EffectiveMode:       PasswordModeRedact,
			WithholdFrame:       false,
			MaskRects:           append([]image.Rectangle(nil), passwordRects...),
			RequireEnterConfirm: true,
			Reason:              "password_field_local_redact",
		}
	}
	switch requestedMode {
	case PasswordModeSend:
		return PasswordGuardVerdict{EffectiveMode: PasswordModeSend, Reason: "no_password_field"}
	case PasswordModeRedact:
		return PasswordGuardVerdict{EffectiveMode: PasswordModeRedact, Reason: "explicit_redact"}
	case PasswordModeWithhold:
		return PasswordGuardVerdict{EffectiveMode: PasswordModeWithhold, WithholdFrame: true, RequireEnterConfirm: true, Reason: "explicit_withhold"}
	default:
		// Fail closed on empty/unknown/corrupted requestedMode (Pi P1-7).
		return PasswordGuardVerdict{EffectiveMode: PasswordModeWithhold, WithholdFrame: true, RequireEnterConfirm: true, Reason: "unknown_mode_fail_closed_withhold"}
	}
}

// FastSecretPrefilter performs a sub-50ns zero-allocation UTF-8 byte scan checking whether s
// could plausibly contain an API key, auth header, cookie, or password assignment before invoking regexes.
func FastSecretPrefilter(s string) bool {
	n := len(s)
	if n < 6 {
		return false
	}
	for i := 0; i < n; i++ {
		c := s[i]
		if c == '=' || c == ':' {
			return true
		}
		if (c == 's' || c == 'S') && i+3 < n && (s[i+1] == 'k' || s[i+1] == 'K') && s[i+2] == '-' {
			return true
		}
		if c == 'A' && i+4 < n && (s[i+1] == 'I' || s[i+1] == 'K') {
			return true
		}
		if (c == 'B' || c == 'b') && i+6 < n && (s[i+1] == 'e' || s[i+1] == 'a') {
			return true
		}
		if (c == 'g' || c == 'G') && i+4 < n && (s[i+1] == 'h' || s[i+1] == 'H') && s[i+3] == '_' {
			return true
		}
		if (c == 'x' || c == 'X') && i+5 < n && (s[i+1] == 'o' || s[i+1] == 'O') && (s[i+2] == 'x' || s[i+2] == 'X') && s[i+4] == '-' {
			return true
		}
	}
	return false
}

// RedactBeforeTruncate ALWAYS runs secret redaction BEFORE truncating to maxBytes UTF-8 safe length
// so a secret spanning the truncation boundary can NEVER leak its leading prefix.
func RedactBeforeTruncate(s string, maxBytes int) string {
	out := s
	if FastSecretPrefilter(out) {
		out = telemetry.RedactString(out)
	}
	if maxBytes <= 0 || len(out) <= maxBytes {
		return out
	}
	// Trim cleanly on UTF-8 rune boundary.
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(out[cut]) {
		cut--
	}
	return strings.TrimSpace(out[:cut]) + "..."
}
