package broker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

type fakeExecutor struct {
	mu              sync.Mutex
	executed        []domain.Action
	releasedKeys    []string
	releasedButtons []string
	executeFn       func(ctx context.Context, act domain.Action) (domain.Outcome, error)
	releaseKeyFn    func(k string) error
	releaseBtnFn    func(b string) error
}

func (f *fakeExecutor) Execute(ctx context.Context, act domain.Action) (domain.Outcome, error) {
	if f.executeFn != nil {
		out, err := f.executeFn(ctx, act)
		f.mu.Lock()
		f.executed = append(f.executed, act)
		f.mu.Unlock()
		return out, err
	}
	f.mu.Lock()
	f.executed = append(f.executed, act)
	f.mu.Unlock()
	return domain.OutcomeVerified, nil
}

func (f *fakeExecutor) ReleaseKey(k string) error {
	if f.releaseKeyFn != nil {
		if err := f.releaseKeyFn(k); err != nil {
			return err
		}
	}
	f.mu.Lock()
	f.releasedKeys = append(f.releasedKeys, k)
	f.mu.Unlock()
	return nil
}

func (f *fakeExecutor) ReleaseButton(b string) error {
	if f.releaseBtnFn != nil {
		if err := f.releaseBtnFn(b); err != nil {
			return err
		}
	}
	f.mu.Lock()
	f.releasedButtons = append(f.releasedButtons, b)
	f.mu.Unlock()
	return nil
}

func (f *fakeExecutor) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.executed)
}

func (f *fakeExecutor) lastAction() domain.Action {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.executed[len(f.executed)-1]
}

func defaultVerifier(obs domain.ObservationSnapshot) TargetVerifier {
	return func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		out := obs
		if out.ObservationID == "" {
			out.ObservationID = p.ObservationID
		}
		if out.SessionID == "" {
			out.SessionID = p.SessionID
		}
		if out.Epoch == 0 {
			out.Epoch = p.Epoch
		}
		if out.CapturedAt.IsZero() {
			out.CapturedAt = time.Now()
		}
		if out.ActiveWindow.WindowID == "" {
			out.ActiveWindow = domain.WindowIdentity{
				WindowID:             "win-1",
				PID:                  42,
				ProcessStartUnixNano: 1000,
				AppID:                "com.example.app",
				Title:                "Document",
				Integrity:            domain.IntegrityMedium,
			}
		}
		return out, nil
	}
}

func approverPrincipal() ipc.VerifiedPrincipal {
	return ipc.VerifiedPrincipal{
		PrincipalID: "approval-1",
		Role:        domain.RoleApproval,
		InstanceGen: 1,
	}
}

