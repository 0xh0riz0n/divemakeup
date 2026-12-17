package privacy

import (
	"sync"
	"time"
)

// ExclusionHealth models the runtime verification lifecycle of own-window capture exclusion
// (Codex P0-05: eliminates silent failure when OS capture exclusion stops working after
// topology changes, OS upgrades, or Overlay window recreation).
type ExclusionHealth uint8

const (
	HealthUnknown ExclusionHealth = iota
	HealthConfiguring
	HealthVerifying
	HealthHealthy
	HealthDegraded // Non-fullscreen fallback masking active; allowed with user warning.
	HealthBlocked  // Self-pollution or fullscreen ExclusionFailed; blocks ALL outbound frames.
)

func (h ExclusionHealth) String() string {
	switch h {
	case HealthUnknown:
		return "unknown"
	case HealthConfiguring:
		return "configuring"
	case HealthVerifying:
		return "verifying"
	case HealthHealthy:
		return "healthy"
	case HealthDegraded:
		return "degraded"
	case HealthBlocked:
		return "blocked"
	default:
		return "invalid"
	}
}

// ExclusionHealthSnapshot is a thread-safe, PII-free diagnostic view of exclusion health.
type ExclusionHealthSnapshot struct {
	State              ExclusionHealth
	Generation         uint64
	LastExclusionState ExclusionState
	DisplayRevision    uint64
	ConsecutiveHealthy uint64
	TotalBlocked       uint64
	TotalDegraded      uint64
	LastReasonCode     string
	UpdatedAt          time.Time
}

// ExclusionHealthMachine tracks live own-window exclusion safety across display topology
// changes and overlay window rebuilds.
//
// Invariants (Codex Step 1 P0-2):
//   - Every topology/overlay rebuild, configuration pass, or verification start advances a
//     monotonic Generation counter.
//   - RecordObservation rejects any stale result whose probeGen != current Generation OR whose
//     displayRev < current DisplayRevision, so late in-flight probes can NEVER reopen uploads.
//   - HealthBlocked is sticky: normal observations CANNOT clear HealthBlocked until an explicit
//     BeginRecoveryVerification() advances Generation and a fresh clean probe succeeds.
type ExclusionHealthMachine struct {
	mu                 sync.RWMutex
	nowFn              func() time.Time
	state              ExclusionHealth
	generation         uint64
	lastExclusionState ExclusionState
	displayRev         uint64
	consecutiveHealthy uint64
	totalBlocked       uint64
	totalDegraded      uint64
	lastReasonCode     string
	updatedAt          time.Time
}

// NewExclusionHealthMachine creates a fresh state machine starting in HealthUnknown (gen=1).
func NewExclusionHealthMachine(nowFn func() time.Time) *ExclusionHealthMachine {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &ExclusionHealthMachine{
		nowFn:      nowFn,
		state:      HealthUnknown,
		generation: 1,
		updatedAt:  nowFn(),
	}
}

// Snapshot returns a copy of the current exclusion health state.
func (m *ExclusionHealthMachine) Snapshot() ExclusionHealthSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return ExclusionHealthSnapshot{
		State:              m.state,
		Generation:         m.generation,
		LastExclusionState: m.lastExclusionState,
		DisplayRevision:    m.displayRev,
		ConsecutiveHealthy: m.consecutiveHealthy,
		TotalBlocked:       m.totalBlocked,
		TotalDegraded:      m.totalDegraded,
		LastReasonCode:     m.lastReasonCode,
		UpdatedAt:          m.updatedAt,
	}
}

// Generation returns the current monotonic verification generation.
func (m *ExclusionHealthMachine) Generation() uint64 {
	m.mu.RLock()
	g := m.generation
	m.mu.RUnlock()
	return g
}

// CanUpload reports whether outbound screen frames are permitted to leave the device.
// Fail-closed: ONLY HealthHealthy and HealthDegraded permit upload; Unknown/Configuring/
// Verifying/Blocked MUST NOT upload until fresh verification succeeds.
func (m *ExclusionHealthMachine) CanUpload() bool {
	m.mu.RLock()
	st := m.state
	m.mu.RUnlock()
	return st == HealthHealthy || st == HealthDegraded
}

// NeedsVerification reports whether a verification capture probe should be executed before upload.
func (m *ExclusionHealthMachine) NeedsVerification() bool {
	m.mu.RLock()
	st := m.state
	m.mu.RUnlock()
	return st == HealthUnknown || st == HealthConfiguring || st == HealthVerifying
}

// RequiresWarning reports whether the UI should show a degraded- or blocked-exclusion banner.
func (m *ExclusionHealthMachine) RequiresWarning() bool {
	m.mu.RLock()
	st := m.state
	m.mu.RUnlock()
	return st == HealthDegraded || st == HealthBlocked
}

