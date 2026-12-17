package observe

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/web-casa/divemakeup/internal/domain"
)

// LinuxSessionKind identifies the active Linux display server / Wayland compositor family.
type LinuxSessionKind string

const (
	LinuxSessionWaylandGNOME   LinuxSessionKind = "wayland_gnome"
	LinuxSessionWaylandKDE     LinuxSessionKind = "wayland_kde"
	LinuxSessionWaylandWlroots LinuxSessionKind = "wayland_wlroots"
	LinuxSessionWaylandGeneric LinuxSessionKind = "wayland_generic"
	LinuxSessionX11            LinuxSessionKind = "x11"
	LinuxSessionHeadless       LinuxSessionKind = "headless"
)

// WlrootsTransform enumerates all 8 wl_output_transform values defined by the Wayland protocol
// (where 90/180/270 denote counter-clockwise rotation of the output relative to the framebuffer).
type WlrootsTransform uint8

const (
	WlTransformNormal     WlrootsTransform = 0
	WlTransform90         WlrootsTransform = 1 // 90 deg CCW
	WlTransform180        WlrootsTransform = 2 // 180 deg
	WlTransform270        WlrootsTransform = 3 // 270 deg CCW (90 deg CW)
	WlTransformFlipped    WlrootsTransform = 4 // horizontal flip
	WlTransformFlipped90  WlrootsTransform = 5 // horizontal flip + 90 deg CCW
	WlTransformFlipped180 WlrootsTransform = 6 // horizontal flip + 180 deg
	WlTransformFlipped270 WlrootsTransform = 7 // horizontal flip + 270 deg CCW
)

var (
	// ErrInvalidWlrootsTransform rejects unrecognized Wayland output transform codes or non-finite inputs.
	ErrInvalidWlrootsTransform = errors.New("observe: invalid wlroots output transform or non-finite bounds")
)

// DetectLinuxDesktopSession classifies the active Linux session purely from environment variables
// without spawning subprocesses (strictly Gate 2b/2c/NoExec compliant).
func DetectLinuxDesktopSession(env map[string]string) LinuxSessionKind {
	get := func(k string) string {
		if env != nil {
			return strings.TrimSpace(env[k])
		}
		return strings.TrimSpace(os.Getenv(k))
	}
	waylandDisp := get("WAYLAND_DISPLAY")
	sessType := strings.ToLower(get("XDG_SESSION_TYPE"))
	desktop := strings.ToLower(get("XDG_CURRENT_DESKTOP"))
	hypr := get("HYPRLAND_INSTANCE_SIGNATURE")
	sway := get("SWAYSOCK")
	niri := get("NIRI_SOCKET")

	if waylandDisp != "" || sessType == "wayland" {
		switch {
		case hypr != "" || sway != "" || niri != "" ||
			strings.Contains(desktop, "hyprland") || strings.Contains(desktop, "sway") || strings.Contains(desktop, "niri") || strings.Contains(desktop, "river"):
			return LinuxSessionWaylandWlroots
		case strings.Contains(desktop, "gnome"):
			return LinuxSessionWaylandGNOME
		case strings.Contains(desktop, "kde") || strings.Contains(desktop, "plasma"):
			return LinuxSessionWaylandKDE
		default:
			return LinuxSessionWaylandGeneric
		}
	}
	if get("DISPLAY") != "" || sessType == "x11" {
		return LinuxSessionX11
	}
	return LinuxSessionHeadless
}

func validWlDims(w, h float64) bool {
	return !math.IsNaN(w) && !math.IsInf(w, 0) && !math.IsNaN(h) && !math.IsInf(h, 0) && w > 0 && h > 0
}

