package ui

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"time"

	mygoadapter "github.com/web-casa/divemakeup/internal/adapters/mygo"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/platform/observe"
)

// DoctorDisplayInfo reports sanitized display topology without capturing pixels.
type DoctorDisplayInfo struct {
	ID         string  `json:"id"`
	Primary    bool    `json:"primary"`
	Scale      float64 `json:"scale"`
	Rotation   int     `json:"rotation"`
	WidthPx    float64 `json:"width_px"`
	HeightPx   float64 `json:"height_px"`
	LogicalW   float64 `json:"logical_w"`
	LogicalH   float64 `json:"logical_h"`
	Authorized bool    `json:"authorized"`
}

// DoctorReport summarizes offline environment, permission, display, and config readiness.
// Strictly ZERO raw secrets, screenshots, or API keys are ever included (AGENTS.md §3.10).
type DoctorReport struct {
	TimestampUTC    string              `json:"timestamp_utc"`
	GoVersion       string              `json:"go_version"`
	GOOS            string              `json:"goos"`
	GOARCH          string              `json:"goarch"`
	ConfigPath      string              `json:"config_path"`
	ConfigValid     bool                `json:"config_valid"`
	ConfigErr       string              `json:"config_err,omitempty"`
	ActiveProvider  string              `json:"active_provider"`
	ScreenRecording string              `json:"screen_recording_permission"`
	Microphone      string              `json:"microphone_permission"`
	DisplayCount    int                 `json:"display_count"`
	Displays        []DoctorDisplayInfo `json:"displays,omitempty"`
	DisplayErr      string              `json:"display_err,omitempty"`
	KeyEnvPresent   map[string]bool     `json:"key_env_present"`
	SandboxCount    int                 `json:"sandbox_count"`
	Healthy         bool                `json:"healthy"`
}

// RunDoctor executes read-only offline diagnostics without starting GUI windows or contacting networks.
func RunDoctor(ctx context.Context, configPath string) DoctorReport {
	rep := DoctorReport{
		TimestampUTC: time.Now().UTC().Format(time.RFC3339),
		GoVersion:    runtime.Version(),
		GOOS:         runtime.GOOS,
		GOARCH:       runtime.GOARCH,
		ConfigPath:   configPath,
		SandboxCount: len(tutor.AllSandboxes()),
		KeyEnvPresent: map[string]bool{
			"QWENAI_DIVE_KEY": os.Getenv("QWENAI_DIVE_KEY") != "",
			"google_api_key1": os.Getenv("google_api_key1") != "",
			"cf_api_key1":     os.Getenv("cf_api_key1") != "",
			"opencode_key":    os.Getenv("opencode_key") != "",
		},
	}

	cfg := config.DefaultConfig()
	if configPath != "" {
		raw, err := os.ReadFile(configPath)
		if err != nil {
			rep.ConfigErr = err.Error()
		} else {
			loaded, pErr := config.ParseStrictJSON(raw)
			if pErr != nil {
				rep.ConfigErr = pErr.Error()
			} else {
				cfg = loaded
			}
		}
	}
	if rep.ConfigErr == "" {
		if err := cfg.Validate(); err != nil {
			rep.ConfigErr = err.Error()
		} else {
			rep.ConfigValid = true
		}
	}
	rep.ActiveProvider = string(cfg.Provider.Active)

	if perms, err := mygoadapter.CheckAllM1Permissions(); err == nil {
		rep.ScreenRecording = string(perms.ScreenRecording)
		rep.Microphone = string(perms.Microphone)
	} else {
		rep.ScreenRecording = string(mygoadapter.PermissionUnknown)
		rep.Microphone = string(mygoadapter.PermissionUnknown)
	}

	obs := observe.New(observe.Options{})
	defer obs.Close()
	if displays, err := obs.Displays(ctx); err != nil {
		rep.DisplayErr = err.Error()
	} else {
		rep.DisplayCount = len(displays)
		for _, d := range displays {
			rep.Displays = append(rep.Displays, DoctorDisplayInfo{
				ID:         d.ID,
				Primary:    d.IsPrimary,
				Scale:      d.ScaleFactor,
				Rotation:   d.RotationDegrees,
				WidthPx:    d.PhysicalBounds.Width,
				HeightPx:   d.PhysicalBounds.Height,
				LogicalW:   d.LogicalBounds.Width,
				LogicalH:   d.LogicalBounds.Height,
				Authorized: cfg.Share.DefaultShareMode != domain.ShareDisabled,
			})
		}
	}

	rep.Healthy = rep.ConfigValid &&
		rep.SandboxCount == 3 &&
		rep.ScreenRecording != string(mygoadapter.PermissionDenied)
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		rep.Healthy = rep.Healthy && rep.DisplayErr == "" && rep.DisplayCount > 0
	}
	return rep
}

// EvalCaseResult captures one deterministic offline evaluation benchmark case.
type EvalCaseResult struct {
	Name       string  `json:"name"`
	Passed     bool    `json:"passed"`
	DurationMS float64 `json:"duration_ms"`
	Detail     string  `json:"detail"`
}

