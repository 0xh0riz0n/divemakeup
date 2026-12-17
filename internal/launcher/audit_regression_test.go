package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassifyBrokerExitCauseSecretFree(t *testing.T) {
	cases := []struct {
		stderr string
		want   string
	}{
		{"takeover watcher failed: macos_input_monitoring_required", "macos_input_monitoring_required"},
		{"CGEventTap failed: macos_accessibility_required", "macos_accessibility_required"},
		{"os_execution_permission_required on host", "os_execution_permission_required"},
		{"sqlite error: database is locked", "store_locked"},
		{"state path rejected: symlink / reparse point detected", "unsafe_db_path"},
		{"random secret Bearer sk-1234567890", ""},
	}
	for _, tc := range cases {
		got := classifyBrokerExitCause(tc.stderr)
		if got != tc.want {
			t.Fatalf("classifyBrokerExitCause(%q) = %q, want %q", tc.stderr, got, tc.want)
		}
		if strings.Contains(got, "sk-") {
			t.Fatalf("classified cause leaked secret: %q", got)
		}
	}
}

func TestCreateShortRuntimeDirUnderSocketLimit(t *testing.T) {
	// Simulate an overly long MSIX virtualized TEMP directory (>110 bytes) to confirm fallback stays short.
	longBase := filepath.Join(t.TempDir(), strings.Repeat("msix_virtualized_local_cache_segment_", 3))
	if err := os.MkdirAll(longBase, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	t.Setenv("TMPDIR", longBase)
	t.Setenv("TEMP", longBase)
	t.Setenv("TMP", longBase)

	dir, err := createShortRuntimeDir()
	if err != nil {
		t.Fatalf("createShortRuntimeDir: %v", err)
	}
	defer os.RemoveAll(dir)

	sockPath := filepath.Join(dir, "launcher.sock")
	if len(sockPath) > 95 {
		t.Fatalf("socket path exceeds safe 95-byte AF_UNIX ceiling (%d bytes): %s", len(sockPath), sockPath)
	}
}
