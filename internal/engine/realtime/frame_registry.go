package realtime

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

const defaultMaxSentFrames = 32

var (
	// ErrUnknownObservation indicates the model referenced an observation ID not recorded as sent.
	ErrUnknownObservation = errors.New("realtime: observation_id not found in sent-frame registry")

	// ErrDuplicateObservationID indicates an attempt to reuse an observation_id already registered.
	ErrDuplicateObservationID = errors.New("realtime: duplicate observation_id rejected")

	// ErrStaleAnnotationEpoch indicates the annotation envelope's epoch does not match current active epoch.
	ErrStaleAnnotationEpoch = errors.New("realtime: annotation epoch does not match active session epoch")

	// ErrObservationMismatch indicates session/epoch/turn/revision metadata in the envelope contradicts the sent record.
	ErrObservationMismatch = errors.New("realtime: annotation envelope metadata contradicts sent observation")

	// ErrObservationStaleGeometry indicates display topology or active target window changed (or live
	// revision is unavailable) since the referenced observation was captured; annotations MUST degrade
	// to speech/text instead of misdrawing.
	ErrObservationStaleGeometry = errors.New("realtime: display or target geometry changed since referenced observation")
)

// SentFrameRecord is an immutable geometry record stored whenever an observation is sent to a model.
type SentFrameRecord struct {
	ObservationID   string
	SessionID       string
	TurnID          string
	Epoch           uint64
	DisplayRevision uint64
	TargetRevision  uint64
	CapturedAt      time.Time
	Layout          domain.CompositionLayout
	SensitiveRects  []domain.Rect
}

// SentFrameRegistry keeps a bounded FIFO table of immutable sent-frame geometries plus a separate
// pending map for in-flight submissions (Codex P0-08, P1-04, P1-08, P1-09).
// Pending frames are resolvable during synchronous provider SubmitTurn callbacks without evicting
// committed frames; failed sends roll back cleanly without corrupting registry history.
type SentFrameRegistry struct {
	mu      sync.RWMutex
	maxSize int
	byID    map[string]SentFrameRecord
	pending map[string]SentFrameRecord
	order   []string
}

// NewSentFrameRegistry creates a bounded sent-frame registry (default capacity 32).
func NewSentFrameRegistry(maxSize int) *SentFrameRegistry {
	if maxSize <= 0 {
		maxSize = defaultMaxSentFrames
	}
	return &SentFrameRegistry{
		maxSize: maxSize,
		byID:    make(map[string]SentFrameRecord, maxSize),
		pending: make(map[string]SentFrameRecord, 4),
		order:   make([]string, 0, maxSize),
	}
}

func validateRecordInput(turnID string, snap domain.ObservationSnapshot) (SentFrameRecord, error) {
	if strings.TrimSpace(snap.ObservationID) == "" ||
		strings.TrimSpace(snap.SessionID) == "" ||
		strings.TrimSpace(turnID) == "" ||
		snap.Epoch == 0 {
		return SentFrameRecord{}, errors.New("realtime: observation requires non-empty id, session, turn_id, and epoch > 0")
	}
	if snap.DisplayRevision == 0 || snap.TargetRevision == 0 {
		return SentFrameRecord{}, errors.New("realtime: observation requires nonzero display_revision and target_revision")
	}
	if err := snap.Layout.Validate(); err != nil {
		return SentFrameRecord{}, fmt.Errorf("realtime: cannot record invalid layout: %w", err)
	}
	if snap.Layout.TopologyRevision != snap.DisplayRevision {
		return SentFrameRecord{}, errors.New("realtime: layout topology_revision must match observation display_revision")
	}
	return SentFrameRecord{
		ObservationID:   snap.ObservationID,
		SessionID:       snap.SessionID,
		TurnID:          turnID,
		Epoch:           snap.Epoch,
		DisplayRevision: snap.DisplayRevision,
		TargetRevision:  snap.TargetRevision,
		CapturedAt:      snap.CapturedAt,
		Layout:          cloneLayout(snap.Layout),
		SensitiveRects:  slices.Clone(snap.SensitiveRects),
	}, nil
}

