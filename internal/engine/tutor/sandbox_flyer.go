package tutor

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

const (
	// SandboxFlyerAnnotateID uniquely identifies Dive Makeup's first original offline sandbox.
	SandboxFlyerAnnotateID = "flyer_annotate"

	// SandboxFlyerDisplayID is the synthetic display ID used by the offline FlyerAnnotate sandbox.
	SandboxFlyerDisplayID = "sandbox-flyer"

	// SandboxFlyerWidth and SandboxFlyerHeight define the default logical sandbox canvas in DIPs.
	SandboxFlyerWidth  = 1280
	SandboxFlyerHeight = 720
)

var flyerObsSeq atomic.Uint64

// SandboxTarget defines one deterministic ground-truth defect region in desktop logical DIPs.
type SandboxTarget struct {
	ID          string
	TitleZH     string
	TitleEN     string
	PosterText  string
	LogicalRect domain.Rect
}

// SandboxSpec defines an offline, zero-network, zero-permission interactive Onboarding sandbox.
type SandboxSpec struct {
	ID          string
	DisplayID   string
	TitleZH     string
	TitleEN     string
	PromptZH    string
	PromptEN    string
	LogicalSize domain.Size
	Targets     []SandboxTarget
}

// SandboxResult holds the strictly deterministic geometric verification outcome (never model self-graded).
type SandboxResult struct {
	SandboxID      string
	Passed         bool
	MatchedTargets []string
	MissingTargets []string
	TotalRendered  int
}

// FlyerSandboxSpec returns Dive Makeup's original Clean-Room offline sandbox ("Community Coffee Workshop Flyer")
// containing three intentional poster issues for read-only visual annotation verification.
func FlyerSandboxSpec() SandboxSpec {
	return SandboxSpec{
		ID:        SandboxFlyerAnnotateID,
		DisplayID: SandboxFlyerDisplayID,
		TitleZH:   "海报纠错标注（离线沙盒）",
		TitleEN:   "Workshop Flyer Markup (Offline Sandbox)",
		PromptZH:  "请帮我圈出这张活动海报里的 3 处明显错误（日期、时间和报名链接）。",
		PromptEN:  "Please highlight the 3 obvious mistakes on this workshop flyer (date, time, and RSVP link).",
		LogicalSize: domain.Size{
			Width:  SandboxFlyerWidth,
			Height: SandboxFlyerHeight,
		},
		Targets: []SandboxTarget{
			{
				ID:          "issue-date",
				TitleZH:     "无效日期（2 月 30 日）",
				TitleEN:     "Invalid date (Feb 30)",
				PosterText:  "DATE: FEB 30, 2027",
				LogicalRect: domain.Rect{X: 160, Y: 180, Width: 260, Height: 64},
			},
			{
				ID:          "issue-time",
				TitleZH:     "倒置时间（14:00 - 13:00）",
				TitleEN:     "Reversed time (14:00 - 13:00)",
				PosterText:  "TIME: 14:00 - 13:00",
				LogicalRect: domain.Rect{X: 740, Y: 310, Width: 280, Height: 68},
			},
			{
				ID:          "issue-rsvp",
				TitleZH:     "错误链接协议（htp://）",
				TitleEN:     "Broken RSVP URL (htp://)",
				PosterText:  "RSVP: HTP://WORKSHOP.EXAMPLE",
				LogicalRect: domain.Rect{X: 380, Y: 520, Width: 360, Height: 72},
			},
		},
	}
}

// FlyerObservationOptions customizes synthetic display scaling and overlay WorkArea insets for
// cross-platform projection verification (e.g. macOS menu bar Y=25 inset or Windows 150% DPI).
type FlyerObservationOptions struct {
	ObservationID   string
	SessionID       string
	Epoch           uint64
	DisplayRevision uint64
	TargetRevision  uint64
	ScaleFactor     float64      // Defaults to 1.0 (e.g., 2.0 for macOS Retina, 1.5 for Windows 150%).
	OverlayInset    domain.Point // Overlay window origin relative to display logical origin (e.g., Y=25 on macOS).
	EncodedWidth    int          // Optional composed JPEG width (defaults to 1280).
	EncodedHeight   int          // Optional composed JPEG height (defaults to 720).
	CapturedAt      time.Time
}

