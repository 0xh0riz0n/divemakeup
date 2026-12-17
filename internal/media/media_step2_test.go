package media

import (
	"math"
	"sync"
	"testing"
	"time"
)

func TestPCMFramerExact20msPacketsNaNClampAndFlushPadded(t *testing.T) {
	// 16kHz mono 20ms -> 320 frames -> 640 bytes; 24kHz mono 20ms -> 480 frames -> 960 bytes.
	f16, err := NewPCMFramer(16000, 1, DefaultFrameDuration)
	if err != nil || f16.FrameBytes() != 640 {
		t.Fatalf("16kHz framer: got bytes=%d err=%v", f16.FrameBytes(), err)
	}
	f24, err := NewPCMFramer(24000, 1, DefaultFrameDuration)
	if err != nil || f24.FrameBytes() != 960 {
		t.Fatalf("24kHz framer: got bytes=%d err=%v", f24.FrameBytes(), err)
	}

	// Push 500 float32 samples (including NaN, +Inf, -Inf) -> 1 exact 640B packet + 180 samples pending.
	src := make([]float32, 500)
	src[0] = float32(math.NaN())
	src[1] = float32(math.Inf(1))
	src[2] = float32(math.Inf(-1))
	for i := 3; i < len(src); i++ {
		src[i] = 0.25
	}

	var emitted [][]byte
	f16.PushFloat32(src, func(pkt []byte) {
		emitted = append(emitted, pkt)
	})
	// Immediately mutate caller buffer (simulating audiocapture.OnSamples slice reuse).
	for i := range src {
		src[i] = -1.0
	}

	if len(emitted) != 1 || len(emitted[0]) != 640 {
		t.Fatalf("expected 1 exact 640B packet, got count=%d", len(emitted))
	}
	if f16.PendingBytes() != 180*2 {
		t.Fatalf("expected 360 pending bytes, got %d", f16.PendingBytes())
	}

	// Verify emitted packet wasn't corrupted by caller mutation and clamped NaN/Inf safely.
	if rms := PCM16RMSLevel(emitted[0]); rms < 0.20 || rms > 0.35 {
		t.Fatalf("emitted packet RMS out of expected range after caller slice reuse: rms=%.4f", rms)
	}

	// FlushPadded produces exact 640B zero-padded tail and empties buffer.
	tail := f16.FlushPadded()
	if len(tail) != 640 || f16.PendingBytes() != 0 {
		t.Fatalf("FlushPadded mismatch: tailLen=%d pending=%d", len(tail), f16.PendingBytes())
	}
	if f16.FlushPadded() != nil {
		t.Fatal("second FlushPadded on empty framer must return nil")
	}

	// Reset discards partial tail cleanly.
	f16.PushFloat32(make([]float32, 50), nil)
	f16.Reset()
	if f16.PendingBytes() != 0 {
		t.Fatalf("Reset did not clear pending bytes: %d", f16.PendingBytes())
	}
}

