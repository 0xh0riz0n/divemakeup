package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	maxVFSFileBytes    = 256 * 1024 // 256 KiB per virtual markdown file
	maxSpokenUTF8Bytes = 512        // Spoken summary strict UTF-8 byte ceiling
)

var (
	ErrInvalidVFSPath        = errors.New("store: disallowed or invalid VFS path")
	ErrVFSFileTooLarge       = errors.New("store: VFS content exceeds 256 KiB ceiling")
	ErrVFSNotFound           = errors.New("store: VFS file not found")
	ErrVFSRevConflict        = errors.New("store: VFS revision conflict (CAS mismatch)")
	ErrVFSPatchNoMatch       = errors.New("store: VFS patch old_text not found or ambiguous")
	ErrMemoryOriginUntrusted = errors.New("store: untrusted memory origin cannot mutate permanent or shared memory")

	taskNotesPathRe = regexp.MustCompile(`^task([A-Za-z0-9_-]{1,48})/notes\.md$`)
)

// ClearScope distinguishes transparent user cleanup categories.
type ClearScope string

const (
	ScopeSharedMemory    ClearScope = "shared_memory"
	ScopePermanentMemory ClearScope = "permanent_memory"
	ScopeTaskNotes       ClearScope = "task_notes"
	ScopeSessionHistory  ClearScope = "session_history"
	ScopeLogs            ClearScope = "logs"
)

// MemoryOrigin records the provenance of a memory mutation to defeat prompt-injection persistence.
// ONLY OriginUser may write to long-term permanent/shared memory (memory.md, preferences.md, shared/memory.md).
type MemoryOrigin string

const (
	OriginUser   MemoryOrigin = "user"
	OriginScreen MemoryOrigin = "screen"
	OriginModel  MemoryOrigin = "model"
	OriginWeb    MemoryOrigin = "web"
	OriginMCP    MemoryOrigin = "mcp"
)

// ValidateMemoryWriteOrigin enforces that permanent/shared memory writes come exclusively from OriginUser.
func ValidateMemoryWriteOrigin(origin MemoryOrigin) error {
	if origin != OriginUser {
		return fmt.Errorf("%w: %w (origin=%q)", ErrAccessDenied, ErrMemoryOriginUntrusted, origin)
	}
	return nil
}

// VFSAccess describes the authenticated caller's authorization scope derived strictly from VerifiedPrincipal (Codex P0-1).
type VFSAccess struct {
	PrincipalID               string
	Role                      domain.PrincipalRole
	AllowPermanentMemoryWrite bool         // Default false: untrusted proposers (MCP/Runtime) CANNOT mutate memory.md/preferences.md/shared/memory.md!
	Origin                    MemoryOrigin // Anti-poisoning provenance: any non-empty non-OriginUser is rejected on permanent/shared writes.
}

// VFSFile is one virtual markdown document persisted transactionally inside SQLite WAL.
type VFSFile struct {
	Path             string     `json:"path"`
	Scope            ClearScope `json:"scope"`
	TaskID           string     `json:"task_id,omitempty"`
	OwnerPrincipalID string     `json:"owner_principal_id,omitempty"`
	Content          string     `json:"content"`
	Revision         int64      `json:"revision"`
	UpdatedAtUnixMs  int64      `json:"updated_at_unix_ms"`
}

