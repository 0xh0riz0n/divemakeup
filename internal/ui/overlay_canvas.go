package ui

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

const (
	overlayBorderWidth  float32 = 2
	overlayHaloWidth    float32 = 8
	overlayStrokeWidth  float32 = 3
	overlayRectStroke   float32 = 2.5
	overlayArrowMinLen  float32 = 14
	overlayArrowWingLen float32 = 11
	overlayMaxLabelW    float32 = 320
	overlayArrowSpread          = 28.0 * math.Pi / 180.0
	overlayMaxArcSteps          = 512
	overlayMinArcSteps          = 16
)

var (
	overlayBorderColor   = s.RGBA(59, 130, 246, 0.78)
	overlayCardFill      = s.RGBA(17, 24, 39, 0.90)
	overlayCardTextColor = s.Hex("#F9FAFB")
	overlayLabelTextAttr = s.Of(s.FontSize(12))
	overlayPlatterAttr   = s.Of(s.FontSize(13))
)

// ParseAnnotationColor parses a validated annotation hex color with safe fallback to DefaultAnnotationColor.
func ParseAnnotationColor(raw string) s.Color {
	if c, err := s.ParseHex(raw); err == nil {
		return c
	}
	return s.Hex(dsl.DefaultAnnotationColor)
}

// PaintOverlayBorder paints the crisp active-sharing border around the overlay window bounds.
func PaintOverlayBorder(p *ui.Painter, bounds ui.Rect) {
	if p == nil || bounds.Empty() {
		return
	}
	p.Border(bounds, overlayBorderColor, overlayBorderWidth, 0)
}

// PaintAnnotations renders all 7 read-only Tutor annotation primitives directly onto the GPU
// canvas in exact OverlayLocal DIPs, honoring OS ReduceMotion preferences.
func PaintAnnotations(p *ui.Painter, bounds ui.Rect, items []dsl.AnnotationCommand, reduceMotion bool) {
	if p == nil || bounds.Empty() || len(items) == 0 {
		return
	}
	scale := float64(p.Scale())
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 2.0
	}
	for _, item := range items {
		col := ParseAnnotationColor(item.Color)
		switch item.Op {
		case dsl.AnnotCircle:
			paintCircle(p, bounds, item, col, reduceMotion)
		case dsl.AnnotRect:
			paintRect(p, bounds, item, col)
		case dsl.AnnotLine:
			paintLine(p, bounds, item, col)
		case dsl.AnnotPolyline:
			paintPolyline(p, bounds, item, col)
		case dsl.AnnotArc:
			paintArc(p, bounds, item, col, scale)
		case dsl.AnnotLabel:
			paintCard(p, bounds, item, col, false)
		case dsl.AnnotPlatter:
			paintCard(p, bounds, item, col, true)
		case dsl.AnnotPointer:
			paintPointer(p, bounds, item, col, reduceMotion)
		}
	}
}

func paintPointer(p *ui.Painter, bounds ui.Rect, item dsl.AnnotationCommand, col s.Color, reduceMotion bool) {
	if len(item.Points) < 1 {
		return
	}
	tx := bounds.X + float32(item.Points[0].X)
	ty := bounds.Y + float32(item.Points[0].Y)
	// Crisp target pulse ring at pointer tip (static when reduceMotion is active).
	ring := (&ui.Path{}).Circle(tx, ty, 10)
	if !reduceMotion {
		p.StrokePath(ring, 5, col.Alpha(0.24))
	}
	p.StrokePath(ring, 2, col.Alpha(0.92))

	// High-contrast pointer dart whose tip anchors directly at (tx, ty).
	dart := (&ui.Path{}).
		MoveTo(tx, ty).
		LineTo(tx+18, ty+12).
		LineTo(tx+10, ty+14).
		LineTo(tx+6, ty+22).
		Close()
	p.StrokePath(dart, 4.5, s.RGBA(15, 23, 42, 0.72))
	p.StrokePath(dart, 2.2, col.Alpha(0.98))
}

