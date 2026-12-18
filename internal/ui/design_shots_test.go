package ui

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

// TestExportDesignReviewShots renders every primary surface (light + dark, ZH + EN) into
// $DIVE_DESIGN_SHOTS for the design self-critique loop. Skipped unless the env var is set.
func TestExportDesignReviewShots(t *testing.T) {
	out := os.Getenv("DIVE_DESIGN_SHOTS")
	if out == "" {
		t.Skip("set DIVE_DESIGN_SHOTS=<dir> to export design review shots")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DIVE_VISUAL_CAPTURE", "1")

	for _, lang := range []Language{LangZH, LangEN} {
		for _, mode := range []ThemeMode{ThemeLight, ThemeDark} {
			prefix := string(lang) + "-" + string(mode) + "-"
			save := func(name string, tt *mygoui.Tester, w, h int) {
				exportShowcasePNG(t, filepath.Join(out, prefix+name+".png"), rasterizeFrame(t, tt, w, h))
			}
			langSig := mygoui.NewSignal(lang)

			// Control Center.
			cfg := config.DefaultConfig()
			cfg.Provider.Active = config.ProviderQwen
			cfg.UI.Theme = string(mode)
			displays := []DisplayChoice{
				{ID: "disp-primary", Label: "Built-in Retina (2560x1600)", Primary: true},
				{ID: "disp-ext", Label: "External 4K (3840x2160)", Primary: false},
			}
			st := NewSettingsState(langSig, cfg, true, displays)
			st.Theme.Set(mode)
			st.ScreenPermStatus.Set("granted")
			st.MicPermStatus.Set("denied")
			sc := config.ShareConfig{DefaultShareMode: domain.SharePinnedDisplay, AuthorizedDisplayIDs: []string{"disp-primary"}}
			st.ShareConfig.Set(&sc)
			tt := newVisualTester(t, func() { RenderSettings(st) }, 920, 640)
			tabs := []struct {
				tab  SettingsTab
				name string
			}{
				{TabGeneral, "cc-general"}, {TabModels, "cc-models"}, {TabScreenPerms, "cc-screen"},
				{TabVoice, "cc-voice"}, {TabPrivacyBudget, "cc-privacy"}, {TabPracticeReplay, "cc-practice"}, {TabAbout, "cc-about"},
			}
			for _, tb := range tabs {
				st.ActiveTab.Set(tb.tab)
				if tb.tab == TabModels {
					for _, sub := range []struct {
						sub  ModelsSubTab
						name string
					}{{ModelsSubRealtime, "primary"}, {ModelsSubDecision, "routing-collapsed"}, {ModelsSubKeys, "keys"}} {
						st.ModelsSub.Set(sub.sub)
						save(tb.name+"-"+sub.name, tt, 920, 640)
					}
					// Also capture Role Routing with Planner + Cloud Fast Decision expanded for visual inspection.
					st.ModelsSub.Set(ModelsSubDecision)
					st.PlannerEnabled.Set(true)
					st.setCloudDecisionEnabled(true)
					save(tb.name+"-routing-expanded", tt, 920, 640)
					st.PlannerEnabled.Set(false)
					st.setCloudDecisionEnabled(false)
					st.ModelsSub.Set(ModelsSubRealtime)
					st.Provider.Set(string(config.ProviderMock))
					save(tb.name+"-offline", tt, 920, 640)
					st.Provider.Set(string(config.ProviderQwen))
					continue
				}
				save(tb.name, tt, 920, 640)
			}

			// Onboarding: all five steps.
			onb := NewOnboardingUIState(langSig, control.DefaultOnboardingState(), control.PermissionSnapshot{ScreenRecording: "denied", Microphone: "granted"})
			onb.Theme.Set(mode)
			ttOnb := newVisualTester(t, func() { RenderOnboarding(onb) }, 680, 600)
			for _, step := range []struct {
				step control.OnboardingStep
				name string
			}{
				{control.OnboardingStepWelcome, "onb-1-welcome"}, {control.OnboardingStepPermissions, "onb-2-permissions"},
				{control.OnboardingStepProviderSetup, "onb-3-provider"}, {control.OnboardingStepPractice, "onb-4-practice"},
				{control.OnboardingStepComplete, "onb-5-complete"},
			} {
				onb.Step.Set(step.step)
				save(step.name, ttOnb, 680, 600)
			}

			// LiveBar idle / listening / menu.
			lb := NewLiveBarStateWithLang(langSig, 1)
			lb.Theme.Set(mode)
			lb.OnQuit = func() {} // production wires Quit, which adds a menu row and height
			ttLB := newVisualTester(t, func() { RenderLiveBar(lb) }, float32(liveBarWindowWidth), float32(lb.DesiredHeight()))
			saveLB := func(name string) {
				// Mirror production: the LiveBar window always tracks DesiredHeight().
				h := lb.DesiredHeight()
				ttLB.Resize(float32(liveBarWindowWidth), float32(h))
				save(name, ttLB, liveBarWindowWidth, h)
			}
			saveLB("livebar-idle")
			lb.Listening.Set(true)
			lb.SetTranscript("Click the blue Export button in the top-right corner.")
			saveLB("livebar-listening")
			lb.Listening.Set(false)
			lb.SetTranscript("")
			lb.MenuOpen.Set(true)
			saveLB("livebar-menu")
			lb.MenuOpen.Set(false)

			// QuickInput.
			qi := NewQuickInputState(lang)
			qi.Theme.Set(mode)
			qiOpts := QuickInputWindowOptions(qi)
			ttQI := newVisualTester(t, func() { RenderQuickInput(qi) }, float32(qiOpts.Width), float32(qiOpts.Height))
			save("quickinput", ttQI, qiOpts.Width, qiOpts.Height)
			qi.ErrorText.Set(copyFor(lang).SettingsKeyNotSet)
			save("quickinput-error", ttQI, qiOpts.Width, qiOpts.Height)

			// Replay empty.
			rep := NewReplayUIState(langSig, NewReplayStore())
			rep.Theme.Set(mode)
			ttRep := newVisualTester(t, func() { RenderReplay(rep) }, 640, 360)
			save("replay-empty", ttRep, 640, 360)

			// Sandbox preview.
			sb := NewSandboxPreviewState(langSig, NewOverlayManager(1, false))
			sb.Theme.Set(mode)
			sb.SandboxID.Set(tutor.SandboxFlyerAnnotateID)
			ttSB := newVisualTester(t, func() { RenderSandboxPreview(sb) }, 860, 580)
			save("sandbox-flyer", ttSB, 860, 580)
		}
	}
}

// TestControlCenterCompactMinimumWidth guards the redesigned Models page at the enforced 880×600
// minimum window size: the last sub-navigation segment and the selected provider checkmark must be
// fully inside the window (Codex v0.4.2 P2).
func TestControlCenterCompactMinimumWidth(t *testing.T) {
	for _, lang := range []Language{LangZH, LangEN} {
		cfg := config.DefaultConfig()
		cfg.Provider.Active = config.ProviderQwen
		st := NewSettingsState(mygoui.NewSignal(lang), cfg, true, nil)
		st.ActiveTab.Set(TabModels)
		st.ModelsSub.Set(ModelsSubRealtime)
		// A very long custom model ID on the SELECTED card must ellipsize, keeping its checkmark inside.
		st.QwenModel.Set("qwen3.8-omni-flash-realtime-2026-12-preview-extended-context-build")
		const w, h = 880, 600
		tt := mygoui.NewTester(func() { RenderSettings(st) }, w, h)
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		qwenCard, ok := tt.Find(copyFor(lang).ProviderQwenName)
		check, okC := tt.Find("selected-check")
		if !ok || !okC {
			tt.Close()
			t.Fatalf("lang=%s: selected card or its checkmark not found", lang)
		}
		if check.X < qwenCard.X || check.X+check.W > qwenCard.X+qwenCard.W || check.X+check.W > w {
			tt.Close()
			t.Fatalf("lang=%s: selected checkmark %+v must stay inside its card %+v and the window", lang, check, qwenCard)
		}
		// Decorative checkmark must stay hidden from assistive technology; parent card carries selection state.
		for _, acc := range tt.AccessAll() {
			if acc.Name == "selected-check" {
				tt.Close()
				t.Fatalf("lang=%s: decorative selected-check leaked into accessibility tree: %+v", lang, acc)
			}
		}
		if info, ok := tt.AccessNamed(copyFor(lang).ProviderQwenName); !ok || !info.Selected {
			tt.Close()
			t.Fatalf("lang=%s: selected provider card must expose AccessSelected=true, got ok=%v info=%+v", lang, ok, info)
		}
		for _, label := range []string{modelsV042Label(lang, "tab_keys"), copyFor(lang).ProviderGeminiName} {
			r, ok := tt.Find(label)
			if !ok {
				tt.Close()
				t.Fatalf("lang=%s: %q not found", lang, label)
			}
			if r.X < 0 || r.X+r.W > w || r.W <= 0 {
				tt.Close()
				t.Fatalf("lang=%s: %q overflows the %dpx minimum width: %+v", lang, label, w, r)
			}
		}
		tt.Close()
	}
}

// TestSettingsPageEntranceNotReplayedOnEdits verifies the fade-and-rise runs on tab changes only:
// editing a setting inside the tab must not restart the entrance (Codex v0.4.2 P2).
func TestSettingsPageEntranceNotReplayedOnEdits(t *testing.T) {
	mygoui.TakeTurn(t)
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderQwen
	st := NewSettingsState(mygoui.NewSignal(LangEN), cfg, true, nil)
	st.ActiveTab.Set(TabModels)
	tt := mygoui.NewTester(func() { RenderSettings(st) }, 920, 640)
	defer tt.Close()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	settled := tt.Image()
	// Change an in-tab setting and capture the very next frame (no settle time).
	st.ModelsSub.Set(ModelsSubRealtime)
	st.Provider.Set(string(config.ProviderGemini))
	st.Provider.Set(string(config.ProviderQwen))
	tt.Frame()
	next := tt.Image()
	title := image.Rect(250, 20, 600, 70) // page title region: identical unless the entrance replayed
	if d := pixelDiffRatio(settled, next, title, 8); d > 0.01 {
		t.Fatalf("page entrance replayed on an in-tab edit: title region diff=%.3f", d)
	}
}

// TestReplayLanguageSwitchKeepsStatusAndLocalizes (Codex v0.4.2 re-review P2): switching language keeps
// the empty / hidden status and step-navigation visibility, and re-localizes placeholder copy.
func TestReplayLanguageSwitchKeepsStatusAndLocalizes(t *testing.T) {
	mygoui.TakeTurn(t)
	lang := mygoui.NewSignal(LangEN)
	rep := NewReplayUIState(lang, NewReplayStore())
	rep.ExclusionVerifier = func() bool { return true }
	rep.RefreshFromStore()
	tt := mygoui.NewTester(func() { RenderReplay(rep) }, 640, 360)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText(copyFor(LangEN).ReplayNoSteps) || tt.HasText(copyFor(LangEN).ReplayNext) {
		t.Fatal("empty English replay must show the empty state without step navigation")
	}
	lang.Set(LangZH)
	tt.Frame()
	if !tt.HasText(copyFor(LangZH).ReplayNoSteps) || tt.HasText(copyFor(LangZH).ReplayNext) {
		t.Fatal("after switching to Chinese the empty state must re-localize and still hide navigation")
	}

	// Hidden (capture exclusion unverified) must stay hidden, preserve underlying TaskHeader, and re-localize.
	const realHeader = "Deploy Audit Task"
	rep.TaskHeader.Set(realHeader)
	rep.ExclusionVerifier = func() bool { return false }
	rep.OnSuspendSharing = func(string) bool { return false }
	rep.RefreshFromStore()
	tt.Frame()
	lang.Set(LangEN)
	tt.Frame()
	if !tt.HasText(copyFor(LangEN).ReplayHiddenTitle) || tt.HasText(realHeader) || tt.HasText(copyFor(LangEN).ReplayExclusionWarn) || tt.HasText(copyFor(LangEN).ReplayNext) {
		t.Fatal("hidden replay must show localized hidden title, conceal real header, never claim sharing paused when suspension failed, and never offer navigation")
	}

	// Confirmed suspension: content shown with the recovered real header and localized "sharing paused" warning.
	rep.OnSuspendSharing = func(string) bool { return true }
	rep.Store.Load("t1", "Task", []ReplayStep{{Seq: 1, ActionKind: "annotate", Summary: "s", Outcome: "verified", Verified: true}})
	rep.RefreshFromStore()
	tt.Frame()
	if !tt.HasText(realHeader) || tt.HasText(copyFor(LangEN).ReplayHiddenTitle) || !tt.HasText(copyFor(LangEN).ReplayExclusionWarn) || !tt.HasText(copyFor(LangEN).ReplayNext) {
		t.Fatal("confirmed suspension must recover the real task header and show the localized warning and step navigation")
	}
	lang.Set(LangZH)
	tt.Frame()
	if !tt.HasText(copyFor(LangZH).ReplayExclusionWarn) || !strings.Contains(strings.Join(tt.Texts(), " "), copyFor(LangZH).ReplayVerified) {
		t.Fatal("warning and step verification label must re-localize after a language switch")
	}
}
