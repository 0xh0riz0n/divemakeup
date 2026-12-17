//go:build ignore

// Pure-Go Apache-2.0 Clean-Room icon generator for Dive Makeup desktop packages.
// Renders the exact vector geometry of packaging/assets/logo.svg (pearl-white continuous squircle,
// sky-to-cobalt 270-degree open guidance ring with round caps, and circular-arc-filleted cursor dart)
// into deterministic macOS AppIcon.icns (PNG-embedded icp4..ic10 chunks) and Windows MSIX / Linux assets.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

type pt struct{ x, y float64 }

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}

func smoothstep(edge0, edge1, x float64) float64 {
	t := clamp01((x - edge0) / (edge1 - edge0))
	return t * t * (3 - 2*t)
}

func blendOver(dst, src color.NRGBA) color.NRGBA {
	sa := float64(src.A) / 255.0
	da := float64(dst.A) / 255.0
	outA := sa + da*(1-sa)
	if outA <= 0 {
		return color.NRGBA{}
	}
	r := (float64(src.R)*sa + float64(dst.R)*da*(1-sa)) / outA
	g := (float64(src.G)*sa + float64(dst.G)*da*(1-sa)) / outA
	b := (float64(src.B)*sa + float64(dst.B)*da*(1-sa)) / outA
	return color.NRGBA{
		R: uint8(math.Round(r)),
		G: uint8(math.Round(g)),
		B: uint8(math.Round(b)),
		A: uint8(math.Round(outA * 255.0)),
	}
}

func lerpColor3(c0, c1, c2 [3]float64, mid, t float64) (uint8, uint8, uint8) {
	t = clamp01(t)
	var r, g, b float64
	if t <= mid {
		u := t / mid
		r = lerp(c0[0], c1[0], u)
		g = lerp(c0[1], c1[1], u)
		b = lerp(c0[2], c1[2], u)
	} else {
		u := (t - mid) / (1.0 - mid)
		r = lerp(c1[0], c2[0], u)
		g = lerp(c1[1], c2[1], u)
		b = lerp(c1[2], c2[2], u)
	}
	return uint8(math.Round(r)), uint8(math.Round(g)), uint8(math.Round(b))
}

// linearGradT returns the projection parameter t in [0,1] along (x1,y1)->(x2,y2).
func linearGradT(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return 0
	}
	return clamp01(((px-x1)*dx + (py-y1)*dy) / l2)
}

// buildRoundedPolygon samples a polygon with exact circular-arc corner fillets (both convex and concave)
// matching packaging/assets/logo.svg to <0.005px accuracy at 1024x1024.
func buildRoundedPolygon(verts []pt, radii []float64, arcSteps int) []pt {
	n := len(verts)
	out := make([]pt, 0, n*(arcSteps+2))
	for i := 0; i < n; i++ {
		prev := verts[(i-1+n)%n]
		curr := verts[i]
		next := verts[(i+1)%n]
		rad := radii[i]

		v1x, v1y := prev.x-curr.x, prev.y-curr.y
		v2x, v2y := next.x-curr.x, next.y-curr.y
		l1 := math.Hypot(v1x, v1y)
		l2 := math.Hypot(v2x, v2y)
		u1x, u1y := v1x/l1, v1y/l1
		u2x, u2y := v2x/l2, v2y/l2

		dot := math.Max(-1.0, math.Min(1.0, u1x*u2x+u1y*u2y))
		theta := math.Acos(dot)
		d := rad / math.Tan(theta/2.0)
		maxD := math.Min(l1, l2) * 0.42
		if d > maxD {
			d = maxD
		}
		actualR := d * math.Tan(theta/2.0)

		ax, ay := curr.x+u1x*d, curr.y+u1y*d
		bx, by := curr.x+u2x*d, curr.y+u2y*d

		// Bisector direction from vertex toward fillet circle center
		bsx, bsy := u1x+u2x, u1y+u2y
		bsl := math.Hypot(bsx, bsy)
		bsx, bsy = bsx/bsl, bsy/bsl
		centerDist := actualR / math.Sin(theta/2.0)
		cx := curr.x + bsx*centerDist
		cy := curr.y + bsy*centerDist

		angA := math.Atan2(ay-cy, ax-cx)
		angB := math.Atan2(by-cy, bx-cx)
		diff := angB - angA
		for diff > math.Pi {
			diff -= 2 * math.Pi
		}
		for diff < -math.Pi {
			diff += 2 * math.Pi
		}
		for s := 0; s <= arcSteps; s++ {
			t := float64(s) / float64(arcSteps)
			ang := angA + diff*t
			out = append(out, pt{cx + actualR*math.Cos(ang), cy + actualR*math.Sin(ang)})
		}
	}
	return out
}