func newTestBroker(t *testing.T, exec *fakeExecutor, verifier TargetVerifier, sink func(ApprovalPrompt)) *SafetyBroker {
	t.Helper()
	if verifier == nil {
		verifier = defaultVerifier(domain.ObservationSnapshot{})
	}
	b, err := NewSafetyBroker(Config{
		SessionID:    "sess-1",
		Executor:     exec,
		Verifier:     verifier,
		ApprovalSink: sink,
		Quiet:        NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	return b
}

func TestRequireNonNilVerifierAndConservativeDefault(t *testing.T) {
	exec := &fakeExecutor{}
	if _, err := NewSafetyBroker(Config{SessionID: "sess-1", Executor: exec}); err == nil {
		t.Fatal("expected NewSafetyBroker without Verifier to fail closed")
	}

	b, err := NewSafetyBroker(Config{
		SessionID: "sess-1",
		Executor:  exec,
		Verifier:  defaultVerifier(domain.ObservationSnapshot{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	if !b.conservativeMode.Load() {
		t.Fatal("expected conservativeMode to default to true")
	}
	if b.monitorHealthy.Load() {
		t.Fatal("expected monitorHealthy to default to false (fail-closed at startup)")
	}
}

func TestRequireHealthyMonitorAtStartup(t *testing.T) {
	exec := &fakeExecutor{}
	b, err := NewSafetyBroker(Config{
		SessionID: "sess-1",
		Executor:  exec,
		Verifier:  defaultVerifier(domain.ObservationSnapshot{}),
		Quiet:     NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-startup",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if !errors.Is(err, ErrMonitorUnhealthy) {
		t.Fatalf("expected ErrMonitorUnhealthy before health confirmation, got %v", err)
	}
	if exec.count() != 0 {
		t.Fatal("executor must not run when monitor is unhealthy")
	}
}

func TestRejectEmptyPrincipalWithoutLease(t *testing.T) {
	exec := &fakeExecutor{}
	b := newTestBroker(t, exec, nil, nil)

	_, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-empty",
		PrincipalID:   "",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if !errors.Is(err, ErrNoWriteLease) {
		t.Fatalf("expected ErrNoWriteLease for empty principal without lease, got %v", err)
	}
	if exec.count() != 0 {
		t.Fatal("executor must not run for empty principal")
	}
}

func TestRejectCrossSessionProposal(t *testing.T) {
	exec := &fakeExecutor{}
	var prompts int
	b := newTestBroker(t, exec, nil, func(ApprovalPrompt) { prompts++ })
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	_, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "other-session",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-cross-sess",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive},
	})
	if !errors.Is(err, ErrNoWriteLease) {
		t.Fatalf("expected ErrNoWriteLease for cross-session proposal, got %v", err)
	}
	if prompts != 0 || exec.count() != 0 {
		t.Fatal("cross-session proposal must not mint challenge or execute")
	}
}

func TestRejectUnknownWriterRoleAndMismatchedRole(t *testing.T) {
	exec := &fakeExecutor{}
	b := newTestBroker(t, exec, nil, nil)

	for _, bad := range []domain.PrincipalRole{"", "admin", domain.RoleApproval, domain.RoleSupervisor} {
		if err := b.AcquireWriteLease("p-1", bad); err == nil {
			t.Fatalf("expected role %q to be rejected for write lease", bad)
		}
	}
	if err := b.AcquireWriteLease("", domain.RoleRuntime); err == nil {
		t.Fatal("expected empty principalID to be rejected")
	}

	if err := b.AcquireWriteLease("mcp-1", domain.RoleMCP); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}
	// Second MCP client conflicts.
	if err := b.AcquireWriteLease("mcp-2", domain.RoleMCP); !errors.Is(err, ErrWriteLeaseConflict) {
		t.Fatalf("expected ErrWriteLeaseConflict, got %v", err)
	}
	// Same ID with mismatched role MUST be rejected.
	_, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-role-mismatch",
		PrincipalID:   "mcp-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if !errors.Is(err, ErrNoWriteLease) {
		t.Fatalf("expected ErrNoWriteLease on role mismatch, got %v", err)
	}
}

func TestServerAuthoritativeRiskFloorAndMoveHold(t *testing.T) {
	exec := &fakeExecutor{}
	var gotPrompt *ApprovalPrompt
	b := newTestBroker(t, exec, nil, func(p ApprovalPrompt) {
		cp := p
		gotPrompt = &cp
	})
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	// Client claims L1 for Move + Hold + ShiftLeft + MouseButton; server MUST elevate to L2 and require approval.
	res, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-hold-move",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action: domain.Action{
			Kind:        domain.ActionMove,
			BaseRisk:    domain.RiskL1LowImpact,
			Keys:        []string{"ShiftLeft"},
			MouseButton: "left",
			Hold:        true,
			Summary:     "Drag selection",
		},
	})
	if err != nil || !res.ApprovalRequired || gotPrompt == nil {
		t.Fatalf("expected hold-move to require approval, got res=%+v prompt=%v err=%v", res, gotPrompt, err)
	}
	if gotPrompt.EffectiveRisk < domain.RiskL2Interactive {
		t.Fatalf("expected server-computed risk >= L2, got %v", gotPrompt.EffectiveRisk)
	}
	if exec.count() != 0 {
		t.Fatal("hold-move must not execute before approval")
	}

	// Unknown action kind MUST fail closed.
	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-unknown-kind",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-2",
		Action:        domain.Action{Kind: domain.ActionKind("shell_exec"), BaseRisk: domain.RiskL0ReadOnly},
	})
	if !errors.Is(err, ErrUnsupportedAction) {
		t.Fatalf("expected ErrUnsupportedAction, got %v", err)
	}
}