// BeginPending stages an immutable frame record for an in-flight turn submission without
// evicting any committed frame. Rejects duplicate observation_id reuse (Codex P1-08).
func (r *SentFrameRegistry) BeginPending(turnID string, snap domain.ObservationSnapshot) error {
	rec, err := validateRecordInput(turnID, snap)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byID[rec.ObservationID]; exists {
		return ErrDuplicateObservationID
	}
	if _, exists := r.pending[rec.ObservationID]; exists {
		return ErrDuplicateObservationID
	}
	r.pending[rec.ObservationID] = rec
	return nil
}

// CommitPending promotes a staged observation into the bounded FIFO committed history once the
// provider accepts the turn. If Clear() ran concurrently, CommitPending is a safe no-op.
func (r *SentFrameRegistry) CommitPending(obsID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.pending[obsID]
	if !ok {
		return
	}
	delete(r.pending, obsID)
	if len(r.order) >= r.maxSize {
		evict := r.order[0]
		r.order[0] = ""
		r.order = r.order[1:]
		delete(r.byID, evict)
	}
	r.order = append(r.order, rec.ObservationID)
	r.byID[rec.ObservationID] = rec
}

// RollbackPending discards a staged observation when pre-flight budget, freshness, or provider
// submission fails, leaving committed history untouched.
func (r *SentFrameRegistry) RollbackPending(obsID string) {
	r.mu.Lock()
	delete(r.pending, obsID)
	r.mu.Unlock()
}

// RecordSent atomically stages and commits snap for turnID.
func (r *SentFrameRegistry) RecordSent(turnID string, snap domain.ObservationSnapshot) error {
	if err := r.BeginPending(turnID, snap); err != nil {
		return err
	}
	r.CommitPending(snap.ObservationID)
	return nil
}

// ResolveForAnnotation verifies that env matches a recorded sent (or active pending) observation
// AND that session, turn, active epoch, and nonzero live display/target revisions all agree strictly.
func (r *SentFrameRegistry) ResolveForAnnotation(
	env dsl.AnnotationEnvelope,
	currentEpoch uint64,
	currentDisplayRev uint64,
	currentTargetRev uint64,
) (SentFrameRecord, error) {
	if err := env.Validate(); err != nil {
		return SentFrameRecord{}, err
	}
	if currentEpoch == 0 || env.Epoch != currentEpoch {
		return SentFrameRecord{}, ErrStaleAnnotationEpoch
	}
	// Fail closed whenever live display or target revision is unavailable (Codex P1-09).
	if currentDisplayRev == 0 || currentTargetRev == 0 {
		return SentFrameRecord{}, ErrObservationStaleGeometry
	}

	r.mu.RLock()
	rec, ok := r.byID[env.ObservationID]
	if !ok {
		rec, ok = r.pending[env.ObservationID]
	}
	r.mu.RUnlock()
	if !ok {
		return SentFrameRecord{}, ErrUnknownObservation
	}

	if rec.SessionID != env.SessionID || rec.Epoch != env.Epoch || rec.TurnID != env.TurnID {
		return SentFrameRecord{}, ErrObservationMismatch
	}
	if rec.DisplayRevision != env.DisplayRevision || rec.TargetRevision != env.TargetRevision {
		return SentFrameRecord{}, ErrObservationMismatch
	}
	if rec.DisplayRevision != currentDisplayRev || rec.TargetRevision != currentTargetRev {
		return SentFrameRecord{}, ErrObservationStaleGeometry
	}

	rec.Layout = cloneLayout(rec.Layout)
	return rec, nil
}

// Clear removes all committed and pending sent-frame geometries (called on epoch revocation / stop).
func (r *SentFrameRegistry) Clear() {
	r.mu.Lock()
	r.byID = make(map[string]SentFrameRecord, r.maxSize)
	r.pending = make(map[string]SentFrameRecord, 4)
	r.order = r.order[:0]
	r.mu.Unlock()
}

// Len returns the number of currently committed sent observations.
func (r *SentFrameRegistry) Len() int {
	r.mu.RLock()
	n := len(r.byID)
	r.mu.RUnlock()
	return n
}

func cloneLayout(in domain.CompositionLayout) domain.CompositionLayout {
	out := in
	out.Tiles = slices.Clone(in.Tiles)
	return out
}
