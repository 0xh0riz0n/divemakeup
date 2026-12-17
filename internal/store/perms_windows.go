//go:build windows

package store

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

var (
	ErrUnsafeDBPath = errors.New("store: unsafe database path (reparse point, URI query, or invalid ancestor)")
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

	if err := verifyNoReparseAncestors(dir); err != nil {
		return "", err
	}

	// Only harden newly created app directories — NEVER rewrite DACL of arbitrary pre-existing parent dirs (Codex P1-10).
	_, statErr := os.Lstat(dir)
	dirExisted := statErr == nil
	if !dirExisted {
		if !errors.Is(statErr, os.ErrNotExist) {
			return "", fmt.Errorf("%w: stat dir: %v", ErrUnsafeDBPath, statErr)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("store: mkdir db dir: %w", err)
		}
		if err := checkNotReparsePoint(dir, false); err != nil {
			return "", err
		}
		if err := applyOwnerOnlyDACL(dir, true); err != nil {
			return "", err
		}
	} else if err := checkNotReparsePoint(dir, false); err != nil {
		return "", err
	}

	for _, p := range []string{abs, abs + "-wal", abs + "-shm", abs + ".lock"} {
		if fi, err := os.Lstat(p); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
				return "", fmt.Errorf("%w: %s is symlink or non-regular file", ErrUnsafeDBPath, filepath.Base(p))
			}
			if err := checkNotReparsePoint(p, false); err != nil {
				return "", err
			}
		}
	}
	return abs, nil
}

func verifyNoReparseAncestors(dir string) error {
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
		// Volume root (e.g. C:\) is the stopping boundary.
		if filepath.Dir(p) == p {
			continue
		}
		err := checkNotReparsePoint(p, true)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// checkNotReparsePoint fails closed on any GetFileAttributes error other than NOT_FOUND when allowNotExist is true (Pi P2-7).
func checkNotReparsePoint(path string, allowNotExist bool) error {
	p16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fmt.Errorf("%w: invalid UTF-16 path", ErrUnsafeDBPath)
	}
	attrs, err := windows.GetFileAttributes(p16)
	if err != nil {
		if allowNotExist && (errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND)) {
			return os.ErrNotExist
		}
		return fmt.Errorf("%w: GetFileAttributes failed: %v", ErrUnsafeDBPath, err)
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("%w: %q is a Windows reparse point", ErrUnsafeDBPath, path)
	}
	return nil
}

func applyOwnerOnlyDACL(path string, isDir bool) error {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &tok); err != nil {
		return fmt.Errorf("store: open token: %w", err)
	}
	defer func() { _ = tok.Close() }()
	tu, err := tok.GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return fmt.Errorf("store: query token user: %w", err)
	}
	inh := uint32(windows.NO_INHERITANCE)
	if isDir {
		inh = windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT
	}
	ea := []windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_ALL,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       inh,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(tu.User.Sid),
		},
	}}
	acl, err := windows.ACLFromEntries(ea, nil)
	if err != nil {
		return fmt.Errorf("store: build owner DACL: %w", err)
	}
	return windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil,
	)
}

type windowsFileLock struct {
	f *os.File
}

func (l *windowsFileLock) Close() error {
	if l == nil || l.f == nil {
		return nil
	}
	var ov windows.Overlapped
	_ = windows.UnlockFileEx(windows.Handle(l.f.Fd()), 0, 1, 0, &ov)
	err := l.f.Close()
	l.f = nil
	return err
}

// acquireProcessLock acquires an exclusive non-blocking Windows LockFileEx lock BEFORE opening SQLite (Codex P1-9, Pi P1-3).
func acquireProcessLock(dbPath string) (io.Closer, error) {
	lockPath := dbPath + ".lock"
	if err := checkNotReparsePoint(lockPath, true); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("store: open lock file: %w", err)
	}
	_ = applyOwnerOnlyDACL(lockPath, false)
	var ov windows.Overlapped
	if err := windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, 1, 0, &ov,
	); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%w: %v", ErrStoreLocked, err)
	}
	return &windowsFileLock{f: f}, nil
}

func hardenDBFiles(dbPath string) error {
	for _, p := range []string{dbPath, dbPath + "-wal", dbPath + "-shm", dbPath + ".lock"} {
		if _, err := os.Lstat(p); err == nil {
			if err := checkNotReparsePoint(p, false); err != nil {
				return err
			}
			if err := applyOwnerOnlyDACL(p, false); err != nil {
				return err
			}
		}
	}
	return nil
}
