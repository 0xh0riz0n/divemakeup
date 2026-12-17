package privacy

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"math"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	targetDigestVersion = "v2"
	maxScanPixels       = 64_000_000
)

// SelfPollutionConfig controls automated detection of own-overlay leakage into raw screen captures.
// During M0 verification (and runtime self-checks), ScreenOverlay renders a distinctive
// high-contrast magenta marker (#FF00FF). Detection requires a single 8-connected component
// satisfying both MinClusterPixels and MinRunWidth so scattered unrelated magenta pixels across
// the screen cannot cause false positives.
type SelfPollutionConfig struct {
	TargetR          uint8
	TargetG          uint8
	TargetB          uint8
	ChannelTolerance uint8
	MinClusterPixels int
	MinRunWidth      int
}

// DefaultSelfPollutionConfig returns the standard M0 high-contrast magenta (#FF00FF) detector settings.
func DefaultSelfPollutionConfig() SelfPollutionConfig {
	return SelfPollutionConfig{
		TargetR:          0xFF,
		TargetG:          0x00,
		TargetB:          0xFF,
		ChannelTolerance: 18,
		MinClusterPixels: 64,
		MinRunWidth:      12,
	}
}

// SelfPollutionResult summarizes the 2D connected-component scan outcome in raw image pixel coordinates.
type SelfPollutionResult struct {
	Polluted             bool
	MatchedPixels        int             // Pixels in the largest qualifying connected component (or largest component overall).
	LongestRun           int             // Longest contiguous horizontal run within that component.
	FirstHitBounds       image.Rectangle // Bounding box of that component in raw capture image pixel coordinates.
	TotalCandidatePixels int             // Diagnostic count across the entire image (does not trigger pollution alone).
}

// DetectSelfPollutionMarker scans img for a contiguous 2D connected cluster of the overlay marker color.
// Coordinates in FirstHitBounds are in img's raw pixel coordinate space (shifted by img.Bounds().Min).
func DetectSelfPollutionMarker(img image.Image, cfg SelfPollutionConfig) SelfPollutionResult {
	if img == nil {
		return SelfPollutionResult{}
	}
	if cfg.MinClusterPixels <= 0 {
		cfg.MinClusterPixels = 64
	}
	if cfg.MinRunWidth <= 0 {
		cfg.MinRunWidth = 12
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return SelfPollutionResult{}
	}
	if uint64(w)*uint64(h) > maxScanPixels {
		// Fail closed on absurdly oversized unvalidated images.
		return SelfPollutionResult{Polluted: true}
	}

	matchRGB := func(r, g, bl, a uint8) bool {
		if a < 128 {
			return false
		}
		return absDiffU8(r, cfg.TargetR) <= cfg.ChannelTolerance &&
			absDiffU8(g, cfg.TargetG) <= cfg.ChannelTolerance &&
			absDiffU8(bl, cfg.TargetB) <= cfg.ChannelTolerance
	}

	// Build a compact binary hit mask and track candidate coordinates.
	mask := make([]uint8, w*h)
	var totalCandidates int

	switch typed := img.(type) {
	case *image.RGBA:
		for y := 0; y < h; y++ {
			rowOff := typed.PixOffset(b.Min.X, b.Min.Y+y)
			mRow := y * w
			for x := 0; x < w; x++ {
				r := typed.Pix[rowOff]
				g := typed.Pix[rowOff+1]
				bl := typed.Pix[rowOff+2]
				a := typed.Pix[rowOff+3]
				rowOff += 4
				if matchRGB(r, g, bl, a) {
					mask[mRow+x] = 1
					totalCandidates++
				}
			}
		}
	case *image.NRGBA:
		for y := 0; y < h; y++ {
			rowOff := typed.PixOffset(b.Min.X, b.Min.Y+y)
			mRow := y * w
			for x := 0; x < w; x++ {
				r := typed.Pix[rowOff]
				g := typed.Pix[rowOff+1]
				bl := typed.Pix[rowOff+2]
				a := typed.Pix[rowOff+3]
				rowOff += 4
				if matchRGB(r, g, bl, a) {
					mask[mRow+x] = 1
					totalCandidates++
				}
			}
		}
	default:
		for y := 0; y < h; y++ {
			mRow := y * w
			for x := 0; x < w; x++ {
				c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
				if matchRGB(c.R, c.G, c.B, c.A) {
					mask[mRow+x] = 1
					totalCandidates++
				}
			}
		}
	}

	res := SelfPollutionResult{TotalCandidatePixels: totalCandidates}
	if totalCandidates == 0 {
		return res
	}

	// 8-connected BFS over candidate pixels to evaluate true local connected clusters.
	queue := make([]int, 0, min(totalCandidates, 1024))
	compPts := make([]int, 0, 256)
	dx8 := [8]int{-1, 0, 1, -1, 1, -1, 0, 1}
	dy8 := [8]int{-1, -1, -1, 0, 0, 1, 1, 1}

	for idx, v := range mask {
		if v != 1 {
			continue
		}
		mask[idx] = 2
		queue = append(queue[:0], idx)
		compPts = compPts[:0]

		minX, minY := w, h
		maxX, maxY := -1, -1

		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			compPts = append(compPts, cur)
			cx := cur % w
			cy := cur / w
			if cx < minX {
				minX = cx
			}
			if cx > maxX {
				maxX = cx
			}
			if cy < minY {
				minY = cy
			}
			if cy > maxY {
				maxY = cy
			}
			for dir := 0; dir < 8; dir++ {
				nx := cx + dx8[dir]
				ny := cy + dy8[dir]
				if nx < 0 || nx >= w || ny < 0 || ny >= h {
					continue
				}
				nIdx := ny*w + nx
				if mask[nIdx] == 1 {
					mask[nIdx] = 2
					queue = append(queue, nIdx)
				}
			}
		}

		// Compute longest horizontal run strictly within this connected component.
		longestRun := 0
		for y := minY; y <= maxY; y++ {
			run := 0
			mRow := y * w
			for x := minX; x <= maxX; x++ {
				if mask[mRow+x] == 2 {
					// Verify membership via current component bounds + mark 3 temporarily.
					run++
					if run > longestRun {
						longestRun = run
					}
				} else {
					run = 0
				}
			}
		}
		// Mark component pixels as finalized (3) so subsequent component row scans never mix components.
		for _, pIdx := range compPts {
			mask[pIdx] = 3
		}

		pixels := len(compPts)
		qualifies := pixels >= cfg.MinClusterPixels && longestRun >= cfg.MinRunWidth
		bounds := image.Rect(b.Min.X+minX, b.Min.Y+minY, b.Min.X+maxX+1, b.Min.Y+maxY+1)

		if qualifies {
			if !res.Polluted || pixels > res.MatchedPixels {
				res.Polluted = true
				res.MatchedPixels = pixels
				res.LongestRun = longestRun
				res.FirstHitBounds = bounds
			}
		} else if !res.Polluted && pixels > res.MatchedPixels {
			res.MatchedPixels = pixels
			res.LongestRun = longestRun
			res.FirstHitBounds = bounds
		}
	}

	return res
}

