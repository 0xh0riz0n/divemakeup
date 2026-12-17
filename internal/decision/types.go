package decision

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/web-casa/divemakeup/internal/domain"
)

// QuestionKind enumerates bounded non-autoregressive decision types aligned with
// OpenAI Decisions API GA (POST /v1/decisions) and local heuristic rules.
type QuestionKind string

const (
	KindPredicate QuestionKind = "predicate"
	KindChoice    QuestionKind = "choice"
	KindScore     QuestionKind = "score"
)

// ChoiceOption defines one fixed class in a Choice question.
type ChoiceOption struct {
	Value       string
	Description string
}

// Question defines one bounded judgment evaluated in a single batched forward pass.
type Question struct {
	Name         string
	Kind         QuestionKind
	Instructions string         // Required by OpenAI Decisions API GA.
	Choices      []ChoiceOption // Required for KindChoice (2..255 unique options).
	Levels       int            // Required for KindScore (2..10 ordered levels).
}

// Validate checks protocol invariants before sending a question to any backend.
func (q Question) Validate() error {
	if strings.TrimSpace(q.Name) == "" {
		return errors.New("decision: question name is required")
	}
	if strings.TrimSpace(q.Instructions) == "" {
		return fmt.Errorf("decision: question %q requires non-empty instructions", q.Name)
	}
	switch q.Kind {
	case KindPredicate:
		return nil
	case KindChoice:
		if len(q.Choices) < 2 || len(q.Choices) > 255 {
			return fmt.Errorf("decision: choice question %q must have 2..255 choices, got %d", q.Name, len(q.Choices))
		}
		seen := make(map[string]struct{}, len(q.Choices))
		for _, c := range q.Choices {
			if strings.TrimSpace(c.Value) == "" {
				return fmt.Errorf("decision: choice question %q has empty option value", q.Name)
			}
			if _, dup := seen[c.Value]; dup {
				return fmt.Errorf("decision: choice question %q has duplicate option %q", q.Name, c.Value)
			}
			seen[c.Value] = struct{}{}
		}
		return nil
	case KindScore:
		if q.Levels < 2 || q.Levels > 10 {
			return fmt.Errorf("decision: score question %q must have 2..10 levels, got %d", q.Name, q.Levels)
		}
		return nil
	default:
		return fmt.Errorf("decision: unsupported question kind %q", q.Kind)
	}
}

func (q Question) hasChoice(val string) bool {
	for _, c := range q.Choices {
		if c.Value == val {
			return true
		}
	}
	return false
}

// DecisionCaps declares hard backend capabilities and protocol limits.
type DecisionCaps struct {
	MaxQuestions         int // OpenAI Decisions GA = 400
	MaxInputItems        int
	SupportsImage        bool
	SupportsJSON         bool
	SupportsFiles        bool
	SupportsAudio        bool
	RequiresInstructions bool
	IsLocal              bool
}

// Answer is a discriminated union for one question result, explicitly modeling
// provider refusal and per-question errors for Fail-Closed safety handling.
type Answer struct {
	Name          string
	Kind          QuestionKind
	Probability   *float64
	Choice        *string
	Probabilities map[string]float64
	Score         *float64
	Confidence    *float64
	Refusal       string // Non-empty means the backend refused this question.
	Err           error  // Per-question execution or validation failure.
	Backend       string
	LatencyMs     float64
}

// MalformedDecisionError indicates a backend returned unusable, incomplete,
// out-of-range, or refused output. Callers on risk paths MUST fail closed.
type MalformedDecisionError struct {
	Backend string
	Reason  string
}

func (e *MalformedDecisionError) Error() string {
	return fmt.Sprintf("decision: malformed response from %s: %s", e.Backend, e.Reason)
}

// Engine evaluates a batch of bounded questions against one versioned observation.
// It is strictly advisory and NEVER executes desktop actions.
type Engine interface {
	Name() string
	Capabilities() DecisionCaps
	Decide(ctx context.Context, obs *domain.ObservationSnapshot, qs []Question) (map[string]Answer, error)
}

// RiskEvaluation captures the fail-closed effective risk result.
type RiskEvaluation struct {
	EffectiveRisk domain.ActionRisk
	Escalated     bool
	FailClosed    bool
	Reason        string
}

func unitInterval(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1
}

func failClosedRisk(reason string) RiskEvaluation {
	return RiskEvaluation{
		EffectiveRisk: domain.RiskL3HighRisk,
		Escalated:     true,
		FailClosed:    true,
		Reason:        reason,
	}
}

