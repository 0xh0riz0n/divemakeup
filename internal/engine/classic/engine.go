package classic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

const defaultMaxSteps = 12

// RunStatus classifies the terminal or paused state of a Classic Engine execution run.
type RunStatus string

const (
	RunCompleted        RunStatus = "completed"
	RunPausedApproval   RunStatus = "paused_approval"
	RunPausedUnverified RunStatus = "paused_unverified"
	RunPausedMaxSteps   RunStatus = "paused_max_steps"
	RunPausedUnknown    RunStatus = "paused_unknown"
	RunPausedPrivacy    RunStatus = "paused_privacy_or_exclusion"
	RunPausedRejected   RunStatus = "paused_rejected"
	RunStoppedEpoch     RunStatus = "stopped_epoch"
	RunFailed           RunStatus = "failed"
)

// PendingStepIntent is persisted BEFORE calling ActionProposer.Propose (Codex P0-2).
type PendingStepIntent struct {
	TaskID     string
	Seq        int
	ActionID   string
	Epoch      uint64
	ActionKind string
	Summary    string
}

// StepPersistence records step intents and post-dispatch verification status without coupling
// internal/engine/classic to internal/store or internal/broker (Codex P0-2 & P1-6).
type StepPersistence interface {
	RecordPendingStep(ctx context.Context, intent PendingStepIntent) error
	FinalizeStep(ctx context.Context, taskID, actionID string, outcome domain.Outcome, verified bool, latencyMS float64) error
}

// PostVerifier evaluates whether a freshly captured post-action observation confirms the intended
// effect of an OutcomeSubmitted OS action (Codex P0-2 & P1-1).
type PostVerifier func(ctx context.Context, before, after domain.ObservationSnapshot, act domain.Action) (verified bool, detail string)

// Config configures a pure-Go Classic discrete observe->plan->propose->verify engine.
type Config struct {
	SessionID            string
	PrincipalID          string
	PrincipalRole        domain.PrincipalRole
	ShareMode            domain.ShareMode
	AuthorizedDisplayIDs []string
	StartSeq             int // Optional starting logical step sequence (default 1; advances on explicit resume).
	MaxSteps             int
	Observer             ports.Observer
	Proposer             ports.ActionProposer
	Planner              Planner
	Decider              decision.Engine
	Steps                StepPersistence
	PostVerifier         PostVerifier
	ExclusionHealthy     func() bool
	Epochs               *domain.EpochController
	EpochCheck           func(expectedEpoch uint64) bool // Optional remote broker epoch check (Codex P1-7).
	Clocks               *telemetry.SixClockTracker
	GroundingMode        string
	VLMGrounder          grounding.VLMResolver
	AXElementsFn         func(ctx context.Context, pid int) []grounding.Element
}

// RunResult summarizes a completed or safely paused Classic Engine run.
type RunResult struct {
	TaskID      string
	Status      RunStatus
	StepsRun    int
	Summary     string
	ChallengeID string
	Detail      string
	Transcript  []StepTranscript
}

// Engine executes bounded discrete Computer Use loops strictly through SafetyBroker's
// ports.ActionProposer interface — NEVER holding direct OS input handles or SQLite handles.
type Engine struct {
	cfg Config
}

// NewEngine validates required components and creates a fail-closed Classic Engine.
func NewEngine(cfg Config) (*Engine, error) {
	if strings.TrimSpace(cfg.SessionID) == "" {
		return nil, errors.New("classic: SessionID is required")
	}
	if cfg.Observer == nil {
		return nil, errors.New("classic: Observer is required")
	}
	if cfg.Proposer == nil {
		return nil, errors.New("classic: ActionProposer is required")
	}
	if cfg.Planner == nil {
		return nil, errors.New("classic: Planner is required")
	}
	if cfg.Decider == nil {
		cfg.Decider = decision.NewLocalDecider()
	}
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = defaultMaxSteps
	}
	if cfg.StartSeq <= 0 {
		cfg.StartSeq = 1
	}
	if cfg.PrincipalRole == "" {
		cfg.PrincipalRole = domain.RoleRuntime
	}
	return &Engine{cfg: cfg}, nil
}

func (e *Engine) currentEpoch(fallback uint64) uint64 {
	if e.cfg.Epochs != nil {
		return e.cfg.Epochs.Current()
	}
	return fallback
}

func (e *Engine) epochValid(epoch uint64) bool {
	if e.cfg.Epochs != nil && !e.cfg.Epochs.IsValid(epoch) {
		return false
	}
	if e.cfg.EpochCheck != nil && !e.cfg.EpochCheck(epoch) {
		return false
	}
	return true
}

