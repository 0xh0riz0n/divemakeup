package takeover

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

// TestVisualDomainF02_DoubleEsc800msBoundaryMatrix verifies exact 800ms double-Esc timing boundaries
// (799ms terminate, 800ms terminate, 801ms pause), key auto-repeat suppression, and missing KeyUp safety
// (Codex P0-10; pure Zero-MyGo package).
func TestVisualDomainF02_DoubleEsc800msBoundaryMatrix(t *testing.T) {
	t0 := time.Now()
	var lines []string

	runCase := func(name string, gap time.Duration, sendUp bool, wantSecond domain.RevocationReason) {
		var mu sync.Mutex
		now := time.Now()
		clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
		adv := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }

		fr := &fakeRunner{}
		w := newWithRunner(fr, Options{
			HeartbeatInterval: 25 * time.Millisecond,
			HeartbeatTimeout:  500 * time.Millisecond,
			DoubleEscWindow:   800 * time.Millisecond,
			NowFn:             clock,
		})
		sigCh := make(chan ports.TakeoverSignal, 8)
		ctx, cancel := context.WithCancel(context.Background())
		defer func() { cancel(); w.Wait() }()
		if err := w.Start(ctx, func(s ports.TakeoverSignal) { sigCh <- s }); err != nil {
			t.Fatalf("%s Start: %v", name, err)
		}

		fr.send(rawInputEvent{kind: rawEscapeDown})
		s1 := waitForSignals(t, sigCh, 1)
		if s1[0].Reason != domain.RevokeEscPause {
			t.Fatalf("%s: first Esc expected RevokeEscPause, got %v", name, s1[0].Reason)
		}
		// Auto-repeat while held must NOT trigger terminate.
		adv(10 * time.Millisecond)
		fr.send(rawInputEvent{kind: rawEscapeDown, isRepeat: true})
		if sendUp {
			fr.send(rawInputEvent{kind: rawEscapeUp})
		}
		adv(gap - 10*time.Millisecond)
		fr.send(rawInputEvent{kind: rawEscapeDown})
		if sendUp {
			fr.send(rawInputEvent{kind: rawEscapeUp})
		}
		if sendUp {
			s2 := waitForSignals(t, sigCh, 1)
			if s2[0].Reason != wantSecond {
				t.Fatalf("%s (gap=%v): expected %v, got %v", name, gap, wantSecond, s2[0].Reason)
			}
			lines = append(lines, fmt.Sprintf("%-22s gap=%-5v keyUp=%v -> first=%s second=%s PASS", name, gap, sendUp, s1[0].Reason, s2[0].Reason))
		} else {
			// Missing KeyUp must not falsely fire double-Esc terminate on a held repeat.
			select {
			case extra := <-sigCh:
				if extra.Reason == domain.RevokeEscTerminate {
					t.Fatalf("%s: missing KeyUp must not escalate to RevokeEscTerminate", name)
				}
			case <-time.After(40 * time.Millisecond):
			}
			lines = append(lines, fmt.Sprintf("%-22s gap=%-5v keyUp=false -> held suppression PASS", name, gap))
		}
	}

	runCase("boundary_799ms", 799*time.Millisecond, true, domain.RevokeEscTerminate)
	runCase("boundary_800ms", 800*time.Millisecond, true, domain.RevokeEscTerminate)
	runCase("boundary_801ms", 801*time.Millisecond, true, domain.RevokeEscPause)
	runCase("missing_keyup_guard", 200*time.Millisecond, false, domain.RevokeEscPause)

	out := strings.TrimSpace(os.Getenv("DIVEMAKEUP_VISUAL_OUT"))
	if out == "" {
		return
	}
	rec := map[string]any{
		"case_id":          "TC-F02",
		"domain":           "F",
		"title":            "800ms 双 Esc 时间边界矩阵（799ms/800ms/801ms/长按重复/缺 KeyUp）",
		"status":           "PASS",
		"platform":         runtime.GOOS + "-" + runtime.GOARCH,
		"evidence_kind":    "diagnostic_card",
		"assert_kind":      "semantic",
		"duration_ms":      float64(time.Since(t0).Microseconds()) / 1000.0,
		"assertions":       []string{"799ms -> RevokeEscTerminate", "800ms -> RevokeEscTerminate", "801ms -> RevokeEscPause", "Auto-repeat & missing KeyUp never falsely escalate"},
		"diagnostic_lines": lines,
		"screenshots":      []map[string]any{{"file": "F02_double_esc_800ms_matrix.png", "caption": "800ms Double-Esc Timing Boundary & Auto-Repeat Matrix"}},
		"timestamp_utc":    time.Now().UTC().Format(time.RFC3339),
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		t.Fatalf("marshal TC-F02: %v", err)
	}
	dir := filepath.Join(out, "cases")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir cases: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "TC-F02.json"), raw, 0o644); err != nil {
		t.Fatalf("write TC-F02: %v", err)
	}
}
