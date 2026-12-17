package executor

import (
	"errors"
	"testing"
)

func TestLinuxKeyReleaseTrackerRoundtripConcurrencyAndTransientAEC(t *testing.T) {
	tr := NewLinuxKeyReleaseTracker()
	tr.MarkPressed("Ctrl")
	tr.MarkPressed("Shift")

	// nil releaseFn MUST fail closed and keep all held keys (Pi P1-4).
	if err := tr.ReleaseAllWithRoundtrip(nil, func() error { return nil }); !errors.Is(err, ErrNilReleaseHandler) || tr.HeldCount() != 2 {
		t.Fatalf("nil releaseFn must fail closed without clearing heldKeys: err=%v held=%d", err, tr.HeldCount())
	}

	// Failed compositor roundtrip MUST NOT clear held keys (fail-closed!).
	err := tr.ReleaseAllWithRoundtrip(func(string) error { return nil }, func() error {
		return errors.New("compositor disconnected")
	})
	if !errors.Is(err, ErrRoundtripUnconfirmed) || tr.HeldCount() != 2 {
		t.Fatalf("failed roundtrip must keep held keys intact: err=%v held=%d", err, tr.HeldCount())
	}

	// Concurrent re-press during release/roundtrip MUST preserve the newly pressed key generation (Pi P1-5).
	if err := tr.ReleaseAllWithRoundtrip(func(k string) error {
		if k == "Ctrl" {
			tr.MarkPressed("Ctrl") // concurrent re-press!
		}
		return nil
	}, func() error { return nil }); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tr.HeldCount() != 1 {
		t.Fatalf("re-pressed Ctrl must remain held (Shift cleared), got held=%d", tr.HeldCount())
	}

	// Final confirmed release clears remaining Ctrl.
	if err := tr.ReleaseAllWithRoundtrip(func(string) error { return nil }, func() error { return nil }); err != nil || tr.HeldCount() != 0 {
		t.Fatalf("confirmed roundtrip should clear held keys: err=%v held=%d", err, tr.HeldCount())
	}

	// Transient PulseAudio/PipeWire AEC modules: multi-register + nil unloadFn fail-closed.
	tr.RegisterTransientAECModule("pa-aec-42")
	tr.RegisterTransientAECModule("pa-aec-43")
	if err := tr.CleanupTransientAEC(nil); !errors.Is(err, ErrNilReleaseHandler) {
		t.Fatalf("nil unloadFn must fail closed, got %v", err)
	}
	var unloaded []string
	if err := tr.CleanupTransientAEC(func(id string) error { unloaded = append(unloaded, id); return nil }); err != nil || len(unloaded) != 2 {
		t.Fatalf("CleanupTransientAEC failed: unloaded=%v err=%v", unloaded, err)
	}
}
