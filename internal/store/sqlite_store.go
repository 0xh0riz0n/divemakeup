package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // Pure-Go CGO_ENABLED=0 SQLite driver

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	// ResumeUserRequestNote is written to crashed/abandoned active tasks on recovery;
	// Dive Makeup NEVER auto-resumes write execution unattended after a crash.
	ResumeUserRequestNote = "Paused automatically after unexpected exit; explicit user confirmation is required to resume"
)

var (
	ErrStoreClosed       = errors.New("store: database is closed")
	ErrInvalidTaskID     = errors.New("store: invalid task ID (must match ^[A-Za-z0-9_-]{1,52}$)")
	ErrTaskNotFound      = errors.New("store: task not found")
	ErrDuplicateActionID = errors.New("store: duplicate step action_id or logical step sequence already persisted")
	ErrClaimConflict     = errors.New("store: task fencing generation or owner mismatch")
	ErrAccessDenied      = errors.New("store: principal lacks authorization for requested task or VFS scope")

	validTaskIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,52}$`)
)

// TaskStatus models the persistent task queue lifecycle.
type TaskStatus string

const (
	TaskQueued    TaskStatus = "queued"
	TaskActive    TaskStatus = "active"
	TaskPaused    TaskStatus = "paused"
	TaskCompleted TaskStatus = "completed"
	TaskCancelled TaskStatus = "cancelled"
	TaskFailed    TaskStatus = "failed"
)

// Task represents one durable user/agent task managed by PrimaryTaskStore.
type Task struct {
	ID               string     `json:"id"`
	Title            string     `json:"title"`
	Prompt           string     `json:"prompt"`
	Status           TaskStatus `json:"status"`
	OwnerPrincipalID string     `json:"owner_principal_id"`
	OwnerInstanceID  string     `json:"owner_instance_id"`
	ClaimGen         int64      `json:"claim_gen"`
	SpokenSummary    string     `json:"spoken_summary,omitempty"`
	ResumeNote       string     `json:"resume_note,omitempty"`
	CreatedAtUnixMs  int64      `json:"created_at_unix_ms"`
	UpdatedAtUnixMs  int64      `json:"updated_at_unix_ms"`
}

// TaskStep records a single persisted execution/observation step for audit and native Replay.
type TaskStep struct {
	ID              int64          `json:"id"`
	TaskID          string         `json:"task_id"`
	Seq             int            `json:"seq"`
	ActionID        string         `json:"action_id"`
	Epoch           uint64         `json:"epoch"`
	ActionKind      string         `json:"action_kind"`
	Summary         string         `json:"summary"`
	Outcome         domain.Outcome `json:"outcome"`
	Verified        bool           `json:"verified"`
	LatencyMS       float64        `json:"latency_ms"`
	AnnotationsJSON string         `json:"annotations_json,omitempty"`
	CreatedAtUnixMs int64          `json:"created_at_unix_ms"`
}

// OutboxItem represents an idempotent non-desktop-write notification or sync record.
// Desktop write actions MUST NEVER be replayed through the outbox (Codex P0-2).
type OutboxItem struct {
	ID              int64  `json:"id"`
	DedupKey        string `json:"dedup_key"`
	Topic           string `json:"topic"`
	PayloadJSON     string `json:"payload_json"`
	Status          string `json:"status"`
	CreatedAtUnixMs int64  `json:"created_at_unix_ms"`
}

// Store is the sole authoritative SQLite WAL task, step, outbox, and VFS store.
// It holds an OS-level exclusive process lock (<dbPath>.lock) for its entire lifetime and
// executes every query on a verified pinned single *sql.Conn so connection-local PRAGMAs
// (foreign_keys=ON, synchronous=FULL, WAL, busy_timeout) can NEVER silently disappear.
type Store struct {
	db         *sql.DB
	conn       *sql.Conn
	lock       io.Closer
	dbPath     string
	instanceID string
	sqliteVer  string
	mu         sync.Mutex
}

func mintUniqueInstanceID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("store: CSPRNG unavailable for instanceID: %w", err)
	}
	return "inst-" + hex.EncodeToString(b[:]), nil
}

// Open acquires an exclusive OS process lock, initializes an owner-only SQLite WAL database
// with FULL synchronization, foreign keys, pinned verified physical connection, and SQLite >= 3.51.3 guard.
func Open(dbPath, instanceID string) (*Store, error) {
	cleanPath, err := validateAndPrepareDBPath(dbPath)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(instanceID) == "" {
		id, err := mintUniqueInstanceID()
		if err != nil {
			return nil, err
		}
		instanceID = id
	}

	// Acquire cross-process exclusive lock BEFORE opening or recovering SQLite (Codex P1-9, Pi P1-3).
	lock, err := acquireProcessLock(cleanPath)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite", cleanPath)
	if err != nil {
		_ = lock.Close()
		return nil, fmt.Errorf("store: open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)

	s := &Store{
		db:         db,
		lock:       lock,
		dbPath:     cleanPath,
		instanceID: instanceID,
	}
	ctx := context.Background()
	if _, err := s.ensureConnLocked(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := s.migrateLocked(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := hardenDBFiles(cleanPath); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

// SQLiteVersion returns the verified underlying SQLite engine version string.
func (s *Store) SQLiteVersion() string { return s.sqliteVer }

// InstanceID returns this store owner's fencing instance identifier.
func (s *Store) InstanceID() string { return s.instanceID }

// Close cleanly flushes WAL sidecars (hardening permissions), closes SQLite, and releases the process lock.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	if s.conn != nil {
		if err := s.conn.Close(); err != nil {
			errs = append(errs, err)
		}
		s.conn = nil
	}
	if s.db != nil {
		_ = hardenDBFiles(s.dbPath)
		if err := s.db.Close(); err != nil {
			errs = append(errs, err)
		}
		s.db = nil
	}
	if s.lock != nil {
		if err := s.lock.Close(); err != nil {
			errs = append(errs, err)
		}
		s.lock = nil
	}
	return errors.Join(errs...)
}

// ensureConnLocked guarantees every physical SQLite connection has verified WAL/FULL/FK PRAGMAs
// even if a previous connection was dropped or reset (Codex P2-2, Pi P2-1, Pi P2-2).
func (s *Store) ensureConnLocked(ctx context.Context) (*sql.Conn, error) {
	if s.db == nil {
		return nil, ErrStoreClosed
	}
	if s.conn != nil {
		if err := s.conn.PingContext(ctx); err == nil {
			return s.conn, nil
		}
		_ = s.conn.Close()
		s.conn = nil
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: acquire sqlite conn: %w", err)
	}
	if err := s.initAndVerifyPragmasOnConn(ctx, conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	s.conn = conn
	return conn, nil
}

func (s *Store) initAndVerifyPragmasOnConn(ctx context.Context, conn *sql.Conn) error {
	var ver string
	if err := conn.QueryRowContext(ctx, `SELECT sqlite_version()`).Scan(&ver); err != nil {
		return fmt.Errorf("store: query sqlite_version: %w", err)
	}
	if !versionAtLeast(ver, 3, 51, 3) {
		return fmt.Errorf("store: sqlite version %s < required 3.51.3 (WAL-reset safety floor)", ver)
	}
	s.sqliteVer = ver

	for _, stmt := range []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA synchronous = FULL`,
		`PRAGMA foreign_keys = ON`,
		`PRAGMA busy_timeout = 5000`,
		`PRAGMA temp_store = MEMORY`,
	} {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("store: exec %s: %w", stmt, err)
		}
	}

	var jm string
	if err := conn.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&jm); err != nil || !strings.EqualFold(jm, "wal") {
		return fmt.Errorf("store: failed to verify journal_mode=WAL (got %q, err=%v)", jm, err)
	}
	var syncMode int
	if err := conn.QueryRowContext(ctx, `PRAGMA synchronous`).Scan(&syncMode); err != nil || syncMode < 2 {
		return fmt.Errorf("store: failed to verify synchronous=FULL (got %d, err=%v)", syncMode, err)
	}
	var fk int
	if err := conn.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		return fmt.Errorf("store: failed to verify foreign_keys=ON (got %d, err=%v)", fk, err)
	}
	return nil
}

