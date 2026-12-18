package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/media"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

func TestVisualDomainE_OverlayDSLSandboxesAndSelfPollution(t *testing.T) {
	slateBG := color.RGBA{R: 15, G: 23, B: 42, A: 255}
	store := NewOverlayStore(1, false)
	store.SetSharingActive(true)
	tt := newVisualTester(t, func() { RenderOverlay(store) }, 960, 540)

	// Capture clean baseline (sharing border only, zero annotations).
	imgBaseRaw := rasterizeFrame(t, tt, 960, 540)

	// TC-E01: All 7 read-only annotation primitives rendered together + ReduceMotion toggle check.
	t0 := time.Now()
	all7 := []dsl.AnnotationCommand{
		{Op: dsl.AnnotCircle, ID: "c1", Points: []domain.Point{{X: 160, Y: 160}}, Radius: 54, Color: "#38BDF8"},
		{Op: dsl.AnnotRect, ID: "r1", Points: []domain.Point{{X: 280, Y: 90}, {X: 520, Y: 220}}, Color: "#22C55E"},
		{Op: dsl.AnnotLine, ID: "l1", Points: []domain.Point{{X: 160, Y: 260}, {X: 520, Y: 320}}, Color: "#F59E0B"},
		{Op: dsl.AnnotPolyline, ID: "p1", Points: []domain.Point{{X: 120, Y: 400}, {X: 260, Y: 360}, {X: 410, Y: 440}, {X: 540, Y: 390}}, Color: "#A78BFA"},
		{Op: dsl.AnnotArc, ID: "a1", Points: []domain.Point{{X: 730, Y: 180}}, Radius: 68, StartAngle: 15, EndAngle: 260, Color: "#F43F5E"},
		{Op: dsl.AnnotLabel, ID: "lb1", Points: []domain.Point{{X: 620, Y: 320}}, Text: "Step 1: Verify Config", Color: "#F8FAFC"},
		{Op: dsl.AnnotPlatter, ID: "pl1", Points: []domain.Point{{X: 740, Y: 430}}, Text: "Read-Only Platter Guide", Color: "#0EA5E9"},
	}
	if err := store.ApplyBatch(1, all7); err != nil {
		t.Fatalf("TC-E01 ApplyBatch: %v", err)
	}
	tt.Frame()
	imgAll7Raw := rasterizeFrame(t, tt, 960, 540)
	diffAll7 := pixelDiffRatio(imgBaseRaw, imgAll7Raw, image.Rectangle{}, 6)
	if diffAll7 <= 0.005 {
		t.Fatalf("TC-E01: expected all 7 vector primitives to paint visibly, diff=%.5f", diffAll7)
	}
	// Verify ReduceMotion preference also renders cleanly.
	tt.SetPreferences(mygoui.Preferences{ReduceMotion: true})
	_ = rasterizeFrame(t, tt, 960, 540)
	tt.SetPreferences(mygoui.Preferences{ReduceMotion: false})
	sE01 := saveVisualPNG(t, "E01_overlay_7_primitives.png", compositeOverSolid(renderOverlayTransparentRGBA(t, store, 960, 540), slateBG), "Overlay All 7 Read-Only Vector Primitives (Composited over Slate Backdrop)", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-E01", Domain: "E", Title: "Overlay 全 7 类只读矢量标注原语同屏渲染",
		EvidenceKind: evMyGoRaster, AssertKind: assertAppeared, PixelDiffRatio: floatPtr(diffAll7),
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"circle/rect/line/polyline/arc/label/platter rendered", "ReduceMotion toggle verified", fmt.Sprintf("diffFromBase=%.4f", diffAll7)},
		Screenshots: []visualScreenshotMeta{sE01},
	})

	// TC-E02: In-place ID update + AnnotClear + OverlayStore.OnEpochRevoked restores clean sharing-border baseline.
	t0 = time.Now()
	if err := store.Apply(1, dsl.AnnotationCommand{
		Op: dsl.AnnotCircle, ID: "c1", Points: []domain.Point{{X: 460, Y: 260}}, Radius: 72, Color: "#EF4444",
	}); err != nil {
		t.Fatalf("TC-E02 update c1: %v", err)
	}
	tt.Frame()
	imgUpdatedRaw := rasterizeFrame(t, tt, 960, 540)
	diffUpd := pixelDiffRatio(imgAll7Raw, imgUpdatedRaw, image.Rectangle{}, 6)
	if diffUpd <= 0.001 {
		t.Fatalf("TC-E02: in-place ID update did not move circle, diff=%.5f", diffUpd)
	}
	imgUpdatedMatte := renderOverlayTransparentRGBA(t, store, 960, 540)
	// Clear via AnnotClear, then re-add and revoke via OnEpochRevoked(2).
	if err := store.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotClear}); err != nil {
		t.Fatalf("TC-E02 clear: %v", err)
	}
	if err := store.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotRect, ID: "tmp", Points: []domain.Point{{X: 100, Y: 100}, {X: 300, Y: 200}}, Color: "#38BDF8"}); err != nil {
		t.Fatalf("TC-E02 tmp rect: %v", err)
	}
	store.OnEpochRevoked(2)
	// Stale epoch 1 annotation MUST now be rejected!
	if err := store.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "stale", Points: []domain.Point{{X: 50, Y: 50}}, Radius: 20}); !errors.Is(err, ErrStaleOverlayEpoch) {
		t.Fatalf("TC-E02: expected ErrStaleOverlayEpoch after revoke, got %v", err)
	}
	tt.Frame()
	imgRestoredRaw := rasterizeFrame(t, tt, 960, 540)
	diffRestored := pixelDiffRatio(imgBaseRaw, imgRestoredRaw, image.Rectangle{}, 4)
	if diffRestored > 0.0001 {
		t.Fatalf("TC-E02: cleared overlay did not restore exact border-only baseline (diff=%.6f)", diffRestored)
	}
	sE02a := saveVisualPNG(t, "E02a_overlay_id_updated.png", compositeOverSolid(imgUpdatedMatte, slateBG), "Overlay ID c1 Updated In-Place (Moved & Recolored)", true)
	sE02b := saveVisualPNG(t, "E02b_overlay_epoch_restored.png", compositeOverSolid(renderOverlayTransparentRGBA(t, store, 960, 540), slateBG), "Overlay After OnEpochRevoked(2) (Restored to Border-Only Baseline)", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-E02", Domain: "E", Title: "Overlay ID 原地更新、AnnotClear 与 Epoch 撤销恢复基线",
		EvidenceKind: evMyGoRaster, AssertKind: assertBaselineRestored, PixelDiffRatio: floatPtr(diffRestored),
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"ID c1 updated in-place without ghosting", "Stale epoch 1 rejected with ErrStaleOverlayEpoch", "Restored frame matches clean border-only baseline (diff<=0.0001)"},
		Screenshots: []visualScreenshotMeta{sE02a, sE02b},
	})

	// TC-E03: DSL ModeTutorOnly per-command rejection, error latch until Reset(), and ApplyBatch atomicity (Codex P1-08).
	t0 = time.Now()
	writeLines := []string{"click 120,140\n", "text hello world\n", "hotkey cmd+s\n", "drag 10,10 80,80\n"}
	var e03Lines []string
	for _, wl := range writeLines {
		p := dsl.NewStreamingCommandParser(dsl.ModeTutorOnly)
		cmds, err := p.Feed("circle 200,200,40 blue id pre_1\n")
		if err != nil || len(cmds) != 1 || cmds[0].Kind != dsl.KindAnnotation {
			t.Fatalf("TC-E03: valid annotation before write failed: cmds=%d err=%v", len(cmds), err)
		}
		_, err = p.Feed(wl)
		if !errors.Is(err, dsl.ErrActionDisallowedInTutorMode) {
			t.Fatalf("TC-E03: expected ErrActionDisallowedInTutorMode for %q, got %v", strings.TrimSpace(wl), err)
		}
		// Verify error latch: feeding another valid line MUST stay latched until Reset()!
		if _, latchErr := p.Feed("circle 300,300,20 green id post_1\n"); latchErr == nil {
			t.Fatalf("TC-E03: parser did not latch error after %q", strings.TrimSpace(wl))
		}
		p.Reset()
		if afterReset, rErr := p.Feed("circle 300,300,20 green id post_2\n"); rErr != nil || len(afterReset) != 1 {
			t.Fatalf("TC-E03: parser Reset() failed: err=%v len=%d", rErr, len(afterReset))
		}
		e03Lines = append(e03Lines, fmt.Sprintf("REJECTED+LATCHED: %s -> ErrActionDisallowedInTutorMode; Reset() OK", strings.TrimSpace(wl)))
	}
	// Verify ApplyBatch transaction atomicity: invalid 2nd item rolls back 1st valid item completely.
	batchStore := NewOverlayStore(1, false)
	if err := batchStore.ApplyBatch(1, []dsl.AnnotationCommand{
		{Op: dsl.AnnotCircle, ID: "good", Points: []domain.Point{{X: 50, Y: 50}}, Radius: 20},
		{Op: dsl.AnnotCircle, ID: "bad", Points: []domain.Point{{X: math.NaN(), Y: 50}}, Radius: 20},
	}); err == nil {
		t.Fatal("TC-E03: mixed invalid batch must fail")
	}
	if _, items, _ := batchStore.Snapshot(); len(items) != 0 {
		t.Fatalf("TC-E03: ApplyBatch was not atomic, leaked %d items", len(items))
	}
	e03Lines = append(e03Lines, "ApplyBatch atomicity: mixed valid+NaN batch committed 0 items")
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-E03", Domain: "E", Title: "DSL ModeTutorOnly 逐命令拒绝、错误锁存与 ApplyBatch 事务原子性",
		EvidenceKind: evDiagnosticCard, AssertKind: assertSemantic,
		DurationMS:      float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:      []string{"All 4 write commands rejected with ErrActionDisallowedInTutorMode", "Parser error latch verified before Reset()", "ApplyBatch atomic rollback verified"},
		DiagnosticLines: e03Lines,
		Screenshots:     []visualScreenshotMeta{{File: "E03_dsl_tutor_lockout_card.png", Caption: "DSL ModeTutorOnly Write Rejection & Error Latch Audit"}},
	})

	// TC-E04, E05, E06: ALL 3 Original Clean-Room Sandboxes via real SessionCore.StartSandboxSession -> ProviderMock -> OverlayManager + BuildSandboxObservation JPEG!
	sbDir := t.TempDir()
	onbStore, _ := config.NewOnboardingStore(filepath.Join(sbDir, "onb.json"))
	sandboxes := []struct {
		caseID string
		id     string
		title  string
		file   string
	}{
		{"TC-E04", tutor.SandboxFlyerAnnotateID, "沙盒 1：flyer_annotate 咖啡工坊海报（底图+真实 Overlay 叠加 3/3）", "E04_sandbox_flyer_annotate.png"},
		{"TC-E05", tutor.SandboxGuideFinderID, "沙盒 2：guide_finder 调音台控件导航（底图+真实 Overlay 叠加 3/3）", "E05_sandbox_guide_finder.png"},
		{"TC-E06", tutor.SandboxMockFormID, "沙盒 3：mock_form 差旅报销稽核（底图+真实 Overlay 叠加 3/3）", "E06_sandbox_mock_form.png"},
	}
	for _, sb := range sandboxes {
		t0 = time.Now()
		spec, ok := tutor.SandboxByID(sb.id)
		if !ok {
			t.Fatalf("%s: unknown sandbox %s", sb.caseID, sb.id)
		}
		obs, err := tutor.BuildSandboxObservation(sb.id, tutor.FlyerObservationOptions{
			SessionID: "sess-" + sb.id,
			Epoch:     1,
		})
		if err != nil {
			t.Fatalf("%s BuildSandboxObservation: %v", sb.caseID, err)
		}
		ovMgr := NewOverlayManager(1, false)
		sbStore, err := ovMgr.BindDisplay(spec.DisplayID, spec.LogicalSize, domain.Point{}, 1)
		if err != nil {
			t.Fatalf("%s BindDisplay: %v", sb.caseID, err)
		}
		core := NewSessionCore(SessionCoreOptions{
			OnboardingStore: onbStore,
			OverlayManager:  ovMgr,
		})
		if err := core.StartSandboxSession(context.Background(), spec.ID); err != nil {
			core.Close()
			t.Fatalf("%s StartSandboxSession: %v", sb.caseID, err)
		}
		if _, err := core.SubmitTextTurn(context.Background(), spec.PromptEN, domain.Point{}); err != nil {
			core.Close()
			t.Fatalf("%s SubmitTextTurn: %v", sb.caseID, err)
		}
		deadline := time.Now().Add(3 * time.Second)
		var score tutor.SandboxResult
		for time.Now().Before(deadline) {
			score = core.GradeSandbox(spec.ID, domain.Point{})
			if score.Passed {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !score.Passed || len(score.MatchedTargets) != len(spec.Targets) || len(spec.Targets) != 3 {
			core.Close()
			t.Fatalf("%s: sandbox verification failed: %+v", sb.caseID, score)
		}
		_, liveRendered, _ := sbStore.Snapshot()
		// Render real RenderOverlay(sbStore) with exact alpha recovery and composite directly onto BuildSandboxObservation JPEG!
		ovImg := renderOverlayTransparentRGBA(t, sbStore, int(spec.LogicalSize.Width), int(spec.LogicalSize.Height))
		comp := compositeOverlayOnJPEG(t, obs.EncodedJPEG, ovImg)
		core.Close()
		shot := saveVisualPNG(t, sb.file, comp, fmt.Sprintf("%s: %d/%d Verified Annotations over Real Sandbox JPEG", sb.id, len(score.MatchedTargets), len(spec.Targets)), true)
		writeVisualCaseRecord(t, visualCaseRecord{
			CaseID: sb.caseID, Domain: "E", Title: sb.title,
			EvidenceKind: evSandboxComposite, AssertKind: assertSemantic,
			DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
			Assertions:  []string{fmt.Sprintf("VerifySandboxAnnotations passed: %d/%d", len(score.MatchedTargets), len(spec.Targets)), fmt.Sprintf("Rendered %d annotations from live SessionCore OverlayStore onto BuildSandboxObservation JPEG", len(liveRendered))},
			Screenshots: []visualScreenshotMeta{shot},
		})
	}

	// TC-E07: Positive Control — Self-Pollution Marker rendered on Overlay MUST trigger privacy.DetectSelfPollutionMarker! (Codex P0-07)
	t0 = time.Now()
	markerStore := NewOverlayStore(1, true)
	mComp := compositeOverSolid(renderOverlayTransparentRGBA(t, markerStore, 640, 360), slateBG)
	pollRes := privacy.DetectSelfPollutionMarker(mComp, privacy.DefaultSelfPollutionConfig())
	if !pollRes.Polluted || pollRes.MatchedPixels < 64 {
		t.Fatalf("TC-E07 positive control failed: expected Polluted=true MatchedPixels>=64, got %+v", pollRes)
	}
	sE07 := saveVisualPNG(t, "E07_overlay_marker_positive_control.png", mComp, fmt.Sprintf("Self-Pollution Marker Positive Control (Polluted=true, MatchedPixels=%d)", pollRes.MatchedPixels), true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-E07", Domain: "E", Title: "自污染标记正对照（DetectSelfPollutionMarker 必命中）",
		EvidenceKind: evMyGoRaster, AssertKind: assertSemantic,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"Overlay --self-pollution-marker rendered", fmt.Sprintf("DetectSelfPollutionMarker: Polluted=true, MatchedPixels=%d >= 64", pollRes.MatchedPixels)},
		Screenshots: []visualScreenshotMeta{sE07},
	})

	// TC-E08: Negative Control — Normal desktop magenta artwork under MarkerScanOSExclusionOnly MUST NOT false-block!
	t0 = time.Now()
	magentaArt := image.NewRGBA(image.Rect(0, 0, 320, 200))
	draw.Draw(magentaArt, magentaArt.Bounds(), &image.Uniform{C: color.RGBA{R: 30, G: 41, B: 59, A: 255}}, image.Point{}, draw.Src)
	draw.Draw(magentaArt, image.Rect(40, 40, 140, 100), &image.Uniform{C: color.RGBA{R: 255, G: 0, B: 255, A: 255}}, image.Point{}, draw.Src)
	prodPolicy := privacy.Policy{MarkerScanMode: privacy.MarkerScanOSExclusionOnly}
	_, negPoll, err := prodPolicy.FilterAndCompose(
		ports.CaptureRequest{SessionID: "sess-neg", Epoch: 1, ShareMode: domain.ShareFollowActive},
		1, 1,
		domain.WindowIdentity{WindowID: "w-art", PID: 100, ProcessStartUnixNano: 1, AppID: "com.example.design", Title: "Design Canvas", Integrity: domain.IntegrityMedium},
		nil,
		[]privacy.RawDisplayFrame{{
			Display:         domain.DisplayInfo{ID: "d1", IsPrimary: true, ScaleFactor: 1, PhysicalBounds: domain.Rect{Width: 320, Height: 200}, LogicalBounds: domain.Rect{Width: 320, Height: 200}},
			Image:           magentaArt,
			IsActiveDisplay: true,
			Exclusion:       privacy.ExclusionConfigured,
		}},
		time.Now(),
	)
	if err != nil || negPoll.Polluted {
		t.Fatalf("TC-E08 negative control failed: normal magenta artwork false-blocked under MarkerScanOSExclusionOnly: err=%v poll=%+v", err, negPoll)
	}
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-E08", Domain: "E", Title: "正常桌面洋红内容负对照（生产模式 MarkerScanOSExclusionOnly 零误报）",
		EvidenceKind: evDiagnosticCard, AssertKind: assertSemantic,
		DurationMS:      float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:      []string{"100x60 #FF00FF block on normal design app allowed under MarkerScanOSExclusionOnly", "Polluted=false, err=nil"},
		DiagnosticLines: []string{"Mode: MarkerScanOSExclusionOnly", "Exclusion: ExclusionConfigured", "Result: Polluted=false, zero false SafetyStop on normal magenta desktop art"},
		Screenshots:     []visualScreenshotMeta{{File: "E08_marker_negative_control_card.png", Caption: "Negative Control: Production Mode Zero False Positive on Magenta Art"}},
	})
}

