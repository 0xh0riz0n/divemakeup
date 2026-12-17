package grounding

import (
	"image"
	"image/color"
	"image/draw"
	"strconv"
)

const (
	// DefaultMaxSoMBadges caps numbered Set-of-Mark overlays to keep frames uncluttered.
	DefaultMaxSoMBadges = 48
)

// SoMBadge records a rendered numbered badge and its underlying non-sensitive UI element.
type SoMBadge struct {
	Number    int
	Element   Element
	BadgeRect image.Rectangle
}

// 5x7 zero-dependency pixel bitmap font for digits '0'..'9' (each row uses 5 LSBs).
var digit5x7 = map[rune][7]uint8{
	'0': {0b01110, 0b10001, 0b10011, 0b10101, 0b11001, 0b10001, 0b01110},
	'1': {0b00100, 0b01100, 0b00100, 0b00100, 0b00100, 0b00100, 0b01110},
	'2': {0b01110, 0b10001, 0b00001, 0b00010, 0b00100, 0b01000, 0b11111},
	'3': {0b11110, 0b00001, 0b00001, 0b01110, 0b00001, 0b00001, 0b11110},
	'4': {0b00010, 0b00110, 0b01010, 0b10010, 0b11111, 0b00010, 0b00010},
	'5': {0b11111, 0b10000, 0b11110, 0b00001, 0b00001, 0b10001, 0b01110},
	'6': {0b01110, 0b10000, 0b11110, 0b10001, 0b10001, 0b10001, 0b01110},
	'7': {0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b01000, 0b01000},
	'8': {0b01110, 0b10001, 0b10001, 0b01110, 0b10001, 0b10001, 0b01110},
	'9': {0b01110, 0b10001, 0b10001, 0b01111, 0b00001, 0b00001, 0b01110},
}

// RenderSoMOverlay clones src and draws crisp zero-dependency 5x7 numbered badges [1..maxBadges]
// onto non-sensitive enabled controls, nudging badge boxes to avoid overlaps.
func RenderSoMOverlay(src image.Image, elements []Element, maxBadges int) (*image.RGBA, []SoMBadge) {
	if src == nil {
		return nil, nil
	}
	if maxBadges <= 0 || maxBadges > DefaultMaxSoMBadges {
		maxBadges = DefaultMaxSoMBadges
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)

	badgeBg := color.RGBA{R: 28, G: 78, B: 216, A: 235} // Dive Cobalt
	badgeBorder := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	badgeFg := color.RGBA{R: 255, G: 255, B: 255, A: 255}

	var placed []image.Rectangle
	var badges []SoMBadge
	num := 0
	for _, el := range elements {
		if num >= maxBadges {
			break
		}
		if el.Sensitive || !el.Enabled || !el.Bounds.Valid() {
			continue
		}
		num++
		label := strconv.Itoa(num)
		scale := 2
		glyphW := 5 * scale
		glyphH := 7 * scale
		gap := scale
		padX := 4
		padY := 3
		bw := len(label)*glyphW + (len(label)-1)*gap + padX*2
		bh := glyphH + padY*2

		x0 := int(el.Bounds.X)
		y0 := int(el.Bounds.Y)
		rect := placeNonOverlappingBadge(image.Rect(x0, y0, x0+bw, y0+bh), dst.Bounds(), placed)
		placed = append(placed, rect)

		// Draw 1px highlight outline around control + solid numbered pill.
		drawOutline(dst, image.Rect(int(el.Bounds.X), int(el.Bounds.Y), int(el.Bounds.X+el.Bounds.Width), int(el.Bounds.Y+el.Bounds.Height)), badgeBg)
		fillRect(dst, rect, badgeBg)
		drawOutline(dst, rect, badgeBorder)

		cx := rect.Min.X + padX
		cy := rect.Min.Y + padY
		for _, ch := range label {
			drawGlyph5x7(dst, cx, cy, scale, ch, badgeFg)
			cx += glyphW + gap
		}

		badges = append(badges, SoMBadge{
			Number:    num,
			Element:   el,
			BadgeRect: rect,
		})
	}
	return dst, badges
}

func placeNonOverlappingBadge(cand, canvas image.Rectangle, placed []image.Rectangle) image.Rectangle {
	clamp := func(r image.Rectangle) image.Rectangle {
		w, h := r.Dx(), r.Dy()
		x, y := r.Min.X, r.Min.Y
		if x < canvas.Min.X {
			x = canvas.Min.X
		}
		if y < canvas.Min.Y {
			y = canvas.Min.Y
		}
		if x+w > canvas.Max.X {
			x = canvas.Max.X - w
		}
		if y+h > canvas.Max.Y {
			y = canvas.Max.Y - h
		}
		if x < canvas.Min.X {
			x = canvas.Min.X
		}
		if y < canvas.Min.Y {
			y = canvas.Min.Y
		}
		return image.Rect(x, y, x+w, y+h).Intersect(canvas)
	}

	r := clamp(cand)
	if !overlapsAny(r, placed) {
		return r
	}
	stepX := max(r.Dx()+2, 12)
	stepY := max(r.Dy()+2, 12)
	// Deterministic expanding spiral/grid search up to radius 3 (48 candidate slots).
	for radius := 1; radius <= 3; radius++ {
		for dy := -radius; dy <= radius; dy++ {
			for dx := -radius; dx <= radius; dx++ {
				if dx != -radius && dx != radius && dy != -radius && dy != radius {
					continue
				}
				tryRect := clamp(cand.Add(image.Pt(dx*stepX, dy*stepY)))
				if !tryRect.Empty() && !overlapsAny(tryRect, placed) {
					return tryRect
				}
			}
		}
	}
	return r
}

func overlapsAny(r image.Rectangle, list []image.Rectangle) bool {
	for _, p := range list {
		if r.Overlaps(p) {
			return true
		}
	}
	return false
}

func fillRect(dst *image.RGBA, r image.Rectangle, c color.RGBA) {
	r = r.Intersect(dst.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			dst.SetRGBA(x, y, c)
		}
	}
}

func drawOutline(dst *image.RGBA, r image.Rectangle, c color.RGBA) {
	r = r.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	for x := r.Min.X; x < r.Max.X; x++ {
		dst.SetRGBA(x, r.Min.Y, c)
		dst.SetRGBA(x, r.Max.Y-1, c)
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		dst.SetRGBA(r.Min.X, y, c)
		dst.SetRGBA(r.Max.X-1, y, c)
	}
}

func drawGlyph5x7(dst *image.RGBA, x0, y0, scale int, ch rune, fg color.RGBA) {
	rows, ok := digit5x7[ch]
	if !ok {
		return
	}
	b := dst.Bounds()
	for ry := 0; ry < 7; ry++ {
		bits := rows[ry]
		for rx := 0; rx < 5; rx++ {
			if (bits>>(4-rx))&1 == 0 {
				continue
			}
			for sy := 0; sy < scale; sy++ {
				for sx := 0; sx < scale; sx++ {
					px := x0 + rx*scale + sx
					py := y0 + ry*scale + sy
					if image.Pt(px, py).In(b) {
						dst.SetRGBA(px, py, fg)
					}
				}
			}
		}
	}
}
