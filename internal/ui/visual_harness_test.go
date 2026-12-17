package ui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
)

const (
	visualCanaryAPIKey = "sk-canary-test-secret-9f8e7d6c5b4a"
	visualCanaryNonce  = "canary-nonce-1a2b3c4d5e6f7a8b"
)

type visualEvidenceKind string

const (
	evMyGoRaster       visualEvidenceKind = "mygo_raster"
	evSandboxComposite visualEvidenceKind = "sandbox_composite"
	evDiagnosticCard   visualEvidenceKind = "diagnostic_card"
)

type visualAssertKind string

const (
	assertChanged          visualAssertKind = "changed"
	assertUnchanged        visualAssertKind = "unchanged"
	assertAppeared         visualAssertKind = "appeared"
	assertDisappeared      visualAssertKind = "disappeared"
	assertBaselineRestored visualAssertKind = "baseline_restored"
	assertStateOnly        visualAssertKind = "state_only"
	assertSemantic         visualAssertKind = "semantic"
)

type visualScreenshotMeta struct {
	File          string  `json:"file"`
	Width         int     `json:"width"`
	Height        int     `json:"height"`
	SHA256        string  `json:"sha256"`
	UniqueColors  int     `json:"unique_colors"`
	NonBlankRatio float64 `json:"non_blank_ratio"`
	Caption       string  `json:"caption"`
}

type visualCaseRecord struct {
	CaseID          string                 `json:"case_id"`
	Domain          string                 `json:"domain"`
	Title           string                 `json:"title"`
	Status          string                 `json:"status"`
	Platform        string                 `json:"platform"`
	EvidenceKind    visualEvidenceKind     `json:"evidence_kind"`
	AssertKind      visualAssertKind       `json:"assert_kind"`
	DurationMS      float64                `json:"duration_ms"`
	PixelDiffRatio  *float64               `json:"pixel_diff_ratio,omitempty"`
	Assertions      []string               `json:"assertions"`
	Screenshots     []visualScreenshotMeta `json:"screenshots"`
	DiagnosticLines []string               `json:"diagnostic_lines,omitempty"`
	TimestampUTC    string                 `json:"timestamp_utc"`
}

func visualOutDir() string {
	return strings.TrimSpace(os.Getenv("DIVEMAKEUP_VISUAL_OUT"))
}

func visualCaptureEnabled() bool {
	return visualOutDir() != ""
}

func newVisualTester(t *testing.T, view func(), width, height float32) *mygoui.Tester {
	t.Helper()
	mygoui.TakeTurn(t)
	tt := mygoui.NewTester(view, width, height)
	t.Cleanup(func() { tt.Close() })
	if visualCaptureEnabled() {
		tt.SetScale(2)
	}
	tt.Frame()
	return tt
}

func checkMyGoReactivityHygiene(t *testing.T, tt *mygoui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("MyGo untracked Signal reads detected: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("MyGo static effects detected: %v", se)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("MyGo owned writes detected: %v", ow)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Fatalf("MyGo store writes detected: %v", sw)
	}
}

func checkNoCanaryInTexts(t *testing.T, tt *mygoui.Tester) {
	t.Helper()
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, visualCanaryAPIKey) || strings.Contains(txt, visualCanaryNonce) {
			t.Fatal("SECURITY FAILURE (Artifact Security Gate): canary secret leaked into rendered UI text tree")
		}
	}
}

func rasterizeFrame(t *testing.T, tt *mygoui.Tester, expectedDIPW, expectedDIPH int) *image.RGBA {
	t.Helper()
	tt.Frame()
	checkMyGoReactivityHygiene(t, tt)
	checkNoCanaryInTexts(t, tt)
	img := tt.Image()
	scale := 1
	if visualCaptureEnabled() {
		scale = 2
	}
	wantW := expectedDIPW * scale
	wantH := expectedDIPH * scale
	if img.Bounds().Dx() != wantW || img.Bounds().Dy() != wantH {
		t.Fatalf("unexpected raster dimensions: got %dx%d want %dx%d", img.Bounds().Dx(), img.Bounds().Dy(), wantW, wantH)
	}
	return img
}

