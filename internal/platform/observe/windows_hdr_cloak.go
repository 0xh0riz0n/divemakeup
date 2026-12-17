//go:build windows

package observe

import (
	"structs"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modDwmapiPhase2                 = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmGetWindowAttributePhase2 = modDwmapiPhase2.NewProc("DwmGetWindowAttribute")

	modUser32Phase2                  = windows.NewLazySystemDLL("user32.dll")
	procGetWindowDisplayAffPhase2    = modUser32Phase2.NewProc("GetWindowDisplayAffinity")
	procGetCursorPosPhase2           = modUser32Phase2.NewProc("GetCursorPos")
	procGetDisplayConfigBufSzPhase2  = modUser32Phase2.NewProc("GetDisplayConfigBufferSizes")
	procQueryDisplayConfigPhase2     = modUser32Phase2.NewProc("QueryDisplayConfig")
	procDisplayConfigGetDevInfPhase2 = modUser32Phase2.NewProc("DisplayConfigGetDeviceInfo")
)

const (
	dwmwaCloaked                   = 14
	wdaExcludeFromCaptureValue     = 0x11
	qdcOnlyActivePaths             = 0x00000002
	displayConfigDeviceInfoSDRNits = 11 // wingdi.h: DISPLAYCONFIG_DEVICE_INFO_GET_SDR_WHITE_LEVEL = 11
	displayConfigModeInfoTypeSrc   = 1  // DISPLAYCONFIG_MODE_INFO_TYPE_SOURCE
)

// IsWindowCloaked reports whether a Win32 HWND is DWM-cloaked (e.g. UWP ghost or other virtual desktop; icode-dive fix).
func IsWindowCloaked(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	var cloaked uint32
	hr, _, _ := procDwmGetWindowAttributePhase2.Call(
		hwnd,
		uintptr(dwmwaCloaked),
		uintptr(unsafe.Pointer(&cloaked)),
		uintptr(unsafe.Sizeof(cloaked)),
	)
	return hr == 0 && cloaked != 0
}

// VerifyWindowExcludeFromCapture checks GetWindowDisplayAffinity(hwnd) == WDA_EXCLUDEFROMCAPTURE (0x11)
// so Windows 10 transparent windows can detect silent exclusion failure and fall back cleanly (opensky fix).
func VerifyWindowExcludeFromCapture(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	var aff uint32
	r1, _, _ := procGetWindowDisplayAffPhase2.Call(hwnd, uintptr(unsafe.Pointer(&aff)))
	return r1 != 0 && aff == wdaExcludeFromCaptureValue
}

// ReadCursorPos returns the live physical desktop cursor position in screen pixels (read-only).
func ReadCursorPos() (x, y int, ok bool) {
	var pt struct{ X, Y int32 }
	r1, _, _ := procGetCursorPosPhase2.Call(uintptr(unsafe.Pointer(&pt)))
	if r1 == 0 {
		return 0, 0, false
	}
	return int(pt.X), int(pt.Y), true
}

type displayConfigLUID struct {
	_        structs.HostLayout
	LowPart  uint32
	HighPart int32
}

type displayConfigDeviceInfoHeader struct {
	_         structs.HostLayout
	Type      uint32
	Size      uint32
	AdapterID displayConfigLUID
	ID        uint32
}

type displayConfigSDRWhiteLevel struct {
	_             structs.HostLayout
	Header        displayConfigDeviceInfoHeader
	SDRWhiteLevel uint32 // Nits * 1000 / 80 (e.g. 1000 => 80 nits, 3000 => 240 nits)
}

type displayConfigPathInfo struct {
	_          structs.HostLayout
	SourceInfo [20]byte
	TargetInfo [48]byte
	Flags      uint32
}

type displayConfigModeInfo struct {
	_    structs.HostLayout
	Data [64]byte
}