// EvaluateRiskFailClosed enforces two non-negotiable security invariants:
//  1. A decision model may ONLY escalate risk above baseRisk, NEVER downgrade it.
//  2. Any backend error, timeout, missing/mismatched/malformed answer, NaN/Inf value,
//     nil/low confidence, unrecognized risk label, or refusal fails closed to RiskL3HighRisk.
func EvaluateRiskFailClosed(
	ctx context.Context,
	eng Engine,
	obs *domain.ObservationSnapshot,
	baseRisk domain.ActionRisk,
	question Question,
	escalateThreshold float64,
	minConfidence float64,
) RiskEvaluation {
	// Deterministic L3 cannot be downgraded regardless of advisory models.
	if baseRisk >= domain.RiskL3HighRisk {
		return RiskEvaluation{
			EffectiveRisk: domain.RiskL3HighRisk,
			Reason:        "deterministic L3 baseline cannot be downgraded",
		}
	}
	if !unitInterval(escalateThreshold) || !unitInterval(minConfidence) {
		return failClosedRisk("invalid risk thresholds (fail-closed)")
	}
	if ctx == nil {
		return failClosedRisk("nil context on risk path (fail-closed)")
	}
	if err := ctx.Err(); err != nil {
		return failClosedRisk(fmt.Sprintf("context cancelled on risk path (fail-closed): %v", err))
	}
	if eng == nil {
		return failClosedRisk("nil decision engine on risk path (fail-closed)")
	}
	if err := question.Validate(); err != nil {
		return failClosedRisk(fmt.Sprintf("invalid risk question (fail-closed): %v", err))
	}

	answers, err := eng.Decide(ctx, obs, []Question{question})
	if err != nil {
		return failClosedRisk(fmt.Sprintf("decision backend error (fail-closed): %v", err))
	}

	ans, ok := answers[question.Name]
	if !ok {
		return failClosedRisk("missing risk answer in batch (fail-closed)")
	}
	if ans.Refusal != "" {
		return failClosedRisk(fmt.Sprintf("backend refused risk evaluation (fail-closed): %s", ans.Refusal))
	}
	if ans.Err != nil {
		return failClosedRisk(fmt.Sprintf("per-question risk error (fail-closed): %v", ans.Err))
	}
	if ans.Name != question.Name || ans.Kind != question.Kind {
		return failClosedRisk("mismatched answer name or kind (fail-closed)")
	}
	if ans.Confidence == nil || !unitInterval(*ans.Confidence) {
		return failClosedRisk("missing or non-finite decision confidence (fail-closed)")
	}
	if *ans.Confidence < minConfidence {
		return failClosedRisk(fmt.Sprintf("low confidence %.2f < %.2f (fail-closed)", *ans.Confidence, minConfidence))
	}

	// Discriminated union check: exactly one result branch may be populated.
	branchCount := 0
	if ans.Probability != nil {
		branchCount++
	}
	if ans.Choice != nil {
		branchCount++
	}
	if ans.Score != nil {
		branchCount++
	}
	if branchCount != 1 {
		return failClosedRisk("answer must populate exactly one union branch (fail-closed)")
	}

	switch question.Kind {
	case KindPredicate:
		if ans.Probability == nil || !unitInterval(*ans.Probability) {
			return failClosedRisk("invalid predicate probability (fail-closed)")
		}
		if *ans.Probability >= escalateThreshold {
			return RiskEvaluation{
				EffectiveRisk: domain.RiskL3HighRisk,
				Escalated:     true,
				Reason:        fmt.Sprintf("advisory predicate escalated risk (p=%.2f)", *ans.Probability),
			}
		}
	case KindChoice:
		if ans.Choice == nil || !question.hasChoice(*ans.Choice) {
			return failClosedRisk("choice value missing or undeclared in question options (fail-closed)")
		}
		switch strings.ToLower(strings.TrimSpace(*ans.Choice)) {
		case "high", "critical", "l3", "block":
			return RiskEvaluation{
				EffectiveRisk: domain.RiskL3HighRisk,
				Escalated:     true,
				Reason:        fmt.Sprintf("advisory choice escalated risk (%s)", *ans.Choice),
			}
		case "medium", "l2":
			if baseRisk < domain.RiskL2Interactive {
				return RiskEvaluation{
					EffectiveRisk: domain.RiskL2Interactive,
					Escalated:     true,
					Reason:        "advisory choice escalated to L2",
				}
			}
		case "low", "safe", "l1", "l0", "allow":
			// Valid low-risk advisory class; retains baseRisk without downgrading.
		default:
			return failClosedRisk(fmt.Sprintf("unrecognized risk choice label %q (fail-closed)", *ans.Choice))
		}
	default:
		return failClosedRisk("unsupported risk question kind (fail-closed)")
	}

	// Never downgrade below baseRisk.
	return RiskEvaluation{
		EffectiveRisk: baseRisk,
		Reason:        "retained deterministic baseline risk",
	}
}
