package dsl

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxBatchAnnotations bounds a single untrusted model annotation batch.
	MaxBatchAnnotations = 64

	// MaxBatchTotalPoints bounds total geometric vertices across one annotation batch.
	MaxBatchTotalPoints = 1024

	// MaxAnnotationIDBytes bounds raw caller/model annotation identifiers (checked BEFORE trimming).
	MaxAnnotationIDBytes = 64

	// MaxEnvelopeFieldBytes bounds raw envelope identifier fields (SessionID, TurnID, ObservationID, TileID).
	MaxEnvelopeFieldBytes = 128

	// MaxOpBytes bounds raw AnnotationOp strings before lookup/validation.
	MaxOpBytes = 32

	// MaxColorBytes bounds raw color strings before trimming/lowercasing.
	MaxColorBytes = 32

	// MaxCoordSpaceBytes bounds raw CoordSpace strings before validation.
	MaxCoordSpaceBytes = 32

	// MaxAnnotationRadius bounds circle/arc radii to prevent GPU path overflow.
	MaxAnnotationRadius = 1e5

	// MaxArcAngleDegrees matches the text DSL angle bound to prevent trig overflow.
	MaxArcAngleDegrees = 3600.0

	// MinArcSweepDegrees rejects zero/degenerate invisible arcs.
	MinArcSweepDegrees = 0.5

	// DefaultAnnotationColor is the safe fallback highlight color when omitted.
	DefaultAnnotationColor = "#3B82F6"
)

var (
	// ErrInvalidAnnotationCommand reports a malformed, out-of-budget, or disallowed annotation.
	ErrInvalidAnnotationCommand = errors.New("dsl: invalid read-only annotation command")

	// ErrInvalidAnnotationEnvelope reports missing or malformed session/epoch/turn/observation metadata.
	ErrInvalidAnnotationEnvelope = errors.New("dsl: invalid annotation envelope")
)

// CoordSpace declares the coordinate frame used by coordinates inside an AnnotationEnvelope.
type CoordSpace string

const (
	// SpaceFramePx expresses coordinates directly in composed model JPEG pixel space
	// [0..EncodedSize.Width) x [0..EncodedSize.Height).
	SpaceFramePx CoordSpace = "frame_px"

	// SpaceTileNorm expresses coordinates normalized to [0..1000] within a specific DisplayTransform
	// tile (TileID), avoiding dual-4K global quantization drift > 2px (Codex P0-07).
	SpaceTileNorm CoordSpace = "tile_norm_1000"
)

// AnnotationEnvelope immutably binds an untrusted model annotation batch to the exact sent
// observation snapshot, active turn, display/target geometry revisions, and execution epoch.
type AnnotationEnvelope struct {
	SessionID       string
	Epoch           uint64
	TurnID          string
	ObservationID   string
	DisplayRevision uint64
	TargetRevision  uint64
	TileID          string // Required when Space == SpaceTileNorm; optional filter for SpaceFramePx.
	Space           CoordSpace
}

// Validate checks that env carries bounded, complete, non-empty provenance metadata without
// echoing untrusted model-supplied strings into errors (Codex P1-04, P1-09, P2-01).
func (env AnnotationEnvelope) Validate() error {
	if err := validateBoundedIdentifier(env.SessionID, true); err != nil {
		return fmt.Errorf("%w: invalid session_id", ErrInvalidAnnotationEnvelope)
	}
	if env.Epoch == 0 {
		return fmt.Errorf("%w: epoch must be > 0", ErrInvalidAnnotationEnvelope)
	}
	if err := validateBoundedIdentifier(env.TurnID, true); err != nil {
		return fmt.Errorf("%w: invalid turn_id", ErrInvalidAnnotationEnvelope)
	}
	if err := validateBoundedIdentifier(env.ObservationID, true); err != nil {
		return fmt.Errorf("%w: invalid observation_id", ErrInvalidAnnotationEnvelope)
	}
	if env.DisplayRevision == 0 {
		return fmt.Errorf("%w: display_revision must be > 0", ErrInvalidAnnotationEnvelope)
	}
	if env.TargetRevision == 0 {
		return fmt.Errorf("%w: target_revision must be > 0", ErrInvalidAnnotationEnvelope)
	}
	if len(env.Space) > MaxCoordSpaceBytes {
		return fmt.Errorf("%w: coord space exceeds byte limit", ErrInvalidAnnotationEnvelope)
	}
	switch env.Space {
	case SpaceFramePx:
		if err := validateBoundedIdentifier(env.TileID, false); err != nil {
			return fmt.Errorf("%w: invalid tile_id", ErrInvalidAnnotationEnvelope)
		}
	case SpaceTileNorm:
		if err := validateBoundedIdentifier(env.TileID, true); err != nil {
			return fmt.Errorf("%w: tile_id is required for tile_norm_1000", ErrInvalidAnnotationEnvelope)
		}
	default:
		return fmt.Errorf("%w: unsupported coord space", ErrInvalidAnnotationEnvelope)
	}
	return nil
}