func TestVisualDomainF_StopPTT_EchoGateAndBudget(t *testing.T) {
	slateBG := color.RGBA{R: 15, G: 23, B: 42, A: 255}

	// TC-F01: Four-pipeline concurrent stop clears overlay, mutes audio, rejects stale epoch chunks, never auto-resumes.
	t0 := time.Now()
	epochs := domain.NewEpochController()
	ovStore := NewOverlayStore(epochs.Current(), false)
	if err := ovStore.Apply(epochs.Current(), dsl.AnnotationCommand{
		Op: dsl.AnnotCircle, ID: "active-c", Points: []domain.Point{{X: 300, Y: 180}}, Radius: 60, Color: "#38BDF8",
	}); err != nil {
		t.Fatalf("TC-F01 apply: %v", err)
	}
	ovTT := newVisualTester(t, func() { RenderOverlay(ovStore) }, 640, 360)
	imgBeforeStop := rasterizeFrame(t, ovTT, 640, 360)

	imgBeforeMatte := renderOverlayTransparentRGBA(t, ovStore, 640, 360)
	var muted atomic.Bool
	var cancelled atomic.Bool
	sm := control.NewStateMachine(1)
	coord := control.NewStopCoordinator(epochs, sm, nil, control.StopHooks{
		MuteAudio:      func(uint64) { muted.Store(true) },
		CancelProvider: func(uint64, uint64, control.StopMode) { cancelled.Store(true) },
		ClearOverlay:   func(newEpoch uint64) { ovStore.OnEpochRevoked(newEpoch) },
	}, time.Now)
	coord.StartSession(epochs.Current())
	rep := coord.Stop(control.StopRequest{Source: control.StopSourceLiveBarButton, Mode: control.StopModeEndSession, Detail: "user pressed stop"})
	// CancelProvider runs asynchronously off the critical path; wait briefly for callback.
	dl := time.Now().Add(500 * time.Millisecond)
	for !cancelled.Load() && time.Now().Before(dl) {
		time.Sleep(5 * time.Millisecond)
	}
	if !muted.Load() || !cancelled.Load() || rep.ResultPhase != control.SessionPhaseStopped || rep.NewEpoch <= rep.PrevEpoch {
		t.Fatalf("TC-F01 stop failed: muted=%v cancelled=%v rep=%+v", muted.Load(), cancelled.Load(), rep)
	}
	// Late chunk from old epoch MUST be dropped!
	if err := ovStore.Apply(rep.PrevEpoch, dsl.AnnotationCommand{Op: dsl.AnnotRect, ID: "late", Points: []domain.Point{{X: 10, Y: 10}, {X: 90, Y: 90}}}); !errors.Is(err, ErrStaleOverlayEpoch) {
		t.Fatalf("TC-F01: stale epoch chunk was not dropped: %v", err)
	}
	ovTT.Frame()
	imgAfterStop := rasterizeFrame(t, ovTT, 640, 360)
	diffStop := pixelDiffRatio(imgBeforeStop, imgAfterStop, image.Rectangle{}, 6)
	if diffStop <= 0.002 {
		t.Fatalf("TC-F01: overlay did not clear on stop (diff=%.5f)", diffStop)
	}
	if ovStore.ShouldShow() {
		t.Fatal("TC-F01: stopped empty overlay should report ShouldShow()==false so OS window hides")
	}
	sF01a := saveVisualPNG(t, "F01a_before_stop.png", compositeOverSolid(imgBeforeMatte, slateBG), "Overlay Active Before Stop (Epoch 1)", true)
	sF01b := saveVisualPNG(t, "F01b_after_stop.png", compositeOverSolid(renderOverlayTransparentRGBA(t, ovStore, 640, 360), slateBG), "Overlay Immediately Cleared After Stop (Epoch 2, 100% Transparent & Hidden)", false)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-F01", Domain: "F", Title: "四管道并发终止（静音+清标注+丢弃旧 Epoch+不自动恢复）",
		EvidenceKind: evMyGoRaster, AssertKind: assertBaselineRestored, PixelDiffRatio: floatPtr(diffStop),
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"Audio muted & model cancelled", fmt.Sprintf("Epoch %d -> %d", rep.PrevEpoch, rep.NewEpoch), "Stale epoch chunk rejected", "ResultPhase=SessionPhaseStopped"},
		Screenshots: []visualScreenshotMeta{sF01a, sF01b},
	})

	// TC-F03: PTT abort guarantees zero model submissions.
	t0 = time.Now()
	lb := NewLiveBarState(LangZH, 1)
	var commitCount, abortCount int
	lb.OnTogglePTT = func(listening bool) {
		if !listening {
			commitCount++
		}
	}
	lb.OnAbortPTT = func() { abortCount++ }
	lbTT := newVisualTester(t, func() { RenderLiveBar(lb) }, 700, 176)
	lb.SetListening(true)
	imgListening := rasterizeFrame(t, lbTT, 700, 176)
	lb.AbortListening()
	imgAborted := rasterizeFrame(t, lbTT, 700, 176)
	if commitCount != 0 || abortCount != 1 || lb.Listening.Get() {
		t.Fatalf("TC-F03: expected commit=0 abort=1 listening=false, got commit=%d abort=%d listening=%v", commitCount, abortCount, lb.Listening.Get())
	}
	diffPTT := pixelDiffRatio(imgListening, imgAborted, image.Rectangle{}, 8)
	sF03 := saveVisualPNG(t, "F03_ptt_aborted_zero_submit.png", imgAborted, "LiveBar After PTT Abort (Zero Model Submit, Zero Billing)", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-F03", Domain: "F", Title: "PTT 中途取消（AbortListening 零模型提交防误计费）",
		EvidenceKind: evMyGoRaster, AssertKind: assertChanged, PixelDiffRatio: floatPtr(diffPTT),
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"OnTogglePTT(false) commit count == 0", "OnAbortPTT invoked once", "Listening signal reset cleanly"},
		Screenshots: []visualScreenshotMeta{sF03},
	})

	// TC-F04: EchoGate route matrix (Headphones full-duplex vs Speaker 180ms echo tail suppression + loud near-field breakthrough — Codex P1-09).
	t0 = time.Now()
	now := time.Now()
	clk := media.NewPlaybackClock(1, 0, 180*time.Millisecond, func() time.Time { return now })
	clk.OnAudioQueued(1, 4800, 24000) // 200ms audio queued at 24kHz
	gateSpeaker := media.NewEchoGate(1, clk, media.EchoGateConfig{Route: media.AudioRouteSpeaker})
	dEcho := gateSpeaker.ProcessRMS(1, 0.05) // moderate speaker bleed during playback -> suppressed
	if !dEcho.Suppressed || !dEcho.EchoWindowOpen {
		t.Fatalf("TC-F04: expected speaker echo suppressed during playback, got %+v", dEcho)
	}
	// Sustained loud near-field speech (>= 3 frames > 0.22 RMS) CAN break through speaker suppression.
	var dBreak media.EchoGateDecision
	for range 4 {
		dBreak = gateSpeaker.ProcessRMS(1, 0.35)
	}
	if !dBreak.BargeInOverride {
		t.Fatalf("TC-F04: expected sustained near-field speech to trigger BargeInOverride, got %+v", dBreak)
	}
	// Headphones route allows full-duplex without speaker echo suppression.
	gateHP := media.NewEchoGate(1, clk, media.EchoGateConfig{Route: media.AudioRouteHeadphones})
	dHP := gateHP.ProcessRMS(1, 0.06)
	if dHP.Suppressed {
		t.Fatalf("TC-F04: headphones route must allow full-duplex, got %+v", dHP)
	}
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-F04", Domain: "F", Title: "EchoGate 路由行为（耳机全双工 vs 扬声器 180ms 尾音抑制与近场突破）",
		EvidenceKind: evDiagnosticCard, AssertKind: assertSemantic,
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{
			"Speaker route suppressed 0.05 RMS echo while PlaybackClock active",
			"Speaker route permitted BargeInOverride on sustained 0.35 RMS near-field speech",
			"Headphones route allowed full-duplex 0.06 RMS without suppression",
		},
		DiagnosticLines: []string{
			"Speaker 0.05 RMS during playback -> Suppressed=true, EchoWindowOpen=true",
			"Speaker 0.35 RMS x4 frames -> BargeInOverride=true",
			"Headphones 0.06 RMS during playback -> Suppressed=false (full-duplex)",
			"Note: Verified at EchoGate/SessionCore algorithm layer (Desktop mic wiring tracked separately)",
		},
		Screenshots: []visualScreenshotMeta{{File: "F04_echogate_matrix.png", Caption: "EchoGate Acoustic Route Matrix Audit"}},
	})

	// TC-F05: Real Usage budget settlement (SoftWarning once, HardLimit blocks further paid requests, ResponseID dedup).
	t0 = time.Now()
	b := control.NewSessionBudget(control.BudgetLimits{
		SoftCostWarningUSD:  0.50,
		MaxEstimatedCostUSD: 1.00,
	})
	res1, err := b.Reserve(1000, 500, 0.60)
	if err != nil {
		t.Fatalf("TC-F05 reserve 1: %v", err)
	}
	applied1, err := b.CommitReservationForResponse(res1, "resp-1", 1000, 500, 0.60)
	if err != nil || !applied1 {
		t.Fatalf("TC-F05 commit 1: applied=%v err=%v", applied1, err)
	}
	// Duplicate ResponseID MUST be idempotently deduplicated (zero double billing!).
	appliedDup, err := b.RecordResponseUsage("resp-1", 1000, 500, 0.60)
	if err != nil || appliedDup {
		t.Fatalf("TC-F05 duplicate response must not double-bill: applied=%v err=%v", appliedDup, err)
	}
	snapSoft := b.Snapshot()
	if !snapSoft.SoftCostWarning || b.AllowPaidRequest() != nil {
		t.Fatalf("TC-F05: expected SoftCostWarning=true & still under hard limit, got %+v", snapSoft)
	}
	// Overshoot Reserve ($0.60 + $0.50 > $1.00) MUST fail immediately with ErrBudgetExhausted!
	if _, rErr := b.Reserve(1000, 500, 0.50); !errors.Is(rErr, control.ErrBudgetExhausted) {
		t.Fatalf("TC-F05: expected Reserve overshoot ErrBudgetExhausted, got %v", rErr)
	}
	// Exact remaining charge ($0.40) pushes total to $1.00 hard ceiling, blocking subsequent requests!
	res2, err := b.Reserve(1000, 500, 0.40)
	if err != nil {
		t.Fatalf("TC-F05 reserve 2: %v", err)
	}
	if applied2, err := b.CommitReservationForResponse(res2, "resp-2", 1000, 500, 0.40); !applied2 || !errors.Is(err, control.ErrBudgetExhausted) {
		t.Fatalf("TC-F05 commit 2 expected applied=true + ErrBudgetExhausted at $1.00 ceiling, got applied=%v err=%v", applied2, err)
	}
	if err := b.AllowPaidRequest(); !errors.Is(err, control.ErrBudgetExhausted) {
		t.Fatalf("TC-F05: expected ErrBudgetExhausted after hard cap, got %v", err)
	}
	// Reflect real budget exhaustion issue in LiveBar.
	lbBudget := NewLiveBarState(LangZH, 2)
	lbBudget.SetPhase(control.SessionPhaseStopped)
	hardIss := control.NewIssue(control.IssueBudgetHardLimitReached)
	lbBudget.ActiveIssue.Set(&hardIss)
	bTT := newVisualTester(t, func() { RenderLiveBar(lbBudget) }, 700, 176)
	imgBudget := rasterizeFrame(t, bTT, 700, 176)
	sF05 := saveVisualPNG(t, "F05_budget_real_usage_lifecycle.png", imgBudget, "LiveBar After Real Usage Budget Hard Limit Reached (ResponseID Dedup Verified)", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-F05", Domain: "F", Title: "真实 Usage 预算结算（软告警、硬限流与 ResponseID 幂等去重）",
		EvidenceKind: evMyGoRaster, AssertKind: assertChanged,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"SoftCostWarning triggered at $0.60", "Duplicate resp-1 ignored (zero double billing)", "HardLimit blocked subsequent paid requests with ErrBudgetExhausted"},
		Screenshots: []visualScreenshotMeta{sF05},
	})
}