func imageStats(img image.Image) (uniqueColors int, nonBlankRatio float64) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	stepX := max(1, w/160)
	stepY := max(1, h/160)
	seen := make(map[uint32]struct{}, 256)
	bg := color.RGBAModel.Convert(img.At(b.Min.X, b.Min.Y)).(color.RGBA)
	total := 0
	nonBG := 0
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			key := uint32(c.R>>3)<<15 | uint32(c.G>>3)<<10 | uint32(c.B>>3)<<5 | uint32(c.A>>3)
			seen[key] = struct{}{}
			total++
			if absDiffU8(c.R, bg.R) > 6 || absDiffU8(c.G, bg.G) > 6 || absDiffU8(c.B, bg.B) > 6 || absDiffU8(c.A, bg.A) > 6 {
				nonBG++
			}
		}
	}
	if total == 0 {
		return len(seen), 0
	}
	return len(seen), float64(nonBG) / float64(total)
}

func absDiffU8(a, b uint8) uint8 {
	if a >= b {
		return a - b
	}
	return b - a
}

// pixelDiffRatio computes the fraction of pixels differing by > tol in any RGBA channel,
// optionally restricted to an ROI rectangle (when roi.Empty(), compares full image).
func pixelDiffRatio(a, b *image.RGBA, roi image.Rectangle, tol uint8) float64 {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return 1.0
	}
	rect := a.Bounds()
	if !roi.Empty() {
		rect = rect.Intersect(roi)
	}
	if rect.Empty() {
		return 0
	}
	total := rect.Dx() * rect.Dy()
	changed := 0
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			ca := a.RGBAAt(x, y)
			cb := b.RGBAAt(x, y)
			if absDiffU8(ca.R, cb.R) > tol || absDiffU8(ca.G, cb.G) > tol || absDiffU8(ca.B, cb.B) > tol || absDiffU8(ca.A, cb.A) > tol {
				changed++
			}
		}
	}
	return float64(changed) / float64(total)
}

// renderOverlayTransparentRGBA uses exact dual-background alpha matting (over #000000 and #FFFFFF)
// because MyGo's headless ui.Tester fills transparent root surfaces with opaque white.
// This recovers mathematically exact alpha and RGB for translucent rectangles, anti-aliased strokes,
// and pure white label glyphs while keeping untouched pixels 100% transparent.
func renderOverlayTransparentRGBA(t *testing.T, store *OverlayStore, w, h int) *image.RGBA {
	t.Helper()
	renderOn := func(hex string) *image.RGBA {
		tt := newVisualTester(t, func() {
			mygoui.Box().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex(hex)))).Children(func() {
				RenderOverlay(store)
			})
		}, float32(w), float32(h))
		return rasterizeFrame(t, tt, w, h)
	}
	onBlack := renderOn("#000000")
	onWhite := renderOn("#FFFFFF")
	b := onBlack.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			cb := onBlack.RGBAAt(b.Min.X+x, b.Min.Y+y)
			cw := onWhite.RGBAAt(b.Min.X+x, b.Min.Y+y)
			dR := float64(cw.R) - float64(cb.R)
			dG := float64(cw.G) - float64(cb.G)
			dB := float64(cw.B) - float64(cb.B)
			invAlpha := (dR + dG + dB) / (3.0 * 255.0)
			alpha := 1.0 - invAlpha
			if alpha < 0.01 {
				continue
			}
			if alpha > 1.0 {
				alpha = 1.0
			}
			clamp := func(v float64) uint8 {
				if v < 0 {
					return 0
				}
				if v > 255 {
					return 255
				}
				return uint8(math.Round(v))
			}
			out.SetRGBA(x, y, color.RGBA{
				R: clamp(float64(cb.R) / alpha),
				G: clamp(float64(cb.G) / alpha),
				B: clamp(float64(cb.B) / alpha),
				A: clamp(alpha * 255.0),
			})
		}
	}
	return out
}

// compositeOverSolid alpha-composites a transparent overlay over a clean dark slate backdrop
// so human reviewers can see transparent GPU vector annotations clearly alongside raw assertions.
func compositeOverSolid(fg image.Image, bgCol color.RGBA) *image.RGBA {
	b := fg.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), &image.Uniform{C: bgCol}, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), fg, b.Min, draw.Over)
	return out
}

