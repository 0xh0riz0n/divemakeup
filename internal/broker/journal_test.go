package broker

import (
	"errors"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestActionJournalLIFOUndoAndFailClosedInvariants(t *testing.T) {
	j := NewActionJournal(8)
	if _, err := j.PopUndo(1); !errors.Is(err, ErrJournalEmpty) {
		t.Fatalf("expected ErrJournalEmpty, got %v", err)
	}

	j.Record(JournalEntry{
		ActionID:   "a1",
		Epoch:      1,
		Kind:       domain.ActionText,
		Summary:    "Type hello",
		Reversible: true,
		InverseAction: &domain.Action{
			Kind: domain.ActionHotkey,
			Keys: []string{"Cmd", "Z"},
		},
	})
	j.Record(JournalEntry{
		ActionID:   "a2",
		Epoch:      1,
		Kind:       domain.ActionClick,
		Summary:    "Confirm payment",
		Reversible: false,
	})

	// Irreversible top entry MUST fail closed.
	if _, err := j.PopUndo(1); !errors.Is(err, ErrUndoIrreversible) {
		t.Fatalf("expected ErrUndoIrreversible, got %v", err)
	}

	// Wrong epoch MUST fail closed.
	if _, err := j.PopUndo(2); !errors.Is(err, ErrUndoEpochMismatch) {
		t.Fatalf("expected ErrUndoEpochMismatch, got %v", err)
	}

	// Recording a reversible entry on top pops cleanly in LIFO order.
	j.Record(JournalEntry{
		ActionID:      "a3",
		Epoch:         1,
		Kind:          domain.ActionText,
		Summary:       "Rename file",
		Reversible:    true,
		InverseAction: &domain.Action{Kind: domain.ActionHotkey, Keys: []string{"Cmd", "Z"}},
	})
	e, err := j.PopUndo(1)
	if err != nil || e.ActionID != "a3" || e.InverseAction == nil {
		t.Fatalf("expected LIFO pop a3, got %+v err=%v", e, err)
	}

	// Epoch change clears prior entries.
	j.ClearOnEpochChange(2)
	if j.Len() != 0 {
		t.Fatalf("expected empty journal after epoch change, got %d", j.Len())
	}
}
