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
	Theme              *ui.Signal[ThemeMode]
	ReduceMotion       *ui.Signal[bool]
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
		Theme:              ui.NewSignal(ThemeLight),
		ReduceMotion:       ui.NewSignal(false),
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

// OnboardingWindowOptions configures the minimalist Glacier Onboarding wizard window.
// Caller MUST apply win.SetContentProtection(true) immediately after creation.
func OnboardingWindowOptions(state *OnboardingUIState) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:         copyFor(state.Lang.Get()).OnbTitle,
		Width:         640,
		Height:        520,
		Hidden:        true,
		DisableResize: false,
		Content:       ui.View(func() { RenderOnboarding(state) }),
	}
}

var (
	onbRoot = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(tokCanvas),
	)
	onbCenterWrap = s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(22, 34, 20, 34)),
		s.Gap(14),
		s.Align(s.Center),
	)
	onbHeroHeading = s.Of(
		s.FontSize(22),
		s.FontWeight(s.Semibold),
		s.TextColor(tokInkPrimary),
		s.LetterSpacing(-0.4),
		s.TextAlign(s.Center),
	)
	onbHeroSub = s.Of(
		s.FontSize(14),
		s.TextColor(tokInkSecondary),
		s.TextAlign(s.Center),
		s.MaxWidth(480),
	)
	onbCenteredCard = s.Of(
		styleCard,
		s.MaxWidth(500),
	)
	onbFooterRow = s.Of(
		s.Width(s.Fill),
		s.MaxWidth(500),
		s.Gap(8),
		s.Align(s.Center),
	)
)

func onboardingStepIndex(step control.OnboardingStep) int {
	switch step {
	case control.OnboardingStepWelcome:
		return 0
	case control.OnboardingStepPermissions:
		return 1
	case control.OnboardingStepProviderSetup:
		return 2
	case control.OnboardingStepPractice:
		return 3
	default:
		return 4
	}
}

func renderOnboardingProgress(step control.OnboardingStep) {
	idx := onboardingStepIndex(step)
	// Map 5 steps cleanly onto 4 crisp progress bars (Welcome=1st, Perms=2nd, Provider=3rd, Practice/Complete=4th).
	filled := idx + 1
	if filled > 4 {
		filled = 4
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		for i := 0; i < 4; i++ {
			col := tokBorder
			if i < filled {
				col = tokAccent
			}
			ui.Box().Style(s.Width(40), s.Height(4), s.Radius(2), s.Background(col))
		}
	})
}

func renderOnboardingHero(title, subtitle string, _ func() bool) {
	ui.Column().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Image(iconBrandLogo).Style(s.Width(60), s.Height(60), s.NoShrink(true))
		ui.Text(title).Style(onbHeroHeading)
		ui.Text(subtitle).Style(onbHeroSub)
	})
}

