package media

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"sync"
	"testing"
	"time"
)

func encodePCM16(samples ...int16) []byte {
	out := make([]byte, len(samples)*2)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], uint16(s))
	}
	return out
}

func TestStreamingPCMDecoderBlockingUnderrunSplitChunksAndTurnEOF(t *testing.T) {
	dec, err := NewStreamingPCMDecoder(24000, 1, 2*time.Second, 1)
	if err != nil {
		t.Fatalf("NewStreamingPCMDecoder: %v", err)
	}
	defer dec.Close()

	// Start a reader BEFORE any data is pushed -> MUST block on underrun (never return (0,nil)!).
	type readRes struct {
		n   int
		val float32
		err error
	}
	resCh := make(chan readRes, 1)
	go func() {
		buf := make([]float32, 2048)
		n, rerr := dec.Read(buf)
		var first float32
		if n > 0 {
			first = buf[0]
		}
		resCh <- readRes{n: n, val: first, err: rerr}
	}()

	// Verify reader is still waiting after 15ms (not prematurely EOF).
	select {
	case r := <-resCh:
		t.Fatalf("Read returned prematurely on underrun: n=%d err=%v", r.n, r.err)
	case <-time.After(15 * time.Millisecond):
	}

	// Push an odd-split chunk across two writes: [16384, -32768] split as 1 byte + 3 bytes.
	raw := encodePCM16(16384, -32768)
	if err := dec.PushPCM16(1, raw[:1]); err != nil {
		t.Fatalf("push odd byte: %v", err)
	}
	if err := dec.PushPCM16(1, raw[1:]); err != nil {
		t.Fatalf("push rest: %v", err)
	}

	select {
	case r := <-resCh:
		if r.err != nil || r.n != 2 {
			t.Fatalf("expected immediate 2 samples without waiting for 2048, got n=%d err=%v", r.n, r.err)
		}
		if math.Abs(float64(r.val)-0.5) > 1e-4 {
			t.Fatalf("first decoded sample out of tolerance at idx=0 (n=%d)", r.n)
		}
	case <-time.After(time.Second):
		t.Fatal("Read did not wake after PushPCM16")
	}

	// FinishTurn is terminal for epoch 1: further same-epoch pushes fail closed with ErrTurnEnded
	// so audio can never be stranded behind a finished MyGo stream.
	dec.FinishTurn(1)
	if err := dec.PushPCM16(1, encodePCM16(1024)); !errors.Is(err, ErrTurnEnded) {
		t.Fatalf("expected ErrTurnEnded on push after FinishTurn, got %v", err)
	}
	buf := make([]float32, 64)
	n, err := dec.Read(buf)
	if n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("expected (0, io.EOF) after FinishTurn drain, got n=%d err=%v", n, err)
	}
}

func TestStreamingPCMDecoderPrepareStopHandshakeZeroStaleAndZeroLostLead(t *testing.T) {
	dec, err := NewStreamingPCMDecoder(24000, 1, 2*time.Second, 1)
	if err != nil {
		t.Fatalf("NewStreamingPCMDecoder: %v", err)
	}
	defer dec.Close()

	// Fill epoch 1 audio.
	if err := dec.PushPCM16(1, encodePCM16(10000, 10000, 10000, 10000)); err != nil {
		t.Fatalf("push epoch 1: %v", err)
	}

	// PrepareStop(2) MUST discard epoch 1, reject stale epoch 1 pushes, and gate Read until SetPosition(0).
	if err := dec.PrepareStop(2); err != nil {
		t.Fatalf("PrepareStop(2): %v", err)
	}
	if err := dec.PushPCM16(1, encodePCM16(9999)); !errors.Is(err, ErrStaleEpoch) {
		t.Fatalf("expected ErrStaleEpoch for epoch 1 after PrepareStop(2), got %v", err)
	}

	// New-epoch PCM AND FinishTurn recorded BEFORE SetPosition(0) MUST BOTH be preserved
	// across delayed MyGo seek acknowledgement so buffered samples drain and then return io.EOF.
	if err := dec.PushPCM16(2, encodePCM16(24576, -16384)); err != nil {
		t.Fatalf("push epoch 2 before SetPosition(0): %v", err)
	}
	dec.FinishTurn(2)
	buf := make([]float32, 64)
	if n, err := dec.Read(buf); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("gated Read before SetPosition(0) must return (0, io.EOF), got n=%d err=%v", n, err)
	}

	// Simulate delayed MyGo player.Stop() -> SetPosition(0): non-zero seek rejected, 0 unlocks Read
	// with frame 0 intact AND preserves turnEOF so the following Read reaches io.EOF cleanly!
	if err := dec.SetPosition(10); !errors.Is(err, ErrSeekUnsupported) {
		t.Fatalf("expected ErrSeekUnsupported for frame=10, got %v", err)
	}
	if err := dec.SetPosition(0); err != nil {
		t.Fatalf("SetPosition(0): %v", err)
	}
	n, err := dec.Read(buf)
	if err != nil || n != 2 {
		t.Fatalf("expected 2 intact epoch-2 samples after SetPosition(0), got n=%d err=%v", n, err)
	}
	ok0 := math.Abs(float64(buf[0])-0.75) <= 1e-4
	ok1 := math.Abs(float64(buf[1])-(-0.5)) <= 1e-4
	if !ok0 || !ok1 {
		t.Fatalf("epoch-2 leading samples out of tolerance: idx0_ok=%v idx1_ok=%v count=%d", ok0, ok1, n)
	}
	// Because FinishTurn(2) was preserved across SetPosition(0), next Read MUST return io.EOF without blocking.
	if nEOF, errEOF := dec.Read(buf); nEOF != 0 || !errors.Is(errEOF, io.EOF) {
		t.Fatalf("expected io.EOF after draining turn finished before SetPosition(0), got n=%d err=%v", nEOF, errEOF)
	}
}

