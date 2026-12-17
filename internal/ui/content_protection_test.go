package ui

import "testing"

func TestContentProtectionEnabledInDefaultBuild(t *testing.T) {
	if qaVisibleForBlackbox {
		t.Fatalf("qa_visible_for_blackbox build tag MUST NOT be active in default or release builds")
	}
}
