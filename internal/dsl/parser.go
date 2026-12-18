package dsl

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	maxCoordAbs      = 1e6
	maxScrollAbs     = 1e5
	maxPathPoints    = 256
	maxKeysPerAction = 8
	maxTextBytes     = 2048
)

// Kind distinguishes read-only overlay annotations from controlled desktop write actions.
type Kind uint8

const (
	KindAnnotation Kind = iota + 1
	KindAction
)

// AnnotationOp enumerates read-only Tutor overlay drawing primitives.
type AnnotationOp string

const (
	AnnotCircle   AnnotationOp = "circle"
	AnnotRect     AnnotationOp = "rect"
	AnnotLine     AnnotationOp = "line"
	AnnotPolyline AnnotationOp = "polyline"
	AnnotArc      AnnotationOp = "arc"
	AnnotLabel    AnnotationOp = "label"
	AnnotPlatter  AnnotationOp = "platter"
	AnnotPointer  AnnotationOp = "pointer"
	AnnotClear    AnnotationOp = "clear"
)

// AnnotationCommand represents a validated read-only overlay drawing instruction.
type AnnotationCommand struct {
	Op         AnnotationOp
	ID         string // optional identifier for flicker-free in-place updates
	Points     []domain.Point
	Radius     float64
	StartAngle float64
	EndAngle   float64
	Color      string
	Text       string
}

// Command represents one parsed line from the streaming DSL.
type Command struct {
	Raw        string
	LineNumber int
	Kind       Kind
	Annotation *AnnotationCommand
	Action     *domain.Action
}

// ParseMode controls which command families are permitted.
type ParseMode uint8

const (
	// ModeTutorOnly strictly rejects any desktop write action command.
	ModeTutorOnly ParseMode = iota
	// ModeControlledExecution allows both read-only annotations and controlled action proposals.
	ModeControlledExecution
)

// ErrActionDisallowedInTutorMode is returned when a write command arrives outside ModeControlledExecution.
var ErrActionDisallowedInTutorMode = errors.New("dsl: write action disallowed in tutor-only mode")

// StreamingCommandParser incrementally consumes UTF-8 text chunks and emits
// validated line commands immediately upon each newline. It is chunk-boundary
// invariant: CRLF split across chunks, multi-byte UTF-8, and overlong lines
// yield identical results regardless of chunking.
type StreamingCommandParser struct {
	mode       ParseMode
	maxLineLen int
	buf        []byte
	lineNum    int
	pendingCR  bool
	discarding bool
	fatalErr   error
}

// NewStreamingCommandParser creates a line-oriented streaming DSL parser.
func NewStreamingCommandParser(mode ParseMode) *StreamingCommandParser {
	return &StreamingCommandParser{
		mode:       mode,
		maxLineLen: 4096,
	}
}

// Feed appends a text chunk and returns all complete commands parsed before any error.
// Once a line violates syntax/length/UTF-8 rules, the parser enters a latched error
// state until Reset() is called, preventing tail bytes from being reparsed as commands.
func (p *StreamingCommandParser) Feed(chunk string) ([]Command, error) {
	if p.fatalErr != nil {
		return nil, p.fatalErr
	}
	if chunk == "" {
		return nil, nil
	}
	var out []Command
	for i := 0; i < len(chunk); i++ {
		ch := chunk[i]

		if p.discarding {
			if ch == '\n' {
				p.discarding = false
				p.lineNum++
			}
			continue
		}

		if p.pendingCR {
			p.pendingCR = false
			if ch != '\n' {
				p.latchError(fmt.Errorf("dsl line %d: bare carriage return (CR without LF) is forbidden", p.lineNum+1))
				return out, p.fatalErr
			}
			cmd, ok, err := p.finishLine()
			if err != nil {
				p.latchError(err)
				return out, p.fatalErr
			}
			if ok {
				out = append(out, cmd)
			}
			continue
		}

		if ch == '\r' {
			p.pendingCR = true
			continue
		}
		if ch == '\n' {
			cmd, ok, err := p.finishLine()
			if err != nil {
				p.latchError(err)
				return out, p.fatalErr
			}
			if ok {
				out = append(out, cmd)
			}
			continue
		}

		if len(p.buf) >= p.maxLineLen {
			p.buf = p.buf[:0]
			p.discarding = true
			p.latchError(fmt.Errorf("dsl: line %d exceeds maximum length %d", p.lineNum+1, p.maxLineLen))
			return out, p.fatalErr
		}
		p.buf = append(p.buf, ch)
	}
	return out, nil
}