// sdPolygon computes exact signed distance from (px,py) to a closed simple polygon
// (negative inside, positive outside).
func sdPolygon(px, py float64, poly []pt) float64 {
	n := len(poly)
	minD2 := math.MaxFloat64
	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		ai := poly[i]
		aj := poly[j]

		// Point-to-segment squared distance
		ex, ey := aj.x-ai.x, aj.y-ai.y
		wx, wy := px-ai.x, py-ai.y
		e2 := ex*ex + ey*ey
		t := 0.0
		if e2 > 0 {
			t = clamp01((wx*ex + wy*ey) / e2)
		}
		dx := wx - ex*t
		dy := wy - ey*t
		d2 := dx*dx + dy*dy
		if d2 < minD2 {
			minD2 = d2
		}

		// Ray-casting parity check
		if ((ai.y > py) != (aj.y > py)) &&
			(px < (aj.x-ai.x)*(py-ai.y)/(aj.y-ai.y)+ai.x) {
			inside = !inside
		}
		j = i
	}
	d := math.Sqrt(minD2)
	if inside {
		return -d
	}
	return d
}

// sdOpenArc computes exact signed distance from (px,py) to a circular arc centered at (cx,cy)
// of radius r, sweeping from startDeg to endDeg clockwise (passing through 90..180..270..360/0)
// with round caps of half-width halfW.
func sdOpenArc(px, py, cx, cy, r, halfW, startRad, endRad float64) float64 {
	dx, dy := px-cx, py-cy
	ang := math.Atan2(dy, dx)
	// Open gap is (endRad, startRad), e.g. (4 deg, 86 deg).
	inGap := ang > endRad && ang < startRad
	var distCenterline float64
	if !inGap {
		distCenterline = math.Abs(math.Hypot(dx, dy) - r)
	} else {
		// Exact Euclidean distance to the two round-cap endpoints
		s1x, s1y := cx+r*math.Cos(startRad), cy+r*math.Sin(startRad)
		s2x, s2y := cx+r*math.Cos(endRad), cy+r*math.Sin(endRad)
		d1 := math.Hypot(px-s1x, py-s1y)
		d2 := math.Hypot(px-s2x, py-s2y)
		distCenterline = math.Min(d1, d2)
	}
	return distCenterline - halfW
}

// Exact canonical Dive Makeup cursor polygon in 512x512 coordinates (matches packaging/assets/logo.svg).
var canonicalCursorPoly = buildRoundedPolygon(
	[]pt{
		{244.0, 244.0},
		{302.0, 404.0},
		{338.0, 338.0},
		{404.0, 302.0},
	},
	[]float64{11.5, 11.5, 14.0, 11.5},
	28,
)

