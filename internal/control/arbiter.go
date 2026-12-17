package control

import (
	"sync"
	"time"
)

// SignalPriority orders competing control events deterministically:
// STOP (100) > USER_INPUT (50) > BUTTON (40) > INSTRUCTION (30).
type SignalPriority int

const (
	PriorityInstruction SignalPriority = 30
	PriorityButton      SignalPriority = 40
	PriorityUserInput   SignalPriority = 50
	PriorityStop        SignalPriority = 100
)

// ControlSignal represents an incoming preemption or command event routed through Arbiter.
type ControlSignal struct {
	Priority  SignalPriority
	Source    string
	Timestamp time.Time
}

// Arbiter enforces strict priority arbitration (STOP > USER_INPUT > BUTTON > INSTRUCTION) and
// HandsOff chain-wake deduplication (2.0s active window / 0.5s tail settle grace).
type Arbiter struct {
	mu              sync.Mutex
	handsOffActive  time.Duration
	handsOffSettle  time.Duration
	handsOffUntil   time.Time
	lastWinner      ControlSignal
	lastUserInputAt time.Time
	suppressedCount int
}

// NewArbiter constructs an Arbiter with default 2.0s active + 0.5s settle HandsOff dedup windows.
func NewArbiter() *Arbiter {
	return &Arbiter{
		handsOffActive: 2000 * time.Millisecond,
		handsOffSettle: 500 * time.Millisecond,
	}
}

// Arbitrate decides whether incoming should preempt the currently active priority signal.
// PriorityStop ALWAYS wins immediately and clears HandsOff suppression.
// Lower-priority INSTRUCTION/BUTTON signals arriving during HandsOff grace (2.0s/0.5s after USER_INPUT)
// are cleanly suppressed to prevent duplicate chain-wake loops.
func (a *Arbiter) Arbitrate(incoming ControlSignal) (accepted bool, reason string) {
	if incoming.Timestamp.IsZero() {
		incoming.Timestamp = time.Now()
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	if incoming.Priority >= PriorityStop {
		a.lastWinner = incoming
		a.handsOffUntil = time.Time{}
		a.lastUserInputAt = time.Time{}
		return true, "stop_preempts_all"
	}

	if incoming.Priority == PriorityUserInput {
		// Deduplicate clustered chain-wake user inputs inside the 0.5s tail settle window while extending active grace.
		inTailSettle := !a.lastUserInputAt.IsZero() && incoming.Timestamp.Sub(a.lastUserInputAt) < a.handsOffSettle
		a.lastUserInputAt = incoming.Timestamp
		a.handsOffUntil = incoming.Timestamp.Add(a.handsOffActive)
		if inTailSettle {
			a.suppressedCount++
			return false, "handsoff_chain_wake_dedup"
		}
		a.lastWinner = incoming
		return true, "user_input_accepted"
	}

	// Suppress lower-priority button/instruction triggers while user HandsOff grace window is active.
	if !a.handsOffUntil.IsZero() && incoming.Timestamp.Before(a.handsOffUntil) {
		a.suppressedCount++
		return false, "suppressed_by_handsoff_grace"
	}

	if incoming.Priority < a.lastWinner.Priority && incoming.Timestamp.Sub(a.lastWinner.Timestamp) < a.handsOffSettle {
		a.suppressedCount++
		return false, "preempted_by_higher_priority"
	}

	a.lastWinner = incoming
	return true, "accepted"
}

// SuppressedCount returns how many lower-priority or chain-wake duplicate signals were safely dropped.
func (a *Arbiter) SuppressedCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.suppressedCount
}
