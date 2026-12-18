package config

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
)

const (
	// DefaultTogglePTTHotkey is the default global voice input accelerator.
	DefaultTogglePTTHotkey = "CmdOrCtrl+Shift+Space"
	// DefaultEmergencyStopHotkey is the default global emergency stop accelerator.
	DefaultEmergencyStopHotkey = "CmdOrCtrl+Alt+Shift+E"
	// MaxGentleMouseDeadZonePx caps opt-in mouse jitter filtering to a tiny safe dead-zone (Codex P0-1).
	MaxGentleMouseDeadZonePx = 24
)

var (
	// ErrEmptyEmergencyStopHotkey forbids clearing the global Emergency Stop accelerator.
	ErrEmptyEmergencyStopHotkey = errors.New("config: emergency stop hotkey cannot be empty")
	// ErrInvalidHotkeyFormat indicates a malformed accelerator specification.
	ErrInvalidHotkeyFormat = errors.New("config: invalid hotkey format")
	// ErrHotkeyCollision indicates two app shortcuts resolve to overlapping bindings.
	ErrHotkeyCollision = errors.New("config: toggle voice and emergency stop hotkeys cannot collide")
)

var hotkeyModAliases = map[string]string{
	"cmd":       "cmd",
	"command":   "cmd",
	"super":     "super",
	"meta":      "cmd",
	"win":       "win",
	"windows":   "win",
	"ctrl":      "ctrl",
	"control":   "ctrl",
	"cmdorctrl": "cmdorctrl",
	"alt":       "alt",
	"option":    "alt",
	"opt":       "alt",
	"shift":     "shift",
}

var hotkeyKeyAliases = map[string]string{
	"delete": "del",
	"esc":    "escape",
	"return": "enter",
}

// Keys in canonical sorted-modifier order ("alt+ctrl+del", "cmd+space", etc.).
var reservedOSHotkeys = map[string]string{
	"cmd+space":    "macOS Spotlight Search",
	"cmd+tab":      "macOS App Switcher",
	"cmd+q":        "macOS Quit Application",
	"alt+ctrl+del": "Windows Secure Attention Sequence",
	"win+l":        "Windows Lock Screen",
	"alt+tab":      "Windows App Switcher",
	"alt+f4":       "Windows Close Window",
}

// ValidateHotkey validates accelerator syntax (at least one modifier + one non-empty primary key).
func ValidateHotkey(spec string) error {
	_, err := canonicalizeHotkeyVariants(spec)
	return err
}

func canonicalizeHotkeyVariants(spec string) ([]string, error) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return nil, fmt.Errorf("%w: empty hotkey", ErrInvalidHotkeyFormat)
	}
	parts := strings.Split(s, "+")
	if len(parts) < 2 {
		return nil, fmt.Errorf("%w: %q must include at least one modifier and one key", ErrInvalidHotkeyFormat, spec)
	}
	var mods []string
	hasCmdOrCtrl := false
	hasSuper := false
	for i := 0; i < len(parts)-1; i++ {
		raw := strings.ToLower(strings.TrimSpace(parts[i]))
		canon, ok := hotkeyModAliases[raw]
		if !ok {
			return nil, fmt.Errorf("%w: unknown modifier %q", ErrInvalidHotkeyFormat, parts[i])
		}
		switch canon {
		case "cmdorctrl":
			hasCmdOrCtrl = true
		case "super":
			hasSuper = true
		default:
			mods = append(mods, canon)
		}
	}
	key := strings.ToLower(strings.TrimSpace(parts[len(parts)-1]))
	if key == "" || len(key) > 16 {
		return nil, fmt.Errorf("%w: invalid primary key %q", ErrInvalidHotkeyFormat, key)
	}
	if alias, ok := hotkeyKeyAliases[key]; ok {
		key = alias
	}
	build := func(extras ...string) string {
		m := append([]string(nil), mods...)
		for _, ex := range extras {
			if ex != "" {
				m = append(m, ex)
			}
		}
		slices.Sort(m)
		m = slices.Compact(m)
		return strings.Join(append(m, key), "+")
	}
	// Expand CmdOrCtrl (cmd on darwin, ctrl elsewhere) AND Super (cmd on darwin, win elsewhere)
	// so MyGo's "Super+L" on Windows ALWAYS hits reservedOSHotkeys["win+l"] (Pi Shard 3 P2-2).
	if hasCmdOrCtrl || hasSuper {
		var darwinExtra, otherExtra []string
		if hasCmdOrCtrl {
			darwinExtra = append(darwinExtra, "cmd")
			otherExtra = append(otherExtra, "ctrl")
		}
		if hasSuper {
			darwinExtra = append(darwinExtra, "cmd")
			otherExtra = append(otherExtra, "win")
		}
		d := build(darwinExtra...)
		o := build(otherExtra...)
		if d == o {
			return []string{d}, nil
		}
		return []string{d, o}, nil
	}
	return []string{build()}, nil
}