// ParseVFSPath validates and classifies a virtual path into its explicit scope and optional taskID.
// Rejects path traversal (".."), absolute paths, backslashes, null bytes, and unallowlisted names.
func ParseVFSPath(raw string) (canonical string, scope ClearScope, taskID string, err error) {
	p := strings.TrimSpace(raw)
	if p == "" || strings.Contains(p, "..") || strings.ContainsAny(p, "\\\x00") || strings.HasPrefix(p, "/") {
		return "", "", "", fmt.Errorf("%w: %q", ErrInvalidVFSPath, raw)
	}
	switch p {
	case "notes.md":
		return p, ScopeTaskNotes, "", nil
	case "memory.md", "preferences.md":
		return p, ScopePermanentMemory, "", nil
	case "shared/memory.md":
		return p, ScopeSharedMemory, "", nil
	default:
		if m := taskNotesPathRe.FindStringSubmatch(p); len(m) == 2 {
			return p, ScopeTaskNotes, "task" + m[1], nil
		}
		return "", "", "", fmt.Errorf("%w: %q not in allowlisted VFS namespace", ErrInvalidVFSPath, raw)
	}
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func checkVFSAccess(ctx context.Context, q queryRower, access VFSAccess, canon string, scope ClearScope, taskID string, write bool) (string, error) {
	if access.PrincipalID == "" {
		return "", ErrAccessDenied
	}
	// Permanent & shared memory writes are denied by default for untrusted automated proposers (Codex P0-1)
	// and STRICTLY require Origin == OriginUser (fail-closed even on empty Origin; Pi P1-5).
	if write && (scope == ScopePermanentMemory || scope == ScopeSharedMemory) {
		if !access.AllowPermanentMemoryWrite {
			return "", fmt.Errorf("%w: writing %s requires explicit user authorization", ErrAccessDenied, scope)
		}
		if err := ValidateMemoryWriteOrigin(access.Origin); err != nil {
			return "", err
		}
	}
	ownerForWrite := access.PrincipalID
	// Task-scoped notes require matching task ownership AND matching immutable file ownership (Codex P1-8).
	if taskID != "" {
		var taskOwner string
		err := q.QueryRowContext(ctx, `SELECT owner_principal_id FROM tasks WHERE id = ?`, taskID).Scan(&taskOwner)
		if errors.Is(err, sql.ErrNoRows) {
			if access.Role == domain.RoleMCP || access.Role == domain.RoleRuntime {
				return "", fmt.Errorf("%w: task %q does not exist", ErrAccessDenied, taskID)
			}
		} else if err != nil {
			return "", err
		} else {
			ownerForWrite = taskOwner
			if (access.Role == domain.RoleMCP || access.Role == domain.RoleRuntime) && taskOwner != access.PrincipalID {
				return "", fmt.Errorf("%w: principal %q does not own task %q", ErrAccessDenied, access.PrincipalID, taskID)
			}
		}
		// Even if a task row were ever recreated, verify existing VFS owner matches caller (Codex P1-8).
		var fileOwner string
		if fErr := q.QueryRowContext(ctx, `SELECT owner_principal_id FROM vfs_files WHERE path = ?`, canon).Scan(&fileOwner); fErr == nil && fileOwner != "" {
			if (access.Role == domain.RoleMCP || access.Role == domain.RoleRuntime) && fileOwner != access.PrincipalID {
				return "", fmt.Errorf("%w: file %q is bound to another principal", ErrAccessDenied, canon)
			}
		}
	}
	// Root scratch notes.md write denied for MCP unless explicitly permitted.
	if write && taskID == "" && scope == ScopeTaskNotes && access.Role == domain.RoleMCP && !access.AllowPermanentMemoryWrite {
		return "", fmt.Errorf("%w: MCP role may only write owned task<N>/notes.md", ErrAccessDenied)
	}
	return ownerForWrite, nil
}

// ReadVFS reads a sandboxed virtual file after enforcing principal ACLs.
func (s *Store) ReadVFS(ctx context.Context, access VFSAccess, path string) (VFSFile, error) {
	canon, scope, taskID, err := ParseVFSPath(path)
	if err != nil {
		return VFSFile{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return VFSFile{}, err
	}
	if _, err := checkVFSAccess(ctx, conn, access, canon, scope, taskID, false); err != nil {
		return VFSFile{}, err
	}
	var f VFSFile
	var sc string
	err = conn.QueryRowContext(ctx, `
		SELECT path, scope, task_id, owner_principal_id, content, revision, updated_at_unix_ms FROM vfs_files WHERE path = ?
	`, canon).Scan(&f.Path, &sc, &f.TaskID, &f.OwnerPrincipalID, &f.Content, &f.Revision, &f.UpdatedAtUnixMs)
	if errors.Is(err, sql.ErrNoRows) {
		return VFSFile{}, ErrVFSNotFound
	}
	if err != nil {
		return VFSFile{}, err
	}
	f.Scope = ClearScope(sc)
	return f, nil
}

// WriteVFS transactionally creates or replaces a sandboxed virtual file after enforcing ACLs and the 256 KiB cap (Pi P2-3).
func (s *Store) WriteVFS(ctx context.Context, access VFSAccess, path, content string) (VFSFile, error) {
	canon, scope, taskID, err := ParseVFSPath(path)
	if err != nil {
		return VFSFile{}, err
	}
	if len(content) > maxVFSFileBytes {
		return VFSFile{}, ErrVFSFileTooLarge
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return VFSFile{}, err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return VFSFile{}, err
	}
	defer func() { _ = tx.Rollback() }()

	owner, err := checkVFSAccess(ctx, tx, access, canon, scope, taskID, true)
	if err != nil {
		return VFSFile{}, err
	}
	now := time.Now().UTC().UnixMilli()
	var rev int64
	err = tx.QueryRowContext(ctx, `SELECT revision FROM vfs_files WHERE path = ?`, canon).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		rev = 1
		_, err = tx.ExecContext(ctx, `
			INSERT INTO vfs_files (path, scope, task_id, owner_principal_id, content, revision, updated_at_unix_ms)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, canon, string(scope), taskID, owner, content, rev, now)
		if err != nil {
			return VFSFile{}, err
		}
	} else if err == nil {
		nextRev := rev + 1
		res, uErr := tx.ExecContext(ctx, `
			UPDATE vfs_files SET content = ?, revision = ?, updated_at_unix_ms = ? WHERE path = ? AND revision = ?
		`, content, nextRev, now, canon, rev)
		if uErr != nil {
			return VFSFile{}, uErr
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return VFSFile{}, ErrVFSRevConflict
		}
		rev = nextRev
	} else {
		return VFSFile{}, err
	}
	if err := tx.Commit(); err != nil {
		return VFSFile{}, err
	}
	return VFSFile{Path: canon, Scope: scope, TaskID: taskID, OwnerPrincipalID: owner, Content: content, Revision: rev, UpdatedAtUnixMs: now}, nil
}

// PatchVFS applies a transactional, exact single-occurrence patch (or append when oldText == "")
// with verified optimistic concurrency control (RowsAffected == 1; Pi P2-3).
func (s *Store) PatchVFS(ctx context.Context, access VFSAccess, path, oldText, newText string, expectedRev int64) (VFSFile, error) {
	canon, scope, taskID, err := ParseVFSPath(path)
	if err != nil {
		return VFSFile{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return VFSFile{}, err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return VFSFile{}, err
	}
	defer func() { _ = tx.Rollback() }()

	owner, err := checkVFSAccess(ctx, tx, access, canon, scope, taskID, true)
	if err != nil {
		return VFSFile{}, err
	}
	var curContent string
	var curRev int64
	err = tx.QueryRowContext(ctx, `SELECT content, revision FROM vfs_files WHERE path = ?`, canon).Scan(&curContent, &curRev)
	exists := true
	if errors.Is(err, sql.ErrNoRows) {
		exists = false
		curContent = ""
		curRev = 0
	} else if err != nil {
		return VFSFile{}, err
	}
	if expectedRev > 0 && curRev != expectedRev {
		return VFSFile{}, ErrVFSRevConflict
	}

	var updated string
	if oldText == "" {
		updated = curContent + newText
	} else {
		cnt := strings.Count(curContent, oldText)
		if cnt != 1 {
			return VFSFile{}, fmt.Errorf("%w: matched %d occurrences", ErrVFSPatchNoMatch, cnt)
		}
		updated = strings.Replace(curContent, oldText, newText, 1)
	}
	if len(updated) > maxVFSFileBytes {
		return VFSFile{}, ErrVFSFileTooLarge
	}

	now := time.Now().UTC().UnixMilli()
	nextRev := curRev + 1
	if !exists {
		if _, err = tx.ExecContext(ctx, `
			INSERT INTO vfs_files (path, scope, task_id, owner_principal_id, content, revision, updated_at_unix_ms)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, canon, string(scope), taskID, owner, updated, nextRev, now); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				return VFSFile{}, ErrVFSRevConflict
			}
			return VFSFile{}, err
		}
	} else {
		res, uErr := tx.ExecContext(ctx, `
			UPDATE vfs_files SET content = ?, revision = ?, updated_at_unix_ms = ? WHERE path = ? AND revision = ?
		`, updated, nextRev, now, canon, curRev)
		if uErr != nil {
			return VFSFile{}, uErr
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return VFSFile{}, ErrVFSRevConflict
		}
	}
	if err := tx.Commit(); err != nil {
		return VFSFile{}, err
	}
	return VFSFile{Path: canon, Scope: scope, TaskID: taskID, OwnerPrincipalID: owner, Content: updated, Revision: nextRev, UpdatedAtUnixMs: now}, nil
}

