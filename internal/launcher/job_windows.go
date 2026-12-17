//go:build windows

package launcher

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ChildGuard owns a Win32 Job Object configured with JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
// so UI, approval, and proposer children never linger as orphans if dive-launcher terminates
// unexpectedly. dive-supervisor is intentionally NOT attached so it can finish releasing
// app-owned InputLedger keys/buttons if dive-broker crashes (Codex P1).
type ChildGuard struct {
	mu     sync.Mutex
	handle windows.Handle
}

func newChildGuard() (*ChildGuard, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("launcher: CreateJobObject: %w", err)
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		h,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("launcher: SetInformationJobObject: %w", err)
	}
	return &ChildGuard{handle: h}, nil
}

// Attach assigns pid to the launcher's Win32 Job Object while holding g.mu so Close() cannot
// race and close the Job handle concurrently (Codex P1-17).
func (g *ChildGuard) Attach(pid int) error {
	if g == nil || pid <= 0 {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.handle == 0 {
		return errors.New("launcher: Windows Job Object already closed")
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("launcher: OpenProcess(%d): %w", pid, err)
	}
	defer func() { _ = windows.CloseHandle(proc) }()
	if err := windows.AssignProcessToJobObject(g.handle, proc); err != nil {
		return fmt.Errorf("launcher: AssignProcessToJobObject(%d): %w", pid, err)
	}
	return nil
}

// Close closes the Job Object handle cleanly.
func (g *ChildGuard) Close() error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	h := g.handle
	g.handle = 0
	g.mu.Unlock()
	if h != 0 {
		return windows.CloseHandle(h)
	}
	return nil
}

// configureBackgroundCmd applies CREATE_NO_WINDOW so console helpers (broker/supervisor/mcp)
// spawned by windowsgui dive-launcher.exe never flash console windows or steal focus (Codex P2).
func configureBackgroundCmd(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
}

func sendGracefulStop(_ *os.Process) error {
	// Windows does not deliver POSIX SIGTERM via os.Process.Signal; dive-launcher uses
	// authenticated MsgBrokerShutdown IPC first, falling back to Process.Kill on timeout.
	return errors.New("windows: SIGTERM unsupported; use authenticated IPC shutdown")
}