// BuildFlyerSyntheticObservation creates a valid, privacy-clean ObservationSnapshot with a real
// in-memory rendered JPEG poster containing legible defect text and exact CompositionLayout —
// requiring zero OS permissions, zero network access, and zero API keys.
func BuildFlyerSyntheticObservation(opts FlyerObservationOptions) (domain.ObservationSnapshot, error) {
	spec := FlyerSandboxSpec()
	if opts.ObservationID == "" {
		opts.ObservationID = fmt.Sprintf("obs-sandbox-flyer-%d", flyerObsSeq.Add(1))
	}
	if opts.DisplayRevision == 0 {
		opts.DisplayRevision = 1
	}
	if opts.TargetRevision == 0 {
		opts.TargetRevision = 1
	}
	scale := opts.ScaleFactor
	if scale <= 0 {
		scale = 1.0
	}
	encW := opts.EncodedWidth
	if encW <= 0 {
		encW = SandboxFlyerWidth
	}
	encH := opts.EncodedHeight
	if encH <= 0 {
		encH = SandboxFlyerHeight
	}
	capturedAt := opts.CapturedAt
	if capturedAt.IsZero() {
		capturedAt = time.Now()
	}

	jpegBytes, err := renderFlyerPosterJPEG(spec, encW, encH)
	if err != nil {
		return domain.ObservationSnapshot{}, err
	}

	physW := spec.LogicalSize.Width * scale
	physH := spec.LogicalSize.Height * scale
	layout := domain.CompositionLayout{
		TopologyRevision: opts.DisplayRevision,
		EncodedSize:      domain.Size{Width: float64(encW), Height: float64(encH)},
		Tiles: []domain.DisplayTransform{
			{
				DisplayID:          spec.DisplayID,
				Authorized:         true,
				IsPrimaryActive:    true,
				TileRect:           domain.Rect{X: 0, Y: 0, Width: float64(encW), Height: float64(encH)},
				UnrotatedPanelSize: domain.Size{Width: physW, Height: physH},
				CropRect:           domain.Rect{X: 0, Y: 0, Width: physW, Height: physH},
				PhysicalBounds:     domain.Rect{X: 0, Y: 0, Width: physW, Height: physH},
				LogicalBounds:      domain.Rect{X: 0, Y: 0, Width: spec.LogicalSize.Width, Height: spec.LogicalSize.Height},
				ScaleFactor:        scale,
				RotationDegrees:    0,
				OverlayOrigin:      opts.OverlayInset,
			},
		},
	}
	if err := layout.Validate(); err != nil {
		return domain.ObservationSnapshot{}, err
	}

	return domain.ObservationSnapshot{
		ObservationID:   opts.ObservationID,
		SessionID:       opts.SessionID,
		Epoch:           opts.Epoch,
		DisplayRevision: opts.DisplayRevision,
		TargetRevision:  opts.TargetRevision,
		CapturedAt:      capturedAt,
		Layout:          layout,
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "win-sandbox-flyer",
			PID:                  1,
			ProcessStartUnixNano: 1,
			AppID:                "com.webcasa.divemakeup.sandbox",
			Title:                spec.TitleEN,
			Bounds:               domain.Rect{X: 0, Y: 0, Width: spec.LogicalSize.Width, Height: spec.LogicalSize.Height},
		},
		EncodedJPEG:  jpegBytes,
		SelfPolluted: false,
	}, nil
}

// VerifyFlyerAnnotations deterministically verifies whether rendered OverlayLocal annotations
// visibly and distinctly highlight all three ground-truth flyer defects (adjusted by overlayInset).
// Enforces command validation, visible alpha, target-relative size/overlap/sweep bounds, and
// one-to-one bipartite assignment so a single oversized box or polyline can never game grading
// (Codex P2-08, P2-09).
func VerifyFlyerAnnotations(rendered []dsl.AnnotationCommand, overlayInset domain.Point) SandboxResult {
	return verifySpecAnnotations(FlyerSandboxSpec(), rendered, overlayInset)
}

