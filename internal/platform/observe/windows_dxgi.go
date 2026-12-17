//go:build windows

package observe

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"structs"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Verified COM vtable indices from Windows SDK headers (unknwn.h, dxgi.h, dxgi1_2.h, d3d11.h).
const (
	vtblIUnknownQueryInterface = 0
	vtblIUnknownRelease        = 2

	vtblDXGIFactory1EnumAdapters1 = 12
	vtblDXGIAdapterEnumOutputs    = 7
	vtblDXGIOutputGetDesc         = 7
	vtblDXGIOutput1DuplicateOut   = 22

	vtblDXGIDupAcquireNextFrame = 8
	vtblDXGIDupReleaseFrame     = 14

	vtblD3D11DevCreateTexture2D     = 5
	vtblD3D11DevGetImmediateContext = 40

	vtblD3D11CtxMap          = 14
	vtblD3D11CtxUnmap        = 15
	vtblD3D11CtxCopyResource = 47

	vtblD3D11Tex2DGetDesc = 10
)

const (
	hrOK                    = 0x00000000
	dxgiErrorNotFound       = 0x887A0002
	dxgiErrorDeviceRemoved  = 0x887A0005
	dxgiErrorDeviceReset    = 0x887A0007
	dxgiErrorAccessLost     = 0x887A0026
	dxgiErrorWaitTimeout    = 0x887A0027
	d3dDriverTypeUnknown    = 0
	d3d11SDKVersion         = 7
	d3d11UsageStaging       = 3
	d3d11CPUAccessRead      = 0x20000
	d3d11MapRead            = 1
	dxgiFormatB8G8R8A8Unorm = 87

	dxgiModeRotIdentity = 1
	dxgiModeRot90       = 2
	dxgiModeRot180      = 3
	dxgiModeRot270      = 4

	windowsMaxImageDim = 8192
)

var (
	errDXGIWaitTimeout = errors.New("dxgi: AcquireNextFrame timed out (no new desktop update)")
)

var (
	iidIDXGIFactory1 = windows.GUID{
		Data1: 0x770aae78,
		Data2: 0xf26f,
		Data3: 0x4dba,
		Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87},
	}
	iidIDXGIOutput1 = windows.GUID{
		Data1: 0x00cddea8,
		Data2: 0x939b,
		Data3: 0x4b83,
		Data4: [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc},
	}
	iidID3D11Texture2D = windows.GUID{
		Data1: 0x6f15aaf2,
		Data2: 0xd208,
		Data3: 0x4e89,
		Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c},
	}
)

var (
	modDXGI                = windows.NewLazySystemDLL("dxgi.dll")
	modD3D11               = windows.NewLazySystemDLL("d3d11.dll")
	procCreateDXGIFactory1 = modDXGI.NewProc("CreateDXGIFactory1")
	procD3D11CreateDevice  = modD3D11.NewProc("D3D11CreateDevice")
)

type dxgiOutputDesc struct {
	_                  structs.HostLayout
	DeviceName         [32]uint16
	DesktopCoordinates winRect
	AttachedToDesktop  int32
	Rotation           uint32
	Monitor            uintptr
}

type dxgiOutDuplPointerPosition struct {
	_        structs.HostLayout
	Position winPoint
	Visible  int32
}

type dxgiOutDuplFrameInfo struct {
	_                         structs.HostLayout
	LastPresentTime           int64
	LastMouseUpdateTime       int64
	AccumulatedFrames         uint32
	RectsCoalesced            int32
	ProtectedContentMaskedOut int32
	PointerPosition           dxgiOutDuplPointerPosition
	TotalMetadataBufferSize   uint32
	PointerShapeBufferSize    uint32
}

type dxgiSampleDesc struct {
	_       structs.HostLayout
	Count   uint32
	Quality uint32
}

type d3d11Texture2DDesc struct {
	_              structs.HostLayout
	Width          uint32
	Height         uint32
	MipLevels      uint32
	ArraySize      uint32
	Format         uint32
	SampleDesc     dxgiSampleDesc
	Usage          uint32
	BindFlags      uint32
	CPUAccessFlags uint32
	MiscFlags      uint32
}

type d3d11MappedSubresource struct {
	_          structs.HostLayout
	Data       uintptr
	RowPitch   uint32
	DepthPitch uint32
}