func (e *Engine) captureSafeObservation(ctx context.Context, epoch uint64) (domain.ObservationSnapshot, error) {
	// Codex P1-4 & P1-7: refuse capture/upload whenever ShareMode is disabled, display scope is empty
	// for pinned modes, or capture-side self-exclusion health is unverified.
	if e.cfg.ShareMode == domain.ShareDisabled {
		return domain.ObservationSnapshot{}, errors.New("classic: screen sharing disabled (fail-closed)")
	}
	if (e.cfg.ShareMode == domain.SharePinnedDisplay || e.cfg.ShareMode == domain.ShareExplicitDisplays) &&
		len(e.cfg.AuthorizedDisplayIDs) == 0 {
		return domain.ObservationSnapshot{}, errors.New("classic: authorized display IDs required for pinned/explicit share mode")
	}
	if e.cfg.ExclusionHealthy != nil && !e.cfg.ExclusionHealthy() {
		return domain.ObservationSnapshot{}, errors.New("classic: capture self-exclusion unverified (fail-closed)")
	}

	snap, err := e.cfg.Observer.Capture(ctx, ports.CaptureRequest{
		SessionID:            e.cfg.SessionID,
		Epoch:                epoch,
		ShareMode:            e.cfg.ShareMode,
		AuthorizedDisplayIDs: e.cfg.AuthorizedDisplayIDs,
	})
	if err != nil {
		return domain.ObservationSnapshot{}, err
	}
	// Re-check ExclusionHealthy after capture in case Capture updated the live exclusion state machine (ZCode P1-2).
	if e.cfg.ExclusionHealthy != nil && !e.cfg.ExclusionHealthy() {
		return domain.ObservationSnapshot{}, errors.New("classic: capture self-exclusion degraded during frame capture (fail-closed)")
	}
	// Never transmit self-polluted, secure-input, sensitive-app, or elevated/unknown UIPI observations to models.
	if snap.SelfPolluted {
		return domain.ObservationSnapshot{}, errors.New("classic: self-polluted capture frame blocked from model upload")
	}
	if snap.ActiveWindow.IsSecureInput || snap.ActiveWindow.SensitiveApp {
		return domain.ObservationSnapshot{}, errors.New("classic: sensitive app or secure input blocked from model upload")
	}
	if snap.ActiveWindow.Integrity == domain.IntegrityUnknown || snap.ActiveWindow.Integrity >= domain.IntegrityHigh {
		return domain.ObservationSnapshot{}, errors.New("classic: unknown or elevated UIPI target blocked from model upload")
	}
	return snap, nil
}

