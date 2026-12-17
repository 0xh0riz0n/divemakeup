package decision

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

// Strategy selects how Router orchestrates L0 local heuristics, L1 dedicated Decision APIs,
// and L2/L3 structured reasoning models.
type Strategy string

const (
	StrategySingle     Strategy = "single"
	StrategyHybrid     Strategy = "hybrid"
	StrategyLocalFirst Strategy = "local_first"
)

// RouterOptions configures the L0–L3 tiered decision router.
type RouterOptions struct {
	Strategy     Strategy
	L0Local      Engine // Defaults to NewLocalDecider().
	L1Dedicated  Engine // Optional: gemini-decision-2 or Cloudflare Clef.
	L1Secondary  Engine // Optional failover L1 (e.g. Clef if Gemini times out or vice versa).
	L2Structured Engine // Optional: OpenCode Go DeepSeek V4.1 Flash / local structured model.
	Cache        *Cache // Optional bounded monotonic-TTL cache.
	L1Timeout    time.Duration
	L2Timeout    time.Duration
}

// RouterMetrics records lightweight per-tier routing telemetry for A/B latency benchmarking.
type RouterMetrics struct {
	CacheHits   uint64
	L0Calls     uint64
	L1Calls     uint64
	L1Fallbacks uint64
	L2Calls     uint64
	Errors      uint64
}

// Router implements Engine by routing bounded questions across L0 -> L1 -> L2/L3 with
// fail-closed guarantees and zero ability to execute desktop actions.
type Router struct {
	strategy    Strategy
	l0          Engine
	l1Primary   Engine
	l1Secondary Engine
	l2          Engine
	cache       *Cache
	l1Timeout   time.Duration
	l2Timeout   time.Duration

	cacheHits   atomic.Uint64
	l0Calls     atomic.Uint64
	l1Calls     atomic.Uint64
	l1Fallbacks atomic.Uint64
	l2Calls     atomic.Uint64
	errCount    atomic.Uint64
}

// NewRouter creates a tiered L0–L3 Decision Router.
func NewRouter(opts RouterOptions) *Router {
	strat := opts.Strategy
	if strat == "" {
		strat = StrategyHybrid
	}
	l0 := opts.L0Local
	if l0 == nil {
		l0 = NewLocalDecider()
	}
	l1TO := opts.L1Timeout
	if l1TO <= 0 {
		l1TO = 3 * time.Second
	}
	l2TO := opts.L2Timeout
	if l2TO <= 0 {
		l2TO = 6 * time.Second
	}
	return &Router{
		strategy:    strat,
		l0:          l0,
		l1Primary:   opts.L1Dedicated,
		l1Secondary: opts.L1Secondary,
		l2:          opts.L2Structured,
		cache:       opts.Cache,
		l1Timeout:   l1TO,
		l2Timeout:   l2TO,
	}
}

func (r *Router) Name() string {
	return "router_" + string(r.strategy)
}

func (r *Router) Capabilities() DecisionCaps {
	caps := r.l0.Capabilities()
	if r.l1Primary != nil {
		c1 := r.l1Primary.Capabilities()
		caps.SupportsImage = caps.SupportsImage || c1.SupportsImage
		caps.IsLocal = false
	}
	if r.l2 != nil {
		caps.IsLocal = false
	}
	return caps
}

func (r *Router) Metrics() RouterMetrics {
	return RouterMetrics{
		CacheHits:   r.cacheHits.Load(),
		L0Calls:     r.l0Calls.Load(),
		L1Calls:     r.l1Calls.Load(),
		L1Fallbacks: r.l1Fallbacks.Load(),
		L2Calls:     r.l2Calls.Load(),
		Errors:      r.errCount.Load(),
	}
}

func hasRefusalOrError(answers map[string]Answer, qs []Question) bool {
	if len(answers) != len(qs) {
		return true
	}
	for _, q := range qs {
		ans, ok := answers[q.Name]
		if !ok || ans.Refusal != "" || ans.Err != nil || ans.Confidence == nil {
			return true
		}
	}
	return false
}

