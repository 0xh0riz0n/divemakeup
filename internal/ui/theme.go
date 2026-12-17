package ui

import (
	"strings"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ThemeMode selects the Glacier Ceramic surface polarity.
type ThemeMode string

const (
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
	ThemeSystem ThemeMode = "system"
)

// NormalizeThemeMode maps persisted or CLI strings cleanly to light (default), dark, or system.
func NormalizeThemeMode(raw string) ThemeMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "dark":
		return ThemeDark
	case "system":
		return ThemeSystem
	default:
		return ThemeLight
	}
}

// GlacierLightTheme returns Dive Makeup's flagship luminous ceramic light theme.
func GlacierLightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Dark = false
	t.Background = s.Hex("#F4F8FD")
	t.Surface = s.Hex("#FFFFFF")
	t.SurfaceHover = s.Hex("#F1F6FC")
	t.SurfacePressed = s.Hex("#E6EFF9")
	t.Border = s.Hex("#DCE6F2")
	t.BorderStrong = s.Hex("#B8CCE3")
	t.Text = s.Hex("#0F172A")
	t.TextMuted = s.Hex("#64748B")
	t.Accent = s.Hex("#0284C7")
	t.AccentHover = s.Hex("#0369A1")
	t.AccentPressed = s.Hex("#075985")
	t.AccentText = s.Hex("#FFFFFF")
	t.InactiveAccent = s.Hex("#64748B")
	t.Danger = s.Hex("#DC2626")
	t.Warning = s.Hex("#D97706")
	t.Success = s.Hex("#059669")
	t.Selection = s.RGBA(14, 165, 233, 0.22)
	t.Focus = s.Hex("#38BDF8")
	t.FocusRingWidth = 2
	t.FocusRingOffset = 1
	t.Scrollbar = s.RGBA(100, 116, 139, 0.34)
	t.ScrollbarWidth = 6
	t.Radius = 10
	t.FontSize = 14
	return t
}

// GlacierDarkTheme returns the optional deep glacier slate theme for users who opt into dark mode.
func GlacierDarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Dark = true
	t.Background = s.Hex("#0B1220")
	t.Surface = s.Hex("#162033")
	t.SurfaceHover = s.Hex("#1E2C44")
	t.SurfacePressed = s.Hex("#263754")
	t.Border = s.Hex("#243247")
	t.BorderStrong = s.Hex("#364A66")
	t.Text = s.Hex("#F8FAFC")
	t.TextMuted = s.Hex("#94A3B8")
	t.Accent = s.Hex("#38BDF8")
	t.AccentHover = s.Hex("#0EA5E9")
	t.AccentPressed = s.Hex("#0284C7")
	t.AccentText = s.Hex("#0B1220")
	t.InactiveAccent = s.Hex("#64748B")
	t.Danger = s.Hex("#F87171")
	t.Warning = s.Hex("#FBBF24")
	t.Success = s.Hex("#34D399")
	t.Selection = s.RGBA(56, 189, 248, 0.28)
	t.Focus = s.Hex("#38BDF8")
	t.FocusRingWidth = 2
	t.FocusRingOffset = 1
	t.Scrollbar = s.RGBA(148, 163, 184, 0.32)
	t.ScrollbarWidth = 6
	t.Radius = 10
	t.FontSize = 14
	return t
}

// applyGlacierTheme installs the selected Glacier theme onto ctx, preserving a fully transparent
// root background for floating Liquid Glass windows (LiveBar / QuickInput) when transparent==true.
func applyGlacierTheme(ctx *ui.Context, mode ThemeMode, transparent bool) {
	if ctx == nil {
		return
	}
	light := GlacierLightTheme()
	dark := GlacierDarkTheme()
	if transparent {
		light.Background = s.Transparent
		dark.Background = s.Transparent
	}
	switch mode {
	case ThemeDark:
		ctx.SetTheme(dark)
	case ThemeSystem:
		ctx.SetThemes(light, dark)
	default:
		ctx.SetTheme(light)
	}
}

