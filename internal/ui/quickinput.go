package ui

import (
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// QuickInputState holds reactive state for the Spotlight-style floating QuickInput command bar.
type QuickInputState struct {
	Lang      *ui.Signal[Language]
	Theme     *ui.Signal[ThemeMode]
	Draft     *ui.Signal[string]
	ErrorText *ui.Signal[string]
	OnSubmit  func(text string)
	OnClose   func()
	OnContext func(ctx *ui.Context)
}

// NewQuickInputState initializes QuickInputState with its own language signal.
func NewQuickInputState(lang Language) *QuickInputState {
	return NewQuickInputStateWithLang(ui.NewSignal(lang))
}

// NewQuickInputStateWithLang creates QuickInputState sharing the application language Signal.
func NewQuickInputStateWithLang(langSig *ui.Signal[Language]) *QuickInputState {
	if langSig == nil {
		langSig = ui.NewSignal(LangZH)
	}
	return &QuickInputState{
		Lang:      langSig,
		Theme:     ui.NewSignal(ThemeLight),
		Draft:     ui.NewSignal(""),
		ErrorText: ui.NewSignal(""),
	}
}

// QuickInputWindowOptions configures the frameless Spotlight-style Liquid Glass QuickInput bar.
// Note: Focusable (DisableFocus=false) ONLY while explicitly opened by the user; caller MUST
// apply win.SetContentProtection(true) immediately after creation.
func QuickInputWindowOptions(state *QuickInputState) mygo.WindowOptions {
	title := copyFor(state.Lang.Get()).InputTitle
	return mygo.WindowOptions{
		Title:          title,
		Width:          540,
		Height:         108,
		UseContentSize: true,
		Frameless:      true,
		Transparent:    true,
		DisableShadow:  true,
		AlwaysOnTop:    true,
		SkipTaskbar:    true,
		Hidden:         true,
		DisableResize:  true,
		Content:        ui.View(func() { RenderQuickInput(state) }),
	}
}

var (
	quickInputOuter = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(s.Pad(10, 12)),
		s.Gap(6),
		s.Background(s.Transparent),
	)
	quickInputGlassBar = s.Of(
		s.Width(s.Fill),
		s.Height(56),
		s.Padding(s.Pad(0, 14)),
		s.Gap(10),
		s.Align(s.Center),
		s.Radius(16),
		s.Background(tokGlassSurface),
		s.BorderWidth(1.5),
		s.BorderColor(s.LightDark(s.RGBA(14, 165, 233, 0.55), s.RGBA(56, 189, 248, 0.55))),
		s.Shadow(shadowFloating, shadowGlassRim),
	)
	quickInputFieldStyle = s.Of(
		s.Grow(1),
		s.Padding(s.Pad(4, 6)),
		s.Background(s.Transparent),
		s.BorderWidth(0),
		s.FontSize(14),
		s.TextColor(tokInkPrimary),
		s.PlaceholderColor(tokInkMuted),
	)
	quickInputSendBtn = s.Of(
		s.Width(34),
		s.Height(34),
		s.Radius(10),
		s.Align(s.Center),
		s.Justify(s.Center),
		ui.GradientFill(gradPrimaryPill),
		s.Shadow(shadowPrimaryBtn),
		s.Cursor(s.CursorPointer),
		s.Hover(ui.GradientFill(gradPrimaryPillHover)),
		s.Pressed(s.Scale(0.95)),
	)
	quickInputErrPill = s.Of(
		s.Padding(s.Pad(4, 12)),
		s.Radius(10),
		s.Background(tokStatusDangerBg),
		s.BorderWidth(1),
		s.BorderColor(s.LightDark(s.Hex("#FECACA"), s.RGBA(248, 113, 113, 0.35))),
		s.FontSize(12),
		s.FontWeight(s.Medium),
		s.TextColor(tokStatusDangerFg),
	)
)

// RenderQuickInput builds the luminous Spotlight-grade Liquid Glass quick prompt input bar.
func RenderQuickInput(state *QuickInputState) {
	ctx := ui.Current()
	mode := ThemeLight
	if state.Theme != nil {
		mode = state.Theme.Peek()
	}
	applyGlacierTheme(ctx, mode, true)
	if state.Theme != nil {
		ui.Watch(func() ThemeMode { return state.Theme.Get() }, func(next, _ ThemeMode) {
			applyGlacierTheme(ctx, next, true)
		})
	}
	if state.OnContext != nil {
		state.OnContext(ctx)
	}

	submit := func() {
		raw := strings.TrimSpace(state.Draft.Get())
		if raw == "" {
			return
		}
		if state.ErrorText != nil {
			state.ErrorText.Set("")
		}
		state.Draft.Set("")
		if state.OnSubmit != nil {
			state.OnSubmit(raw)
		}
	}
	closeWin := func() {
		if state.ErrorText != nil {
			state.ErrorText.Set("")
		}
		if state.OnClose != nil {
			state.OnClose()
		}
	}

	ui.Column().Style(quickInputOuter).OnKey(func(k ui.KeyEvent) bool {
		if k.Key == ui.KeyEscape {
			closeWin()
			return true
		}
		return false
	}).Children(func() {
		ui.Row().Style(quickInputGlassBar).Material(glacierGlassMaterial(true)).Children(func() {
			ui.Icon(iconSparkles).Style(s.Width(18), s.Height(18), s.TextColor(tokAccent), s.NoShrink(true))
			ui.TextInput(state.Draft).Placeholder(func() string {
				return copyFor(state.Lang.Get()).InputHint
			}).OnSubmit(submit).Style(quickInputFieldStyle).AutoFocus().OnKey(func(k ui.KeyEvent) bool {
				if k.Key == ui.KeyEscape {
					closeWin()
					return true
				}
				return false
			})
			ui.Box().Style(quickInputSendBtn).Label(func() string {
				return copyFor(state.Lang.Get()).Submit
			}).OnClick(submit).Children(func() {
				ui.Icon(iconCornerEnter).Style(s.Width(15), s.Height(15), s.TextColor(s.Hex("#FFFFFF")))
			})
			ui.Box().Style(styleKeycap, s.Cursor(s.CursorPointer)).Label(func() string {
				return copyFor(state.Lang.Get()).Cancel
			}).OnClick(closeWin).Children(func() {
				ui.Text("Esc").Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(tokInkSecondary))
			})
		})

		ui.Dynamic(func() {
			if state.ErrorText == nil {
				return
			}
			if msg := strings.TrimSpace(state.ErrorText.Get()); msg != "" {
				ui.Row().Style(s.Width(s.Fill), s.Padding(s.Pad(0, 6))).Children(func() {
					ui.Text(msg).Style(quickInputErrPill)
				})
			}
		})
	})
}
