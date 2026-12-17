package mygoadapter

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"

	"github.com/egoist/mygo/plugins/permissionflow"
)

// M1Permission restricts runtime permission queries and OS prompts strictly to ADR-0002's
// minimal M1 read-only surface: Screen Recording + optional Microphone.
// Accessibility, Input Monitoring, and Apple Events are intentionally unrepresentable here
// and deferred until M1.5 with explicit re-consent.
type M1Permission string

const (
	PermissionScreenRecording M1Permission = "screen_recording"
	PermissionMicrophone      M1Permission = "microphone"
)

// ErrPermissionDisallowedInM1 reports an attempt to query or request a permission outside M1 scope.
var ErrPermissionDisallowedInM1 = errors.New("mygoadapter: permission is outside M1 minimal read-only allowlist")

// PermissionStatus normalizes cross-platform OS permission states for M1 UI & Issue/Action cards.
type PermissionStatus string

const (
	PermissionUnknown       PermissionStatus = "unknown"
	PermissionNotDetermined PermissionStatus = "not_determined"
	PermissionDenied        PermissionStatus = "denied"
	PermissionGranted       PermissionStatus = "granted"
	PermissionNotRequired   PermissionStatus = "not_required" // Ungated by OS (e.g. Windows Screen Recording).
)

// M1PermissionReport summarizes the two M1-allowed permission states together.
type M1PermissionReport struct {
	ScreenRecording PermissionStatus
	Microphone      PermissionStatus
}

// micInitOnce serializes the first Microphone permission check to work around pinned MyGo
// v1.0.0-beta.13's unsynchronized avMediaTypeAudio/avMediaTypeVideo globals in
// plugins/permissionflow/permissionflow_darwin.go:161-168.
var micInitOnce sync.Once

func primeMicrophoneInit() {
	micInitOnce.Do(func() {
		_, _ = permissionflow.Check(permissionflow.Microphone)
	})
}

func toFlowPermission(p M1Permission) (permissionflow.Permission, error) {
	switch p {
	case PermissionScreenRecording:
		return permissionflow.ScreenRecording, nil
	case PermissionMicrophone:
		return permissionflow.Microphone, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrPermissionDisallowedInM1, p)
	}
}

func mapFlowStatus(st permissionflow.Status) PermissionStatus {
	switch st {
	case permissionflow.NotDetermined:
		return PermissionNotDetermined
	case permissionflow.Denied:
		return PermissionDenied
	case permissionflow.Granted:
		return PermissionGranted
	default:
		return PermissionUnknown
	}
}

// isKnownUngated reports whether (goos, p) is a genuinely OS-ungated desktop permission
// rather than an unexpected macOS native symbol / AVFoundation load failure.
func isKnownUngated(goos string, p M1Permission) bool {
	if goos == "linux" {
		return true
	}
	if goos == "windows" && p == PermissionScreenRecording {
		return true
	}
	return false
}

// ScreenRecordingRelaunchRequired reports whether a macOS app likely needs to relaunch
// (--after-tcc-restart) after the user returned from System Settings while Screen Recording
// had not yet taken effect in the current process. Returns false on non-macOS hosts or when
// permission is already granted or was never sent to Settings.
func ScreenRecordingRelaunchRequired(goos string, status PermissionStatus, userGuidedToSettings bool) bool {
	return goos == "darwin" && userGuidedToSettings && status != PermissionGranted
}

// CheckM1Permission inspects a single M1-allowed permission without showing an OS prompt.
func CheckM1Permission(p M1Permission) (PermissionStatus, error) {
	fp, err := toFlowPermission(p)
	if err != nil {
		return PermissionUnknown, err
	}
	if p == PermissionMicrophone {
		primeMicrophoneInit()
	}
	st, err := permissionflow.Check(fp)
	if err != nil {
		if errors.Is(err, errors.ErrUnsupported) && isKnownUngated(runtime.GOOS, p) {
			return PermissionNotRequired, nil
		}
		return PermissionUnknown, err
	}
	return mapFlowStatus(st), nil
}

// CheckAllM1Permissions checks Screen Recording and optional Microphone together.
func CheckAllM1Permissions() (M1PermissionReport, error) {
	sr, err := CheckM1Permission(PermissionScreenRecording)
	if err != nil {
		return M1PermissionReport{}, err
	}
	mic, err := CheckM1Permission(PermissionMicrophone)
	if err != nil {
		return M1PermissionReport{}, err
	}
	return M1PermissionReport{
		ScreenRecording: sr,
		Microphone:      mic,
	}, nil
}

// RequestM1Permission triggers the OS prompt for an M1-allowed permission (never call from UI main thread).
func RequestM1Permission(ctx context.Context, p M1Permission) (PermissionStatus, error) {
	fp, err := toFlowPermission(p)
	if err != nil {
		return PermissionUnknown, err
	}
	if p == PermissionMicrophone {
		primeMicrophoneInit()
	}
	st, err := permissionflow.Request(ctx, fp)
	if err != nil {
		if errors.Is(err, errors.ErrUnsupported) && isKnownUngated(runtime.GOOS, p) {
			return PermissionNotRequired, nil
		}
		return PermissionUnknown, err
	}
	return mapFlowStatus(st), nil
}

// OpenM1PermissionSettings opens the OS Privacy & Security page for an M1-allowed permission.
func OpenM1PermissionSettings(p M1Permission) error {
	fp, err := toFlowPermission(p)
	if err != nil {
		return err
	}
	return permissionflow.OpenSettings(fp)
}
