package dsl

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	strokeSafetyPadPx = 12.0 // Conservative stroke/arrowhead/anti-alias safety pad for password-box exclusion
)

var (
	// ErrCannotInferAnnotationOp is returned when a duck-typed annotation object lacks sufficient geometry to infer an op.
	ErrCannotInferAnnotationOp = errors.New("dsl: cannot infer annotation op from payload (fail-closed)")
	// ErrAnnotationOverPasswordRect forbids drawing annotations on top of password/sensitive input controls.
	ErrAnnotationOverPasswordRect = errors.New("dsl: annotation overlaps sensitive/password control (forbidden)")
	// ErrExpectationFailed indicates a deterministic whiteboard Expect assertion failed.
	ErrExpectationFailed = errors.New("dsl: whiteboard expectation assertion failed")
)

// InferAnnotationFromMap parses a lightweight model JSON map that may omit the explicit "op" field,
// inferring the exact read-only AnnotationOp from geometric attributes and validating via ValidateAnnotation.
func InferAnnotationFromMap(raw map[string]any) (AnnotationCommand, error) {
	if len(raw) == 0 {
		return AnnotationCommand{}, ErrCannotInferAnnotationOp
	}
	cmd := AnnotationCommand{
		ID:    stringField(raw, "id"),
		Color: stringField(raw, "color"),
		Text:  stringField(raw, "text"),
	}
	if cmd.Text == "" {
		cmd.Text = stringField(raw, "label")
	}

	opStr := strings.ToLower(strings.TrimSpace(stringField(raw, "op")))
	if opStr == "" {
		opStr = strings.ToLower(strings.TrimSpace(stringField(raw, "type")))
	}

	pts := extractPoints(raw)
	radius, hasRadius := floatField(raw, "radius")
	if !hasRadius {
		radius, hasRadius = floatField(raw, "r")
	}
	startAng, hasStart := floatField(raw, "start_angle")
	endAng, hasEnd := floatField(raw, "end_angle")
	x, hasX := floatField(raw, "x")
	y, hasY := floatField(raw, "y")
	cx, hasCX := floatField(raw, "cx")
	cy, hasCY := floatField(raw, "cy")
	w, hasW := floatField(raw, "width")
	if !hasW {
		w, hasW = floatField(raw, "w")
	}
	h, hasH := floatField(raw, "height")
	if !hasH {
		h, hasH = floatField(raw, "h")
	}
	x1, hasX1 := floatField(raw, "x1")
	y1, hasY1 := floatField(raw, "y1")
	x2, hasX2 := floatField(raw, "x2")
	y2, hasY2 := floatField(raw, "y2")

	// Normalize inferred geometry when explicit op is missing.
	if opStr == "" {
		switch {
		case hasStart && hasEnd && hasRadius:
			opStr = string(AnnotArc)
		case hasRadius && ((hasCX && hasCY) || (hasX && hasY) || len(pts) == 1):
			opStr = string(AnnotCircle)
		case hasX && hasY && hasW && hasH:
			opStr = string(AnnotRect)
		case hasX1 && hasY1 && hasX2 && hasY2:
			opStr = string(AnnotLine)
		case len(pts) >= 3:
			opStr = string(AnnotPolyline)
		case len(pts) == 2:
			opStr = string(AnnotLine)
		case cmd.Text != "" && ((hasX && hasY) || len(pts) == 1):
			opStr = string(AnnotLabel)
		default:
			return AnnotationCommand{}, ErrCannotInferAnnotationOp
		}
	}

	cmd.Op = AnnotationOp(opStr)
	switch cmd.Op {
	case AnnotCircle, AnnotArc:
		cmd.Radius = radius
		cmd.StartAngle = startAng
		cmd.EndAngle = endAng
		if len(pts) > 0 {
			cmd.Points = pts
		} else if hasCX && hasCY {
			cmd.Points = []domain.Point{{X: cx, Y: cy}}
		} else if hasX && hasY {
			cmd.Points = []domain.Point{{X: x, Y: y}}
		}
	case AnnotRect, AnnotPlatter:
		if len(pts) >= 2 {
			cmd.Points = pts[:2]
		} else if hasX && hasY && hasW && hasH {
			cmd.Points = []domain.Point{{X: x, Y: y}, {X: x + w, Y: y + h}}
		}
	case AnnotLine:
		if len(pts) >= 2 {
			cmd.Points = pts[:2]
		} else if hasX1 && hasY1 && hasX2 && hasY2 {
			cmd.Points = []domain.Point{{X: x1, Y: y1}, {X: x2, Y: y2}}
		}
	case AnnotPolyline:
		cmd.Points = pts
	case AnnotLabel, AnnotPointer:
		if len(pts) > 0 {
			cmd.Points = pts[:1]
		} else if hasX && hasY {
			cmd.Points = []domain.Point{{X: x, Y: y}}
		}
	case AnnotClear:
		// No points required.
	default:
		return AnnotationCommand{}, fmt.Errorf("%w: unknown op %q", ErrCannotInferAnnotationOp, opStr)
	}

	return ValidateAnnotation(cmd)
}

