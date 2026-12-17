package mygoadapter

import (
	"encoding/binary"
	"math"
	"runtime"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/media"
)

// synthesizeSinePCM16 generates a gentle audible sine wave (amplitude 0.15) at sampleRate.
func synthesizeSinePCM16(sampleRate int, freqHz float64, dur time.Duration) []byte {
	frames := int(int64(sampleRate) * int64(dur) / int64(time.Second))
	out := make([]byte, frames*2)
	for i := 0; i < frames; i++ {
		v := 0.15 * math.Sin(2*math.Pi*freqHz*float64(i)/float64(sampleRate))
		s := int16(v * 32767.0)
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], uint16(s))
	}
	return out
}

func TestStreamingPlayerInterruptAndRestartLatency(t *testing.T) {
	const (
		sampleRate = media.DefaultPlaybackSampleRate
		channels   = media.DefaultPlaybackChannels
		cycles     = 5
	)

	// Warm up runtime and record goroutine baseline (note MyGo's global output goroutine stays alive once started).
	p, err := NewStreamingPlayer(sampleRate, channels, 5*time.Second, 1)
	if err != nil {
		t.Fatalf("NewStreamingPlayer: %v", err)
	}
	defer p.Close()

	var maxStopMS float64
	var epoch uint64 = 1

	for cycle := 1; cycle <= cycles; cycle++ {
		freq := 330.0 + float64(cycle)*110.0
		// Push 600ms of audio so MyGo's 1s read-ahead ring fills substantially, then barge-in mid-playback!
		pcm := synthesizeSinePCM16(sampleRate, freq, 600*time.Millisecond)
		if err := p.PushPCM16(epoch, pcm); err != nil {
			t.Fatalf("cycle %d PushPCM16(epoch=%d): %v", cycle, epoch, err)
		}
		if !p.Playing() {
			t.Fatalf("cycle %d expected Playing()==true immediately after PushPCM16", cycle)
		}

		// Wait until MyGo's decode goroutine has actually pulled samples from our decoder (and audio started advancing).
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if p.Stats().ReadFrames > 0 && p.Position() > 20*time.Millisecond {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if p.Stats().ReadFrames == 0 {
			t.Fatalf("cycle %d decoder ReadFrames stayed 0; MyGo decode goroutine did not pull audio", cycle)
		}
		posBefore := p.Position()

		// Trigger real barge-in Interrupt(epoch+1) and measure synchronous Stop turnaround latency.
		nextEpoch := epoch + 1
		t0 := time.Now()
		if err := p.Interrupt(nextEpoch); err != nil {
			t.Fatalf("cycle %d Interrupt(%d): %v", cycle, nextEpoch, err)
		}
		stopMS := float64(time.Since(t0).Microseconds()) / 1000.0
		if stopMS > maxStopMS {
			maxStopMS = stopMS
		}
		if p.Playing() {
			t.Fatalf("cycle %d expected Playing()==false immediately after Interrupt", cycle)
		}
		if posAfter := p.Position(); posAfter != 0 {
			t.Fatalf("cycle %d expected Position()==0 after Interrupt, got %v", cycle, posAfter)
		}
		if err := p.Err(); err != nil {
			t.Fatalf("cycle %d unexpected MyGo player Err() after Interrupt: %v", cycle, err)
		}
		// Stale push under old epoch MUST fail closed.
		if err := p.PushPCM16(epoch, pcm[:64]); err != media.ErrStaleEpoch {
			t.Fatalf("cycle %d expected ErrStaleEpoch for old epoch %d, got %v", cycle, epoch, err)
		}

		// Wait briefly to confirm MyGo executed SetPosition(0) cleanly without errors.
		seekDeadline := time.Now().Add(500 * time.Millisecond)
		for time.Now().Before(seekDeadline) {
			if !p.Stats().AwaitingSeek {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if p.Stats().AwaitingSeek {
			t.Fatalf("cycle %d AwaitingSeek remained true; MyGo SetPosition(0) did not run", cycle)
		}

		t.Logf("cycle=%d epoch=%d->%d pos_before_stop=%v stop_call_ms=%.3f output_rate=%d output_err=%v",
			cycle, epoch, nextEpoch, posBefore, stopMS, OutputRate(), OutputErr())
		epoch = nextEpoch
	}

	// Final natural end-of-turn test: short 120ms burst + FinishTurn -> OnEnd fires cleanly.
	ended := make(chan struct{}, 1)
	off := p.OnEnd(func() {
		select {
		case ended <- struct{}{}:
		default:
		}
	})
	defer off()

	shortPCM := synthesizeSinePCM16(sampleRate, 523.25, 120*time.Millisecond)
	if err := p.PushPCM16(epoch, shortPCM); err != nil {
		t.Fatalf("final turn PushPCM16: %v", err)
	}
	p.FinishTurn(epoch)

	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatalf("OnEnd did not fire after FinishTurn (playing=%v pos=%v stats=%+v)", p.Playing(), p.Position(), p.Stats())
	}
	if err := p.Err(); err != nil {
		t.Fatalf("unexpected Err() after natural FinishTurn: %v", err)
	}

	t.Logf("SUMMARY: cycles=%d max_stop_call_ms=%.3f output_rate=%d output_err=%v", cycles, maxStopMS, OutputRate(), OutputErr())
}

func TestStreamingPlayerCloseUnblocksDecodeGoroutineWithoutLeak(t *testing.T) {
	// Prime global MyGo audio output singleton once if needed, then measure delta across 10 open/close cycles.
	warm, err := NewStreamingPlayer(media.DefaultPlaybackSampleRate, 1, time.Second, 1)
	if err != nil {
		t.Fatalf("warm NewStreamingPlayer: %v", err)
	}
	_ = warm.Close()
	time.Sleep(25 * time.Millisecond)
	runtime.GC()
	baseG := runtime.NumGoroutine()

	for i := 0; i < 10; i++ {
		p, err := NewStreamingPlayer(media.DefaultPlaybackSampleRate, 1, time.Second, uint64(i+1))
		if err != nil {
			t.Fatalf("iter %d NewStreamingPlayer: %v", i, err)
		}
		// Never push audio: MyGo's s.decode() goroutine is actively blocked inside dec.Read()!
		time.Sleep(5 * time.Millisecond)
		if err := p.Close(); err != nil {
			t.Fatalf("iter %d Close: %v", i, err)
		}
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		runtime.GC()
		if runtime.NumGoroutine() <= baseG+2 {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("goroutine leak detected after 10 Close() calls: base=%d now=%d", baseG, runtime.NumGoroutine())
}
