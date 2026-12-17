//go:build windows

package observe

import (
	"testing"
	"unsafe"
)

func TestWindowsDXGIAndWin32ABILayoutAndOffsets(t *testing.T) {
	if got := unsafe.Sizeof(winPoint{}); got != 8 {
		t.Fatalf("winPoint size = %d, want 8", got)
	}
	if got := unsafe.Offsetof(winPoint{}.Y); got != 4 {
		t.Fatalf("winPoint.Y offset = %d, want 4", got)
	}
	if got := unsafe.Sizeof(winRect{}); got != 16 {
		t.Fatalf("winRect size = %d, want 16", got)
	}
	if got := unsafe.Offsetof(winRect{}.Bottom); got != 12 {
		t.Fatalf("winRect.Bottom offset = %d, want 12", got)
	}
	if got := unsafe.Sizeof(monitorInfoExW{}); got != 104 {
		t.Fatalf("monitorInfoExW size = %d, want 104", got)
	}
	if got := unsafe.Offsetof(monitorInfoExW{}.Device); got != 40 {
		t.Fatalf("monitorInfoExW.Device offset = %d, want 40", got)
	}
	if got := unsafe.Sizeof(devModeW{}); got != 220 {
		t.Fatalf("devModeW size = %d, want 220", got)
	}
	if got := unsafe.Offsetof(devModeW{}.PositionX); got != 76 {
		t.Fatalf("devModeW.PositionX offset = %d, want 76", got)
	}
	if got := unsafe.Offsetof(devModeW{}.DisplayOrientation); got != 84 {
		t.Fatalf("devModeW.DisplayOrientation offset = %d, want 84", got)
	}
	if got := unsafe.Sizeof(bitmapInfoHeader{}); got != 40 {
		t.Fatalf("bitmapInfoHeader size = %d, want 40", got)
	}
	if unsafe.Sizeof(uintptr(0)) == 8 {
		if got := unsafe.Sizeof(dxgiOutputDesc{}); got != 96 {
			t.Fatalf("dxgiOutputDesc size = %d, want 96", got)
		}
		if got := unsafe.Offsetof(dxgiOutputDesc{}.Rotation); got != 84 {
			t.Fatalf("dxgiOutputDesc.Rotation offset = %d, want 84", got)
		}
		if got := unsafe.Offsetof(dxgiOutputDesc{}.Monitor); got != 88 {
			t.Fatalf("dxgiOutputDesc.Monitor offset = %d, want 88", got)
		}
		if got := unsafe.Sizeof(dxgiOutDuplFrameInfo{}); got != 48 {
			t.Fatalf("dxgiOutDuplFrameInfo size = %d, want 48", got)
		}
		if got := unsafe.Offsetof(dxgiOutDuplFrameInfo{}.PointerPosition); got != 28 {
			t.Fatalf("dxgiOutDuplFrameInfo.PointerPosition offset = %d, want 28", got)
		}
		if got := unsafe.Sizeof(d3d11Texture2DDesc{}); got != 44 {
			t.Fatalf("d3d11Texture2DDesc size = %d, want 44", got)
		}
		if got := unsafe.Offsetof(d3d11Texture2DDesc{}.Usage); got != 28 {
			t.Fatalf("d3d11Texture2DDesc.Usage offset = %d, want 28", got)
		}
		if got := unsafe.Sizeof(d3d11MappedSubresource{}); got != 16 {
			t.Fatalf("d3d11MappedSubresource size = %d, want 16", got)
		}
		if got := unsafe.Offsetof(d3d11MappedSubresource{}.RowPitch); got != 8 {
			t.Fatalf("d3d11MappedSubresource.RowPitch offset = %d, want 8", got)
		}
	}
}
