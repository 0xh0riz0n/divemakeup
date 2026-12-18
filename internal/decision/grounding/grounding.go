package grounding

import (
	"context"
	"errors"
	"math"
	"strings"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	ModeVLMOnly   = "vlm_only"
	ModeAXThenVLM = "ax_then_vlm"
	ModeHybrid    = ModeAXThenVLM // canonical alias matching config.GroundingModeAXThenVLM
	ModeAXOnly    = "ax_only"
)

var (
	// ErrInvalidGroundingMode fails closed on any unrecognized grounding mode string.
	ErrInvalidGroundingMode = errors.New("grounding: unsupported grounding mode (fail-closed)")
	// ErrAXTargetNotFound is returned in ax_only mode when no unique non-sensitive AX element matches.
	// In ax_only mode, resolution fails closed and NEVER uploads a screenshot to a cloud VLM.
	ErrAXTargetNotFound = errors.New("grounding: no matching accessibility target in ax_only mode")
	// ErrAXTargetAmbiguous is returned when multiple AX elements share the exact target name in ax_only mode.
	ErrAXTargetAmbiguous = errors.New("grounding: multiple matching accessibility targets in ax_only mode")
	// ErrHitTestSensitiveTarget is returned when a hit-test lands on a password or sensitive control.
	ErrHitTestSensitiveTarget = errors.New("grounding: target lies inside a sensitive/password element")
	// ErrNoGroundingSource is returned when neither AX nor VLM nor raw coordinate can resolve the target.
	ErrNoGroundingSource = errors.New("grounding: unable to resolve target from AX or VLM")
)

// Element is a pure-Go read-only UI control descriptor projected into desktop or frame coordinates.
// Keeping this decoupled from internal/platform/observe preserves Pure-Go Core Gate 2c.
type Element struct {
	ID          string      `json:"id"`
	Role        string      `json:"role"`
	Name        string      `json:"name"`
	ParentTitle string      `json:"parent_title,omitempty"`
	Bounds      domain.Rect `json:"bounds"`
	Enabled     bool        `json:"enabled"`
	Focused     bool        `json:"focused"`
	Sensitive   bool        `json:"sensitive"`
}

// Center returns the midpoint of the element bounds.
func (e Element) Center() domain.Point {
	return domain.Point{
		X: e.Bounds.X + e.Bounds.Width/2,
		Y: e.Bounds.Y + e.Bounds.Height/2,
	}
}

// VLMResolver resolves a semantic target against a captured screenshot when AX cannot uniquely resolve it.
type VLMResolver interface {
	Resolve(ctx context.Context, target string, frameJPEG []byte) (domain.Point, float64, error)
}

// ResolveRequest carries all inputs for hybrid AX + L2 VLM coordinate grounding.
type ResolveRequest struct {
	Mode              string
	Target            string
	RawPoint          *domain.Point
	Elements          []Element
	SnapshotTruncated bool
	FrameJPEG         []byte
	DisplayBounds     domain.Rect
	FrameWidth        int
	FrameHeight       int
}

// ResolveResult reports the grounded point, its provenance, and whether any screenshot was uploaded.
type ResolveResult struct {
	Point             domain.Point
	Source            string // "ax_exact", "vlm", "raw"
	MatchedElement    *Element
	Confidence        float64
	UploadedImage     bool
	SnapshotTruncated bool
}

// ParseTargetName strips optional @"..." or @... quoting conventions used in hybrid DSL actions.
func ParseTargetName(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "@") {
		s = strings.TrimSpace(strings.TrimPrefix(s, "@"))
	}
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		s = s[1 : len(s)-1]
	}
	return strings.TrimSpace(s)
}

