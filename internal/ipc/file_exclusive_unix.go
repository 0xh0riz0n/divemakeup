//go:build !windows

package ipc

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// publishFileExclusive atomically publishes tmpPath to dstPath without EVER overwriting an existing
// file or following a symlink at dstPath (POSIX link(2) fails atomically with EEXIST; Codex P1-01).
func publishFileExclusive(tmpPath, dstPath string) error {
	if err := os.Link(tmpPath, dstPath); err != nil {
		return fmt.Errorf("ipc: exclusive publish %s: %w", dstPath, err)
	}
	_ = os.Remove(tmpPath)
	return nil
}

// verifyOwnerOnlyFileMode rejects group/other readable/writable ticket or pointer files on Unix (Codex P1-02).
func verifyOwnerOnlyFileMode(fi fs.FileInfo) error {
	if fi.Mode().Perm()&0o077 != 0 {
		return errors.New("ipc: credential file permissions are too permissive (expected 0600)")
	}
	return nil
}