// Run executes up to cfg.MaxSteps bounded iterations for taskID starting at startEpoch.
// It NEVER auto-retries OutcomeSubmitted (without fresh verification), OutcomeUnknown,
// ApprovalRequired, persistence failures, or epoch revocations (Codex P0-2, P1-2, P2-3).
func (e *Engine) Run(ctx context.Context, taskID, prompt string, startEpoch uint64) (RunResult, error) {
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(prompt) == "" {
		return RunResult{TaskID: taskID, Status: RunFailed}, errors.New("classic: taskID and prompt are required")
	}
	if startEpoch == 0 {
		startEpoch = e.currentEpoch(1)
	}
	res := RunResult{TaskID: taskID}

	for iter := 0; iter < e.cfg.MaxSteps; iter++ {
		seq := e.cfg.StartSeq + iter
		if err := ctx.Err(); err != nil {
			res.Status = RunStoppedEpoch
			res.Detail = err.Error()
			return res, err
		}
		if !e.epochValid(startEpoch) {
			res.Status = RunStoppedEpoch
			res.Detail = "execution epoch revoked before observation"
			return res, nil
		}

		// 1. Privacy & ExclusionHealth gated observation.
		tObs := time.Now()
		before, err := e.captureSafeObservation(ctx, startEpoch)
		if e.cfg.Clocks != nil {
			e.cfg.Clocks.Record(telemetry.ClockObs, time.Since(tObs))
		}
		if err != nil {
			res.Status = RunPausedPrivacy
			res.Detail = err.Error()
			return res, err
		}
		if before.ObservationID == "" {
			before.ObservationID = fmt.Sprintf("%s-obs-%03d", taskID, seq)
		}

		// 2. Discrete model planning call (never sees secrets or sensitive/polluted frames).
		tInf := time.Now()
		plan, err := e.cfg.Planner.Plan(ctx, PlanRequest{
			TaskID:      taskID,
			Prompt:      prompt,
			StepSeq:     seq,
			History:     res.Transcript,
			Observation: before,
		})
		if e.cfg.Clocks != nil {
			e.cfg.Clocks.Record(telemetry.ClockInf, time.Since(tInf))
		}
		if err != nil {
			res.Status = RunFailed
			res.Detail = err.Error()
			return res, err
		}
		if plan.Done {
			res.Status = RunCompleted
			res.Summary = plan.Summary
			return res, nil
		}
		if plan.Action == nil {
			res.Status = RunFailed
			res.Detail = "planner returned nil action"
			return res, errors.New(res.Detail)
		}

		if !e.epochValid(startEpoch) {
			res.Status = RunStoppedEpoch
			res.Detail = "execution epoch revoked before proposal"
			return res, nil
		}

		// 3. Local fail-closed risk pre-evaluation (broker re-enforces authoritatively server-side).
		act := *plan.Action
		if act.TargetWindowID == "" {
			act.TargetWindowID = before.ActiveWindow.WindowID
		}
		if act.Summary == "" {
			act.Summary = plan.Summary
		}
		// 3a. Hybrid AX / L2 VLM grounding refinement when configured (fail-closed in ax_only mode).
		if e.cfg.GroundingMode != "" && (act.Kind == domain.ActionClick || act.Kind == domain.ActionDoubleClick || act.Kind == domain.ActionRightClick || act.Kind == domain.ActionMove) {
			var els []grounding.Element
			if e.cfg.AXElementsFn != nil {
				els = e.cfg.AXElementsFn(ctx, before.ActiveWindow.PID)
			}
			pt := act.TargetPoint
			gRes, gErr := grounding.ResolveTarget(ctx, e.cfg.VLMGrounder, grounding.ResolveRequest{
				Mode:      e.cfg.GroundingMode,
				Target:    act.Summary,
				RawPoint:  &pt,
				Elements:  els,
				FrameJPEG: before.EncodedJPEG,
			})
			if gErr != nil {
				res.Status = RunPausedRejected
				res.Detail = gErr.Error()
				return res, gErr
			}
			act.TargetPoint = gRes.Point
		}
		riskEval := decision.EvaluateRiskFailClosed(
			ctx,
			e.cfg.Decider,
			&before,
			act.BaseRisk,
			decision.Question{
				Name:         "risk",
				Kind:         decision.KindPredicate,
				Instructions: "Does this planned desktop action involve sensitive credentials, payment, deletion, or unexpected UI state?",
			},
			0.70,
			0.60,
		)
		if riskEval.EffectiveRisk > act.BaseRisk {
			act.BaseRisk = riskEval.EffectiveRisk
		}

		// 4. Deterministic logical step actionID (independent of epoch!) persisted BEFORE proposing to SafetyBroker
		// so epoch bumps or restarts can NEVER silently duplicate logical step seq (Codex P0-2 & P1-2).
		actionID := fmt.Sprintf("%s-s%03d", taskID, seq)
		if e.cfg.Steps != nil {
			if err := e.cfg.Steps.RecordPendingStep(ctx, PendingStepIntent{
				TaskID:     taskID,
				Seq:        seq,
				ActionID:   actionID,
				Epoch:      startEpoch,
				ActionKind: string(act.Kind),
				Summary:    act.Summary,
			}); err != nil {
				res.Status = RunPausedUnknown
				res.Detail = fmt.Sprintf("persist pending step failed (aborted before dispatch): %v", err)
				return res, err
			}
		}

		// 5. Submit proposal strictly via ports.ActionProposer (SafetyBroker IPC).
		t0 := time.Now()
		prop := domain.ActionProposal{
			ActionID:        actionID,
			SessionID:       e.cfg.SessionID,
			Epoch:           startEpoch,
			PrincipalID:     e.cfg.PrincipalID,
			PrincipalRole:   e.cfg.PrincipalRole,
			ObservationID:   before.ObservationID,
			DisplayRevision: before.DisplayRevision,
			TargetRevision:  before.TargetRevision,
			Action:          act,
		}
		propRes, propErr := e.cfg.Proposer.Propose(ctx, prop)
		dispDur := time.Since(t0)
		if e.cfg.Clocks != nil {
			e.cfg.Clocks.Record(telemetry.ClockDisp, dispDur)
		}
		latencyMS := float64(dispDur.Microseconds()) / 1000.0
		res.StepsRun = iter + 1

		finalize := func(outcome domain.Outcome, verified bool) error {
			res.Transcript = append(res.Transcript, StepTranscript{
				Seq:        seq,
				ActionID:   actionID,
				ActionKind: string(act.Kind),
				Summary:    act.Summary,
				Outcome:    outcomeLabel(outcome),
				Verified:   verified,
			})
			if e.cfg.Steps != nil {
				return e.cfg.Steps.FinalizeStep(ctx, taskID, actionID, outcome, verified, latencyMS)
			}
			return nil
		}

		// 6. Strict outcome state machine — NEVER auto-retry ambiguous/submitted-unverified/unknown actions (Codex P0-2)
		// AND NEVER swallow FinalizeStep persistence errors (Codex P2-3, ZCode P2-2).
		if propErr != nil {
			outcome := propRes.Outcome
			if outcome == domain.OutcomeNotStarted {
				outcome = domain.OutcomeUnknown
			}
			_ = finalize(outcome, false)
			if outcome == domain.OutcomeRejected {
				res.Status = RunPausedRejected
			} else {
				res.Status = RunPausedUnknown
			}
			res.Detail = propErr.Error()
			return res, propErr
		}

		if propRes.ApprovalRequired {
			if fErr := finalize(domain.OutcomeNotStarted, false); fErr != nil {
				res.Status = RunPausedUnknown
				res.Detail = fmt.Sprintf("finalize approval pause failed: %v", fErr)
				return res, fErr
			}
			res.Status = RunPausedApproval
			res.ChallengeID = propRes.ChallengeID
			res.Detail = propRes.Reason
			return res, nil
		}

		switch propRes.Outcome {
		case domain.OutcomeVerified:
			if fErr := finalize(domain.OutcomeVerified, true); fErr != nil {
				res.Status = RunPausedUnknown
				res.Detail = fmt.Sprintf("finalize verified step failed: %v", fErr)
				return res, fErr
			}
			continue

		case domain.OutcomeSubmitted:
			// Codex P0-2 & ZCode P2-7: Verify epoch BEFORE post-action capture, then require substantive
			// PostVerifier confirmation before advancing; otherwise PAUSE cleanly.
			if !e.epochValid(startEpoch) {
				_ = finalize(domain.OutcomeSubmitted, false)
				res.Status = RunStoppedEpoch
				res.Detail = "execution epoch revoked before post-action verification"
				return res, nil
			}
			if e.cfg.PostVerifier == nil {
				_ = finalize(domain.OutcomeSubmitted, false)
				res.Status = RunPausedUnverified
				res.Detail = "action submitted to OS without PostVerifier; paused to prevent duplicate execution"
				return res, nil
			}
			after, capErr := e.captureSafeObservation(ctx, startEpoch)
			if capErr != nil {
				_ = finalize(domain.OutcomeSubmitted, false)
				res.Status = RunPausedUnverified
				res.Detail = fmt.Sprintf("post-action observation failed: %v", capErr)
				return res, nil
			}
			ok, detail := e.cfg.PostVerifier(ctx, before, after, act)
			if fErr := finalize(domain.OutcomeSubmitted, ok); fErr != nil {
				res.Status = RunPausedUnknown
				res.Detail = fmt.Sprintf("finalize submitted step failed: %v", fErr)
				return res, fErr
			}
			if !ok {
				res.Status = RunPausedUnverified
				res.Detail = detail
				if res.Detail == "" {
					res.Detail = "postcondition verification did not confirm submitted action; paused"
				}
				return res, nil
			}
			continue

		case domain.OutcomeUnknown:
			_ = finalize(domain.OutcomeUnknown, false)
			res.Status = RunPausedUnknown
			res.Detail = propRes.Reason
			return res, nil

		default:
			_ = finalize(propRes.Outcome, false)
			res.Status = RunPausedRejected
			res.Detail = propRes.Reason
			return res, nil
		}
	}

	res.Status = RunPausedMaxSteps
	res.Detail = fmt.Sprintf("reached max step limit (%d)", e.cfg.MaxSteps)
	return res, nil
}

func outcomeLabel(o domain.Outcome) string {
	switch o {
	case domain.OutcomeNotStarted:
		return "not_started"
	case domain.OutcomeSubmitted:
		return "submitted"
	case domain.OutcomeVerified:
		return "verified"
	case domain.OutcomeRejected:
		return "rejected"
	case domain.OutcomeFailed:
		return "failed"
	case domain.OutcomeUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}
