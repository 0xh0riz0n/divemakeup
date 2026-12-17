package gemini

import (
	"testing"
	"time"
)

func TestSanitizeGeminiSchemaAndLateActivityGuardAndInlineToolResponse(t *testing.T) {
	dirty := map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"type":                 "object",
		"additionalProperties": false,
		"$defs":                map[string]any{"x": 1},
		"properties": map[string]any{
			"box": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"x": map[string]any{"type": "number"},
				},
			},
		},
	}
	clean := SanitizeGeminiSchema(dirty)
	if _, ok := clean["additionalProperties"]; ok {
		t.Fatal("root additionalProperties must be stripped")
	}
	if _, ok := clean["$schema"]; ok {
		t.Fatal("root $schema must be stripped")
	}
	if _, ok := clean["$defs"]; ok {
		t.Fatal("root $defs must be stripped")
	}
	props := clean["properties"].(map[string]any)
	box := props["box"].(map[string]any)
	if _, ok := box["additionalProperties"]; ok {
		t.Fatal("nested additionalProperties must be stripped")
	}

	// LateActivityGuard 1500ms suppression
	now := time.Now()
	g := NewLateActivityGuard(1500 * time.Millisecond)
	g.nowFn = func() time.Time { return now }
	if g.ShouldIgnoreActivityStart() {
		t.Fatal("unarmed guard must not suppress")
	}
	g.ArmSuppression()
	now = now.Add(800 * time.Millisecond)
	if !g.ShouldIgnoreActivityStart() {
		t.Fatal("expected suppression within 1500ms window")
	}
	now = now.Add(800 * time.Millisecond) // 1600ms total
	if g.ShouldIgnoreActivityStart() {
		t.Fatal("guard must expire after 1500ms window")
	}
	if g.DroppedCount() != 1 {
		t.Fatalf("expected dropped=1, got %d", g.DroppedCount())
	}

	// Inline post-action JPEG frame in toolResponse
	tr := BuildInlinePostActionToolResponse("call-1", "click_target", map[string]any{"ok": true}, []byte{0xff, 0xd8, 0xff})
	inner := tr["toolResponse"].(map[string]any)
	frs := inner["functionResponses"].([]map[string]any)
	if len(frs) != 1 || frs[0]["id"] != "call-1" {
		t.Fatalf("unexpected toolResponse: %+v", tr)
	}
	parts := frs[0]["parts"].([]map[string]any)
	inline := parts[0]["inlineData"].(map[string]string)
	if inline["mimeType"] != "image/jpeg" || inline["data"] == "" {
		t.Fatalf("expected inlineData jpeg payload, got %+v", inline)
	}
}
