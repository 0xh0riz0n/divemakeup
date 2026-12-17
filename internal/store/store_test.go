package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestSQLiteWALRecoveryFencingStepsAndVFSACL(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "divemakeup.db")

	// Reject URI query smuggling and symlinks (Codex P1-3).
	if _, err := Open("file:"+dbPath+"?mode=memory", "inst-bad"); !errors.Is(err, ErrUnsafeDBPath) {
		t.Fatalf("expected ErrUnsafeDBPath on URI query, got %v", err)
	}
	linkPath := filepath.Join(dir, "link.db")
	_ = os.Symlink(dbPath, linkPath)
	if _, err := Open(linkPath, "inst-bad"); !errors.Is(err, ErrUnsafeDBPath) {
		t.Fatalf("expected ErrUnsafeDBPath on symlink DB, got %v", err)
	}

	s1, err := Open(dbPath, "broker-inst-1")
	if err != nil {
		t.Fatalf("Open s1: %v", err)
	}
	t.Logf("Verified pure-Go SQLite WAL version: %s", s1.SQLiteVersion())

	ctx := context.Background()
	t1, err := s1.CreateTask(ctx, "task1", "Fill Expense Report", "Fill travel expenses", "mcp-claude")
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	t2, err := s1.CreateTask(ctx, "task2", "Other User Task", "Private", "runtime-1")
	if err != nil {
		t.Fatalf("CreateTask t2: %v", err)
	}

	claimed1, err := s1.ClaimTask(ctx, t1.ID, "mcp-claude")
	if err != nil || claimed1.Status != TaskActive || claimed1.ClaimGen != 1 {
		t.Fatalf("ClaimTask: task=%+v err=%v", claimed1, err)
	}

	// Pre-dispatch step persistence with unique action_id prevents duplicate desktop writes (Codex P0-2).
	if _, err := s1.RecordPendingStep(ctx, TaskStep{
		TaskID: t1.ID, Seq: 1, ActionID: "act-unique-1", Epoch: 1, ActionKind: "click", Summary: "Click Submit",
	}); err != nil {
		t.Fatalf("RecordPendingStep: %v", err)
	}
	if _, err := s1.RecordPendingStep(ctx, TaskStep{
		TaskID: t1.ID, Seq: 2, ActionID: "act-unique-1", Epoch: 1, ActionKind: "click", Summary: "Duplicate",
	}); !errors.Is(err, ErrDuplicateActionID) {
		t.Fatalf("expected ErrDuplicateActionID on duplicate action_id, got %v", err)
	}
	if err := s1.FinalizeStep(ctx, "act-unique-1", domain.OutcomeVerified, true, 42.5, `[]`); err != nil {
		t.Fatalf("FinalizeStep: %v", err)
	}

	// VFS path traversal and strict principal ACLs (Codex P0-1).
	mcpAccess := VFSAccess{PrincipalID: "mcp-claude", Role: domain.RoleMCP}
	adminAccess := VFSAccess{PrincipalID: "broker-admin", Role: domain.RoleUI, AllowPermanentMemoryWrite: true, Origin: OriginUser}

	for _, bad := range []string{"../etc/passwd", "/tmp/x", "task1/../../memory.md", "arbitrary.txt"} {
		if _, err := s1.ReadVFS(ctx, adminAccess, bad); !errors.Is(err, ErrInvalidVFSPath) {
			t.Fatalf("expected ErrInvalidVFSPath for %q, got %v", bad, err)
		}
	}
	// MCP CANNOT write permanent or shared memory by default!
	if _, err := s1.WriteVFS(ctx, mcpAccess, "memory.md", "poisoned"); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("MCP must not write memory.md, got %v", err)
	}
	if _, err := s1.WriteVFS(ctx, mcpAccess, "shared/memory.md", "poisoned"); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("MCP must not write shared/memory.md, got %v", err)
	}
	// MCP CANNOT write another principal's task notes!
	if _, err := s1.WriteVFS(ctx, mcpAccess, t2.ID+"/notes.md", "stolen"); !errors.Is(err, ErrAccessDenied) {
		t.Fatalf("MCP must not write another principal's task notes, got %v", err)
	}
	// MCP CAN write & CAS-patch its OWN task1/notes.md!
	vf, err := s1.WriteVFS(ctx, mcpAccess, "task1/notes.md", "Step 1: open form\n")
	if err != nil || vf.Revision != 1 {
		t.Fatalf("WriteVFS own task notes failed: %+v err=%v", vf, err)
	}
	vf2, err := s1.PatchVFS(ctx, mcpAccess, "task1/notes.md", "open form", "verified form", 1)
	if err != nil || vf2.Revision != 2 || !strings.Contains(vf2.Content, "verified form") {
		t.Fatalf("PatchVFS failed: %+v err=%v", vf2, err)
	}
	if _, err := s1.PatchVFS(ctx, mcpAccess, "task1/notes.md", "verified", "x", 1); !errors.Is(err, ErrVFSRevConflict) {
		t.Fatalf("expected ErrVFSRevConflict on stale revision, got %v", err)
	}

	// Admin writes permanent & shared memory -> granular ClearScope deletes ONLY selected scope!
	if _, err := s1.WriteVFS(ctx, adminAccess, "memory.md", "user prefers dark mode"); err != nil {
		t.Fatalf("WriteVFS memory.md: %v", err)
	}
	if _, err := s1.WriteVFS(ctx, adminAccess, "shared/memory.md", "shared org note"); err != nil {
		t.Fatalf("WriteVFS shared/memory.md: %v", err)
	}
	if _, err := s1.ClearScope(ctx, ScopeSharedMemory); err != nil {
		t.Fatalf("ClearScope shared: %v", err)
	}
	if _, err := s1.ReadVFS(ctx, adminAccess, "shared/memory.md"); !errors.Is(err, ErrVFSNotFound) {
		t.Fatalf("shared/memory.md should be cleared, got %v", err)
	}
	if f, err := s1.ReadVFS(ctx, adminAccess, "memory.md"); err != nil || f.Content == "" {
		t.Fatalf("permanent memory.md must survive ScopeSharedMemory clear, err=%v", err)
	}

	// Spoken summary UTF-8 truncation <= 512 bytes with multi-byte CJK runes.
	longCJK := strings.Repeat("中文摘要测试", 80)
	short := FormatSpokenSummary(longCJK)
	if len(short) > maxSpokenUTF8Bytes || !utf8.ValidString(short) {
		t.Fatalf("FormatSpokenSummary invalid: len=%d valid=%v", len(short), utf8.ValidString(short))
	}

	// Simulate broker crash & restart with a NEW broker instanceID -> fenced recovery pauses abandoned active task1!
	if err := s1.Close(); err != nil {
		t.Fatalf("Close s1: %v", err)
	}
	s2, err := Open(dbPath, "broker-inst-2")
	if err != nil {
		t.Fatalf("Open s2: %v", err)
	}
	defer func() { _ = s2.Close() }()

	recovered, err := s2.RecoverInterruptedTasks(ctx)
	if err != nil || recovered != 1 {
		t.Fatalf("expected 1 recovered active task, got %d err=%v", recovered, err)
	}
	after, err := s2.GetTask(ctx, t1.ID)
	if err != nil || after.Status != TaskPaused || after.ResumeNote != ResumeUserRequestNote {
		t.Fatalf("unexpected recovered task state: %+v err=%v", after, err)
	}
}