// Compile-time 64-bit Windows DXGI/D3D11 ABI size and offset assertions (windows/amd64 & windows/arm64).
var (
	_ [96 - unsafe.Sizeof(dxgiOutputDesc{})]byte
	_ [unsafe.Sizeof(dxgiOutputDesc{}) - 96]byte
	_ [84 - unsafe.Offsetof(dxgiOutputDesc{}.Rotation)]byte
	_ [unsafe.Offsetof(dxgiOutputDesc{}.Rotation) - 84]byte
	_ [88 - unsafe.Offsetof(dxgiOutputDesc{}.Monitor)]byte
	_ [unsafe.Offsetof(dxgiOutputDesc{}.Monitor) - 88]byte

	_ [48 - unsafe.Sizeof(dxgiOutDuplFrameInfo{})]byte
	_ [unsafe.Sizeof(dxgiOutDuplFrameInfo{}) - 48]byte
	_ [28 - unsafe.Offsetof(dxgiOutDuplFrameInfo{}.PointerPosition)]byte
	_ [unsafe.Offsetof(dxgiOutDuplFrameInfo{}.PointerPosition) - 28]byte
	_ [40 - unsafe.Offsetof(dxgiOutDuplFrameInfo{}.TotalMetadataBufferSize)]byte
	_ [unsafe.Offsetof(dxgiOutDuplFrameInfo{}.TotalMetadataBufferSize) - 40]byte

	_ [44 - unsafe.Sizeof(d3d11Texture2DDesc{})]byte
	_ [unsafe.Sizeof(d3d11Texture2DDesc{}) - 44]byte
	_ [28 - unsafe.Offsetof(d3d11Texture2DDesc{}.Usage)]byte
	_ [unsafe.Offsetof(d3d11Texture2DDesc{}.Usage) - 28]byte

	_ [16 - unsafe.Sizeof(d3d11MappedSubresource{})]byte
	_ [unsafe.Sizeof(d3d11MappedSubresource{}) - 16]byte
	_ [8 - unsafe.Offsetof(d3d11MappedSubresource{}.RowPitch)]byte
	_ [unsafe.Offsetof(d3d11MappedSubresource{}.RowPitch) - 8]byte
)

// comCall invokes a COM interface method via its vtable.
// The //go:uintptrescapes directive is MANDATORY so any Go pointers converted to uintptr directly
// in the argument list escape to the heap and cannot be invalidated by Go stack growth during the call.
//
//go:uintptrescapes
func comCall(obj uintptr, vtblIdx int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(vtblIdx)*unsafe.Sizeof(uintptr(0))))
	fullArgs := make([]uintptr, 0, len(args)+1)
	fullArgs = append(fullArgs, obj)
	fullArgs = append(fullArgs, args...)
	r1, _, _ := syscall.SyscallN(fn, fullArgs...)
	return r1
}

func comRelease(obj uintptr) {
	if obj != 0 {
		_ = comCall(obj, vtblIUnknownRelease)
	}
}

func isRecoverableDXGIReset(hr uint32) bool {
	return hr == dxgiErrorAccessLost || hr == dxgiErrorDeviceRemoved || hr == dxgiErrorDeviceReset
}

func dxgiRotationToDegrees(rot uint32) int {
	switch rot {
	case dxgiModeRot90:
		return 90
	case dxgiModeRot180:
		return 180
	case dxgiModeRot270:
		return 270
	default:
		return 0
	}
}

type dxgiOutputSession struct {
	deviceName  string
	rotationDeg int
	device      uintptr
	context     uintptr
	dupl        uintptr
	staging     uintptr
	stagingW    uint32
	stagingH    uint32
}

func (s *dxgiOutputSession) close() {
	comRelease(s.staging)
	comRelease(s.dupl)
	comRelease(s.context)
	comRelease(s.device)
	s.staging = 0
	s.dupl = 0
	s.context = 0
	s.device = 0
	s.stagingW = 0
	s.stagingH = 0
}

type dxgiCapturer struct {
	mu       sync.Mutex
	closed   bool
	sessions map[string]*dxgiOutputSession
}

