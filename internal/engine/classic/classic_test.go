package classic_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/classic"
	"github.com/web-casa/divemakeup/internal/ports"
)

type fakeObserver struct {
	calls atomic.Int32
	snap  func(call int) domain.ObservationSnapshot
}

func (o *fakeObserver) Displays(context.Context) ([]domain.DisplayInfo, error) { return nil, nil }
func (o *fakeObserver) ActiveWindow(context.Context, int) (domain.WindowIdentity, error) {
	return domain.WindowIdentity{}, nil
}
func (o *fakeObserver) Capture(_ context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	n := int(o.calls.Add(1))
	s := o.snap(n)
	s.SessionID = req.SessionID
	s.Epoch = req.Epoch
	return s, nil
}

type fakeProposer struct {
	calls atomic.Int32
	fn    func(p domain.ActionProposal) (domain.ActionResult, error)
}

func (p *fakeProposer) Propose(_ context.Context, prop domain.ActionProposal) (domain.ActionResult, error) {
	p.calls.Add(1)
	return p.fn(prop)
}

type fakePlanner struct {
	calls atomic.Int32
	fn    func(req classic.PlanRequest) (classic.PlanDecision, error)
}

func (p *fakePlanner) Name() string { return "fake" }
func (p *fakePlanner) Plan(_ context.Context, req classic.PlanRequest) (classic.PlanDecision, error) {
	p.calls.Add(1)
	return p.fn(req)
}

type fakeStepStore struct {
	pendingCalls  int
	finalizeCalls int
	pendingErr    error
	lastOutcome   domain.Outcome
	lastVerified  bool
}

func (s *fakeStepStore) RecordPendingStep(_ context.Context, _ classic.PendingStepIntent) error {
	s.pendingCalls++
	return s.pendingErr
}
func (s *fakeStepStore) FinalizeStep(_ context.Context, _, _ string, outcome domain.Outcome, verified bool, _ float64) error {
	s.finalizeCalls++
	s.lastOutcome = outcome
	s.lastVerified = verified
	return nil
}

func cleanObs(id string) domain.ObservationSnapshot {
	return domain.ObservationSnapshot{
		ObservationID: id,
		CapturedAt:    time.Now(),
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "win-editor",
			PID:                  123,
			ProcessStartUnixNano: 1,
			AppID:                "com.example.editor",
			Title:                "Notes",
			Integrity:            domain.IntegrityMedium,
			Bounds:               domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
		},
	}
}

