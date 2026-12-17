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
	Lang     *ui.Signal[Language]
	Draft    *ui.Signal[string]
	OnSubmit func(text string)
	OnClose  func()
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
		Lang:  langSig,
		Draft: ui.NewSignal(""),
	}
}

// QuickInputWindowOptions creates a normal focusable lightweight prompt window.
func QuickInputWindowOptions(state *QuickInputState) mygo.WindowOptions {
	c := copyFor(state.Lang.Get())
	return mygo.WindowOptions{
		Title:          c.InputTitle,
		Width:          480,
		Height:         120,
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
		s.Gap(10),
		s.Background(s.Hex("#111827")),
	)
	quickInputActions = s.Of(
		s.Width(s.Fill),
		s.Gap(8),
		s.Align(s.Center),
	)
)

// RenderQuickInput builds the independent focusable prompt UI with reactive localization.
func RenderQuickInput(state *QuickInputState) {
	ui.Current().SetTheme(ui.DarkTheme())
	submit := func() {
		txt := strings.TrimSpace(state.Draft.Get())
		if txt == "" {
			return
		}
		state.Draft.Set("")
		if state.OnSubmit != nil {
			state.OnSubmit(txt)
		}
	}

	ui.Column().Style(quickInputShell).Children(func() {
		ui.TextInput(state.Draft).Placeholder(func() string {
			return copyFor(state.Lang.Get()).InputHint
		}).OnSubmit(submit)
		ui.Row().Style(quickInputActions).Children(func() {
			ui.Spacer()
			ui.Button(func() string {
				return copyFor(state.Lang.Get()).Cancel
			}).OnClick(func() {
				if state.OnClose != nil {
					state.OnClose()
				}
			})
			ui.PrimaryButton(func() string {
				return copyFor(state.Lang.Get()).Submit
			}).OnClick(submit)
		})
	})
}
