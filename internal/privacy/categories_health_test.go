package privacy

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

func TestCategorizedSensitiveTargetPolicyHardFloorsAndTerminalOptOut(t *testing.T) {
	// Zero-value Policy MUST enforce hard floors AND default terminal protection.
	defPol := MergeWithDefaults(Policy{})
	optOutTermPol := MergeWithDefaults(Policy{AllowTerminals: true, SensitiveKeywords: []string{"secret-ledger"}})

	// Hard floors MUST match even when AllowTerminals=true!
	hardCases := []struct {
		name string
		win  domain.WindowIdentity
		cat  SensitiveCategory
	}{
		{"1password", domain.WindowIdentity{AppID: "com.1password.1password", Title: "Personal Vault"}, CategoryPasswordManager},
		{"bitwarden", domain.WindowIdentity{AppID: "Bitwarden", Title: "Vault"}, CategoryPasswordManager},
		{"apple_passwords_bundle", domain.WindowIdentity{AppID: "com.apple.Passwords", Title: "Passwords"}, CategoryPasswordManager},
		{"macos_passwords_owner", domain.WindowIdentity{AppID: "Passwords", Title: "All"}, CategoryPasswordManager},
		{"windows_credentials_title", domain.WindowIdentity{AppID: "explorer.exe", Title: "Windows Credentials"}, CategoryPasswordManager},
		{"security_agent", domain.WindowIdentity{AppID: "SecurityAgent", Title: "Touch ID Prompt"}, CategorySystemAuthAndLock},
		{"uac_consent", domain.WindowIdentity{AppID: "consent.exe", Title: "User Account Control"}, CategorySystemAuthAndLock},
		{"uac_title_only", domain.WindowIdentity{AppID: "SystemDialog", Title: "UAC Elevation Prompt"}, CategorySystemAuthAndLock},
		{"secure_input", domain.WindowIdentity{AppID: "com.example.app", Title: "Normal Title", IsSecureInput: true}, CategorySystemAuthAndLock},
	}
	for _, tc := range hardCases {
		for _, pol := range []Policy{defPol, optOutTermPol} {
			cls := pol.ClassifyWindow(tc.win)
			if !cls.Matched || !cls.HardFloor || cls.Category != tc.cat {
				t.Fatalf("%s: expected hard-floor match cat=%q, got %+v", tc.name, tc.cat, cls)
			}
			// ReasonCode MUST NEVER echo raw window title!
			if tc.win.Title != "" && strings.Contains(cls.ReasonCode, tc.win.Title) {
				t.Fatalf("%s: ReasonCode leaked raw window title", tc.name)
			}
		}
	}

	// Terminals (including macOS CGWindowOwnerName-shaped AppIDs like "Warp" / "kitty")
	// are protected by default (HardFloor=false) and allowed ONLY when AllowTerminals=true.
	for _, termWin := range []domain.WindowIdentity{
		{AppID: "Terminal", Title: "zsh — /Users/dev"},
		{AppID: "com.googlecode.iterm2", Title: "prod-ssh"},
		{AppID: "Warp", Title: "workspace"},
		{AppID: "kitty", Title: "shell"},
		{AppID: "Ghostty", Title: "shell"},
		{AppID: "WindowsTerminal.exe", Title: "PowerShell"},
	} {
		clsDef := defPol.ClassifyWindow(termWin)
		if !clsDef.Matched || clsDef.HardFloor || clsDef.Category != CategoryTerminal {
			t.Fatalf("expected default terminal protection for %s, got %+v", termWin.AppID, clsDef)
		}
		clsOpt := optOutTermPol.ClassifyWindow(termWin)
		if clsOpt.Matched {
			t.Fatalf("expected terminal allowed when AllowTerminals=true for %s, got %+v", termWin.AppID, clsOpt)
		}
	}

	// Non-sensitive browser windows mentioning "kitty", "warp", or "evacuate" in titles MUST NOT false-positive.
	for _, benign := range []domain.WindowIdentity{
		{AppID: "Safari", Title: "Cute kitty video"},
		{AppID: "Google Chrome", Title: "Evacuate drill guide & warp drive"},
	} {
		if cls := defPol.ClassifyWindow(benign); cls.Matched {
			t.Fatalf("benign window falsely classified sensitive: %+v", cls)
		}
	}

	// Custom keyword matches CategoryCustomKeyword without leaking title.
	customCls := optOutTermPol.ClassifyWindow(domain.WindowIdentity{AppID: "com.example.doc", Title: "Q4 Secret-Ledger Sheet"})
	if !customCls.Matched || customCls.HardFloor || customCls.Category != CategoryCustomKeyword {
		t.Fatalf("expected custom keyword match, got %+v", customCls)
	}
}

