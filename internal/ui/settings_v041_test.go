package ui

import (
	"errors"
	"slices"
	"testing"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

type fakeShortcutRegistrar struct {
	ops    []string
	regErr map[string]error
}

func (f *fakeShortcutRegistrar) Register(acc string, _ func()) error {
	f.ops = append(f.ops, "reg:"+acc)
	if f.regErr != nil {
		if err, ok := f.regErr[acc]; ok {
			return err
		}
	}
	return nil
}

func (f *fakeShortcutRegistrar) Unregister(acc string) {
	f.ops = append(f.ops, "unreg:"+acc)
}

func TestV041RebindGlobalShortcutPairTransactionAndConflict(t *testing.T) {
	// 1. Two-phase commit: registers BOTH new shortcuts BEFORE unregistering EITHER old shortcut (Pi Shard 3 P1-1).
	reg := &fakeShortcutRegistrar{}
	p, s, err := RebindGlobalShortcutPairAtomically(
		reg,
		"CmdOrCtrl+Shift+Space", "CmdOrCtrl+Alt+Shift+E",
		"CmdOrCtrl+Shift+D", "CmdOrCtrl+Alt+Shift+X",
		func() {}, func() {},
	)
	if err != nil || p != "CmdOrCtrl+Shift+D" || s != "CmdOrCtrl+Alt+Shift+X" {
		t.Fatalf("pair commit failed: p=%q s=%q err=%v", p, s, err)
	}
	wantOps := []string{
		"reg:CmdOrCtrl+Shift+D",
		"reg:CmdOrCtrl+Alt+Shift+X",
		"unreg:CmdOrCtrl+Shift+Space",
		"unreg:CmdOrCtrl+Alt+Shift+E",
	}
	if !slices.Equal(reg.ops, wantOps) {
		t.Fatalf("expected 2-phase register-both THEN unregister-both, got %v", reg.ops)
	}

	// 2. Partial failure (2nd shortcut conflicts): MUST roll back 1st new registration and NEVER unregister old bindings!
	stopErr := errors.New("os hotkey already registered")
	reg2 := &fakeShortcutRegistrar{regErr: map[string]error{"CmdOrCtrl+Alt+Shift+Z": stopErr}}
	p, s, err = RebindGlobalShortcutPairAtomically(
		reg2,
		"CmdOrCtrl+Shift+Space", "CmdOrCtrl+Alt+Shift+E",
		"CmdOrCtrl+Shift+D", "CmdOrCtrl+Alt+Shift+Z",
		func() {}, func() {},
	)
	if !errors.Is(err, stopErr) || p != "CmdOrCtrl+Shift+Space" || s != "CmdOrCtrl+Alt+Shift+E" {
		t.Fatalf("expected full rollback retaining old pair, got p=%q s=%q err=%v", p, s, err)
	}
	wantRollback := []string{
		"reg:CmdOrCtrl+Shift+D",
		"reg:CmdOrCtrl+Alt+Shift+Z",
		"unreg:CmdOrCtrl+Shift+D",
	}
	if !slices.Equal(reg2.ops, wantRollback) {
		t.Fatalf("expected immediate rollback of new PTT without unregistering old pair, got %v", reg2.ops)
	}

	// 3. Super+L (emitted by MyGo on Windows/Linux for Win+L) MUST be blocked by DetectHotkeyConflict (Pi Shard 3 P2-2).
	if conflict, _ := config.DetectHotkeyConflict("Super+L"); !conflict {
		t.Fatal("Super+L MUST trigger reservedOSHotkeys['win+l'] conflict")
	}
	if err := config.ValidateHotkeyPair("CmdOrCtrl+Shift+Space", "CmdOrCtrl+Shift+Space"); !errors.Is(err, config.ErrHotkeyCollision) {
		t.Fatalf("expected ErrHotkeyCollision, got %v", err)
	}

	// 4. Host-equivalent accelerator is a safe no-op!
	reg3 := &fakeShortcutRegistrar{}
	hostDefault := parseShortcutOrDefault(config.DefaultTogglePTTHotkey, config.DefaultTogglePTTHotkey).Accelerator()
	got, err := RebindGlobalShortcutAtomically(reg3, config.DefaultTogglePTTHotkey, hostDefault, func() {})
	if err != nil || len(reg3.ops) != 0 || got != config.DefaultTogglePTTHotkey {
		t.Fatalf("host-equivalent shortcut rebind should be no-op, got acc=%q err=%v ops=%v", got, err, reg3.ops)
	}
}

func TestV041ControlSectionPortableCmdOrCtrlCancelResetAndAnnotPointer(t *testing.T) {
	// 1. ApplyToConfig MUST preserve portable CmdOrCtrl defaults instead of freezing OS-specific Ctrl/Super (Pi Shard 3 P2-1).
	cfg := config.DefaultConfig()
	sec := NewV041ControlSection(cfg)
	out := config.DefaultConfig()
	sec.ApplyToConfig(&out)
	if out.UI.TogglePTTHotkey != config.DefaultTogglePTTHotkey || out.UI.EmergencyStopHotkey != config.DefaultEmergencyStopHotkey {
		t.Fatalf("ApplyToConfig clobbered portable CmdOrCtrl defaults: %+v", out.UI)
	}

	// 2. CancelPendingUpdateCheck MUST reset CheckingUpdate=false so the button never sticks (Pi Shard 3 P1-3).
	sec.CheckingUpdate.Set(true)
	sec.CancelPendingUpdateCheck()
	if sec.CheckingUpdate.Get() {
		t.Fatal("CancelPendingUpdateCheck MUST reset CheckingUpdate to false")
	}

	// 3. Verify AnnotPointer in OverlayStore + accessible bounds + epoch revocation clear.
	store := NewOverlayStore(1, false)
	ptrCmd := dsl.AnnotationCommand{
		Op:     dsl.AnnotPointer,
		ID:     "ptr-v041",
		Points: []domain.Point{{X: 250, Y: 180}},
		Color:  "#2563EB",
	}
	if err := store.Apply(1, ptrCmd); err != nil {
		t.Fatalf("OverlayStore.Apply AnnotPointer: %v", err)
	}
	x, y, w, h := AnnotationAccessibleBounds(ptrCmd)
	if w <= 0 || h <= 0 || x > 250 || y > 180 {
		t.Fatalf("unexpected pointer accessible bounds: x=%v y=%v w=%v h=%v", x, y, w, h)
	}
	store.OnEpochRevoked(2)
	_, items, _ := store.Snapshot()
	if len(items) != 0 {
		t.Fatalf("expected pointer cleared on epoch revocation, got %d items", len(items))
	}
}