func paintCircle(p *ui.Painter, bounds ui.Rect, item dsl.AnnotationCommand, col s.Color, reduceMotion bool) {
	if len(item.Points) < 1 || item.Radius <= 0 || math.IsNaN(item.Radius) || math.IsInf(item.Radius, 0) {
		return
	}
	cx := bounds.X + float32(item.Points[0].X)
	cy := bounds.Y + float32(item.Points[0].Y)
	r := float32(item.Radius)

	ring := (&ui.Path{}).Circle(cx, cy, r)
	// Crisp dark outer contrast rim so annotations remain legible on bright/same-hue apps (Audit P2-4).
	p.StrokePath(ring, overlayStrokeWidth+2.5, s.RGBA(15, 23, 42, 0.55))
	p.StrokePath(ring, overlayHaloWidth, col.Alpha(0.22))
	p.StrokePath(ring, overlayStrokeWidth, col.Alpha(0.95))

	if !reduceMotion && r > 14 {
		inner := (&ui.Path{}).Circle(cx, cy, r-8)
		p.StrokePath(inner, 1.5, col.Alpha(0.55))
	}
}

func paintRect(p *ui.Painter, bounds ui.Rect, item dsl.AnnotationCommand, col s.Color) {
	if len(item.Points) < 2 {
		return
	}
	x0 := bounds.X + float32(math.Min(item.Points[0].X, item.Points[1].X))
	y0 := bounds.Y + float32(math.Min(item.Points[0].Y, item.Points[1].Y))
	x1 := bounds.X + float32(math.Max(item.Points[0].X, item.Points[1].X))
	y1 := bounds.Y + float32(math.Max(item.Points[0].Y, item.Points[1].Y))
	rect := ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	if rect.Empty() {
		return
	}
	p.Fill(rect, col.Alpha(0.14), 6)
	p.Border(rect, col.Alpha(0.95), overlayRectStroke, 6)
}

func paintLine(p *ui.Painter, bounds ui.Rect, item dsl.AnnotationCommand, col s.Color) {
	if len(item.Points) < 2 {
		return
	}
	x0 := bounds.X + float32(item.Points[0].X)
	y0 := bounds.Y + float32(item.Points[0].Y)
	x1 := bounds.X + float32(item.Points[1].X)
	y1 := bounds.Y + float32(item.Points[1].Y)

	// Use StrokePolyline instead of Painter.Line because MyGo's Painter.Line only draws
	// horizontal/vertical axis-aligned quads and detaches diagonal shafts from arrowheads (Codex P1-15).
	shaft := [][2]float32{{x0, y0}, {x1, y1}}
	p.StrokePolyline(shaft, overlayHaloWidth-2, col.Alpha(0.20))
	p.StrokePolyline(shaft, overlayStrokeWidth, col.Alpha(0.95))

	if lx, ly, rx, ry, ok := arrowHeadWings(x0, y0, x1, y1); ok {
		head := (&ui.Path{}).MoveTo(lx, ly).LineTo(x1, y1).LineTo(rx, ry)
		p.StrokePath(head, overlayStrokeWidth, col.Alpha(0.95))
	}
}

func arrowHeadWings(x0, y0, x1, y1 float32) (lx, ly, rx, ry float32, ok bool) {
	dx := float64(x1 - x0)
	dy := float64(y1 - y0)
	segLen := float32(math.Hypot(dx, dy))
	if segLen < overlayArrowMinLen {
		return 0, 0, 0, 0, false
	}
	ang := math.Atan2(dy, dx)
	wing := float64(overlayArrowWingLen)
	lx = x1 - float32(wing*math.Cos(ang-overlayArrowSpread))
	ly = y1 - float32(wing*math.Sin(ang-overlayArrowSpread))
	rx = x1 - float32(wing*math.Cos(ang+overlayArrowSpread))
	ry = y1 - float32(wing*math.Sin(ang+overlayArrowSpread))
	return lx, ly, rx, ry, true
}

func paintPolyline(p *ui.Painter, bounds ui.Rect, item dsl.AnnotationCommand, col s.Color) {
	if len(item.Points) < 2 {
		return
	}
	pts := make([][2]float32, len(item.Points))
	for i, pt := range item.Points {
		pts[i] = [2]float32{bounds.X + float32(pt.X), bounds.Y + float32(pt.Y)}
	}
	p.StrokePolyline(pts, overlayHaloWidth-2, col.Alpha(0.18))
	p.StrokePolyline(pts, overlayStrokeWidth, col.Alpha(0.95))
}