// DetectHotkeyConflict canonicalizes aliases, modifier ordering, and CmdOrCtrl expansion
// before checking OS-reserved shortcut collisions (Pi P1-9).
func DetectHotkeyConflict(spec string) (conflict bool, owner string) {
	variants, err := canonicalizeHotkeyVariants(spec)
	if err != nil {
		return false, ""
	}
	for _, v := range variants {
		if desc, ok := reservedOSHotkeys[v]; ok {
			return true, desc
		}
	}
	return false, ""
}

// ValidateEmergencyStopHotkey enforces that Emergency Stop is non-empty, valid, and not OS-reserved.
func ValidateEmergencyStopHotkey(spec string) error {
	if strings.TrimSpace(spec) == "" {
		return ErrEmptyEmergencyStopHotkey
	}
	if err := ValidateHotkey(spec); err != nil {
		return err
	}
	if conflict, owner := DetectHotkeyConflict(spec); conflict {
		return fmt.Errorf("%w: conflicts with %s", ErrInvalidHotkeyFormat, owner)
	}
	return nil
}

// HotkeysCollide reports whether two accelerator specs expand to any identical canonical OS binding.
func HotkeysCollide(a, b string) bool {
	va, errA := canonicalizeHotkeyVariants(a)
	vb, errB := canonicalizeHotkeyVariants(b)
	if errA != nil || errB != nil {
		return false
	}
	for _, x := range va {
		for _, y := range vb {
			if x == y {
				return true
			}
		}
	}
	return false
}

// SameHostHotkey reports whether a and b resolve to the exact same canonical shortcut on the
// current host OS (expanding CmdOrCtrl to cmd on darwin and ctrl on windows/linux).
func SameHostHotkey(a, b string) bool {
	return hostCanonicalHotkey(a, runtime.GOOS) != "" &&
		hostCanonicalHotkey(a, runtime.GOOS) == hostCanonicalHotkey(b, runtime.GOOS)
}

func hostCanonicalHotkey(spec, goos string) string {
	variants, err := canonicalizeHotkeyVariants(spec)
	if err != nil || len(variants) == 0 {
		return ""
	}
	if len(variants) == 1 {
		return variants[0]
	}
	if goos == "darwin" {
		return variants[0] // cmd variant
	}
	return variants[1] // ctrl variant
}

// ValidateHotkeyPair validates both TogglePTTHotkey and EmergencyStopHotkey against syntax,
// OS-reserved shortcuts, and mutual collision. Empty values normalize to their built-in defaults
// for legacy config compatibility; strict UI validation should also call ValidateEmergencyStopHotkey.
func ValidateHotkeyPair(togglePTT, emergencyStop string) error {
	ptt := strings.TrimSpace(togglePTT)
	stop := strings.TrimSpace(emergencyStop)
	if ptt == "" {
		ptt = DefaultTogglePTTHotkey
	}
	if stop == "" {
		stop = DefaultEmergencyStopHotkey
	}
	if err := ValidateHotkey(ptt); err != nil {
		return err
	}
	if conflict, owner := DetectHotkeyConflict(ptt); conflict {
		return fmt.Errorf("%w: toggle hotkey conflicts with %s", ErrInvalidHotkeyFormat, owner)
	}
	if err := ValidateEmergencyStopHotkey(stop); err != nil {
		return err
	}
	if HotkeysCollide(ptt, stop) {
		return ErrHotkeyCollision
	}
	return nil
}
