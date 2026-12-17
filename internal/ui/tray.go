package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"github.com/egoist/mygo"
)

// TrayCallbacks wires localized system-tray menu choices back to the UI main thread.
type TrayCallbacks struct {
	OnShowLiveBar    func()
	OnHideLiveBar    func()
	OnStartLive      func()
	OnTogglePTT      func()
	OnInterrupt      func()
	OnStopSession    func()
	OnOpenSettings   func()
	OnOpenOnboarding func()
	OnOpenReplay     func()
	OnQuit           func()
}

// GenerateTrayIconPNG procedurally draws a Clean-Room original 32x32 Retina (16x16pt @2x)
// monochrome template PNG icon (compass guidance ring + pointer arrow) suitable for
// MyGo TrayOptions{IconIsTemplate: true} on macOS light/dark menu bars and Windows taskbars.
func GenerateTrayIconPNG() ([]byte, error) {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	cx, cy := 15.5, 15.5
	outerR := 12.5
	innerR := 9.2

	// Anti-aliased guidance ring with a clean open notch at bottom-right.
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Hypot(dx, dy)
			alpha := 0.0
			if dist <= outerR+0.5 && dist >= innerR-0.5 {
				// Leave a small clean notch in the bottom-right quadrant for the pointer cue.
				angle := math.Atan2(dy, dx)
				if !(angle > 0.35 && angle < 1.25) {
					aOuter := clamp01(outerR + 0.5 - dist)
					aInner := clamp01(dist - (innerR - 0.5))
					alpha = math.Min(aOuter, aInner)
				}
			}
			// Crisp center guidance dot (radius 3.4).
			if dist <= 3.9 {
				dotA := clamp01(3.9 - dist)
				if dotA > alpha {
					alpha = dotA
				}
			}
			// Small bottom-right pointer diamond around (23.5, 23.5).
			pd := math.Abs(float64(x)-23.5) + math.Abs(float64(y)-23.5)
			if pd <= 4.2 {
				ptrA := clamp01(4.2 - pd)
				if ptrA > alpha {
					alpha = ptrA
				}
			}
			if alpha > 0 {
				img.SetNRGBA(x, y, color.NRGBA{
					R: 0,
					G: 0,
					B: 0,
					A: uint8(math.Round(alpha * 255)),
				})
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// BuildTrayMenu constructs the localized native menu attached to Dive Makeup's system tray icon.
func BuildTrayMenu(lang Language, cb TrayCallbacks) *mygo.Menu {
	c := copyFor(lang)
	return mygo.NewMenu([]*mygo.MenuItem{
		{
			ID:    "show_livebar",
			Label: c.TrayShowLiveBar,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnShowLiveBar != nil {
					cb.OnShowLiveBar()
				}
			},
		},
		{
			ID:    "hide_livebar",
			Label: c.TrayHideLiveBar,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnHideLiveBar != nil {
					cb.OnHideLiveBar()
				}
			},
		},
		{
			ID:    "start_live",
			Label: c.TrayStartLive,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnStartLive != nil {
					cb.OnStartLive()
				}
			},
		},
		{
			ID:    "toggle_ptt",
			Label: c.TrayTogglePTT,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnTogglePTT != nil {
					cb.OnTogglePTT()
				}
			},
		},
		{
			ID:    "interrupt_reply",
			Label: c.TrayInterrupt,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnInterrupt != nil {
					cb.OnInterrupt()
				}
			},
		},
		{
			ID:    "stop_session",
			Label: c.TrayStopSession,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnStopSession != nil {
					cb.OnStopSession()
				}
			},
		},
		{Type: mygo.MenuItemSeparator},
		{
			ID:    "open_settings",
			Label: c.TrayOpenSettings,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenSettings != nil {
					cb.OnOpenSettings()
				}
			},
		},
		{
			ID:    "open_onboarding",
			Label: c.TrayOpenOnboarding,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenOnboarding != nil {
					cb.OnOpenOnboarding()
				}
			},
		},
		{
			ID:    "open_replay",
			Label: c.TrayOpenReplay,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnOpenReplay != nil {
					cb.OnOpenReplay()
				}
			},
		},
		{Type: mygo.MenuItemSeparator},
		{
			ID:    "quit",
			Label: c.TrayQuit,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if cb.OnQuit != nil {
					cb.OnQuit()
				}
			},
		},
	})
}

// SetupTray initializes the Dive Makeup system tray icon using a Retina 32x32 template PNG and
// registers an OnAppearanceChange handler to re-apply the template icon cleanly when OS theme flips.
func SetupTray(lang Language, cb TrayCallbacks) (*mygo.Tray, error) {
	iconPNG, err := GenerateTrayIconPNG()
	if err != nil {
		return nil, err
	}
	c := copyFor(lang)
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "com.webcasa.divemakeup.tray",
		Icon:           iconPNG,
		IconIsTemplate: true,
		ToolTip:        c.TrayTooltip,
		Menu:           BuildTrayMenu(lang, cb),
	})
	if err != nil {
		return nil, err
	}
	tray.OnAppearanceChange(func() {
		_ = tray.SetIcon(iconPNG, true)
	})
	return tray, nil
}