// Semantic adaptive colors resolved dynamically against active Light/Dark theme.
var (
	tokCanvas         = s.LightDark(s.Hex("#F4F8FD"), s.Hex("#0B1220"))
	tokSidebar        = s.LightDark(s.Hex("#EBF2FA"), s.Hex("#0F172A"))
	tokSurface        = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#162033"))
	tokSurfaceSubtle  = s.LightDark(s.Hex("#F1F6FC"), s.Hex("#1E293B"))
	tokSurfaceHover   = s.LightDark(s.Hex("#E8F1FA"), s.Hex("#25344D"))
	tokBorder         = s.LightDark(s.Hex("#DCE6F2"), s.Hex("#243247"))
	tokBorderDivider  = s.LightDark(s.Hex("#EDF2F8"), s.Hex("#1E2C42"))
	tokInkPrimary     = s.LightDark(s.Hex("#0F172A"), s.Hex("#F8FAFC"))
	tokInkSecondary   = s.LightDark(s.Hex("#475569"), s.Hex("#CBD5E1"))
	tokInkMuted       = s.LightDark(s.Hex("#64748B"), s.Hex("#94A3B8"))
	tokAccent         = s.LightDark(s.Hex("#0284C7"), s.Hex("#38BDF8"))
	tokAccentStrong   = s.LightDark(s.Hex("#2563EB"), s.Hex("#60A5FA"))
	tokAccentSoft     = s.LightDark(s.Hex("#E0F2FE"), s.RGBA(56, 189, 248, 0.16))
	tokAccentInk      = s.LightDark(s.Hex("#0369A1"), s.Hex("#7DD3FC"))
	tokStatusOKBg     = s.LightDark(s.Hex("#ECFDF5"), s.RGBA(16, 185, 129, 0.16))
	tokStatusOKFg     = s.LightDark(s.Hex("#059669"), s.Hex("#34D399"))
	tokStatusWarnBg   = s.LightDark(s.Hex("#FFFBEB"), s.RGBA(245, 158, 11, 0.16))
	tokStatusWarnFg   = s.LightDark(s.Hex("#D97706"), s.Hex("#FBBF24"))
	tokStatusDangerBg = s.LightDark(s.Hex("#FEF2F2"), s.RGBA(239, 68, 68, 0.16))
	tokStatusDangerFg = s.LightDark(s.Hex("#DC2626"), s.Hex("#F87171"))
	tokGlassSurface   = s.LightDark(s.RGBA(252, 254, 255, 0.92), s.RGBA(17, 25, 40, 0.88))
	tokGlassTint      = s.LightDark(s.RGBA(255, 255, 255, 0.88), s.RGBA(15, 23, 42, 0.78))
	tokGlassRim       = s.LightDark(s.RGBA(255, 255, 255, 0.96), s.RGBA(148, 163, 184, 0.24))
	tokGlassOuterRim  = s.LightDark(s.RGBA(148, 163, 184, 0.28), s.RGBA(56, 189, 248, 0.28))
)

// Package-level gradients (created once per MyGo ui.Gradient identity recommendation).
var (
	gradPrimaryPill = &ui.LinearGradient{
		From:  s.Hex("#0EA5E9"),
		To:    s.Hex("#2563EB"),
		Angle: 135,
		Oklab: true,
	}
	gradPrimaryPillHover = &ui.LinearGradient{
		From:  s.Hex("#0284C7"),
		To:    s.Hex("#1D4ED8"),
		Angle: 135,
		Oklab: true,
	}
	gradMonitorSelected = &ui.LinearGradient{
		From:  s.Hex("#E0F2FE"),
		To:    s.Hex("#BAE6FD"),
		Angle: 155,
		Oklab: true,
	}
	gradMonitorNeutral = &ui.LinearGradient{
		From:  s.Hex("#F1F5F9"),
		To:    s.Hex("#E2E8F0"),
		Angle: 155,
		Oklab: true,
	}
)

