package classic_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/classic"
)

// TestLiveOpenCodeClassicPlannerSmoke verifies OpenAICompatPlanner against the live
// OpenCode Go DeepSeek V4.1 Flash endpoint without ever logging or printing API credentials.
func TestLiveOpenCodeClassicPlannerSmoke(t *testing.T) {
	if os.Getenv("DIVEMAKEUP_RUN_LIVE_TESTS") != "1" {
		t.Skip("set DIVEMAKEUP_RUN_LIVE_TESTS=1 to run live Classic Engine planner verification")
	}
	key := os.Getenv("opencode_key")
	if key == "" {
		t.Skip("opencode_key not set")
	}
	planner, err := classic.NewOpenAICompatPlanner(classic.OpenAICompatConfig{
		Endpoint: "https://opencode.ai/zen/go/v1/chat/completions",
		Model:    "deepseek-v4.1-flash",
		APIKey:   key,
		ExtraHeaders: map[string]string{
			"x-opencode-session": "divemakeup-m2-live-smoke",
		},
		Timeout: 25 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatPlanner: %v", err)
	}
	defer planner.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	t0 := time.Now()
	dec, err := planner.Plan(ctx, classic.PlanRequest{
		TaskID:  "live-classic-1",
		Prompt:  "Move the cursor to x=320, y=240 on the Notes window to inspect the Save button.",
		StepSeq: 1,
		Observation: domain.ObservationSnapshot{
			ObservationID: "obs-live-1",
			SessionID:     "live-sess",
			Epoch:         1,
			CapturedAt:    time.Now(),
			ActiveWindow: domain.WindowIdentity{
				WindowID:  "win-notes-1",
				AppID:     "com.apple.Notes",
				Title:     "Draft Notes",
				Integrity: domain.IntegrityMedium,
				Bounds:    domain.Rect{X: 0, Y: 0, Width: 1280, Height: 800},
			},
		},
	})
	elapsed := time.Since(t0)
	if err != nil {
		t.Fatalf("live OpenCode Classic Plan failed after %v: %v", elapsed, err)
	}
	if dec.Done || dec.Action == nil {
		t.Fatalf("expected non-done planned action, got dec=%+v", dec)
	}
	t.Logf("LIVE Classic Planner (deepseek-v4.1-flash) PASS in %v: kind=%s target=(%.0f,%.0f) summary=%q",
		elapsed, dec.Action.Kind, dec.Action.TargetPoint.X, dec.Action.TargetPoint.Y, dec.Action.Summary)
}
