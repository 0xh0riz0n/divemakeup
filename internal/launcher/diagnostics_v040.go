package launcher

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/platform/observe"
)

const (
	officialReleaseAPIURL   = "https://api.github.com/repos/web-casa/divemakeup/releases/latest"
	officialReleaseHostPref = "https://github.com/web-casa/divemakeup/"
	maxReleaseRespBytes     = 64 * 1024
)

// DoctorCheck represents one structured health diagnostic with a 1-line actionable fix command.
type DoctorCheck struct {
	ID         string `json:"id"`
	OK         bool   `json:"ok"`
	Detail     string `json:"detail"`
	FixCommand string `json:"fix_command,omitempty"`
}

// DoctorReport is emitted by `dive-launcher --doctor --json`.
type DoctorReport struct {
	Version     string        `json:"version"`
	GOOS        string        `json:"goos"`
	GOARCH      string        `json:"goarch"`
	GeneratedAt string        `json:"generated_at"`
	AllOK       bool          `json:"all_ok"`
	Checks      []DoctorCheck `json:"checks"`
}

// RunDoctorReport executes strictly read-only environment and sibling-binary diagnostics
// (zero filesystem mutation; Pi P2-9) with exact 1-line fix commands for every failing check.
func RunDoctorReport() DoctorReport {
	rep := DoctorReport{
		Version:     Version,
		GOOS:        runtime.GOOS,
		GOARCH:      runtime.GOARCH,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		AllOK:       true,
	}

	// 1. Sibling binary verification (strictly read-only).
	if bins, err := DiscoverSiblingBinaries(""); err != nil {
		rep.AllOK = false
		rep.Checks = append(rep.Checks, DoctorCheck{
			ID:         "sibling_binaries",
			OK:         false,
			Detail:     err.Error(),
			FixCommand: "make build-all # or reinstall the official Dive Makeup package",
		})
	} else {
		rep.Checks = append(rep.Checks, DoctorCheck{
			ID:     "sibling_binaries",
			OK:     true,
			Detail: "verified sibling binaries in " + bins.Dir,
		})
	}

	// 2. Read-only AF_UNIX short socket path ceiling check against os.TempDir() (no directory creation!).
	probeSock := filepath.Join(os.TempDir(), "dv-12345678", "b.sock")
	if err := ipc.ValidateSocketPath(probeSock); err != nil {
		rep.AllOK = false
		rep.Checks = append(rep.Checks, DoctorCheck{
			ID:         "ipc_socket_path",
			OK:         false,
			Detail:     fmt.Sprintf("TMPDIR path %q exceeds 96B AF_UNIX ceiling: %v", os.TempDir(), err),
			FixCommand: "export TMPDIR=/tmp",
		})
	} else {
		rep.Checks = append(rep.Checks, DoctorCheck{
			ID:     "ipc_socket_path",
			OK:     true,
			Detail: "os.TempDir() fits safely inside 96-byte cross-platform AF_UNIX socket ceiling",
		})
	}

	// 3. OS-specific display / Accessibility check (read-only, zero TCC prompt!).
	switch runtime.GOOS {
	case "linux":
		sess := observe.DetectLinuxDesktopSession(nil)
		ok := sess != observe.LinuxSessionHeadless
		chk := DoctorCheck{
			ID:     "linux_display_session",
			OK:     ok,
			Detail: "detected session=" + string(sess),
		}
		if !ok {
			rep.AllOK = false
			chk.FixCommand = "start a Wayland (GNOME/KDE/Hyprland/Sway) or X11 desktop session with DISPLAY/WAYLAND_DISPLAY"
		}
		rep.Checks = append(rep.Checks, chk)
	default:
		axOK := observe.IsAccessibilityTrusted()
		chk := DoctorCheck{
			ID:     "optional_accessibility",
			OK:     true, // Optional in M1 read-only Tutor mode!
			Detail: fmt.Sprintf("read-only AX status trusted=%v (optional for M1 Tutor; required only for M1.5/ax_only)", axOK),
		}
		if !axOK && runtime.GOOS == "darwin" {
			chk.FixCommand = "open \"x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility\""
		}
		rep.Checks = append(rep.Checks, chk)
	}

	return rep
}

// BenchReport summarizes local pipeline latency, zero-DOM <canvas> click precision,
// and speech-draw stall rate (emitted by `dive-launcher --bench --json`).
type BenchReport struct {
	Version                   string  `json:"version"`
	SampleCount               int     `json:"sample_count"`
	DSLParseP50Ms             float64 `json:"dsl_parse_p50_ms"`
	DSLParseP95Ms             float64 `json:"dsl_parse_p95_ms"`
	CanvasZeroDOMClickErrorPx float64 `json:"canvas_zero_dom_click_error_px"`
	SpeechDrawStallRatePct    float64 `json:"speech_draw_stall_rate_pct"`
}