// Flush parses any trailing non-empty line remaining in the buffer at end-of-stream.
func (p *StreamingCommandParser) Flush() ([]Command, error) {
	if p.fatalErr != nil {
		return nil, p.fatalErr
	}
	if p.pendingCR {
		p.pendingCR = false
		p.latchError(fmt.Errorf("dsl line %d: bare trailing carriage return is forbidden", p.lineNum+1))
		return nil, p.fatalErr
	}
	if p.discarding || len(p.buf) == 0 {
		return nil, nil
	}
	cmd, ok, err := p.finishLine()
	if err != nil {
		p.latchError(err)
		return nil, p.fatalErr
	}
	if !ok {
		return nil, nil
	}
	return []Command{cmd}, nil
}

// Reset clears buffered partial input and error state for a new execution epoch or turn.
func (p *StreamingCommandParser) Reset() {
	p.buf = p.buf[:0]
	p.pendingCR = false
	p.discarding = false
	p.fatalErr = nil
	p.lineNum = 0
}

func (p *StreamingCommandParser) latchError(err error) {
	p.buf = p.buf[:0]
	p.pendingCR = false
	p.fatalErr = err
}

func (p *StreamingCommandParser) finishLine() (Command, bool, error) {
	raw := string(p.buf)
	p.buf = p.buf[:0]
	p.lineNum++
	if !utf8.ValidString(raw) {
		return Command{}, false, fmt.Errorf("dsl line %d: invalid UTF-8 sequence", p.lineNum)
	}
	return p.parseLine(raw, p.lineNum)
}

func (p *StreamingCommandParser) parseLine(raw string, lineNum int) (Command, bool, error) {
	line := strings.TrimSpace(raw)
	if line == "" || strings.HasPrefix(line, "#") {
		return Command{}, false, nil
	}

	head, rest := splitHead(line)
	op := strings.ToLower(head)

	// Read-only annotations (permitted in both TutorOnly and ControlledExecution modes).
	switch AnnotationOp(op) {
	case AnnotClear:
		if strings.TrimSpace(rest) != "" {
			return Command{}, false, fmt.Errorf("dsl line %d: clear takes no arguments", lineNum)
		}
		return Command{
			Raw:        line,
			LineNumber: lineNum,
			Kind:       KindAnnotation,
			Annotation: &AnnotationCommand{Op: AnnotClear},
		}, true, nil

	case AnnotCircle, AnnotRect, AnnotArc, AnnotLine, AnnotPolyline, AnnotLabel, AnnotPlatter, AnnotPointer:
		var ann *AnnotationCommand
		var err error
		switch AnnotationOp(op) {
		case AnnotCircle:
			ann, err = parseCircle(rest)
		case AnnotRect:
			ann, err = parseRect(rest)
		case AnnotArc:
			ann, err = parseArc(rest)
		case AnnotLine, AnnotPolyline:
			ann, err = parsePath(AnnotationOp(op), rest)
		case AnnotLabel, AnnotPlatter:
			ann, err = parseLabel(AnnotationOp(op), rest)
		case AnnotPointer:
			ann, err = parsePointer(rest)
		}
		if err != nil {
			return Command{}, false, fmt.Errorf("dsl line %d: %w", lineNum, err)
		}
		validated, err := ValidateAnnotation(*ann)
		if err != nil {
			return Command{}, false, fmt.Errorf("dsl line %d: %w", lineNum, err)
		}
		return Command{Raw: line, LineNumber: lineNum, Kind: KindAnnotation, Annotation: &validated}, true, nil
	}

	// Controlled execution commands: explicit allowlist on ModeControlledExecution.
	act, matched, err := parseAction(op, rest)
	if matched {
		if p.mode != ModeControlledExecution {
			return Command{}, false, fmt.Errorf("dsl line %d (%s): %w", lineNum, op, ErrActionDisallowedInTutorMode)
		}
		if err != nil {
			return Command{}, false, fmt.Errorf("dsl line %d: %w", lineNum, err)
		}
		return Command{Raw: line, LineNumber: lineNum, Kind: KindAction, Action: act}, true, nil
	}

	return Command{}, false, fmt.Errorf("dsl line %d: unknown command %q", lineNum, head)
}