func TestApprovalIsolationAndReplayProtection(t *testing.T) {
	exec := &fakeExecutor{}
	var modalOccluding atomic.Bool
	var latestPrompt ApprovalPrompt

	b := newTestBroker(t, exec, func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		var modal *domain.WindowIdentity
		if modalOccluding.Load() {
			modal = &domain.WindowIdentity{WindowID: "modal-1", IsModal: true}
		}
		return domain.ObservationSnapshot{
			ObservationID:      p.ObservationID,
			SessionID:          p.SessionID,
			Epoch:              p.Epoch,
			DisplayRevision:    1,
			TargetRevision:     10,
			TargetRegionDigest: "sha256:abc",
			CapturedAt:         time.Now(),
			ActiveWindow: domain.WindowIdentity{
				WindowID:             "win-1",
				PID:                  42,
				ProcessStartUnixNano: 1000,
				Integrity:            domain.IntegrityMedium,
			},
			TopModalWindow: modal,
		}, nil
	}, func(p ApprovalPrompt) {
		latestPrompt = p
	})

	if err := b.AcquireWriteLease("mcp-claude", domain.RoleMCP); err != nil {
		t.Fatalf("acquire lease: %v", err)
	}

	prop := domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-iso-1",
		PrincipalID:   "mcp-claude",
		PrincipalRole: domain.RoleMCP,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive, Summary: "Click Export"},
	}
	res, err := b.Propose(context.Background(), prop)
	if err != nil || !res.ApprovalRequired || res.ChallengeID == "" {
		t.Fatalf("expected approval required, got res=%+v err=%v", res, err)
	}
	if latestPrompt.ChallengeID != res.ChallengeID || latestPrompt.ChallengeNonce == "" {
		t.Fatalf("expected isolated sink to receive challenge with nonce")
	}

	// Non-approval principal attempting SubmitApproval MUST be rejected.
	if _, err := b.SubmitApproval(context.Background(), ipc.VerifiedPrincipal{
		PrincipalID: "ui-1",
		Role:        domain.RoleUI,
		InstanceGen: 1,
	}, ApprovalSubmission{
		ChallengeID:    latestPrompt.ChallengeID,
		ChallengeNonce: latestPrompt.ChallengeNonce,
		Epoch:          latestPrompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrApprovalRoleRequired) {
		t.Fatalf("expected ErrApprovalRoleRequired, got %v", err)
	}

	// Modal appearing before approval submission MUST reject post-approval execution AND consume challenge.
	modalOccluding.Store(true)
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    latestPrompt.ChallengeID,
		ChallengeNonce: latestPrompt.ChallengeNonce,
		Epoch:          latestPrompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrTargetVerification) {
		t.Fatalf("expected ErrTargetVerification when modal occludes, got %v", err)
	}

	// Replaying consumed challenge after modal clears MUST fail.
	modalOccluding.Store(false)
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    latestPrompt.ChallengeID,
		ChallengeNonce: latestPrompt.ChallengeNonce,
		Epoch:          latestPrompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrInvalidApproval) {
		t.Fatalf("replayed challenge must fail with ErrInvalidApproval, got %v", err)
	}
	if exec.count() != 0 {
		t.Fatal("executor must not have executed")
	}
}

