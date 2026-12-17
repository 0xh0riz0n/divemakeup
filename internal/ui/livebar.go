package ui

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/control"
)

// LiveBarState holds reactive Signals for the permanently non-focus-stealing LiveBar capsule.
// All Signal mutations MUST occur on the LiveBar UI thread (marshal background events via UIDispatcher).
type LiveBarState struct {
	Lang                *ui.Signal[Language]
	Listening           *ui.Signal[bool]
	SingleWin           *ui.Signal[bool]
	StatusText          *ui.Signal[string]
	Phase               *ui.Signal[control.SessionPhase]
	Epoch               *ui.Signal[uint64]
	ActiveIssue         *ui.Signal[*control.Issue]
	LauncherConnected   *ui.Signal[bool]
	ExecMode            *ui.Signal[bool]
	ConsentPending      *ui.Signal[bool]
	ExecStatusHint      *ui.Signal[string]
	OnTogglePTT         func(listening bool)
	OnAbortPTT          func() // Invoked when LiveBar Hold-to-Talk is aborted (Stop/blur/epoch revoke) so PTT never commits.
	OnOpenInput         func()
	OnStartLive         func() // Explicitly starts a real desktop Tutor session using configured BYOK/displays (Pi P1-3).
	OnOpenSetting       func()
	OnOpenGuide         func()
	OnOpenReplay        func()
	OnConfirmEnableExec func() // Invoked ONLY after explicit two-step in-UI consent banner confirmation (ADR-0004).
	OnDisableExec       func()
	OnLangChange        func(lang Language)
	OnInterrupt         func() // Pauses/interrupts current reply while keeping session alive.
	OnStop              func() // Authoritative EndSession stop.
	OnIssueAction       func(action control.IssueActionKind)
	OnContext           func(ctx *ui.Context)
}

// NewLiveBarState constructs initial LiveBar state in conservative read-only Tutor mode.
func NewLiveBarState(lang Language, initialEpoch uint64) *LiveBarState {
	return NewLiveBarStateWithLang(ui.NewSignal(lang), initialEpoch)
}

// NewLiveBarStateWithLang creates a LiveBarState sharing an externally owned language Signal
// so LiveBar, QuickInput, Settings, and Onboarding remain localized in lockstep.
func NewLiveBarStateWithLang(langSig *ui.Signal[Language], initialEpoch uint64) *LiveBarState {
	if langSig == nil {
		langSig = ui.NewSignal(LangZH)
	}
	c := copyFor(langSig.Get())
	return &LiveBarState{
		Lang:              langSig,
		Listening:         ui.NewSignal(false),
		SingleWin:         ui.NewSignal(false),
		StatusText:        ui.NewSignal(c.ModeTutor),
		Phase:             ui.NewSignal(control.SessionPhaseActive),
		Epoch:             ui.NewSignal(initialEpoch),
		ActiveIssue:       ui.NewSignal[*control.Issue](nil),
		LauncherConnected: ui.NewSignal(false),
		ExecMode:          ui.NewSignal(false),
		ConsentPending:    ui.NewSignal(false),
		ExecStatusHint:    ui.NewSignal(""),
	}
}

// PhaseStatusText computes the localized LiveBar status text for phase so language switches
// NEVER overwrite SafetyPaused/Stopped status back to ModeTutor (Pi P2-9).
func PhaseStatusText(lang Language, phase control.SessionPhase) string {
	c := copyFor(lang)
	switch phase {
	case control.SessionPhasePaused:
		return c.ModePaused
	case control.SessionPhaseStoppedForSafety:
		return c.ModeSafetyStop
	case control.SessionPhaseStopped:
		return c.ModeStopped
	default:
		return c.ModeTutor
	}
}

// SetPhase updates Phase and StatusText together on the UI thread.
func (st *LiveBarState) SetPhase(phase control.SessionPhase) {
	st.Phase.Set(phase)
	st.StatusText.Set(st.effectiveStatusText(st.Lang.Get(), phase))
}

func (st *LiveBarState) effectiveStatusText(lang Language, phase control.SessionPhase) string {
	if st.ExecMode != nil && st.ExecMode.Get() && (phase == control.SessionPhaseActive || phase == "") {
		return copyFor(lang).ModeExec
	}
	return PhaseStatusText(lang, phase)
}

// SetExecMode updates ExecMode and refreshes StatusText cleanly on the UI thread.
func (st *LiveBarState) SetExecMode(enabled bool, hint string) {
	st.ExecMode.Set(enabled)
	st.ConsentPending.Set(false)
	st.ExecStatusHint.Set(hint)
	st.StatusText.Set(st.effectiveStatusText(st.Lang.Get(), st.Phase.Get()))
}

