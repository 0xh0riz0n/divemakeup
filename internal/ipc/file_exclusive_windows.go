//go:build windows

package ipc

import (
	"fmt"
	"io/fs"

	"golang.org/x/sys/windows"
)

// publishFileExclusive atomically publishes tmpPath to dstPath without EVER overwriting an existing
// file (Win32 MoveFileExW without MOVEFILE_REPLACE_EXISTING fails atomically with ERROR_ALREADY_EXISTS; Codex P1-01).
func publishFileExclusive(tmpPath, dstPath string) error {
	src, err := windows.UTF16PtrFromString(tmpPath)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(dstPath)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(src, dst, 0); err != nil {
		return fmt.Errorf("ipc: exclusive publish %s: %w", dstPath, err)
	}
	return nil
}

// verifyOwnerOnlyFileMode is enforced via owner-only DACLs on the private runtime directory on Windows.
func verifyOwnerOnlyFileMode(_ fs.FileInfo) error {
	return nil
}
