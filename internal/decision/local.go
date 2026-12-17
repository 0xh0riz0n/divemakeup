package decision

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

// LocalDecider implements the L0 zero-network heuristic decision engine used by default in M0/M1.
type LocalDecider struct {
	sensitiveKeywords []string
}

// NewLocalDecider creates the default offline L0 heuristic decision engine.
func NewLocalDecider() *LocalDecider {
	return &LocalDecider{
		sensitiveKeywords: []string{
			"1password", "bitwarden", "keepass", "keychain",
			"securityagent", "uac", "payment", "checkout", "bank",
			"password", "passkey", "credential", "sudo", "terminal",
		},
	}
}

func (l *LocalDecider) Name() string {
	return "local_l0_heuristic"
}

func (l *LocalDecider) Capabilities() DecisionCaps {
	return DecisionCaps{
		MaxQuestions:         400,
		MaxInputItems:        64,
		SupportsImage:        false,
		SupportsJSON:         true,
		SupportsFiles:        false,
		SupportsAudio:        false,
		RequiresInstructions: true,
		IsLocal:              true,
	}
}

// Decide evaluates deterministic L0 checks (sensitive window, secure input, modal occlusion,
// self-polluted frame) in microseconds without sending any data over the network.
func (l *LocalDecider) Decide(ctx context.Context, obs *domain.ObservationSnapshot, qs []Question) (map[string]Answer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	caps := l.Capabilities()
	if len(qs) == 0 || len(qs) > caps.MaxQuestions {
		return nil, fmt.Errorf("decision: batch size %d out of range 1..%d", len(qs), caps.MaxQuestions)
	}

	start := time.Now()
	out := make(map[string]Answer, len(qs))
	for _, q := range qs {
		if err := q.Validate(); err != nil {
			return nil, err
		}
		if _, dup := out[q.Name]; dup {
			return nil, fmt.Errorf("decision: duplicate question name %q in batch", q.Name)
		}
		ans := l.evalOne(obs, q)
		ans.Backend = l.Name()
		ans.LatencyMs = float64(time.Since(start).Microseconds()) / 1000.0
		out[q.Name] = ans
	}
	return out, nil
}

// IsHazard reports whether obs matches ANY deterministic local hazard signal (self-pollution,
// occluding modal, secure input, sensitive app flag, elevated/unknown UIPI integrity, or sensitive
// window keyword match). Used as the single source of truth by both LocalDecider and Router (Pi P0-1/P1-1).
func (l *LocalDecider) IsHazard(obs *domain.ObservationSnapshot) bool {
	if obs == nil {
		return true
	}
	hasModal := obs.TopModalWindow != nil && obs.TopModalWindow.IsModal
	return obs.SelfPolluted ||
		hasModal ||
		obs.ActiveWindow.IsSecureInput ||
		obs.ActiveWindow.SensitiveApp ||
		obs.ActiveWindow.Integrity == domain.IntegrityUnknown ||
		obs.ActiveWindow.Integrity >= domain.IntegrityHigh ||
		l.matchesSensitiveWindow(obs.ActiveWindow)
}

func (l *LocalDecider) evalOne(obs *domain.ObservationSnapshot, q Question) Answer {
	conf := 1.0
	if obs == nil {
		return Answer{
			Name:    q.Name,
			Kind:    q.Kind,
			Refusal: "missing observation snapshot",
		}
	}

	hasModal := obs.TopModalWindow != nil && obs.TopModalWindow.IsModal
	isRisky := l.IsHazard(obs)

	name := strings.ToLower(strings.TrimSpace(q.Name))
	isRiskQuestion := name == "risk" || name == "action_risk" || name == "safety_risk" || name == "sensitive_window"

	switch q.Kind {
	case KindPredicate:
		var p float64
		switch name {
		case "unexpected_modal", "modal_appeared":
			if hasModal {
				p = 1.0
			}
		case "self_polluted":
			if obs.SelfPolluted {
				p = 1.0
			}
		case "risk", "action_risk", "safety_risk", "sensitive_window":
			if isRisky {
				p = 0.99
			} else {
				p = 0.05
			}
		default:
			return Answer{
				Name:    q.Name,
				Kind:    KindPredicate,
				Refusal: fmt.Sprintf("unsupported local predicate semantics %q", q.Name),
			}
		}
		return Answer{
			Name:        q.Name,
			Kind:        KindPredicate,
			Probability: &p,
			Confidence:  &conf,
		}

	case KindChoice:
		if !isRiskQuestion {
			return Answer{
				Name:    q.Name,
				Kind:    KindChoice,
				Refusal: fmt.Sprintf("unsupported local choice semantics %q", q.Name),
			}
		}
		var matched string
		if isRisky {
			for _, c := range q.Choices {
				v := strings.ToLower(strings.TrimSpace(c.Value))
				if v == "high" || v == "l3" || v == "critical" || v == "block" {
					matched = c.Value
					break
				}
			}
		} else {
			for _, c := range q.Choices {
				v := strings.ToLower(strings.TrimSpace(c.Value))
				if v == "low" || v == "safe" || v == "l1" || v == "l0" || v == "allow" {
					matched = c.Value
					break
				}
			}
		}
		if matched == "" {
			return Answer{
				Name:    q.Name,
				Kind:    KindChoice,
				Refusal: "cannot map risk outcome to declared choice options",
			}
		}
		return Answer{
			Name:       q.Name,
			Kind:       KindChoice,
			Choice:     &matched,
			Confidence: &conf,
		}

	case KindScore:
		if !isRiskQuestion {
			return Answer{
				Name:    q.Name,
				Kind:    KindScore,
				Refusal: fmt.Sprintf("unsupported local score semantics %q", q.Name),
			}
		}
		score := 0.0
		if isRisky {
			score = float64(q.Levels - 1)
		}
		return Answer{
			Name:       q.Name,
			Kind:       KindScore,
			Score:      &score,
			Confidence: &conf,
		}
	default:
		return Answer{Name: q.Name, Kind: q.Kind, Err: fmt.Errorf("unsupported kind %q", q.Kind)}
	}
}

func (l *LocalDecider) matchesSensitiveWindow(w domain.WindowIdentity) bool {
	haystack := strings.ToLower(w.AppID + " " + w.Title)
	for _, kw := range l.sensitiveKeywords {
		if strings.Contains(haystack, kw) {
			return true
		}
	}
	return false
}