func TestOpenAIAndAnthropicPlannersHardeningAndParsing(t *testing.T) {
	// 1. Reject insecure non-loopback HTTP endpoints for both planners (Codex P1-4).
	if _, err := classic.NewOpenAICompatPlanner(classic.OpenAICompatConfig{
		Endpoint: "http://evil.example.com/v1/chat/completions",
		Model:    "deepseek-v4.1-flash",
	}); err == nil {
		t.Fatal("expected non-loopback HTTP rejection for OpenAI planner")
	}
	if _, err := classic.NewAnthropicCompatPlanner(classic.AnthropicCompatConfig{
		Endpoint: "http://evil.example.com/v1/messages",
		Model:    "claude-sonnet-4-5",
		APIKey:   "sk-ant-test",
	}); err == nil {
		t.Fatal("expected non-loopback HTTP rejection for Anthropic planner")
	}

	// 2. OpenAI-compatible mock server returns JSON action cleanly.
	oaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-opencode-session") != "test-sess" {
			http.Error(w, "missing header", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{
					"content": `{"done":false,"summary":"click save","action":{"kind":"click","x":120,"y":240,"summary":"click save"}}`,
				}},
			},
		})
	}))
	defer oaSrv.Close()

	oa, err := classic.NewOpenAICompatPlanner(classic.OpenAICompatConfig{
		Endpoint:     oaSrv.URL,
		Model:        "deepseek-v4.1-flash",
		APIKey:       "test-key",
		ExtraHeaders: map[string]string{"x-opencode-session": "test-sess"},
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatPlanner: %v", err)
	}
	defer oa.Close()
	dec, err := oa.Plan(context.Background(), classic.PlanRequest{
		TaskID:      "t1",
		Prompt:      "save file",
		StepSeq:     1,
		Observation: cleanObs("obs-1"),
	})
	if err != nil || dec.Done || dec.Action == nil || dec.Action.Kind != domain.ActionClick || dec.Action.TargetPoint.X != 120 {
		t.Fatalf("unexpected OpenAI plan decision: dec=%+v err=%v", dec, err)
	}

	// 3. Anthropic mock server returns structured tool_use cleanly.
	antSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "ant-key" || r.Header.Get("anthropic-version") == "" {
			http.Error(w, "missing anthropic headers", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": "Clicking export"},
				{"type": "tool_use", "id": "tu_1", "name": "desktop_action", "input": map[string]any{
					"kind": "move", "x": 300, "y": 400, "summary": "hover export",
				}},
			},
		})
	}))
	defer antSrv.Close()

	ant, err := classic.NewAnthropicCompatPlanner(classic.AnthropicCompatConfig{
		Endpoint: antSrv.URL,
		Model:    "claude-sonnet-4-5",
		APIKey:   "ant-key",
	})
	if err != nil {
		t.Fatalf("NewAnthropicCompatPlanner: %v", err)
	}
	defer ant.Close()
	adec, err := ant.Plan(context.Background(), classic.PlanRequest{
		TaskID:      "t1",
		Prompt:      "hover export",
		StepSeq:     1,
		Observation: cleanObs("obs-2"),
	})
	if err != nil || adec.Done || adec.Action == nil || adec.Action.Kind != domain.ActionMove || adec.Action.TargetPoint.Y != 400 {
		t.Fatalf("unexpected Anthropic plan decision: dec=%+v err=%v", adec, err)
	}

	// 4. Redirect rejection parity check.
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com", http.StatusFound)
	}))
	defer redirSrv.Close()
	antRedir, _ := classic.NewAnthropicCompatPlanner(classic.AnthropicCompatConfig{
		Endpoint: redirSrv.URL,
		Model:    "claude-sonnet-4-5",
		APIKey:   "ant-key",
	})
	if _, err := antRedir.Plan(context.Background(), classic.PlanRequest{TaskID: "t", Prompt: "x", StepSeq: 1, Observation: cleanObs("o")}); err == nil || !strings.Contains(err.Error(), "HTTP 302") {
		t.Fatalf("expected HTTP 302 redirect rejection, got %v", err)
	}
}