func newDXGICapturer() *dxgiCapturer {
	return &dxgiCapturer{
		sessions: make(map[string]*dxgiOutputSession),
	}
}

// Close releases all cached DXGI Desktop Duplication sessions idempotently.
func (c *dxgiCapturer) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	for k, s := range c.sessions {
		s.close()
		delete(c.sessions, k)
	}
	return nil
}

// PruneUnused releases DXGI duplication sessions for displays that are no longer connected or authorized.
func (c *dxgiCapturer) PruneUnused(activeDeviceNames map[string]struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for name, s := range c.sessions {
		if _, keep := activeDeviceNames[strings.ToLower(name)]; !keep {
			s.close()
			delete(c.sessions, name)
		}
	}
}

func (c *dxgiCapturer) resetSessionLocked(deviceName string) {
	if s, ok := c.sessions[deviceName]; ok {
		s.close()
		delete(c.sessions, deviceName)
	}
}

func (c *dxgiCapturer) captureDisplay(ctx context.Context, deviceName string) (*image.RGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("dxgi: capturer closed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if err := procCreateDXGIFactory1.Find(); err != nil {
		return nil, fmt.Errorf("dxgi: CreateDXGIFactory1 unavailable: %w", err)
	}
	if err := procD3D11CreateDevice.Find(); err != nil {
		return nil, fmt.Errorf("dxgi: D3D11CreateDevice unavailable: %w", err)
	}

	key := strings.ToLower(deviceName)
	sess, ok := c.sessions[key]
	if !ok {
		var err error
		sess, err = openDXGIOutputSession(deviceName)
		if err != nil {
			return nil, err
		}
		c.sessions[key] = sess
	}

	timeoutMs := remainingDXGITimeoutMs(ctx, 50)
	img, hr, resetNeeded, err := sess.acquireFrame(timeoutMs)
	if resetNeeded || isRecoverableDXGIReset(hr) {
		c.resetSessionLocked(key)
		if err != nil && isRecoverableDXGIReset(hr) && ctx.Err() == nil {
			// Single bounded session rebuild on ACCESS_LOST / DEVICE_REMOVED / DEVICE_RESET.
			rebuilt, openErr := openDXGIOutputSession(deviceName)
			if openErr != nil {
				return nil, fmt.Errorf("dxgi: reset rebuild failed: %w", openErr)
			}
			c.sessions[key] = rebuilt
			retryTimeout := remainingDXGITimeoutMs(ctx, 50)
			img, hr2, reset2, err2 := rebuilt.acquireFrame(retryTimeout)
			if reset2 || isRecoverableDXGIReset(hr2) {
				c.resetSessionLocked(key)
			}
			return img, err2
		}
	}
	return img, err
}

func remainingDXGITimeoutMs(ctx context.Context, maxMs uint32) uint32 {
	if dl, ok := ctx.Deadline(); ok {
		rem := time.Until(dl)
		if rem <= 0 {
			return 1
		}
		ms := uint32(rem / time.Millisecond)
		if ms == 0 {
			return 1
		}
		if ms < maxMs {
			return ms
		}
	}
	return maxMs
}