func verifySpecAnnotations(spec SandboxSpec, rendered []dsl.AnnotationCommand, overlayInset domain.Point) SandboxResult {
	res := SandboxResult{
		SandboxID:     spec.ID,
		TotalRendered: len(rendered),
	}
	const hitToleranceDIP = 8.0

	// Validate and filter to visible non-clear annotations.
	validCmds := make([]dsl.AnnotationCommand, 0, len(rendered))
	for _, raw := range rendered {
		v, err := dsl.ValidateAnnotation(raw)
		if err != nil || v.Op == dsl.AnnotClear {
			continue
		}
		if !isColorVisible(v.Color) {
			continue
		}
		validCmds = append(validCmds, v)
	}

	targetBoxes := make([]domain.Rect, len(spec.Targets))
	for i, target := range spec.Targets {
		targetBoxes[i] = domain.Rect{
			X:      target.LogicalRect.X - overlayInset.X,
			Y:      target.LogicalRect.Y - overlayInset.Y,
			Width:  target.LogicalRect.Width,
			Height: target.LogicalRect.Height,
		}
	}

	// Build bipartite adjacency: target i -> candidate valid annotation indices j.
	adj := make([][]int, len(spec.Targets))
	for i, box := range targetBoxes {
		for j, cmd := range validCmds {
			if annotationHitsTargetStrictly(cmd, box, hitToleranceDIP) {
				adj[i] = append(adj[i], j)
			}
		}
	}

	// Exact maximum bipartite matching (Kuhn's algorithm) enforces strict 1-to-1 target assignment.
	matchCmd := make([]int, len(validCmds))
	for j := range matchCmd {
		matchCmd[j] = -1
	}
	matchedTarget := make([]bool, len(spec.Targets))
	for tIdx := range spec.Targets {
		visited := make([]bool, len(validCmds))
		var dfs func(t int) bool
		dfs = func(t int) bool {
			for _, cIdx := range adj[t] {
				if visited[cIdx] {
					continue
				}
				visited[cIdx] = true
				if matchCmd[cIdx] == -1 || dfs(matchCmd[cIdx]) {
					matchCmd[cIdx] = t
					return true
				}
			}
			return false
		}
		if dfs(tIdx) {
			matchedTarget[tIdx] = true
		}
	}

	for i, target := range spec.Targets {
		if matchedTarget[i] {
			res.MatchedTargets = append(res.MatchedTargets, target.ID)
		} else {
			res.MissingTargets = append(res.MissingTargets, target.ID)
		}
	}
	res.Passed = len(res.MissingTargets) == 0 && len(res.MatchedTargets) == len(spec.Targets)
	return res
}

func isColorVisible(hex string) bool {
	if !strings.HasPrefix(hex, "#") {
		return true
	}
	h := hex[1:]
	if len(h) == 8 {
		a, err := strconv.ParseUint(h[6:8], 16, 8)
		return err == nil && a >= 0x20
	}
	return true
}

