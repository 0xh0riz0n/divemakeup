//go:build !windows

package store

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

var (
	ErrUnsafeDBPath = errors.New("store: unsafe database path (symlink, URI query, or invalid ancestor)")
	ErrStoreLocked  = errors.New("store: database is exclusively locked by another live broker process")
)

func validateAndPrepareDBPath(dbPath string) (string, error) {
	if strings.TrimSpace(dbPath) == "" {
		return "", ErrUnsafeDBPath
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(dbPath)), "file:") {
		return "", fmt.Errorf("%w: file URI scheme disallowed", ErrUnsafeDBPath)
	}
	abs, err := filepath.Abs(dbPath)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnsafeDBPath, err)
	}
	abs = filepath.Clean(abs)
	// Validate the FINAL resolved absolute path against URI parameters/control chars (Codex P2-1).
	if strings.ContainsAny(abs, "?#\x00") {
		return "", fmt.Errorf("%w: URI parameters or control chars disallowed in resolved path", ErrUnsafeDBPath)
	}
	dir := filepath.Dir(abs)

	// Walk all existing ancestor directories and reject any symlink before creating subdirectories (Codex P1-10, Pi P2-7).
	if err := verifyNoSymlinkAncestors(dir); err != nil {
		return "", err
	}

	// Only harden newly created app directories — NEVER mutate permissions of pre-existing shared parent dirs (Codex P1-10).
	_, statErr := os.Lstat(dir)
	dirExisted := statErr == nil
	if !dirExisted {
		if !errors.Is(statErr, os.ErrNotExist) {
			return "", fmt.Errorf("%w: stat dir: %v", ErrUnsafeDBPath, statErr)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("store: mkdir db dir: %w", err)
		}
		if err := rejectSymlinkTarget(dir); err != nil {
			return "", err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", fmt.Errorf("store: chmod db dir: %w", err)
		}
	} else if err := rejectSymlinkTarget(dir); err != nil {
		return "", err
	}

	for _, p := range []string{abs, abs + "-wal", abs + "-shm", abs + ".lock"} {
		if fi, err := os.Lstat(p); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
				return "", fmt.Errorf("%w: %s is symlink or non-regular file", ErrUnsafeDBPath, filepath.Base(p))
			}
		}
	}
	return abs, nil
}

func verifyNoSymlinkAncestors(dir string) error {
	// Walk upward collecting path components, then verify every existing prefix top-down.
	var chain []string
	cur := filepath.Clean(dir)
	for {
		chain = append(chain, cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	for i := len(chain) - 1; i >= 0; i-- {
		p := chain[i]
		fi, err := os.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return fmt.Errorf("%w: stat ancestor: %v", ErrUnsafeDBPath, err)
		}
		// Allow canonical OS root symlinks like macOS /var -> private/var or /tmp -> private/tmp
		// ONLY at depth 1 (direct children of "/"), while rejecting all user-level symlinks.
		if fi.Mode()&os.ModeSymlink != 0 {
			if filepath.Dir(p) == "/" && (p == "/var" || p == "/tmp") {
				continue
			}
			return fmt.Errorf("%w: ancestor %q is a symlink", ErrUnsafeDBPath, p)
		}
		if !fi.IsDir() {
			return fmt.Errorf("%w: ancestor %q is not a directory", ErrUnsafeDBPath, p)
		}
	}
	return nil
}

func rejectSymlinkTarget(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("%w: stat dir: %v", ErrUnsafeDBPath, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return fmt.Errorf("%w: database directory is symlink or non-directory", ErrUnsafeDBPath)
	}
	return nil
}

type unixFileLock struct {
	f *os.File
}

func (l *unixFileLock) Close() error {
	if l == nil || l.f == nil {
		return nil
	}
	_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	err := l.f.Close()
	l.f = nil
	return err
}

// acquireProcessLock acquires an exclusive non-blocking OS-level flock on <dbPath>.lock BEFORE
// opening or recovering SQLite so two brokers can NEVER race on the same database (Codex P1-9, Pi P1-3).
func acquireProcessLock(dbPath string) (io.Closer, error) {
	lockPath := dbPath + ".lock"
	if fi, err := os.Lstat(lockPath); err == nil && (fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular()) {
		return nil, ErrUnsafeDBPath
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("store: open lock file: %w", err)
	}
	_ = f.Chmod(0o600)
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%w: %v", ErrStoreLocked, err)
	}
	return &unixFileLock{f: f}, nil
}

func hardenDBFiles(dbPath string) error {
	for _, p := range []string{dbPath, dbPath + "-wal", dbPath + "-shm", dbPath + ".lock"} {
		if fi, err := os.Lstat(p); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				return ErrUnsafeDBPath
			}
			if err := os.Chmod(p, 0o600); err != nil {
				return fmt.Errorf("store: chmod 0600 %s: %w", filepath.Base(p), err)
			}
		}
	}
	return nil
}