// TransformWlrootsOutputToBuffer maps a logical compositor output point (x in [0, logicalW], y in [0, logicalH])
// into unrotated framebuffer coordinates per the Wayland wl_output.transform (CCW) specification (Pi P1-2).
func TransformWlrootsOutputToBuffer(pt domain.Point, logicalW, logicalH float64, t WlrootsTransform) (domain.Point, error) {
	if !pt.Valid() || !validWlDims(logicalW, logicalH) {
		return domain.Point{}, ErrInvalidWlrootsTransform
	}
	switch t {
	case WlTransformNormal:
		return pt, nil
	case WlTransform90:
		// Output rotated 90 deg CCW: logical (0,0) -> buffer (logicalH, 0)? Wait:
		// Buffer (bx, by) rotated 90 deg CCW -> output (ox, oy) = (by, bufW - bx), where bufW = logicalH, bufH = logicalW.
		// Inverting: bx = logicalH - oy, by = ox.
		return domain.Point{X: logicalH - pt.Y, Y: pt.X}, nil
	case WlTransform180:
		return domain.Point{X: logicalW - pt.X, Y: logicalH - pt.Y}, nil
	case WlTransform270:
		// Output rotated 270 deg CCW (90 deg CW): buffer (bx, by) -> output (bufH - by, bx), where bufW = logicalH, bufH = logicalW.
		// Inverting: bx = oy, by = logicalW - ox.
		return domain.Point{X: pt.Y, Y: logicalW - pt.X}, nil
	case WlTransformFlipped:
		return domain.Point{X: logicalW - pt.X, Y: pt.Y}, nil
	case WlTransformFlipped90:
		return domain.Point{X: logicalH - pt.Y, Y: logicalW - pt.X}, nil
	case WlTransformFlipped180:
		return domain.Point{X: pt.X, Y: logicalH - pt.Y}, nil
	case WlTransformFlipped270:
		return domain.Point{X: pt.Y, Y: pt.X}, nil
	default:
		return domain.Point{}, fmt.Errorf("%w: %d", ErrInvalidWlrootsTransform, t)
	}
}

// TransformWlrootsBufferToOutput maps unrotated framebuffer coordinates into rotated logical output
// coordinates (exact mathematical inverse of TransformWlrootsOutputToBuffer per Wayland CCW spec).
func TransformWlrootsBufferToOutput(bufPt domain.Point, logicalW, logicalH float64, t WlrootsTransform) (domain.Point, error) {
	if !bufPt.Valid() || !validWlDims(logicalW, logicalH) {
		return domain.Point{}, ErrInvalidWlrootsTransform
	}
	switch t {
	case WlTransformNormal:
		return bufPt, nil
	case WlTransform90:
		return domain.Point{X: bufPt.Y, Y: logicalH - bufPt.X}, nil
	case WlTransform180:
		return domain.Point{X: logicalW - bufPt.X, Y: logicalH - bufPt.Y}, nil
	case WlTransform270:
		return domain.Point{X: logicalW - bufPt.Y, Y: bufPt.X}, nil
	case WlTransformFlipped:
		return domain.Point{X: logicalW - bufPt.X, Y: bufPt.Y}, nil
	case WlTransformFlipped90:
		return domain.Point{X: logicalW - bufPt.Y, Y: logicalH - bufPt.X}, nil
	case WlTransformFlipped180:
		return domain.Point{X: bufPt.X, Y: logicalH - bufPt.Y}, nil
	case WlTransformFlipped270:
		return domain.Point{X: bufPt.Y, Y: bufPt.X}, nil
	default:
		return domain.Point{}, fmt.Errorf("%w: %d", ErrInvalidWlrootsTransform, t)
	}
}

// ShouldPreserveClipboardTargets returns true when the active X11/Wayland clipboard holds
// non-plaintext data (images, copied files, rich HTML/RTF, PDFs, binary blobs) that text injection MUST NOT overwrite.
func ShouldPreserveClipboardTargets(mimeTargets []string) bool {
	for _, raw := range mimeTargets {
		// Strip optional MIME parameters like ";charset=utf-8" (Pi P2-8).
		base := strings.ToLower(strings.TrimSpace(strings.Split(raw, ";")[0]))
		if strings.HasPrefix(base, "image/") ||
			base == "text/uri-list" ||
			base == "text/html" ||
			base == "text/rtf" ||
			base == "application/rtf" ||
			base == "x-special/gnome-copied-files" ||
			base == "application/octet-stream" ||
			base == "application/pdf" {
			return true
		}
	}
	return false
}
