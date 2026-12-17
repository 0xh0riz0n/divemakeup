package gemini

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func FuzzGeminiBidiDecode(f *testing.F) {
	f.Add(
		[]byte(`{"serverContent":{"modelTurn":{"parts":[{"text":"Look at the top bar"}]},"turnComplete":true}}`),
		"annotate_screen",
		[]byte(`{"observation_id":"obs-1","space":"frame_px","annotations":[{"op":"rect","points":[{"x":10,"y":20},{"x":100,"y":80}],"color":"#3566F0"}]}`),
		"45.5s",
		"call-123",
	)
	f.Add(
		[]byte(`{"toolCall":{"functionCalls":[{"id":"c1","name":"annotate_screen","args":{"observation_id":"obs-1"}}]}}`),
		"run_shell",
		[]byte(`{"observation_id":"obs-1","observation_id":"obs-1"}`),
		"-10s",
		"bad\x00id",
	)
	f.Add([]byte(`{"goAway":{"timeLeft":"12s"}}`), "annotate_screen", []byte(`[]`), "99999999999s", "")

	tctx := turnAnnotationContext{
		SessionID:       "sess-fuzz",
		Epoch:           1,
		TurnID:          "turn-1",
		ObservationID:   "obs-1",
		DisplayRevision: 1,
		TargetRevision:  1,
		DefaultTileID:   "main",
	}

	f.Fuzz(func(t *testing.T, rawMsg []byte, toolName string, rawArgs []byte, durStr, serverID string) {
		if len(rawMsg) > 64*1024 {
			rawMsg = rawMsg[:64*1024]
		}
		if len(rawArgs) > 64*1024 {
			rawArgs = rawArgs[:64*1024]
		}

		// 1. Inbound BidiGenerateContentServerMessage decoding with bounded slice ceilings.
		var msg serverMessage
		if err := json.Unmarshal(rawMsg, &msg); err == nil {
			if msg.ServerContent != nil && msg.ServerContent.ModelTurn != nil {
				if len(msg.ServerContent.ModelTurn.Parts) > MaxModelPartsPerMessage {
					t.Fatalf("boundedPartSlice exceeded ceiling: %d", len(msg.ServerContent.ModelTurn.Parts))
				}
			}
			if msg.ToolCall != nil && len(msg.ToolCall.FunctionCalls) > MaxToolCallsPerMessage {
				t.Fatalf("boundedFunctionCallSlice exceeded ceiling: %d", len(msg.ToolCall.FunctionCalls))
			}
			if msg.ToolCallCancellation != nil && len(msg.ToolCallCancellation.IDs) > MaxCancelIDsPerMessage {
				t.Fatalf("boundedCancelIDSlice exceeded ceiling: %d", len(msg.ToolCallCancellation.IDs))
			}
			if msg.UsageMetadata != nil {
				inTok, outTok, cost := estimateUsageCostUSD(msg.UsageMetadata)
				if inTok < 0 || outTok < 0 || math.IsNaN(cost) || math.IsInf(cost, 0) || cost < 0 {
					t.Fatalf("invalid usage estimate: in=%d out=%d cost=%v", inTok, outTok, cost)
				}
			}
		}

		// 2. Tool call parser must always reject disallowed tool names.
		_, _, err := parseAnnotateScreenToolCall(toolName, json.RawMessage(rawArgs), tctx)
		if strings.TrimSpace(toolName) != AnnotateScreenToolName && err == nil {
			t.Fatalf("disallowed Gemini tool %q unexpectedly accepted", toolName)
		}

		// 3. Protobuf duration & server ID / resumption handle validators.
		if d, ok := parseProtobufDuration(durStr); ok && d < 0 {
			t.Fatalf("parseProtobufDuration returned negative duration: %v", d)
		}
		if id, ok := validBoundedServerID(serverID); ok && len(id) > MaxServerIDBytes {
			t.Fatalf("validBoundedServerID exceeded cap: %d", len(id))
		}
		if h, ok := validBoundedResumeHandle(serverID); ok && len(h) > MaxResumeHandleBytes {
			t.Fatalf("validBoundedResumeHandle exceeded cap: %d", len(h))
		}
	})
}
