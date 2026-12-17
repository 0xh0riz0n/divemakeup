package tutor

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

const (
	// SandboxGuideFinderID uniquely identifies Dive Makeup's second original offline sandbox.
	SandboxGuideFinderID = "guide_finder"
	// SandboxGuideFinderDisplayID is the synthetic display ID for GuideFinder.
	SandboxGuideFinderDisplayID = "sandbox-guide-finder"

	// SandboxMockFormID uniquely identifies Dive Makeup's third original offline sandbox.
	SandboxMockFormID = "mock_form"
	// SandboxMockFormDisplayID is the synthetic display ID for MockForm.
	SandboxMockFormDisplayID = "sandbox-mock-form"
)

// GuideFinderSandboxSpec returns Dive Makeup's original Clean-Room offline sandbox ("Podcast Desk Control Panel")
// verifying read-only UI element discovery across a dense multi-region control console.
func GuideFinderSandboxSpec() SandboxSpec {
	return SandboxSpec{
		ID:        SandboxGuideFinderID,
		DisplayID: SandboxGuideFinderDisplayID,
		TitleZH:   "控件导航定位（离线沙盒）",
		TitleEN:   "Control Panel Guide Finder (Offline Sandbox)",
		PromptZH:  "请帮我在调音台画面里标出这 3 个控制入口：输入增益、降噪门限和导出主母带按钮。",
		PromptEN:  "Please highlight the 3 controls on this audio desk: Input Gain, Noise Gate, and Export Master WAV.",
		LogicalSize: domain.Size{
			Width:  SandboxFlyerWidth,
			Height: SandboxFlyerHeight,
		},
		Targets: []SandboxTarget{
			{
				ID:          "ctrl-gain-trim",
				TitleZH:     "输入增益（INPUT GAIN +0DB）",
				TitleEN:     "Input Gain Trim (INPUT GAIN +0DB)",
				PosterText:  "INPUT GAIN +0DB",
				LogicalRect: domain.Rect{X: 110, Y: 170, Width: 260, Height: 74},
			},
			{
				ID:          "ctrl-noise-gate",
				TitleZH:     "降噪门限（NOISE GATE -42DB）",
				TitleEN:     "Noise Gate Threshold (NOISE GATE -42DB)",
				PosterText:  "NOISE GATE -42DB",
				LogicalRect: domain.Rect{X: 500, Y: 300, Width: 280, Height: 74},
			},
			{
				ID:          "ctrl-export-wav",
				TitleZH:     "导出母带（EXPORT MASTER WAV）",
				TitleEN:     "Export Master (EXPORT MASTER WAV)",
				PosterText:  "EXPORT MASTER WAV",
				LogicalRect: domain.Rect{X: 890, Y: 530, Width: 290, Height: 72},
			},
		},
	}
}

// MockFormSandboxSpec returns Dive Makeup's original Clean-Room offline sandbox ("Team Travel Expense Review")
// verifying read-only form audit guidance without executing any OS write actions.
func MockFormSandboxSpec() SandboxSpec {
	return SandboxSpec{
		ID:        SandboxMockFormID,
		DisplayID: SandboxMockFormDisplayID,
		TitleZH:   "表单只读稽核（离线沙盒）",
		TitleEN:   "Expense Form Audit (Offline Sandbox)",
		PromptZH:  "请只读检查这张差旅报销表单，圈出需要人工修正的 3 处异常字段（币种、金额、发票附件）。",
		PromptEN:  "Inspect this travel expense form read-only and highlight the 3 invalid fields (currency, amount, receipt).",
		LogicalSize: domain.Size{
			Width:  SandboxFlyerWidth,
			Height: SandboxFlyerHeight,
		},
		Targets: []SandboxTarget{
			{
				ID:          "form-currency",
				TitleZH:     "无效币种代码（USX）",
				TitleEN:     "Invalid currency code (USX)",
				PosterText:  "CURRENCY: USX",
				LogicalRect: domain.Rect{X: 180, Y: 200, Width: 260, Height: 68},
			},
			{
				ID:          "form-amount",
				TitleZH:     "负数报销总额（-420.00）",
				TitleEN:     "Negative total amount (-420.00)",
				PosterText:  "TOTAL: -420.00",
				LogicalRect: domain.Rect{X: 670, Y: 350, Width: 270, Height: 68},
			},
			{
				ID:          "form-receipt",
				TitleZH:     "缺少发票附件（MISSING）",
				TitleEN:     "Missing receipt attachment (MISSING)",
				PosterText:  "RECEIPT: MISSING",
				LogicalRect: domain.Rect{X: 240, Y: 520, Width: 310, Height: 70},
			},
		},
	}
}

// AllSandboxes returns all 3 Clean-Room original M1 offline sandboxes in canonical order.
func AllSandboxes() []SandboxSpec {
	return []SandboxSpec{
		FlyerSandboxSpec(),
		GuideFinderSandboxSpec(),
		MockFormSandboxSpec(),
	}
}

// SandboxByID looks up one of the 3 canonical M1 sandboxes by ID.
func SandboxByID(id string) (SandboxSpec, bool) {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case SandboxFlyerAnnotateID:
		return FlyerSandboxSpec(), true
	case SandboxGuideFinderID:
		return GuideFinderSandboxSpec(), true
	case SandboxMockFormID:
		return MockFormSandboxSpec(), true
	default:
		return SandboxSpec{}, false
	}
}

