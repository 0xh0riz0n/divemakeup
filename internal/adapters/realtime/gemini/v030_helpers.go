package gemini

import (
	"encoding/base64"
	"strings"
	"sync"
	"time"
)

// SanitizeGeminiSchema recursively clones a JSON Schema map and strips keys rejected by
// Gemini Live BidiGenerateContent setup (such as additionalProperties, $schema, and $defs;
// learned from icode-dive production hardening).
func SanitizeGeminiSchema(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		switch k {
		case "additionalProperties", "$schema", "$defs":
			continue
		}
		out[k] = sanitizeSchemaValue(v)
	}
	return out
}

func sanitizeSchemaValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return SanitizeGeminiSchema(x)
	case []any:
		cp := make([]any, len(x))
		for i, item := range x {
			cp[i] = sanitizeSchemaValue(item)
		}
		return cp
	default:
		return v
	}
}

// DefaultLateActivityWindow suppresses delayed/echoed ACTIVITY_START signals arriving within
// 1500ms after a tool dispatch or turn handoff so stale server VAD chatter never aborts an active tool
// (BOT-HARI-01 Gemini Live production fix).
const DefaultLateActivityWindow = 1500 * time.Millisecond

// LateActivityGuard tracks tool/turn transition timestamps to filter stale ACTIVITY_START signals.
type LateActivityGuard struct {
	mu           sync.Mutex
	window       time.Duration
	suppressTil  time.Time
	nowFn        func() time.Time
	droppedCount int
}

// NewLateActivityGuard creates a LateActivityGuard with the given suppression window (default 1500ms).
func NewLateActivityGuard(window time.Duration) *LateActivityGuard {
	if window <= 0 {
		window = DefaultLateActivityWindow
	}
	return &LateActivityGuard{
		window: window,
		nowFn:  time.Now,
	}
}

// ArmSuppression engages the late-activity filter immediately after a tool call or turn boundary.
func (g *LateActivityGuard) ArmSuppression() {
	g.mu.Lock()
	g.suppressTil = g.nowFn().Add(g.window)
	g.mu.Unlock()
}

// ShouldIgnoreActivityStart returns true when an incoming ACTIVITY_START falls inside the suppression window.
func (g *LateActivityGuard) ShouldIgnoreActivityStart() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.suppressTil.IsZero() && g.nowFn().Before(g.suppressTil) {
		g.droppedCount++
		return true
	}
	return false
}

// DroppedCount returns the number of stale ACTIVITY_START events filtered.
func (g *LateActivityGuard) DroppedCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.droppedCount
}

// BuildInlinePostActionToolResponse constructs a Gemini Live toolResponse payload that embeds the
// freshly captured post-action JPEG frame directly inside the function response, defeating async
// video-stream frame reordering (BOT-HARI-01 / opensky production pattern).
func BuildInlinePostActionToolResponse(callID, toolName string, result map[string]any, postActionJPEG []byte) map[string]any {
	resp := make(map[string]any, len(result)+1)
	for k, v := range result {
		resp[k] = v
	}
	fr := map[string]any{
		"id":       strings.TrimSpace(callID),
		"name":     strings.TrimSpace(toolName),
		"response": resp,
	}
	if len(postActionJPEG) > 0 {
		fr["parts"] = []map[string]any{
			{
				"inlineData": map[string]string{
					"mimeType": "image/jpeg",
					"data":     base64.StdEncoding.EncodeToString(postActionJPEG),
				},
			},
		}
	}
	return map[string]any{
		"toolResponse": map[string]any{
			"functionResponses": []map[string]any{fr},
		},
	}
}
