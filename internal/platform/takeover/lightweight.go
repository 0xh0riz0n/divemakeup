package takeover

import (
	"math"
	"sync"
)

const (
	// Windows virtual key codes for media/volume keys that should NOT falsely trigger physical takeover.
	vkVolumeMute     = 0xAD
	vkVolumeDown     = 0xAE
	vkVolumeUp       = 0xAF
	vkMediaNextTrack = 0xB0
	vkMediaPrevTrack = 0xB1
	vkMediaStop      = 0xB2
	vkMediaPlayPause = 0xB3
	vkLaunchMediaSel = 0xB5

	// DefaultGamepadDriftDeadzone filters slow analog stick drift (< 18% deflection).
	DefaultGamepadDriftDeadzone = 0.18
)

// ShouldIgnoreMediaOrGamepadKey reports whether a Windows virtual-key code is a hardware media/volume
// key that must not cause spurious physical takeover interruptions (benson / opensky fix).
func ShouldIgnoreMediaOrGamepadKey(vkCode uint32) bool {
	return (vkCode >= vkVolumeMute && vkCode <= vkMediaPlayPause) || vkCode == vkLaunchMediaSel
}

// IsGamepadDrift returns true when analog stick magnitude is below the deadzone ceiling (0.18),
// preventing idle controller drift from aborting active Computer Use turns.
func IsGamepadDrift(axisX, axisY float64) bool {
	if math.IsNaN(axisX) || math.IsNaN(axisY) || math.IsInf(axisX, 0) || math.IsInf(axisY, 0) {
		return true
	}
	mag := math.Hypot(axisX, axisY)
	return mag < DefaultGamepadDriftDeadzone
}

// LightweightSample captures one zero-hook OS observation (Windows GetLastInputInfo + active HWND:PID,
// or macOS HID idle counter + frontmost PID).
type LightweightSample struct {
	LastInputTick uint64
	ActiveHWND    uint64
	ActivePID     int
}

// LightweightTakeoverPoller detects human takeover without installing global low-level keyboard hooks
// by tracking monotonic LastInputTick advances outside active synthetic automation windows, or unexpected
// foreground window switches (hwnd:pid change).
type LightweightTakeoverPoller struct {
	mu               sync.Mutex
	initialized      bool
	lastSample       LightweightSample
	automationActive bool
}

// SetAutomationActive toggles whether Dive Makeup is currently injecting synthetic input.
func (p *LightweightTakeoverPoller) SetAutomationActive(active bool) {
	p.mu.Lock()
	p.automationActive = active
	p.mu.Unlock()
}

// Observe compares sample against the previous baseline and reports whether human takeover occurred.
func (p *LightweightTakeoverPoller) Observe(sample LightweightSample) (takeover bool, reason string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.initialized {
		p.initialized = true
		p.lastSample = sample
		return false, "baseline_initialized"
	}
	prev := p.lastSample
	p.lastSample = sample

	// Transition to empty foreground window (Lock Screen / UAC / Secure Desktop) fails safe as takeover (Pi P2-3).
	if prev.ActiveHWND != 0 && sample.ActiveHWND == 0 {
		return true, "secure_desktop_or_focus_lost"
	}
	// Unexpected foreground window / process switch always signals human takeover.
	if prev.ActiveHWND != 0 && sample.ActiveHWND != 0 &&
		(sample.ActiveHWND != prev.ActiveHWND || sample.ActivePID != prev.ActivePID) {
		return true, "foreground_window_switched"
	}
	// Monotonic HID/LastInputInfo tick advance while automation is NOT actively injecting input.
	if !p.automationActive && sample.LastInputTick > prev.LastInputTick {
		return true, "physical_input_tick_advanced"
	}
	return false, "idle"
}