// compositeOverlayOnJPEG decodes a real sandbox JPEG observation and composites the rendered
// MyGo Overlay RGBA over it (scaling overlay coordinates to match JPEG dimensions if needed).
func compositeOverlayOnJPEG(t *testing.T, jpegBytes []byte, overlayRGBA *image.RGBA) *image.RGBA {
	t.Helper()
	bg, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		t.Fatalf("decode sandbox JPEG: %v", err)
	}
	b := bg.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), bg, b.Min, draw.Src)
	if overlayRGBA == nil {
		return out
	}
	ob := overlayRGBA.Bounds()
	ow, oh := ob.Dx(), ob.Dy()
	if ow <= 0 || oh <= 0 {
		return out
	}
	// Nearest-or-exact pixel alpha blend matching overlay DIP/HiDPI raster to sandbox canvas.
	for y := 0; y < h; y++ {
		sy := ob.Min.Y + (y*oh)/h
		for x := 0; x < w; x++ {
			sx := ob.Min.X + (x*ow)/w
			src := overlayRGBA.RGBAAt(sx, sy)
			if src.A == 0 {
				continue
			}
			dst := out.RGBAAt(x, y)
			alpha := float64(src.A) / 255.0
			inv := 1.0 - alpha
			out.SetRGBA(x, y, color.RGBA{
				R: uint8(math.Round(float64(src.R)*alpha + float64(dst.R)*inv)),
				G: uint8(math.Round(float64(src.G)*alpha + float64(dst.G)*inv)),
				B: uint8(math.Round(float64(src.B)*alpha + float64(dst.B)*inv)),
				A: 255,
			})
		}
	}
	return out
}

func saveVisualPNG(t *testing.T, filename string, img image.Image, caption string, requireNonBlank bool) visualScreenshotMeta {
	t.Helper()
	uniq, ratio := imageStats(img)
	if requireNonBlank && uniq < 2 {
		t.Fatalf("visual blank-frame guard failed for %s: unique_colors=%d ratio=%.4f", filename, uniq, ratio)
	}
	b := img.Bounds()
	meta := visualScreenshotMeta{
		File:          filename,
		Width:         b.Dx(),
		Height:        b.Dy(),
		UniqueColors:  uniq,
		NonBlankRatio: math.Round(ratio*10000) / 10000,
		Caption:       caption,
	}
	outDir := visualOutDir()
	if outDir == "" {
		return meta
	}
	shotsDir := filepath.Join(outDir, "screenshots")
	if err := os.MkdirAll(shotsDir, 0o755); err != nil {
		t.Fatalf("mkdir screenshots: %v", err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png %s: %v", filename, err)
	}
	// Re-decode check ensures valid PNG bytes before committing to disk.
	if _, err := png.Decode(bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatalf("verify png decode %s: %v", filename, err)
	}
	sum := sha256.Sum256(buf.Bytes())
	meta.SHA256 = hex.EncodeToString(sum[:])
	dst := filepath.Join(shotsDir, filename)
	if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write png %s: %v", filename, err)
	}
	return meta
}

func writeVisualCaseRecord(t *testing.T, rec visualCaseRecord) {
	t.Helper()
	outDir := visualOutDir()
	if outDir == "" {
		return
	}
	rec.Platform = runtime.GOOS + "-" + runtime.GOARCH
	rec.TimestampUTC = time.Now().UTC().Format(time.RFC3339)
	if rec.Status == "" {
		rec.Status = "PASS"
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		t.Fatalf("marshal case %s: %v", rec.CaseID, err)
	}
	// Artifact Security Gate pre-write check: never let canary tokens land in case JSON.
	if bytes.Contains(raw, []byte(visualCanaryAPIKey)) || bytes.Contains(raw, []byte(visualCanaryNonce)) {
		t.Fatalf("SECURITY FAILURE: case %s JSON contained canary secret!", rec.CaseID)
	}
	casesDir := filepath.Join(outDir, "cases")
	if err := os.MkdirAll(casesDir, 0o755); err != nil {
		t.Fatalf("mkdir cases: %v", err)
	}
	if err := os.WriteFile(filepath.Join(casesDir, fmt.Sprintf("%s.json", rec.CaseID)), raw, 0o644); err != nil {
		t.Fatalf("write case %s: %v", rec.CaseID, err)
	}
}

func floatPtr(v float64) *float64 {
	r := math.Round(v*100000) / 100000
	return &r
}
