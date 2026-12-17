package main

import (
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
)

func newTestApproval(now *time.Time, expiresAt time.Time) (*ApprovalModel, *[]bool) {
	var decisions []bool
	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "ch-1",
		Epoch:         2,
		Source:        "mcp-claude",
		TargetApp:     "Mail",
		ActionSummary: "Send email to external recipient",
		RiskLabel:     "L3_high_risk",
		ArmDelay:      350 * time.Millisecond,
		ExpiresAt:     expiresAt,
	}, func() time.Time { return *now })
	m.OnDecision = func(approved bool) { decisions = append(decisions, approved) }
	return m, &decisions
}

func TestApprovalRejectWorksImmediatelyBeforeArming(t *testing.T) {
	now := time.Now()
	m, decisions := newTestApproval(&now, time.Time{})
	// Even before MarkShown (0ms), Reject MUST work immediately as fail-safe.
	tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tester.Close()

	if err := tester.Click("Reject"); err != nil {
		t.Fatalf("click Reject: %v", err)
	}
	if m.Decided.Get() != "rejected" || len(*decisions) != 1 || (*decisions)[0] {
		t.Fatalf("expected immediate rejection, got decided=%s decisions=%v", m.Decided.Get(), *decisions)
	}
}

func TestApprovalBlocksFocusedKeyboardEnterSpaceAndRepeat(t *testing.T) {
	now := time.Now()
	m, decisions := newTestApproval(&now, time.Time{})
	m.MarkShown()
	now = now.Add(500 * time.Millisecond) // Fully armed!

	tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tester.Close()

	if err := tester.Focus("Approve Action"); err != nil {
		t.Fatalf("Focus Approve Action: %v", err)
	}

	// Enter MUST NOT approve.
	tester.Key(0, mygoui.KeyEnter)
	tester.KeyRepeat(0, mygoui.KeyEnter)
	if m.Decided.Get() != "pending" || len(*decisions) != 0 {
		t.Fatalf("Enter must NEVER approve action; got decided=%s decisions=%v", m.Decided.Get(), *decisions)
	}

	// Space press + repeat + release MUST NOT approve.
	tester.KeyPress(0, mygoui.KeySpace)
	tester.KeyRepeat(0, mygoui.KeySpace)
	tester.KeyRelease(0, mygoui.KeySpace)
	if m.Decided.Get() != "pending" || len(*decisions) != 0 {
		t.Fatalf("Space must NEVER approve action; got decided=%s decisions=%v", m.Decided.Get(), *decisions)
	}
}

