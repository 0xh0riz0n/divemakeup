package observe

import (
	"fmt"
	"image"
)

// NormalizeDesktopOrientation rotates a raw unrotated display surface (such as a DXGI
// Desktop Duplication texture) into upright OS desktop orientation matching 0/90/180/270 degrees
// clockwise rotation (identical to domain.DisplayTransform's panelToDisplay convention).
func NormalizeDesktopOrientation(src *image.RGBA, rotationDegrees int) (*image.RGBA, error) {
	if src == nil {
		return nil, fmt.Errorf("observe: nil image for orientation normalization")
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("observe: invalid image bounds %v", b)
	}

	switch rotationDegrees {
	case 0:
		if b.Min.X == 0 && b.Min.Y == 0 {
			return src, nil
		}
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			sOff := src.PixOffset(b.Min.X, b.Min.Y+y)
			dOff := dst.PixOffset(0, y)
			copy(dst.Pix[dOff:dOff+w*4], src.Pix[sOff:sOff+w*4])
		}
		return dst, nil

	case 90:
		// 90° CW: (px, py) -> (h-1-py, px), output dimensions h x w.
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for py := 0; py < h; py++ {
			sRow := src.PixOffset(b.Min.X, b.Min.Y+py)
			dx := h - 1 - py
			for px := 0; px < w; px++ {
				si := sRow + px*4
				di := dst.PixOffset(dx, px)
				dst.Pix[di] = src.Pix[si]
				dst.Pix[di+1] = src.Pix[si+1]
				dst.Pix[di+2] = src.Pix[si+2]
				dst.Pix[di+3] = src.Pix[si+3]
			}
		}
		return dst, nil

	case 180:
		// 180°: (px, py) -> (w-1-px, h-1-py), output dimensions w x h.
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		for py := 0; py < h; py++ {
			sRow := src.PixOffset(b.Min.X, b.Min.Y+py)
			dRow := dst.PixOffset(0, h-1-py)
			for px := 0; px < w; px++ {
				si := sRow + px*4
				di := dRow + (w-1-px)*4
				dst.Pix[di] = src.Pix[si]
				dst.Pix[di+1] = src.Pix[si+1]
				dst.Pix[di+2] = src.Pix[si+2]
				dst.Pix[di+3] = src.Pix[si+3]
			}
		}
		return dst, nil

	case 270:
		// 270° CW (90° CCW): (px, py) -> (py, w-1-px), output dimensions h x w.
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for py := 0; py < h; py++ {
			sRow := src.PixOffset(b.Min.X, b.Min.Y+py)
			for px := 0; px < w; px++ {
				si := sRow + px*4
				di := dst.PixOffset(py, w-1-px)
				dst.Pix[di] = src.Pix[si]
				dst.Pix[di+1] = src.Pix[si+1]
				dst.Pix[di+2] = src.Pix[si+2]
				dst.Pix[di+3] = src.Pix[si+3]
			}
		}
		return dst, nil

	default:
		return nil, fmt.Errorf("observe: unsupported rotation %d degrees", rotationDegrees)
	}
}
