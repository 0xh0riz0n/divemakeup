package observe

import (
	"math"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestLinuxDesktopSessionDetectionAndAll8WlrootsTransforms(t *testing.T) {
	if got := DetectLinuxDesktopSession(map[string]string{"WAYLAND_DISPLAY": "wayland-1", "XDG_CURRENT_DESKTOP": "GNOME"}); got != LinuxSessionWaylandGNOME {
		t.Fatalf("expected wayland_gnome, got %s", got)
	}
	if got := DetectLinuxDesktopSession(map[string]string{"WAYLAND_DISPLAY": "wayland-0", "HYPRLAND_INSTANCE_SIGNATURE": "abc"}); got != LinuxSessionWaylandWlroots {
		t.Fatalf("expected wayland_wlroots, got %s", got)
	}
	if got := DetectLinuxDesktopSession(map[string]string{"DISPLAY": ":0"}); got != LinuxSessionX11 {
		t.Fatalf("expected x11, got %s", got)
	}
	if got := DetectLinuxDesktopSession(map[string]string{}); got != LinuxSessionHeadless {
		t.Fatalf("expected headless, got %s", got)
	}

	// Concrete Wayland wl_output.transform (CCW) corner verification for 90 deg and 270 deg (Pi P1-2).
	// On a 1080x1920 rotated output (buffer is 1920x1080):
	//  - 90° CCW: output top-left (0, 0) corresponds to buffer top-right (1920, 0); output bottom-left (0, 1920) -> buffer (0, 0).
	b90, err := TransformWlrootsOutputToBuffer(domain.Point{X: 0, Y: 0}, 1080, 1920, WlTransform90)
	if err != nil || b90.X != 1920 || b90.Y != 0 {
		t.Fatalf("90° CCW corner (0,0) expected buffer (1920,0), got %+v err=%v", b90, err)
	}
	//  - 270° CCW (90° CW): output top-left (0, 0) corresponds to buffer bottom-left (0, 1080).
	b270, err := TransformWlrootsOutputToBuffer(domain.Point{X: 0, Y: 0}, 1080, 1920, WlTransform270)
	if err != nil || b270.X != 0 || b270.Y != 1080 {
		t.Fatalf("270° CCW corner (0,0) expected buffer (0,1080), got %+v err=%v", b270, err)
	}

	// Exact mathematical round-trip across ALL 8 wlroots output transforms.
	pt := domain.Point{X: 317.5, Y: 642.25}
	w, h := 1920.0, 1080.0
	for tr := WlTransformNormal; tr <= WlTransformFlipped270; tr++ {
		bufPt, err := TransformWlrootsOutputToBuffer(pt, w, h, tr)
		if err != nil {
			t.Fatalf("transform %d forward failed: %v", tr, err)
		}
		back, err := TransformWlrootsBufferToOutput(bufPt, w, h, tr)
		if err != nil {
			t.Fatalf("transform %d inverse failed: %v", tr, err)
		}
		if math.Abs(back.X-pt.X) > 1e-9 || math.Abs(back.Y-pt.Y) > 1e-9 {
			t.Fatalf("transform %d round-trip mismatch: got %+v want %+v", tr, back, pt)
		}
	}

	// NaN dims fail closed.
	if _, err := TransformWlrootsOutputToBuffer(pt, math.NaN(), h, WlTransformNormal); err == nil {
		t.Fatalf("NaN width must fail closed")
	}

	// Clipboard non-plaintext protection (incl. MIME parameters and rich HTML/RTF).
	if !ShouldPreserveClipboardTargets([]string{"UTF8_STRING", "image/png"}) {
		t.Fatalf("image/png clipboard must be preserved")
	}
	if !ShouldPreserveClipboardTargets([]string{"text/uri-list;charset=utf-8"}) {
		t.Fatalf("parameterized text/uri-list clipboard must be preserved")
	}
	if !ShouldPreserveClipboardTargets([]string{"text/html;charset=utf-8"}) {
		t.Fatalf("rich text/html clipboard must be preserved")
	}
	if ShouldPreserveClipboardTargets([]string{"text/plain;charset=utf-8", "UTF8_STRING"}) {
		t.Fatalf("plain text clipboard need not trigger non-plaintext block")
	}
}