// SetListening updates the PTT listening state on normal user press/release on the UI thread
// and notifies OnTogglePTT (false on normal release commits a PTT turn).
func (st *LiveBarState) SetListening(listening bool) {
	if st.Listening.Get() == listening {
		return
	}
	st.Listening.Set(listening)
	if st.OnTogglePTT != nil {
		st.OnTogglePTT(listening)
	}
}

// AbortListening cancels active PTT capture without triggering OnTogglePTT(false) turn commit,
// invoking OnAbortPTT so Stop/blur/epoch revocation can never submit a paid model request.
func (st *LiveBarState) AbortListening() {
	if !st.Listening.Get() {
		return
	}
	st.Listening.Set(false)
	if st.OnAbortPTT != nil {
		st.OnAbortPTT()
	}
}

// SetIssue updates the active structured Issue banner on the UI thread.
func (st *LiveBarState) SetIssue(iss *control.Issue) {
	if iss == nil {
		st.ActiveIssue.Set(nil)
		return
	}
	cp := *iss
	st.ActiveIssue.Set(&cp)
}

// LiveBarWindowOptions returns upstream MyGo v1.0.0-beta.13 options for a permanently
// non-focusing floating panel capsule. It uses DisableFocus + Panel (NOT fork-only fields).
func LiveBarWindowOptions(state *LiveBarState) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:          "Dive Makeup LiveBar",
		Width:          700,
		Height:         176,
		UseContentSize: true,
		Frameless:      true,
		Transparent:    true,
		DisableShadow:  true,
		AlwaysOnTop:    true,
		SkipTaskbar:    true,
		DisableResize:  true,
		DisableFocus:   true,
		Panel:          true,
		Content:        ui.View(func() { RenderLiveBar(state) }),
	}
}

var (
	liveBarContainer = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Gap(4),
		s.Background(s.Transparent),
	)
	liveBarShell = s.Of(
		s.Width(s.Fill),
		s.Height(46),
		s.Padding(s.Pad(6, 12)),
		s.Gap(6),
		s.Align(s.Center),
		s.Background(s.RGBA(18, 22, 32, 0.92)),
		s.Radius(23),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(255, 255, 255, 0.16)),
	)
	liveBarSecondaryRow = s.Of(
		s.Width(s.Fill),
		s.Height(38),
		s.Padding(s.Pad(4, 12)),
		s.Gap(6),
		s.Align(s.Center),
		s.Background(s.RGBA(18, 22, 32, 0.84)),
		s.Radius(14),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(255, 255, 255, 0.10)),
	)
	orbBase = s.Of(
		s.Width(16),
		s.Height(16),
		s.Radius(8),
	)
	liveBarStatus = s.Of(
		s.FontSize(13),
		s.TextColor(s.Hex("#F3F4F6")),
	)
	issueBannerBox = s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(8, 12)),
		s.Gap(8),
		s.Align(s.Center),
		s.Background(s.RGBA(30, 41, 59, 0.96)),
		s.Radius(14),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(245, 158, 11, 0.65)),
	)
	issueTitleStyle = s.Of(
		s.FontSize(12),
		s.TextColor(s.Hex("#FEF3C7")),
	)
)