// ProjectBoundsToFramePx converts an element rectangle in OS display coordinates into scaled
// screenshot pixel coordinates, clamping to [0, frameW] x [0, frameH].
func ProjectBoundsToFramePx(bounds, displayBounds domain.Rect, frameW, frameH int) domain.Rect {
	if !bounds.Valid() || !displayBounds.Valid() || frameW <= 0 || frameH <= 0 {
		return domain.Rect{}
	}
	sx := float64(frameW) / displayBounds.Width
	sy := float64(frameH) / displayBounds.Height
	x0 := clampFloat((bounds.X-displayBounds.X)*sx, 0, float64(frameW))
	y0 := clampFloat((bounds.Y-displayBounds.Y)*sy, 0, float64(frameH))
	x1 := clampFloat((bounds.X+bounds.Width-displayBounds.X)*sx, 0, float64(frameW))
	y1 := clampFloat((bounds.Y+bounds.Height-displayBounds.Y)*sy, 0, float64(frameH))
	if x1 <= x0 || y1 <= y0 {
		return domain.Rect{}
	}
	return domain.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

// ProjectElementsToFrame returns a copy of elements with Bounds projected into screenshot pixel space.
func ProjectElementsToFrame(elements []Element, displayBounds domain.Rect, frameW, frameH int) []Element {
	out := make([]Element, 0, len(elements))
	for _, el := range elements {
		proj := ProjectBoundsToFramePx(el.Bounds, displayBounds, frameW, frameH)
		if !proj.Valid() {
			continue
		}
		cp := el
		cp.Bounds = proj
		out = append(out, cp)
	}
	return out
}

// HitTest locates the smallest-area element whose Bounds contain pt.
// If any containing element is marked Sensitive, HitTest fails closed with ErrHitTestSensitiveTarget.
func HitTest(pt domain.Point, elements []Element) (*Element, error) {
	if !isFinitePoint(pt) {
		return nil, nil
	}
	var best *Element
	bestArea := math.MaxFloat64
	for i := range elements {
		el := elements[i]
		if !el.Bounds.Valid() || !el.Bounds.Contains(pt) {
			continue
		}
		if el.Sensitive {
			return nil, ErrHitTestSensitiveTarget
		}
		area := el.Bounds.Width * el.Bounds.Height
		if area < bestArea {
			cp := el
			best = &cp
			bestArea = area
		}
	}
	return best, nil
}

// ResolveTarget performs hybrid coordinate grounding:
//  1. When Mode != vlm_only and Target matches exactly 1 non-sensitive enabled AX element, snap to AX center.
//  2. When Mode == ax_only, fail closed without ever invoking the VLM or uploading FrameJPEG.
//  3. Otherwise invoke the L2 VLM resolver if provided, running pre-click HitTest before returning.
func ResolveTarget(ctx context.Context, vlm VLMResolver, req ResolveRequest) (ResolveResult, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	switch mode {
	case "", ModeVLMOnly:
		mode = ModeVLMOnly
	case ModeAXThenVLM, "hybrid":
		mode = ModeAXThenVLM
	case ModeAXOnly:
		mode = ModeAXOnly
	default:
		return ResolveResult{}, ErrInvalidGroundingMode
	}
	elements := req.Elements
	if req.DisplayBounds.Valid() && req.FrameWidth > 0 && req.FrameHeight > 0 {
		elements = ProjectElementsToFrame(req.Elements, req.DisplayBounds, req.FrameWidth, req.FrameHeight)
	}

	target := ParseTargetName(req.Target)

	// Step 1: Exact full-name AX match first (preserves controls whose own Name contains ">",
	// e.g. "File > Export" or "Next >" — Pi Shard 2 P2-1), falling back to "ParentTitle > Name"
	// disambiguation when no literal full-name control matches.
	if mode != ModeVLMOnly && target != "" {
		var matches []Element
		usedParentQual := false
		for _, el := range elements {
			if el.Sensitive || !el.Enabled || !el.Bounds.Valid() {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(el.Name), target) {
				matches = append(matches, el)
			}
		}
		if len(matches) == 0 {
			if wantParent, wantName, ok := splitParentQualifiedTarget(target); ok {
				usedParentQual = true
				for _, el := range elements {
					if el.Sensitive || !el.Enabled || !el.Bounds.Valid() {
						continue
					}
					if strings.EqualFold(strings.TrimSpace(el.ParentTitle), wantParent) &&
						strings.EqualFold(strings.TrimSpace(el.Name), wantName) {
						matches = append(matches, el)
					}
				}
			}
		}
		if len(matches) == 1 {
			// In ax_only mode with a truncated AX snapshot, an unqualified target could have
			// hidden duplicate siblings beyond the cap -> fail closed (Codex P1-8).
			if mode == ModeAXOnly && req.SnapshotTruncated && !usedParentQual {
				return ResolveResult{}, ErrAXTargetAmbiguous
			}
			m := matches[0]
			pt := m.Center()
			if _, err := HitTest(pt, elements); err != nil {
				return ResolveResult{}, err
			}
			return ResolveResult{
				Point:             pt,
				Source:            "ax_exact",
				MatchedElement:    &m,
				Confidence:        1.0,
				UploadedImage:     false,
				SnapshotTruncated: req.SnapshotTruncated,
			}, nil
		}
		if mode == ModeAXOnly {
			if len(matches) > 1 {
				return ResolveResult{}, ErrAXTargetAmbiguous
			}
			return ResolveResult{}, ErrAXTargetNotFound
		}
	} else if mode == ModeAXOnly {
		return ResolveResult{}, ErrAXTargetNotFound
	}

	// Step 2: L2 VLM fallback (forbidden in ax_only).
	if vlm != nil && target != "" && len(req.FrameJPEG) > 0 {
		pt, conf, err := vlm.Resolve(ctx, target, req.FrameJPEG)
		if err == nil && isFinitePoint(pt) {
			hit, hitErr := HitTest(pt, elements)
			if hitErr != nil {
				return ResolveResult{}, hitErr
			}
			return ResolveResult{
				Point:          pt,
				Source:         "vlm",
				MatchedElement: hit,
				Confidence:     conf,
				UploadedImage:  true,
			}, nil
		}
		if err != nil && req.RawPoint == nil {
			return ResolveResult{}, err
		}
	}

	// Step 3: Raw coordinate with pre-click HitTest verification.
	if req.RawPoint != nil && isFinitePoint(*req.RawPoint) {
		hit, hitErr := HitTest(*req.RawPoint, elements)
		if hitErr != nil {
			return ResolveResult{}, hitErr
		}
		return ResolveResult{
			Point:          *req.RawPoint,
			Source:         "raw",
			MatchedElement: hit,
			Confidence:     0.5,
			UploadedImage:  false,
		}, nil
	}

	return ResolveResult{}, ErrNoGroundingSource
}

func splitParentQualifiedTarget(target string) (parent, name string, ok bool) {
	idx := strings.Index(target, ">")
	if idx <= 0 || idx >= len(target)-1 {
		return "", "", false
	}
	parent = strings.TrimSpace(target[:idx])
	name = strings.TrimSpace(target[idx+1:])
	if parent == "" || name == "" {
		return "", "", false
	}
	return parent, name, true
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func isFinitePoint(pt domain.Point) bool {
	return !math.IsNaN(pt.X) && !math.IsInf(pt.X, 0) && !math.IsNaN(pt.Y) && !math.IsInf(pt.Y, 0)
}
