package domain

import (
	"sync"
	"sync/atomic"
	"time"
)

// RevocationReason identifies why an execution epoch was atomically revoked.
type RevocationReason string

const (
	RevokeHumanTakeover     RevocationReason = "human_takeover"
	RevokeEscPause          RevocationReason = "esc_pause"
	RevokeEscTerminate      RevocationReason = "esc_terminate"
	RevokeModeSwitch        RevocationReason = "mode_switch"
	RevokeMCPControlChange  RevocationReason = "mcp_control_change"
	RevokeModelReconnect    RevocationReason = "model_reconnect"
	RevokeSessionLocked     RevocationReason = "session_locked_or_uac"
	RevokeApprovalCancelled RevocationReason = "approval_cancelled_or_target_changed"
	RevokePermissionLost    RevocationReason = "permission_lost"
	RevokeDisplayTopology   RevocationReason = "display_topology_changed"
	RevokeHealthUnhealthy   RevocationReason = "takeover_monitor_unhealthy"
	RevokeSensitiveWindow   RevocationReason = "sensitive_window_or_secure_input"
	RevokeSelfPollution     RevocationReason = "capture_self_pollution"
	RevokeBudgetExhausted   RevocationReason = "session_budget_exhausted"
	RevokeAppShutdownUpdate RevocationReason = "app_shutdown_or_update"
)

// EpochEvent records an atomic revocation transition for observability and replay.
type EpochEvent struct {
	OldEpoch  uint64
	NewEpoch  uint64
	Reason    RevocationReason
	Detail    string
	Timestamp time.Time
}

type subscriber struct {
	id uint64
	ch chan EpochEvent
}

// EpochController manages a strictly monotonic execution generation counter.
// Revocation updates the atomic counter immediately and notifies subscribers
// via non-blocking keep-latest coalesced channels so slow UI listeners can never
// delay emergency T0->T1 revocation or deliver stale epochs out of order.
type EpochController struct {
	current   atomic.Uint64
	mu        sync.RWMutex
	lastEvent EpochEvent
	nextSubID uint64
	subs      map[uint64]*subscriber
}

// NewEpochController creates a controller starting at epoch 1.
func NewEpochController() *EpochController {
	ec := &EpochController{
		subs: make(map[uint64]*subscriber),
	}
	ec.current.Store(1)
	return ec
}

// Current returns the currently authorized execution epoch.
func (ec *EpochController) Current() uint64 {
	return ec.current.Load()
}

// IsValid reports whether epoch matches the current authorized execution epoch.
func (ec *EpochController) IsValid(epoch uint64) bool {
	return epoch != 0 && ec.current.Load() == epoch
}

// Revoke atomically increments the epoch so every prior proposal, approval,
// annotation, and in-flight tool callback immediately becomes invalid.
func (ec *EpochController) Revoke(reason RevocationReason, detail string) EpochEvent {
	newEpoch := ec.current.Add(1)
	ev := EpochEvent{
		OldEpoch:  newEpoch - 1,
		NewEpoch:  newEpoch,
		Reason:    reason,
		Detail:    detail,
		Timestamp: time.Now(), // Preserves monotonic clock reading; serialize as UTC at log boundaries.
	}

	ec.mu.Lock()
	if ev.NewEpoch >= ec.lastEvent.NewEpoch {
		ec.lastEvent = ev
	}
	latest := ec.lastEvent
	for _, sub := range ec.subs {
		// Non-blocking keep-latest coalescing under lock prevents out-of-order stale overwrites
		// and ensures slow subscribers can never block emergency revocation.
		select {
		case sub.ch <- latest:
		default:
			select {
			case <-sub.ch:
			default:
			}
			select {
			case sub.ch <- latest:
			default:
			}
		}
	}
	ec.mu.Unlock()

	return ev
}

// LastEvent returns the latest revocation event.
func (ec *EpochController) LastEvent() EpochEvent {
	ec.mu.RLock()
	defer ec.mu.RUnlock()
	return ec.lastEvent
}

// Subscribe registers a non-blocking, latest-coalesced EpochEvent channel and returns
// an unsubscribe function to release resources when windows or workers close.
func (ec *EpochController) Subscribe() (<-chan EpochEvent, func()) {
	ec.mu.Lock()
	ec.nextSubID++
	id := ec.nextSubID
	sub := &subscriber{
		id: id,
		ch: make(chan EpochEvent, 1),
	}
	ec.subs[id] = sub
	ec.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			ec.mu.Lock()
			delete(ec.subs, id)
			ec.mu.Unlock()
		})
	}
	return sub.ch, unsubscribe
}