func openDXGIOutputSession(targetDevice string) (*dxgiOutputSession, error) {
	var factory uintptr
	hr, _, _ := procCreateDXGIFactory1.Call(
		uintptr(unsafe.Pointer(&iidIDXGIFactory1)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if uint32(hr) != hrOK || factory == 0 {
		return nil, fmt.Errorf("dxgi: CreateDXGIFactory1 failed (hr=0x%08x)", uint32(hr))
	}
	defer comRelease(factory)

	targetLower := strings.ToLower(targetDevice)
	for adapterIdx := uintptr(0); adapterIdx < 64; adapterIdx++ {
		var adapter uintptr
		hr := uint32(comCall(factory, vtblDXGIFactory1EnumAdapters1, adapterIdx, uintptr(unsafe.Pointer(&adapter))))
		if hr == dxgiErrorNotFound {
			break
		}
		if hr != hrOK || adapter == 0 {
			return nil, fmt.Errorf("dxgi: EnumAdapters1(%d) failed (hr=0x%08x)", adapterIdx, hr)
		}

		for outIdx := uintptr(0); outIdx < 64; outIdx++ {
			var output uintptr
			ohr := uint32(comCall(adapter, vtblDXGIAdapterEnumOutputs, outIdx, uintptr(unsafe.Pointer(&output))))
			if ohr == dxgiErrorNotFound {
				break
			}
			if ohr != hrOK || output == 0 {
				comRelease(adapter)
				return nil, fmt.Errorf("dxgi: EnumOutputs(%d) failed (hr=0x%08x)", outIdx, ohr)
			}

			var desc dxgiOutputDesc
			if dhr := uint32(comCall(output, vtblDXGIOutputGetDesc, uintptr(unsafe.Pointer(&desc)))); dhr != hrOK {
				comRelease(output)
				continue
			}
			devName := windows.UTF16ToString(desc.DeviceName[:])
			if targetLower != "" && strings.ToLower(devName) != targetLower {
				comRelease(output)
				continue
			}

			var device, immCtx uintptr
			var featLevel uint32
			chr, _, _ := procD3D11CreateDevice.Call(
				adapter,
				d3dDriverTypeUnknown,
				0,
				0,
				0,
				0,
				d3d11SDKVersion,
				uintptr(unsafe.Pointer(&device)),
				uintptr(unsafe.Pointer(&featLevel)),
				uintptr(unsafe.Pointer(&immCtx)),
			)
			if uint32(chr) != hrOK || device == 0 || immCtx == 0 {
				comRelease(output)
				comRelease(adapter)
				return nil, fmt.Errorf("dxgi: D3D11CreateDevice failed (hr=0x%08x)", uint32(chr))
			}

			var output1 uintptr
			qhr := uint32(comCall(output, vtblIUnknownQueryInterface,
				uintptr(unsafe.Pointer(&iidIDXGIOutput1)),
				uintptr(unsafe.Pointer(&output1)),
			))
			comRelease(output)
			if qhr != hrOK || output1 == 0 {
				comRelease(immCtx)
				comRelease(device)
				comRelease(adapter)
				return nil, fmt.Errorf("dxgi: QueryInterface(IDXGIOutput1) failed (hr=0x%08x)", qhr)
			}

			var dupl uintptr
			duplHR := uint32(comCall(output1, vtblDXGIOutput1DuplicateOut, device, uintptr(unsafe.Pointer(&dupl))))
			comRelease(output1)
			comRelease(adapter)
			if duplHR != hrOK || dupl == 0 {
				comRelease(immCtx)
				comRelease(device)
				return nil, fmt.Errorf("dxgi: DuplicateOutput failed (hr=0x%08x)", duplHR)
			}

			return &dxgiOutputSession{
				deviceName:  devName,
				rotationDeg: dxgiRotationToDegrees(desc.Rotation),
				device:      device,
				context:     immCtx,
				dupl:        dupl,
			}, nil
		}
		comRelease(adapter)
	}
	return nil, fmt.Errorf("dxgi: display %q not found on any DXGI adapter", targetDevice)
}

func (s *dxgiOutputSession) acquireFrame(timeoutMs uint32) (img *image.RGBA, hrOut uint32, resetSession bool, errOut error) {
	if timeoutMs == 0 {
		timeoutMs = 150
	}
	var info dxgiOutDuplFrameInfo
	var desktopRes uintptr
	hr := uint32(comCall(s.dupl, vtblDXGIDupAcquireNextFrame,
		uintptr(timeoutMs),
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Pointer(&desktopRes)),
	))
	if hr == dxgiErrorWaitTimeout {
		return nil, hr, false, errDXGIWaitTimeout
	}
	if hr != hrOK || desktopRes == 0 {
		return nil, hr, isRecoverableDXGIReset(hr), fmt.Errorf("dxgi: AcquireNextFrame failed (hr=0x%08x)", hr)
	}

	// Strictly pair AcquireNextFrame with ReleaseFrame AND inspect ReleaseFrame HRESULT.
	defer func() {
		relHR := uint32(comCall(s.dupl, vtblDXGIDupReleaseFrame))
		if relHR != hrOK && isRecoverableDXGIReset(relHR) {
			resetSession = true
		}
	}()
	defer comRelease(desktopRes)

	var tex2D uintptr
	qhr := uint32(comCall(desktopRes, vtblIUnknownQueryInterface,
		uintptr(unsafe.Pointer(&iidID3D11Texture2D)),
		uintptr(unsafe.Pointer(&tex2D)),
	))
	if qhr != hrOK || tex2D == 0 {
		return nil, qhr, isRecoverableDXGIReset(qhr), fmt.Errorf("dxgi: QueryInterface(ID3D11Texture2D) failed (hr=0x%08x)", qhr)
	}
	defer comRelease(tex2D)

	var desc d3d11Texture2DDesc
	_ = comCall(tex2D, vtblD3D11Tex2DGetDesc, uintptr(unsafe.Pointer(&desc)))
	if desc.Width == 0 || desc.Height == 0 || desc.Width > windowsMaxImageDim || desc.Height > windowsMaxImageDim {
		return nil, hrOK, false, fmt.Errorf("dxgi: invalid texture dimensions %dx%d", desc.Width, desc.Height)
	}
	if desc.Format != dxgiFormatB8G8R8A8Unorm {
		return nil, hrOK, false, fmt.Errorf("dxgi: unsupported pixel format %d (fallback to GDI)", desc.Format)
	}

	if s.staging == 0 || s.stagingW != desc.Width || s.stagingH != desc.Height {
		comRelease(s.staging)
		s.staging = 0
		stageDesc := d3d11Texture2DDesc{
			Width:          desc.Width,
			Height:         desc.Height,
			MipLevels:      1,
			ArraySize:      1,
			Format:         desc.Format,
			SampleDesc:     dxgiSampleDesc{Count: 1, Quality: 0},
			Usage:          d3d11UsageStaging,
			BindFlags:      0,
			CPUAccessFlags: d3d11CPUAccessRead,
			MiscFlags:      0,
		}
		var stage uintptr
		chr := uint32(comCall(s.device, vtblD3D11DevCreateTexture2D,
			uintptr(unsafe.Pointer(&stageDesc)),
			0,
			uintptr(unsafe.Pointer(&stage)),
		))
		if chr != hrOK || stage == 0 {
			return nil, chr, isRecoverableDXGIReset(chr), fmt.Errorf("dxgi: CreateTexture2D(staging) failed (hr=0x%08x)", chr)
		}
		s.staging = stage
		s.stagingW = desc.Width
		s.stagingH = desc.Height
	}

	_ = comCall(s.context, vtblD3D11CtxCopyResource, s.staging, tex2D)

	var mapped d3d11MappedSubresource
	mhr := uint32(comCall(s.context, vtblD3D11CtxMap,
		s.staging,
		0,
		d3d11MapRead,
		0,
		uintptr(unsafe.Pointer(&mapped)),
	))
	if mhr != hrOK || mapped.Data == 0 {
		return nil, mhr, isRecoverableDXGIReset(mhr), fmt.Errorf("dxgi: Map(staging) failed (hr=0x%08x)", mhr)
	}
	defer comCall(s.context, vtblD3D11CtxUnmap, s.staging, 0)

	w := int(desc.Width)
	h := int(desc.Height)
	pitch := int(mapped.RowPitch)
	if pitch < w*4 {
		return nil, hrOK, false, fmt.Errorf("dxgi: invalid RowPitch %d for width %d", pitch, w)
	}

	rawRGBA := image.NewRGBA(image.Rect(0, 0, w, h))
	srcBytes := unsafe.Slice((*byte)(unsafe.Pointer(mapped.Data)), pitch*h)
	for y := 0; y < h; y++ {
		sRow := y * pitch
		dRow := rawRGBA.PixOffset(0, y)
		for x := 0; x < w; x++ {
			si := sRow + x*4
			di := dRow + x*4
			rawRGBA.Pix[di] = srcBytes[si+2]   // R
			rawRGBA.Pix[di+1] = srcBytes[si+1] // G
			rawRGBA.Pix[di+2] = srcBytes[si]   // B
			rawRGBA.Pix[di+3] = 255            // Opaque A
		}
	}

	// DXGI returns unrotated panel pixels; rotate into upright OS desktop orientation.
	oriented, err := NormalizeDesktopOrientation(rawRGBA, s.rotationDeg)
	if err != nil {
		return nil, hrOK, false, err
	}
	return oriented, hrOK, false, nil
}