func TestDuplicatePendingActionIDAndMissingActionID(t *testing.T) {
	exec := &fakeExecutor{}
	var promptCount int
	var firstPrompt ApprovalPrompt
	b := newTestBroker(t, exec, nil, func(p ApprovalPrompt) {
		promptCount++
		firstPrompt = p
	})
	if err := b.AcquireWriteLease("rt-1", domain.RoleRuntime); err != nil {
		t.Fatalf("AcquireWriteLease: %v", err)
	}

	// Missing ActionID rejected.
	_, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if !errors.Is(err, ErrMissingActionID) {
		t.Fatalf("expected ErrMissingActionID, got %v", err)
	}

	prop := domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-dup",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive, Summary: "Submit"},
	}
	if _, err := b.Propose(context.Background(), prop); err != nil {
		t.Fatalf("first Propose: %v", err)
	}
	// Second proposal with same ActionID while first is still pending MUST fail.
	if _, err := b.Propose(context.Background(), prop); !errors.Is(err, ErrDuplicateActionID) {
		t.Fatalf("expected ErrDuplicateActionID for duplicate pending action, got %v", err)
	}
	if promptCount != 1 {
		t.Fatalf("expected exactly 1 approval prompt, got %d", promptCount)
	}

	// Approve once -> executes once.
	res, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    firstPrompt.ChallengeID,
		ChallengeNonce: firstPrompt.ChallengeNonce,
		Epoch:          firstPrompt.Epoch,
		Approved:       true,
	})
	if err != nil || res.Outcome != domain.OutcomeVerified || exec.count() != 1 {
		t.Fatalf("expected single verified execution, got res=%+v count=%d err=%v", res, exec.count(), err)
	}
}

func TestApprovalTargetInstanceChanged(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*domain.ObservationSnapshot)
	}{
		{"window_id_changed", func(o *domain.ObservationSnapshot) { o.ActiveWindow.WindowID = "win-2" }},
		{"pid_changed", func(o *domain.ObservationSnapshot) { o.ActiveWindow.PID = 99 }},
		{"proc_start_changed", func(o *domain.ObservationSnapshot) { o.ActiveWindow.ProcessStartUnixNano = 2000 }},
		{"display_rev_changed", func(o *domain.ObservationSnapshot) { o.DisplayRevision = 2 }},
		{"target_rev_changed", func(o *domain.ObservationSnapshot) { o.TargetRevision = 11 }},
		{"region_digest_changed", func(o *domain.ObservationSnapshot) { o.TargetRegionDigest = "sha256:changed" }},
		{"integrity_unknown", func(o *domain.ObservationSnapshot) { o.ActiveWindow.Integrity = domain.IntegrityUnknown }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := &fakeExecutor{}
			var calls atomic.Int32
			var prompt ApprovalPrompt

			b := newTestBroker(t, exec, func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				obs := domain.ObservationSnapshot{
					ObservationID:      p.ObservationID,
					SessionID:          p.SessionID,
					Epoch:              p.Epoch,
					DisplayRevision:    1,
					TargetRevision:     10,
					TargetRegionDigest: "sha256:orig",
					CapturedAt:         time.Now(),
					ActiveWindow: domain.WindowIdentity{
						WindowID:             "win-1",
						PID:                  42,
						ProcessStartUnixNano: 1000,
						Integrity:            domain.IntegrityMedium,
					},
				}
				if calls.Add(1) > 1 {
					tc.mutate(&obs)
				}
				return obs, nil
			}, func(p ApprovalPrompt) { prompt = p })

			_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)
			_, err := b.Propose(context.Background(), domain.ActionProposal{
				SessionID:     "sess-1",
				Epoch:         b.CurrentEpoch(),
				ActionID:      "act-" + tc.name,
				PrincipalID:   "rt-1",
				PrincipalRole: domain.RoleRuntime,
				ObservationID: "obs-1",
				Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive},
			})
			if err != nil {
				t.Fatalf("Propose: %v", err)
			}

			_, err = b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
				ChallengeID:    prompt.ChallengeID,
				ChallengeNonce: prompt.ChallengeNonce,
				Epoch:          prompt.Epoch,
				Approved:       true,
			})
			if !errors.Is(err, ErrTargetVerification) {
				t.Fatalf("%s: expected ErrTargetVerification, got %v", tc.name, err)
			}
			if exec.count() != 0 {
				t.Fatalf("%s: drifted target must not execute", tc.name)
			}
		})
	}
}

