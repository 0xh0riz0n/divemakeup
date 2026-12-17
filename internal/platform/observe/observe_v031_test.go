package observe

import (
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"testing"
	"time"
)

func TestHDRToneMapLUTPreservesSDRAndPreventsHDRWashout(t *testing.T) {
	// 240 nits SDR white => scale = 3.0 in scRGB (1.0 = 80 nits).
	lut := NewHDRToneMapLUT(240.0)
	// FP16 bit patterns:
	// 0.0   = 0x0000
	// 1.5   = 0x3E00 (half of 240 nits SDR white -> 0.5 linear -> ~188 sRGB)
	// 3.0   = 0x4200 (SDR white 240 nits -> ~246..255 sRGB)
	// 12.0  = 0x4A00 (HDR bright 960 nits -> rolls off cleanly, must remain >= 245, no NaN/wrap)
	src := make([]byte, 4*8) // 4 pixels wide, 1px high
	putPx := func(idx int, r, g, b uint16) {
		off := idx * 8
		binary.LittleEndian.PutUint16(src[off:off+2], r)
		binary.LittleEndian.PutUint16(src[off+2:off+4], g)
		binary.LittleEndian.PutUint16(src[off+4:off+6], b)
		binary.LittleEndian.PutUint16(src[off+6:off+8], 0x3C00) // alpha 1.0
	}
	putPx(0, 0x0000, 0x0000, 0x0000)
	putPx(1, 0x3E00, 0x3E00, 0x3E00)
	putPx(2, 0x4200, 0x4200, 0x4200)
	putPx(3, 0x4A00, 0x4A00, 0x4A00)

	out := lut.ToneMapRGBA16FToRGBA8(src, 4, 1, 32)
	p0 := out.RGBAAt(0, 0)
	p1 := out.RGBAAt(1, 0)
	p2 := out.RGBAAt(2, 0)
	p3 := out.RGBAAt(3, 0)
	if p0.R != 0 || p0.A != 255 {
		t.Fatalf("black pixel corrupted: %+v", p0)
	}
	if p1.R < 175 || p1.R > 200 {
		t.Fatalf("mid-gray SDR pixel washed out (expected ~188): %+v", p1)
	}
	if p2.R <= p1.R || p3.R < p2.R {
		t.Fatalf("HDR monotonicity broken: p1=%d p2=%d p3=%d", p1.R, p2.R, p3.R)
	}
}

func TestAdaptiveCaptureCacheBurstSettleAndSmallROICrop(t *testing.T) {
	cache := NewAdaptiveCaptureCache()
	if got := cache.TargetInterval(); got != 500*time.Millisecond {
		t.Fatalf("expected 500ms idle interval (2fps), got %v", got)
	}
	cache.TriggerBurst(200 * time.Millisecond)
	if got := cache.TargetInterval(); got >= 100*time.Millisecond {
		t.Fatalf("expected ~83ms burst interval (12fps), got %v", got)
	}

	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 30, G: 60, B: 90, A: 255})
		}
	}
	f1 := cache.PushFrame(img)
	if !f1.Dirty {
		t.Fatal("first frame must be marked dirty")
	}
	f2 := cache.PushFrame(img)
	if f2.Dirty {
		t.Fatal("identical second frame must not be marked dirty")
	}
	if jpg, err := f2.MaterializeJPEG(78); err != nil || len(jpg) < 50 {
		t.Fatalf("lazy JPEG materialization failed: len=%d err=%v", len(jpg), err)
	}

	// Small dirty ROI (<30% area) MUST crop cleanly.
	cropped, rect, didCrop := ExtractDirtyROIIfSmall(img, image.Rect(10, 10, 40, 30), 4)
	if !didCrop || cropped.Bounds().Dx() != rect.Dx() || rect.Dx() >= 200 {
		t.Fatalf("expected small ROI crop, didCrop=%v rect=%v", didCrop, rect)
	}

	// WaitForScreenSettle should return quickly once quietWindow elapses.
	settledFrame, ok := cache.WaitForScreenSettle(context.Background(), 20*time.Millisecond, 300*time.Millisecond)
	if !ok || settledFrame == nil {
		t.Fatalf("expected screen settle ok, got ok=%v frame=%v", ok, settledFrame)
	}
}

func TestBoundedAXRunnerDiscardsHungAppWithoutBlocking(t *testing.T) {
	runner := NewBoundedAXRunner(1, 35*time.Millisecond)
	release := make(chan struct{})
	defer close(release)

	start := time.Now()
	_, err := runner.Run(context.Background(), func() (AXSnapshot, error) {
		<-release // Simulate completely hung third-party macOS/Windows app!
		return AXSnapshot{}, nil
	})
	elapsed := time.Since(start)
	if !errors.Is(err, ErrAXQueryTimeout) {
		t.Fatalf("expected ErrAXQueryTimeout on hung app, got %v", err)
	}
	if elapsed > 250*time.Millisecond {
		t.Fatalf("hung app blocked caller too long: %v", elapsed)
	}
	if runner.DroppedCount() != 1 {
		t.Fatalf("expected dropped=1, got %d", runner.DroppedCount())
	}
}
