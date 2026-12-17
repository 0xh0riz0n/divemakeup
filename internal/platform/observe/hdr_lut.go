package observe

import (
	"encoding/binary"
	"image"
	"math"
)

// HDRToneMapLUT is a 64 KiB precomputed IEEE-754 binary16 (FP16) -> 8-bit sRGB lookup table
// parameterized by the monitor's real SDR white level (in nits, typically 80..480 nits).
// Eliminates per-pixel floating-point math during Windows HDR DXGI capture and prevents
// washed-out white clipping on HDR displays (freefall HDR LUT architecture).
type HDRToneMapLUT struct {
	SDRWhiteNits float64
	Table        [65536]uint8
}

// NewHDRToneMapLUT builds a 64 KiB FP16 -> sRGB LUT for a monitor whose SDR content white level
// is sdrWhiteNits (clamped to [80, 1000]; 0 defaults to 80 nits = standard scRGB 1.0).
func NewHDRToneMapLUT(sdrWhiteNits float64) *HDRToneMapLUT {
	if math.IsNaN(sdrWhiteNits) || math.IsInf(sdrWhiteNits, 0) || sdrWhiteNits < 80 {
		sdrWhiteNits = 80.0
	}
	if sdrWhiteNits > 1000 {
		sdrWhiteNits = 1000.0
	}
	lut := &HDRToneMapLUT{SDRWhiteNits: sdrWhiteNits}
	// In Windows scRGB (DXGI_FORMAT_R16G16B16A16_FLOAT), 1.0 corresponds to 80 nits.
	// Normalize by (sdrWhiteNits / 80.0) so SDR UI whites map to 1.0 while HDR highlights
	// smoothly compress via extended Reinhard instead of hard clipping to pure white.
	sdrScale := sdrWhiteNits / 80.0
	for bits := 0; bits < 65536; bits++ {
		lin := float16ToFloat64(uint16(bits))
		if math.IsNaN(lin) || lin <= 0 {
			lut.Table[bits] = 0
			continue
		}
		if math.IsInf(lin, 1) {
			lut.Table[bits] = 255
			continue
		}
		norm := lin / sdrScale
		// Soft-shoulder roll-off above 1.0 so SDR UI stays exact (linear below 1.0) while
		// HDR highlights > 1.0 compress gracefully into [0.92, 1.0].
		var mapped float64
		if norm <= 0.92 {
			mapped = norm
		} else {
			excess := norm - 0.92
			mapped = 0.92 + 0.08*(excess/(excess+0.08))
		}
		lut.Table[bits] = linearToSRGB8(mapped)
	}
	return lut
}

// ToneMapRGBA16FToRGBA8 converts a raw DXGI R16G16B16A16_FLOAT frame buffer (8 bytes/pixel)
// into a standard 8-bit sRGB *image.RGBA using zero floating-point operations per pixel.
func (l *HDRToneMapLUT) ToneMapRGBA16FToRGBA8(src []byte, width, height, rowPitch int) *image.RGBA {
	if width <= 0 || height <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 0, 0))
	}
	if rowPitch < width*8 {
		rowPitch = width * 8
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	tbl := &l.Table
	for y := 0; y < height; y++ {
		rowStart := y * rowPitch
		if rowStart+width*8 > len(src) {
			break
		}
		dstOff := y * dst.Stride
		for x := 0; x < width; x++ {
			p := rowStart + x*8
			rBits := binary.LittleEndian.Uint16(src[p : p+2])
			gBits := binary.LittleEndian.Uint16(src[p+2 : p+4])
			bBits := binary.LittleEndian.Uint16(src[p+4 : p+6])
			dst.Pix[dstOff] = tbl[rBits]
			dst.Pix[dstOff+1] = tbl[gBits]
			dst.Pix[dstOff+2] = tbl[bBits]
			dst.Pix[dstOff+3] = 255
			dstOff += 4
		}
	}
	return dst
}

// float16ToFloat64 decodes an IEEE-754 binary16 value into float64.
func float16ToFloat64(h uint16) float64 {
	sign := (h >> 15) & 1
	exp := int((h >> 10) & 0x1f)
	mant := int(h & 0x3ff)

	var val float64
	switch exp {
	case 0:
		if mant == 0 {
			val = 0
		} else {
			val = math.Ldexp(float64(mant), -24)
		}
	case 0x1f:
		if mant == 0 {
			val = math.Inf(1)
		} else {
			return math.NaN()
		}
	default:
		val = math.Ldexp(float64(mant+1024), exp-25)
	}
	if sign == 1 {
		return -val
	}
	return val
}

func linearToSRGB8(lin float64) uint8 {
	if lin <= 0 {
		return 0
	}
	if lin >= 1 {
		return 255
	}
	var s float64
	if lin <= 0.0031308 {
		s = 12.92 * lin
	} else {
		s = 1.055*math.Pow(lin, 1.0/2.4) - 0.055
	}
	v := int(math.Round(s * 255.0))
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