func TestApprovalAfterProposalDeadlineAndPolicyChange(t *testing.T) {
	now := time.Now()
	clock := func() time.Time { return now }

	exec := &fakeExecutor{}
	var prompt ApprovalPrompt
	clockVerifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		return domain.ObservationSnapshot{
			ObservationID: p.ObservationID,
			SessionID:     p.SessionID,
			Epoch:         p.Epoch,
			CapturedAt:    clock(),
			ActiveWindow: domain.WindowIdentity{
				WindowID:             "win-1",
				PID:                  42,
				ProcessStartUnixNano: 1000,
				Integrity:            domain.IntegrityMedium,
			},
		}, nil
	}
	b, err := NewSafetyBroker(Config{
		SessionID:    "sess-1",
		Executor:     exec,
		Verifier:     clockVerifier,
		ApprovalSink: func(p ApprovalPrompt) { prompt = p },
		Quiet:        NewQuietPeriodGuardWithClock(QuietPeriodConfig{Pointer: 500 * time.Millisecond}, clock),
		NowFn:        clock,
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	// 1. Deadline expires during approval review -> MUST reject.
	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-deadline",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Deadline:      now.Add(10 * time.Second),
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive},
	})
	if err != nil {
		t.Fatalf("Propose deadline: %v", err)
	}
	now = now.Add(15 * time.Second)
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrInvalidApproval) && !errors.Is(err, ErrDeadlineExpired) {
		t.Fatalf("expected deadline expiry rejection, got %v", err)
	}

	// 2. Policy revision changes during approval -> MUST invalidate old challenge.
	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-pol",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-2",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive},
	})
	if err != nil {
		t.Fatalf("Propose policy: %v", err)
	}
	b.BumpPolicyRevision()
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrInvalidApproval) {
		t.Fatalf("expected ErrInvalidApproval after policy change, got %v", err)
	}

	// 3. Quiet period activated during approval -> MUST reject.
	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-quiet",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-3",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive},
	})
	if err != nil {
		t.Fatalf("Propose quiet: %v", err)
	}
	b.quiet.RecordPointer()
	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
	}); !errors.Is(err, ErrQuietPeriodActive) {
		t.Fatalf("expected ErrQuietPeriodActive after human input during approval, got %v", err)
	}
	if exec.count() != 0 {
		t.Fatal("no action should have executed")
	}
}

func TestApprovalActionImmutable(t *testing.T) {
	exec := &fakeExecutor{}
	var prompt ApprovalPrompt
	b := newTestBroker(t, exec, nil, func(p ApprovalPrompt) { prompt = p })
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	keys := []string{"ControlLeft", "c"}
	prop := domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-immut",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action: domain.Action{
			Kind:     domain.ActionHotkey,
			BaseRisk: domain.RiskL2Interactive,
			Keys:     keys,
			Summary:  "Copy selection",
		},
	}
	if _, err := b.Propose(context.Background(), prop); err != nil {
		t.Fatalf("Propose: %v", err)
	}

	// Mutate caller's slice and struct AFTER proposing.
	keys[1] = "q"
	prop.Action.Text = "malicious"

	if _, err := b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
	}); err != nil {
		t.Fatalf("SubmitApproval: %v", err)
	}

	got := exec.lastAction()
	if !slices.Equal(got.Keys, []string{"ControlLeft", "c"}) {
		t.Fatalf("caller mutated pending approval keys! got %v", got.Keys)
	}
}

func TestTakeoverDuringVerification(t *testing.T) {
	exec := &fakeExecutor{}
	enteredVerifier := make(chan struct{})
	releaseVerifier := make(chan struct{})

	b := newTestBroker(t, exec, func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		close(enteredVerifier)
		<-releaseVerifier
		return domain.ObservationSnapshot{
			ObservationID: p.ObservationID,
			SessionID:     p.SessionID,
			Epoch:         p.Epoch,
			CapturedAt:    time.Now(),
			ActiveWindow: domain.WindowIdentity{
				WindowID:             "win-1",
				PID:                  42,
				ProcessStartUnixNano: 1000,
				Integrity:            domain.IntegrityMedium,
			},
		}, nil
	}, nil)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	done := make(chan error, 1)
	go func() {
		_, err := b.Propose(context.Background(), domain.ActionProposal{
			SessionID:     "sess-1",
			Epoch:         b.CurrentEpoch(),
			ActionID:      "act-takeover-verify",
			PrincipalID:   "rt-1",
			PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-1",
			Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
		})
		done <- err
	}()

	<-enteredVerifier
	timing := b.HandleTakeover(domain.RevokeHumanTakeover, "physical mouse move during verify")
	if timing.NewEpoch <= timing.OldEpoch {
		t.Fatal("HandleTakeover must advance epoch")
	}
	close(releaseVerifier)

	err := <-done
	if !errors.Is(err, ErrStaleEpoch) && !errors.Is(err, ErrQuietPeriodActive) {
		t.Fatalf("expected stale epoch / quiet rejection after takeover during verify, got %v", err)
	}
	if exec.count() != 0 {
		t.Fatal("executor MUST NEVER run after takeover revoked epoch")
	}
}