// ComputeTargetRegionDigest computes a deterministic SHA-256 visual digest over a bounded
// patch around targetPx in img. Returns "" on invalid/non-finite/out-of-bounds coordinates.
func ComputeTargetRegionDigest(img image.Image, targetPx domain.Point, halfSizePx int) string {
	return ComputeScopedTargetDigest(img, "", domain.WindowIdentity{}, 0, targetPx, halfSizePx)
}

// ComputeScopedTargetDigest binds pixel content around targetPx together with algorithm version,
// display identity, window instance identity, target revision, and exact clamped patch geometry
// so identical flat colors at different screen positions or windows cannot collide.
func ComputeScopedTargetDigest(
	img image.Image,
	displayID string,
	win domain.WindowIdentity,
	targetRev uint64,
	targetPx domain.Point,
	halfSizePx int,
) string {
	if img == nil || !targetPx.Valid() {
		return ""
	}
	if halfSizePx <= 0 {
		halfSizePx = 24
	}
	if halfSizePx > 128 {
		halfSizePx = 128
	}
	b := img.Bounds()
	if b.Empty() {
		return ""
	}

	// Reject target coordinates lying strictly outside image bounds.
	if targetPx.X < float64(b.Min.X) || targetPx.X >= float64(b.Max.X) ||
		targetPx.Y < float64(b.Min.Y) || targetPx.Y >= float64(b.Max.Y) {
		return ""
	}

	cx := int(math.Floor(targetPx.X))
	cy := int(math.Floor(targetPx.Y))
	patch := image.Rect(cx-halfSizePx, cy-halfSizePx, cx+halfSizePx, cy+halfSizePx).Intersect(b)
	if patch.Empty() {
		return ""
	}

	h := sha256.New()
	writeLenPrefixed(h, targetDigestVersion)
	writeLenPrefixed(h, displayID)
	writeLenPrefixed(h, win.WindowID)
	var meta [40]byte
	binary.BigEndian.PutUint64(meta[0:8], uint64(win.PID))
	binary.BigEndian.PutUint64(meta[8:16], uint64(win.ProcessStartUnixNano))
	binary.BigEndian.PutUint64(meta[16:24], targetRev)
	binary.BigEndian.PutUint32(meta[24:28], uint32(patch.Min.X))
	binary.BigEndian.PutUint32(meta[28:32], uint32(patch.Min.Y))
	binary.BigEndian.PutUint32(meta[32:36], uint32(patch.Dx()))
	binary.BigEndian.PutUint32(meta[36:40], uint32(patch.Dy()))
	_, _ = h.Write(meta[:])

	var buf [4]byte
	for y := patch.Min.Y; y < patch.Max.Y; y++ {
		for x := patch.Min.X; x < patch.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			// Quantize minor 1-2 LSB compression/subpixel jitter while keeping visual semantics sharp.
			buf[0] = c.R & 0xF8
			buf[1] = c.G & 0xF8
			buf[2] = c.B & 0xF8
			buf[3] = 0xFF
			_, _ = h.Write(buf[:])
		}
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

func writeLenPrefixed(h interface{ Write([]byte) (int, error) }, s string) {
	var ln [4]byte
	binary.BigEndian.PutUint32(ln[:], uint32(len(s)))
	_, _ = h.Write(ln[:])
	_, _ = h.Write([]byte(s))
}

// MaskRect overwrites a sensitive window region in dst with an opaque privacy mask
// so credential/password/excluded windows never leave the local machine.
func MaskRect(dst *image.RGBA, region image.Rectangle) {
	if dst == nil {
		return
	}
	clipped := region.Intersect(dst.Bounds())
	if clipped.Empty() {
		return
	}
	mask := color.RGBA{R: 15, G: 23, B: 42, A: 255}
	for y := clipped.Min.Y; y < clipped.Max.Y; y++ {
		off := dst.PixOffset(clipped.Min.X, y)
		for x := clipped.Min.X; x < clipped.Max.X; x++ {
			dst.Pix[off] = mask.R
			dst.Pix[off+1] = mask.G
			dst.Pix[off+2] = mask.B
			dst.Pix[off+3] = mask.A
			off += 4
		}
	}
}

func absDiffU8(a, b uint8) uint8 {
	if a > b {
		return a - b
	}
	return b - a
}
