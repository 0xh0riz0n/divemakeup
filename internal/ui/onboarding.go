package ui

import (
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

// localizedPermissionStatus translates normalized OS permission states into localized ZH/EN copy.
func localizedPermissionStatus(lang Language, raw string) string {
	c := copyFor(lang)
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "granted":
		return c.PermGranted
	case "denied":
		return c.PermDenied
	case "not_determined":
		return c.PermNotDetermined
	case "not_required":
		return c.PermNotRequired
	default:
		return c.PermUnknown
	}
}

// OnboardingUIState holds reactive Signals for the 5-step M1 read-only Onboarding wizard.
// M1 strictly requests Screen Recording + optional Microphone ONLY (never Accessibility).
type OnboardingUIState struct {
	Lang               *ui.Signal[Language]
	Step               *ui.Signal[control.OnboardingStep]
	ScreenPermStatus   *ui.Signal[string]
	MicPermStatus      *ui.Signal[string]
	ShowRestartButton  *ui.Signal[bool]
	ProviderReady      *ui.Signal[bool]
	CompletedSandboxes *ui.Signal[*[]string]
	StatusMessage      *ui.Signal[string]

	OnStart             func()
	OnBack              func()
	OnOpenScreenSetting func()
	OnOpenMicSetting    func()
	OnRecheckPerms      func()
	OnRestartAfterTCC   func()
	OnSkipOffline       func()
	OnContinuePerms     func()
	OnOpenSettings      func()
	OnContinueProvider  func()
	OnSkipProvider      func()
	OnRunSandbox        func(sandboxID string)
	OnResetGuide        func()
	OnFinish            func()
	OnContext           func(ctx *ui.Context)
}

// NewOnboardingUIState constructs OnboardingUIState synchronized with initial state.
func NewOnboardingUIState(langSig *ui.Signal[Language], initial control.OnboardingState, perms control.PermissionSnapshot) *OnboardingUIState {
	if langSig == nil {
		langSig = ui.NewSignal(LangZH)
	}
	sbCopy := slices.Clone(initial.CompletedSandboxes)
	return &OnboardingUIState{
		Lang:               langSig,
		Step:               ui.NewSignal(initial.Step),
		ScreenPermStatus:   ui.NewSignal(perms.ScreenRecording),
		MicPermStatus:      ui.NewSignal(perms.Microphone),
		ShowRestartButton:  ui.NewSignal(false),
		ProviderReady:      ui.NewSignal(false),
		CompletedSandboxes: ui.NewSignal(&sbCopy),
		StatusMessage:      ui.NewSignal(""),
	}
}

// SetCompletedSandboxes safely updates the completed-sandboxes pointer Signal on the UI thread.
func (st *OnboardingUIState) SetCompletedSandboxes(ids []string) {
	cp := slices.Clone(ids)
	st.CompletedSandboxes.Set(&cp)
}

// OnboardingWindowOptions configures the native M1 Onboarding wizard window.
// Caller MUST apply win.SetContentProtection(true) immediately after creation (Pi P1-5).
func OnboardingWindowOptions(state *OnboardingUIState) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:         copyFor(state.Lang.Get()).OnbTitle,
		Width:         600,
		Height:        500,
		Hidden:        true,
		DisableResize: false,
		Content:       ui.View(func() { RenderOnboarding(state) }),
	}
}

var (
	onbRoot = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(22),
		s.Gap(14),
		s.Background(s.Hex("#0F172A")),
	)
	onbHeading = s.Of(
		s.FontSize(18),
		s.TextColor(s.Hex("#F8FAFC")),
	)
	onbBody = s.Of(
		s.FontSize(13),
		s.TextColor(s.Hex("#CBD5E1")),
	)
	onbStatusInfo = s.Of(
		s.FontSize(12),
		s.TextColor(s.Hex("#93C5FD")),
	)
	onbCard = s.Of(
		s.Width(s.Fill),
		s.Padding(12),
		s.Gap(8),
		s.Radius(10),
		s.Background(s.Hex("#1E293B")),
	)
)