var namedSafeColors = map[string]string{
	"blue":   "#3B82F6",
	"red":    "#EF4444",
	"green":  "#10B981",
	"amber":  "#F59E0B",
	"yellow": "#F59E0B",
	"cyan":   "#06B6D4",
	"purple": "#8B5CF6",
	"white":  "#F9FAFB",
}

// ValidateAnnotation is the single authoritative untrusted-output validator for ALL read-only
// annotations regardless of whether they originated from structured tool calls (annotate_screen),
// streaming text DSL lines, or direct store writes (Codex P2-01, P2-02, P2-03).
// It enforces raw byte limits BEFORE trimming/normalization, rejects non-finite unused fields,
// and returns a deep-cloned, canonically scrubbed AnnotationCommand.
func ValidateAnnotation(cmd AnnotationCommand) (AnnotationCommand, error) {
	if len(cmd.Op) == 0 || len(cmd.Op) > MaxOpBytes {
		return AnnotationCommand{}, fmt.Errorf("%w: invalid op length", ErrInvalidAnnotationCommand)
	}
	if err := validateAnnotationID(cmd.ID); err != nil {
		return AnnotationCommand{}, err
	}
	colorHex, err := normalizeAnnotationColor(cmd.Color)
	if err != nil {
		return AnnotationCommand{}, err
	}
	if math.IsNaN(cmd.Radius) || math.IsInf(cmd.Radius, 0) ||
		math.IsNaN(cmd.StartAngle) || math.IsInf(cmd.StartAngle, 0) ||
		math.IsNaN(cmd.EndAngle) || math.IsInf(cmd.EndAngle, 0) {
		return AnnotationCommand{}, fmt.Errorf("%w: numeric parameters must be finite", ErrInvalidAnnotationCommand)
	}
	if len(cmd.Points) > maxPathPoints {
		return AnnotationCommand{}, fmt.Errorf("%w: point count exceeds limit", ErrInvalidAnnotationCommand)
	}
	for i, pt := range cmd.Points {
		if !pt.Valid() || math.Abs(pt.X) > maxCoordAbs || math.Abs(pt.Y) > maxCoordAbs {
			return AnnotationCommand{}, fmt.Errorf("%w: point[%d] non-finite or out of range", ErrInvalidAnnotationCommand, i)
		}
	}
	if len(cmd.Text) > maxTextBytes || !utf8.ValidString(cmd.Text) {
		return AnnotationCommand{}, fmt.Errorf("%w: invalid or oversized text", ErrInvalidAnnotationCommand)
	}
	if hasForbiddenControlRune(cmd.Text) {
		return AnnotationCommand{}, fmt.Errorf("%w: text contains control characters", ErrInvalidAnnotationCommand)
	}

	cleanID := strings.TrimSpace(cmd.ID)
	cleanText := strings.TrimSpace(cmd.Text)

	// Build normalized command containing ONLY fields meaningful to each operation (Codex P2-02).
	out := AnnotationCommand{
		Op:    cmd.Op,
		ID:    cleanID,
		Color: colorHex,
	}

	switch cmd.Op {
	case AnnotClear:
		if len(cmd.Points) != 0 {
			return AnnotationCommand{}, fmt.Errorf("%w: clear takes no points", ErrInvalidAnnotationCommand)
		}
	case AnnotCircle:
		if len(cmd.Points) != 1 {
			return AnnotationCommand{}, fmt.Errorf("%w: circle requires exactly 1 center point", ErrInvalidAnnotationCommand)
		}
		if !validPositiveRadius(cmd.Radius) {
			return AnnotationCommand{}, fmt.Errorf("%w: circle radius out of range", ErrInvalidAnnotationCommand)
		}
		out.Points = slices.Clone(cmd.Points)
		out.Radius = cmd.Radius
	case AnnotRect:
		if len(cmd.Points) != 2 {
			return AnnotationCommand{}, fmt.Errorf("%w: rect requires exactly 2 corner points", ErrInvalidAnnotationCommand)
		}
		if math.Abs(cmd.Points[1].X-cmd.Points[0].X) < 1e-3 || math.Abs(cmd.Points[1].Y-cmd.Points[0].Y) < 1e-3 {
			return AnnotationCommand{}, fmt.Errorf("%w: rect must have non-zero width and height", ErrInvalidAnnotationCommand)
		}
		out.Points = slices.Clone(cmd.Points)
	case AnnotLine:
		if len(cmd.Points) != 2 {
			return AnnotationCommand{}, fmt.Errorf("%w: line requires exactly 2 endpoints", ErrInvalidAnnotationCommand)
		}
		out.Points = slices.Clone(cmd.Points)
	case AnnotPolyline:
		if len(cmd.Points) < 2 {
			return AnnotationCommand{}, fmt.Errorf("%w: polyline requires at least 2 points", ErrInvalidAnnotationCommand)
		}
		out.Points = slices.Clone(cmd.Points)
	case AnnotArc:
		if len(cmd.Points) != 1 {
			return AnnotationCommand{}, fmt.Errorf("%w: arc requires exactly 1 center point", ErrInvalidAnnotationCommand)
		}
		if !validPositiveRadius(cmd.Radius) {
			return AnnotationCommand{}, fmt.Errorf("%w: arc radius invalid", ErrInvalidAnnotationCommand)
		}
		if math.Abs(cmd.StartAngle) > MaxArcAngleDegrees || math.Abs(cmd.EndAngle) > MaxArcAngleDegrees {
			return AnnotationCommand{}, fmt.Errorf("%w: arc angles exceed allowed bounds", ErrInvalidAnnotationCommand)
		}
		if math.Abs(cmd.EndAngle-cmd.StartAngle) < MinArcSweepDegrees {
			return AnnotationCommand{}, fmt.Errorf("%w: arc sweep too small", ErrInvalidAnnotationCommand)
		}
		out.Points = slices.Clone(cmd.Points)
		out.Radius = cmd.Radius
		out.StartAngle = cmd.StartAngle
		out.EndAngle = cmd.EndAngle
	case AnnotLabel, AnnotPlatter:
		if len(cmd.Points) != 1 {
			return AnnotationCommand{}, fmt.Errorf("%w: text annotation requires exactly 1 anchor point", ErrInvalidAnnotationCommand)
		}
		if cleanText == "" {
			return AnnotationCommand{}, fmt.Errorf("%w: text annotation requires non-empty text", ErrInvalidAnnotationCommand)
		}
		out.Points = slices.Clone(cmd.Points)
		out.Text = cleanText
	case AnnotPointer:
		if len(cmd.Points) != 1 {
			return AnnotationCommand{}, fmt.Errorf("%w: pointer requires exactly 1 tip point", ErrInvalidAnnotationCommand)
		}
		out.Points = slices.Clone(cmd.Points)
	default:
		// Fail-closed: any desktop write op or unknown op is strictly rejected without echoing raw op text.
		return AnnotationCommand{}, fmt.Errorf("%w: disallowed annotation op", ErrInvalidAnnotationCommand)
	}

	return out, nil
}

