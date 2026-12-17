package mygoadapter

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/web-casa/divemakeup/internal/config"
)

func TestSecretStoreServiceIDAndAllowlistGuards(t *testing.T) {
	ss := NewSecretStore("")
	if ss.ServiceID() != config.DefaultServiceID {
		t.Fatalf("expected default service ID %q, got %q", config.DefaultServiceID, ss.ServiceID())
	}
	custom := NewSecretStore("com.webcasa.divemakeup.test")
	if custom.ServiceID() != "com.webcasa.divemakeup.test" {
		t.Fatalf("unexpected custom service ID: %q", custom.ServiceID())
	}

	// Unallowlisted keys MUST be rejected BEFORE touching the OS keyring.
	for _, badKey := range []config.SecretKey{"", "arbitrary.key", "system.ssh.private_key"} {
		if _, err := ss.Get(badKey); !errors.Is(err, config.ErrInvalidSecretKey) {
			t.Fatalf("Get(%q): expected ErrInvalidSecretKey, got %v", badKey, err)
		}
		if err := ss.Set(badKey, []byte("val")); !errors.Is(err, config.ErrInvalidSecretKey) {
			t.Fatalf("Set(%q): expected ErrInvalidSecretKey, got %v", badKey, err)
		}
		if err := ss.Delete(badKey); !errors.Is(err, config.ErrInvalidSecretKey) {
			t.Fatalf("Delete(%q): expected ErrInvalidSecretKey, got %v", badKey, err)
		}
		if _, err := ss.Has(badKey); !errors.Is(err, config.ErrInvalidSecretKey) {
			t.Fatalf("Has(%q): expected ErrInvalidSecretKey, got %v", badKey, err)
		}
	}

	// Oversized secrets MUST fail closed BEFORE touching the OS keyring.
	oversized := bytes.Repeat([]byte("x"), config.MaxSecretSize+1)
	if err := ss.Set(config.SecretKeyQwenAPIKey, oversized); !errors.Is(err, config.ErrSecretTooLarge) {
		t.Fatalf("expected ErrSecretTooLarge, got %v", err)
	}

	// ReadOnly view exposes ONLY SecretReader (Get/Has) and MUST NOT implement SecretStore (Set/Delete).
	ro := ss.ReadOnly()
	if _, ok := ro.(config.SecretStore); ok {
		t.Fatal("ReadOnly() view must not expose Set/Delete SecretStore capability")
	}
	if _, err := ro.Get("invalid.key"); !errors.Is(err, config.ErrInvalidSecretKey) {
		t.Fatalf("ReadOnly().Get invalid key: expected ErrInvalidSecretKey, got %v", err)
	}
}

func TestM1PermissionsEnforceMinimalAllowlist(t *testing.T) {
	// Any permission outside ScreenRecording + Microphone MUST be rejected in M1 (ADR-0002).
	for _, disallowed := range []M1Permission{
		"",
		"accessibility",
		"input-monitoring",
		"full-disk-access",
		"apple-events",
	} {
		if _, err := CheckM1Permission(disallowed); !errors.Is(err, ErrPermissionDisallowedInM1) {
			t.Fatalf("CheckM1Permission(%q): expected ErrPermissionDisallowedInM1, got %v", disallowed, err)
		}
		if _, err := RequestM1Permission(context.Background(), disallowed); !errors.Is(err, ErrPermissionDisallowedInM1) {
			t.Fatalf("RequestM1Permission(%q): expected ErrPermissionDisallowedInM1, got %v", disallowed, err)
		}
		if err := OpenM1PermissionSettings(disallowed); !errors.Is(err, ErrPermissionDisallowedInM1) {
			t.Fatalf("OpenM1PermissionSettings(%q): expected ErrPermissionDisallowedInM1, got %v", disallowed, err)
		}
	}

	// Checking the two allowed M1 permissions MUST succeed cleanly without prompting.
	rep, err := CheckAllM1Permissions()
	if err != nil {
		t.Fatalf("CheckAllM1Permissions: %v", err)
	}
	if rep.ScreenRecording == "" || rep.Microphone == "" {
		t.Fatalf("expected populated normalized statuses, got %+v", rep)
	}

	// P1-7 & P2-5 regressions: macOS MUST NEVER treat ErrUnsupported as ungated PermissionNotRequired,
	// and ScreenRecordingRelaunchRequired MUST only fire after guiding the user to Settings on darwin.
	if isKnownUngated("darwin", PermissionScreenRecording) || isKnownUngated("darwin", PermissionMicrophone) {
		t.Fatal("darwin permissions must never be treated as ungated PermissionNotRequired")
	}
	if !isKnownUngated("windows", PermissionScreenRecording) || isKnownUngated("windows", PermissionMicrophone) {
		t.Fatal("windows ScreenRecording is ungated while Microphone is consent-gated")
	}
	if ScreenRecordingRelaunchRequired("darwin", PermissionDenied, false) {
		t.Fatal("initial denied state before guiding user to Settings must not claim relaunch required")
	}
	if !ScreenRecordingRelaunchRequired("darwin", PermissionDenied, true) {
		t.Fatal("returning from Settings on darwin while not yet granted should indicate relaunch required")
	}
	if ScreenRecordingRelaunchRequired("darwin", PermissionGranted, true) || ScreenRecordingRelaunchRequired("windows", PermissionDenied, true) {
		t.Fatal("relaunch should not be required when granted or on non-darwin")
	}

	// P1-8 regression: concurrent first microphone checks MUST be race-free.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = CheckM1Permission(PermissionMicrophone)
		}()
	}
	wg.Wait()
}