func TestPlaybackClockAudibleWindowChimesStopAndEchoSuppression(t *testing.T) {
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	clk := NewPlaybackClock(1, 40*time.Millisecond, 180*time.Millisecond, func() time.Time { return now })

	if clk.IsAudible() || clk.IsEchoSuppressed() {
		t.Fatal("fresh clock must be silent and not echo-suppressed")
	}

	// Queue 500ms of audio at 24kHz for epoch 1 (stale epoch 2 ignored!).
	clk.OnAudioQueued(2, 12000, 24000)
	if clk.IsAudible() {
		t.Fatal("wrong-epoch OnAudioQueued must be ignored")
	}
	clk.OnAudioQueued(1, 12000, 24000)
	if !clk.IsAudible() || !clk.IsEchoSuppressed() {
		t.Fatal("queued epoch-1 audio must mark audible and echo-suppressed")
	}

	// Advance 200ms and trigger Stop(newEpoch=2) with mixer position 180ms:
	// audible window shrinks to mixer tail (40ms), while echo suppression lasts 40ms+180ms=220ms!
	now = now.Add(200 * time.Millisecond)
	played := clk.OnStop(2, 180*time.Millisecond)
	if played != 180*time.Millisecond || clk.LastPlayedBeforeStop() != 180*time.Millisecond {
		t.Fatalf("expected played=180ms, got %v", played)
	}
	if !clk.IsAudible() || !clk.IsEchoSuppressed() {
		t.Fatal("during 40ms hardware mixer tail, both IsAudible and IsEchoSuppressed must stay true")
	}

	// At +50ms: mixer tail finished -> IsAudible=false, BUT acoustic tail still suppressed!
	now = now.Add(50 * time.Millisecond)
	if clk.IsAudible() || !clk.IsEchoSuppressed() {
		t.Fatalf("at +50ms post-stop expected audible=false suppressed=true, got %+v", clk.Snapshot())
	}

	// At +250ms total post-stop: echo suppression expires cleanly.
	now = now.Add(200 * time.Millisecond)
	if clk.IsAudible() || clk.IsEchoSuppressed() {
		t.Fatalf("at +250ms post-stop expected both false, got %+v", clk.Snapshot())
	}

	// Playing a 140ms UI chime re-engages both audible and echo-suppression windows independently
	// of speech Stop(), AND a legitimate mixerPosition==0 on Stop() is treated as authoritative 0ms
	// (NOT overwritten by elapsed wall clock!).
	clk.OnChimePlayed(140 * time.Millisecond)
	if !clk.IsAudible() || !clk.IsEchoSuppressed() {
		t.Fatal("chime playback must enter EchoGate suppression window")
	}
	// Queue speech on epoch 2, advance 20ms, then Stop(3, 0):
	//  - played MUST stay 0 (authoritative zero mixer position, not 20ms wall clock);
	//  - independent chime (140+40=180ms audible) MUST NOT be truncated to 40ms by speech Stop!
	clk.OnAudioQueued(2, 4800, 24000)
	now = now.Add(20 * time.Millisecond)
	if playedZero := clk.OnStop(3, 0); playedZero != 0 {
		t.Fatalf("authoritative mixerPosition=0 must return 0ms played, got %v", playedZero)
	}
	now = now.Add(80 * time.Millisecond) // +100ms since chime start: speech stopped, chime STILL audible!
	if !clk.IsAudible() || !clk.IsEchoSuppressed() {
		t.Fatal("speech Stop must not truncate an independently playing chime's audible/suppression window")
	}
	// PositionUnavailable (-1) falls back cleanly to elapsed monotonic wall clock clamped to queuedDur.
	clk.OnAudioQueued(3, 12000, 24000) // 500ms
	now = now.Add(150 * time.Millisecond)
	if playedFallback := clk.OnStop(4, PositionUnavailable); playedFallback != 150*time.Millisecond {
		t.Fatalf("PositionUnavailable fallback expected 150ms, got %v", playedFallback)
	}

	// Concurrent race check.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				clk.OnAudioQueued(2, 480, 24000)
				clk.OnChimePlayed(50 * time.Millisecond)
				_ = clk.IsAudible()
				_ = clk.IsEchoSuppressed()
				_ = clk.Snapshot()
			}
		}(i)
	}
	wg.Wait()
}

func TestSynthesizeChimesCleanRoomAndSmoothEnvelopes(t *testing.T) {
	for _, kind := range []ChimeKind{ChimeListeningStart, ChimeListeningStop, ChimeSafetyPause} {
		f32, dur, err := SynthesizeChimeFloat32(kind, 24000)
		if err != nil || len(f32) == 0 || dur < 100*time.Millisecond || dur > 250*time.Millisecond {
			t.Fatalf("SynthesizeChimeFloat32(%s): len=%d dur=%v err=%v", kind, len(f32), dur, err)
		}
		// Start & end samples must fade smoothly near 0 (click-free) and peak stays well below clipping.
		if math.Abs(float64(f32[0])) > 0.01 || math.Abs(float64(f32[len(f32)-1])) > 0.02 {
			t.Fatalf("chime %s edge not smoothly faded (len=%d)", kind, len(f32))
		}
		var maxAbs float64
		for _, s := range f32 {
			v := math.Abs(float64(s))
			if math.IsNaN(v) || math.IsInf(v, 0) || v > 0.30 {
				t.Fatalf("chime %s sample out of safe amplitude envelope", kind)
			}
			if v > maxAbs {
				maxAbs = v
			}
		}
		if maxAbs < 0.05 {
			t.Fatalf("chime %s unexpectedly silent (maxAbs=%.4f)", kind, maxAbs)
		}

		pcm, pcmDur, err := SynthesizeChimePCM16(kind, 24000)
		if err != nil || len(pcm) != len(f32)*2 || pcmDur != dur {
			t.Fatalf("SynthesizeChimePCM16(%s) mismatch: len=%d dur=%v err=%v", kind, len(pcm), pcmDur, err)
		}
	}

	if _, _, err := SynthesizeChimeFloat32("unknown", 24000); err != ErrInvalidAudioConfig {
		t.Fatalf("expected ErrInvalidAudioConfig for unknown chime, got %v", err)
	}
}