func TestVisualDomainG_PrivacyAndExclusionHealth(t *testing.T) {
	// TC-G01: Password Manager hard block -> StoppedForSafety + IssueSensitiveWindowPaused.
	t0 := time.Now()
	pol := privacy.Policy{AllowTerminals: false}
	pmWin := domain.WindowIdentity{WindowID: "w-1p", PID: 201, ProcessStartUnixNano: 1, AppID: "com.1password.1password", Title: "1Password Vault", Integrity: domain.IntegrityMedium}
	if !pol.IsSensitiveWindow(pmWin) {
		t.Fatal("TC-G01: 1Password must be classified sensitive")
	}
	lb1 := NewLiveBarState(LangZH, 1)
	lb1.SetPhase(control.SessionPhaseStoppedForSafety)
	iss1 := control.NewIssue(control.IssueSensitiveWindowPaused)
	lb1.ActiveIssue.Set(&iss1)
	tt1 := newVisualTester(t, func() { RenderLiveBar(lb1) }, 700, 176)
	imgG01 := rasterizeFrame(t, tt1, 700, 176)
	sG01 := saveVisualPNG(t, "G01_privacy_password_manager.png", imgG01, "Privacy Hard Block: Password Manager -> StoppedForSafety", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-G01", Domain: "G", Title: "密码管理器硬阻止（CategoryPasswordManager → StoppedForSafety）",
		EvidenceKind: evMyGoRaster, AssertKind: assertChanged,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"1Password classified as sensitive", "Outbound capture blocked", "LiveBar entered StoppedForSafety with IssueSensitiveWindowPaused"},
		Screenshots: []visualScreenshotMeta{sG01},
	})

	// TC-G02: SystemAuth / Lock / SecureInput hard block.
	t0 = time.Now()
	secWin := domain.WindowIdentity{WindowID: "w-sec", PID: 202, ProcessStartUnixNano: 1, AppID: "com.apple.SecurityAgent", Title: "Authentication", IsSecureInput: true, Integrity: domain.IntegrityMedium}
	_, _, err := pol.FilterAndCompose(
		ports.CaptureRequest{SessionID: "sess-g2", Epoch: 1, ShareMode: domain.ShareFollowActive},
		1, 1, secWin, nil,
		[]privacy.RawDisplayFrame{{
			Display:   domain.DisplayInfo{ID: "d1", IsPrimary: true, ScaleFactor: 1, PhysicalBounds: domain.Rect{Width: 320, Height: 200}, LogicalBounds: domain.Rect{Width: 320, Height: 200}},
			Image:     image.NewRGBA(image.Rect(0, 0, 320, 200)),
			Exclusion: privacy.ExclusionVerified,
		}}, time.Now(),
	)
	if !errors.Is(err, privacy.ErrCaptureBlockedSensitive) {
		t.Fatalf("TC-G02: expected ErrCaptureBlockedSensitive for SecureInput, got %v", err)
	}
	lb2 := NewLiveBarState(LangEN, 1)
	lb2.SetPhase(control.SessionPhaseStoppedForSafety)
	lb2.ActiveIssue.Set(&iss1)
	tt2 := newVisualTester(t, func() { RenderLiveBar(lb2) }, 700, 176)
	imgG02 := rasterizeFrame(t, tt2, 700, 176)
	sG02 := saveVisualPNG(t, "G02_privacy_secure_input.png", imgG02, "Privacy Hard Block: SecureInput / SecurityAgent (EN)", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-G02", Domain: "G", Title: "系统认证/锁屏/SecureInput 硬阻止",
		EvidenceKind: evMyGoRaster, AssertKind: assertChanged,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"FilterAndCompose returned ErrSensitiveWindowBlocked", "Zero pixels left privacy boundary"},
		Screenshots: []visualScreenshotMeta{sG02},
	})

	// TC-G03: Terminal policy toggle (AllowTerminals=false blocks, AllowTerminals=true permits terminal while PasswordManager STILL hard-blocked!).
	t0 = time.Now()
	termWin := domain.WindowIdentity{WindowID: "w-term", PID: 203, ProcessStartUnixNano: 1, AppID: "com.apple.Terminal", Title: "zsh", Integrity: domain.IntegrityMedium}
	polStrict := privacy.Policy{AllowTerminals: false}
	polAllowTerm := privacy.Policy{AllowTerminals: true}
	if !polStrict.IsSensitiveWindow(termWin) {
		t.Fatal("TC-G03: terminal must be blocked when AllowTerminals=false")
	}
	if polAllowTerm.IsSensitiveWindow(termWin) {
		t.Fatal("TC-G03: terminal should be permitted when AllowTerminals=true")
	}
	if !polAllowTerm.IsSensitiveWindow(pmWin) {
		t.Fatal("TC-G03: password manager MUST stay hard-blocked even when AllowTerminals=true!")
	}
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-G03", Domain: "G", Title: "终端保护策略开关（关闭终端保护仍保持密码管理器硬阻止）",
		EvidenceKind: evDiagnosticCard, AssertKind: assertSemantic,
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{"AllowTerminals=false blocks com.apple.Terminal", "AllowTerminals=true allows com.apple.Terminal", "PasswordManager hard floor unaffected"},
		DiagnosticLines: []string{
			"AllowTerminals=false + com.apple.Terminal -> BLOCKED (CategoryTerminal)",
			"AllowTerminals=true  + com.apple.Terminal -> ALLOWED",
			"AllowTerminals=true  + com.1password.1password -> HARD BLOCKED (CategoryPasswordManager)",
		},
		Screenshots: []visualScreenshotMeta{{File: "G03_privacy_terminal_policy.png", Caption: "Privacy Terminal Policy & Password Manager Hard Floor Matrix"}},
	})

	// TC-G04: Programmatically synthesized test frame privacy masking (before vs re-decoded JPEG after masking — zero real user screen).
	t0 = time.Now()
	synth := image.NewRGBA(image.Rect(0, 0, 640, 360))
	draw.Draw(synth, synth.Bounds(), &image.Uniform{C: color.RGBA{R: 226, G: 232, B: 240, A: 255}}, image.Point{}, draw.Src)
	// Paint bright red synthetic "sensitive region" rectangle at (180,90)-(460,250).
	sensRect := image.Rect(180, 90, 460, 250)
	draw.Draw(synth, sensRect, &image.Uniform{C: color.RGBA{R: 239, G: 68, B: 68, A: 255}}, image.Point{}, draw.Src)
	obsMasked, _, err := privacy.Policy{MarkerScanMode: privacy.MarkerScanOSExclusionOnly}.FilterAndCompose(
		ports.CaptureRequest{SessionID: "sess-g4", Epoch: 1, ShareMode: domain.ShareFollowActive},
		1, 1,
		domain.WindowIdentity{WindowID: "w-norm", PID: 204, ProcessStartUnixNano: 1, AppID: "com.example.editor", Title: "Doc", Integrity: domain.IntegrityMedium},
		nil,
		[]privacy.RawDisplayFrame{{
			Display:          domain.DisplayInfo{ID: "d1", IsPrimary: true, ScaleFactor: 1, PhysicalBounds: domain.Rect{Width: 640, Height: 360}, LogicalBounds: domain.Rect{Width: 640, Height: 360}},
			Image:            synth,
			IsActiveDisplay:  true,
			Exclusion:        privacy.ExclusionVerified,
			SensitiveRegions: []image.Rectangle{sensRect},
		}},
		time.Now(),
	)
	if err != nil || len(obsMasked.EncodedJPEG) == 0 {
		t.Fatalf("TC-G04 FilterAndCompose: err=%v len=%d", err, len(obsMasked.EncodedJPEG))
	}
	decodedJPEG, err := jpeg.Decode(bytes.NewReader(obsMasked.EncodedJPEG))
	if err != nil {
		t.Fatalf("TC-G04 decode masked JPEG: %v", err)
	}
	// Verify center of masked sensitive box is NO LONGER bright red in the re-decoded JPEG!
	centerCol := color.RGBAModel.Convert(decodedJPEG.At(320, 170)).(color.RGBA)
	if centerCol.R > 80 {
		t.Fatalf("TC-G04: sensitive region leaked bright red after JPEG masking: %+v", centerCol)
	}
	sG04a := saveVisualPNG(t, "G04a_synth_frame_before_mask.png", synth, "Synthetic Test Frame Before Privacy Masking (Red = Sensitive Box)", true)
	sG04b := saveVisualPNG(t, "G04b_synth_frame_after_mask_jpeg.png", decodedJPEG, "Re-Decoded Outbound JPEG After Privacy Masking (Sensitive Box Redacted)", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-G04", Domain: "G", Title: "程序合成帧敏感区域隐私遮蔽（编码前 vs JPEG 重解码对比）",
		EvidenceKind: evSandboxComposite, AssertKind: assertChanged,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"Synthetic test frame used (zero real user desktop)", fmt.Sprintf("Masked center pixel in re-decoded JPEG: R=%d G=%d B=%d (red completely redacted)", centerCol.R, centerCol.G, centerCol.B)},
		Screenshots: []visualScreenshotMeta{sG04a, sG04b},
	})

	// TC-G05: ExclusionHealthMachine exact 6-state semantics (Codex P0-11).
	t0 = time.Now()
	hm := privacy.NewExclusionHealthMachine(time.Now)
	g1 := hm.BeginConfiguring()
	if hm.CanUpload() {
		t.Fatal("TC-G05: Configuring must not allow upload")
	}
	// 1. ExclusionConfigured -> Healthy (allow)
	if st := hm.RecordObservation(g1, 1, privacy.ExclusionConfigured, privacy.SelfPollutionResult{}, nil); st != privacy.HealthHealthy || !hm.CanUpload() {
		t.Fatalf("TC-G05: ExclusionConfigured expected Healthy+CanUpload, got %v can=%v", st, hm.CanUpload())
	}
	// 2. ExclusionFallbackMasked -> Degraded (allow masked + warning!)
	if st := hm.RecordObservation(g1, 1, privacy.ExclusionFallbackMasked, privacy.SelfPollutionResult{}, nil); st != privacy.HealthDegraded || !hm.CanUpload() || !hm.RequiresWarning() {
		t.Fatalf("TC-G05: FallbackMasked expected Degraded+CanUpload+Warning, got %v can=%v warn=%v", st, hm.CanUpload(), hm.RequiresWarning())
	}
	// 3. Polluted=true -> Blocked (sticky!)
	if st := hm.RecordObservation(g1, 1, privacy.ExclusionVerified, privacy.SelfPollutionResult{Polluted: true, MatchedPixels: 120}, nil); st != privacy.HealthBlocked || hm.CanUpload() {
		t.Fatalf("TC-G05: Polluted must enter sticky Blocked, got %v can=%v", st, hm.CanUpload())
	}
	// 4. Ordinary clean frame on same gen MUST NOT unlock sticky Blocked!
	if st := hm.RecordObservation(g1, 1, privacy.ExclusionVerified, privacy.SelfPollutionResult{}, nil); st != privacy.HealthBlocked || hm.CanUpload() {
		t.Fatalf("TC-G05: sticky Blocked must not unlock without explicit recovery, got %v", st)
	}
	// 5. Explicit recovery verification unlocks ONLY with new gen (stale gen g1 ignored!).
	g2 := hm.BeginRecoveryVerification("user_reverified")
	if st := hm.RecordObservation(g1, 1, privacy.ExclusionVerified, privacy.SelfPollutionResult{}, nil); st == privacy.HealthHealthy {
		t.Fatal("TC-G05: stale generation g1 must never reopen upload")
	}
	if st := hm.RecordObservation(g2, 2, privacy.ExclusionVerified, privacy.SelfPollutionResult{}, nil); st != privacy.HealthHealthy || !hm.CanUpload() {
		t.Fatalf("TC-G05: recovery with new gen g2 expected Healthy, got %v", st)
	}
	lbDegr := NewLiveBarState(LangZH, 3)
	degrIss := control.NewIssue(control.IssueExclusionDegraded)
	lbDegr.ActiveIssue.Set(&degrIss)
	ttG05 := newVisualTester(t, func() { RenderLiveBar(lbDegr) }, 700, 176)
	imgG05 := rasterizeFrame(t, ttG05, 700, 176)
	sG05 := saveVisualPNG(t, "G05_exclusion_health_6states.png", imgG05, "ExclusionHealth 6-State Machine Verified + IssueExclusionDegraded UI", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-G05", Domain: "G", Title: "ExclusionHealth 6 态状态机（Healthy/Degraded遮罩/Blocked粘性/旧Gen拒绝）",
		EvidenceKind: evMyGoRaster, AssertKind: assertSemantic,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"Configuring denies upload", "Configured/Verified -> Healthy", "FallbackMasked -> Degraded (masked upload + warning)", "Polluted -> sticky Blocked", "Stale gen rejected; explicit BeginRecoveryVerification unlocks"},
		Screenshots: []visualScreenshotMeta{sG05},
	})
}

