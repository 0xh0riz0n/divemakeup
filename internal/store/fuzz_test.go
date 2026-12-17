package store

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzVFSPathAndPatch(f *testing.F) {
	f.Add("notes.md", "Spoken summary for task 1")
	f.Add("memory.md", strings.Repeat("中文摘要", 200))
	f.Add("preferences.md", "Line 1\nLine 2\r\nLine 3")
	f.Add("shared/memory.md", "")
	f.Add("task42/notes.md", "ok")
	f.Add("../etc/passwd", "\xff\xfeinvalid utf8")
	f.Add("task1/../memory.md", strings.Repeat("a", 1024))
	f.Add("/etc/shadow", "test")
	f.Add(`task1\notes.md`, "test")
	f.Add("task1/notes.md\x00", "test")

	f.Fuzz(func(t *testing.T, rawPath, spoken string) {
		if len(spoken) > 16384 {
			spoken = spoken[:16384]
		}

		// 1. VFS path traversal and namespace allowlist invariants.
		canon, scope, _, err := ParseVFSPath(rawPath)
		if err == nil {
			if strings.Contains(canon, "..") || strings.HasPrefix(canon, "/") || strings.ContainsAny(canon, "\\\x00") {
				t.Fatalf("ParseVFSPath accepted unsafe canonical path: %q", canon)
			}
			switch scope {
			case ScopeTaskNotes, ScopePermanentMemory, ScopeSharedMemory:
			default:
				t.Fatalf("ParseVFSPath returned unexpected scope %q for %q", scope, canon)
			}
		}

		// 2. Spoken summary MUST remain <= 512 UTF-8 bytes and valid UTF-8 whenever input is valid UTF-8.
		out := FormatSpokenSummary(spoken)
		if len(out) > maxSpokenUTF8Bytes {
			t.Fatalf("FormatSpokenSummary exceeded %d bytes: got %d", maxSpokenUTF8Bytes, len(out))
		}
		if utf8.ValidString(spoken) && !utf8.ValidString(out) {
			t.Fatalf("FormatSpokenSummary broke UTF-8 validity on valid input")
		}
	})
}
