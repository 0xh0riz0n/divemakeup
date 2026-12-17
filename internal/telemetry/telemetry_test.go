package telemetry

import (
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestTelemetryRedactsSecretsAllowlistAndDeepCopiesRecords(t *testing.T) {
	rec := NewRecorder(16)
	tc := TraceContext{
		TraceID:   "tr-1 Bearer short1",
		SessionID: "sess-1",
		Epoch:     3,
		ActionID:  "act-9",
		Outcome:   domain.OutcomeVerified,
	}

	rec.RecordStage(tc, "t0_to_t1_ms Basic dXNlcjpwYXNz", 2*time.Millisecond)
	rec.Log(tc, `{"password":"my secret pass","access_token":"tok123"} Cookie: sid=xyz; Bearer abc`, map[string]string{
		"api_key":       "sk-test1234567890abcdef", // Not allowlisted -> dropped!
		"raw_image":     "base64data",              // Not allowlisted -> dropped!
		"authorization": "Basic dXNlcjpwYXNz",      // Not allowlisted -> dropped!
		"note":          `password="my spaced secret" refresh_token=rt_9999 AIzaSyD1234567890abcdefghijk`,
		"safe":          "ok",
		"provider":      "qwen-omni",
	})

	metrics := rec.Metrics()
	if len(metrics) != 1 || strings.Contains(metrics[0].Stage, "dXNlcjpwYXNz") {
		t.Fatalf("Basic auth leaked in stage: %+v", metrics)
	}
	if strings.Contains(metrics[0].Trace.TraceID, "short1") {
		t.Fatalf("short Bearer leaked in TraceID: %q", metrics[0].Trace.TraceID)
	}

	records := rec.Records()
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	ev := records[0].Event
	for _, secret := range []string{"my secret pass", "tok123", "sid=xyz", "Bearer abc"} {
		if strings.Contains(ev, secret) {
			t.Fatalf("secret %q leaked in event: %s", secret, ev)
		}
	}
	if _, exists := records[0].Fields["api_key"]; exists {
		t.Fatal("non-allowlisted api_key field must be dropped")
	}
	if _, exists := records[0].Fields["raw_image"]; exists {
		t.Fatal("non-allowlisted raw_image field must be dropped")
	}
	note := records[0].Fields["note"]
	for _, secret := range []string{"my spaced secret", "rt_9999", "AIzaSyD"} {
		if strings.Contains(note, secret) {
			t.Fatalf("secret %q leaked in note: %q", secret, note)
		}
	}
	if records[0].Fields["safe"] != "ok" || records[0].Fields["provider"] != "qwen-omni" {
		t.Fatalf("allowlisted safe fields corrupted: %+v", records[0].Fields)
	}

	// Mutating returned Fields map MUST NOT mutate internal recorder state.
	records[0].Fields["safe"] = "tampered"
	records2 := rec.Records()
	if records2[0].Fields["safe"] != "ok" {
		t.Fatalf("Records() returned shallow map copy; internal record tampered: %+v", records2[0].Fields)
	}
}