// ClearScope deletes ONLY records belonging to the explicit user-selected cleanup category.
// Clearing ScopeSessionHistory transactionally deletes both tasks and their task-scoped VFS notes
// so recreated task IDs can NEVER inherit prior principal notes (Codex P1-8).
func (s *Store) ClearScope(ctx context.Context, scope ClearScope) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return 0, err
	}
	switch scope {
	case ScopeSharedMemory, ScopePermanentMemory, ScopeTaskNotes:
		res, err := conn.ExecContext(ctx, `DELETE FROM vfs_files WHERE scope = ?`, string(scope))
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	case ScopeSessionHistory:
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return 0, err
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, `DELETE FROM vfs_files WHERE task_id != ''`); err != nil {
			return 0, err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM tasks`)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		return n, nil
	case ScopeLogs:
		res, err := conn.ExecContext(ctx, `DELETE FROM audit_logs`)
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	default:
		return 0, fmt.Errorf("store: unknown clear scope %q", scope)
	}
}

// FormatSpokenSummary enforces the strict <= 512 UTF-8 byte spokenSummary budget without splitting runes.
func FormatSpokenSummary(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxSpokenUTF8Bytes {
		return s
	}
	const ellipsis = "..."
	budget := maxSpokenUTF8Bytes - len(ellipsis)
	cut := 0
	for i := range s {
		if i > budget {
			break
		}
		cut = i
	}
	out := s[:cut]
	for len(out) > 0 && !utf8.ValidString(out) {
		out = out[:len(out)-1]
	}
	return out + ellipsis
}