func annotationHitsTargetStrictly(cmd dsl.AnnotationCommand, target domain.Rect, tol float64) bool {
	expanded := domain.Rect{
		X:      target.X - tol,
		Y:      target.Y - tol,
		Width:  target.Width + 2*tol,
		Height: target.Height + 2*tol,
	}
	targetArea := target.Width * target.Height
	targetDiag := math.Hypot(target.Width, target.Height)

	switch cmd.Op {
	case dsl.AnnotCircle, dsl.AnnotArc:
		if len(cmd.Points) != 1 {
			return false
		}
		if cmd.Op == dsl.AnnotArc && math.Abs(cmd.EndAngle-cmd.StartAngle) < 30.0 {
			return false
		}
		// Reject tiny invisible dots AND giant offscreen-stroke circles (Codex P2-09).
		if cmd.Radius < 8.0 || cmd.Radius > targetDiag*1.2 {
			return false
		}
		cx, cy := cmd.Points[0].X, cmd.Points[0].Y
		if !expanded.Contains(domain.Point{X: cx, Y: cy}) {
			return false
		}
		return circleIntersectsRect(cx, cy, cmd.Radius+tol, target)

	case dsl.AnnotRect:
		if len(cmd.Points) != 2 {
			return false
		}
		x0 := math.Min(cmd.Points[0].X, cmd.Points[1].X)
		y0 := math.Min(cmd.Points[0].Y, cmd.Points[1].Y)
		x1 := math.Max(cmd.Points[0].X, cmd.Points[1].X)
		y1 := math.Max(cmd.Points[0].Y, cmd.Points[1].Y)
		box := domain.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
		if !box.Valid() {
			return false
		}
		// Target-relative area and overlap bounds defeat oversized spanning boxes (Codex P2-08).
		boxArea := box.Width * box.Height
		if boxArea > targetArea*3.5 {
			return false
		}
		interArea := rectIntersectionArea(box, expanded)
		return interArea >= targetArea*0.25

	case dsl.AnnotLine:
		if len(cmd.Points) != 2 {
			return false
		}
		segLen := math.Hypot(cmd.Points[1].X-cmd.Points[0].X, cmd.Points[1].Y-cmd.Points[0].Y)
		if segLen < 4.0 || segLen > targetDiag*2.5 {
			return false
		}
		return segmentIntersectsRect(cmd.Points[0], cmd.Points[1], expanded)

	case dsl.AnnotPolyline:
		if len(cmd.Points) < 2 {
			return false
		}
		minX, maxX := cmd.Points[0].X, cmd.Points[0].X
		minY, maxY := cmd.Points[0].Y, cmd.Points[0].Y
		hits := false
		for i := 0; i < len(cmd.Points); i++ {
			pt := cmd.Points[i]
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
			if i > 0 && segmentIntersectsRect(cmd.Points[i-1], pt, expanded) {
				hits = true
			}
		}
		if !hits {
			return false
		}
		bboxArea := (maxX - minX) * (maxY - minY)
		return bboxArea <= targetArea*4.0

	case dsl.AnnotLabel, dsl.AnnotPlatter:
		return len(cmd.Points) == 1 && expanded.Contains(cmd.Points[0])

	default:
		return false
	}
}

func circleIntersectsRect(cx, cy, r float64, box domain.Rect) bool {
	closestX := math.Max(box.X, math.Min(cx, box.X+box.Width))
	closestY := math.Max(box.Y, math.Min(cy, box.Y+box.Height))
	dx := cx - closestX
	dy := cy - closestY
	return dx*dx+dy*dy <= r*r
}

func rectIntersectionArea(a, b domain.Rect) float64 {
	x0 := math.Max(a.X, b.X)
	y0 := math.Max(a.Y, b.Y)
	x1 := math.Min(a.X+a.Width, b.X+b.Width)
	y1 := math.Min(a.Y+a.Height, b.Y+b.Height)
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	return (x1 - x0) * (y1 - y0)
}

// segmentIntersectsRect implements Liang-Barsky parametric clipping against [box.X, box.X+W] x [box.Y, box.Y+H].
func segmentIntersectsRect(p0, p1 domain.Point, box domain.Rect) bool {
	dx := p1.X - p0.X
	dy := p1.Y - p0.Y
	t0, t1 := 0.0, 1.0
	checks := [4][2]float64{
		{-dx, p0.X - box.X},
		{dx, box.X + box.Width - p0.X},
		{-dy, p0.Y - box.Y},
		{dy, box.Y + box.Height - p0.Y},
	}
	for _, c := range checks {
		p, q := c[0], c[1]
		if p == 0 {
			if q < 0 {
				return false
			}
			continue
		}
		r := q / p
		if p < 0 {
			if r > t1 {
				return false
			}
			if r > t0 {
				t0 = r
			}
		} else {
			if r < t0 {
				return false
			}
			if r < t1 {
				t1 = r
			}
		}
	}
	return t0 <= t1
}