func versionAtLeast(ver string, wantMaj, wantMin, wantPatch int) bool {
	parts := strings.Split(strings.TrimSpace(ver), ".")
	if len(parts) < 3 {
		return false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	patch, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return false
	}
	if maj != wantMaj {
		return maj > wantMaj
	}
	if min != wantMin {
		return min > wantMin
	}
	return patch >= wantPatch
}

func (s *Store) migrateLocked(ctx context.Context) error {
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return err
	}
	const ddl = `
CREATE TABLE IF NOT EXISTS tasks (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	prompt TEXT NOT NULL,
	status TEXT NOT NULL,
	owner_principal_id TEXT NOT NULL,
	owner_instance_id TEXT NOT NULL DEFAULT '',
	claim_gen INTEGER NOT NULL DEFAULT 0,
	spoken_summary TEXT NOT NULL DEFAULT '',
	resume_note TEXT NOT NULL DEFAULT '',
	created_at_unix_ms INTEGER NOT NULL,
	updated_at_unix_ms INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS task_steps (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
	seq INTEGER NOT NULL,
	action_id TEXT NOT NULL UNIQUE,
	epoch INTEGER NOT NULL,
	action_kind TEXT NOT NULL,
	summary TEXT NOT NULL,
	outcome INTEGER NOT NULL,
	verified INTEGER NOT NULL DEFAULT 0,
	latency_ms REAL NOT NULL DEFAULT 0,
	annotations_json TEXT NOT NULL DEFAULT '',
	created_at_unix_ms INTEGER NOT NULL,
	UNIQUE(task_id, seq)
);

CREATE TABLE IF NOT EXISTS outbox (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	dedup_key TEXT NOT NULL UNIQUE,
	topic TEXT NOT NULL,
	payload_json TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'pending',
	created_at_unix_ms INTEGER NOT NULL,
	delivered_at_unix_ms INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS vfs_files (
	path TEXT PRIMARY KEY,
	scope TEXT NOT NULL,
	task_id TEXT NOT NULL DEFAULT '',
	owner_principal_id TEXT NOT NULL DEFAULT '',
	content TEXT NOT NULL,
	revision INTEGER NOT NULL DEFAULT 1,
	updated_at_unix_ms INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id TEXT NOT NULL,
	event TEXT NOT NULL,
	created_at_unix_ms INTEGER NOT NULL
);
`
	if _, err := conn.ExecContext(ctx, ddl); err != nil {
		return err
	}
	// Idempotent schema evolution for databases created before owner_principal_id existed on vfs_files.
	_, _ = conn.ExecContext(ctx, `ALTER TABLE vfs_files ADD COLUMN owner_principal_id TEXT NOT NULL DEFAULT ''`)
	return nil
}