func TestClassicEngineDuplicateProtectionVerificationAndPrivacyGates(t *testing.T) {
	ctx := context.Background()

	// Case A: Happy path with OutcomeSubmitted + fresh PostVerifier -> advances to step 2 -> Completed.
	obs := &fakeObserver{snap: func(n int) domain.ObservationSnapshot { return cleanObs("obs") }}
	prop := &fakeProposer{fn: func(p domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeSubmitted}, nil
	}}
	plan := &fakePlanner{fn: func(req classic.PlanRequest) (classic.PlanDecision, error) {
		if req.StepSeq == 1 {
			return classic.PlanDecision{Action: &domain.Action{Kind: domain.ActionMove, TargetPoint: domain.Point{X: 50, Y: 50}, Summary: "move"}}, nil
		}
		return classic.PlanDecision{Done: true, Summary: "all done"}, nil
	}}
	steps := &fakeStepStore{}
	eng, err := classic.NewEngine(classic.Config{
		SessionID:        "sess-1",
		PrincipalID:      "rt-1",
		ShareMode:        domain.ShareFollowActive,
		Observer:         obs,
		Proposer:         prop,
		Planner:          plan,
		Steps:            steps,
		ExclusionHealthy: func() bool { return true },
		PostVerifier: func(_ context.Context, _, _ domain.ObservationSnapshot, _ domain.Action) (bool, string) {
			return true, "ok"
		},
	})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	rr, err := eng.Run(ctx, "task-ok", "move and finish", 1)
	if err != nil || rr.Status != classic.RunCompleted || steps.pendingCalls != 1 || !steps.lastVerified {
		t.Fatalf("unexpected happy path result: rr=%+v err=%v steps=%+v", rr, err, steps)
	}

	// Case B (Codex P0-2): OutcomeSubmitted WITHOUT confirmed postcondition -> PAUSES cleanly (never retries!).
	prop2 := &fakeProposer{fn: func(p domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeSubmitted}, nil
	}}
	engUnverified, _ := classic.NewEngine(classic.Config{
		SessionID: "sess-1",
		ShareMode: domain.ShareFollowActive,
		Observer:  obs,
		Proposer:  prop2,
		Planner:   plan,
		PostVerifier: func(_ context.Context, _, _ domain.ObservationSnapshot, _ domain.Action) (bool, string) {
			return false, "no UI change"
		},
	})
	rr2, err := engUnverified.Run(ctx, "task-unver", "click", 1)
	if err != nil || rr2.Status != classic.RunPausedUnverified || prop2.calls.Load() != 1 {
		t.Fatalf("expected clean pause on unverified submitted action with 1 call, got rr=%+v err=%v calls=%d", rr2, err, prop2.calls.Load())
	}

	// Case C (Codex P0-2): Pre-dispatch RecordPendingStep fails -> Proposer MUST be called ZERO times!
	prop3 := &fakeProposer{fn: func(p domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{Outcome: domain.OutcomeVerified}, nil
	}}
	engDup, _ := classic.NewEngine(classic.Config{
		SessionID: "sess-1",
		ShareMode: domain.ShareFollowActive,
		Observer:  obs,
		Proposer:  prop3,
		Planner:   plan,
		Steps:     &fakeStepStore{pendingErr: errors.New("duplicate action_id")},
	})
	rr3, err := engDup.Run(ctx, "task-dup", "click", 1)
	if err == nil || rr3.Status != classic.RunPausedUnknown || prop3.calls.Load() != 0 {
		t.Fatalf("expected abort before dispatch on pending persistence error, got rr=%+v err=%v calls=%d", rr3, err, prop3.calls.Load())
	}

	// Case D (Codex P1-4): Unhealthy capture exclusion OR SensitiveApp blocks cloud Planner upload completely!
	planBlocked := &fakePlanner{fn: func(req classic.PlanRequest) (classic.PlanDecision, error) {
		return classic.PlanDecision{Done: true}, nil
	}}
	engExcl, _ := classic.NewEngine(classic.Config{
		SessionID:        "sess-1",
		ShareMode:        domain.ShareFollowActive,
		Observer:         obs,
		Proposer:         prop3,
		Planner:          planBlocked,
		ExclusionHealthy: func() bool { return false },
	})
	rr4, err := engExcl.Run(ctx, "task-excl", "read", 1)
	if err == nil || rr4.Status != classic.RunPausedPrivacy || planBlocked.calls.Load() != 0 {
		t.Fatalf("expected privacy pause with 0 planner calls when exclusion unhealthy, got rr=%+v calls=%d", rr4, planBlocked.calls.Load())
	}

	sensObs := &fakeObserver{snap: func(int) domain.ObservationSnapshot {
		s := cleanObs("sens")
		s.ActiveWindow.SensitiveApp = true
		return s
	}}
	engSens, _ := classic.NewEngine(classic.Config{
		SessionID: "sess-1",
		ShareMode: domain.ShareFollowActive,
		Observer:  sensObs,
		Proposer:  prop3,
		Planner:   planBlocked,
	})
	rr5, err := engSens.Run(ctx, "task-sens", "read", 1)
	if err == nil || rr5.Status != classic.RunPausedPrivacy || planBlocked.calls.Load() != 0 {
		t.Fatalf("expected privacy pause with 0 planner calls for SensitiveApp, got rr=%+v calls=%d", rr5, planBlocked.calls.Load())
	}

	// Case E: ApprovalRequired pauses cleanly and surfaces ChallengeID without retrying.
	propApp := &fakeProposer{fn: func(p domain.ActionProposal) (domain.ActionResult, error) {
		return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeNotStarted, ApprovalRequired: true, ChallengeID: "ch-99"}, nil
	}}
	engApp, _ := classic.NewEngine(classic.Config{
		SessionID: "sess-1",
		ShareMode: domain.ShareFollowActive,
		Observer:  obs,
		Proposer:  propApp,
		Planner:   plan,
	})
	rr6, err := engApp.Run(ctx, "task-app", "click", 1)
	if err != nil || rr6.Status != classic.RunPausedApproval || rr6.ChallengeID != "ch-99" || propApp.calls.Load() != 1 {
		t.Fatalf("expected RunPausedApproval with ch-99, got rr=%+v err=%v", rr6, err)
	}

	// Case F (Codex P2-3 & ZCode P2-2): FinalizeStep error MUST pause immediately (RunPausedUnknown).
	failFinSteps := &fakeStepStore{}
	engFinErr, _ := classic.NewEngine(classic.Config{
		SessionID: "sess-1",
		ShareMode: domain.ShareFollowActive,
		Observer:  obs,
		Proposer: &fakeProposer{fn: func(p domain.ActionProposal) (domain.ActionResult, error) {
			return domain.ActionResult{Outcome: domain.OutcomeVerified}, nil
		}},
		Planner: plan,
		Steps:   &failingFinalizeStepStore{fakeStepStore: failFinSteps},
	})
	rr7, err := engFinErr.Run(ctx, "task-finerr", "move", 1)
	if err == nil || rr7.Status != classic.RunPausedUnknown {
		t.Fatalf("expected RunPausedUnknown on FinalizeStep failure, got rr=%+v err=%v", rr7, err)
	}

	// Case G (ZCode P2-1): Reaching MaxSteps cleanly returns RunPausedMaxSteps (not RunPausedUnverified).
	neverDone := &fakePlanner{fn: func(req classic.PlanRequest) (classic.PlanDecision, error) {
		return classic.PlanDecision{Action: &domain.Action{Kind: domain.ActionMove, TargetPoint: domain.Point{X: 10, Y: 10}}}, nil
	}}
	engMax, _ := classic.NewEngine(classic.Config{
		SessionID: "sess-1",
		ShareMode: domain.ShareFollowActive,
		MaxSteps:  2,
		Observer:  obs,
		Proposer: &fakeProposer{fn: func(p domain.ActionProposal) (domain.ActionResult, error) {
			return domain.ActionResult{Outcome: domain.OutcomeVerified}, nil
		}},
		Planner: neverDone,
	})
	rr8, err := engMax.Run(ctx, "task-max", "loop", 1)
	if err != nil || rr8.Status != classic.RunPausedMaxSteps || rr8.StepsRun != 2 {
		t.Fatalf("expected RunPausedMaxSteps after 2 steps, got rr=%+v err=%v", rr8, err)
	}

	// Case H (ZCode P2-7): Epoch revocation before post-action verification stops immediately (RunStoppedEpoch).
	ep := domain.NewEpochController()
	startEp := ep.Current()
	engRevoke, _ := classic.NewEngine(classic.Config{
		SessionID: "sess-1",
		ShareMode: domain.ShareFollowActive,
		Epochs:    ep,
		Observer:  obs,
		Planner:   neverDone,
		Proposer: &fakeProposer{fn: func(p domain.ActionProposal) (domain.ActionResult, error) {
			ep.Revoke(domain.RevokeHumanTakeover, "user grabbed mouse")
			return domain.ActionResult{ActionID: p.ActionID, Epoch: p.Epoch, Outcome: domain.OutcomeSubmitted}, nil
		}},
		PostVerifier: func(_ context.Context, _, _ domain.ObservationSnapshot, _ domain.Action) (bool, string) {
			t.Fatal("PostVerifier must NOT run after epoch revocation")
			return false, ""
		},
	})
	rr9, err := engRevoke.Run(ctx, "task-rev", "click", startEp)
	if err != nil || rr9.Status != classic.RunStoppedEpoch {
		t.Fatalf("expected RunStoppedEpoch when epoch revoked before post-verify, got rr=%+v err=%v", rr9, err)
	}
}