func paintArc(p *ui.Painter, bounds ui.Rect, item dsl.AnnotationCommand, col s.Color, scale float64) {
	if len(item.Points) < 1 || item.Radius <= 0 || math.IsNaN(item.Radius) || math.IsInf(item.Radius, 0) {
		return
	}
	if math.IsNaN(item.StartAngle) || math.IsInf(item.StartAngle, 0) || math.IsNaN(item.EndAngle) || math.IsInf(item.EndAngle, 0) {
		return
	}
	sweep := clampArcSweep(item.EndAngle - item.StartAngle)
	if math.Abs(sweep) < dsl.MinArcSweepDegrees {
		return
	}

	// Derive segment count from radius and display scale so chord sagitta stays <= 0.5 physical px (Codex P2-06).
	steps := arcSegmentCount(item.Radius, sweep, scale)
	cx := float64(bounds.X) + item.Points[0].X
	cy := float64(bounds.Y) + item.Points[0].Y
	pts := make([][2]float32, steps+1)
	for i := 0; i <= steps; i++ {
		deg := item.StartAngle + sweep*(float64(i)/float64(steps))
		rad := deg * math.Pi / 180.0
		pts[i] = [2]float32{
			float32(cx + item.Radius*math.Cos(rad)),
			float32(cy + item.Radius*math.Sin(rad)),
		}
	}
	p.StrokePolyline(pts, overlayHaloWidth-2, col.Alpha(0.20))
	p.StrokePolyline(pts, overlayStrokeWidth, col.Alpha(0.95))
}

func clampArcSweep(sweep float64) float64 {
	if sweep > 360 {
		return 360
	}
	if sweep < -360 {
		return -360
	}
	return sweep
}

func arcSegmentCount(radiusDIP, sweepDeg, displayScale float64) int {
	if displayScale <= 0 {
		displayScale = 2.0
	}
	maxSagittaDIP := 0.5 / displayScale
	sweepRad := math.Abs(sweepDeg) * math.Pi / 180.0
	var steps int
	if radiusDIP <= maxSagittaDIP {
		steps = overlayMinArcSteps
	} else {
		cosHalf := 1.0 - maxSagittaDIP/radiusDIP
		if cosHalf < -1.0 {
			cosHalf = -1.0
		}
		maxStepRad := 2.0 * math.Acos(cosHalf)
		if maxStepRad <= 1e-6 {
			steps = overlayMaxArcSteps
		} else {
			steps = int(math.Ceil(sweepRad / maxStepRad))
		}
	}
	if steps < overlayMinArcSteps {
		steps = overlayMinArcSteps
	}
	if steps > overlayMaxArcSteps {
		steps = overlayMaxArcSteps
	}
	return steps
}

func cardGeometry(bounds ui.Rect, anchor domain.Point, textW, textH float32, platter bool) (card ui.Rect, padX, padY, radius, accentW float32) {
	padX, padY, radius = 10, 6, 8
	accentW = 0
	if platter {
		padX, padY, radius = 14, 9, 10
		accentW = 4
	}
	if textW <= 0 {
		textW = 80
	}
	if textH <= 0 {
		textH = 18
	}
	if textH > 180 {
		textH = 180
	}

	cardW := textW + padX*2 + accentW
	cardH := textH + padY*2
	x := bounds.X + float32(anchor.X)
	y := bounds.Y + float32(anchor.Y) - cardH - 6
	if bounds.W > 0 && bounds.H > 0 {
		if y < bounds.Y+4 {
			y = bounds.Y + float32(anchor.Y) + 6
		}
		if x+cardW > bounds.X+bounds.W-4 {
			x = bounds.X + bounds.W - cardW - 4
		}
		if x < bounds.X+4 {
			x = bounds.X + 4
		}
		// Gently avoid overlapping the top-center floating LiveBar strip on wide desktops (Audit P2-4).
		if bounds.W >= 900 && bounds.H >= 500 {
			barLeft := bounds.X + (bounds.W-740)/2 - 8
			barRight := barLeft + 756
			barBottom := bounds.Y + 124
			if x+cardW > barLeft && x < barRight && y < barBottom && y+cardH > bounds.Y {
				if barBottom+cardH <= bounds.Y+bounds.H-4 {
					y = barBottom + 6
				}
			}
		}
		if y+cardH > bounds.Y+bounds.H-4 {
			y = bounds.Y + bounds.H - cardH - 4
		}
		if y < bounds.Y+4 {
			y = bounds.Y + 4
		}
	}
	return ui.Rect{X: x, Y: y, W: cardW, H: cardH}, padX, padY, radius, accentW
}