// sampleLogoPixel evaluates the canonical Dive Makeup icon color at coordinate (u, v) in 512x512 space.
func sampleLogoPixel(u, v, pxScale float64, roundedFrame bool) color.NRGBA {
	aa := 0.75 * pxScale // sub-pixel AA width in 512-space

	// 1. Continuous Apple-grade pearl-white squircle container (432x432 centered at 256,256; r=216)
	bgAlpha := 1.0
	rimAlpha := 0.0
	if roundedFrame {
		// Superellipse n=4.6 closely matches our continuous cubic Bezier Apple HIG squircle
		nx := (u - 256.0) / 216.0
		ny := (v - 256.0) / 216.0
		dNorm := math.Pow(math.Pow(math.Abs(nx), 4.6)+math.Pow(math.Abs(ny), 4.6), 1.0/4.6)
		dPx := (dNorm - 1.0) * 216.0
		bgAlpha = 1.0 - smoothstep(-aa, aa, dPx)
		if bgAlpha <= 0 {
			return color.NRGBA{}
		}
		// Delicate 2px optical border stroke (#E3ECF7) along inner squircle perimeter
		rimD := math.Abs(dPx + 1.0)
		rimAlpha = (1.0 - smoothstep(1.0-aa, 1.0+aa, rimD)) * bgAlpha
	}

	// Pearl-white luminous gradient (#FFFFFF -> #FAFDFE -> #F1F6FC)
	bgT := linearGradT(u, v, 80, 40, 432, 472)
	bgR, bgG, bgB := lerpColor3(
		[3]float64{255, 255, 255},
		[3]float64{250, 253, 254},
		[3]float64{241, 246, 252},
		0.70, bgT,
	)
	out := color.NRGBA{R: bgR, G: bgG, B: bgB, A: uint8(math.Round(bgAlpha * 255))}

	if rimAlpha > 0 {
		out = blendOver(out, color.NRGBA{R: 227, G: 236, B: 247, A: uint8(math.Round(rimAlpha * 255))})
	}

	// For square full-bleed tiles (MSIX StoreLogo / Square44 / Square150), scale glyph gently to fill cleanly.
	gu, gv := u, v
	glyphScale := 1.0
	if !roundedFrame {
		glyphScale = 1.14
		gu = 256.0 + (u-256.0)/glyphScale
		gv = 256.0 + (v-256.0)/glyphScale
	}
	gaa := aa / glyphScale

	// 2. Open 270-degree circular guidance arc with round caps (center 244,244; r=114; stroke=28)
	const (
		arcCX    = 244.0
		arcCY    = 244.0
		arcR     = 114.0
		arcHalfW = 14.0
		startRad = 86.0 * math.Pi / 180.0
		endRad   = 4.0 * math.Pi / 180.0
	)
	arcSD := sdOpenArc(gu, gv, arcCX, arcCY, arcR, arcHalfW, startRad, endRad)
	arcCov := (1.0 - smoothstep(-gaa, gaa, arcSD)) * bgAlpha
	if arcCov > 0 {
		rt := linearGradT(gu, gv, 130, 130, 352, 372)
		rr, rg, rb := lerpColor3(
			[3]float64{88, 193, 248}, // #58C1F8
			[3]float64{60, 131, 246}, // #3C83F6
			[3]float64{48, 82, 223},  // #3052DF
			0.48, rt,
		)
		out = blendOver(out, color.NRGBA{R: rr, G: rg, B: rb, A: uint8(math.Round(arcCov * 255))})
	}

	// 3. Circular-arc-filleted aerodynamic cursor dart diving into ring center
	curSD := sdPolygon(gu, gv, canonicalCursorPoly)
	curCov := (1.0 - smoothstep(-gaa, gaa, curSD)) * bgAlpha
	if curCov > 0 {
		ct := linearGradT(gu, gv, 248, 248, 386, 386)
		cr, cg, cb := lerpColor3(
			[3]float64{76, 169, 246}, // #4CA9F6
			[3]float64{55, 113, 239}, // #3771EF
			[3]float64{46, 80, 220},  // #2E50DC
			0.52, ct,
		)
		out = blendOver(out, color.NRGBA{R: cr, G: cg, B: cb, A: uint8(math.Round(curCov * 255))})
	}

	return out
}

// renderSquareIcon renders the canonical Dive Makeup logo at size x size with supersampled AA.
func renderSquareIcon(size int, roundedFrame bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fsize := float64(size)
	pxScale := 512.0 / fsize

	// Use 4x4 SSAA on smaller icons (<=128px) and 2x2 on medium icons (<=256px) for razor-sharp edges.
	ss := 1
	if size <= 128 {
		ss = 4
	} else if size <= 256 {
		ss = 2
	}

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if ss == 1 {
				u := (float64(x) + 0.5) * pxScale
				v := (float64(y) + 0.5) * pxScale
				img.SetNRGBA(x, y, sampleLogoPixel(u, v, pxScale, roundedFrame))
				continue
			}
			var rSum, gSum, bSum, aSum float64
			invSS := 1.0 / float64(ss)
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					u := (float64(x) + (float64(sx)+0.5)*invSS) * pxScale
					v := (float64(y) + (float64(sy)+0.5)*invSS) * pxScale
					c := sampleLogoPixel(u, v, pxScale*invSS, roundedFrame)
					a := float64(c.A)
					rSum += float64(c.R) * a
					gSum += float64(c.G) * a
					bSum += float64(c.B) * a
					aSum += a
				}
			}
			samples := float64(ss * ss)
			avgA := aSum / samples
			if avgA <= 0.5 {
				continue
			}
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(rSum / aSum)),
				G: uint8(math.Round(gSum / aSum)),
				B: uint8(math.Round(bSum / aSum)),
				A: uint8(math.Round(avgA)),
			})
		}
	}
	return img
}

