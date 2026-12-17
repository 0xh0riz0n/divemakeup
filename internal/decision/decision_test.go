package decision

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

type stubEngine struct {
	ans map[string]Answer
	err error
}

func (s stubEngine) Name() string { return "stub" }
func (s stubEngine) Capabilities() DecisionCaps {
	return DecisionCaps{MaxQuestions: 400, RequiresInstructions: true}
}
func (s stubEngine) Decide(context.Context, *domain.ObservationSnapshot, []Question) (map[string]Answer, error) {
	return s.ans, s.err
}

func floatPtr(v float64) *float64 { return &v }
func strPtr(v string) *string     { return &v }

func TestEvaluateRiskFailClosedOnMalformedBoundaries(t *testing.T) {
	qPred := Question{
		Name:         "risk",
		Kind:         KindPredicate,
		Instructions: "Is this action high risk?",
	}
	qChoice := Question{
		Name:         "risk",
		Kind:         KindChoice,
		Instructions: "Classify risk",
		Choices: []ChoiceOption{
			{Value: "low"},
			{Value: "medium"},
			{Value: "high"},
			{Value: "mystery"},
		},
	}
	obs := &domain.ObservationSnapshot{ObservationID: "obs-1"}

	nan := math.NaN()
	posInf := math.Inf(1)
	negInf := math.Inf(-1)

	cases := []struct {
		name              string
		ctx               context.Context
		eng               Engine
		q                 Question
		escalateThreshold float64
		minConfidence     float64
	}{
		{
			name:              "provider_refusal",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Refusal: "policy refusal"}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "backend_error",
			ctx:               context.Background(),
			eng:               stubEngine{err: errors.New("timeout")},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "empty_answer_map",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "nil_confidence",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(0.01)}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "low_confidence",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(0.01), Confidence: floatPtr(0.30)}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "nan_probability",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(nan), Confidence: floatPtr(0.95)}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "inf_probability",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(posInf), Confidence: floatPtr(0.95)}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "nan_confidence",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(0.01), Confidence: floatPtr(nan)}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "over_one_confidence",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(0.01), Confidence: floatPtr(1.5)}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "nan_escalate_threshold",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(0.01), Confidence: floatPtr(0.95)}}},
			q:                 qPred,
			escalateThreshold: nan,
			minConfidence:     0.6,
		},
		{
			name:              "inf_min_confidence",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(0.01), Confidence: floatPtr(0.95)}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     negInf,
		},
		{
			name:              "mismatched_answer_name",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "other", Kind: KindPredicate, Probability: floatPtr(0.01), Confidence: floatPtr(0.95)}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "mismatched_answer_kind",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindChoice, Choice: strPtr("low"), Confidence: floatPtr(0.95)}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "multi_branch_union",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(0.01), Choice: strPtr("low"), Confidence: floatPtr(0.95)}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "undeclared_choice",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindChoice, Choice: strPtr("not_declared"), Confidence: floatPtr(0.95)}}},
			q:                 qChoice,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "unrecognized_risk_choice_label",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindChoice, Choice: strPtr("mystery"), Confidence: floatPtr(0.95)}}},
			q:                 qChoice,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name:              "whitespace_instructions",
			ctx:               context.Background(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(0.01), Confidence: floatPtr(0.95)}}},
			q:                 Question{Name: "risk", Kind: KindPredicate, Instructions: "   \t\n  "},
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
		{
			name: "cancelled_context",
			ctx: func() context.Context {
				c, cancel := context.WithCancel(context.Background())
				cancel()
				return c
			}(),
			eng:               stubEngine{ans: map[string]Answer{"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(0.01), Confidence: floatPtr(0.95)}}},
			q:                 qPred,
			escalateThreshold: 0.7,
			minConfidence:     0.6,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := EvaluateRiskFailClosed(tc.ctx, tc.eng, obs, domain.RiskL1LowImpact, tc.q, tc.escalateThreshold, tc.minConfidence)
			if res.EffectiveRisk != domain.RiskL3HighRisk || !res.FailClosed {
				t.Fatalf("%s: expected fail-closed L3, got %+v", tc.name, res)
			}
		})
	}

	// Deterministic L3 can never be downgraded.
	res := EvaluateRiskFailClosed(context.Background(), stubEngine{
		ans: map[string]Answer{
			"risk": {Name: "risk", Kind: KindPredicate, Probability: floatPtr(0.01), Confidence: floatPtr(0.99)},
		},
	}, obs, domain.RiskL3HighRisk, qPred, 0.7, 0.6)
	if res.EffectiveRisk != domain.RiskL3HighRisk {
		t.Fatalf("deterministic L3 must never be downgraded, got %+v", res)
	}
}

func TestLocalDeciderSemanticsDuplicateNamesAnd400Limit(t *testing.T) {
	dec := NewLocalDecider()

	// Modal alone MUST elevate generic "risk" predicate.
	modalObs := &domain.ObservationSnapshot{
		ObservationID: "obs-modal",
		ActiveWindow: domain.WindowIdentity{
			AppID:     "com.example.editor",
			Title:     "Notes",
			Integrity: domain.IntegrityMedium,
		},
		TopModalWindow: &domain.WindowIdentity{IsModal: true},
	}
	answers, err := dec.Decide(context.Background(), modalObs, []Question{
		{Name: "risk", Kind: KindPredicate, Instructions: "Check risk"},
		{Name: "unexpected_modal", Kind: KindPredicate, Instructions: "Check modal"},
		{Name: "unknown_semantic_q", Kind: KindPredicate, Instructions: "Did user smile?"},
	})
	if err != nil {
		t.Fatalf("Decide failed: %v", err)
	}
	if answers["risk"].Probability == nil || *answers["risk"].Probability < 0.9 {
		t.Fatalf("expected modal to elevate generic risk, got %+v", answers["risk"])
	}
	if answers["unexpected_modal"].Probability == nil || *answers["unexpected_modal"].Probability != 1.0 {
		t.Fatalf("expected modal detection 1.0, got %+v", answers["unexpected_modal"])
	}
	if answers["unknown_semantic_q"].Refusal == "" {
		t.Fatalf("expected Refusal for unknown local question semantics, got %+v", answers["unknown_semantic_q"])
	}

	// Unmappable choice options MUST return Refusal rather than defaulting to Choices[0].
	choiceAns, err := dec.Decide(context.Background(), modalObs, []Question{
		{
			Name:         "risk",
			Kind:         KindChoice,
			Instructions: "Pick color",
			Choices:      []ChoiceOption{{Value: "red"}, {Value: "blue"}},
		},
	})
	if err != nil {
		t.Fatalf("Decide choice: %v", err)
	}
	if choiceAns["risk"].Refusal == "" {
		t.Fatalf("expected Refusal for unmappable choices, got %+v", choiceAns["risk"])
	}

	// Duplicate question names MUST be rejected.
	if _, err := dec.Decide(context.Background(), modalObs, []Question{
		{Name: "risk", Kind: KindPredicate, Instructions: "a"},
		{Name: "risk", Kind: KindPredicate, Instructions: "b"},
	}); err == nil {
		t.Fatal("expected duplicate question names to be rejected")
	}

	// Enforce OpenAI Decisions GA 400-question ceiling.
	tooMany := make([]Question, 401)
	for i := range tooMany {
		tooMany[i] = Question{Name: fmt.Sprintf("q-%d", i), Kind: KindPredicate, Instructions: "check"}
	}
	if _, err := dec.Decide(context.Background(), modalObs, tooMany); err == nil {
		t.Fatal("expected batch > 400 questions to be rejected")
	}
}