func TestLedgerPersistenceFailureAndReleaseFailureRetainsOwnership(t *testing.T) {
	// 1. Persistence failure MUST block Hold action before OS execution.
	dirAsFile := t.TempDir() // snapshotPath points to existing directory -> persistLocked fails
	exec := &fakeExecutor{}
	var prompt ApprovalPrompt
	b, err := NewSafetyBroker(Config{
		SessionID:    "sess-1",
		Executor:     exec,
		Ledger:       NewInputLedger("sess-1", 1, dirAsFile),
		Verifier:     defaultVerifier(domain.ObservationSnapshot{}),
		ApprovalSink: func(p ApprovalPrompt) { prompt = p },
		Quiet:        NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	_, err = b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-persist-fail",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action: domain.Action{
			Kind:        domain.ActionMove,
			Keys:        []string{"ShiftLeft"},
			MouseButton: "left",
			Hold:        true,
		},
	})
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	_, err = b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
	})
	if err == nil {
		t.Fatal("expected persistence failure to fail closed")
	}
	if exec.count() != 0 {
		t.Fatal("executor must not run when ledger persistence fails")
	}

	// 2. Release failure or nil releaser MUST retain ownership in ledger and persisted snapshot.
	snapPath := filepath.Join(t.TempDir(), "ledger.json")
	ledger := NewInputLedger("sess-1", 1, snapPath)
	if err := ledger.MarkKeyDown(1, "ShiftLeft"); err != nil {
		t.Fatalf("MarkKeyDown: %v", err)
	}
	if err := ledger.MarkButtonDown(1, "left"); err != nil {
		t.Fatalf("MarkButtonDown: %v", err)
	}

	// Nil releasers MUST fail and retain both entries.
	if err := ledger.ReleaseOwned(2, nil, nil); err == nil {
		t.Fatal("expected error when releasers are nil")
	}
	snap, err := ReadSnapshotForSession(snapPath, "sess-1")
	if err != nil {
		t.Fatalf("ReadSnapshotForSession: %v", err)
	}
	if !slices.Equal(snap.OwnedKeys, []string{"ShiftLeft"}) || !slices.Equal(snap.OwnedButtons, []string{"left"}) {
		t.Fatalf("expected entries retained on nil releaser, got keys=%v btns=%v", snap.OwnedKeys, snap.OwnedButtons)
	}

	// Partial failure: button succeeds, key fails -> button removed, key retained.
	releaseErr := errors.New("os release failed")
	err = ledger.ReleaseOwned(3, func(string) error { return releaseErr }, func(string) error { return nil })
	if !errors.Is(err, releaseErr) {
		t.Fatalf("expected joined release error, got %v", err)
	}
	snap, err = ReadSnapshotForSession(snapPath, "sess-1")
	if err != nil {
		t.Fatalf("ReadSnapshotForSession: %v", err)
	}
	if !slices.Equal(snap.OwnedKeys, []string{"ShiftLeft"}) || len(snap.OwnedButtons) != 0 {
		t.Fatalf("expected ShiftLeft retained and left cleared, got keys=%v btns=%v", snap.OwnedKeys, snap.OwnedButtons)
	}

	// Verify ReadSnapshot rejects oversized / invalid / wrong-session files.
	if _, err := ReadSnapshotForSession(snapPath, "wrong-session"); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("expected ErrInvalidSnapshot on wrong session, got %v", err)
	}
	badPath := filepath.Join(t.TempDir(), "bad.json")
	_ = os.WriteFile(badPath, []byte(`{"version":1,"session_id":"sess-1","unknown_field":true}`), 0o600)
	if _, err := ReadSnapshot(badPath); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("expected ErrInvalidSnapshot on unknown JSON field, got %v", err)
	}
}