// SandboxByDisplayID resolves a synthetic sandbox spec from its DisplayID.
func SandboxByDisplayID(displayID string) (SandboxSpec, bool) {
	switch strings.TrimSpace(displayID) {
	case SandboxFlyerDisplayID:
		return FlyerSandboxSpec(), true
	case SandboxGuideFinderDisplayID:
		return GuideFinderSandboxSpec(), true
	case SandboxMockFormDisplayID:
		return MockFormSandboxSpec(), true
	default:
		return SandboxSpec{}, false
	}
}

// BuildSandboxObservation generates a privacy-clean, zero-network, zero-permission ObservationSnapshot
// for any of the 3 M1 offline sandboxes (FlyerAnnotate, GuideFinder, MockForm).
func BuildSandboxObservation(sandboxID string, opts FlyerObservationOptions) (domain.ObservationSnapshot, error) {
	spec, ok := SandboxByID(sandboxID)
	if !ok {
		return domain.ObservationSnapshot{}, fmt.Errorf("sandbox: unknown sandbox id %q", sandboxID)
	}
	if opts.ObservationID == "" {
		opts.ObservationID = fmt.Sprintf("obs-sandbox-%s-%d", spec.ID, flyerObsSeq.Add(1))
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
		encW = int(spec.LogicalSize.Width)
	}
	encH := opts.EncodedHeight
	if encH <= 0 {
		encH = int(spec.LogicalSize.Height)
	}
	capturedAt := opts.CapturedAt
	if capturedAt.IsZero() {
		capturedAt = time.Now()
	}

	jpegBytes, err := renderSandboxPosterJPEG(spec, encW, encH)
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
			WindowID:             "win-" + spec.DisplayID,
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

// VerifySandboxAnnotations deterministically grades rendered OverlayLocal annotations against any
// of the 3 M1 offline sandboxes using the strict 1-to-1 bipartite anti-gaming matcher.
func VerifySandboxAnnotations(sandboxID string, rendered []dsl.AnnotationCommand, overlayInset domain.Point) SandboxResult {
	spec, ok := SandboxByID(sandboxID)
	if !ok {
		return SandboxResult{
			SandboxID:     sandboxID,
			Passed:        false,
			TotalRendered: len(rendered),
		}
	}
	return verifySpecAnnotations(spec, rendered, overlayInset)
}

func renderSandboxPosterJPEG(spec SandboxSpec, w, h int) ([]byte, error) {
	if spec.ID == SandboxFlyerAnnotateID {
		return renderFlyerPosterJPEG(spec, w, h)
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var bg, header, titleCol color.RGBA
	var headerText string
	var cardColors []color.RGBA

	switch spec.ID {
	case SandboxGuideFinderID:
		bg = color.RGBA{R: 15, G: 23, B: 42, A: 255}
		header = color.RGBA{R: 30, G: 58, B: 138, A: 255}
		titleCol = color.RGBA{R: 248, G: 250, B: 252, A: 255}
		headerText = "PODCAST AUDIO DESK"
		cardColors = []color.RGBA{
			{R: 186, G: 230, B: 253, A: 255},
			{R: 167, G: 243, B: 208, A: 255},
			{R: 253, G: 230, B: 138, A: 255},
		}
	default: // SandboxMockFormID
		bg = color.RGBA{R: 241, G: 245, B: 249, A: 255}
		header = color.RGBA{R: 15, G: 118, B: 110, A: 255}
		titleCol = color.RGBA{R: 248, G: 250, B: 252, A: 255}
		headerText = "TRAVEL EXPENSE REVIEW"
		cardColors = []color.RGBA{
			{R: 254, G: 226, B: 226, A: 255},
			{R: 254, G: 243, B: 199, A: 255},
			{R: 224, G: 231, B: 255, A: 255},
		}
	}

	draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	headerH := int(math.Round(float64(h) * 0.14))
	draw.Draw(img, image.Rect(0, 0, w, headerH), &image.Uniform{C: header}, image.Point{}, draw.Src)

	sx := float64(w) / spec.LogicalSize.Width
	sy := float64(h) / spec.LogicalSize.Height
	glyphScale := int(math.Max(1, math.Round(2.0*math.Min(sx, sy))))
	drawBitmapText(img, int(math.Round(40*sx)), int(math.Round(30*sy)), headerText, glyphScale+1, titleCol)

	ink := color.RGBA{R: 15, G: 23, B: 42, A: 255}
	for i, t := range spec.Targets {
		x0 := int(math.Round(t.LogicalRect.X * sx))
		y0 := int(math.Round(t.LogicalRect.Y * sy))
		x1 := int(math.Round((t.LogicalRect.X + t.LogicalRect.Width) * sx))
		y1 := int(math.Round((t.LogicalRect.Y + t.LogicalRect.Height) * sy))
		draw.Draw(img, image.Rect(x0, y0, x1, y1), &image.Uniform{C: cardColors[i%len(cardColors)]}, image.Point{}, draw.Src)
		drawBitmapText(img, x0+int(math.Round(12*sx)), y0+int(math.Round(22*sy)), t.PosterText, glyphScale, ink)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 82}); err != nil {
		return nil, fmt.Errorf("sandbox: encode synthetic %s JPEG: %w", spec.ID, err)
	}
	return buf.Bytes(), nil
}
