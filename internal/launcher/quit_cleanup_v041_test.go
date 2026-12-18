package launcher

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestV041OrchestratorCleanQuitStopsTrackedChildrenAndRemovesSockets(t *testing.T) {
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	stateDir := t.TempDir()

	orch, err := New(Config{
		BinDir:   binDir,
		StateDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New Orchestrator: %v", err)
	}
	sockPath := orch.ControlSocketPath()
	if _, err := os.Stat(sockPath); err != nil {
		t.Fatalf("expected control socket %q to exist before Close: %v", sockPath, err)
	}

	// Attach a real bounded sleeping child process to mcpProcs so Close() MUST reap it cleanly
	// without leaving an orphan child on Quit (Workstream 4 clean-quit verification).
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", "ping -n 30 127.0.0.1 >NUL")
	} else {
		cmd = exec.Command("/bin/sh", "-c", "sleep 30")
	}
	mp, err := startManaged(cmd)
	if err != nil {
		t.Fatalf("startManaged child: %v", err)
	}

	orch.mu.Lock()
	orch.mcpProcs[mp] = struct{}{}
	orch.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := orch.Close(ctx); err != nil {
		t.Fatalf("Orchestrator.Close: %v", err)
	}

	select {
	case <-mp.done:
		// Child reaped cleanly!
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("tracked child process was NOT terminated by Orchestrator.Close (orphan leak)")
	}

	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("expected control socket %q to be removed on Close, stat err=%v", filepath.Base(sockPath), err)
	}
}
