//go:build windows

package executor

import (
	"testing"
	"unsafe"
)

func TestWindowsSendInputABILayout(t *testing.T) {
	if got := unsafe.Sizeof(winInput{}); got != 40 {
		t.Fatalf("winInput size mismatch: got %d want 40", got)
	}
	if got := unsafe.Offsetof(winInput{}.Union); got != 8 {
		t.Fatalf("winInput.Union offset mismatch: got %d want 8", got)
	}
	if got := unsafe.Sizeof(winMouseInput{}); got != 32 {
		t.Fatalf("winMouseInput size mismatch: got %d want 32", got)
	}
	if got := unsafe.Sizeof(winKeybdInput{}); got != 32 {
		t.Fatalf("winKeybdInput size mismatch: got %d want 32", got)
	}
}