func TestStreamingPCMDecoderUnblocksOnAbortAndCloseWithBounds(t *testing.T) {
	// Small ring (~10.6ms -> minimum 256 frames) to exercise wrap-around and ErrBufferFull.
	dec, err := NewStreamingPCMDecoder(24000, 1, 5*time.Millisecond, 1)
	if err != nil {
		t.Fatalf("NewStreamingPCMDecoder: %v", err)
	}
	st := dec.Stats()
	if st.CapacityFrames != 256 {
		t.Fatalf("expected minimum capacity 256 frames, got %d", st.CapacityFrames)
	}

	// Fill exact capacity, verify overflow fails closed cleanly.
	full := make([]byte, 256*2)
	if err := dec.PushPCM16(1, full); err != nil {
		t.Fatalf("push exact capacity: %v", err)
	}
	if err := dec.PushPCM16(1, encodePCM16(1)); !errors.Is(err, ErrBufferFull) {
		t.Fatalf("expected ErrBufferFull, got %v", err)
	}

	// Drain half and push again to test ring wrap-around.
	buf := make([]float32, 128)
	if n, err := dec.Read(buf); err != nil || n != 128 {
		t.Fatalf("drain half: n=%d err=%v", n, err)
	}
	if err := dec.PushPCM16(1, make([]byte, 128*2)); err != nil {
		t.Fatalf("wrap-around push failed: %v", err)
	}

	// Blocked reader MUST unblock immediately on ResetEpoch and on Close (zero goroutine leak).
	if err := dec.ResetEpoch(2); err != nil {
		t.Fatalf("ResetEpoch(2): %v", err)
	}
	if err := dec.ResetEpoch(2); !errors.Is(err, ErrEpochNotAdvancing) {
		t.Fatalf("non-advancing ResetEpoch must fail, got %v", err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	unblocked := make(chan error, 1)
	go func() {
		defer wg.Done()
		_, rerr := dec.Read(make([]float32, 64))
		unblocked <- rerr
	}()

	time.Sleep(10 * time.Millisecond)
	_ = dec.Close()

	select {
	case rerr := <-unblocked:
		if !errors.Is(rerr, io.EOF) {
			t.Fatalf("expected io.EOF on Close unblock, got %v", rerr)
		}
	case <-time.After(time.Second):
		t.Fatal("Close failed to unblock waiting Read goroutine")
	}
	wg.Wait()

	if err := dec.PushPCM16(2, encodePCM16(1)); !errors.Is(err, ErrDecoderClosed) {
		t.Fatalf("expected ErrDecoderClosed after Close, got %v", err)
	}
}

func TestPCM16RMSLevel(t *testing.T) {
	if got := PCM16RMSLevel(nil); got != 0 {
		t.Fatalf("expected 0 RMS for empty slice, got %f", got)
	}
	// Constant half-scale square wave -> RMS == 0.5.
	got := PCM16RMSLevel(encodePCM16(16384, -16384, 16384, -16384))
	if math.Abs(got-0.5) > 1e-4 {
		t.Fatalf("expected RMS ~0.5, got %f", got)
	}
}