// OnTopologyOrOverlayChanged invalidates prior verification by bumping Generation and resetting
// non-blocked states to HealthUnknown. If already HealthBlocked, keeps Blocked sticky while still
// bumping Generation and DisplayRevision so stale probes cannot clear it.
func (m *ExclusionHealthMachine) OnTopologyOrOverlayChanged(displayRev uint64, reasonCode string) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.generation++
	if displayRev > m.displayRev {
		m.displayRev = displayRev
	}
	if m.state != HealthBlocked {
		m.state = HealthUnknown
	}
	m.consecutiveHealthy = 0
	m.lastReasonCode = reasonCode
	m.updatedAt = m.nowFn()
	return m.generation
}

// BeginConfiguring marks OS exclusion filters as being updated (no-op if HealthBlocked) and returns
// the new monotonic Generation.
func (m *ExclusionHealthMachine) BeginConfiguring() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != HealthBlocked {
		m.generation++
		m.state = HealthConfiguring
		m.lastReasonCode = "configuring_exclusion"
		m.updatedAt = m.nowFn()
	}
	return m.generation
}

// BeginVerifying transitions Unknown/Configuring into HealthVerifying and returns the probe
// Generation that must be passed back to RecordObservation. Does NOT clear HealthBlocked —
// callers must invoke BeginRecoveryVerification explicitly after remediating a block.
func (m *ExclusionHealthMachine) BeginVerifying() (uint64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == HealthBlocked {
		return m.generation, false
	}
	m.generation++
	m.state = HealthVerifying
	m.lastReasonCode = "verifying_exclusion"
	m.updatedAt = m.nowFn()
	return m.generation, true
}

// BeginRecoveryVerification explicitly initiates recovery out of HealthBlocked after the app
// has reconfigured/rebuilt exclusion filters, returning a fresh probe Generation.
func (m *ExclusionHealthMachine) BeginRecoveryVerification(reasonCode string) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.generation++
	m.state = HealthVerifying
	m.consecutiveHealthy = 0
	if reasonCode == "" {
		reasonCode = "explicit_recovery_verification"
	}
	m.lastReasonCode = reasonCode
	m.updatedAt = m.nowFn()
	return m.generation
}

// RecordObservation updates health from a completed local observation/probe pass bound to probeGen
// and displayRev.
//   - Self-pollution or ExclusionFailed ALWAYS transitions immediately to HealthBlocked (even if
//     from an in-flight older generation, failing closed on real leakage!).
//   - Positive transitions (Healthy / Degraded) require probeGen == current Generation,
//     displayRev >= current DisplayRevision, and current state != HealthBlocked.
func (m *ExclusionHealthMachine) RecordObservation(probeGen uint64, displayRev uint64, excl ExclusionState, scan SelfPollutionResult, captureErr error) ExclusionHealth {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Real leakage or exclusion failure ALWAYS fails closed immediately regardless of generation.
	if scan.Polluted {
		m.generation++
		if displayRev > m.displayRev {
			m.displayRev = displayRev
		}
		m.lastExclusionState = excl
		m.state = HealthBlocked
		m.consecutiveHealthy = 0
		m.totalBlocked++
		m.lastReasonCode = "self_pollution_detected"
		m.updatedAt = m.nowFn()
		return m.state
	}
	if excl == ExclusionFailed {
		m.generation++
		if displayRev > m.displayRev {
			m.displayRev = displayRev
		}
		m.lastExclusionState = excl
		m.state = HealthBlocked
		m.consecutiveHealthy = 0
		m.totalBlocked++
		m.lastReasonCode = "exclusion_failed"
		m.updatedAt = m.nowFn()
		return m.state
	}

	// Reject stale-generation or stale-topology observations so late in-flight frames can NEVER
	// reopen uploads or overwrite a newer display revision.
	if probeGen != m.generation || displayRev < m.displayRev {
		return m.state
	}
	// HealthBlocked stays strictly sticky until explicit BeginRecoveryVerification().
	if m.state == HealthBlocked {
		return m.state
	}

	m.displayRev = displayRev
	m.lastExclusionState = excl
	m.updatedAt = m.nowFn()

	if captureErr != nil {
		m.state = HealthUnknown
		m.consecutiveHealthy = 0
		m.lastReasonCode = "capture_error_requires_reverify"
		return m.state
	}

	switch excl {
	case ExclusionVerified, ExclusionConfigured:
		m.state = HealthHealthy
		m.consecutiveHealthy++
		m.lastReasonCode = "exclusion_healthy"
	case ExclusionFallbackMasked:
		m.state = HealthDegraded
		m.consecutiveHealthy = 0
		m.totalDegraded++
		m.lastReasonCode = "fallback_masking_active"
	default:
		m.state = HealthUnknown
		m.consecutiveHealthy = 0
		m.lastReasonCode = "exclusion_unknown"
	}
	return m.state
}