func TestAdaptiveJPEGBudgetSynchronizesCompositionLayoutAndFailsClosed(t *testing.T) {
	// Deterministic high-entropy pseudo-random pixel pattern so 1920x1080 JPEG at Q=80 is >> 150 KiB.
	const (
		w = 1920
		h = 1080
	)
	noisy := image.NewRGBA(image.Rect(0, 0, w, h))
	var state uint32 = 0x12345678
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			state ^= state << 13
			state ^= state >> 17
			state ^= state << 5
			noisy.SetRGBA(x, y, color.RGBA{
				R: uint8(state & 0xFF),
				G: uint8((state >> 8) & 0xFF),
				B: uint8((state >> 16) & 0xFF),
				A: 255,
			})
		}
	}

	raw := []RawDisplayFrame{
		{
			Display: domain.DisplayInfo{
				ID:             "disp-noisy",
				PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: w, Height: h},
				LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: w, Height: h},
				ScaleFactor:    1.0,
				IsPrimary:      true,
			},
			Image:           noisy,
			IsActiveDisplay: true,
			Exclusion:       ExclusionVerified,
		},
	}
	win := domain.WindowIdentity{
		WindowID:             "win-1",
		PID:                  101,
		ProcessStartUnixNano: 1000,
		AppID:                "com.example.canvas",
		Title:                "Canvas",
		Bounds:               domain.Rect{X: 100, Y: 100, Width: 800, Height: 600},
		Integrity:            domain.IntegrityMedium,
	}

	pol := DefaultPolicy()
	// First verify unconstrained Q=80 JPEG is significantly larger than 120 KiB.
	unconstrained, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID:     "s-adapt",
		Epoch:         1,
		ShareMode:     domain.ShareFollowActive,
		MaxLongEdgePx: 1920,
	}, 1, 1, win, nil, raw, time.Now())
	if err != nil {
		t.Fatalf("unconstrained FilterAndCompose: %v", err)
	}
	if len(unconstrained.EncodedJPEG) < 150*1024 {
		t.Fatalf("expected noisy 1080p JPEG > 150 KiB to exercise adaptive downscaling, got %d B", len(unconstrained.EncodedJPEG))
	}

	// Now enforce a tight 120 KiB budget: must adapt quality/resolution AND keep CompositionLayout 100% synced!
	const budget = 120 * 1024
	adapted, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID:       "s-adapt",
		Epoch:           2,
		ShareMode:       domain.ShareFollowActive,
		MaxLongEdgePx:   1920,
		MaxEncodedBytes: budget,
	}, 1, 1, win, nil, raw, time.Now())
	if err != nil {
		t.Fatalf("adaptive FilterAndCompose failed: %v", err)
	}
	if len(adapted.EncodedJPEG) > budget {
		t.Fatalf("adapted JPEG %d B exceeded budget %d B", len(adapted.EncodedJPEG), budget)
	}

	cfg, err := jpeg.DecodeConfig(bytes.NewReader(adapted.EncodedJPEG))
	if err != nil {
		t.Fatalf("jpeg.DecodeConfig: %v", err)
	}
	if float64(cfg.Width) != adapted.Layout.EncodedSize.Width || float64(cfg.Height) != adapted.Layout.EncodedSize.Height {
		t.Fatalf("CompositionLayout desynced from EncodedJPEG: jpeg=%dx%d layout=%.0fx%.0f",
			cfg.Width, cfg.Height, adapted.Layout.EncodedSize.Width, adapted.Layout.EncodedSize.Height)
	}
	// Verify center of adapted tile still maps to exact physical display center (960, 540).
	tile := adapted.Layout.Tiles[0]
	mp, err := adapted.Layout.MapModelPoint(domain.Point{
		X: tile.TileRect.X + tile.TileRect.Width/2,
		Y: tile.TileRect.Y + tile.TileRect.Height/2,
	})
	if err != nil {
		t.Fatalf("MapModelPoint on adapted layout: %v", err)
	}
	if math.Abs(mp.DesktopPhysical.X-960) > 1e-6 || math.Abs(mp.DesktopPhysical.Y-540) > 1e-6 {
		t.Fatalf("adapted layout center mapped to %+v, want (960, 540)", mp.DesktopPhysical)
	}

	// Impossible tiny budget MUST fail closed with ErrEncodedSizeExceeded.
	if _, _, err := pol.FilterAndCompose(ports.CaptureRequest{
		SessionID:       "s-adapt",
		Epoch:           3,
		ShareMode:       domain.ShareFollowActive,
		MaxLongEdgePx:   1920,
		MaxEncodedBytes: 128,
	}, 1, 1, win, nil, raw, time.Now()); !errors.Is(err, ErrEncodedSizeExceeded) {
		t.Fatalf("expected ErrEncodedSizeExceeded for 128B budget, got %v", err)
	}
}