func TestTakeoverDuringExecutionCancelsAndSerializesCleanup(t *testing.T) {
	inExecute := make(chan struct{})
	execCanceled := make(chan struct{})
	var activeOps atomic.Int32
	var overlapDetected atomic.Bool

	exec := &fakeExecutor{
		executeFn: func(ctx context.Context, _ domain.Action) (domain.Outcome, error) {
			if activeOps.Add(1) > 1 {
				overlapDetected.Store(true)
			}
			defer activeOps.Add(-1)
			close(inExecute)
			<-ctx.Done()
			close(execCanceled)
			return domain.OutcomeSubmitted, ctx.Err()
		},
		releaseKeyFn: func(_ string) error {
			if activeOps.Add(1) > 1 {
				overlapDetected.Store(true)
			}
			defer activeOps.Add(-1)
			return nil
		},
		releaseBtnFn: func(_ string) error {
			if activeOps.Add(1) > 1 {
				overlapDetected.Store(true)
			}
			defer activeOps.Add(-1)
			return nil
		},
	}

	var prompt ApprovalPrompt
	snapPath := filepath.Join(t.TempDir(), "ledger.json")
	b, err := NewSafetyBroker(Config{
		SessionID:    "sess-1",
		Executor:     exec,
		Ledger:       NewInputLedger("sess-1", 1, snapPath),
		Verifier:     defaultVerifier(domain.ObservationSnapshot{}),
		ApprovalSink: func(p ApprovalPrompt) { prompt = p },
		Quiet:        NewQuietPeriodGuard(QuietPeriodConfig{}),
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-hold-cancel",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action: domain.Action{
			Kind:        domain.ActionMove,
			Keys:        []string{"ShiftLeft"},
			MouseButton: "left",
			Hold:        true,
		},
	}); err != nil {
		t.Fatalf("Propose: %v", err)
	}

	done := make(chan struct{})
	go func() {
		_, _ = b.SubmitApproval(context.Background(), approverPrincipal(), ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
		})
		close(done)
	}()

	<-inExecute
	timing := b.HandleTakeover(domain.RevokeHumanTakeover, "esc pressed during drag")
	<-execCanceled
	<-done

	if timing.CleanupErr != nil {
		t.Fatalf("unexpected CleanupErr: %v", timing.CleanupErr)
	}
	if overlapDetected.Load() {
		t.Fatal("cleanup overlapped with OS Execute")
	}
	if !slices.Equal(exec.releasedKeys, []string{"ShiftLeft"}) || !slices.Equal(exec.releasedButtons, []string{"left"}) {
		t.Fatalf("expected app-owned ShiftLeft & left released, got keys=%v btns=%v", exec.releasedKeys, exec.releasedButtons)
	}
}

func TestConcurrentTakeoverAndDispatch(t *testing.T) {
	exec := &fakeExecutor{}
	b := newTestBroker(t, exec, nil, nil)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, _ = b.Propose(context.Background(), domain.ActionProposal{
					SessionID:     "sess-1",
					Epoch:         b.CurrentEpoch(),
					ActionID:      "act-race-" + string(rune('a'+worker)) + "-" + string(rune('a'+j)),
					PrincipalID:   "rt-1",
					PrincipalRole: domain.RoleRuntime,
					ObservationID: "obs",
					Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
				})
			}
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			b.HandleTakeover(domain.RevokeHumanTakeover, "concurrent takeover")
		}
	}()
	wg.Wait()
}

