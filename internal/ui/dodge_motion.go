package ui

import (
	"math"
	"strings"

	"github.com/web-casa/divemakeup/internal/domain"
)

// ComputeDodgePosition moves a floating LiveBar panel away from clickTarget right before an OS
// action lands near it, staying strictly inside workArea with a safe margin.
func ComputeDodgePosition(panelRect domain.Rect, clickTarget domain.Point, workArea domain.Rect) domain.Point {
	const margin = 24.0
	if !panelRect.Valid() || !workArea.Valid() || !clickTarget.Valid() {
		return domain.Point{X: panelRect.X, Y: panelRect.Y}
	}
	expanded := domain.Rect{
		X:      panelRect.X - margin,
		Y:      panelRect.Y - margin,
		Width:  panelRect.Width + 2*margin,
		Height: panelRect.Height + 2*margin,
	}
	if !expanded.Contains(clickTarget) {
		return domain.Point{X: panelRect.X, Y: panelRect.Y}
	}

	// Prefer dodging vertically opposite the target (top <-> bottom of workArea).
	midY := workArea.Y + workArea.Height/2
	var newY float64
	if clickTarget.Y < midY {
		newY = workArea.Y + workArea.Height - panelRect.Height - margin
	} else {
		newY = workArea.Y + margin
	}
	newX := panelRect.X
	if newX+panelRect.Width > workArea.X+workArea.Width-margin {
		newX = workArea.X + workArea.Width - panelRect.Width - margin
	}
	if newX < workArea.X {
		newX = workArea.X
	}
	if newY+panelRect.Height > workArea.Y+workArea.Height {
		newY = workArea.Y + workArea.Height - panelRect.Height
	}
	if newY < workArea.Y {
		newY = workArea.Y
	}
	return domain.Point{X: newX, Y: newY}
}

// InterpolatePolylineProgress computes progressive 60fps ink stroke vertices for Tutor whiteboard
// animations (progress in [0,1]). Rejects non-finite input vertices fail-safe and respects reduceMotion.
func InterpolatePolylineProgress(points []domain.Point, progress float64, reduceMotion bool) []domain.Point {
	clean := make([]domain.Point, 0, len(points))
	for _, p := range points {
		if p.Valid() {
			clean = append(clean, p)
		}
	}
	points = clean
	if len(points) <= 1 || reduceMotion || progress >= 1.0 {
		return append([]domain.Point(nil), points...)
	}
	if progress <= 0 || math.IsNaN(progress) {
		return []domain.Point{points[0]}
	}
	segLens := make([]float64, len(points)-1)
	totalLen := 0.0
	for i := 0; i < len(points)-1; i++ {
		d := math.Hypot(points[i+1].X-points[i].X, points[i+1].Y-points[i].Y)
		segLens[i] = d
		totalLen += d
	}
	if totalLen <= 1e-6 {
		return append([]domain.Point(nil), points...)
	}

	targetDist := totalLen * progress
	out := []domain.Point{points[0]}
	acc := 0.0
	for i, seg := range segLens {
		if acc+seg < targetDist {
			out = append(out, points[i+1])
			acc += seg
			continue
		}
		if seg <= 1e-6 {
			out = append(out, points[i+1])
			break
		}
		t := (targetDist - acc) / seg
		out = append(out, domain.Point{
			X: points[i].X + (points[i+1].X-points[i].X)*t,
			Y: points[i].Y + (points[i+1].Y-points[i].Y)*t,
		})
		break
	}
	return out
}

// AccessibilityTokens holds WCAG-friendly contrast and transparency overrides.
type AccessibilityTokens struct {
	SurfaceHex    string
	BorderHex     string
	TextPrimary   string
	BorderWidthPx float32
	Opacity       float32
}

// ResolveAccessibilityTokens adapts UI surface tokens when HighContrast or ReduceTransparency is active.
func ResolveAccessibilityTokens(highContrast, reduceTransparency bool) AccessibilityTokens {
	tok := AccessibilityTokens{
		SurfaceHex:    "#F7F6F2",
		BorderHex:     "#E5E7EB",
		TextPrimary:   "#111827",
		BorderWidthPx: 1,
		Opacity:       0.92,
	}
	if reduceTransparency {
		tok.Opacity = 1.0
	}
	if highContrast {
		tok.SurfaceHex = "#FFFFFF"
		tok.BorderHex = "#111827"
		tok.TextPrimary = "#000000"
		tok.BorderWidthPx = 2
		tok.Opacity = 1.0
	}
	return tok
}

// FormatAnnounceThenReveal implements privacy-safe "announce before reveal" for spoken/visible
// summaries of potentially private desktop content.
func FormatAnnounceThenReveal(categoryLabel, detail string, revealed bool) string {
	cat := strings.TrimSpace(categoryLabel)
	if cat == "" {
		cat = "Private content"
	}
	if !revealed {
		return cat + " detected (hidden — click or say reveal to inspect)"
	}
	return strings.TrimSpace(detail)
}