// ValidateAnnotationBatch validates both env and every command in cmds under strict batch
// count and total-vertex budgets, returning deep-cloned sanitized commands.
func ValidateAnnotationBatch(env AnnotationEnvelope, cmds []AnnotationCommand) ([]AnnotationCommand, error) {
	if err := env.Validate(); err != nil {
		return nil, err
	}
	if len(cmds) == 0 {
		return nil, fmt.Errorf("%w: empty annotation batch", ErrInvalidAnnotationCommand)
	}
	if len(cmds) > MaxBatchAnnotations {
		return nil, fmt.Errorf("%w: batch size exceeds limit", ErrInvalidAnnotationCommand)
	}

	out := make([]AnnotationCommand, 0, len(cmds))
	totalPts := 0
	for i, c := range cmds {
		v, err := ValidateAnnotation(c)
		if err != nil {
			return nil, fmt.Errorf("batch[%d]: %w", i, err)
		}
		totalPts += len(v.Points)
		if totalPts > MaxBatchTotalPoints {
			return nil, fmt.Errorf("%w: batch total points exceed limit", ErrInvalidAnnotationCommand)
		}
		if env.Space == SpaceTileNorm {
			for j, pt := range v.Points {
				if pt.X < 0 || pt.X > 1000 || pt.Y < 0 || pt.Y > 1000 {
					return nil, fmt.Errorf("batch[%d] point[%d]: %w: tile_norm_1000 coord out of [0,1000]", i, j, ErrInvalidAnnotationCommand)
				}
			}
			if (v.Op == AnnotCircle || v.Op == AnnotArc) && v.Radius > 1000 {
				return nil, fmt.Errorf("batch[%d]: %w: tile_norm_1000 radius exceeds 1000", i, ErrInvalidAnnotationCommand)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func validPositiveRadius(r float64) bool {
	return !math.IsNaN(r) && !math.IsInf(r, 0) && r > 0 && r <= MaxAnnotationRadius
}

func validateBoundedIdentifier(raw string, required bool) error {
	if len(raw) > MaxEnvelopeFieldBytes || !utf8.ValidString(raw) {
		return errors.New("identifier exceeds limit or invalid utf8")
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			return errors.New("identifier contains control chars")
		}
	}
	if required && strings.TrimSpace(raw) == "" {
		return errors.New("identifier is required")
	}
	return nil
}

func validateAnnotationID(id string) error {
	// Check raw byte length BEFORE trimming to prevent huge whitespace-padded allocations (Codex P2-01).
	if len(id) > MaxAnnotationIDBytes || !utf8.ValidString(id) {
		return fmt.Errorf("%w: invalid annotation id length or encoding", ErrInvalidAnnotationCommand)
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			return fmt.Errorf("%w: annotation id contains control characters", ErrInvalidAnnotationCommand)
		}
	}
	return nil
}

func hasForbiddenControlRune(s string) bool {
	for _, r := range s {
		if r == '\n' || r == '\t' {
			continue
		}
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func normalizeAnnotationColor(raw string) (string, error) {
	// Check raw byte length BEFORE trimming or case folding (Codex P2-01).
	if len(raw) > MaxColorBytes || !utf8.ValidString(raw) {
		return "", fmt.Errorf("%w: color string exceeds limit", ErrInvalidAnnotationCommand)
	}
	c := strings.TrimSpace(raw)
	if c == "" {
		return DefaultAnnotationColor, nil
	}
	low := strings.ToLower(c)
	if hexColor, ok := namedSafeColors[low]; ok {
		return hexColor, nil
	}
	if strings.HasPrefix(low, "#") {
		h := low[1:]
		if len(h) == 3 || len(h) == 6 || len(h) == 8 {
			for i := 0; i < len(h); i++ {
				ch := h[i]
				if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
					return "", fmt.Errorf("%w: invalid hex color", ErrInvalidAnnotationCommand)
				}
			}
			// Reject invisible near-zero alpha hex colors (Codex P2-09).
			if len(h) == 8 {
				alphaVal, err := strconv.ParseUint(h[6:8], 16, 8)
				if err != nil || alphaVal < 0x10 {
					return "", fmt.Errorf("%w: annotation color alpha too transparent", ErrInvalidAnnotationCommand)
				}
			}
			return strings.ToUpper(low), nil
		}
	}
	return "", fmt.Errorf("%w: unsupported color format", ErrInvalidAnnotationCommand)
}
