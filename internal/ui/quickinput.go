package ui

import (
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// QuickInputState drives the separate, focusable text entry window so LiveBar itself
// never needs to toggle keyboard focus behavior at runtime.
type QuickInputState struct {
	Lang      *ui.Signal[Language]
	Draft     *ui.Signal[string]
	ErrorText *ui.Signal[string]
	OnSubmit  func(text string)
	OnClose   func()
	OnContext func(ctx *ui.Context)
}

// NewQuickInputState initializes a fresh input window state.
func NewQuickInputState(lang Language) *QuickInputState {
	return NewQuickInputStateWithLang(ui.NewSignal(lang))
}

// NewQuickInputStateWithLang initializes a QuickInputState sharing the app-wide language Signal.
func NewQuickInputStateWithLang(langSig *ui.Signal[Language]) *QuickInputState {
	if langSig == nil {
		langSig = ui.NewSignal(LangZH)
	}
	return &QuickInputState{
		Lang:      langSig,
		Draft:     ui.NewSignal(""),
		ErrorText: ui.NewSignal(""),
	}
}

// QuickInputWindowOptions creates a normal focusable lightweight prompt window.
func QuickInputWindowOptions(state *QuickInputState) mygo.WindowOptions {
	c := copyFor(state.Lang.Get())
	return mygo.WindowOptions{
		Title:          c.InputTitle,
		Width:          500,
		Height:         138,
		UseContentSize: true,
		AlwaysOnTop:    true,
		SkipTaskbar:    true,
		DisableResize:  true,
		Hidden:         true,
		Content:        ui.View(func() { RenderQuickInput(state) }),
	}
}

var (
	quickInputShell = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(14),
		s.Gap(8),
		s.Background(s.Hex("#111827")),
	)
	quickInputActions = s.Of(
		s.Width(s.Fill),
		s.Gap(8),
		s.Align(s.Center),
	)
	quickInputErr = s.Of(
		s.FontSize(11),
		s.TextColor(s.Hex("#FCA5A5")),
	)
)

// RenderQuickInput builds the independent focusable prompt UI with AutoFocus, Escape-to-close,
// and visible error feedback (Audit P0-7, P2-1).
func RenderQuickInput(state *QuickInputState) {
	ctx := ui.Current()
	ctx.SetTheme(ui.DarkTheme())
	if state.OnContext != nil {
		state.OnContext(ctx)
	}

	submit := func() {
		txt := strings.TrimSpace(state.Draft.Get())
		if txt == "" {
			return
		}
		if state.ErrorText != nil {
			state.ErrorText.Set("")
		}
		state.Draft.Set("")
		if state.OnSubmit != nil {
			state.OnSubmit(txt)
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

	ui.Column().Style(quickInputShell).OnKey(func(k ui.KeyEvent) bool {
		if k.Key == ui.KeyEscape {
			closeWin()
			return true
		}
		return false
	}).Children(func() {
		ui.TextInput(state.Draft).Placeholder(func() string {
			return copyFor(state.Lang.Get()).InputHint
		}).OnSubmit(submit).AutoFocus().OnKey(func(k ui.KeyEvent) bool {
			if k.Key == ui.KeyEscape {
				closeWin()
				return true
			}
			return false
		})
		ui.Dynamic(func() {
			if state.ErrorText == nil {
				return
			}
			if msg := strings.TrimSpace(state.ErrorText.Get()); msg != "" {
				ui.Text(msg).Style(quickInputErr)
			}
		})
		ui.Row().Style(quickInputActions).Children(func() {
			ui.Spacer()
			ui.Button(func() string {
				return copyFor(state.Lang.Get()).Cancel
			}).OnClick(closeWin)
			ui.PrimaryButton(func() string {
				return copyFor(state.Lang.Get()).Submit
			}).OnClick(submit)
		})
	})
}