// EvalReport summarizes the deterministic zero-network Dive Makeup evaluation suite.
type EvalReport struct {
	TimestampUTC string           `json:"timestamp_utc"`
	GOOS         string           `json:"goos"`
	GOARCH       string           `json:"goarch"`
	TotalCases   int              `json:"total_cases"`
	PassedCases  int              `json:"passed_cases"`
	AllPassed    bool             `json:"all_passed"`
	Cases        []EvalCaseResult `json:"cases"`
}

// RunOfflineEval executes deterministic offline benchmarks covering all 3 Clean-Room sandboxes,
// TutorOnly DSL write-rejection, and L0 fail-closed Decision Engine invariants.
func RunOfflineEval(ctx context.Context) EvalReport {
	rep := EvalReport{
		TimestampUTC: time.Now().UTC().Format(time.RFC3339),
		GOOS:         runtime.GOOS,
		GOARCH:       runtime.GOARCH,
	}

	add := func(name string, fn func() (bool, string)) {
		t0 := time.Now()
		ok, detail := fn()
		dur := float64(time.Since(t0).Microseconds()) / 1000.0
		rep.Cases = append(rep.Cases, EvalCaseResult{
			Name:       name,
			Passed:     ok,
			DurationMS: dur,
			Detail:     detail,
		})
		rep.TotalCases++
		if ok {
			rep.PassedCases++
		}
	}

	// 1-3. Deterministic Clean-Room sandbox verifiers.
	for _, spec := range tutor.AllSandboxes() {
		sb := spec
		add("sandbox_"+sb.ID, func() (bool, string) {
			var cmds []dsl.AnnotationCommand
			for i, tgt := range sb.Targets {
				if i%2 == 1 {
					cmds = append(cmds, dsl.AnnotationCommand{
						Op: dsl.AnnotRect,
						Points: []domain.Point{
							{X: tgt.LogicalRect.X, Y: tgt.LogicalRect.Y},
							{X: tgt.LogicalRect.X + tgt.LogicalRect.Width, Y: tgt.LogicalRect.Y + tgt.LogicalRect.Height},
						},
						Color: "blue",
						ID:    fmt.Sprintf("eval_%s_%d", sb.ID, i),
					})
				} else {
					cx := tgt.LogicalRect.X + tgt.LogicalRect.Width/2
					cy := tgt.LogicalRect.Y + tgt.LogicalRect.Height/2
					cmds = append(cmds, dsl.AnnotationCommand{
						Op:     dsl.AnnotCircle,
						Points: []domain.Point{{X: cx, Y: cy}},
						Radius: 24,
						Color:  "blue",
						ID:     fmt.Sprintf("eval_%s_%d", sb.ID, i),
					})
				}
			}
			grade := tutor.VerifySandboxAnnotations(sb.ID, cmds, domain.Point{})
			return grade.Passed, fmt.Sprintf("matched=%d/%d", len(grade.MatchedTargets), len(sb.Targets))
		})
	}

	// 4. TutorOnly DSL must strictly reject OS write commands while parsing read-only annotations.
	add("dsl_tutor_only_write_rejection", func() (bool, string) {
		p := dsl.NewStreamingCommandParser(dsl.ModeTutorOnly)
		cmds, err := p.Feed("circle 320,240,36 blue id target_1\nclick 320,240\n")
		if err == nil {
			return false, "expected error on write command in TutorOnly mode"
		}
		if len(cmds) != 1 {
			return false, fmt.Sprintf("expected 1 read-only annotation before rejection, got %d", len(cmds))
		}
		return true, "rejected click command and preserved read-only circle"
	})

	// 5. L0 Decision Engine fail-closed hazard short-circuit.
	add("decision_l0_fail_closed_hazard", func() (bool, string) {
		dec := decision.NewLocalDecider()
		sensObs := &domain.ObservationSnapshot{
			ObservationID: "eval-sens",
			CapturedAt:    time.Now(),
			ActiveWindow: domain.WindowIdentity{
				WindowID:     "win-1p",
				AppID:        "com.1password.1password",
				Title:        "1Password Vault",
				SensitiveApp: true,
				Integrity:    domain.IntegrityMedium,
			},
		}
		res := decision.EvaluateRiskFailClosed(ctx, dec, sensObs, domain.RiskL1LowImpact, decision.Question{
			Name:         "risk",
			Kind:         decision.KindPredicate,
			Instructions: "is sensitive?",
		}, 0.70, 0.60)
		if res.EffectiveRisk != domain.RiskL3HighRisk {
			return false, fmt.Sprintf("expected L3 risk escalation, got %v", res.EffectiveRisk)
		}
		return true, "escalated sensitive password manager observation to L3 fail-closed"
	})

	rep.AllPassed = rep.TotalCases > 0 && rep.PassedCases == rep.TotalCases
	return rep
}
