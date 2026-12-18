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
	procGetParentPhase2        = modUser32Phase2.NewProc("GetParent")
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

		// Read root window title via already-bound read-only GetWindowTextW and propagate
		// ancestor sensitivity + secret-redacted ParentTitle to child controls (Codex P1-8).
		var rootTitleBuf [128]uint16
		_, _, _ = procGetWindowTextW.Call(targetRoot, uintptr(unsafe.Pointer(&rootTitleBuf[0])), uintptr(len(rootTitleBuf)))
		rawRootTitle := strings.TrimSpace(windows.UTF16ToString(rootTitleBuf[:]))
		rootSensitive := IsSensitiveAXContext("", rawRootTitle)
		parentTitle := ""
		if !rootSensitive {
			parentTitle = SanitizeAXLabel(rawRootTitle)
		}

		// Walk up nearest named intermediate ancestor via read-only GetParent (capped at 8 hops)
		// to populate container ParentTitle AND propagate intermediate sensitive containers (Pi Shard 2 P2-2).
		resolveNearestParent := func(child uintptr) (pTitle string, ancSensitive bool) {
			if rootSensitive {
				return "", true
			}
			cur := child
			for hop := 0; hop < 8; hop++ {
				p, _, _ := procGetParentPhase2.Call(cur)
				if p == 0 || p == cur {
					break
				}
				var pClsBuf [128]uint16
				pClsLen, _, _ := procGetClassNameWPhase2.Call(p, uintptr(unsafe.Pointer(&pClsBuf[0])), uintptr(len(pClsBuf)))
				pCls := ""
				if pClsLen > 0 {
					pCls = windows.UTF16ToString(pClsBuf[:pClsLen])
				}
				var pTitleBuf [128]uint16
				_, _, _ = procGetWindowTextW.Call(p, uintptr(unsafe.Pointer(&pTitleBuf[0])), uintptr(len(pTitleBuf)))
				rawP := strings.TrimSpace(windows.UTF16ToString(pTitleBuf[:]))
				if IsSensitiveAXContext(pCls, rawP) {
					return "", true
				}
				if pTitle == "" && rawP != "" {
					pTitle = SanitizeAXLabel(rawP)
				}
				if p == targetRoot {
					break
				}
				cur = p
			}
			if pTitle == "" {
				pTitle = parentTitle
			}
			return pTitle, false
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
			ancParent, ancSensitive := resolveNearestParent(child)
			sensitive := rootSensitive || ancSensitive || (isEdit && (style&winESPassword) != 0) || strings.Contains(lowerCls, "password")

			name := ""
			elemParent := ""
			// Never read text inside edit/password controls or sensitive parent containers/windows.
			if !sensitive && !isEdit {
				var titleBuf [128]uint16
				_, _, _ = procGetWindowTextW.Call(child, uintptr(unsafe.Pointer(&titleBuf[0])), uintptr(len(titleBuf)))
				rawName := strings.TrimSpace(windows.UTF16ToString(titleBuf[:]))
				if IsSensitiveAXContext(cls, rawName) {
					sensitive = true
				} else {
					name = SanitizeAXLabelWithLimit(rawName, MaxAXNameRunes)
					elemParent = ancParent
				}
			}
			en, _, _ := procIsWindowEnabledPhase2.Call(child)
			snap.Elements = append(snap.Elements, UIElement{
				ID:          fmt.Sprintf("win-%x", uint64(child)),
				Role:        cls,
				Name:        name,
				ParentTitle: elemParent,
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