type failingFinalizeStepStore struct {
	*fakeStepStore
}

func (f *failingFinalizeStepStore) FinalizeStep(context.Context, string, string, domain.Outcome, bool, float64) error {
	return errors.New("sqlite finalize IO error")
}

func TestPlannerCloseSingleLineFenceAndHeaderProtection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer real-key" {
			http.Error(w, "auth header overwritten", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": "```{\"done\":true,\"summary\":\"single line\"}```"}},
			},
		})
	}))
	defer srv.Close()

	oa, err := classic.NewOpenAICompatPlanner(classic.OpenAICompatConfig{
		Endpoint:     srv.URL,
		Model:        "deepseek-v4.1-flash",
		APIKey:       "real-key",
		ExtraHeaders: map[string]string{"authorization": "Bearer spoofed"},
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatPlanner: %v", err)
	}
	dec, err := oa.Plan(context.Background(), classic.PlanRequest{TaskID: "t", Prompt: "x", StepSeq: 1, Observation: cleanObs("o")})
	if err != nil || !dec.Done || dec.Summary != "single line" {
		t.Fatalf("single-line fence or auth protection failed: dec=%+v err=%v", dec, err)
	}
	oa.Close()
	if _, err := oa.Plan(context.Background(), classic.PlanRequest{TaskID: "t", Prompt: "x", StepSeq: 1, Observation: cleanObs("o")}); err == nil {
		t.Fatal("expected error when calling Plan after Close()")
	}
}
