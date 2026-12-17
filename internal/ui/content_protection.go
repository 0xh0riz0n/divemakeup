//go:build !qa_visible_for_blackbox

package ui

import "github.com/egoist/mygo"

// qaVisibleForBlackbox is strictly false in all default and release builds.
const qaVisibleForBlackbox = false

// applyWindowContentProtection enforces OS-level screen-capture exclusion
// (WDA_EXCLUDEFROMCAPTURE on Windows and defense-in-depth sharing protection on macOS).
func applyWindowContentProtection(w *mygo.Window) {
	if w != nil {
		w.SetContentProtection(true)
	}
}