// RecoverInterruptedTasks transitions ONLY tasks actively claimed by OTHER (crashed/previous)
// broker instances to paused with ResumeUserRequestNote (Codex P1-2 fencing).
func (s *Store) RecoverInterruptedTasks(ctx context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC().UnixMilli()
	res, err := conn.ExecContext(ctx, `
		UPDATE tasks
		SET status = ?, resume_note = ?, owner_instance_id = '', claim_gen = claim_gen + 1, updated_at_unix_ms = ?
		WHERE status = ? AND owner_instance_id != ?
	`, string(TaskPaused), ResumeUserRequestNote, now, string(TaskActive), s.instanceID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// CreateTask inserts a new queued task bound to ownerPrincipalID.
func (s *Store) CreateTask(ctx context.Context, id, title, prompt, ownerPrincipalID string) (Task, error) {
	id = strings.TrimSpace(id)
	title = strings.TrimSpace(title)
	ownerPrincipalID = strings.TrimSpace(ownerPrincipalID)
	if !validTaskIDRe.MatchString(id) {
		return Task{}, ErrInvalidTaskID
	}
	if title == "" || ownerPrincipalID == "" {
		return Task{}, errors.New("store: task title and owner_principal_id are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return Task{}, err
	}
	now := time.Now().UTC().UnixMilli()
	t := Task{
		ID:               id,
		Title:            title,
		Prompt:           prompt,
		Status:           TaskQueued,
		OwnerPrincipalID: ownerPrincipalID,
		CreatedAtUnixMs:  now,
		UpdatedAtUnixMs:  now,
	}
	_, err = conn.ExecContext(ctx, `
		INSERT INTO tasks (id, title, prompt, status, owner_principal_id, owner_instance_id, claim_gen, spoken_summary, resume_note, created_at_unix_ms, updated_at_unix_ms)
		VALUES (?, ?, ?, ?, ?, '', 0, '', '', ?, ?)
	`, t.ID, t.Title, t.Prompt, string(t.Status), t.OwnerPrincipalID, t.CreatedAtUnixMs, t.UpdatedAtUnixMs)
	if err != nil {
		return Task{}, err
	}
	return t, nil
}

// ClaimTask transactionally transitions a queued/paused task to active owned by this store instance
// and returns the bumped fencing generation (Codex P1-2).
func (s *Store) ClaimTask(ctx context.Context, taskID, ownerPrincipalID string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return Task{}, err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var t Task
	var st string
	err = tx.QueryRowContext(ctx, `
		SELECT id, title, prompt, status, owner_principal_id, owner_instance_id, claim_gen, spoken_summary, resume_note, created_at_unix_ms, updated_at_unix_ms
		FROM tasks WHERE id = ?
	`, taskID).Scan(&t.ID, &t.Title, &t.Prompt, &st, &t.OwnerPrincipalID, &t.OwnerInstanceID, &t.ClaimGen, &t.SpokenSummary, &t.ResumeNote, &t.CreatedAtUnixMs, &t.UpdatedAtUnixMs)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrTaskNotFound
	}
	if err != nil {
		return Task{}, err
	}
	t.Status = TaskStatus(st)
	if ownerPrincipalID != "" && t.OwnerPrincipalID != ownerPrincipalID {
		return Task{}, ErrAccessDenied
	}
	if t.Status != TaskQueued && t.Status != TaskPaused {
		return Task{}, fmt.Errorf("%w: cannot claim task in status %q", ErrClaimConflict, t.Status)
	}
	now := time.Now().UTC().UnixMilli()
	newGen := t.ClaimGen + 1
	res, err := tx.ExecContext(ctx, `
		UPDATE tasks SET status = ?, owner_instance_id = ?, claim_gen = ?, resume_note = '', updated_at_unix_ms = ?
		WHERE id = ? AND claim_gen = ?
	`, string(TaskActive), s.instanceID, newGen, now, taskID, t.ClaimGen)
	if err != nil {
		return Task{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return Task{}, ErrClaimConflict
	}
	if err := tx.Commit(); err != nil {
		return Task{}, err
	}
	t.Status = TaskActive
	t.OwnerInstanceID = s.instanceID
	t.ClaimGen = newGen
	t.ResumeNote = ""
	t.UpdatedAtUnixMs = now
	return t, nil
}

// UpdateTaskStatus updates status, spoken summary (strictly <=512 UTF-8 bytes), and optional resume note
// guarded by expectedClaimGen (0 skips claim check for broker administrative transitions).
func (s *Store) UpdateTaskStatus(ctx context.Context, taskID string, expectedClaimGen int64, status TaskStatus, spokenSummary, resumeNote string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC().UnixMilli()
	summary := FormatSpokenSummary(spokenSummary)
	var res sql.Result
	if expectedClaimGen > 0 {
		res, err = conn.ExecContext(ctx, `
			UPDATE tasks SET status = ?, spoken_summary = ?, resume_note = ?, owner_instance_id = CASE WHEN ? = 'active' THEN owner_instance_id ELSE '' END, updated_at_unix_ms = ?
			WHERE id = ? AND claim_gen = ?
		`, string(status), summary, resumeNote, string(status), now, taskID, expectedClaimGen)
	} else {
		res, err = conn.ExecContext(ctx, `
			UPDATE tasks SET status = ?, spoken_summary = ?, resume_note = ?, owner_instance_id = CASE WHEN ? = 'active' THEN owner_instance_id ELSE '' END, updated_at_unix_ms = ?
			WHERE id = ?
		`, string(status), summary, resumeNote, string(status), now, taskID)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrClaimConflict
	}
	return nil
}

// GetTask fetches one task by ID.
func (s *Store) GetTask(ctx context.Context, taskID string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return Task{}, err
	}
	var t Task
	var st string
	err = conn.QueryRowContext(ctx, `
		SELECT id, title, prompt, status, owner_principal_id, owner_instance_id, claim_gen, spoken_summary, resume_note, created_at_unix_ms, updated_at_unix_ms
		FROM tasks WHERE id = ?
	`, taskID).Scan(&t.ID, &t.Title, &t.Prompt, &st, &t.OwnerPrincipalID, &t.OwnerInstanceID, &t.ClaimGen, &t.SpokenSummary, &t.ResumeNote, &t.CreatedAtUnixMs, &t.UpdatedAtUnixMs)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrTaskNotFound
	}
	if err != nil {
		return Task{}, err
	}
	t.Status = TaskStatus(st)
	return t, nil
}

// ListTasks returns tasks owned by filterPrincipalID (or all tasks if filterPrincipalID is empty for broker/UI admin).
func (s *Store) ListTasks(ctx context.Context, filterPrincipalID string, limit int) ([]Task, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return nil, err
	}
	var rows *sql.Rows
	if filterPrincipalID != "" {
		rows, err = conn.QueryContext(ctx, `
			SELECT id, title, prompt, status, owner_principal_id, owner_instance_id, claim_gen, spoken_summary, resume_note, created_at_unix_ms, updated_at_unix_ms
			FROM tasks WHERE owner_principal_id = ? ORDER BY updated_at_unix_ms DESC LIMIT ?
		`, filterPrincipalID, limit)
	} else {
		rows, err = conn.QueryContext(ctx, `
			SELECT id, title, prompt, status, owner_principal_id, owner_instance_id, claim_gen, spoken_summary, resume_note, created_at_unix_ms, updated_at_unix_ms
			FROM tasks ORDER BY updated_at_unix_ms DESC LIMIT ?
		`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Task
	for rows.Next() {
		var t Task
		var st string
		if err := rows.Scan(&t.ID, &t.Title, &t.Prompt, &st, &t.OwnerPrincipalID, &t.OwnerInstanceID, &t.ClaimGen, &t.SpokenSummary, &t.ResumeNote, &t.CreatedAtUnixMs, &t.UpdatedAtUnixMs); err != nil {
			return nil, err
		}
		t.Status = TaskStatus(st)
		out = append(out, t)
	}
	return out, rows.Err()
}

// RecordPendingStep persists a unique (action_id, task_id+seq) intent BEFORE OS dispatch.
func (s *Store) RecordPendingStep(ctx context.Context, step TaskStep) (int64, error) {
	return s.RecordPendingStepFenced(ctx, 0, "", step)
}

// RecordPendingStepFenced enforces active task claim_gen and owner fencing transactionally before
// persisting a unique (action_id, task_id+seq) intent (Codex P0-2, P1-2, P1-3).
func (s *Store) RecordPendingStepFenced(ctx context.Context, expectedClaimGen int64, expectedOwner string, step TaskStep) (int64, error) {
	if strings.TrimSpace(step.TaskID) == "" || strings.TrimSpace(step.ActionID) == "" || step.Seq <= 0 {
		return 0, errors.New("store: task_id, positive seq, and action_id are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return 0, err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	if expectedClaimGen > 0 || expectedOwner != "" {
		var st, owner, inst string
		var gen int64
		err := tx.QueryRowContext(ctx, `SELECT status, owner_principal_id, owner_instance_id, claim_gen FROM tasks WHERE id = ?`, step.TaskID).Scan(&st, &owner, &inst, &gen)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrTaskNotFound
		}
		if err != nil {
			return 0, err
		}
		if expectedOwner != "" && owner != expectedOwner {
			return 0, ErrAccessDenied
		}
		if expectedClaimGen > 0 && (TaskStatus(st) != TaskActive || gen != expectedClaimGen || inst != s.instanceID) {
			return 0, ErrClaimConflict
		}
	}

	now := time.Now().UTC().UnixMilli()
	res, err := tx.ExecContext(ctx, `
		INSERT INTO task_steps (task_id, seq, action_id, epoch, action_kind, summary, outcome, verified, latency_ms, annotations_json, created_at_unix_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?)
	`, step.TaskID, step.Seq, step.ActionID, step.Epoch, step.ActionKind, step.Summary, int(domain.OutcomeNotStarted), step.AnnotationsJSON, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return 0, ErrDuplicateActionID
		}
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// FinalizeStep updates a persisted step's final outcome, postcondition verification status, and latency.
func (s *Store) FinalizeStep(ctx context.Context, actionID string, outcome domain.Outcome, verified bool, latencyMS float64, annotationsJSON string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return err
	}
	vInt := 0
	if verified {
		vInt = 1
	}
	_, err = conn.ExecContext(ctx, `
		UPDATE task_steps SET outcome = ?, verified = ?, latency_ms = ?, annotations_json = CASE WHEN ? != '' THEN ? ELSE annotations_json END
		WHERE action_id = ?
	`, int(outcome), vInt, latencyMS, annotationsJSON, annotationsJSON, actionID)
	return err
}

// FinalizeStepForTask updates a persisted step ONLY when action_id belongs to taskID (and optional claim_gen matches).
func (s *Store) FinalizeStepForTask(ctx context.Context, taskID string, expectedClaimGen int64, actionID string, outcome domain.Outcome, verified bool, latencyMS float64, annotationsJSON string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return err
	}
	if expectedClaimGen > 0 {
		var gen int64
		var inst string
		if err := conn.QueryRowContext(ctx, `SELECT claim_gen, owner_instance_id FROM tasks WHERE id = ?`, taskID).Scan(&gen, &inst); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrTaskNotFound
			}
			return err
		}
		if gen != expectedClaimGen || inst != s.instanceID {
			return ErrClaimConflict
		}
	}
	vInt := 0
	if verified {
		vInt = 1
	}
	res, err := conn.ExecContext(ctx, `
		UPDATE task_steps SET outcome = ?, verified = ?, latency_ms = ?, annotations_json = CASE WHEN ? != '' THEN ? ELSE annotations_json END
		WHERE task_id = ? AND action_id = ?
	`, int(outcome), vInt, latencyMS, annotationsJSON, annotationsJSON, taskID, actionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTaskNotFound
	}
	return nil
}