func TestUnknownIrreversibleDeduplication(t *testing.T) {
	exec := &fakeExecutor{
		executeFn: func(_ context.Context, _ domain.Action) (domain.Outcome, error) {
			return domain.OutcomeUnknown, errors.New("timeout waiting for os ack")
		},
	}
	var prompt ApprovalPrompt
	b, err := NewSafetyBroker(Config{
		SessionID:         "sess-1",
		Executor:          exec,
		Verifier:          defaultVerifier(domain.ObservationSnapshot{}),
		ApprovalSink:      func(p ApprovalPrompt) { prompt = p },
		Quiet:             NewQuietPeriodGuard(QuietPeriodConfig{}),
		RelaxedApproval:   true,
		MaxTrackedActions: 2,
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)
	_ = b.AcquireWriteLease("rt-1", domain.RoleRuntime)

	// Submit an irreversible L2 action that returns OutcomeUnknown.
	res, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-irrev-unknown",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-1",
		Action: domain.Action{
			Kind:         domain.ActionClick,
			BaseRisk:     domain.RiskL2Interactive,
			Irreversible: true,
			Summary:      "Send message",
		},
	})
	// v0.3.2: Irreversible + "Send message" triggers the non-bypassable hard floor even under RelaxedApproval.
	if !res.ApprovalRequired || prompt.ChallengeID == "" || err != nil {
		t.Fatalf("expected hard-floor approval challenge for irreversible send action, got res=%+v err=%v", res, err)
	}
	res, err = b.SubmitApproval(context.Background(), ipc.VerifiedPrincipal{
		PrincipalID: "approval-ui-1",
		Role:        domain.RoleApproval,
	}, ApprovalSubmission{
		ChallengeID:    prompt.ChallengeID,
		ChallengeNonce: prompt.ChallengeNonce,
		Epoch:          prompt.Epoch,
		Approved:       true,
		SubmittedAt:    time.Now(),
	})
	if res.Outcome != domain.OutcomeUnknown || err == nil {
		t.Fatalf("expected OutcomeUnknown after approval dispatch, got res=%+v err=%v", res, err)
	}

	// Retrying the same ActionID MUST always be rejected.
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-irrev-unknown",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-2",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive, Irreversible: true},
	}); !errors.Is(err, ErrDuplicateActionID) {
		t.Fatalf("expected ErrDuplicateActionID for OutcomeUnknown irreversible action, got %v", err)
	}

	// Conservative mode hands irreversible L3 actions back to the human user.
	b.SetConservativeMode(true)
	if _, err := b.Propose(context.Background(), domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-l3-irrev",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ObservationID: "obs-3",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL3HighRisk, Irreversible: true},
	}); !errors.Is(err, ErrHumanManualRequired) {
		t.Fatalf("expected ErrHumanManualRequired, got %v", err)
	}
}

func TestVerifiedPrincipalReconnectCannotInheritStaleLease(t *testing.T) {
	exec := &fakeExecutor{}
	b := newTestBroker(t, exec, nil, nil)

	p1 := ipc.VerifiedPrincipal{PrincipalID: "mcp-claude", Role: domain.RoleMCP, InstanceGen: 1}
	p2 := ipc.VerifiedPrincipal{PrincipalID: "mcp-claude", Role: domain.RoleMCP, InstanceGen: 2}

	if err := b.AcquireWriteLeaseForPrincipal(p1); err != nil {
		t.Fatalf("AcquireWriteLeaseForPrincipal p1: %v", err)
	}
	// Reconnected instance with same name but new InstanceGen MUST NOT inherit p1's lease.
	_, err := b.ProposeVerified(context.Background(), p2, domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-reconn",
		ObservationID: "obs-1",
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if !errors.Is(err, ErrNoWriteLease) {
		t.Fatalf("expected ErrNoWriteLease for reconnected principal instance, got %v", err)
	}

	// Spoofed PrincipalID in proposal is overwritten by verified caller p1.
	res, err := b.ProposeVerified(context.Background(), p1, domain.ActionProposal{
		SessionID:     "sess-1",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-verified-ok",
		PrincipalID:   "spoofed-other",
		PrincipalRole: domain.RoleApproval,
		ObservationID: "obs-2",
		Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	})
	if err != nil || res.Outcome != domain.OutcomeVerified {
		t.Fatalf("expected ProposeVerified for p1 to succeed, got res=%+v err=%v", res, err)
	}
}