func paintCard(p *ui.Painter, bounds ui.Rect, item dsl.AnnotationCommand, col s.Color, platter bool) {
	if len(item.Points) < 1 || item.Text == "" {
		return
	}
	textAttr := overlayLabelTextAttr
	if platter {
		textAttr = overlayPlatterAttr
	}
	maxW := overlayMaxLabelW
	if bounds.W > 32 && maxW > bounds.W-32 {
		maxW = bounds.W - 32
	}
	layout := p.ShapeText(item.Text, textAttr, maxW)
	var textW, textH float32
	if layout != nil {
		textW = layout.Width
		textH = layout.Height
	}
	card, padX, padY, radius, accentW := cardGeometry(bounds, item.Points[0], textW, textH, platter)
	p.Fill(card, overlayCardFill, radius)
	p.Border(card, col.Alpha(0.92), 1.5, radius)
	if accentW > 0 {
		p.Fill(ui.Rect{X: card.X + 2, Y: card.Y + 4, W: accentW, H: card.H - 8}, col.Alpha(0.95), 2)
	}
	if layout != nil {
		p.Text(layout, card.X+padX+accentW, card.Y+padY, overlayCardTextColor)
	}
}

// AnnotationAccessibleBounds computes a non-empty OverlayLocal bounding box for assistive
// technology nodes matching each annotation's rendered placement and stroke extents (Codex P2-07).
func AnnotationAccessibleBounds(a dsl.AnnotationCommand) (x, y, w, h float32) {
	return AnnotationAccessibleBoundsIn(ui.Rect{}, a, nil)
}

