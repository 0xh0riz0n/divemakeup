package observe

import (
	"strings"
	"testing"
)

func TestV041SanitizeAXLabelAndSensitiveContext(t *testing.T) {
	// 1. Secret redaction MUST execute BEFORE truncation so partial tokens cannot leak.
	secretTitle := "Token sk-proj-1234567890abcdefghijklmnop in Settings\n\r\tExtra"
	got := SanitizeAXLabel(secretTitle)
	if strings.Contains(got, "sk-proj-1234567890") {
		t.Fatalf("SanitizeAXLabel leaked secret token: %q", got)
	}
	if strings.ContainsAny(got, "\r\n\t") {
		t.Fatalf("SanitizeAXLabel retained control chars: %q", got)
	}

	// 2. Cap strictly at MaxAXParentTitleRunes UTF-8 runes.
	longTitle := strings.Repeat("发票", 50)
	capped := SanitizeAXLabel(longTitle)
	if len([]rune(capped)) != MaxAXParentTitleRunes {
		t.Fatalf("expected %d runes, got %d (%q)", MaxAXParentTitleRunes, len([]rune(capped)), capped)
	}

	// 3. Sensitive AX roles & privacy-classified titles propagate sensitivity fail-closed.
	if !IsSensitiveAXContext("AXSecureTextField", "Login") {
		t.Fatal("AXSecureTextField must be sensitive")
	}
	if !IsSensitiveAXContext("AXWindow", "1Password — Vault") {
		t.Fatal("password manager window title must be sensitive")
	}
	if IsSensitiveAXContext("AXButton", "Invoice #42") {
		t.Fatal("ordinary button title should not be sensitive")
	}
}
