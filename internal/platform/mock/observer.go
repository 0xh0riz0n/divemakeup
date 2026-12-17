package mock

import (
	"context"
	"image"
	"image/color"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

// FaultInjection configures deterministic failure scenarios for CI security & fault suites.
type FaultInjection struct {
	CaptureErr        error
	InjectPollution   bool // Paints an unexcluded #FF00FF overlay badge into the active raw frame.
	ModalOccluding    bool
	SensitiveModal    bool
	SensitiveActive   bool
	SecureInputActive bool
	ElevatedUIPI      bool
}

// Observer is a zero-MyGo deterministic headless ports.Observer with virtual clock and fault injection.
type Observer struct {
	mu           sync.RWMutex
	displays     []domain.DisplayInfo
	activeWindow domain.WindowIdentity
	faults       FaultInjection
	policy       privacy.Policy
	nowFn        func() time.Time
	displayRev   uint64
	targetRev    uint64
}

var _ ports.Observer = (*Observer)(nil)

// NewObserver creates a deterministic dual-display mixed-DPI observer (1080p@100% + left 1440p@125% negative-X).
func NewObserver(nowFn func() time.Time) *Observer {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Observer{
		displays: []domain.DisplayInfo{
			{
				ID:             "primary-1080p",
				Name:           "Primary 1080p",
				PhysicalBounds: domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				LogicalBounds:  domain.Rect{X: 0, Y: 0, Width: 1920, Height: 1080},
				ScaleFactor:    1.0,
				IsPrimary:      true,
			},
			{
				ID:             "secondary-neg-125",
				Name:           "Left 1440p 125%",
				PhysicalBounds: domain.Rect{X: -2560, Y: 0, Width: 2560, Height: 1440},
				LogicalBounds:  domain.Rect{X: -2048, Y: 0, Width: 2048, Height: 1152},
				ScaleFactor:    1.25,
				IsPrimary:      false,
			},
		},
		activeWindow: domain.WindowIdentity{
			WindowID:             "mock-win-1",
			PID:                  4242,
			ProcessStartUnixNano: 1700000000000,
			AppID:                "com.webcasa.fixture",
			Title:                "Fixture Target App",
			Bounds:               domain.Rect{X: 100, Y: 100, Width: 800, Height: 600},
			Integrity:            domain.IntegrityMedium,
		},
		policy:     privacy.DefaultPolicy(),
		nowFn:      nowFn,
		displayRev: 1,
		targetRev:  1,
	}
}

// SetFaults updates active fault-injection flags atomically.
func (o *Observer) SetFaults(f FaultInjection) {
	o.mu.Lock()
	o.faults = f
	o.mu.Unlock()
}

// SetActiveWindow replaces the active target window and atomically advances TargetRevision under lock.
func (o *Observer) SetActiveWindow(win domain.WindowIdentity) {
	o.mu.Lock()
	o.activeWindow = win
	o.targetRev++
	o.mu.Unlock()
}

// SetDisplays replaces the virtual display topology and atomically advances DisplayRevision under lock.
func (o *Observer) SetDisplays(displays []domain.DisplayInfo) {
	o.mu.Lock()
	o.displays = append([]domain.DisplayInfo(nil), displays...)
	o.displayRev++
	o.mu.Unlock()
}

func (o *Observer) Displays(ctx context.Context) ([]domain.DisplayInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	return append([]domain.DisplayInfo(nil), o.displays...), nil
}

func (o *Observer) ActiveWindow(ctx context.Context, _ int) (domain.WindowIdentity, error) {
	if err := ctx.Err(); err != nil {
		return domain.WindowIdentity{}, err
	}
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.effectiveWindowLocked(), nil
}

func (o *Observer) Capture(ctx context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return domain.ObservationSnapshot{}, err
	}
	if strings.TrimSpace(req.SingleWindowID) != "" || req.ShareMode == domain.ShareSingleWindow {
		return domain.ObservationSnapshot{}, privacy.ErrSingleWindowUnsupported
	}
	if req.ShareMode == domain.ShareDisabled {
		return domain.ObservationSnapshot{}, privacy.ErrShareDisabled
	}

	o.mu.RLock()
	faults := o.faults
	displays := append([]domain.DisplayInfo(nil), o.displays...)
	win := o.effectiveWindowLocked()
	dispRev := o.displayRev
	targetRev := o.targetRev
	var modal *domain.WindowIdentity
	if faults.ModalOccluding || faults.SensitiveModal {
		modal = &domain.WindowIdentity{
			WindowID:             "mock-modal-1",
			PID:                  win.PID,
			ProcessStartUnixNano: win.ProcessStartUnixNano,
			AppID:                "com.webcasa.fixture",
			Title:                "Unexpected Confirmation Dialog",
			IsModal:              true,
			SensitiveApp:         faults.SensitiveModal,
			Integrity:            domain.IntegrityMedium,
		}
	}
	o.mu.RUnlock()

	if faults.CaptureErr != nil {
		return domain.ObservationSnapshot{}, faults.CaptureErr
	}

	activeID := activeDisplayForWindow(displays, win)
	raw := make([]privacy.RawDisplayFrame, 0, len(displays))
	for i, d := range displays {
		isActive := d.ID == activeID
		img := syntheticFrame(320, 180, uint8(30+i*40))
		excl := privacy.ExclusionVerified
		if isActive && faults.InjectPollution {
			excl = privacy.ExclusionFailed
			for y := 8; y < 24; y++ {
				for x := 8; x < 48; x++ {
					img.SetRGBA(x, y, color.RGBA{R: 255, G: 0, B: 255, A: 255})
				}
			}
			// Let self-pollution scan execute to produce ErrSelfPollutedCapture when InjectPollution is true.
			excl = privacy.ExclusionConfigured
		}
		raw = append(raw, privacy.RawDisplayFrame{
			Display:         d,
			Image:           img,
			IsActiveDisplay: isActive,
			Exclusion:       excl,
		})
	}

	snap, _, err := o.policy.FilterAndCompose(
		req,
		dispRev,
		targetRev,
		win,
		modal,
		raw,
		o.nowFn(),
	)
	return snap, err
}

func activeDisplayForWindow(displays []domain.DisplayInfo, win domain.WindowIdentity) string {
	if !win.Bounds.Valid() {
		return ""
	}
	center := domain.Point{
		X: win.Bounds.X + win.Bounds.Width/2.0,
		Y: win.Bounds.Y + win.Bounds.Height/2.0,
	}
	for _, d := range displays {
		if d.LogicalBounds.Valid() && d.LogicalBounds.Contains(center) {
			return d.ID
		}
	}
	return ""
}

func (o *Observer) effectiveWindowLocked() domain.WindowIdentity {
	win := o.activeWindow
	if o.faults.SensitiveActive {
		win.SensitiveApp = true
	}
	if o.faults.SecureInputActive {
		win.IsSecureInput = true
	}
	if o.faults.ElevatedUIPI {
		win.Integrity = domain.IntegrityHigh
	}
	return win
}

func syntheticFrame(w, h int, shade uint8) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: shade,
				G: uint8((x + y) % 120),
				B: uint8(100 + (y % 60)),
				A: 255,
			})
		}
	}
	return img
}
