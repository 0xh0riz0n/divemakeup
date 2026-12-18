package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

// TestExportBilingualShowcaseScreenshots exports symmetric ZH/EN MyGo GPU raster PNGs
// into docs/screenshots/{zh,en}/ when DIVE_EXPORT_SHOWCASE=1 is explicitly set.
func TestExportBilingualShowcaseScreenshots(t *testing.T) {
	if os.Getenv("DIVE_EXPORT_SHOWCASE") != "1" {
		t.Skip("set DIVE_EXPORT_SHOWCASE=1 to regenerate docs/screenshots/{zh,en}")
	}

	root := filepath.Join("..", "..", "docs", "screenshots")
	langs := []struct {
		lang Language
		dir  string
	}{
		{LangZH, "zh"},
		{LangEN, "en"},
	}

	for _, item := range langs {
		outDir := filepath.Join(root, item.dir)
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", outDir, err)
		}

		// 1. Control Center (920x640) across key tabs
		langSig := mygoui.NewSignal(item.lang)
		displays := []DisplayChoice{
			{ID: "disp-primary", Label: "Built-in Retina (2560x1600)", Primary: true},
			{ID: "disp-ext", Label: "External 4K (3840x2160)", Primary: false},
		}
		cfg := config.DefaultConfig()
		cfg.Provider.Active = config.ProviderQwen
		cfg.Provider.QwenRegion = config.QwenRegionCN
		cfg.Decision.Strategy = config.DecisionStrategyHybrid
		cfg.Decision.Backend = config.DecisionBackendGemini
		cfg.Decision.GeminiModel = config.DefaultDecisionGeminiModel
		cfg.Planner.Enabled = true
		cfg.Planner.Protocol = config.DefaultPlannerProtocol
		cfg.Planner.BaseURL = config.DefaultPlannerBaseURL
		cfg.Planner.Model = config.DefaultPlannerModel
		cfg.UI.Theme = string(ThemeLight)

		st := NewSettingsState(langSig, cfg, true, displays)
		st.ScreenPermStatus.Set("granted")
		st.MicPermStatus.Set("granted")
		st.ShowRestartButton.Set(false)
		sc := config.ShareConfig{
			DefaultShareMode:     domain.SharePinnedDisplay,
			AuthorizedDisplayIDs: []string{"disp-primary"},
			IncludeSecondaryTile: true,
		}
		st.ShareConfig.Set(&sc)

		ttSettings := newVisualTester(t, func() { RenderSettings(st) }, 920, 640)

		// Models -> Primary (主模型)
		st.ActiveTab.Set(TabModels)
		st.ModelsSub.Set(ModelsSubRealtime)
		exportShowcasePNG(t, filepath.Join(outDir, "control-center-models.png"), rasterizeFrame(t, ttSettings, 920, 640))

		// Models -> Role Routing (进阶分工)
		st.ModelsSub.Set(ModelsSubDecision)
		exportShowcasePNG(t, filepath.Join(outDir, "control-center-decision.png"), rasterizeFrame(t, ttSettings, 920, 640))

		// Models -> API Keys Vault (服务商密钥)
		st.ModelsSub.Set(ModelsSubKeys)
		exportShowcasePNG(t, filepath.Join(outDir, "control-center-grounding.png"), rasterizeFrame(t, ttSettings, 920, 640))

		// General (9 languages + LiveBar recovery + shortcuts)
		st.ActiveTab.Set(TabGeneral)
		exportShowcasePNG(t, filepath.Join(outDir, "control-center-general.png"), rasterizeFrame(t, ttSettings, 920, 640))

		// Screen & Permissions + Multi-Display cards
		st.ActiveTab.Set(TabScreenPerms)
		exportShowcasePNG(t, filepath.Join(outDir, "control-center-permissions.png"), rasterizeFrame(t, ttSettings, 920, 640))

		// Privacy & Budget
		st.ActiveTab.Set(TabPrivacyBudget)
		exportShowcasePNG(t, filepath.Join(outDir, "control-center-privacy.png"), rasterizeFrame(t, ttSettings, 920, 640))

		// 2. Onboarding Welcome & 3-Sandbox Practice (680x600)
		initOnb := control.DefaultOnboardingState()
		perms := control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}
		onb := NewOnboardingUIState(langSig, initOnb, perms)
		onb.Theme.Set(ThemeLight)
		onb.Step.Set(control.OnboardingStepWelcome)
		ttOnb := newVisualTester(t, func() { RenderOnboarding(onb) }, 680, 600)
		exportShowcasePNG(t, filepath.Join(outDir, "onboarding-welcome.png"), rasterizeFrame(t, ttOnb, 680, 600))

		onb.Step.Set(control.OnboardingStepPractice)
		onb.SetCompletedSandboxes([]string{"flyer_annotate", "guide_finder"})
		exportShowcasePNG(t, filepath.Join(outDir, "onboarding-practice.png"), rasterizeFrame(t, ttOnb, 680, 600))

		// 3. Native GPU Replay Timeline (640x360)
		repStore := NewReplayStore()
		repTitle := "Deploy Audit Task"
		repSum := "Highlight Save Button [REDACTED]"
		if item.lang == LangZH {
			repTitle = "发布前安全核验任务"
			repSum = "圈选并验证“发布确认”按钮 [已脱敏]"
		}
		repStore.Load("task-v040-1", repTitle, []ReplayStep{
			{
				Seq: 1, ActionID: "a1", ActionKind: "annotate", Summary: repSum,
				Outcome: "verified", Verified: true, LatencyMS: 18.4,
				Annotations: []dsl.AnnotationCommand{
					{Op: dsl.AnnotCircle, ID: "rep-c1", Points: []domain.Point{{X: 220, Y: 140}}, Radius: 44, Color: "#38BDF8"},
				},
			},
			{
				Seq: 2, ActionID: "a2", ActionKind: "click", Summary: "Confirm Deploy",
				Outcome: "verified", Verified: true, LatencyMS: 24.1,
			},
		})
		repState := NewReplayUIState(langSig, repStore)
		repState.Theme.Set(ThemeLight)
		repState.TaskHeader.Set(repTitle + " (task-v040-1)")
		repState.ExclusionVerifier = func() bool { return true }
		repState.OnSuspendSharing = func(string) bool { return true }
		repState.RefreshFromStore()
		ttRep := newVisualTester(t, func() { RenderReplay(repState) }, 640, 360)
		exportShowcasePNG(t, filepath.Join(outDir, "replay-timeline.png"), rasterizeFrame(t, ttRep, 640, 360))
	}
}

func exportShowcasePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode %s: %v", path, err)
	}
}
