//go:build windows

package broker

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func replaceFileAtomic(tmpPath, dstPath string) error {
	if fi, err := os.Lstat(dstPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("ledger: refusing to replace symlink %q", dstPath)
		}
		if fi.IsDir() {
			return fmt.Errorf("ledger: target path %q is a directory", dstPath)
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	srcPtr, err := windows.UTF16PtrFromString(tmpPath)
	if err != nil {
		return err
	}
	dstPtr, err := windows.UTF16PtrFromString(dstPath)
	if err != nil {
		return err
	}

	const flags = windows.MOVEFILE_REPLACE_EXISTING | windows.MOVEFILE_WRITE_THROUGH
	if err := windows.MoveFileEx(srcPtr, dstPtr, flags); err != nil {
		return fmt.Errorf("ledger: MoveFileEx failed: %w", err)
	}
	return nil
}