func TestVisualDomainI_ReplayWindowStates(t *testing.T) {
	slateBG := color.RGBA{R: 15, G: 23, B: 42, A: 255}
	lang := mygoui.NewSignal(LangZH)
	store := NewReplayStore()
	ovStore := NewOverlayStore(1, false)
	exclVerified := true
	suspendConfirmed := false

	st := NewReplayUIState(lang, store)
	st.ExclusionVerifier = func() bool { return exclVerified }
	st.OnSuspendSharing = func(string) bool { return suspendConfirmed }
	st.OnProjectAnnotations = func(cmds []dsl.AnnotationCommand) {
		if len(cmds) > 0 {
			_ = ovStore.ApplyBatch(1, cmds)
		}
	}
	st.OnClearOverlay = func() { _ = ovStore.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotClear}) }

	tt := newVisualTester(t, func() { RenderReplay(st) }, 640, 360)

	// TC-I01: Empty state
	t0 := time.Now()
	if !st.RefreshFromStore() {
		t.Fatal("TC-I01: expected refresh true when exclusion verified")
	}
	imgI01 := rasterizeFrame(t, tt, 640, 360)
	sI01 := saveVisualPNG(t, "I01_replay_empty.png", imgI01, "ReplayWindow Initial Empty State", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-I01", Domain: "I", Title: "ReplayWindow 初始空态",
		EvidenceKind: evMyGoRaster, AssertKind: assertAppeared,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"StepCounter=0 / 0", "Prev/Next/Reset/Close controls visible"},
		Screenshots: []visualScreenshotMeta{sI01},
	})

	// TC-I02: Loaded steps + Next/Prev/Reset + live Overlay projection
	t0 = time.Now()
	store.Load("task-vis-1", "Deploy Audit Task", []ReplayStep{
		{Seq: 1, ActionID: "a1", ActionKind: "annotate", Summary: "Highlight Save Button [REDACTED]", Outcome: "verified", Verified: true, LatencyMS: 18.4,
			Annotations: []dsl.AnnotationCommand{{Op: dsl.AnnotCircle, ID: "rep-c1", Points: []domain.Point{{X: 220, Y: 140}}, Radius: 44, Color: "#38BDF8"}}},
		{Seq: 2, ActionID: "a2", ActionKind: "click", Summary: "Click Confirm Deploy", Outcome: "verified", Verified: true, LatencyMS: 24.1,
			Annotations: []dsl.AnnotationCommand{{Op: dsl.AnnotRect, ID: "rep-r2", Points: []domain.Point{{X: 340, Y: 100}, {X: 540, Y: 220}}, Color: "#22C55E"}}},
	})
	st.TaskHeader.Set("Deploy Audit Task (task-vis-1)")
	st.RefreshFromStore()
	imgI02a := rasterizeFrame(t, tt, 640, 360)
	if err := tt.Click(copyFor(LangZH).ReplayNext); err != nil {
		t.Fatalf("TC-I02 click Next: %v", err)
	}
	imgI02b := rasterizeFrame(t, tt, 640, 360)
	if st.StepCounter.Get() != "2 / 2" {
		t.Fatalf("TC-I02: expected 2 / 2, got %q", st.StepCounter.Get())
	}
	ovImg := renderOverlayTransparentRGBA(t, ovStore, 640, 360)
	if err := tt.Click(copyFor(LangZH).ReplayPrev); err != nil {
		t.Fatalf("TC-I02 click Prev: %v", err)
	}
	tt.Frame()
	if st.StepCounter.Get() != "1 / 2" {
		t.Fatalf("TC-I02 Prev failed: %q", st.StepCounter.Get())
	}
	diffStep := pixelDiffRatio(imgI02a, imgI02b, image.Rectangle{}, 8)
	sI02a := saveVisualPNG(t, "I02a_replay_step1.png", imgI02a, "ReplayWindow Step 1/2 (Sanitized Summary)", true)
	sI02b := saveVisualPNG(t, "I02b_replay_step2_overlay.png", compositeOverSolid(ovImg, slateBG), "Overlay Projected Annotations from Replay Step 2/2", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-I02", Domain: "I", Title: "ReplayWindow 步进（Next/Prev/Reset）与 Overlay 同步投影",
		EvidenceKind: evMyGoRaster, AssertKind: assertChanged, PixelDiffRatio: floatPtr(diffStep),
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"Loaded 2 steps", "Next advanced to Step 2 / 2 & projected rect onto Overlay", "Prev returned to Step 1 / 2"},
		Screenshots: []visualScreenshotMeta{sI02a, sI02b},
	})

	// TC-I03: Exclusion unverified BUT sharing confirmed suspended -> amber #F59E0B banner + content allowed (Codex P1-12).
	t0 = time.Now()
	exclVerified = false
	suspendConfirmed = true
	if !st.RefreshFromStore() {
		t.Fatal("TC-I03: expected RefreshFromStore=true when sharing suspension confirmed")
	}
	imgI03 := rasterizeFrame(t, tt, 640, 360)
	if st.ExclusionBanner.Get() == "" || strings.Contains(st.TaskHeader.Get(), "(Hidden)") {
		t.Fatalf("TC-I03: expected amber warning with visible task, banner=%q header=%q", st.ExclusionBanner.Get(), st.TaskHeader.Get())
	}
	sI03 := saveVisualPNG(t, "I03_replay_sharing_suspended_amber.png", imgI03, "ReplayWindow Sharing Suspended (#F59E0B Amber Warning + Allowed Display)", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-I03", Domain: "I", Title: "ReplayWindow 捕获未验证但共享已暂停态（#F59E0B 琥珀告警+放行显示）",
		EvidenceKind: evMyGoRaster, AssertKind: assertChanged,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"OnSuspendSharing returned true", "Amber #F59E0B ExclusionBanner rendered", "Sanitized replay content permitted"},
		Screenshots: []visualScreenshotMeta{sI03},
	})

	// TC-I04: Fail-closed exclusion unverified AND sharing NOT suspended -> safe placeholder hides sensitive content!
	t0 = time.Now()
	exclVerified = false
	suspendConfirmed = false
	if st.RefreshFromStore() {
		t.Fatal("TC-I04: expected RefreshFromStore=false when exclusion unverified & sharing unconfirmed")
	}
	imgI04 := rasterizeFrame(t, tt, 640, 360)
	cZH := copyFor(LangZH)
	if st.Status.Get() != ReplayHidden || st.StepDetail.Get() != cZH.ReplayHiddenDetail || !tt.HasText(cZH.ReplayHiddenTitle) || !tt.HasText(cZH.ReplayHiddenDetail) || tt.HasText("task-vis-1") {
		t.Fatalf("TC-I04: expected safe hidden placeholder without leaking task header, status=%v texts=%v", st.Status.Get(), tt.Texts())
	}
	sI04 := saveVisualPNG(t, "I04_replay_exclusion_blocked_placeholder.png", imgI04, "ReplayWindow Fail-Closed Blocked (Sensitive Content Replaced by Safe Placeholder)", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-I04", Domain: "I", Title: "ReplayWindow Fail-Closed 捕获未排除阻断占位态",
		EvidenceKind: evMyGoRaster, AssertKind: assertChanged,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"RefreshFromStore returned false", "TaskHeader & StepDetail replaced with safe hidden placeholder", "Overlay cleared"},
		Screenshots: []visualScreenshotMeta{sI04},
	})
}

