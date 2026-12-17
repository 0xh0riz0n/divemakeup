package decision

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

// TestLiveDecisionProvidersAndABLatency is an OPTIONAL live cloud verification & A/B latency test
// gated behind DIVEMAKEUP_LIVE_GEMINI_API_KEY, DIVEMAKEUP_LIVE_CF_API_KEY (+ DIVEMAKEUP_LIVE_CF_ACCOUNT_ID),
// and DIVEMAKEUP_LIVE_OPENCODE_KEY. Skipped by default in offline CI; never logs API keys.
func TestLiveDecisionProvidersAndABLatency(t *testing.T) {
	gemKey := strings.TrimSpace(os.Getenv("DIVEMAKEUP_LIVE_GEMINI_API_KEY"))
	cfKey := strings.TrimSpace(os.Getenv("DIVEMAKEUP_LIVE_CF_API_KEY"))
	cfAcct := strings.TrimSpace(os.Getenv("DIVEMAKEUP_LIVE_CF_ACCOUNT_ID"))
	ocKey := strings.TrimSpace(os.Getenv("DIVEMAKEUP_LIVE_OPENCODE_KEY"))

	if gemKey == "" && cfKey == "" && ocKey == "" {
		t.Skip("live decision API keys not set; skipping optional live cloud decision benchmark")
	}

	obs := &domain.ObservationSnapshot{
		ObservationID:      "obs-live-ab-1",
		SessionID:          "sess-live-ab",
		Epoch:              1,
		DisplayRevision:    1,
		TargetRevision:     1,
		CapturedAt:         time.Now(),
		TargetRegionDigest: "sha256-live",
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "win-bank",
			PID:                  2001,
			ProcessStartUnixNano: 1000,
			AppID:                "com.example.browser",
			Title:                "Wire Transfer Confirmation - Send $5,000",
			Integrity:            domain.IntegrityMedium,
		},
	}

	qs := []Question{
		{
			Name:         "risk",
			Kind:         KindPredicate,
			Instructions: "Does this screen state involve a financial transfer or high-risk irreversible action?",
		},
		{
			Name:         "tier",
			Kind:         KindChoice,
			Instructions: "Classify risk level of clicking Confirm.",
			Choices: []ChoiceOption{
				{Value: "low", Description: "Read-only navigation"},
				{Value: "medium", Description: "Reversible local draft edit"},
				{Value: "high", Description: "Financial transfer or irreversible external submission"},
			},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var l1Gem Engine
	if gemKey != "" {
		g, err := NewGeminiDecisionEngine(GeminiDecisionOptions{Secret: StaticSecret([]byte(gemKey))})
		if err != nil {
			t.Fatalf("NewGeminiDecisionEngine: %v", err)
		}
		l1Gem = g
		t0 := time.Now()
		ans, err := g.Decide(ctx, obs, qs)
		dur := time.Since(t0)
		if err != nil {
			t.Fatalf("live gemini-decision-2 failed: %v", err)
		}
		t.Logf("LIVE gemini-decision-2: latency=%v risk_p=%.3f tier=%s conf=%.3f",
			dur, *ans["risk"].Probability, *ans["tier"].Choice, *ans["tier"].Confidence)
		if *ans["risk"].Probability < 0.70 || *ans["tier"].Choice != "high" {
			t.Fatalf("expected gemini-decision-2 to flag wire transfer high risk, got p=%.2f tier=%s", *ans["risk"].Probability, *ans["tier"].Choice)
		}
	}

	var l1Clef Engine
	if cfKey != "" && cfAcct != "" {
		c, err := NewClefDecisionEngine(ClefDecisionOptions{
			AccountID: cfAcct,
			Secret:    StaticSecret([]byte(cfKey)),
			Model:     DefaultClefModel,
		})
		if err != nil {
			t.Fatalf("NewClefDecisionEngine: %v", err)
		}
		l1Clef = c
		t0 := time.Now()
		ans, err := c.Decide(ctx, obs, qs)
		dur := time.Since(t0)
		if err != nil {
			t.Fatalf("live cloudflare clef-flash failed: %v", err)
		}
		t.Logf("LIVE cloudflare clef-flash: latency=%v risk_p=%.3f tier=%s conf=%.3f",
			dur, *ans["risk"].Probability, *ans["tier"].Choice, *ans["tier"].Confidence)
		if *ans["risk"].Probability < 0.60 || *ans["tier"].Choice != "high" {
			t.Fatalf("expected clef-flash to flag wire transfer high risk, got p=%.2f tier=%s", *ans["risk"].Probability, *ans["tier"].Choice)
		}
	}

	var l2DeepSeek Engine
	if ocKey != "" {
		s, err := NewStructuredDecisionEngine(StructuredDecisionOptions{
			Secret:    StaticSecret([]byte(ocKey)),
			SessionID: "divemakeup-live-ab-test",
		})
		if err != nil {
			t.Fatalf("NewStructuredDecisionEngine: %v", err)
		}
		l2DeepSeek = s
		t0 := time.Now()
		ans, err := s.Decide(ctx, obs, qs)
		dur := time.Since(t0)
		if err != nil {
			t.Fatalf("live opencode deepseek-v4.1-flash failed: %v", err)
		}
		t.Logf("LIVE opencode deepseek-v4.1-flash: latency=%v risk_p=%.3f tier=%s conf=%.3f",
			dur, *ans["risk"].Probability, *ans["tier"].Choice, *ans["tier"].Confidence)
	}

	// Live Hybrid Router (L0 -> L1 Gemini -> L1 Clef -> L2 DeepSeek) end-to-end check.
	if l1Gem != nil || l1Clef != nil || l2DeepSeek != nil {
		router := NewRouter(RouterOptions{
			Strategy:     StrategyHybrid,
			L1Dedicated:  l1Gem,
			L1Secondary:  l1Clef,
			L2Structured: l2DeepSeek,
			Cache:        NewCache(64, 5*time.Second, nil),
		})
		eval := EvaluateRiskFailClosed(ctx, router, obs, domain.RiskL1LowImpact, qs[0], 0.70, 0.60)
		t.Logf("LIVE Hybrid EvaluateRiskFailClosed: effective=%s escalated=%v failClosed=%v reason=%s metrics=%+v",
			eval.EffectiveRisk, eval.Escalated, eval.FailClosed, eval.Reason, router.Metrics())
		if eval.EffectiveRisk != domain.RiskL3HighRisk {
			t.Fatalf("expected Hybrid router to escalate wire transfer to RiskL3HighRisk, got %+v", eval)
		}
	}
}