// AnnotationAccessibleBoundsIn computes the clipped OverlayLocal bounding box for assistive
// technology using the exact same card-clamping, arrowhead, and arc geometry as PaintAnnotations.
func AnnotationAccessibleBoundsIn(bounds ui.Rect, a dsl.AnnotationCommand, ctx *ui.Context) (x, y, w, h float32) {
	var r ui.Rect
	hasRect := false

	switch a.Op {
	case dsl.AnnotPointer:
		if len(a.Points) >= 1 {
			pad := float32(12)
			r = ui.Rect{
				X: float32(a.Points[0].X) - pad,
				Y: float32(a.Points[0].Y) - pad,
				W: 28 + pad*2,
				H: 32 + pad*2,
			}
			hasRect = true
		}

	case dsl.AnnotCircle:
		if len(a.Points) >= 1 && a.Radius > 0 {
			pad := float32(a.Radius) + overlayHaloWidth/2
			r = ui.Rect{
				X: float32(a.Points[0].X) - pad,
				Y: float32(a.Points[0].Y) - pad,
				W: pad * 2,
				H: pad * 2,
			}
			hasRect = true
		}

	case dsl.AnnotArc:
		if len(a.Points) >= 1 && a.Radius > 0 {
			sweep := clampArcSweep(a.EndAngle - a.StartAngle)
			steps := 36
			cx, cy := a.Points[0].X, a.Points[0].Y
			minX, maxX := math.Inf(1), math.Inf(-1)
			minY, maxY := math.Inf(1), math.Inf(-1)
			for i := 0; i <= steps; i++ {
				deg := a.StartAngle + sweep*(float64(i)/float64(steps))
				rad := deg * math.Pi / 180.0
				px := cx + a.Radius*math.Cos(rad)
				py := cy + a.Radius*math.Sin(rad)
				if px < minX {
					minX = px
				}
				if px > maxX {
					maxX = px
				}
				if py < minY {
					minY = py
				}
				if py > maxY {
					maxY = py
				}
			}
			pad := float64(overlayHaloWidth / 2)
			r = ui.Rect{
				X: float32(minX - pad),
				Y: float32(minY - pad),
				W: maxFloat32(float32(maxX-minX+2*pad), 2),
				H: maxFloat32(float32(maxY-minY+2*pad), 2),
			}
			hasRect = true
		}

	case dsl.AnnotRect:
		if len(a.Points) >= 2 {
			x0 := float32(math.Min(a.Points[0].X, a.Points[1].X))
			y0 := float32(math.Min(a.Points[0].Y, a.Points[1].Y))
			w0 := float32(math.Abs(a.Points[1].X - a.Points[0].X))
			h0 := float32(math.Abs(a.Points[1].Y - a.Points[0].Y))
			r = ui.Rect{X: x0, Y: y0, W: maxFloat32(w0, 2), H: maxFloat32(h0, 2)}
			hasRect = true
		}

	case dsl.AnnotLine:
		if len(a.Points) >= 2 {
			x0, y0 := float32(a.Points[0].X), float32(a.Points[0].Y)
			x1, y1 := float32(a.Points[1].X), float32(a.Points[1].Y)
			minX, maxX := minFloat32(x0, x1), maxFloat32(x0, x1)
			minY, maxY := minFloat32(y0, y1), maxFloat32(y0, y1)
			if lx, ly, rx, ry, ok := arrowHeadWings(x0, y0, x1, y1); ok {
				minX = minFloat32(minX, minFloat32(lx, rx))
				maxX = maxFloat32(maxX, maxFloat32(lx, rx))
				minY = minFloat32(minY, minFloat32(ly, ry))
				maxY = maxFloat32(maxY, maxFloat32(ly, ry))
			}
			pad := overlayStrokeWidth / 2
			r = ui.Rect{
				X: minX - pad,
				Y: minY - pad,
				W: maxFloat32(maxX-minX+2*pad, 2),
				H: maxFloat32(maxY-minY+2*pad, 2),
			}
			hasRect = true
		}

	case dsl.AnnotPolyline:
		if len(a.Points) >= 2 {
			minX, maxX := a.Points[0].X, a.Points[0].X
			minY, maxY := a.Points[0].Y, a.Points[0].Y
			for _, pt := range a.Points[1:] {
				if pt.X < minX {
					minX = pt.X
				}
				if pt.X > maxX {
					maxX = pt.X
				}
				if pt.Y < minY {
					minY = pt.Y
				}
				if pt.Y > maxY {
					maxY = pt.Y
				}
			}
			pad := float64(overlayStrokeWidth / 2)
			r = ui.Rect{
				X: float32(minX - pad),
				Y: float32(minY - pad),
				W: maxFloat32(float32(maxX-minX+2*pad), 2),
				H: maxFloat32(float32(maxY-minY+2*pad), 2),
			}
			hasRect = true
		}

	case dsl.AnnotLabel, dsl.AnnotPlatter:
		if len(a.Points) >= 1 {
			platter := a.Op == dsl.AnnotPlatter
			var textW, textH float32
			if ctx != nil && a.Text != "" {
				attr := overlayLabelTextAttr
				if platter {
					attr = overlayPlatterAttr
				}
				maxW := overlayMaxLabelW
				if bounds.W > 32 && maxW > bounds.W-32 {
					maxW = bounds.W - 32
				}
				if layout := ctx.ShapeText(a.Text, attr, maxW); layout != nil {
					textW = layout.Width
					textH = layout.Height
				}
			}
			r, _, _, _, _ = cardGeometry(bounds, a.Points[0], textW, textH, platter)
			hasRect = true
		}
	}

	if !hasRect {
		return 0, 0, 1, 1
	}
	if bounds.W > 0 && bounds.H > 0 {
		clipped := r.Intersect(bounds)
		if !clipped.Empty() {
			r = clipped
		} else {
			r = ui.Rect{
				X: clampFloat32(r.X, bounds.X, bounds.X+bounds.W-1),
				Y: clampFloat32(r.Y, bounds.Y, bounds.Y+bounds.H-1),
				W: 1,
				H: 1,
			}
		}
	}
	return r.X, r.Y, maxFloat32(r.W, 1), maxFloat32(r.H, 1)
}

func minFloat32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func maxFloat32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func clampFloat32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
