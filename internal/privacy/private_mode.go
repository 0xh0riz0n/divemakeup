package privacy

import (
	"errors"
	"image"
	"image/color"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	// DefaultFrameGuardMaxOutsideBrightRatio fails closed if >0.5% of pixels outside the locked
	// single-app window are non-black/bright (preventing accidental background leakage).
	DefaultFrameGuardMaxOutsideBrightRatio = 0.005
)

var (
	// ErrPrivateModeProcessMismatch indicates the live window no longer matches the locked (pid, start_time).
	ErrPrivateModeProcessMismatch = errors.New("privacy: private mode target process identity changed (fail-closed)")
	// ErrFrameGuardOutsideLeak fails closed without naming any occluding application or window title.
	ErrFrameGuardOutsideLeak = errors.New("privacy: frame guard detected unexpected pixels outside locked window (fail-closed)")
)

// PrivateModeLock binds single-app observation strictly to one OS process instance (PID + start timestamp).
type PrivateModeLock struct {
	PID                  int
	ProcessStartUnixNano int64
	WindowID             string
}

// VerifyInstance checks that candidate matches the exact locked process instance without leaking app titles.
func (l PrivateModeLock) VerifyInstance(candidate domain.WindowIdentity) error {
	if l.PID <= 0 || l.ProcessStartUnixNano <= 0 || candidate.PID != l.PID || candidate.ProcessStartUnixNano != l.ProcessStartUnixNano {
		return ErrPrivateModeProcessMismatch
	}
	if l.WindowID != "" && candidate.WindowID != l.WindowID {
		return ErrPrivateModeProcessMismatch
	}
	return nil
}

// CropAndMaskToSingleApp clones src into a normalized (0,0)-(dx,dy) canvas, paints every pixel outside
// targetRect pure opaque black (#000000), and returns BOTH the masked image and the mapped allowedRect
// in the returned image's coordinate space so VerifyFrameGuard aligns cleanly on non-zero bounds (Pi P2-5).
func CropAndMaskToSingleApp(src *image.RGBA, targetRect image.Rectangle) (*image.RGBA, image.Rectangle, error) {
	if src == nil || src.Bounds().Empty() {
		return nil, image.Rectangle{}, ErrFrameGuardOutsideLeak
	}
	b := src.Bounds()
	allowed := targetRect.Intersect(b)
	if allowed.Empty() {
		return nil, image.Rectangle{}, ErrFrameGuardOutsideLeak
	}

	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	// Initialize canvas to opaque black.
	for i := 0; i < len(dst.Pix); i += 4 {
		dst.Pix[i] = 0
		dst.Pix[i+1] = 0
		dst.Pix[i+2] = 0
		dst.Pix[i+3] = 255
	}
	for y := allowed.Min.Y; y < allowed.Max.Y; y++ {
		for x := allowed.Min.X; x < allowed.Max.X; x++ {
			c := src.RGBAAt(x, y)
			dst.SetRGBA(x-b.Min.X, y-b.Min.Y, color.RGBA{R: c.R, G: c.G, B: c.B, A: 255})
		}
	}
	mappedAllowed := allowed.Sub(b.Min)
	return dst, mappedAllowed, nil
}

// VerifyFrameGuard checks every pixel outside allowedRect in frame; if more than maxOutsideBrightRatio
// (pass <0 for default 0.005 = 0.5%, or 0 for strict zero-tolerance) of outside pixels have brightness > 8,
// returns ErrFrameGuardOutsideLeak (intentionally opaque — never names any occluding application).
func VerifyFrameGuard(frame *image.RGBA, allowedRect image.Rectangle, maxOutsideBrightRatio float64) error {
	if frame == nil || frame.Bounds().Empty() {
		return ErrFrameGuardOutsideLeak
	}
	if maxOutsideBrightRatio < 0 {
		maxOutsideBrightRatio = DefaultFrameGuardMaxOutsideBrightRatio
	}
	b := frame.Bounds()
	allowed := allowedRect.Intersect(b)
	if allowed.Empty() {
		return ErrFrameGuardOutsideLeak
	}

	var outsideTotal, outsideBright int
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if image.Pt(x, y).In(allowed) {
				continue
			}
			outsideTotal++
			off := frame.PixOffset(x, y)
			if frame.Pix[off] > 8 || frame.Pix[off+1] > 8 || frame.Pix[off+2] > 8 {
				outsideBright++
			}
		}
	}
	if outsideTotal == 0 {
		return nil
	}
	if float64(outsideBright)/float64(outsideTotal) > maxOutsideBrightRatio {
		return ErrFrameGuardOutsideLeak
	}
	return nil
}
