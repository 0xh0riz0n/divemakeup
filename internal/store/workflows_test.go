package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowsAtomicSaveOriginGuardAndParamRendering(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workflows.json")
	wf := Workflow{
		ID:        "wf-invoice",
		Name:      "Export Monthly Invoice",
		Variables: []string{"month"},
		Steps: []string{
			"Open Billing dashboard for {{month}}",
			"Download PDF statement for {{month}}",
		},
	}

	// Anti-injection: voice/model/screen/web CANNOT save workflows!
	for _, badOrigin := range []MemoryOrigin{"", OriginModel, OriginScreen, OriginWeb, OriginMCP} {
		if err := SaveWorkflowsAtomic(path, badOrigin, []Workflow{wf}); !errors.Is(err, ErrWorkflowOriginForbidden) {
			t.Fatalf("origin %q MUST be rejected with ErrWorkflowOriginForbidden, got %v", badOrigin, err)
		}
	}

	// OriginUser saves atomically with 0600 permissions and loads cleanly.
	if err := SaveWorkflowsAtomic(path, OriginUser, []Workflow{wf}); err != nil {
		t.Fatalf("SaveWorkflowsAtomic OriginUser failed: %v", err)
	}
	loaded, err := LoadWorkflows(path)
	if err != nil || len(loaded) != 1 || loaded[0].ID != "wf-invoice" {
		t.Fatalf("LoadWorkflows mismatch: %+v err=%v", loaded, err)
	}

	// Rendering fails closed when variable is missing, contains control/Unicode newline chars, or leaves {{...}}.
	if _, err := loaded[0].RenderSteps(map[string]string{}); !errors.Is(err, ErrInvalidWorkflow) {
		t.Fatalf("missing variable must fail closed, got %v", err)
	}
	if _, err := loaded[0].RenderSteps(map[string]string{"month": "2026-12\nclick 100 100"}); !errors.Is(err, ErrInvalidWorkflow) {
		t.Fatalf("newline control injection must fail closed, got %v", err)
	}
	if _, err := loaded[0].RenderSteps(map[string]string{"month": "2026-12\u2028inject"}); !errors.Is(err, ErrInvalidWorkflow) {
		t.Fatalf("Unicode line separator U+2028 must fail closed, got %v", err)
	}
	steps, err := loaded[0].RenderSteps(map[string]string{"month": "2026-12"})
	if err != nil || len(steps) != 2 || !strings.Contains(steps[0], "2026-12") {
		t.Fatalf("valid RenderSteps failed: %+v err=%v", steps, err)
	}
}