// Decide evaluates qs according to the configured strategy:
//   - Always checks deterministic L0 first for hard-risk signals (sensitive app, secure input,
//     modal occlusion, UIPI elevation, self-pollution) so deterministic hazards NEVER wait on cloud.
//   - StrategyLocalFirst: returns L0 whenever L0 answers all questions cleanly without refusal.
//   - StrategyHybrid: escalates semantic questions (or safe-looking L0 checks when L1 is configured)
//     to L1 Dedicated Decision API -> L1 Secondary -> L2 Structured fallback.
//   - StrategySingle: routes directly to the single configured primary cloud backend (L2 or L1),
//     falling back to L0 only when no cloud backend is configured.
func (r *Router) Decide(ctx context.Context, obs *domain.ObservationSnapshot, qs []Question) (map[string]Answer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(qs) == 0 {
		return nil, errors.New("decision: at least one question is required")
	}
	for _, q := range qs {
		if err := q.Validate(); err != nil {
			return nil, err
		}
	}

	// Deterministic L0 hazard short-circuit runs UNCONDITIONALLY BEFORE any cloud call (Pi P0-1 & P1-1):
	// sensitive apps, secure input, sensitive window keywords, modals, elevated/unknown UIPI, or
	// self-polluted frames NEVER transmit screenshots or window titles to remote cloud backends —
	// even if L0 returns Refusal on a semantic question (in which case EvaluateRiskFailClosed escalates to L3).
	r.l0Calls.Add(1)
	l0Ans, l0Err := r.l0.Decide(ctx, obs, qs)
	if r.isHazard(obs) {
		if l0Err != nil {
			return nil, l0Err
		}
		return l0Ans, nil
	}
	if l0Err == nil && !hasRefusalOrError(l0Ans, qs) {
		if r.strategy == StrategyLocalFirst || (r.l1Primary == nil && r.l1Secondary == nil && r.l2 == nil) {
			return l0Ans, nil
		}
	}

	if r.strategy == StrategySingle {
		primary := r.l2
		if primary == nil {
			primary = r.l1Primary
		}
		if primary == nil {
			primary = r.l1Secondary
		}
		if primary == nil {
			return l0Ans, l0Err
		}
		return r.callWithCache(ctx, primary, r.l2Timeout, obs, qs, false)
	}

	// Hybrid (and LocalFirst when L0 refused a semantic question like completion/intent/routing):
	// Try L1 Primary -> L1 Secondary -> L2 Structured fallback.
	var lastErr error
	if r.l1Primary != nil {
		ans, err := r.callWithCache(ctx, r.l1Primary, r.l1Timeout, obs, qs, true)
		if err == nil && !hasRefusalOrError(ans, qs) {
			return ans, nil
		}
		lastErr = err
		r.l1Fallbacks.Add(1)
	}
	if r.l1Secondary != nil {
		ans, err := r.callWithCache(ctx, r.l1Secondary, r.l1Timeout, obs, qs, true)
		if err == nil && !hasRefusalOrError(ans, qs) {
			return ans, nil
		}
		lastErr = err
		r.l1Fallbacks.Add(1)
	}
	if r.l2 != nil {
		ans, err := r.callWithCache(ctx, r.l2, r.l2Timeout, obs, qs, false)
		if err == nil && !hasRefusalOrError(ans, qs) {
			return ans, nil
		}
		lastErr = err
	}

	// All cloud tiers failed or refused -> return error so risk paths fail closed to L3 (Pi P2-6).
	r.errCount.Add(1)
	if lastErr != nil {
		return nil, lastErr
	}
	if l0Err != nil {
		return nil, l0Err
	}
	return nil, errors.New("decision: no backend answered batch cleanly without refusal")
}

func (r *Router) isHazard(obs *domain.ObservationSnapshot) bool {
	if ld, ok := r.l0.(*LocalDecider); ok {
		return ld.IsHazard(obs)
	}
	return NewLocalDecider().IsHazard(obs)
}

func (r *Router) callWithCache(ctx context.Context, eng Engine, timeout time.Duration, obs *domain.ObservationSnapshot, qs []Question, isL1 bool) (map[string]Answer, error) {
	key, cacheable := CacheKey(eng.Name(), obs, qs)
	if cacheable && r.cache != nil {
		if cached, ok := r.cache.Get(key); ok {
			r.cacheHits.Add(1)
			return cached, nil
		}
	}
	if isL1 {
		r.l1Calls.Add(1)
	} else {
		r.l2Calls.Add(1)
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ans, err := eng.Decide(callCtx, obs, qs)
	if err != nil {
		return nil, err
	}
	if cacheable && r.cache != nil {
		r.cache.Put(key, ans)
	}
	return ans, nil
}