// Shared shadow elevation tokens.
var (
	shadowCard = s.BoxShadow{
		X: 0, Y: 2, Blur: 10, Spread: 0,
		Color: s.LightDark(s.RGBA(15, 23, 42, 0.05), s.RGBA(0, 0, 0, 0.30)),
	}
	shadowFloating = s.BoxShadow{
		X: 0, Y: 8, Blur: 24, Spread: -2,
		Color: s.LightDark(s.RGBA(15, 23, 42, 0.11), s.RGBA(0, 0, 0, 0.48)),
	}
	shadowGlassRim = s.BoxShadow{
		X: 0, Y: 1, Blur: 0, Spread: 0,
		Color: tokGlassRim,
		Inset: true,
	}
	shadowPrimaryBtn = s.BoxShadow{
		X: 0, Y: 3, Blur: 10, Spread: -1,
		Color: s.RGBA(37, 99, 235, 0.28),
	}
)

// Shared typography & structural styles (strict 3-tier scale: 20px / 13px / 14px).
var (
	stylePageTitle = s.Of(
		s.FontSize(20),
		s.FontWeight(s.Semibold),
		s.TextColor(tokInkPrimary),
		s.LetterSpacing(-0.3),
	)
	styleSectionTitle = s.Of(
		s.FontSize(13),
		s.FontWeight(s.Semibold),
		s.TextColor(tokInkSecondary),
	)
	styleBodyLabel = s.Of(
		s.FontSize(14),
		s.FontWeight(s.Medium),
		s.TextColor(tokInkPrimary),
	)
	styleBodySub = s.Of(
		s.FontSize(13),
		s.TextColor(tokInkSecondary),
	)
	styleMutedCaption = s.Of(
		s.FontSize(12),
		s.TextColor(tokInkMuted),
	)
	styleCard = s.Of(
		s.Width(s.Fill),
		s.Padding(s.Pad(16, 20)),
		s.Gap(12),
		s.Background(tokSurface),
		s.Radius(14),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.Shadow(shadowCard),
	)
	styleHairline = s.Of(
		s.Width(s.Fill),
		s.Height(1),
		s.Background(tokBorderDivider),
	)
	stylePrimaryPillBtn = s.Of(
		s.Padding(s.Pad(8, 18)),
		s.Gap(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(999),
		ui.GradientFill(gradPrimaryPill),
		s.TextColor(s.Hex("#FFFFFF")),
		s.FontSize(13),
		s.FontWeight(s.Semibold),
		s.Shadow(shadowPrimaryBtn),
		s.Cursor(s.CursorPointer),
		s.Hover(ui.GradientFill(gradPrimaryPillHover)),
		s.Pressed(s.Scale(0.97)),
	)
	styleGhostPillBtn = s.Of(
		s.Padding(s.Pad(7, 14)),
		s.Gap(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(999),
		s.Background(tokSurface),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.TextColor(tokInkPrimary),
		s.FontSize(13),
		s.FontWeight(s.Medium),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(tokSurfaceSubtle)),
		s.Pressed(s.Scale(0.97)),
	)
	styleDangerPillBtn = s.Of(
		s.Padding(s.Pad(7, 14)),
		s.Gap(6),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(999),
		s.Background(tokStatusDangerBg),
		s.BorderWidth(1),
		s.BorderColor(s.LightDark(s.Hex("#FECACA"), s.RGBA(248, 113, 113, 0.35))),
		s.TextColor(tokStatusDangerFg),
		s.FontSize(13),
		s.FontWeight(s.Semibold),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Opacity(0.90)),
		s.Pressed(s.Scale(0.97)),
	)
	styleTextLinkBtn = s.Of(
		s.Padding(s.Pad(6, 10)),
		s.Radius(8),
		s.Background(s.Transparent),
		s.TextColor(tokInkMuted),
		s.FontSize(13),
		s.FontWeight(s.Medium),
		s.Cursor(s.CursorPointer),
		s.Hover(s.TextColor(tokInkPrimary), s.Background(tokSurfaceSubtle)),
	)
	styleIconCircleBtn = s.Of(
		s.Width(34),
		s.Height(34),
		s.Radius(999),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(s.LightDark(s.RGBA(255, 255, 255, 0.85), s.RGBA(30, 41, 59, 0.85))),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.TextColor(tokInkSecondary),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(tokSurfaceHover), s.TextColor(tokInkPrimary)),
		s.Pressed(s.Scale(0.95)),
	)
	styleKeycap = s.Of(
		s.Padding(s.Pad(3, 8)),
		s.Radius(6),
		s.Background(tokSurfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.TextColor(tokInkSecondary),
		s.FontSize(11),
		s.FontWeight(s.Medium),
	)
)

