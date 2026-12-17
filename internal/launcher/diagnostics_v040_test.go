package launcher

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDoctorBenchAndOptInReleaseChecker(t *testing.T) {
	rep := RunDoctorReport()
	if rep.Version == "" || len(rep.Checks) == 0 {
		t.Fatalf("RunDoctorReport returned empty report: %+v", rep)
	}
	if raw, err := json.Marshal(rep); err != nil || len(raw) == 0 {
		t.Fatalf("DoctorReport JSON marshal failed: %v", err)
	}

	bench := RunDeterministicBench()
	if bench.SampleCount != 64 || bench.CanvasZeroDOMClickErrorPx > 0.01 {
		t.Fatalf("unexpected bench result: %+v", bench)
	}

	// SSRF non-GitHub non-loopback host rejected fail-closed (Pi P2-6).
	ssrf := CheckLatestReleaseOptIn(context.Background(), "0.4.0", true, "https://evil.example/releases/latest")
	if ssrf.Checked {
		t.Fatalf("disallowed release API host must be blocked fail-closed")
	}

	hit := false
	tagToServe := "v0.9.9"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		_ = json.NewEncoder(w).Encode(map[string]string{
			"tag_name": tagToServe,
			"html_url": "https://github.com/web-casa/divemakeup/releases/tag/" + tagToServe,
		})
	}))
	defer srv.Close()

	// Opt-in OFF MUST NEVER hit network!
	off := CheckLatestReleaseOptIn(context.Background(), "0.4.0", false, srv.URL)
	if hit || off.Checked {
		t.Fatalf("opt-in=false MUST NOT perform any network request")
	}

	on := CheckLatestReleaseOptIn(context.Background(), "0.4.0", true, srv.URL)
	if !hit || !on.Checked || !on.UpdateAvail || on.LatestVersion != "0.9.9" || on.VerifyHint == "" {
		t.Fatalf("opt-in=true check mismatch: %+v", on)
	}

	// Older tag MUST NOT report UpdateAvail (strict semver compare; Pi P2-6).
	tagToServe = "v0.3.9"
	older := CheckLatestReleaseOptIn(context.Background(), "0.4.0", true, srv.URL)
	if !older.Checked || older.UpdateAvail {
		t.Fatalf("older release v0.3.9 must NOT trigger UpdateAvail vs 0.4.0: %+v", older)
	}
}