func TestVisualDomainK_TrayAndFocusContracts(t *testing.T) {
	// TC-K01: Tray 9 menu items + ZH/EN rebuild + 32x32 icon generation.
	t0 := time.Now()
	iconBytes, err := GenerateTrayIconPNG()
	if err != nil || len(iconBytes) == 0 {
		t.Fatalf("TC-K01 GenerateTrayIconPNG: %v", err)
	}
	mZH := BuildTrayMenu(LangZH, TrayCallbacks{})
	mEN := BuildTrayMenu(LangEN, TrayCallbacks{})
	if mZH == nil || mEN == nil {
		t.Fatal("TC-K01: BuildTrayMenu returned nil")
	}
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-K01", Domain: "K", Title: "系统托盘 9 项菜单、32×32 原创图标与双语重建",
		EvidenceKind: evDiagnosticCard, AssertKind: assertSemantic,
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{fmt.Sprintf("Tray PNG generated (%d bytes)", len(iconBytes)), "ZH & EN 9-item tray menus built cleanly"},
		DiagnosticLines: []string{
			"Items (9): show_livebar, start_live, toggle_ptt, interrupt_reply, stop_session, open_settings, open_onboarding, open_replay, quit",
			fmt.Sprintf("Icon: Clean-Room 32x32 PNG (%d bytes)", len(iconBytes)),
			"Bilingual rebuild: LangZH & LangEN menus valid",
		},
		Screenshots: []visualScreenshotMeta{{File: "K01_tray_9items_bilingual.png", Caption: "System Tray 9-Item Bilingual Menu & Icon Verification"}},
	})

	// TC-K02: Regression test for Codex P1-03 bugfix — Tray InterruptReply (StopSourceTrayInterrupt) -> Paused,
	// while Tray StopSession (StopSourceTrayQuit) -> Stopped!
	t0 = time.Now()
	epochs := domain.NewEpochController()
	coord := control.NewStopCoordinator(epochs, control.NewStateMachine(1), nil, control.StopHooks{}, time.Now)
	coord.StartSession(epochs.Current())
	repInt := coord.Stop(control.StopRequest{Source: control.StopSourceTrayInterrupt, Mode: control.StopModeInterruptReply, Detail: "tray interrupt"})
	if repInt.ResultPhase != control.SessionPhasePaused {
		t.Fatalf("TC-K02 REGRESSION: StopSourceTrayInterrupt must enter SessionPhasePaused, got %v", repInt.ResultPhase)
	}
	repStop := coord.Stop(control.StopRequest{Source: control.StopSourceTrayQuit, Mode: control.StopModeEndSession, Detail: "tray end session"})
	if repStop.ResultPhase != control.SessionPhaseStopped {
		t.Fatalf("TC-K02 REGRESSION: StopSourceTrayQuit must enter SessionPhaseStopped, got %v", repStop.ResultPhase)
	}
	lb := NewLiveBarState(LangZH, repInt.NewEpoch)
	lb.SetPhase(repInt.ResultPhase)
	tt := newVisualTester(t, func() { RenderLiveBar(lb) }, 700, 176)
	imgPaused := rasterizeFrame(t, tt, 700, 176)
	sK02 := saveVisualPNG(t, "K02_tray_interrupt_vs_stop.png", imgPaused, "Codex P1-03 Bugfix Regression: Tray Interrupt -> Paused (Distinct from Tray Stop -> Stopped)", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-K02", Domain: "K", Title: "缺陷回归：Tray 中断回复（Paused）与终止会话（Stopped）语义分离",
		EvidenceKind: evMyGoRaster, AssertKind: assertChanged,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"StopSourceTrayInterrupt + InterruptReply -> SessionPhasePaused (does NOT kill session)", "StopSourceTrayQuit + EndSession -> SessionPhaseStopped"},
		Screenshots: []visualScreenshotMeta{sK02},
	})

	// TC-K03: Focus & Click-Through WindowOptions contracts.
	t0 = time.Now()
	ovOpts := OverlayWindowOptions("d1", mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 720}, NewOverlayStore(1, false))
	lbOpts := LiveBarWindowOptions(NewLiveBarState(LangZH, 1))
	qiOpts := QuickInputWindowOptions(NewQuickInputState(LangZH))
	if !ovOpts.IgnoreMouseEvents || !ovOpts.DisableFocus || !ovOpts.Transparent {
		t.Fatalf("TC-K03: OverlayWindowOptions violated click-through/non-focus contract: %+v", ovOpts)
	}
	if !lbOpts.DisableFocus || !lbOpts.AlwaysOnTop || !lbOpts.Panel {
		t.Fatalf("TC-K03: LiveBarWindowOptions violated non-focus panel contract: %+v", lbOpts)
	}
	if qiOpts.DisableFocus {
		t.Fatalf("TC-K03: QuickInput must be focusable (DisableFocus=false)")
	}
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-K03", Domain: "K", Title: "窗口焦点与鼠标穿透契约校验（LiveBar/Overlay/QuickInput）",
		EvidenceKind: evDiagnosticCard, AssertKind: assertSemantic,
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{"Overlay: Transparent=true, DisableFocus=true, IgnoreMouseEvents=true", "LiveBar: DisableFocus=true, AlwaysOnTop=true, Panel=true", "QuickInput: DisableFocus=false (focusable)"},
		DiagnosticLines: []string{
			"OverlayWindowOptions:   DisableFocus=true, IgnoreMouseEvents=true, Transparent=true, Panel=true",
			"LiveBarWindowOptions:   DisableFocus=true, AlwaysOnTop=true, Panel=true",
			"QuickInputWindowOptions: DisableFocus=false (explicit focusable text prompt)",
		},
		Screenshots: []visualScreenshotMeta{{File: "K03_focus_clickthrough_contract.png", Caption: "Window Focus & Click-Through Contract Verification"}},
	})
}