// RenderOnboarding builds the 100% Native Signals UI 5-step onboarding wizard with ScrollView,
// bilingual permission labels, explicit macOS TCC restart button, Back navigation, and Reset (Audit P0-1/P0-5/P1-4/P1-6).
func RenderOnboarding(state *OnboardingUIState) {
	ctx := ui.Current()
	ctx.SetTheme(ui.DarkTheme())
	if state.OnContext != nil {
		state.OnContext(ctx)
	}

	ui.ScrollView().Style(onbRoot).Children(func() {
		ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(14))).Children(func() {
			ui.Dynamic(func() {
				lang := state.Lang.Get()
				c := copyFor(lang)
				step := state.Step.Get()

				switch step {
				case control.OnboardingStepWelcome:
					ui.Text(c.OnbWelcomeHeading).Style(onbHeading)
					ui.Text(c.OnbWelcomeBody).Style(onbBody)
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10))).Children(func() {
						ui.Spacer()
						ui.PrimaryButton(c.OnbStartBtn).OnClick(func() {
							if state.OnStart != nil {
								state.OnStart()
							} else {
								state.Step.Set(control.OnboardingStepPermissions)
							}
						})
					})

				case control.OnboardingStepPermissions:
					ui.Text(c.OnbPermHeading).Style(onbHeading)
					ui.Text(c.OnbPermBody).Style(onbBody)

					srRaw := state.ScreenPermStatus.Get()
					micRaw := state.MicPermStatus.Get()
					srNotRequired := strings.EqualFold(strings.TrimSpace(srRaw), "not_required")
					srGranted := strings.EqualFold(strings.TrimSpace(srRaw), "granted") || srNotRequired

					ui.Column().Style(onbCard).Children(func() {
						ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))).Children(func() {
							ui.Text(c.OnbScreenStatus + ": " + localizedPermissionStatus(lang, srRaw)).Style(onbBody)
							ui.Spacer()
							if !srNotRequired {
								ui.Button(c.OnbOpenScreenBtn).OnClick(func() {
									if state.OnOpenScreenSetting != nil {
										state.OnOpenScreenSetting()
									}
								})
							}
						})
						ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))).Children(func() {
							ui.Text(c.OnbMicStatus + ": " + localizedPermissionStatus(lang, micRaw)).Style(onbBody)
							ui.Spacer()
							ui.Button(c.OnbOpenMicBtn).OnClick(func() {
								if state.OnOpenMicSetting != nil {
									state.OnOpenMicSetting()
								}
							})
						})
					})

					// Two clean action rows prevent cramped overflow on compact laptops and keep
					// "Restart to Apply" permanently accessible on macOS whenever Screen Recording is not yet granted.
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
						ui.Button(c.OnbBackBtn).OnClick(func() {
							if state.OnBack != nil {
								state.OnBack()
							}
						})
						ui.Button(c.OnbSkipOfflineBtn).OnClick(func() {
							if state.OnSkipOffline != nil {
								state.OnSkipOffline()
							}
						})
						ui.Spacer()
						ui.Button(c.OnbRecheckBtn).OnClick(func() {
							if state.OnRecheckPerms != nil {
								state.OnRecheckPerms()
							}
						})
					})

					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
						ui.Spacer()
						showRestart := state.ShowRestartButton.Get() || (runtime.GOOS == "darwin" && !srGranted)
						if showRestart && !srGranted {
							ui.PrimaryButton(c.OnbRestartBtn).OnClick(func() {
								if state.OnRestartAfterTCC != nil {
									state.OnRestartAfterTCC()
								}
							})
							ui.Button(c.OnbNextBtn).OnClick(func() {
								if state.OnContinuePerms != nil {
									state.OnContinuePerms()
								}
							})
						} else {
							ui.PrimaryButton(c.OnbNextBtn).OnClick(func() {
								if state.OnContinuePerms != nil {
									state.OnContinuePerms()
								}
							})
						}
					})

				case control.OnboardingStepProviderSetup:
					ui.Text(c.OnbProviderHeading).Style(onbHeading)
					ui.Text(c.OnbProviderBody).Style(onbBody)
					ready := state.ProviderReady != nil && state.ProviderReady.Get()
					if ready {
						ui.Text(c.OnbProviderReadyHint).Style(onbStatusInfo)
					}
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
						ui.Button(c.OnbBackBtn).OnClick(func() {
							if state.OnBack != nil {
								state.OnBack()
							}
						})
						ui.Button(c.OnbSkipProviderBtn).OnClick(func() {
							if state.OnSkipProvider != nil {
								state.OnSkipProvider()
							}
						})
						ui.Spacer()
						if ready {
							ui.Button(c.OnbConfigureBYOKBtn).OnClick(func() {
								if state.OnOpenSettings != nil {
									state.OnOpenSettings()
								}
							})
							ui.PrimaryButton(c.OnbNextBtn).OnClick(func() {
								if state.OnContinueProvider != nil {
									state.OnContinueProvider()
								} else if state.OnSkipProvider != nil {
									state.OnSkipProvider()
								}
							})
						} else {
							ui.PrimaryButton(c.OnbConfigureBYOKBtn).OnClick(func() {
								if state.OnOpenSettings != nil {
									state.OnOpenSettings()
								}
							})
							ui.Button(c.OnbNextBtn).OnClick(func() {
								if state.OnContinueProvider != nil {
									state.OnContinueProvider()
								} else if state.OnSkipProvider != nil {
									state.OnSkipProvider()
								}
							})
						}
					})

				case control.OnboardingStepPractice:
					ui.Text(c.OnbPracticeHeading).Style(onbHeading)
					ui.Text(c.OnbPracticeBody).Style(onbBody)

					var completed []string
					if ptr := state.CompletedSandboxes.Get(); ptr != nil {
						completed = *ptr
					}
					for _, sb := range tutor.AllSandboxes() {
						spec := sb
						title := spec.TitleZH
						if lang == LangEN {
							title = spec.TitleEN
						}
						status := c.OnbSandboxPending
						if slices.Contains(completed, spec.ID) {
							status = c.OnbSandboxPassed
						}
						ui.Row().Style(onbCard, s.Align(s.Center)).Children(func() {
							ui.Text(title + " · " + status).Style(onbBody)
							ui.Spacer()
							ui.PrimaryButton(c.OnbRunSandboxBtn).OnClick(func() {
								if state.OnRunSandbox != nil {
									state.OnRunSandbox(spec.ID)
								}
							})
						})
					}

					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
						ui.Button(c.OnbBackBtn).OnClick(func() {
							if state.OnBack != nil {
								state.OnBack()
							}
						})
						ui.Spacer()
						ui.PrimaryButton(c.OnbFinishBtn).OnClick(func() {
							if state.OnFinish != nil {
								state.OnFinish()
							} else {
								state.Step.Set(control.OnboardingStepComplete)
							}
						})
					})

				default: // OnboardingStepComplete
					ui.Text(c.OnbFinishHeading).Style(onbHeading)
					ui.Text(c.OnbFinishBody).Style(onbBody)
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
						ui.Button(c.OnbResetGuideBtn).OnClick(func() {
							if state.OnResetGuide != nil {
								state.OnResetGuide()
							} else {
								state.Step.Set(control.OnboardingStepPermissions)
							}
						})
						ui.Spacer()
						ui.PrimaryButton(c.OnbFinishBtn).OnClick(func() {
							if state.OnFinish != nil {
								state.OnFinish()
							}
						})
					})
				}

				if msg := strings.TrimSpace(state.StatusMessage.Get()); msg != "" {
					ui.Text(msg).Style(onbStatusInfo)
				}
			})
		})
	})
}