// ListStepsPage returns one SQL-paginated slice of ordered replayable steps for taskID
// without loading the entire task history into memory (Codex P2-11).
func (s *Store) ListStepsPage(ctx context.Context, taskID string, offset, limit int) ([]TaskStep, bool, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return nil, false, err
	}
	rows, err := conn.QueryContext(ctx, `
		SELECT id, task_id, seq, action_id, epoch, action_kind, summary, outcome, verified, latency_ms, annotations_json, created_at_unix_ms
		FROM task_steps WHERE task_id = ? ORDER BY seq ASC, id ASC LIMIT ? OFFSET ?
	`, taskID, limit+1, offset)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]TaskStep, 0, limit)
	hasMore := false
	for rows.Next() {
		var st TaskStep
		var outInt, verInt int
		if err := rows.Scan(&st.ID, &st.TaskID, &st.Seq, &st.ActionID, &st.Epoch, &st.ActionKind, &st.Summary, &outInt, &verInt, &st.LatencyMS, &st.AnnotationsJSON, &st.CreatedAtUnixMs); err != nil {
			return nil, false, err
		}
		if len(out) >= limit {
			hasMore = true
			break
		}
		st.Outcome = domain.Outcome(outInt)
		st.Verified = verInt != 0
		out = append(out, st)
	}
	return out, hasMore, rows.Err()
}