func TestExclusionHealthMachineLifecycleStickyBlockAndRace(t *testing.T) {
	now := time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC)
	hm := NewExclusionHealthMachine(func() time.Time { return now })

	// Starts Unknown -> fail-closed (CanUpload=false, NeedsVerification=true).
	if hm.CanUpload() || !hm.NeedsVerification() {
		t.Fatalf("initial health must fail closed: %+v", hm.Snapshot())
	}

	hm.BeginConfiguring()
	gen1, ok := hm.BeginVerifying()
	if !ok || hm.CanUpload() {
		t.Fatal("Verifying state must succeed from Configuring and not upload before clean probe result")
	}

	// Clean configured capture bound to exact probeGen -> Healthy.
	if st := hm.RecordObservation(gen1, 1, ExclusionConfigured, SelfPollutionResult{}, nil); st != HealthHealthy {
		t.Fatalf("expected HealthHealthy, got %s", st)
	}
	if !hm.CanUpload() || hm.NeedsVerification() || hm.RequiresWarning() {
		t.Fatalf("unexpected healthy flags: %+v", hm.Snapshot())
	}

	// Partial non-fullscreen fallback masking -> Degraded (uploads allowed with UI warning).
	if st := hm.RecordObservation(gen1, 1, ExclusionFallbackMasked, SelfPollutionResult{}, nil); st != HealthDegraded {
		t.Fatalf("expected HealthDegraded, got %s", st)
	}
	if !hm.CanUpload() || !hm.RequiresWarning() {
		t.Fatal("Degraded state must permit upload with warning banner")
	}

	// Self-pollution hit -> Blocked immediately (CanUpload=false), strictly sticky against stale or
	// unrecovered clean probes AND against BeginVerifying().
	if st := hm.RecordObservation(gen1, 1, ExclusionConfigured, SelfPollutionResult{Polluted: true, MatchedPixels: 128}, ErrSelfPollutedCapture); st != HealthBlocked {
		t.Fatalf("expected HealthBlocked on self-pollution, got %s", st)
	}
	if hm.CanUpload() || !hm.RequiresWarning() {
		t.Fatal("Blocked state MUST stop all uploads")
	}
	if _, started := hm.BeginVerifying(); started {
		t.Fatal("BeginVerifying MUST NOT clear HealthBlocked; explicit BeginRecoveryVerification is required")
	}
	if st := hm.RecordObservation(hm.Generation(), 1, ExclusionVerified, SelfPollutionResult{}, nil); st != HealthBlocked {
		t.Fatalf("clean observation without explicit recovery MUST NOT clear HealthBlocked, got %s", st)
	}
	if st := hm.RecordObservation(hm.Generation(), 1, ExclusionUnknown, SelfPollutionResult{}, ErrCaptureBlockedSensitive); st != HealthBlocked {
		t.Fatalf("Blocked state must remain sticky across transient capture errors, got %s", st)
	}

	// Explicit recovery verification -> clean probe restores Healthy.
	recGen := hm.BeginRecoveryVerification("overlay_rebuilt")
	if hm.CanUpload() {
		t.Fatal("BeginRecoveryVerification must stay non-uploading until probe succeeds")
	}
	if st := hm.RecordObservation(recGen, 1, ExclusionVerified, SelfPollutionResult{}, nil); st != HealthHealthy {
		t.Fatalf("expected HealthHealthy after explicit recovery probe, got %s", st)
	}
	if !hm.CanUpload() {
		t.Fatal("expected Healthy after re-verification")
	}

	// P0-2 regression: topology change bumps generation & displayRev; a late successful probe from
	// old generation/revision MUST NOT reopen upload authorization or downgrade DisplayRevision!
	oldGen := hm.Generation()
	hm.OnTopologyOrOverlayChanged(2, "displays_changed")
	if hm.CanUpload() || !hm.NeedsVerification() || hm.Snapshot().DisplayRevision != 2 {
		t.Fatalf("topology change must force fresh verification: %+v", hm.Snapshot())
	}
	if st := hm.RecordObservation(oldGen, 1, ExclusionVerified, SelfPollutionResult{}, nil); st != HealthUnknown {
		t.Fatalf("stale probe from oldGen/rev1 MUST NOT reopen upload after topology change, got %s", st)
	}
	if hm.CanUpload() || hm.Snapshot().DisplayRevision != 2 {
		t.Fatalf("stale probe mutated upload authorization or regressed displayRev: %+v", hm.Snapshot())
	}
	// Even with current gen, an older displayRev=1 result MUST be rejected.
	gen2, ok := hm.BeginVerifying()
	if !ok {
		t.Fatal("expected BeginVerifying after topology change")
	}
	if st := hm.RecordObservation(gen2, 1, ExclusionVerified, SelfPollutionResult{}, nil); st != HealthVerifying {
		t.Fatalf("stale displayRev=1 probe must be rejected when DisplayRevision==2, got %s", st)
	}
	if st := hm.RecordObservation(gen2, 2, ExclusionVerified, SelfPollutionResult{}, nil); st != HealthHealthy {
		t.Fatalf("fresh gen2/rev2 probe must restore Healthy, got %s", st)
	}

	// Concurrent race check.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				hm.BeginConfiguring()
				g, _ := hm.BeginVerifying()
				hm.RecordObservation(g, uint64(j+2), ExclusionConfigured, SelfPollutionResult{}, nil)
				_ = hm.CanUpload()
				_ = hm.Snapshot()
				if j%10 == 0 {
					hm.OnTopologyOrOverlayChanged(uint64(j+3), "rebuild")
				}
			}
		}(i)
	}
	wg.Wait()
}