var (
	_ [20 - unsafe.Sizeof(displayConfigDeviceInfoHeader{})]byte
	_ [unsafe.Sizeof(displayConfigDeviceInfoHeader{}) - 20]byte
	_ [24 - unsafe.Sizeof(displayConfigSDRWhiteLevel{})]byte
	_ [unsafe.Sizeof(displayConfigSDRWhiteLevel{}) - 24]byte
	_ [72 - unsafe.Sizeof(displayConfigPathInfo{})]byte
	_ [unsafe.Sizeof(displayConfigPathInfo{}) - 72]byte
	_ [64 - unsafe.Sizeof(displayConfigModeInfo{})]byte
	_ [unsafe.Sizeof(displayConfigModeInfo{}) - 64]byte
)

// QueryPrimarySDRWhiteNits queries Windows DisplayConfig for the active primary display's
// SDR white level in nits (defaulting safely to 80 nits on SDR or unsupported hosts).
func QueryPrimarySDRWhiteNits() float64 {
	var numPaths, numModes uint32
	r1, _, _ := procGetDisplayConfigBufSzPhase2.Call(
		uintptr(qdcOnlyActivePaths),
		uintptr(unsafe.Pointer(&numPaths)),
		uintptr(unsafe.Pointer(&numModes)),
	)
	if r1 != 0 || numPaths == 0 || numModes == 0 {
		return 80.0
	}
	paths := make([]displayConfigPathInfo, numPaths)
	modes := make([]displayConfigModeInfo, numModes)
	r2, _, _ := procQueryDisplayConfigPhase2.Call(
		uintptr(qdcOnlyActivePaths),
		uintptr(unsafe.Pointer(&numPaths)),
		uintptr(unsafe.Pointer(&paths[0])),
		uintptr(unsafe.Pointer(&numModes)),
		uintptr(unsafe.Pointer(&modes[0])),
		0,
	)
	if r2 != 0 || numPaths == 0 {
		return 80.0
	}
	// Locate the active path corresponding to the primary display (Windows primary source mode is at (0,0)).
	primaryIdx := 0
	for i := 0; i < int(numPaths); i++ {
		srcModeIdx := *(*uint32)(unsafe.Pointer(&paths[i].SourceInfo[12]))
		if int(srcModeIdx) >= len(modes) {
			continue
		}
		modeInfoType := *(*uint32)(unsafe.Pointer(&modes[srcModeIdx].Data[0]))
		if modeInfoType != displayConfigModeInfoTypeSrc {
			continue
		}
		// DISPLAYCONFIG_MODE_INFO: infoType(0..3), id(4..7), adapterId(8..15),
		// sourceMode: width(16..19), height(20..23), pixelFormat(24..27), position.x(28..31), position.y(32..35).
		posX := *(*int32)(unsafe.Pointer(&modes[srcModeIdx].Data[28]))
		posY := *(*int32)(unsafe.Pointer(&modes[srcModeIdx].Data[32]))
		if posX == 0 && posY == 0 {
			primaryIdx = i
			break
		}
	}

	// Extract target adapter LUID (bytes 0..7) and target ID (bytes 8..11) from selected path's TargetInfo.
	var req displayConfigSDRWhiteLevel
	req.Header.Type = displayConfigDeviceInfoSDRNits
	req.Header.Size = uint32(unsafe.Sizeof(req))
	req.Header.AdapterID.LowPart = *(*uint32)(unsafe.Pointer(&paths[primaryIdx].TargetInfo[0]))
	req.Header.AdapterID.HighPart = *(*int32)(unsafe.Pointer(&paths[primaryIdx].TargetInfo[4]))
	req.Header.ID = *(*uint32)(unsafe.Pointer(&paths[primaryIdx].TargetInfo[8]))

	r3, _, _ := procDisplayConfigGetDevInfPhase2.Call(uintptr(unsafe.Pointer(&req)))
	if r3 != 0 || req.SDRWhiteLevel == 0 {
		return 80.0
	}
	nits := (float64(req.SDRWhiteLevel) * 80.0) / 1000.0
	if nits < 80.0 || nits > 1000.0 {
		return 80.0
	}
	return nits
}