// CanvasObjectBBox represents one live annotation on the Tutor whiteboard for barge-in continuity.
type CanvasObjectBBox struct {
	ID          string       `json:"id"`
	Op          AnnotationOp `json:"op"`
	BBox        domain.Rect  `json:"bbox"`
	Label       string       `json:"label,omitempty"`
	AnchorBadge int          `json:"anchor_badge,omitempty"` // Optional #N SoM element binding
}

// WhiteboardCanvas tracks live Tutor annotations with exact bounding boxes, incremental erase(ids),
// #N element anchor bindings, internal mutex concurrency safety, and strict password-rect draw prohibition.
type WhiteboardCanvas struct {
	mu      sync.RWMutex
	order   []string
	items   map[string]AnnotationCommand
	anchors map[string]int
	nextSeq int
}

// NewWhiteboardCanvas constructs an empty stateful whiteboard tracker.
func NewWhiteboardCanvas() *WhiteboardCanvas {
	return &WhiteboardCanvas{
		items:   make(map[string]AnnotationCommand),
		anchors: make(map[string]int),
	}
}

// ComputeAnnotationBBox calculates a conservative axis-aligned bounding box of cmd including
// stroke width/arrowhead safety padding and CJK/emoji label dimensions (Pi P1-1).
func ComputeAnnotationBBox(cmd AnnotationCommand) domain.Rect {
	switch cmd.Op {
	case AnnotCircle, AnnotArc:
		if len(cmd.Points) == 0 || !cmd.Points[0].Valid() || math.IsNaN(cmd.Radius) || math.IsInf(cmd.Radius, 0) {
			return domain.Rect{}
		}
		c := cmd.Points[0]
		r := math.Abs(cmd.Radius) + strokeSafetyPadPx
		return domain.Rect{X: c.X - r, Y: c.Y - r, Width: 2 * r, Height: 2 * r}
	case AnnotPointer:
		if len(cmd.Points) == 0 || !cmd.Points[0].Valid() {
			return domain.Rect{}
		}
		p := cmd.Points[0]
		return domain.Rect{
			X:      p.X - strokeSafetyPadPx,
			Y:      p.Y - strokeSafetyPadPx,
			Width:  28 + 2*strokeSafetyPadPx,
			Height: 32 + 2*strokeSafetyPadPx,
		}
	case AnnotLabel:
		if len(cmd.Points) == 0 || !cmd.Points[0].Valid() {
			return domain.Rect{}
		}
		p := cmd.Points[0]
		// Conservative 16px/rune covers wide CJK/emoji glyphs + baseline ascent/descent padding.
		w := math.Max(64, float64(len([]rune(cmd.Text)))*16+24)
		return domain.Rect{X: p.X - 4, Y: p.Y - 12, Width: w + 8, Height: 48}
	default:
		if len(cmd.Points) == 0 || !cmd.Points[0].Valid() {
			return domain.Rect{}
		}
		minX, maxX := cmd.Points[0].X, cmd.Points[0].X
		minY, maxY := cmd.Points[0].Y, cmd.Points[0].Y
		for _, p := range cmd.Points[1:] {
			if !p.Valid() {
				return domain.Rect{}
			}
			if p.X < minX {
				minX = p.X
			}
			if p.X > maxX {
				maxX = p.X
			}
			if p.Y < minY {
				minY = p.Y
			}
			if p.Y > maxY {
				maxY = p.Y
			}
		}
		return domain.Rect{
			X:      minX - strokeSafetyPadPx,
			Y:      minY - strokeSafetyPadPx,
			Width:  (maxX - minX) + 2*strokeSafetyPadPx,
			Height: (maxY - minY) + 2*strokeSafetyPadPx,
		}
	}
}