// RenderLiveBar builds the fine-grained Signals-driven native GPU capsule UI with split
// Interrupt (pause reply) and Stop (end session) buttons plus an actionable Issue banner.
func RenderLiveBar(state *LiveBarState) {
	ctx := ui.Current()
	applyTransparentRoot(ctx, true)
	if state.OnContext != nil {
		state.OnContext(ctx)
	}

	ui.Column().Style(liveBarContainer).Children(func() {
		ui.Row().Style(liveBarShell).Children(func() {
			ui.Box().Style(orbBase, s.Background(func() s.Color {
				if state.Listening.Get() {
					return s.Hex("#10B981")
				}
				if iss := state.ActiveIssue.Get(); iss != nil && iss.Severity == control.IssueSeverityCritical {
					return s.Hex("#EF4444")
				}
				if state.ExecMode.Get() {
					return s.Hex("#F59E0B")
				}
				return s.Hex("#3B82F6")
			}))
			ui.Text(state.StatusText).Style(liveBarStatus)
			ui.Spacer()

			// True hold-to-talk using OnPointer so PointerCancel (blur/drag-cancel/window-hide)
			// aborts via AbortListening instead of firing OnPress(false) -> OnTogglePTT(false) commit.
			ui.PrimaryButton(func() string {
				c := copyFor(state.Lang.Get())
				if state.Listening.Get() {
					return c.PTTListening
				}
				return c.PTTIdle
			}).OnPointer(func(ev ui.PointerEvent) {
				switch ev.Kind {
				case ui.PointerPress:
					if ev.Button == 0 {
						state.SetListening(true)
					}
				case ui.PointerRelease:
					if ev.Button == 0 && state.Listening.Get() {
						state.SetListening(false)
					}
				case ui.PointerCancel:
					state.AbortListening()
				}
			})

			// Single-window capture is fail-closed unsupported in M1; keep honest disabled state
			// so the UI can never claim single-window sharing while uploading full display frames.
			ui.Button(func() string {
				return copyFor(state.Lang.Get()).ScopeSingleWinSoon
			}).Disabled(true)

			ui.Button(func() string {
				return copyFor(state.Lang.Get()).OpenInput
			}).OnClick(func() {
				if state.OnOpenInput != nil {
					state.OnOpenInput()
				}
			})

			ui.Button(func() string {
				return copyFor(state.Lang.Get()).SwitchLang
			}).OnClick(func() {
				var next Language
				if state.Lang.Get() == LangZH {
					next = LangEN
				} else {
					next = LangZH
				}
				state.Lang.Set(next)
				state.StatusText.Set(state.effectiveStatusText(next, state.Phase.Get()))
				if state.OnLangChange != nil {
					state.OnLangChange(next)
				}
			})

			ui.Button(func() string {
				return copyFor(state.Lang.Get()).Stop
			}).OnClick(func() {
				state.AbortListening()
				if state.OnStop != nil {
					state.OnStop()
				}
			})
		})

		ui.Row().Style(liveBarSecondaryRow).Children(func() {
			ui.Button(func() string {
				return copyFor(state.Lang.Get()).StartLive
			}).OnClick(func() {
				if state.OnStartLive != nil {
					state.OnStartLive()
				}
			})

			ui.Button(func() string {
				return copyFor(state.Lang.Get()).Interrupt
			}).OnClick(func() {
				state.AbortListening()
				if state.OnInterrupt != nil {
					state.OnInterrupt()
				}
			})

			ui.Button(func() string {
				return copyFor(state.Lang.Get()).OpenSettings
			}).OnClick(func() {
				if state.OnOpenSetting != nil {
					state.OnOpenSetting()
				}
			})

			ui.Button(func() string {
				return copyFor(state.Lang.Get()).OpenOnboarding
			}).OnClick(func() {
				if state.OnOpenGuide != nil {
					state.OnOpenGuide()
				}
			})

			ui.Button(func() string {
				return copyFor(state.Lang.Get()).OpenReplay
			}).OnClick(func() {
				if state.OnOpenReplay != nil {
					state.OnOpenReplay()
				}
			})

			ui.Show(func() bool { return state.LauncherConnected.Get() }, func() {
				ui.Button(func() string {
					c := copyFor(state.Lang.Get())
					if state.ExecMode.Get() {
						return c.SwitchToTutor
					}
					return c.SwitchToExec
				}).OnClick(func() {
					if state.ExecMode.Get() {
						state.ConsentPending.Set(false)
						if state.OnDisableExec != nil {
							state.OnDisableExec()
						}
						return
					}
					state.ConsentPending.Set(true)
				})
			})
			ui.Spacer()
		})

		ui.Dynamic(func() {
			if !state.ConsentPending.Get() || state.ExecMode.Get() {
				return
			}
			c := copyFor(state.Lang.Get())
			ui.Row().Style(issueBannerBox).Children(func() {
				ui.Text(c.ExecConsentPrompt).Style(issueTitleStyle)
				ui.Spacer()
				ui.Button(c.ExecConsentCancel).OnClick(func() {
					state.ConsentPending.Set(false)
				})
				ui.PrimaryButton(c.ExecConsentConfirm).OnClick(func() {
					state.ConsentPending.Set(false)
					if state.OnConfirmEnableExec != nil {
						state.OnConfirmEnableExec()
					}
				})
			})
		})

		ui.Dynamic(func() {
			hint := state.ExecStatusHint.Get()
			if hint == "" || state.ConsentPending.Get() {
				return
			}
			ui.Row().Style(issueBannerBox).Children(func() {
				ui.Text(hint).Style(issueTitleStyle)
				ui.Spacer()
				ui.Button(copyFor(state.Lang.Get()).Cancel).OnClick(func() {
					state.ExecStatusHint.Set("")
				})
			})
		})

		ui.Dynamic(func() {
			iss := state.ActiveIssue.Get()
			if iss == nil {
				return
			}
			langStr := string(state.Lang.Get())
			ui.Row().Style(issueBannerBox).Children(func() {
				ui.Text(iss.Title(langStr)).Style(issueTitleStyle)
				ui.Spacer()
				for _, act := range iss.Actions {
					action := act
					if action.Primary {
						ui.PrimaryButton(action.Label(langStr)).OnClick(func() {
							if state.OnIssueAction != nil {
								state.OnIssueAction(action.Kind)
							}
						})
					} else {
						ui.Button(action.Label(langStr)).OnClick(func() {
							if state.OnIssueAction != nil {
								state.OnIssueAction(action.Kind)
							}
						})
					}
				}
			})
		})
	})
}
