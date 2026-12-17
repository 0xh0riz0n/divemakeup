package mock

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

func TestMockObserverActiveSecondaryExactCoordsSingleWindowAndFaults(t *testing.T) {
	fixed := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	obs := NewObserver(func() time.Time { return fixed })

	// 0. Zero-value ShareMode (ShareDisabled) MUST fail closed.
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{SessionID: "s1", Epoch: 1}); !errors.Is(err, privacy.ErrShareDisabled) {
		t.Fatalf("expected ErrShareDisabled on zero ShareMode, got %v", err)
	}

	// 1. ShareFollowActive capture includes ONLY primary active display.
	snap, err := obs.Capture(context.Background(), ports.CaptureRequest{SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive})
	if err != nil {
		t.Fatalf("Capture default: %v", err)
	}
	if len(snap.Layout.Tiles) != 1 || snap.Layout.Tiles[0].DisplayID != "primary-1080p" {
		t.Fatalf("expected only primary-1080p, got %+v", snap.Layout.Tiles)
	}

	// 2. Explicit secondary opt-in includes both displays with EXACT negative-X mixed DPI geometry.
	snap2, err := obs.Capture(context.Background(), ports.CaptureRequest{
		SessionID:            "s1",
		Epoch:                1,
		ShareMode:            domain.ShareExplicitDisplays,
		AuthorizedDisplayIDs: []string{"primary-1080p", "secondary-neg-125"},
		IncludeSecondaryTile: true,
	})
	if err != nil {
		t.Fatalf("Capture multi: %v", err)
	}
	if len(snap2.Layout.Tiles) != 2 {
		t.Fatalf("expected 2 tiles, got %d", len(snap2.Layout.Tiles))
	}
	secTile := snap2.Layout.Tiles[1]
	mapped, err := snap2.Layout.MapModelPoint(domain.Point{
		X: secTile.TileRect.X + secTile.TileRect.Width/2,
		Y: secTile.TileRect.Y + secTile.TileRect.Height/2,
	})
	if err != nil {
		t.Fatalf("MapModelPoint secondary: %v", err)
	}
	if mapped.DisplayID != "secondary-neg-125" ||
		math.Abs(mapped.DesktopPhysical.X-(-1280)) > 1e-6 ||
		math.Abs(mapped.DesktopPhysical.Y-720) > 1e-6 ||
		math.Abs(mapped.DesktopLogical.X-(-1024)) > 1e-6 ||
		math.Abs(mapped.DesktopLogical.Y-576) > 1e-6 {
		t.Fatalf("unexpected secondary center coords: phys=%+v log=%+v", mapped.DesktopPhysical, mapped.DesktopLogical)
	}

	// 3. Moving active window onto secondary display makes secondary the active default display!
	obs.SetActiveWindow(domain.WindowIdentity{
		WindowID:             "mock-win-sec",
		PID:                  4243,
		ProcessStartUnixNano: 1700000000100,
		AppID:                "com.webcasa.fixture",
		Title:                "Secondary Window",
		Bounds:               domain.Rect{X: -1500, Y: 100, Width: 800, Height: 600},
		Integrity:            domain.IntegrityMedium,
	})
	snapSec, err := obs.Capture(context.Background(), ports.CaptureRequest{SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive})
	if err != nil {
		t.Fatalf("Capture when active window on secondary: %v", err)
	}
	if len(snapSec.Layout.Tiles) != 1 || snapSec.Layout.Tiles[0].DisplayID != "secondary-neg-125" {
		t.Fatalf("expected secondary-neg-125 to be selected as active display, got %+v", snapSec.Layout.Tiles)
	}

	// 4. Strict SingleWindowID MUST fail closed consistently with real Observer.
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{
		SessionID:      "s1",
		Epoch:          1,
		ShareMode:      domain.ShareSingleWindow,
		SingleWindowID: "mock-win-sec",
	}); !errors.Is(err, privacy.ErrSingleWindowUnsupported) {
		t.Fatalf("expected ErrSingleWindowUnsupported, got %v", err)
	}

	// 5. Fault injection: sensitive modal MUST block capture.
	obs.SetFaults(FaultInjection{SensitiveModal: true})
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive}); !errors.Is(err, privacy.ErrCaptureBlockedSensitive) {
		t.Fatalf("expected ErrCaptureBlockedSensitive for sensitive modal, got %v", err)
	}

	// 6. Fault injection: self-pollution MUST fail closed.
	obs.SetFaults(FaultInjection{InjectPollution: true})
	if _, err := obs.Capture(context.Background(), ports.CaptureRequest{SessionID: "s1", Epoch: 1, ShareMode: domain.ShareFollowActive}); !errors.Is(err, privacy.ErrSelfPollutedCapture) {
		t.Fatalf("expected ErrSelfPollutedCapture, got %v", err)
	}

	// 7. Fault injection: elevated UIPI window reflected in ActiveWindow.
	obs.SetFaults(FaultInjection{ElevatedUIPI: true})
	win, err := obs.ActiveWindow(context.Background(), 0)
	if err != nil || win.Integrity != domain.IntegrityHigh {
		t.Fatalf("expected IntegrityHigh under ElevatedUIPI fault, got %+v err=%v", win, err)
	}
}
