//go:build !windows

package launcher

import (
	"os"
	"os/exec"
	"syscall"
)

// ChildGuard manages lifecycle cleanup of non-watchdog child processes.
// On Unix, dive-launcher explicitly orchestrates ordered shutdown via authenticated IPC
// followed by SIGTERM and bounded SIGKILL fallback.
type ChildGuard struct{}

func newChildGuard() (*ChildGuard, error) {
	return &ChildGuard{}, nil
}

func (g *ChildGuard) Attach(_ int) error {
	return nil
}

func (g *ChildGuard) Close() error {
	return nil
}

func configureBackgroundCmd(_ *exec.Cmd) {}

func sendGracefulStop(p *os.Process) error {
	if p == nil {
		return nil
	}
	return p.Signal(syscall.SIGTERM)
}
