package grounding

import (
	"fmt"
	"strings"

	"github.com/web-casa/divemakeup/internal/domain"
)

// DeicticResult captures pointer-anchored context resolved from spoken/typed deictic pronouns.
type DeicticResult struct {
	HasDeictic        bool
	Resolved          bool
	RedactedSensitive bool
	Element           *Element
	ContextNote       string
	EnrichedPrompt    string
}

var deicticTokensEN = []string{
	"this", "that", "here", "these", "those", "it",
}

var deicticTokensZH = []string{
	"这个", "这里", "那个", "那里", "这儿", "那儿", "这边", "那边", "此处", "这里面",
}

// ContainsDeicticReference checks whether prompt contains an English or Chinese deictic reference
// that benefits from anchoring to the UI control currently under the user's live mouse pointer.
func ContainsDeicticReference(prompt string) bool {
	lower := strings.ToLower(strings.TrimSpace(prompt))
	if lower == "" {
		return false
	}
	for _, zh := range deicticTokensZH {
		if strings.Contains(lower, zh) {
			return true
		}
	}
	fields := strings.FieldsFunc(lower, func(r rune) bool {
		return !(r >= 'a' && r <= 'z')
	})
	for _, f := range fields {
		for _, tok := range deicticTokensEN {
			if f == tok {
				return true
			}
		}
	}
	return false
}

// ResolveDeicticReference detects deictic words ("this/that/here/这个/这里") and anchors them
// to the read-only AX element under cursorPt. Sensitive/password elements are NEVER leaked.
func ResolveDeicticReference(prompt string, cursorPt domain.Point, elements []Element) DeicticResult {
	res := DeicticResult{
		HasDeictic:     ContainsDeicticReference(prompt),
		EnrichedPrompt: prompt,
	}
	if !res.HasDeictic {
		return res
	}
	el, err := HitTest(cursorPt, elements)
	if err == ErrHitTestSensitiveTarget {
		res.RedactedSensitive = true
		res.ContextNote = "[Cursor target: redacted sensitive/password control]"
		res.EnrichedPrompt = prompt + "\n" + res.ContextNote
		return res
	}
	if err != nil || el == nil {
		return res
	}
	res.Resolved = true
	res.Element = el
	role := strings.TrimSpace(el.Role)
	if role == "" {
		role = "control"
	}
	name := strings.TrimSpace(el.Name)
	center := el.Center()
	if name != "" {
		res.ContextNote = fmt.Sprintf("[Cursor target: %s %q at (%.0f, %.0f)]", role, name, center.X, center.Y)
	} else {
		res.ContextNote = fmt.Sprintf("[Cursor target: %s at (%.0f, %.0f)]", role, center.X, center.Y)
	}
	res.EnrichedPrompt = prompt + "\n" + res.ContextNote
	return res
}
