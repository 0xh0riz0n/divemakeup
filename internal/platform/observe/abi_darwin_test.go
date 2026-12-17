//go:build darwin

package observe

import (
	"testing"
	"unsafe"
)

func TestDarwinCoreGraphicsABILayoutAndOffsets(t *testing.T) {
	if got := unsafe.Sizeof(cgPoint{}); got != 16 {
		t.Fatalf("cgPoint size = %d, want 16", got)
	}
	if got := unsafe.Offsetof(cgPoint{}.Y); got != 8 {
		t.Fatalf("cgPoint.Y offset = %d, want 8", got)
	}
	if got := unsafe.Sizeof(cgSize{}); got != 16 {
		t.Fatalf("cgSize size = %d, want 16", got)
	}
	if got := unsafe.Offsetof(cgSize{}.Height); got != 8 {
		t.Fatalf("cgSize.Height offset = %d, want 8", got)
	}
	if got := unsafe.Sizeof(cgRect{}); got != 32 {
		t.Fatalf("cgRect size = %d, want 32", got)
	}
	if got := unsafe.Offsetof(cgRect{}.Size); got != 16 {
		t.Fatalf("cgRect.Size offset = %d, want 16", got)
	}
}
