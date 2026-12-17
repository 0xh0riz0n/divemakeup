package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

var (
	// ErrEmptyEmergencyStopHotkey forbids clearing the global Emergency Stop accelerator.
	ErrEmptyEmergencyStopHotkey = errors.New("config: emergency stop hotkey cannot be empty")
	// ErrInvalidHotkeyFormat indicates a malformed accelerator specification.
	ErrInvalidHotkeyFormat = errors.New("config: invalid hotkey format")
)

var hotkeyModAliases = map[string]string{
	"cmd":       "cmd",
	"command":   "cmd",
	"super":     "cmd",
	"meta":      "cmd",
	"win":       "win",
	"ctrl":      "ctrl",
	"control":   "ctrl",
	"cmdorctrl": "cmdorctrl",
	"alt":       "alt",
	"option":    "alt",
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
	for i := 0; i < len(parts)-1; i++ {
		raw := strings.ToLower(strings.TrimSpace(parts[i]))
		canon, ok := hotkeyModAliases[raw]
		if !ok {
			return nil, fmt.Errorf("%w: unknown modifier %q", ErrInvalidHotkeyFormat, parts[i])
		}
		if canon == "cmdorctrl" {
			hasCmdOrCtrl = true
		} else {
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
	build := func(extra string) string {
		m := append([]string(nil), mods...)
		if extra != "" {
			m = append(m, extra)
		}
		slices.Sort(m)
		m = slices.Compact(m)
		return strings.Join(append(m, key), "+")
	}
	if hasCmdOrCtrl {
		return []string{build("cmd"), build("ctrl")}, nil
	}
	return []string{build("")}, nil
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