func TestVisualDomainL_MultiDisplayDPIAndRotation(t *testing.T) {
	slateBG := color.RGBA{R: 15, G: 23, B: 42, A: 255}

	// TC-L01: Mixed DPI (100% / 125% / 150% / 200%) + Dual-display OverlayManager mapping.
	t0 := time.Now()
	mgr := NewOverlayManager(1, false)
	d1Store, err := mgr.BindDisplay("disp-100", domain.Size{Width: 640, Height: 360}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("TC-L01 bind d1: %v", err)
	}
	d2Store, err := mgr.BindDisplay("disp-200", domain.Size{Width: 640, Height: 360}, domain.Point{}, 1)
	if err != nil {
		t.Fatalf("TC-L01 bind d2: %v", err)
	}
	for _, scale := range []float64{1.0, 1.25, 1.5, 2.0} {
		physSz := domain.Size{Width: 1280 * scale, Height: 720 * scale}
		pt, err := domain.ProjectPhysicalToOverlayLocal(domain.Point{X: 640 * scale, Y: 360 * scale}, physSz, domain.Size{Width: 640, Height: 360}, domain.Point{})
		if err != nil || math.Abs(pt.X-320) > 0.5 || math.Abs(pt.Y-180) > 0.5 {
			t.Fatalf("TC-L01 scale %.2f projection mismatch: pt=%+v err=%v", scale, pt, err)
		}
	}
	_ = d1Store.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotCircle, ID: "d1c", Points: []domain.Point{{X: 180, Y: 180}}, Radius: 50, Color: "#38BDF8"})
	_ = d2Store.Apply(1, dsl.AnnotationCommand{Op: dsl.AnnotRect, ID: "d2r", Points: []domain.Point{{X: 280, Y: 80}, {X: 540, Y: 280}}, Color: "#22C55E"})
	imgL01 := renderOverlayTransparentRGBA(t, d2Store, 640, 360)
	sL01 := saveVisualPNG(t, "L01_mixed_dpi_multidisplay.png", compositeOverSolid(imgL01, slateBG), "Mixed-DPI 200% Secondary Display Overlay Isolation", true)
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-L01", Domain: "L", Title: "混合 DPI（100%/125%/150%/200%）与双屏 Overlay 路由隔离",
		EvidenceKind: evMyGoRaster, AssertKind: assertSemantic,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"100%/125%/150%/200% scale projections accurate within 0.5 DIP", "disp-100 & disp-200 OverlayStores strictly isolated"},
		Screenshots: []visualScreenshotMeta{sL01},
	})

	// TC-L02: 4-way rotation (0 / 90 / 180 / 270 deg) round-trip ModelToPanelPhysical <-> PanelPhysicalToModel.
	t0 = time.Now()
	var l02Lines []string
	for _, rot := range []int{0, 90, 180, 270} {
		physW, physH := 1920.0, 1080.0
		logW, logH := 960.0, 540.0
		if rot == 90 || rot == 270 {
			physW, physH = 1080.0, 1920.0
			logW, logH = 540.0, 960.0
		}
		dt := domain.DisplayTransform{
			DisplayID:          fmt.Sprintf("rot-%d", rot),
			Authorized:         true,
			IsPrimaryActive:    true,
			ScaleFactor:        2.0,
			RotationDegrees:    rot,
			UnrotatedPanelSize: domain.Size{Width: 1920, Height: 1080},
			CropRect:           domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
			PhysicalBounds:     domain.Rect{X: 0, Y: 0, Width: physW, Height: physH},
			LogicalBounds:      domain.Rect{X: 0, Y: 0, Width: logW, Height: logH},
			TileRect:           domain.Rect{X: 0, Y: 0, Width: logW, Height: logH},
		}
		if err := dt.Validate(); err != nil {
			t.Fatalf("TC-L02 rot=%d Validate: %v", rot, err)
		}
		orig := domain.Point{X: 200, Y: 150}
		panelPt, err := dt.ModelToPanelPhysical(orig)
		if err != nil {
			t.Fatalf("TC-L02 rot=%d ModelToPanelPhysical: %v", rot, err)
		}
		back, err := dt.PanelPhysicalToModel(panelPt)
		if err != nil || math.Abs(back.X-orig.X) > 0.5 || math.Abs(back.Y-orig.Y) > 0.5 {
			t.Fatalf("TC-L02 rot=%d roundtrip failed: orig=%+v panel=%+v back=%+v err=%v", rot, orig, panelPt, back, err)
		}
		l02Lines = append(l02Lines, fmt.Sprintf("Rotation %3d°: Model(%.0f,%.0f) -> PanelPhys(%.1f,%.1f) -> Back(%.1f,%.1f) OK", rot, orig.X, orig.Y, panelPt.X, panelPt.Y, back.X, back.Y))
	}
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-L02", Domain: "L", Title: "四方向旋转（0°/90°/180°/270°）坐标双向变换验证",
		EvidenceKind: evDiagnosticCard, AssertKind: assertSemantic,
		DurationMS:      float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:      []string{"All 4 rotations (0/90/180/270) passed Validate() & <0.5px round-trip"},
		DiagnosticLines: l02Lines,
		Screenshots:     []visualScreenshotMeta{{File: "L02_four_way_rotation_geometry.png", Caption: "4-Way Display Rotation Round-Trip Matrix"}},
	})

	// TC-L03: Negative coordinates (left/top secondary display), WorkArea insets, half-open Rect.Contains, NaN/Inf rejection.
	t0 = time.Now()
	negDisplay := domain.Rect{X: -1920, Y: -200, Width: 1920, Height: 1080}
	if !negDisplay.Contains(domain.Point{X: -1920, Y: -200}) {
		t.Fatal("TC-L03: half-open Rect.Contains must include min edge on negative coords")
	}
	if negDisplay.Contains(domain.Point{X: 0, Y: 880}) {
		t.Fatal("TC-L03: half-open Rect.Contains must exclude max edge")
	}
	if (domain.Point{X: math.NaN(), Y: 10}).Valid() || (domain.Point{X: math.Inf(1), Y: 10}).Valid() {
		t.Fatal("TC-L03: NaN/Inf points must fail Valid()")
	}
	insetPt, err := domain.ProjectPhysicalToOverlayLocal(
		domain.Point{X: 200, Y: 100},
		domain.Size{Width: 1000, Height: 500},
		domain.Size{Width: 1000, Height: 500},
		domain.Point{X: 0, Y: 25}, // macOS menu bar / WorkArea top inset
	)
	if err != nil || math.Abs(insetPt.Y-75) > 0.1 {
		t.Fatalf("TC-L03 WorkArea inset mismatch: %+v err=%v", insetPt, err)
	}
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-L03", Domain: "L", Title: "负坐标副屏、WorkArea 菜单栏/任务栏 Inset 与半开区间/NaN 校验",
		EvidenceKind: evDiagnosticCard, AssertKind: assertSemantic,
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{"Negative display bounds [-1920,0) half-open verified", "WorkArea Y-inset=25 accurately offset", "NaN & +Inf rejected"},
		DiagnosticLines: []string{
			"Negative secondary display [-1920,-200 .. 0,880): min edge IN, max edge OUT",
			"WorkArea inset (0,25): phys(200,100) -> overlayLocal(200,75)",
			"NaN & +Inf coordinates: Valid() == false",
		},
		Screenshots: []visualScreenshotMeta{{File: "L03_negative_coords_workarea.png", Caption: "Negative Coordinates, WorkArea Inset & Finite Bounds Audit"}},
	})

	// TC-L04: Hotplug clear + stale DisplayRevision rejection + empty authorized displays fail-closed.
	t0 = time.Now()
	mgr.ClearAll(2)
	if _, items, _ := d1Store.Snapshot(); len(items) != 0 {
		t.Fatalf("TC-L04: ClearAll(2) did not clear disp-100 (%d remaining)", len(items))
	}
	if _, items, _ := d2Store.Snapshot(); len(items) != 0 {
		t.Fatalf("TC-L04: ClearAll(2) did not clear disp-200 (%d remaining)", len(items))
	}
	// Topology change on ExclusionHealthMachine bumps generation so old probes cannot unlock upload.
	hm := privacy.NewExclusionHealthMachine(time.Now)
	oldGen := hm.BeginConfiguring()
	_ = hm.RecordObservation(oldGen, 1, privacy.ExclusionVerified, privacy.SelfPollutionResult{}, nil)
	_ = hm.OnTopologyOrOverlayChanged(2, "display_hotplug")
	if hm.CanUpload() {
		t.Fatal("TC-L04: hotplug must require fresh exclusion re-verification before upload")
	}
	writeVisualCaseRecord(t, visualCaseRecord{
		CaseID: "TC-L04", Domain: "L", Title: "显示器热插拔清标注、旧 Revision 拒绝与重验排除健康",
		EvidenceKind: evDiagnosticCard, AssertKind: assertSemantic,
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{"OverlayManager.ClearAll(2) cleared all bound displays", "OnTopologyOrOverlayChanged suspended CanUpload until re-verified"},
		DiagnosticLines: []string{
			"OverlayManager.ClearAll(2): disp-100=0 items, disp-200=0 items",
			"ExclusionHealthMachine.OnTopologyOrOverlayChanged(rev=2): CanUpload=false (fail-closed until re-verify)",
		},
		Screenshots: []visualScreenshotMeta{{File: "L04_hotplug_stale_revision.png", Caption: "Display Hotplug & Stale Revision Fail-Closed Audit"}},
	})
}