// glacierGlassMaterial returns Dive Makeup's GPU Liquid Glass material with subtle interactive rim lighting.
func glacierGlassMaterial(interactive bool) glass.Glass {
	return glass.Glass{
		Tint:        tokGlassTint,
		Interactive: interactive,
	}
}

// statusTone identifies semantic status pill coloring (always paired with text + dot, never color-only).
type statusTone int

const (
	toneNeutral statusTone = iota
	toneOK
	toneWarn
	toneDanger
	toneAccent
)

// renderStatusPill paints a crisp rounded pill with a 6px dot and localized text.
func renderStatusPill(textFn func() string, toneFn func() statusTone) {
	ui.Row().Style(
		s.Padding(s.Pad(3, 10)),
		s.Gap(6),
		s.Align(s.Center),
		s.Radius(999),
		s.Background(func() s.Color {
			switch toneFn() {
			case toneOK:
				return tokStatusOKBg
			case toneWarn:
				return tokStatusWarnBg
			case toneDanger:
				return tokStatusDangerBg
			case toneAccent:
				return tokAccentSoft
			default:
				return tokSurfaceSubtle
			}
		}),
	).Children(func() {
		ui.Box().Style(
			s.Width(6),
			s.Height(6),
			s.Radius(3),
			s.Background(func() s.Color {
				switch toneFn() {
				case toneOK:
					return tokStatusOKFg
				case toneWarn:
					return tokStatusWarnFg
				case toneDanger:
					return tokStatusDangerFg
				case toneAccent:
					return tokAccent
				default:
					return tokInkMuted
				}
			}),
		)
		ui.Text(textFn).Style(
			s.FontSize(12),
			s.FontWeight(s.Medium),
			s.NoWrap(true),
			s.TextColor(func() s.Color {
				switch toneFn() {
				case toneOK:
					return tokStatusOKFg
				case toneWarn:
					return tokStatusWarnFg
				case toneDanger:
					return tokStatusDangerFg
				case toneAccent:
					return tokAccentInk
				default:
					return tokInkSecondary
				}
			}),
		)
	})
}

// renderIconTile draws a soft 36x36 tinted icon badge for Settings & Onboarding rows.
func renderIconTile(svg *ui.SVG, bg, fg s.Color) {
	ui.Box().Style(
		s.Width(36),
		s.Height(36),
		s.Radius(10),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(bg),
		s.TextColor(fg),
	).Children(func() {
		ui.Icon(svg).Style(s.Width(18), s.Height(18), s.TextColor(fg))
	})
}

// renderGlacierDivider inserts a crisp 1px subtle separator inside cards.
func renderGlacierDivider() {
	ui.Box().Style(styleHairline)
}

// renderCheckCircle draws a solid cobalt 20px circle with crisp white check mark on selected cards.
func renderCheckCircle(visible bool) {
	if !visible {
		return
	}
	ui.Box().Style(
		s.Width(20),
		s.Height(20),
		s.Radius(10),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(tokAccent),
		s.TextColor(s.Hex("#FFFFFF")),
	).Children(func() {
		ui.Icon(iconCheck).Style(s.Width(12), s.Height(12), s.TextColor(s.Hex("#FFFFFF")))
	})
}