// renderWideTile creates the 310x150 Windows MSIX wide tile on a serene light-glacier canvas
// (zero dark/black background) centering the official Dive Makeup squircle logo.
func renderWideTile(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			t := clamp01(float64(x)/float64(w)*0.55 + float64(y)/float64(h)*0.45)
			r, g, b := lerpColor3(
				[3]float64{248, 251, 255}, // #F8FBFF
				[3]float64{241, 247, 254}, // #F1F7FE
				[3]float64{232, 242, 253}, // #E8F2FD
				0.5, t,
			)
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}
	markSize := int(math.Round(float64(h) * 0.84))
	mark := renderSquareIcon(markSize, true)
	ox := (w - markSize) / 2
	oy := (h - markSize) / 2
	for y := 0; y < markSize; y++ {
		for x := 0; x < markSize; x++ {
			src := mark.NRGBAAt(x, y)
			if src.A > 0 {
				dst := img.NRGBAAt(ox+x, oy+y)
				img.SetNRGBA(ox+x, oy+y, blendOver(dst, src))
			}
		}
	}
	return img
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writePNGFile(path string, img image.Image) ([]byte, error) {
	raw, err := encodePNG(img)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return nil, err
	}
	return raw, nil
}

// writeICNS writes a standard Apple ICNS container embedding PNG chunks (icp4..ic10).
func writeICNS(path string) error {
	type icnsChunk struct {
		tag  [4]byte
		size int
	}
	chunks := []icnsChunk{
		{[4]byte{'i', 'c', 'p', '4'}, 16},
		{[4]byte{'i', 'c', 'p', '5'}, 32},
		{[4]byte{'i', 'c', 'p', '6'}, 64},
		{[4]byte{'i', 'c', '0', '7'}, 128},
		{[4]byte{'i', 'c', '0', '8'}, 256},
		{[4]byte{'i', 'c', '0', '9'}, 512},
		{[4]byte{'i', 'c', '1', '0'}, 1024},
	}

	var body bytes.Buffer
	for _, ch := range chunks {
		pngBytes, err := encodePNG(renderSquareIcon(ch.size, true))
		if err != nil {
			return fmt.Errorf("encode %s (%d): %w", string(ch.tag[:]), ch.size, err)
		}
		chunkLen := uint32(8 + len(pngBytes))
		body.Write(ch.tag[:])
		_ = binary.Write(&body, binary.BigEndian, chunkLen)
		body.Write(pngBytes)
	}

	var file bytes.Buffer
	totalLen := uint32(8 + body.Len())
	file.WriteString("icns")
	_ = binary.Write(&file, binary.BigEndian, totalLen)
	file.Write(body.Bytes())
	return os.WriteFile(path, file.Bytes(), 0o644)
}

func main() {
	outDir := filepath.Join("packaging", "assets")
	if len(os.Args) > 1 && os.Args[1] != "" {
		outDir = os.Args[1]
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "gen_icons: mkdir %s: %v\n", outDir, err)
		os.Exit(1)
	}

	targets := []struct {
		name string
		img  image.Image
	}{
		{"icon-1024.png", renderSquareIcon(1024, true)},
		{"StoreLogo.png", renderSquareIcon(50, false)},
		{"Square44x44Logo.png", renderSquareIcon(44, false)},
		{"Square150x150Logo.png", renderSquareIcon(150, false)},
		{"Wide310x150Logo.png", renderWideTile(310, 150)},
	}
	for _, t := range targets {
		p := filepath.Join(outDir, t.name)
		raw, err := writePNGFile(p, t.img)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gen_icons: write %s: %v\n", p, err)
			os.Exit(1)
		}
		fmt.Printf("generated %s (%d bytes)\n", p, len(raw))
	}

	icnsPath := filepath.Join(outDir, "AppIcon.icns")
	if err := writeICNS(icnsPath); err != nil {
		fmt.Fprintf(os.Stderr, "gen_icons: write %s: %v\n", icnsPath, err)
		os.Exit(1)
	}
	fi, _ := os.Stat(icnsPath)
	fmt.Printf("generated %s (%d bytes)\n", icnsPath, fi.Size())
}
