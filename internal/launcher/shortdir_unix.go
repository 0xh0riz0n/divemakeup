//go:build !windows

package launcher

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/web-casa/divemakeup/internal/ipc"
)

func createShortRuntimeDir() (string, error) {
	rtDir, err := os.MkdirTemp("", "dv-")
	if err != nil {
		return "", fmt.Errorf("launcher: create short runtime dir: %w", err)
	}
	if ipc.ValidateSocketPath(filepath.Join(rtDir, "b.sock")) == nil {
		return rtDir, nil
	}
	_ = os.RemoveAll(rtDir)
	rtDir, err = os.MkdirTemp("/tmp", "dv-")
	if err != nil {
		return "", fmt.Errorf("launcher: create fallback /tmp runtime dir: %w", err)
	}
	return rtDir, nil
}
