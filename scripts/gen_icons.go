//go:build ignore

// Pure-Go Apache-2.0 Clean-Room icon generator for Dive Makeup desktop packages.
// Generates deterministic macOS AppIcon.icns (PNG-embedded icp4..ic10 chunks) and
// Windows MSIX visual assets (StoreLogo, Square44x44Logo, Square150x150Logo, Wide310x150Logo).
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

// distToSegment computes Euclidean distance from (px,py) to line segment (ax,ay)-(bx,by).
func distToSegment(px, py, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	wx, wy := px-ax, py-ay
	l2 := vx*vx + vy*vy
	if l2 == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	t := clamp01((wx*vx + wy*vy) / l2)
	cx, cy := ax+t*vx, ay+t*vy
	return math.Hypot(px-cx, py-cy)
}

// renderSquareIcon renders the original Dive Makeup geometric guidance compass emblem at size x size.
func renderSquareIcon(size int, roundedFrame bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fsize := float64(size)
	aa := 1.5 / fsize

	for y := 0; y < size; y++ {
		ny := (float64(y)+0.5)/fsize*2.0 - 1.0 // [-1, 1]
		for x := 0; x < size; x++ {
			nx := (float64(x)+0.5)/fsize*2.0 - 1.0 // [-1, 1]

			// 1. Rounded superellipse background badge (deep slate -> oceanic cobalt gradient).
			bgAlpha := 1.0
			if roundedFrame {
				// Superellipse n=4.6 gives crisp native macOS/Windows squircle feel.
				const r = 0.88
				d := math.Pow(math.Pow(math.Abs(nx/r), 4.6)+math.Pow(math.Abs(ny/r), 4.6), 1.0/4.6)
				bgAlpha = 1.0 - smoothstep(1.0-aa*2.0, 1.0+aa*2.0, d)
			}
			if bgAlpha <= 0 {
				continue
			}

			gradT := clamp01((nx*0.35 + ny*0.65 + 1.0) * 0.5)
			bg := color.NRGBA{
				R: uint8(math.Round(lerp(15, 22, gradT))),
				G: uint8(math.Round(lerp(28, 66, gradT))),
				B: uint8(math.Round(lerp(56, 138, gradT))),
				A: uint8(math.Round(bgAlpha * 255)),
			}

			// Subtle inner radial glow near top-left.
			glowDist := math.Hypot(nx+0.28, ny+0.32)
			glowA := (1.0 - smoothstep(0.0, 1.15, glowDist)) * 0.28 * bgAlpha
			if glowA > 0 {
				bg = blendOver(bg, color.NRGBA{R: 56, G: 189, B: 248, A: uint8(math.Round(glowA * 255))})
			}

			// Crisp inner squircle rim highlight.
			if roundedFrame {
				const r = 0.855
				d := math.Pow(math.Pow(math.Abs(nx/r), 4.6)+math.Pow(math.Abs(ny/r), 4.6), 1.0/4.6)
				rimA := (1.0 - smoothstep(0.0, 0.025+aa*2.0, math.Abs(d-1.0))) * 0.22 * bgAlpha
				if rimA > 0 {
					bg = blendOver(bg, color.NRGBA{R: 186, G: 230, B: 253, A: uint8(math.Round(rimA * 255))})
				}
			}

			// 2. Concentric guidance ring with intentional open notch at bottom-right (for focus arrow).
			dist := math.Hypot(nx, ny)
			angle := math.Atan2(ny, nx)
			const ringR = 0.50
			const ringHalfW = 0.085
			inNotch := angle > 0.30 && angle < 1.28
			if !inNotch {
				ringD := math.Abs(dist - ringR)
				ringA := 1.0 - smoothstep(ringHalfW-aa*2.0, ringHalfW+aa*2.0, ringD)
				if ringA > 0 {
					ringColorT := clamp01((nx + 0.6) / 1.2)
					ringCol := color.NRGBA{
						R: uint8(math.Round(lerp(224, 125, ringColorT))),
						G: uint8(math.Round(lerp(242, 211, ringColorT))),
						B: uint8(math.Round(lerp(254, 252, ringColorT))),
						A: uint8(math.Round(ringA * bgAlpha * 255)),
					}
					bg = blendOver(bg, ringCol)
				}
			}

			// 3. Center beacon dot (bright white-sky core).
			dotA := 1.0 - smoothstep(0.15-aa*2.0, 0.15+aa*2.0, dist)
			if dotA > 0 {
				bg = blendOver(bg, color.NRGBA{
					R: 248,
					G: 250,
					B: 252,
					A: uint8(math.Round(dotA * bgAlpha * 255)),
				})
			}

			// 4. Clean geometric focus chevron pointing toward center from bottom-right notch.
			// Two crisp diagonal strokes meeting at tip (0.28, 0.28) with warm amber accent (#F59E0B -> #38BDF8).
			s1 := distToSegment(nx, ny, 0.25, 0.25, 0.56, 0.34)
			s2 := distToSegment(nx, ny, 0.25, 0.25, 0.34, 0.56)
			s3 := distToSegment(nx, ny, 0.30, 0.30, 0.58, 0.58)
			chevD := math.Min(math.Min(s1, s2), s3)
			chevA := 1.0 - smoothstep(0.055-aa*2.0, 0.055+aa*2.0, chevD)
			if chevA > 0 {
				bg = blendOver(bg, color.NRGBA{
					R: 56,
					G: 189,
					B: 248,
					A: uint8(math.Round(chevA * bgAlpha * 255)),
				})
			}

			img.SetNRGBA(x, y, bg)
		}
	}
	return img
}

// renderWideTile creates the 310x150 Windows MSIX wide tile centering the Clean-Room emblem.
func renderWideTile(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			t := clamp01((float64(x)/float64(w)*0.5 + float64(y)/float64(h)*0.5))
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(lerp(15, 22, t))),
				G: uint8(math.Round(lerp(28, 66, t))),
				B: uint8(math.Round(lerp(56, 138, t))),
				A: 255,
			})
		}
	}
	markSize := int(math.Round(float64(h) * 0.78))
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