// ListSteps returns ordered replayable steps for taskID.
func (s *Store) ListSteps(ctx context.Context, taskID string) ([]TaskStep, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := conn.QueryContext(ctx, `
		SELECT id, task_id, seq, action_id, epoch, action_kind, summary, outcome, verified, latency_ms, annotations_json, created_at_unix_ms
		FROM task_steps WHERE task_id = ? ORDER BY seq ASC, id ASC
	`, taskID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []TaskStep
	for rows.Next() {
		var st TaskStep
		var outInt, verInt int
		if err := rows.Scan(&st.ID, &st.TaskID, &st.Seq, &st.ActionID, &st.Epoch, &st.ActionKind, &st.Summary, &outInt, &verInt, &st.LatencyMS, &st.AnnotationsJSON, &st.CreatedAtUnixMs); err != nil {
			return nil, err
		}
		st.Outcome = domain.Outcome(outInt)
		st.Verified = verInt != 0
		out = append(out, st)
	}
	return out, rows.Err()
}

// EnqueueOutbox records an idempotent non-desktop-write notification (e.g. UI/telemetry sync).
func (s *Store) EnqueueOutbox(ctx context.Context, dedupKey, topic, payloadJSON string) (bool, error) {
	if strings.TrimSpace(dedupKey) == "" || strings.TrimSpace(topic) == "" {
		return false, errors.New("store: dedupKey and topic required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	conn, err := s.ensureConnLocked(ctx)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC().UnixMilli()
	res, err := conn.ExecContext(ctx, `
		INSERT OR IGNORE INTO outbox (dedup_key, topic, payload_json, status, created_at_unix_ms)
		VALUES (?, ?, ?, 'pending', ?)
	`, dedupKey, topic, payloadJSON, now)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}