// ValidateNotOverPasswordRects rejects any annotation whose padded bounding box intersects a sensitive
// password rect, failing closed on degenerate/non-finite geometry whenever passwordRects is non-empty (Pi P1-1).
func ValidateNotOverPasswordRects(cmd AnnotationCommand, passwordRects []domain.Rect) error {
	if cmd.Op == AnnotClear || len(passwordRects) == 0 {
		return nil
	}
	bb := ComputeAnnotationBBox(cmd)
	if !bb.Valid() {
		return ErrAnnotationOverPasswordRect
	}
	for _, pr := range passwordRects {
		if pr.Valid() && rectsIntersect(bb, pr) {
			return ErrAnnotationOverPasswordRect
		}
	}
	return nil
}

// Upsert validates cmd, enforces password-rect exclusion, and inserts or updates the annotation by ID.
func (c *WhiteboardCanvas) Upsert(cmd AnnotationCommand, anchorBadge int, passwordRects []domain.Rect) (string, error) {
	clean, err := ValidateAnnotation(cmd)
	if err != nil {
		return "", err
	}
	if err := ValidateNotOverPasswordRects(clean, passwordRects); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if clean.Op == AnnotClear {
		c.order = nil
		clear(c.items)
		clear(c.anchors)
		return "", nil
	}
	id := clean.ID
	if id == "" {
		c.nextSeq++
		id = fmt.Sprintf("wb-%d", c.nextSeq)
		clean.ID = id
	}
	if _, exists := c.items[id]; !exists {
		c.order = append(c.order, id)
	}
	c.items[id] = clean
	if anchorBadge > 0 {
		c.anchors[id] = anchorBadge
	} else {
		delete(c.anchors, id)
	}
	return id, nil
}

// EraseIDs removes only the specified annotation IDs cleanly, preserving all other live drawings.
func (c *WhiteboardCanvas) EraseIDs(ids []string) int {
	if len(ids) == 0 {
		return 0
	}
	drop := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		drop[strings.TrimSpace(id)] = struct{}{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	removed := 0
	kept := c.order[:0]
	for _, id := range c.order {
		if _, ok := drop[id]; ok {
			delete(c.items, id)
			delete(c.anchors, id)
			removed++
			continue
		}
		kept = append(kept, id)
	}
	c.order = kept
	return removed
}

// ExportBBoxes returns live canvas objects with exact bounding boxes for seamless barge-in continuation.
func (c *WhiteboardCanvas) ExportBBoxes() []CanvasObjectBBox {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]CanvasObjectBBox, 0, len(c.order))
	for _, id := range c.order {
		cmd := c.items[id]
		out = append(out, CanvasObjectBBox{
			ID:          id,
			Op:          cmd.Op,
			BBox:        ComputeAnnotationBBox(cmd),
			Label:       cmd.Text,
			AnchorBadge: c.anchors[id],
		})
	}
	return out
}