func splitHead(s string) (string, string) {
	idx := strings.IndexAny(s, " \t")
	if idx < 0 {
		return s, ""
	}
	return s[:idx], strings.TrimSpace(s[idx+1:])
}

func parseFinite(s string, maxAbs float64) (float64, error) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid finite numeric value %q", s)
	}
	if maxAbs > 0 && math.Abs(v) > maxAbs {
		return 0, fmt.Errorf("numeric value %q exceeds allowed magnitude %.0f", s, maxAbs)
	}
	return v, nil
}

func parseCoordPair(tok string) (domain.Point, error) {
	parts := strings.Split(tok, ",")
	if len(parts) != 2 {
		return domain.Point{}, fmt.Errorf("invalid coordinate pair %q", tok)
	}
	x, err := parseFinite(parts[0], maxCoordAbs)
	if err != nil {
		return domain.Point{}, fmt.Errorf("invalid X coordinate: %w", err)
	}
	y, err := parseFinite(parts[1], maxCoordAbs)
	if err != nil {
		return domain.Point{}, fmt.Errorf("invalid Y coordinate: %w", err)
	}
	return domain.Point{X: x, Y: y}, nil
}

func parseOptionalMeta(tokens []string) (id string, color string, err error) {
	var seenID, seenColor bool
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch strings.ToLower(tok) {
		case "id":
			if seenID {
				return "", "", errors.New("duplicate id metadata")
			}
			if i+1 >= len(tokens) {
				return "", "", errors.New("missing value after id")
			}
			i++
			cand := tokens[i]
			if !validIdentifier(cand) {
				return "", "", fmt.Errorf("invalid id %q", cand)
			}
			id = cand
			seenID = true
		default:
			if isValidColor(tok) {
				if seenColor {
					return "", "", errors.New("duplicate color metadata")
				}
				color = tok
				seenColor = true
			} else {
				return "", "", fmt.Errorf("unexpected metadata token %q", tok)
			}
		}
	}
	return id, color, nil
}

