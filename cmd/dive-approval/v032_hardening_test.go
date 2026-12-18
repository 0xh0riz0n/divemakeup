package main

import (
	"testing"
	"time"
)

func TestApprovalHardeningReadToBottomPaintedExposureAndRedactedEcho(t *testing.T) {
	now := time.Now()
	clock := func() time.Time { return now }

	if got := FormatTypedEcho("super-secret-password", true); got != "<redacted>" {
		t.Fatalf("sensitive typed echo MUST be <redacted>, got %q", got)
	}
	if got := FormatTypedEcho("hello world", false); got != "hello world" {
		t.Fatalf("non-sensitive typed echo mismatch: %q", got)
	}

	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:           "ch-v032",
		ChallengeNonce:        "nonce-v032",
		Epoch:                 1,
		Source:                "runtime",
		TargetApp:             "Terminal",
		ActionSummary:         "Run multi-line script",
		TypedEcho:             FormatTypedEcho("secret", true),
		SensitiveRedacted:     true,
		RequireScrollConfirm:  true,
		RequirePaintedBarrier: true,
		RequireExposedWindow:  true,
		ArmDelay:              350 * time.Millisecond,
		ExpiresAt:             now.Add(30 * time.Second),
	}, clock)

	m.MarkShown()
	now = now.Add(500 * time.Millisecond)

	// Blocked until painted + exposed + scrolled to bottom!
	if m.ApproveArmed() {
		t.Fatalf("ApproveArmed must stay false before painted/exposed/scrolled barriers")
	}
	m.MarkPaintedFrame()
	if m.ApproveArmed() {
		t.Fatalf("ApproveArmed must stay false before exposure & scroll barriers")
	}
	m.SetWindowExposed(true)
	if m.ApproveArmed() {
		t.Fatalf("ApproveArmed must stay false before read-to-bottom scroll barrier")
	}
	m.markContentLaidOut() // model-only test: simulate the current challenge having been laid out (content fits)
	m.MarkScrolledToBottom()
	if !m.ApproveArmed() {
		t.Fatalf("ApproveArmed must unlock once shown + armDelay + painted + exposed + scrolled")
	}

	// Occluding window immediately disarms approval AND requires a fresh show + ArmDelay settle (Pi P1-3).
	m.SetWindowExposed(false)
	if m.ApproveArmed() {
		t.Fatalf("occluding window must immediately disarm approval")
	}
	m.SetWindowExposed(true)
	if m.ApproveArmed() {
		t.Fatalf("re-exposed window must NOT immediately re-arm without fresh MarkShown + ArmDelay")
	}
	// MarkHiddenOrBlurred resets painted/exposed/scroll barriers too.
	m.MarkShown()
	now = now.Add(500 * time.Millisecond)
	if !m.ApproveArmed() {
		t.Fatalf("expected re-armed after fresh MarkShown + ArmDelay")
	}
	m.MarkHiddenOrBlurred()
	m.MarkShown()
	now = now.Add(500 * time.Millisecond)
	if m.ApproveArmed() {
		t.Fatalf("MarkHiddenOrBlurred must reset painted/exposed/scroll barriers")
	}
}
