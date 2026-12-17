package broker

import (
	"errors"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

const defaultMaxJournalEntries = 128

var (
	// ErrJournalEmpty indicates there are no reversible actions recorded in the journal.
	ErrJournalEmpty = errors.New("broker: action journal is empty")
	// ErrUndoIrreversible fails closed when the top journal entry is marked irreversible or lacks an inverse action.
	ErrUndoIrreversible = errors.New("broker: action is irreversible and cannot be undone automatically")
	// ErrUndoEpochMismatch prevents undoing actions belonging to a superseded/revoked epoch.
	ErrUndoEpochMismatch = errors.New("broker: journal entry belongs to a revoked epoch")
)

// JournalEntry records one executed desktop action and its optional deterministic inverse action.
type JournalEntry struct {
	ActionID      string
	Epoch         uint64
	Kind          domain.ActionKind
	Summary       string
	Reversible    bool
	InverseAction *domain.Action
	RecordedAt    time.Time
}

// ActionJournal maintains a bounded thread-safe LIFO stack of executed actions for safe reverse-order Undo.
// Epoch revocations invalidate prior entries so stale actions can never be undone across sessions.
type ActionJournal struct {
	mu      sync.Mutex
	maxSize int
	entries []JournalEntry
}

// NewActionJournal constructs a bounded reversible action journal.
func NewActionJournal(maxSize int) *ActionJournal {
	if maxSize <= 0 {
		maxSize = defaultMaxJournalEntries
	}
	return &ActionJournal{maxSize: maxSize}
}

// Record appends a completed action entry onto the journal stack.
func (j *ActionJournal) Record(entry JournalEntry) {
	if entry.RecordedAt.IsZero() {
		entry.RecordedAt = time.Now()
	}
	if entry.InverseAction != nil {
		cp := *entry.InverseAction
		cp.Keys = append([]string(nil), cp.Keys...)
		entry.InverseAction = &cp
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.entries) >= j.maxSize {
		copy(j.entries, j.entries[1:])
		j.entries[len(j.entries)-1] = entry
		return
	}
	j.entries = append(j.entries, entry)
}

// PopUndo pops the most recent entry if and only if it belongs to activeEpoch and is strictly reversible.
// Fails closed without popping when irreversible or epoch-mismatched.
func (j *ActionJournal) PopUndo(activeEpoch uint64) (JournalEntry, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.entries) == 0 {
		return JournalEntry{}, ErrJournalEmpty
	}
	top := j.entries[len(j.entries)-1]
	if top.Epoch != activeEpoch {
		return JournalEntry{}, ErrUndoEpochMismatch
	}
	if !top.Reversible || top.InverseAction == nil {
		return JournalEntry{}, ErrUndoIrreversible
	}
	j.entries = j.entries[:len(j.entries)-1]
	return top, nil
}

// ClearOnEpochChange wipes journal entries from superseded epochs and zeroes backing-array slots (Pi P2-5).
func (j *ActionJournal) ClearOnEpochChange(newEpoch uint64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	kept := j.entries[:0]
	for _, e := range j.entries {
		if e.Epoch == newEpoch {
			kept = append(kept, e)
		}
	}
	clear(j.entries[len(kept):])
	j.entries = kept
}

// Len returns the current number of recorded journal entries.
func (j *ActionJournal) Len() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.entries)
}