// RenderOnboarding builds the 100% Native Signals minimalist Glacier Ceramic Onboarding wizard.
func RenderOnboarding(state *OnboardingUIState) {
	ctx := ui.Current()
	mode := ThemeLight
	if state.Theme != nil {
		mode = state.Theme.Peek()
	}
	applyGlacierTheme(ctx, mode, false)
	if state.Theme != nil {
		ui.Watch(func() ThemeMode { return state.Theme.Get() }, func(next, _ ThemeMode) {
			applyGlacierTheme(ctx, next, false)
		})
	}
	if state.OnContext != nil {
		state.OnContext(ctx)
	}

	reduceFn := func() bool {
		return state.ReduceMotion != nil && state.ReduceMotion.Get()
	}

	ui.ScrollView().Style(onbRoot).Children(func() {
		ui.Column().Style(onbCenterWrap).Children(func() {
			ui.Dynamic(func() {
				lang := state.Lang.Get()
				c := copyFor(lang)
				step := state.Step.Get()

				renderOnboardingProgress(step)

				switch step {
				case control.OnboardingStepWelcome:
					renderOnboardingHero(c.OnbWelcomeHeading, c.OnbWelcomeBody, reduceFn)

					// 3 crisp value pills inside a calm ceramic card
					ui.Row().Style(onbCenteredCard, s.Justify(s.Center), s.Gap(10), s.Wrap(true)).Children(func() {
						pills := []struct {
							Icon *ui.SVG
							Text string
						}{
							{iconShield, c.OnbValueReadOnly},
							{iconLayers, c.OnbValueOffline},
							{iconStop, c.OnbValueInstantStop},
						}
						for _, p := range pills {
							ui.Row().Style(
								s.Padding(s.Pad(8, 12)),
								s.Gap(7),
								s.Align(s.Center),
								s.Radius(10),
								s.Background(tokSurfaceSubtle),
								s.BorderWidth(1),
								s.BorderColor(tokBorder),
							).Children(func() {
								ui.Icon(p.Icon).Style(s.Width(14), s.Height(14), s.TextColor(tokAccent))
								ui.Text(p.Text).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
							})
						}
					})

					ui.Row().Style(onbFooterRow, s.Justify(s.Center)).Children(func() {
						ui.Row().Style(stylePrimaryPillBtn, s.Padding(s.Pad(10, 28))).Label(c.OnbStartBtn).OnClick(func() {
							if state.OnStart != nil {
								state.OnStart()
							} else {
								state.Step.Set(control.OnboardingStepPermissions)
							}
						}).Children(func() {
							ui.Text(c.OnbStartBtn).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
						})
					})

				case control.OnboardingStepPermissions:
					renderOnboardingHero(c.OnbPermHeading, c.OnbPermBody, reduceFn)

					srRaw := state.ScreenPermStatus.Get()
					micRaw := state.MicPermStatus.Get()
					srNotRequired := strings.EqualFold(strings.TrimSpace(srRaw), "not_required")
					srGranted := strings.EqualFold(strings.TrimSpace(srRaw), "granted") || srNotRequired
					micGranted := strings.EqualFold(strings.TrimSpace(micRaw), "granted") || strings.EqualFold(strings.TrimSpace(micRaw), "not_required")
					showRestart := !srGranted && (state.ShowRestartButton.Get() || runtime.GOOS == "darwin")

					srPillText := localizedPermissionStatus(lang, srRaw)
					if showRestart {
						srPillText = c.PermNeedsRestart
					}

					ui.Column().Style(onbCenteredCard).Children(func() {
						// Screen Recording Row
						ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
							renderIconTile(iconMonitor, tokAccentSoft, tokAccent)
							ui.Column().Style(s.Gap(4), s.Align(s.Start)).Children(func() {
								ui.Text(c.OnbScreenStatus).Style(styleBodyLabel)
								renderStatusPill(func() string { return srPillText }, func() statusTone {
									if showRestart {
										return toneWarn
									}
									return permStatusTone(srRaw)
								})
							})
							ui.Spacer()
							if !srNotRequired {
								ui.Row().Style(styleGhostPillBtn).Label(c.OnbOpenScreenBtn).OnClick(func() {
									if state.OnOpenScreenSetting != nil {
										state.OnOpenScreenSetting()
									}
								}).Children(func() {
									ui.Text(c.OnbOpenScreenBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokAccentInk), s.NoWrap(true))
								})
							}
						})

						renderGlacierDivider()

						// Microphone Row
						ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
							micBg := tokAccentSoft
							micFg := tokAccent
							if micGranted {
								micBg = tokStatusOKBg
								micFg = tokStatusOKFg
							}
							renderIconTile(iconMic, micBg, micFg)
							ui.Column().Style(s.Gap(4), s.Align(s.Start)).Children(func() {
								ui.Text(c.OnbMicStatus).Style(styleBodyLabel)
								renderStatusPill(func() string { return localizedPermissionStatus(lang, micRaw) }, func() statusTone {
									return permStatusTone(micRaw)
								})
							})
							ui.Spacer()
							if micGranted {
								ui.Box().Style(s.Width(28), s.Height(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.Background(tokStatusOKBg)).Children(func() {
									ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(tokStatusOKFg))
								})
							} else {
								ui.Row().Style(styleGhostPillBtn).Label(c.OnbOpenMicBtn).OnClick(func() {
									if state.OnOpenMicSetting != nil {
										state.OnOpenMicSetting()
									}
								}).Children(func() {
									ui.Text(c.OnbOpenMicBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
								})
							}
						})
					})

					// Clean two-zone footer: understated left links + right Recheck + ONE primary cobalt CTA
					ui.Row().Style(onbFooterRow).Children(func() {
						ui.Row().Style(styleTextLinkBtn).Label(c.OnbBackBtn).OnClick(func() {
							if state.OnBack != nil {
								state.OnBack()
							}
						}).Children(func() {
							ui.Text(c.OnbBackBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
						})
						ui.Row().Style(styleTextLinkBtn).Label(c.OnbSkipOfflineBtn).OnClick(func() {
							if state.OnSkipOffline != nil {
								state.OnSkipOffline()
							}
						}).Children(func() {
							ui.Text(c.OnbSkipOfflineBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
						})
						ui.Spacer()
						ui.Row().Style(styleGhostPillBtn).Label(c.OnbRecheckBtn).OnClick(func() {
							if state.OnRecheckPerms != nil {
								state.OnRecheckPerms()
							}
						}).Children(func() {
							ui.Icon(iconRefresh).Style(s.Width(13), s.Height(13), s.TextColor(tokInkSecondary))
							ui.Text(c.OnbRecheckBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
						})
						if showRestart {
							ui.Row().Style(stylePrimaryPillBtn).Label(c.OnbRestartBtn).OnClick(func() {
								if state.OnRestartAfterTCC != nil {
									state.OnRestartAfterTCC()
								}
							}).Children(func() {
								ui.Text(c.OnbRestartBtn).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
							})
							ui.Row().Style(styleTextLinkBtn).Label(c.OnbNextBtn).OnClick(func() {
								if state.OnContinuePerms != nil {
									state.OnContinuePerms()
								}
							}).Children(func() {
								ui.Text(c.OnbNextBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary), s.NoWrap(true))
							})
						} else {
							ui.Row().Style(stylePrimaryPillBtn).Label(c.OnbNextBtn).OnClick(func() {
								if state.OnContinuePerms != nil {
									state.OnContinuePerms()
								}
							}).Children(func() {
								ui.Text(c.OnbNextBtn).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
							})
						}
					})

				case control.OnboardingStepProviderSetup:
					renderOnboardingHero(c.OnbProviderHeading, c.OnbProviderBody, reduceFn)
					ready := state.ProviderReady != nil && state.ProviderReady.Get()

					ui.Row().Style(onbCenteredCard, s.Align(s.Center)).Children(func() {
						renderIconTile(iconSparkles, tokAccentSoft, tokAccent)
						ui.Column().Style(s.Gap(4), s.Grow(1), s.Align(s.Start)).Children(func() {
							ui.Text(c.NavModels).Style(styleBodyLabel)
							renderStatusPill(func() string {
								if ready {
									return c.OnbProviderReadyHint
								}
								return c.SettingsKeyNotSet
							}, func() statusTone {
								if ready {
									return toneOK
								}
								return toneWarn
							})
						})
						btnStyle := stylePrimaryPillBtn
						txtCol := s.Hex("#FFFFFF")
						if ready {
							btnStyle = styleGhostPillBtn
							txtCol = tokInkPrimary
						}
						ui.Row().Style(btnStyle).Label(c.OnbConfigureBYOKBtn).OnClick(func() {
							if state.OnOpenSettings != nil {
								state.OnOpenSettings()
							}
						}).Children(func() {
							ui.Text(c.OnbConfigureBYOKBtn).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(txtCol), s.NoWrap(true))
						})
					})

					ui.Row().Style(onbFooterRow).Children(func() {
						ui.Row().Style(styleTextLinkBtn).Label(c.OnbBackBtn).OnClick(func() {
							if state.OnBack != nil {
								state.OnBack()
							}
						}).Children(func() {
							ui.Text(c.OnbBackBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
						})
						ui.Row().Style(styleTextLinkBtn).Label(c.OnbSkipProviderBtn).OnClick(func() {
							if state.OnSkipProvider != nil {
								state.OnSkipProvider()
							}
						}).Children(func() {
							ui.Text(c.OnbSkipProviderBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
						})
						ui.Spacer()
						nextStyle := styleGhostPillBtn
						nextTxt := tokInkPrimary
						if ready {
							nextStyle = stylePrimaryPillBtn
							nextTxt = s.Hex("#FFFFFF")
						}
						ui.Row().Style(nextStyle).Label(c.OnbNextBtn).OnClick(func() {
							if state.OnContinueProvider != nil {
								state.OnContinueProvider()
							} else if state.OnSkipProvider != nil {
								state.OnSkipProvider()
							}
						}).Children(func() {
							ui.Text(c.OnbNextBtn).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(nextTxt), s.NoWrap(true))
						})
					})

				case control.OnboardingStepPractice:
					renderOnboardingHero(c.OnbPracticeHeading, c.OnbPracticeBody, reduceFn)

					var completed []string
					if ptr := state.CompletedSandboxes.Get(); ptr != nil {
						completed = *ptr
					}
					ui.Column().Style(onbCenteredCard, s.Padding(s.Pad(14, 18)), s.Gap(10)).Children(func() {
						all := tutor.AllSandboxes()
						for i, sb := range all {
							spec := sb
							title := spec.TitleZH
							if lang == LangEN {
								title = spec.TitleEN
							}
							passed := slices.Contains(completed, spec.ID)
							if i > 0 {
								renderGlacierDivider()
							}
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
								renderIconTile(iconLayers, tokAccentSoft, tokAccent)
								ui.Column().Style(s.Gap(4), s.Grow(1), s.Align(s.Start)).Children(func() {
									ui.Text(title).Style(styleBodyLabel)
									renderStatusPill(func() string {
										if passed {
											return c.OnbSandboxPassed
										}
										return c.OnbSandboxPending
									}, func() statusTone {
										if passed {
											return toneOK
										}
										return toneNeutral
									})
								})
								ui.Row().Style(styleGhostPillBtn).Label(c.OnbRunSandboxBtn).OnClick(func() {
									if state.OnRunSandbox != nil {
										state.OnRunSandbox(spec.ID)
									}
								}).Children(func() {
									ui.Text(c.OnbRunSandboxBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokAccentInk), s.NoWrap(true))
								})
							})
						}
					})

					ui.Row().Style(onbFooterRow).Children(func() {
						ui.Row().Style(styleTextLinkBtn).Label(c.OnbBackBtn).OnClick(func() {
							if state.OnBack != nil {
								state.OnBack()
							}
						}).Children(func() {
							ui.Text(c.OnbBackBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
						})
						ui.Spacer()
						ui.Row().Style(stylePrimaryPillBtn).Label(c.OnbFinishBtn).OnClick(func() {
							if state.OnFinish != nil {
								state.OnFinish()
							} else {
								state.Step.Set(control.OnboardingStepComplete)
							}
						}).Children(func() {
							ui.Text(c.OnbFinishBtn).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
						})
					})

				default: // OnboardingStepComplete
					renderOnboardingHero(c.OnbFinishHeading, c.OnbFinishBody, reduceFn)

					ui.Column().Style(onbCenteredCard).Children(func() {
						renderShortcutRow(c.ShortcutVoiceLabel, []string{"Cmd / Ctrl", "Shift", "Space"})
						renderGlacierDivider()
						renderShortcutRow(c.ShortcutStopLabel, []string{"Cmd / Ctrl", "Alt", "Shift", "E"})
					})

					ui.Row().Style(onbFooterRow).Children(func() {
						ui.Row().Style(styleTextLinkBtn).Label(c.OnbResetGuideBtn).OnClick(func() {
							if state.OnResetGuide != nil {
								state.OnResetGuide()
							} else {
								state.Step.Set(control.OnboardingStepPermissions)
							}
						}).Children(func() {
							ui.Text(c.OnbResetGuideBtn).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkMuted), s.NoWrap(true))
						})
						ui.Spacer()
						ui.Row().Style(stylePrimaryPillBtn).Label(c.OnbFinishBtn).OnClick(func() {
							if state.OnFinish != nil {
								state.OnFinish()
							}
						}).Children(func() {
							ui.Text(c.OnbFinishBtn).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
						})
					})
				}

				if msg := strings.TrimSpace(state.StatusMessage.Get()); msg != "" {
					ui.Row().Style(s.MaxWidth(500), s.Padding(s.Pad(6, 14)), s.Radius(10), s.Background(tokAccentSoft)).Children(func() {
						ui.Text(msg).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokAccentInk))
					})
				}
			})
		})
	})
}