func renderFlyerPosterJPEG(spec SandboxSpec, w, h int) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 248, G: 245, B: 238, A: 255}}, image.Point{}, draw.Src)

	headerH := int(math.Round(float64(h) * 0.14))
	draw.Draw(img, image.Rect(0, 0, w, headerH), &image.Uniform{C: color.RGBA{R: 30, G: 41, B: 59, A: 255}}, image.Point{}, draw.Src)

	sx := float64(w) / spec.LogicalSize.Width
	sy := float64(h) / spec.LogicalSize.Height
	glyphScale := int(math.Max(1, math.Round(2.0*math.Min(sx, sy))))
	drawBitmapText(img, int(math.Round(40*sx)), int(math.Round(30*sy)), "COMMUNITY COFFEE WORKSHOP", glyphScale+1, color.RGBA{R: 248, G: 250, B: 252, A: 255})

	cardColors := []color.RGBA{
		{R: 254, G: 226, B: 226, A: 255},
		{R: 254, G: 243, B: 199, A: 255},
		{R: 219, G: 234, B: 254, A: 255},
	}
	ink := color.RGBA{R: 15, G: 23, B: 42, A: 255}
	for i, t := range spec.Targets {
		x0 := int(math.Round(t.LogicalRect.X * sx))
		y0 := int(math.Round(t.LogicalRect.Y * sy))
		x1 := int(math.Round((t.LogicalRect.X + t.LogicalRect.Width) * sx))
		y1 := int(math.Round((t.LogicalRect.Y + t.LogicalRect.Height) * sy))
		draw.Draw(img, image.Rect(x0, y0, x1, y1), &image.Uniform{C: cardColors[i%len(cardColors)]}, image.Point{}, draw.Src)
		// Render legible original defect copy right inside each card (Codex P2-10).
		drawBitmapText(img, x0+int(math.Round(12*sx)), y0+int(math.Round(22*sy)), t.PosterText, glyphScale, ink)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 82}); err != nil {
		return nil, fmt.Errorf("sandbox: encode synthetic flyer JPEG: %w", err)
	}
	return buf.Bytes(), nil
}

// Clean-room minimal 5x7 uppercase ASCII bitmap font for rendering legible offline sandbox text.
var bitmapFont5x7 = map[rune][7]uint8{
	' ': {0, 0, 0, 0, 0, 0, 0},
	'+': {0, 0x04, 0x04, 0x1F, 0x04, 0x04, 0},
	'-': {0, 0, 0, 0x1F, 0, 0, 0},
	'.': {0, 0, 0, 0, 0, 0x0C, 0x0C},
	',': {0, 0, 0, 0, 0, 0x04, 0x08},
	':': {0, 0x0C, 0x0C, 0, 0x0C, 0x0C, 0},
	'/': {0x01, 0x02, 0x04, 0x04, 0x08, 0x10, 0},
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x06, 0x08, 0x10, 0x1F},
	'3': {0x1E, 0x01, 0x01, 0x0E, 0x01, 0x01, 0x1E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x0E, 0x10, 0x1E, 0x11, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x01, 0x0E},
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x1E},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'G': {0x0E, 0x11, 0x10, 0x17, 0x11, 0x11, 0x0F},
	'H': {0x11, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'J': {0x07, 0x02, 0x02, 0x02, 0x12, 0x12, 0x0C},
	'K': {0x11, 0x12, 0x14, 0x18, 0x14, 0x12, 0x11},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x19, 0x15, 0x13, 0x11, 0x11, 0x11},
	'O': {0x0E, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'Q': {0x0E, 0x11, 0x11, 0x11, 0x15, 0x12, 0x0D},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'U': {0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x0E},
	'V': {0x11, 0x11, 0x11, 0x11, 0x11, 0x0A, 0x04},
	'W': {0x11, 0x11, 0x11, 0x15, 0x15, 0x1B, 0x11},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'Y': {0x11, 0x11, 0x0A, 0x04, 0x04, 0x04, 0x04},
	'Z': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x10, 0x1F},
}

func drawBitmapText(img *image.RGBA, x, y int, text string, scale int, c color.RGBA) {
	if scale < 1 {
		scale = 1
	}
	cursorX := x
	for _, r := range strings.ToUpper(text) {
		glyph, ok := bitmapFont5x7[r]
		if !ok {
			cursorX += 6 * scale
			continue
		}
		for row := 0; row < 7; row++ {
			bits := glyph[row]
			for col := 0; col < 5; col++ {
				if (bits & (1 << uint(4-col))) != 0 {
					px := cursorX + col*scale
					py := y + row*scale
					for dy := 0; dy < scale; dy++ {
						for dx := 0; dx < scale; dx++ {
							if image.Pt(px+dx, py+dy).In(img.Bounds()) {
								img.SetRGBA(px+dx, py+dy, c)
							}
						}
					}
				}
			}
		}
		cursorX += 6 * scale
	}
}
