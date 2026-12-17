package qwen

import (
	"math"
	"strings"
	"testing"
)

func FuzzQwenServerEventDecode(f *testing.F) {
	f.Add(
		[]byte(`{"type":"session.created","session":{"id":"sess_1"}}`),
		"annotate_screen",
		`{"observation_id":"obs-1","space":"frame_px","annotations":[{"op":"circle","points":[{"x":100,"y":120}],"radius":24,"color":"#3566F0"}]}`,
		"invalid_api_key",
		"secret-token-should-never-appear-in-safe-msg",
	)
	f.Add(
		[]byte(`{"type":"response.done","response":{"id":"r1","usage":{"input_tokens":100,"output_tokens":50}}}`),
		"click_mouse",
		`{"observation_id":"obs-1","observation_id":"obs-1"}`,
		"unknown_code_xyz",
		"sk-live-secret-leak-test",
	)
	f.Add([]byte(`{`), "annotate_screen", `{"observation_id":"obs-1","annotations":[{"op":"circle","points":[{"x":null,"y":1}]}]}`, "", "")

	tctx := turnAnnotationContext{
		SessionID:       "sess-fuzz",
		Epoch:           1,
		TurnID:          "turn-1",
		ObservationID:   "obs-1",
		DisplayRevision: 1,
		TargetRevision:  1,
		DefaultTileID:   "main",
	}

	f.Fuzz(func(t *testing.T, rawEvent []byte, toolName, toolArgs, errCode, errMsg string) {
		if len(rawEvent) > 64*1024 {
			rawEvent = rawEvent[:64*1024]
		}
		if len(toolArgs) > 64*1024 {
			toolArgs = toolArgs[:64*1024]
		}

		// 1. Server event decoding and usage cost estimation must never panic or yield NaN/negative.
		ev, err := parseServerEvent(rawEvent)
		if err == nil && ev.Response != nil && ev.Response.Usage != nil {
			cost := estimateUsageCostUSD(ev.Response.Usage)
			if math.IsNaN(cost) || math.IsInf(cost, 0) || cost < 0 {
				t.Fatalf("invalid usage cost: %v", cost)
			}
		}

		// 2. Duplicate key checker & bounded server ID validator must never panic.
		_ = rejectDuplicateJSONKeys(rawEvent)
		if id, ok := validBoundedServerID(errCode); ok && len(id) > MaxServerIDBytes {
			t.Fatalf("validBoundedServerID exceeded cap: %d", len(id))
		}

		// 3. Tool call parser: non-allowlisted tool MUST ALWAYS fail with ErrDisallowedTool.
		_, _, toolErr := parseAnnotateScreenToolCall(toolName, toolArgs, tctx)
		if toolName != AnnotateScreenToolName && toolErr == nil {
			t.Fatalf("disallowed tool %q unexpectedly accepted", toolName)
		}

		// 4. Error sanitization MUST NEVER reflect raw upstream error messages.
		_, safeMsg := mapSafeServerError(&serverErrorObj{Code: errCode, Type: errCode, Message: errMsg})
		if len(errMsg) >= 12 && strings.Contains(safeMsg, errMsg) {
			t.Fatalf("mapSafeServerError leaked upstream message: %q", safeMsg)
		}
	})
}