func TestApprovalBlocksPrematurePreHeldDragOutAndCancelledGestures(t *testing.T) {
	// 1. Before MarkShown, even if clock advanced after NewApprovalModel, click is ignored.
	t.Run("unshown_delay_blocked", func(t *testing.T) {
		now := time.Now()
		m, decisions := newTestApproval(&now, time.Time{})
		now = now.Add(1 * time.Second) // Window startup took 1s before actually showing!
		tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
		defer tester.Close()

		if err := tester.Click("Approve Action"); err != nil {
			t.Fatalf("click: %v", err)
		}
		if m.Decided.Get() != "pending" || len(*decisions) != 0 {
			t.Fatal("must not approve before MarkShown()")
		}
	})

	// 2. Press BEFORE arming window, release AFTER arming window MUST be blocked.
	t.Run("pre_held_across_arming_boundary_blocked", func(t *testing.T) {
		now := time.Now()
		m, decisions := newTestApproval(&now, time.Time{})
		m.MarkShown()
		tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
		defer tester.Close()

		rect, ok := tester.Find("Approve Action")
		if !ok {
			t.Fatal("Approve Action button not found")
		}
		// Press at 0ms (unarmed).
		tester.Press(rect.Center(), 0)
		// Advance past 350ms arm delay while still holding mouse button.
		now = now.Add(400 * time.Millisecond)
		// Release after arming.
		tester.Release(rect.Center())

		if m.Decided.Get() != "pending" || len(*decisions) != 0 {
			t.Fatalf("pre-held press released after arming must be rejected; decided=%s decisions=%v", m.Decided.Get(), *decisions)
		}
	})

	// 3. Armed press interrupted by CancelPress / blur MUST NOT approve.
	t.Run("pointer_cancel_and_blur_blocked", func(t *testing.T) {
		now := time.Now()
		m, decisions := newTestApproval(&now, time.Time{})
		m.MarkShown()
		now = now.Add(400 * time.Millisecond)
		tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
		defer tester.Close()

		rect, ok := tester.Find("Approve Action")
		if !ok {
			t.Fatal("Approve Action button not found")
		}
		tester.Press(rect.Center(), 0)
		tester.CancelPress()
		tester.Release(rect.Center())
		if m.Decided.Get() != "pending" || len(*decisions) != 0 {
			t.Fatal("cancelled pointer gesture must not approve")
		}

		// Armed press -> window blur -> release MUST NOT approve.
		tester.Press(rect.Center(), 0)
		m.ResetGesture() // simulates w.OnBlur
		tester.Release(rect.Center())
		if m.Decided.Get() != "pending" || len(*decisions) != 0 {
			t.Fatal("blurred pointer gesture must not approve")
		}

		// Armed press -> drag outside button and release MUST NOT approve.
		tester.Press(rect.Center(), 0)
		tester.Release(mygoui.Point{X: 2, Y: 2})
		if m.Decided.Get() != "pending" || len(*decisions) != 0 {
			t.Fatal("drag-out release must not approve")
		}
	})
}

func TestApprovalAcceptsFreshArmedClickOnceAndRespectsExpiry(t *testing.T) {
	// 1. Fresh armed click succeeds once and is single-use.
	now := time.Now()
	m, decisions := newTestApproval(&now, now.Add(10*time.Second))
	m.MarkShown()
	now = now.Add(400 * time.Millisecond)

	tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tester.Close()

	if err := tester.Click("Approve Action"); err != nil {
		t.Fatalf("armed click: %v", err)
	}
	if m.Decided.Get() != "approved" || len(*decisions) != 1 || !(*decisions)[0] {
		t.Fatalf("expected armed approval, got decided=%s decisions=%v", m.Decided.Get(), *decisions)
	}

	// Single-use: subsequent Reject does not emit a second decision.
	if err := tester.Click("Reject"); err != nil {
		t.Fatalf("second click: %v", err)
	}
	if len(*decisions) != 1 {
		t.Fatalf("approval must be single-use, got %d decisions", len(*decisions))
	}

	// 2. Expired challenge MUST NOT approve.
	now2 := time.Now()
	mExp, decExp := newTestApproval(&now2, now2.Add(500*time.Millisecond))
	mExp.MarkShown()
	now2 = now2.Add(600 * time.Millisecond)
	tester2 := mygoui.NewTester(func() { RenderApproval(mExp) }, 440, 240)
	defer tester2.Close()

	if err := tester2.Click("Approve Action"); err != nil {
		t.Fatalf("click expired: %v", err)
	}
	if mExp.Decided.Get() == "approved" || len(*decExp) != 0 {
		t.Fatalf("expired challenge must never approve, got decided=%s decisions=%v", mExp.Decided.Get(), *decExp)
	}

	// 3. Invalidated challenge MUST NOT approve.
	now3 := time.Now()
	mInv, decInv := newTestApproval(&now3, time.Time{})
	mInv.MarkShown()
	now3 = now3.Add(400 * time.Millisecond)
	mInv.Invalidate()
	tester3 := mygoui.NewTester(func() { RenderApproval(mInv) }, 440, 240)
	defer tester3.Close()

	if err := tester3.Click("Approve Action"); err != nil {
		t.Fatalf("click invalidated: %v", err)
	}
	if mInv.Decided.Get() != "expired" || len(*decInv) != 0 {
		t.Fatalf("invalidated challenge must stay expired, got decided=%s decisions=%v", mInv.Decided.Get(), *decInv)
	}
}

