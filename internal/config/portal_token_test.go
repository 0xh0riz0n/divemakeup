package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPortalRestoreTokenAtomic0600SymlinkAndSizeCap(t *testing.T) {
	dir := t.TempDir()
	tokPath := filepath.Join(dir, "portal_restore_token")
	if err := SavePortalRestoreToken(tokPath, "tok-abc-123"); err != nil {
		t.Fatalf("SavePortalRestoreToken: %v", err)
	}
	gotTok, err := LoadPortalRestoreToken(tokPath)
	if err != nil || gotTok != "tok-abc-123" {
		t.Fatalf("LoadPortalRestoreToken mismatch: %q err=%v", gotTok, err)
	}

	// Oversized file MUST fail closed on Load.
	bigPath := filepath.Join(dir, "big_token")
	_ = os.WriteFile(bigPath, []byte(strings.Repeat("x", 5000)), 0o600)
	if _, err := LoadPortalRestoreToken(bigPath); !errors.Is(err, ErrInvalidPortalTokenPath) {
		t.Fatalf("oversized restore_token must fail closed, got %v", err)
	}

	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "sym_token")
		_ = os.Symlink(tokPath, link)
		if err := SavePortalRestoreToken(link, "evil"); !errors.Is(err, ErrInvalidPortalTokenPath) {
			t.Fatalf("symlink restore_token save must be rejected, got %v", err)
		}
		if _, err := LoadPortalRestoreToken(link); !errors.Is(err, ErrInvalidPortalTokenPath) {
			t.Fatalf("symlink restore_token load must be rejected, got %v", err)
		}
	}
}