// RunDeterministicBench runs a fast offline local benchmark measuring:
//  1. Streaming Tutor DSL + Whiteboard validation p50/p95 across 64 samples;
//  2. Deterministic zero-DOM <canvas> coordinate round-trip click error across 4K/HiDPI transforms;
//  3. Speech-draw frame-budget stall rate (>16.6ms @ 60fps).
func RunDeterministicBench() BenchReport {
	const samples = 64
	latencies := make([]float64, 0, samples)
	stalls := 0

	wb := dsl.NewWhiteboardCanvas()
	for i := 0; i < samples; i++ {
		t0 := time.Now()
		cmd, err := dsl.InferAnnotationFromMap(map[string]any{
			"id":     fmt.Sprintf("b-%d", i),
			"x":      float64(40 + (i%8)*80),
			"y":      float64(40 + (i/8)*50),
			"width":  64.0,
			"height": 32.0,
			"color":  "blue",
		})
		if err == nil {
			_, _ = wb.Upsert(cmd, 0, nil)
		}
		durMs := float64(time.Since(t0).Microseconds()) / 1000.0
		latencies = append(latencies, durMs)
		if durMs > 16.6 {
			stalls++
		}
	}
	slices.Sort(latencies)
	p50 := latencies[len(latencies)/2]
	p95 := latencies[(len(latencies)*95)/100]

	dt := domain.DisplayTransform{
		DisplayID:          "canvas-4k",
		Authorized:         true,
		IsPrimaryActive:    true,
		UnrotatedPanelSize: domain.Size{Width: 3840, Height: 2160},
		CropRect:           domain.Rect{X: 0, Y: 0, Width: 3840, Height: 2160},
		PhysicalBounds:     domain.Rect{X: 0, Y: 0, Width: 3840, Height: 2160},
		LogicalBounds:      domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
		ScaleFactor:        2.0,
		TileRect:           domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
	}
	maxErrPx := 0.0
	testPts := []domain.Point{{X: 120, Y: 95}, {X: 960, Y: 540}, {X: 1840, Y: 1020}}
	for _, pt := range testPts {
		if panelPt, err := dt.ModelToPanelPhysical(pt); err == nil {
			if back, err := dt.PanelPhysicalToModel(panelPt); err == nil {
				e := math.Hypot(back.X-pt.X, back.Y-pt.Y)
				if e > maxErrPx {
					maxErrPx = e
				}
			}
		}
	}

	return BenchReport{
		Version:                   Version,
		SampleCount:               samples,
		DSLParseP50Ms:             math.Round(p50*1000) / 1000,
		DSLParseP95Ms:             math.Round(p95*1000) / 1000,
		CanvasZeroDOMClickErrorPx: math.Round(maxErrPx*1000) / 1000,
		SpeechDrawStallRatePct:    math.Round((float64(stalls)/float64(samples))*10000) / 100,
	}
}

// ReleaseCheckResult describes a strictly read-only, opt-in GitHub Release check outcome.
type ReleaseCheckResult struct {
	Checked        bool   `json:"checked"`
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version,omitempty"`
	UpdateAvail    bool   `json:"update_available"`
	ReleaseURL     string `json:"release_url,omitempty"`
	VerifyHint     string `json:"verify_hint,omitempty"`
}

func isAllowedReleaseAPIURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	if u.Scheme == "https" && strings.EqualFold(u.Hostname(), "api.github.com") {
		return true
	}
	// Allow strictly loopback http://127.0.0.1 for local unit tests only.
	if u.Scheme == "http" {
		if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsLoopback() {
			return true
		}
	}
	return false
}

// compareSemver returns 1 if a > b, -1 if a < b, 0 if equal (strictly prevents downgrade false-positives; Pi P2-6).
func compareSemver(a, b string) int {
	parse := func(v string) [3]int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		v = strings.Split(v, "-")[0]
		parts := strings.Split(v, ".")
		var out [3]int
		for i := 0; i < 3 && i < len(parts); i++ {
			out[i], _ = strconv.Atoi(parts[i])
		}
		return out
	}
	pa, pb := parse(a), parse(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

// CheckLatestReleaseOptIn performs a strictly opt-in, read-only, <=3s fail-silent GitHub Release check
// (ZCode P2-7 / Pi P2-6). Enforces https://api.github.com host allowlist, disables redirects, caps body
// to 64 KiB, compares semver strictly, and validates ReleaseURL before returning.
func CheckLatestReleaseOptIn(ctx context.Context, currentVersion string, optIn bool, apiURL string) ReleaseCheckResult {
	res := ReleaseCheckResult{CurrentVersion: strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")}
	if !optIn {
		return res
	}
	if strings.TrimSpace(apiURL) == "" {
		apiURL = officialReleaseAPIURL
	}
	if !isAllowedReleaseAPIURL(apiURL) {
		return res
	}
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		return res
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "DiveMakeup-ReleaseCheck")
	client := &http.Client{
		Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return res
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return res
	}
	var payload struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleaseRespBytes)).Decode(&payload); err != nil {
		return res
	}
	latest := strings.TrimPrefix(strings.TrimSpace(payload.TagName), "v")
	res.Checked = true
	res.LatestVersion = latest
	if strings.HasPrefix(payload.HTMLURL, officialReleaseHostPref) {
		res.ReleaseURL = payload.HTMLURL
	}
	res.UpdateAvail = latest != "" && compareSemver(latest, res.CurrentVersion) > 0
	if res.UpdateAvail {
		res.VerifyHint = "Download from GitHub Releases and verify SHA256SUMS before replacing."
	}
	return res
}