// ComputeNonOverlappingStepCard places a step callout card near anchor inside canvas without overlapping existing rects.
func ComputeNonOverlappingStepCard(anchor domain.Point, cardW, cardH float64, existing []domain.Rect, canvas domain.Rect) domain.Rect {
	if cardW <= 0 {
		cardW = 220
	}
	if cardH <= 0 {
		cardH = 64
	}
	candidates := [][2]float64{
		{anchor.X + 16, anchor.Y - cardH - 12},
		{anchor.X + 16, anchor.Y + 16},
		{anchor.X - cardW - 16, anchor.Y - cardH - 12},
		{anchor.X - cardW - 16, anchor.Y + 16},
		{anchor.X - cardW/2, anchor.Y - cardH - 24},
		{anchor.X - cardW/2, anchor.Y + 24},
	}
	clamp := func(x, y float64) domain.Rect {
		if canvas.Valid() {
			if x < canvas.X {
				x = canvas.X
			}
			if y < canvas.Y {
				y = canvas.Y
			}
			if x+cardW > canvas.X+canvas.Width {
				x = canvas.X + canvas.Width - cardW
			}
			if y+cardH > canvas.Y+canvas.Height {
				y = canvas.Y + canvas.Height - cardH
			}
		}
		return domain.Rect{X: x, Y: y, Width: cardW, Height: cardH}
	}
	for _, off := range candidates {
		cand := clamp(off[0], off[1])
		clash := false
		for _, ex := range existing {
			if ex.Valid() && rectsIntersect(cand, ex) {
				clash = true
				break
			}
		}
		if !clash {
			return cand
		}
	}
	return clamp(candidates[0][0], candidates[0][1])
}

// ExpectAssertion validates deterministic invariants over live canvas state.
type ExpectAssertion struct {
	MustExistID    string
	MustNotExist   string
	MaxObjectCount int
	ForbidOverlap  bool
}

// CheckExpectation runs deterministic assertions against canvas.
func CheckExpectation(c *WhiteboardCanvas, exp ExpectAssertion) error {
	if c == nil {
		return ErrExpectationFailed
	}
	boxes := c.ExportBBoxes()
	if exp.MaxObjectCount > 0 && len(boxes) > exp.MaxObjectCount {
		return fmt.Errorf("%w: object count %d > max %d", ErrExpectationFailed, len(boxes), exp.MaxObjectCount)
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if exp.MustExistID != "" {
		if _, ok := c.items[exp.MustExistID]; !ok {
			return fmt.Errorf("%w: expected ID %q missing", ErrExpectationFailed, exp.MustExistID)
		}
	}
	if exp.MustNotExist != "" {
		if _, ok := c.items[exp.MustNotExist]; ok {
			return fmt.Errorf("%w: forbidden ID %q still present", ErrExpectationFailed, exp.MustNotExist)
		}
	}
	if exp.ForbidOverlap {
		for i := 0; i < len(boxes); i++ {
			for j := i + 1; j < len(boxes); j++ {
				if rectsIntersect(boxes[i].BBox, boxes[j].BBox) {
					return fmt.Errorf("%w: objects %q and %q overlap", ErrExpectationFailed, boxes[i].ID, boxes[j].ID)
				}
			}
		}
	}
	return nil
}

func rectsIntersect(a, b domain.Rect) bool {
	return a.X < b.X+b.Width && a.X+a.Width > b.X && a.Y < b.Y+b.Height && a.Y+a.Height > b.Y
}

func stringField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

func floatField(m map[string]any, key string) (float64, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	default:
		return 0, false
	}
}

func extractPoints(m map[string]any) []domain.Point {
	raw, ok := m["points"]
	if !ok || raw == nil {
		return nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]domain.Point, 0, len(list))
	for _, item := range list {
		switch p := item.(type) {
		case map[string]any:
			x, okX := floatField(p, "x")
			y, okY := floatField(p, "y")
			if okX && okY {
				out = append(out, domain.Point{X: x, Y: y})
			}
		case []any:
			if len(p) == 2 {
				x, okX := toFloat(p[0])
				y, okY := toFloat(p[1])
				if okX && okY {
					out = append(out, domain.Point{X: x, Y: y})
				}
			}
		}
	}
	return out
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	default:
		return 0, false
	}
}
