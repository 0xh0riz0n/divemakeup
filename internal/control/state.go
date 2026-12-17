package control

import "sync"

// ConnectionState tracks model/network link lifecycle orthogonally to media and control.
type ConnectionState string

const (
	ConnDisconnected ConnectionState = "disconnected"
	ConnConnecting   ConnectionState = "connecting"
	ConnReady        ConnectionState = "ready"
	ConnRecovering   ConnectionState = "recovering"
)

// MediaState tracks voice/audio duplex state.
type MediaState string

const (
	MediaMuted     MediaState = "muted"
	MediaListening MediaState = "listening"
	MediaSpeaking  MediaState = "speaking"
	MediaDuplex    MediaState = "duplex"
)

// ControlState tracks desktop control authority.
type ControlState string

const (
	ControlObserver  ControlState = "observer" // Read-only Tutor mode
	ControlArmed     ControlState = "armed"
	ControlExecuting ControlState = "executing"
	ControlSuspended ControlState = "suspended"
)

// ApprovalState tracks pending human approval gate state.
type ApprovalState string

const (
	ApprovalNone     ApprovalState = "none"
	ApprovalPending  ApprovalState = "pending"
	ApprovalConsumed ApprovalState = "consumed"
	ApprovalExpired  ApprovalState = "expired"
)

// HealthState tracks critical subsystem liveness (monitoring hooks, capture, self-pollution).
type HealthState string

const (
	HealthHealthy  HealthState = "healthy"
	HealthDegraded HealthState = "degraded"
	HealthUnsafe   HealthState = "unsafe"
)

// StateSnapshot captures all five orthogonal axes plus the current epoch at a point in time.
type StateSnapshot struct {
	Epoch      uint64
	Connection ConnectionState
	Media      MediaState
	Control    ControlState
	Approval   ApprovalState
	Health     HealthState
}

// StateMachine coordinates the five orthogonal runtime axes safely under concurrent access.
type StateMachine struct {
	mu    sync.RWMutex
	state StateSnapshot
}

// NewStateMachine initializes a conservative, read-only default state.
func NewStateMachine(initialEpoch uint64) *StateMachine {
	return &StateMachine{
		state: StateSnapshot{
			Epoch:      initialEpoch,
			Connection: ConnDisconnected,
			Media:      MediaMuted,
			Control:    ControlObserver,
			Approval:   ApprovalNone,
			Health:     HealthHealthy,
		},
	}
}

// Snapshot returns a copy of the five orthogonal axes.
func (s *StateMachine) Snapshot() StateSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

func (s *StateMachine) SetConnection(c ConnectionState) {
	s.mu.Lock()
	s.state.Connection = c
	s.mu.Unlock()
}

// SetConnectionForEpoch applies the update only if expectedEpoch matches the active epoch.
func (s *StateMachine) SetConnectionForEpoch(expectedEpoch uint64, c ConnectionState) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Epoch != expectedEpoch {
		return false
	}
	s.state.Connection = c
	return true
}

func (s *StateMachine) SetMedia(m MediaState) {
	s.mu.Lock()
	s.state.Media = m
	s.mu.Unlock()
}

// SetMediaForEpoch applies the update only if expectedEpoch matches the active epoch.
func (s *StateMachine) SetMediaForEpoch(expectedEpoch uint64, m MediaState) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Epoch != expectedEpoch {
		return false
	}
	s.state.Media = m
	return true
}

// SetControl updates control state while enforcing HealthUnsafe fail-closed guards:
// ControlExecuting and ControlArmed are forbidden whenever Health == HealthUnsafe.
func (s *StateMachine) SetControl(c ControlState) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Health == HealthUnsafe && (c == ControlExecuting || c == ControlArmed) {
		return false
	}
	s.state.Control = c
	return true
}

// SetControlForEpoch enforces both epoch freshness and HealthUnsafe guards.
func (s *StateMachine) SetControlForEpoch(expectedEpoch uint64, c ControlState) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Epoch != expectedEpoch {
		return false
	}
	if s.state.Health == HealthUnsafe && (c == ControlExecuting || c == ControlArmed) {
		return false
	}
	s.state.Control = c
	return true
}

func (s *StateMachine) SetApproval(a ApprovalState) {
	s.mu.Lock()
	s.state.Approval = a
	s.mu.Unlock()
}

// SetApprovalForEpoch applies the update only if expectedEpoch matches the active epoch.
func (s *StateMachine) SetApprovalForEpoch(expectedEpoch uint64, a ApprovalState) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Epoch != expectedEpoch {
		return false
	}
	s.state.Approval = a
	return true
}

func (s *StateMachine) SetHealth(h HealthState) {
	s.mu.Lock()
	s.state.Health = h
	if h == HealthUnsafe && (s.state.Control == ControlExecuting || s.state.Control == ControlArmed) {
		s.state.Control = ControlSuspended
	}
	s.mu.Unlock()
}

// OnEpochRevoked atomically aligns state axes when an execution epoch is revoked:
// execution suspends, any pending approval expires, and ALL active media states
// (including MediaListening, MediaSpeaking, MediaDuplex) transition unconditionally to MediaMuted.
func (s *StateMachine) OnEpochRevoked(newEpoch uint64) {
	s.mu.Lock()
	if newEpoch > s.state.Epoch {
		s.state.Epoch = newEpoch
		if s.state.Control == ControlExecuting || s.state.Control == ControlArmed {
			s.state.Control = ControlSuspended
		}
		if s.state.Approval == ApprovalPending {
			s.state.Approval = ApprovalExpired
		}
		s.state.Media = MediaMuted
	}
	s.mu.Unlock()
}
