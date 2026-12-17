package ui

import (
	"context"
	"testing"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

func TestReplayStoreAndCaptureExclusionFailClosed(t *testing.T) {
	st := NewReplayStore()
	st.Load("task-1", "Demo Replay", []ReplayStep{
		{
			Seq:        1,
			ActionID:   "a1",
			ActionKind: "move",
			Summary:    "hover save",
			Outcome:    "verified",
			Verified:   true,
			LatencyMS:  12.5,
			Annotations: []dsl.AnnotationCommand{
				{Op: dsl.AnnotCircle, Points: []domain.Point{{X: 100, Y: 100}}, Radius: 24, Color: "blue", ID: "btn1"},
			},
		},
		{
			Seq:        2,
			ActionID:   "a2",
			ActionKind: "click",
			Summary:    "click save",
			Outcome:    "submitted",
			Verified:   true,
			LatencyMS:  18.2,
		},
	})
	if st.Count() != 2 {
		t.Fatalf("expected 2 steps, got %d", st.Count())
	}

	uiSt := NewReplayUIState(nil, st)
	suspendedReason := ""
	clearedOverlay := false
	uiSt.ExclusionVerifier = func() bool { return false }
	uiSt.OnSuspendSharing = func(reason string) bool {
		suspendedReason = reason
		return false // Unconfirmed sharing suspension -> MUST fail closed (hide content + zero projection)!
	}
	uiSt.OnClearOverlay = func() { clearedOverlay = true }
	var projected int
	uiSt.OnProjectAnnotations = func(cmds []dsl.AnnotationCommand) { projected = len(cmds) }

	// Unverified capture exclusion with unconfirmed suspension MUST hide details and project ZERO annotations (Codex P2-5).
	uiSt.RefreshFromStore()
	if suspendedReason == "" || !clearedOverlay || projected != 0 {
		t.Fatalf("expected fail-closed replay hide: suspended=%q cleared=%v projected=%d", suspendedReason, clearedOverlay, projected)
	}
	if uiSt.StepDetail.Get() == "" || uiSt.StepDetail.Get()[0] == '#' {
		t.Fatalf("expected sensitive step summary to be hidden, got %q", uiSt.StepDetail.Get())
	}

	// Confirmed sharing suspension allows safe local Replay viewing with banner intact.
	uiSt.OnSuspendSharing = func(reason string) bool { return true }
	uiSt.RefreshFromStore()
	if projected != 1 || uiSt.StepCounter.Get() != "1 / 2" {
		t.Fatalf("expected safe replay after confirmed sharing suspension: projected=%d counter=%q", projected, uiSt.StepCounter.Get())
	}

	// Next step with verified exclusion clears banner and advances playhead.
	uiSt.ExclusionVerifier = func() bool { return true }
	st.Next()
	uiSt.RefreshFromStore()
	if uiSt.StepCounter.Get() != "2 / 2" {
		t.Fatalf("expected 2 / 2, got %q", uiSt.StepCounter.Get())
	}
	if uiSt.ExclusionBanner.Get() != "" {
		t.Fatalf("expected cleared exclusion banner, got %q", uiSt.ExclusionBanner.Get())
	}
	st.Prev()
	st.Reset()
	cur, idx, total, ok := st.Current()
	if !ok || idx != 0 || total != 2 || cur.ActionID != "a1" {
		t.Fatalf("unexpected reset state: cur=%+v idx=%d total=%d ok=%v", cur, idx, total, ok)
	}
}

func TestRunDoctorAndOfflineEval(t *testing.T) {
	ctx := context.Background()
	doc := RunDoctor(ctx, "")
	if !doc.Healthy || !doc.ConfigValid || doc.SandboxCount != 3 {
		t.Fatalf("unexpected doctor report: %+v", doc)
	}
	ev := RunOfflineEval(ctx)
	if !ev.AllPassed || ev.TotalCases != 5 || ev.PassedCases != 5 {
		t.Fatalf("expected all 5 offline eval cases to pass, got %+v", ev)
	}
}

func TestLiveBarDoubleConsentModeSwitchAndReplayButton(t *testing.T) {
	lb := NewLiveBarState(LangEN, 1)
	replayOpened := 0
	execConfirmed := 0
	execDisabled := 0
	lb.OnOpenReplay = func() { replayOpened++ }
	lb.OnConfirmEnableExec = func() { execConfirmed++ }
	lb.OnDisableExec = func() { execDisabled++ }

	tester := mygoui.NewTester(func() { RenderLiveBar(lb) }, 560, 380)
	defer tester.Close()

	// Standalone cmd/dive (LauncherConnected == false) MUST hide mode switch, while Replay remains accessible in ••• More menu.
	if err := tester.Click("More"); err != nil {
		t.Fatalf("open More menu: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("Enable Exec…"); ok {
		t.Fatalf("standalone cmd/dive must hide execution mode toggle when LauncherConnected is false")
	}
	if err := tester.Click("Task Replay"); err != nil {
		t.Fatalf("click Task Replay: %v", err)
	}
	if replayOpened != 1 {
		t.Fatalf("expected OnOpenReplay called once, got %d", replayOpened)
	}

	// Connected under dive-launcher: single click on "Enable Exec…" MUST ONLY open consent banner, NEVER confirm!
	lb.LauncherConnected.Set(true)
	tester.Frame()
	if err := tester.Click("More"); err != nil {
		t.Fatalf("open More menu for exec: %v", err)
	}
	tester.Frame()
	if err := tester.Click("Enable Exec…"); err != nil {
		t.Fatalf("click Enable Exec…: %v", err)
	}
	tester.Frame()
	if !lb.ConsentPending.Get() || execConfirmed != 0 {
		t.Fatalf("single click must open consent banner without enabling exec: pending=%v confirmed=%d", lb.ConsentPending.Get(), execConfirmed)
	}

	// Clicking Cancel dismisses consent without enabling execution.
	if err := tester.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel: %v", err)
	}
	tester.Frame()
	if lb.ConsentPending.Get() || execConfirmed != 0 {
		t.Fatalf("cancel must clear consent without enabling exec: pending=%v confirmed=%d", lb.ConsentPending.Get(), execConfirmed)
	}

	// Second step: More -> Enable Exec… -> Confirm Exec invokes OnConfirmEnableExec exactly once.
	if err := tester.Click("More"); err != nil {
		t.Fatalf("open More menu second time: %v", err)
	}
	tester.Frame()
	if err := tester.Click("Enable Exec…"); err != nil {
		t.Fatalf("click Enable Exec… second time: %v", err)
	}
	tester.Frame()
	if err := tester.Click("Confirm Exec"); err != nil {
		t.Fatalf("click Confirm Exec: %v", err)
	}
	tester.Frame()
	if execConfirmed != 1 || lb.ConsentPending.Get() {
		t.Fatalf("expected explicit double confirmation to invoke OnConfirmEnableExec once, confirmed=%d pending=%v", execConfirmed, lb.ConsentPending.Get())
	}

	// Once in ExecMode, clicking More -> "Back to Tutor" calls OnDisableExec.
	lb.SetExecMode(true, "")
	tester.Frame()
	if lb.StatusText.Get() != "Controlled Exec" {
		t.Fatalf("expected Controlled Exec status label, got %q", lb.StatusText.Get())
	}
	if err := tester.Click("More"); err != nil {
		t.Fatalf("open More menu to disable exec: %v", err)
	}
	tester.Frame()
	if err := tester.Click("Back to Tutor"); err != nil {
		t.Fatalf("click Back to Tutor: %v", err)
	}
	if execDisabled != 1 {
		t.Fatalf("expected OnDisableExec called once, got %d", execDisabled)
	}
}