func TestStoreHardeningProcessLockCrossPrincipalAndLogicalStepDedup(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "state", "divemakeup.db")
	ctx := context.Background()

	s1, err := Open(dbPath, "")
	if err != nil {
		t.Fatalf("Open s1: %v", err)
	}
	if s1.InstanceID() == "" {
		t.Fatal("expected random non-empty InstanceID")
	}

	// 1. Second live Open on the same DB MUST fail closed with ErrStoreLocked (Codex P1-9, Pi P1-3).
	if _, err := Open(dbPath, ""); !errors.Is(err, ErrStoreLocked) {
		t.Fatalf("expected ErrStoreLocked on concurrent live broker open, got %v", err)
	}

	// 2. Reject malformed task IDs uniformly (Pi P2-8).
	if _, err := s1.CreateTask(ctx, "../bad/id", "Bad", "Bad", "mcp-a"); !errors.Is(err, ErrInvalidTaskID) {
		t.Fatalf("expected ErrInvalidTaskID, got %v", err)
	}

	// 3. Durable logical-step uniqueness UNIQUE(task_id, seq) prevents duplicate execution across epochs (Codex P1-2)
	// and RecordPendingStepFenced rejects stale claim_gen (Codex P1-3).
	if _, err := s1.CreateTask(ctx, "task_a", "Task A", "Goal", "mcp-a"); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	claimed, err := s1.ClaimTask(ctx, "task_a", "mcp-a")
	if err != nil {
		t.Fatalf("ClaimTask: %v", err)
	}
	if _, err := s1.RecordPendingStepFenced(ctx, claimed.ClaimGen+1, "mcp-a", TaskStep{
		TaskID: "task_a", Seq: 1, ActionID: "act-stale-gen", Epoch: 1, ActionKind: "click", Summary: "stale",
	}); !errors.Is(err, ErrClaimConflict) {
		t.Fatalf("expected ErrClaimConflict on wrong claim_gen, got %v", err)
	}
	if _, err := s1.RecordPendingStepFenced(ctx, claimed.ClaimGen, "mcp-a", TaskStep{
		TaskID: "task_a", Seq: 1, ActionID: "act-e1", Epoch: 1, ActionKind: "click", Summary: "step 1",
	}); err != nil {
		t.Fatalf("RecordPendingStepFenced step 1: %v", err)
	}
	if _, err := s1.RecordPendingStepFenced(ctx, claimed.ClaimGen, "mcp-a", TaskStep{
		TaskID: "task_a", Seq: 1, ActionID: "act-e2-different-id", Epoch: 2, ActionKind: "click", Summary: "dup seq across epoch",
	}); !errors.Is(err, ErrDuplicateActionID) {
		t.Fatalf("expected ErrDuplicateActionID on duplicate logical (task_id, seq) across epochs, got %v", err)
	}

	// 4. Clearing ScopeSessionHistory MUST cascade delete task-scoped VFS notes so another principal
	// recreating the same task ID can NEVER read prior principal's notes (Codex P1-8).
	mcpA := VFSAccess{PrincipalID: "mcp-a", Role: domain.RoleMCP}
	mcpB := VFSAccess{PrincipalID: "mcp-b", Role: domain.RoleMCP}
	if _, err := s1.WriteVFS(ctx, mcpA, "task_a/notes.md", "confidential notes from A"); err != nil {
		t.Fatalf("WriteVFS task_a/notes.md: %v", err)
	}
	if _, err := s1.ClearScope(ctx, ScopeSessionHistory); err != nil {
		t.Fatalf("ClearScope session history: %v", err)
	}
	if _, err := s1.CreateTask(ctx, "task_a", "Task A Recreated by B", "New goal", "mcp-b"); err != nil {
		t.Fatalf("recreate task_a by B: %v", err)
	}
	if _, err := s1.ReadVFS(ctx, mcpB, "task_a/notes.md"); !errors.Is(err, ErrVFSNotFound) {
		t.Fatalf("SECURITY FAILURE: principal B read orphaned notes from principal A (got err=%v)", err)
	}

	// 5. After Close(), all store methods MUST return ErrStoreClosed without nil-pointer panic (Pi P2-2).
	if err := s1.Close(); err != nil {
		t.Fatalf("Close s1: %v", err)
	}
	if _, err := s1.GetTask(ctx, "task_a"); !errors.Is(err, ErrStoreClosed) {
		t.Fatalf("expected ErrStoreClosed after Close, got %v", err)
	}
	if _, err := s1.ReadVFS(ctx, mcpB, "memory.md"); !errors.Is(err, ErrStoreClosed) {
		t.Fatalf("expected ErrStoreClosed on ReadVFS after Close, got %v", err)
	}
}
