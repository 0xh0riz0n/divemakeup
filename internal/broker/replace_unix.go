//go:build !windows

package broker

import (
	"fmt"
	"os"
	"path/filepath"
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

	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}

	dir, err := os.Open(filepath.Dir(dstPath))
	if err != nil {
		return err
	}
	syncErr := dir.Sync()
	closeErr := dir.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
}