func validIdentifier(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func isValidColor(s string) bool {
	if strings.HasPrefix(s, "#") {
		hexPart := s[1:]
		if len(hexPart) != 3 && len(hexPart) != 6 && len(hexPart) != 8 {
			return false
		}
		for i := 0; i < len(hexPart); i++ {
			c := hexPart[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
		return true
	}
	switch strings.ToLower(s) {
	case "blue", "red", "green", "amber", "yellow", "cyan", "white", "orange", "purple":
		return true
	default:
		return false
	}
}

func parsePointer(rest string) (*AnnotationCommand, error) {
	// Format: X,Y [COLOR] [id NAME]  OR  X Y [COLOR] [id NAME]
	fields := strings.Fields(rest)
	if len(fields) < 1 {
		return nil, errors.New("pointer requires X,Y")
	}
	var pt domain.Point
	var meta []string
	if strings.Contains(fields[0], ",") {
		p, err := parseCoordPair(fields[0])
		if err != nil {
			return nil, fmt.Errorf("invalid pointer coord: %w", err)
		}
		pt = p
		meta = fields[1:]
	} else {
		if len(fields) < 2 {
			return nil, errors.New("pointer requires X Y coordinates")
		}
		x, err := parseFinite(fields[0], maxCoordAbs)
		if err != nil {
			return nil, fmt.Errorf("invalid pointer X: %w", err)
		}
		y, err := parseFinite(fields[1], maxCoordAbs)
		if err != nil {
			return nil, fmt.Errorf("invalid pointer Y: %w", err)
		}
		pt = domain.Point{X: x, Y: y}
		meta = fields[2:]
	}
	id, color, err := parseOptionalMeta(meta)
	if err != nil {
		return nil, err
	}
	return &AnnotationCommand{
		Op:     AnnotPointer,
		ID:     id,
		Points: []domain.Point{pt},
		Color:  color,
	}, nil
}

func parseCircle(rest string) (*AnnotationCommand, error) {
	// Format: CX,CY,R [COLOR] [id NAME]
	fields := strings.Fields(rest)
	if len(fields) < 1 {
		return nil, errors.New("circle requires CX,CY,R")
	}
	nums := strings.Split(fields[0], ",")
	if len(nums) != 3 {
		return nil, fmt.Errorf("circle requires CX,CY,R got %q", fields[0])
	}
	cx, err := parseFinite(nums[0], maxCoordAbs)
	if err != nil {
		return nil, fmt.Errorf("invalid circle CX: %w", err)
	}
	cy, err := parseFinite(nums[1], maxCoordAbs)
	if err != nil {
		return nil, fmt.Errorf("invalid circle CY: %w", err)
	}
	r, err := parseFinite(nums[2], maxCoordAbs)
	if err != nil || r <= 0 {
		return nil, fmt.Errorf("invalid circle radius %q", nums[2])
	}
	id, color, err := parseOptionalMeta(fields[1:])
	if err != nil {
		return nil, err
	}
	return &AnnotationCommand{
		Op:     AnnotCircle,
		ID:     id,
		Points: []domain.Point{{X: cx, Y: cy}},
		Radius: r,
		Color:  color,
	}, nil
}

func parseArc(rest string) (*AnnotationCommand, error) {
	// Format: CX,CY,R,START_DEG,END_DEG [COLOR] [id NAME]
	fields := strings.Fields(rest)
	if len(fields) < 1 {
		return nil, errors.New("arc requires CX,CY,R,START_DEG,END_DEG")
	}
	nums := strings.Split(fields[0], ",")
	if len(nums) != 5 {
		return nil, fmt.Errorf("arc requires 5 numeric args got %q", fields[0])
	}
	cx, err := parseFinite(nums[0], maxCoordAbs)
	if err != nil {
		return nil, fmt.Errorf("invalid arc CX: %w", err)
	}
	cy, err := parseFinite(nums[1], maxCoordAbs)
	if err != nil {
		return nil, fmt.Errorf("invalid arc CY: %w", err)
	}
	r, err := parseFinite(nums[2], maxCoordAbs)
	if err != nil || r <= 0 {
		return nil, fmt.Errorf("invalid arc radius %q", nums[2])
	}
	startDeg, err := parseFinite(nums[3], 3600)
	if err != nil {
		return nil, fmt.Errorf("invalid arc start angle: %w", err)
	}
	endDeg, err := parseFinite(nums[4], 3600)
	if err != nil {
		return nil, fmt.Errorf("invalid arc end angle: %w", err)
	}
	id, color, err := parseOptionalMeta(fields[1:])
	if err != nil {
		return nil, err
	}
	return &AnnotationCommand{
		Op:         AnnotArc,
		ID:         id,
		Points:     []domain.Point{{X: cx, Y: cy}},
		Radius:     r,
		StartAngle: startDeg,
		EndAngle:   endDeg,
		Color:      color,
	}, nil
}

func parseRect(rest string) (*AnnotationCommand, error) {
	// Format: X1,Y1,X2,Y2 [COLOR] [id NAME]
	fields := strings.Fields(rest)
	if len(fields) < 1 {
		return nil, errors.New("rect requires X1,Y1,X2,Y2")
	}
	nums := strings.Split(fields[0], ",")
	if len(nums) != 4 {
		return nil, fmt.Errorf("rect requires X1,Y1,X2,Y2 got %q", fields[0])
	}
	vals := make([]float64, 4)
	for i, n := range nums {
		v, err := parseFinite(n, maxCoordAbs)
		if err != nil {
			return nil, fmt.Errorf("invalid rect coord: %w", err)
		}
		vals[i] = v
	}
	id, color, err := parseOptionalMeta(fields[1:])
	if err != nil {
		return nil, err
	}
	return &AnnotationCommand{
		Op:     AnnotRect,
		ID:     id,
		Points: []domain.Point{{X: vals[0], Y: vals[1]}, {X: vals[2], Y: vals[3]}},
		Color:  color,
	}, nil
}

func parsePath(op AnnotationOp, rest string) (*AnnotationCommand, error) {
	// Format: line X1,Y1 X2,Y2 | polyline X1,Y1 X2,Y2 [X3,Y3 ...] [COLOR] [id NAME]
	fields := strings.Fields(rest)
	var pts []domain.Point
	metaIdx := len(fields)
	for i, f := range fields {
		if strings.Contains(f, ",") {
			if len(pts) >= maxPathPoints {
				return nil, fmt.Errorf("%s exceeds max points %d", op, maxPathPoints)
			}
			pt, err := parseCoordPair(f)
			if err != nil {
				return nil, err
			}
			pts = append(pts, pt)
		} else {
			metaIdx = i
			break
		}
	}
	if op == AnnotLine && len(pts) != 2 {
		return nil, fmt.Errorf("line requires exactly 2 points, got %d", len(pts))
	}
	if op == AnnotPolyline && len(pts) < 2 {
		return nil, errors.New("polyline requires at least 2 points")
	}
	id, color, err := parseOptionalMeta(fields[metaIdx:])
	if err != nil {
		return nil, err
	}
	return &AnnotationCommand{Op: op, ID: id, Points: pts, Color: color}, nil
}

func parseLabel(op AnnotationOp, rest string) (*AnnotationCommand, error) {
	// Format: X,Y [COLOR] [id NAME] : TEXT
	before, after, found := strings.Cut(rest, ":")
	if !found {
		return nil, fmt.Errorf("%s requires ': TEXT'", op)
	}
	text := strings.TrimSpace(after)
	if text == "" {
		return nil, fmt.Errorf("%s text cannot be empty", op)
	}
	if len(text) > maxTextBytes {
		return nil, fmt.Errorf("%s text exceeds %d bytes", op, maxTextBytes)
	}
	fields := strings.Fields(strings.TrimSpace(before))
	if len(fields) < 1 {
		return nil, fmt.Errorf("%s requires X,Y", op)
	}
	pt, err := parseCoordPair(fields[0])
	if err != nil {
		return nil, err
	}
	id, color, err := parseOptionalMeta(fields[1:])
	if err != nil {
		return nil, err
	}
	return &AnnotationCommand{
		Op:     op,
		ID:     id,
		Points: []domain.Point{pt},
		Color:  color,
		Text:   text,
	}, nil
}

func validKeyToken(k string) bool {
	if len(k) == 0 || len(k) > 32 {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func parseAction(op, rest string) (*domain.Action, bool, error) {
	switch op {
	case "move":
		fields := strings.Fields(rest)
		if len(fields) < 1 || len(fields) > 2 {
			return nil, true, errors.New("move requires X,Y [deliberate|balanced|fast]")
		}
		pt, err := parseCoordPair(fields[0])
		if err != nil {
			return nil, true, err
		}
		speed := domain.SpeedBalanced
		if len(fields) == 2 {
			switch domain.SpeedPreset(strings.ToLower(fields[1])) {
			case domain.SpeedDeliberate, domain.SpeedBalanced, domain.SpeedFast:
				speed = domain.SpeedPreset(strings.ToLower(fields[1]))
			default:
				return nil, true, fmt.Errorf("invalid move speed %q", fields[1])
			}
		}
		return &domain.Action{
			Kind:        domain.ActionMove,
			TargetPoint: pt,
			Speed:       speed,
			BaseRisk:    domain.RiskL1LowImpact,
		}, true, nil

	case "click":
		fields := strings.Fields(rest)
		if len(fields) != 1 {
			return nil, true, errors.New("click requires X,Y")
		}
		pt, err := parseCoordPair(fields[0])
		if err != nil {
			return nil, true, err
		}
		return &domain.Action{
			Kind:        domain.ActionClick,
			TargetPoint: pt,
			MouseButton: "left",
			BaseRisk:    domain.RiskL2Interactive,
		}, true, nil

	case "drag":
		fields := strings.Fields(rest)
		if len(fields) != 2 {
			return nil, true, errors.New("drag requires X1,Y1 X2,Y2")
		}
		p1, err := parseCoordPair(fields[0])
		if err != nil {
			return nil, true, err
		}
		p2, err := parseCoordPair(fields[1])
		if err != nil {
			return nil, true, err
		}
		return &domain.Action{
			Kind:        domain.ActionDrag,
			TargetPoint: p1,
			EndPoint:    p2,
			MouseButton: "left",
			BaseRisk:    domain.RiskL2Interactive,
		}, true, nil

	case "scroll":
		parts := strings.Split(strings.TrimSpace(rest), ",")
		if len(parts) < 1 || len(parts) > 2 || strings.TrimSpace(parts[0]) == "" {
			return nil, true, errors.New("scroll requires DY[,DX]")
		}
		dy, err := parseFinite(parts[0], maxScrollAbs)
		if err != nil {
			return nil, true, fmt.Errorf("invalid scroll DY: %w", err)
		}
		var dx float64
		if len(parts) == 2 {
			dx, err = parseFinite(parts[1], maxScrollAbs)
			if err != nil {
				return nil, true, fmt.Errorf("invalid scroll DX: %w", err)
			}
		}
		return &domain.Action{
			Kind:     domain.ActionScroll,
			DeltaX:   dx,
			DeltaY:   dy,
			BaseRisk: domain.RiskL1LowImpact,
		}, true, nil

	case "press", "hotkey":
		rawTokens := strings.Fields(rest)
		var keys []string
		for _, rt := range rawTokens {
			if op == "hotkey" && strings.Contains(rt, "+") {
				for _, part := range strings.Split(rt, "+") {
					part = strings.TrimSpace(part)
					if part == "" {
						return nil, true, fmt.Errorf("invalid key token %q", rt)
					}
					keys = append(keys, part)
				}
			} else {
				keys = append(keys, rt)
			}
		}
		if len(keys) == 0 || len(keys) > maxKeysPerAction {
			return nil, true, fmt.Errorf("%s requires 1..%d keys", op, maxKeysPerAction)
		}
		for _, k := range keys {
			if !validKeyToken(k) {
				return nil, true, fmt.Errorf("invalid key token %q", k)
			}
		}
		kind := domain.ActionPress
		if op == "hotkey" {
			kind = domain.ActionHotkey
		}
		return &domain.Action{
			Kind:     kind,
			Keys:     keys,
			BaseRisk: domain.RiskL2Interactive,
		}, true, nil

	case "text":
		if rest == "" || len(rest) > maxTextBytes {
			return nil, true, fmt.Errorf("text requires 1..%d bytes", maxTextBytes)
		}
		return &domain.Action{
			Kind:     domain.ActionText,
			Text:     rest,
			BaseRisk: domain.RiskL2Interactive,
		}, true, nil

	case "release":
		if strings.TrimSpace(rest) != "" {
			return nil, true, errors.New("release takes no arguments")
		}
		return &domain.Action{
			Kind:     domain.ActionRelease,
			BaseRisk: domain.RiskL1LowImpact,
		}, true, nil
	}

	return nil, false, nil
}
