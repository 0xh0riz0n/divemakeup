//go:build windows

package observe

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	winGWLStyle         = ^uintptr(15) // -16 (GWL_STYLE)
	winESPassword       = 0x0020
	winMaxChildElements = 96
)

var (
	procEnumChildWindowsPhase2 = modUser32Phase2.NewProc("EnumChildWindows")
	procGetClassNameWPhase2    = modUser32Phase2.NewProc("GetClassNameW")
	procGetWindowLongWPhase2   = modUser32Phase2.NewProc("GetWindowLongW")
	procIsWindowEnabledPhase2  = modUser32Phase2.NewProc("IsWindowEnabled")

	enumChildMu   sync.RWMutex
	enumChildID   atomic.Uintptr
	enumChildFns  = make(map[uintptr]func(hwnd uintptr) bool)
	enumChildProc = syscall.NewCallback(enumChildThunk)
)

func enumChildThunk(hwnd, lParam uintptr) uintptr {
	enumChildMu.RLock()
	fn := enumChildFns[lParam]
	enumChildMu.RUnlock()
	if fn != nil && !fn(hwnd) {
		return 0
	}
	return 1
}

func runEnumChildWindows(parent uintptr, fn func(hwnd uintptr) bool) {
	id := enumChildID.Add(1)
	if id == 0 {
		id = enumChildID.Add(1)
	}
	enumChildMu.Lock()
	enumChildFns[id] = fn
	enumChildMu.Unlock()
	defer func() {
		enumChildMu.Lock()
		delete(enumChildFns, id)
		enumChildMu.Unlock()
	}()
	_, _, _ = procEnumChildWindowsPhase2.Call(parent, enumChildProc, id)
}

// IsAccessibilityTrusted returns true on Windows where read-only Win32/UIA observation requires no TCC grant.
func IsAccessibilityTrusted() bool {
	return true
}

// SnapshotUIElements enumerates visible non-cloaked child UI controls for pid using strictly read-only
// Win32 queries inside a bounded worker (ADR-0005). Password edit controls (ES_PASSWORD) are marked
// Sensitive=true and their text content is NEVER read.
func SnapshotUIElements(ctx context.Context, runner *BoundedAXRunner, pid int) (AXSnapshot, error) {
	if pid <= 0 {
		return AXSnapshot{PID: pid, CapturedAt: time.Now()}, nil
	}
	if runner == nil {
		runner = NewBoundedAXRunner(2, 400*time.Millisecond)
	}
	return runner.Run(ctx, func() (AXSnapshot, error) {
		snap := AXSnapshot{
			PID:        pid,
			CapturedAt: time.Now(),
			Elements:   make([]UIElement, 0, 32),
		}
		var targetRoot uintptr
		fg, _, _ := procGetForegroundWindow.Call()
		if fg != 0 && windowPID(fg) == pid && !IsWindowCloaked(fg) {
			targetRoot = fg
		} else {
			runEnumWindows(func(hwnd uintptr) bool {
				vis, _, _ := procIsWindowVisible.Call(hwnd)
				if vis == 0 || IsWindowCloaked(hwnd) {
					return true
				}
				if windowPID(hwnd) == pid {
					targetRoot = hwnd
					return false
				}
				return true
			})
		}
		if targetRoot == 0 {
			return snap, nil
		}

		runEnumChildWindows(targetRoot, func(child uintptr) bool {
			if len(snap.Elements) >= winMaxChildElements {
				snap.Truncated = true
				return false
			}
			vis, _, _ := procIsWindowVisible.Call(child)
			if vis == 0 || IsWindowCloaked(child) {
				return true
			}
			var rc winRect
			if ok, _, _ := procGetWindowRect.Call(child, uintptr(unsafe.Pointer(&rc))); ok == 0 {
				return true
			}
			if rc.Right <= rc.Left || rc.Bottom <= rc.Top {
				return true
			}
			var clsBuf [128]uint16
			clsLen, _, _ := procGetClassNameWPhase2.Call(child, uintptr(unsafe.Pointer(&clsBuf[0])), uintptr(len(clsBuf)))
			cls := ""
			if clsLen > 0 {
				cls = windows.UTF16ToString(clsBuf[:clsLen])
			}
			style, _, _ := procGetWindowLongWPhase2.Call(child, winGWLStyle)
			lowerCls := strings.ToLower(cls)
			isEdit := strings.Contains(lowerCls, "edit") || strings.Contains(lowerCls, "richedit")
			sensitive := (isEdit && (style&winESPassword) != 0) || strings.Contains(lowerCls, "password")

			name := ""
			// Never read text inside edit/password controls to prevent secret leakage.
			if !sensitive && !isEdit {
				var titleBuf [128]uint16
				_, _, _ = procGetWindowTextW.Call(child, uintptr(unsafe.Pointer(&titleBuf[0])), uintptr(len(titleBuf)))
				name = strings.TrimSpace(windows.UTF16ToString(titleBuf[:]))
			}
			en, _, _ := procIsWindowEnabledPhase2.Call(child)
			snap.Elements = append(snap.Elements, UIElement{
				ID:   fmt.Sprintf("win-%x", uint64(child)),
				Role: cls,
				Name: name,
				Bounds: domain.Rect{
					X:      float64(rc.Left),
					Y:      float64(rc.Top),
					Width:  float64(rc.Right - rc.Left),
					Height: float64(rc.Bottom - rc.Top),
				},
				Enabled:   en != 0 && !sensitive,
				Sensitive: sensitive,
			})
			return true
		})
		return snap, nil
	})
}