func TestApprovalPersistentModelHandlesSequentialChallengesAndReArms(t *testing.T) {
	now := time.Now()
	m, decisions := newTestApproval(&now, now.Add(10*time.Second))
	m.MarkShown()
	now = now.Add(400 * time.Millisecond)

	tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tester.Close()

	// Challenge 1: armed click approves.
	if err := tester.Click("Approve Action"); err != nil {
		t.Fatalf("challenge 1 click: %v", err)
	}
	if len(*decisions) != 1 || !(*decisions)[0] {
		t.Fatalf("expected challenge 1 approved, got %v", *decisions)
	}

	// Challenge 2 loaded into the SAME persistent window MUST start UNARMED and update reactive signals.
	m.LoadPrompt(ApprovalPrompt{
		ChallengeID:   "ch-2",
		Epoch:         3,
		Source:        "mcp-codex",
		TargetApp:     "Terminal",
		ActionSummary: "Run build command",
		RiskLabel:     "L3_high_risk",
		ArmDelay:      350 * time.Millisecond,
		ExpiresAt:     now.Add(10 * time.Second),
	})
	if m.Decided.Get() != "pending" || m.SummaryText.Get() != "Run build command" {
		t.Fatalf("expected signal reset for challenge 2, got decided=%s summary=%q", m.Decided.Get(), m.SummaryText.Get())
	}
	// Click before MarkShown MUST be ignored.
	if err := tester.Click("Approve Action"); err != nil {
		t.Fatalf("unarmed challenge 2 click: %v", err)
	}
	if len(*decisions) != 1 {
		t.Fatalf("challenge 2 must not approve before MarkShown, got %v", *decisions)
	}

	// MarkShown + wait 100ms (< 350ms) -> still blocked.
	m.MarkShown()
	now = now.Add(100 * time.Millisecond)
	if err := tester.Click("Approve Action"); err != nil {
		t.Fatalf("early challenge 2 click: %v", err)
	}
	if len(*decisions) != 1 {
		t.Fatalf("challenge 2 must not approve before arming delay, got %v", *decisions)
	}

	// Wait past arming delay -> Reject or Approve works cleanly.
	now = now.Add(300 * time.Millisecond)
	if err := tester.Click("Reject"); err != nil {
		t.Fatalf("challenge 2 reject: %v", err)
	}
	if len(*decisions) != 2 || (*decisions)[1] {
		t.Fatalf("expected challenge 2 rejected, got %v", *decisions)
	}
}

// Codex P1-18 regression test: verifies approval works under REAL wall/monotonic time.Now()
// where PointerRelease and OnClick execute nanoseconds/microseconds apart!
func TestApprovalWorksWithRealClockAcrossArmingDelay(t *testing.T) {
	var approvedCount int
	m := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "ch-real-clock",
		Epoch:         5,
		Source:        "mcp-real",
		TargetApp:     "Editor",
		ActionSummary: "click at (100, 100) in Editor",
		RiskLabel:     "L2_interactive",
		ArmDelay:      20 * time.Millisecond,
		ExpiresAt:     time.Now().Add(10 * time.Second),
	}, time.Now)
	m.OnDecision = func(ok bool) {
		if ok {
			approvedCount++
		}
	}

	tester := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tester.Close()

	m.MarkShown()
	time.Sleep(35 * time.Millisecond)
	if err := tester.Click("Approve Action"); err != nil {
		t.Fatalf("real-clock armed click failed: %v", err)
	}
	if approvedCount != 1 || m.Decided.Get() != "approved" {
		t.Fatalf("expected real-clock armed click to approve once, count=%d decided=%s", approvedCount, m.Decided.Get())
	}
}
