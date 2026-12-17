package mygoadapter

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/audiocapture"

	"github.com/web-casa/divemakeup/internal/media"
)

// reusableSliceStream intentionally mutates its delivered slice immediately on the next Read
// to prove MicCapturer never retains aliased OnSamples buffers.
type reusableSliceStream struct {
	format audiocapture.Format
	chunks int
	sent   int
	closed atomic.Bool
}

func (s *reusableSliceStream) Format() audiocapture.Format { return s.format }
func (s *reusableSliceStream) Close() error {
	s.closed.Store(true)
	return nil
}
func (s *reusableSliceStream) Read(dst []float32) (int, error) {
	if s.closed.Load() || s.sent >= s.chunks {
		return 0, io.EOF
	}
	// Fill 100 samples (< 320-sample 20ms frame) per read to exercise cross-chunk framing & tail padding.
	n := min(len(dst), 100)
	for i := 0; i < n; i++ {
		dst[i] = 0.25
	}
	s.sent++
	return n, nil
}

func TestMicCapturerHardDisablesSystemAudioFramingAndTailCommit(t *testing.T) {
	var sawSystemAudio atomic.Bool
	backend := audiocapture.NewFakeBackend(
		[]audiocapture.Device{{ID: "fake-mic", Name: "Fake Mic", Kind: audiocapture.KindMicrophone, Channels: 1, SampleRate: 16000, IsDefault: true}},
		func(req audiocapture.StreamRequest) (audiocapture.Stream, error) {
			if req.SystemAudio {
				sawSystemAudio.Store(true)
			}
			// 7 chunks x 100 samples = 700 samples @ 16kHz -> 2 full 320-sample (640B) frames + 60-sample tail!
			return &reusableSliceStream{format: audiocapture.PresetSpeech, chunks: 7}, nil
		},
	)

	mc, err := NewMicCapturer(MicOptions{
		SampleRate:    16000,
		FrameDuration: 20 * time.Millisecond,
		Backend:       backend,
	})
	if err != nil {
		t.Fatalf("NewMicCapturer: %v", err)
	}
	defer mc.Close()

	// Epoch 0 MUST fail closed.
	if err := mc.Start(0); !errors.Is(err, ErrInvalidMicEpoch) {
		t.Fatalf("expected ErrInvalidMicEpoch on epoch 0, got %v", err)
	}

	if err := mc.Start(3); err != nil {
		t.Fatalf("Start(3): %v", err)
	}

	// Collect the 2 complete 640B frames.
	for i := 0; i < 2; i++ {
		select {
		case f := <-mc.Frames():
			if f.Epoch != 3 || len(f.PCM16) != 640 || f.RMS < 0.20 || f.RMS > 0.30 {
				t.Fatalf("frame %d unexpected: epoch=%d len=%d rms=%.4f", i, f.Epoch, len(f.PCM16), f.RMS)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for mic frame %d", i)
		}
	}

	// Wait briefly for the 7th 100-sample chunk to reach EOF, then StopAndCommit returns padded 640B tail!
	time.Sleep(25 * time.Millisecond)
	tail, err := mc.StopAndCommit()
	if err != nil {
		t.Fatalf("StopAndCommit: %v", err)
	}
	if tail == nil || tail.Epoch != 3 || len(tail.PCM16) != 640 {
		var ep uint64
		var n int
		if tail != nil {
			ep = tail.Epoch
			n = len(tail.PCM16)
		}
		t.Fatalf("expected padded 640B tail for epoch 3, got present=%v epoch=%d len=%d", tail != nil, ep, n)
	}
	if sawSystemAudio.Load() {
		t.Fatal("ADR-0002 violation: SystemAudio was true in StreamRequest")
	}

	// P0-1 regression: DeviceID smuggling ("system", "loopback:*", KindSystem, unknown ID) MUST fail
	// closed with ErrDisallowedAudioDevice BEFORE backend.Open is ever called!
	var openCalls atomic.Int32
	mixedBackend := audiocapture.NewFakeBackend(
		[]audiocapture.Device{
			{ID: "mic-1", Name: "USB Mic", Kind: audiocapture.KindMicrophone, Channels: 1, SampleRate: 16000, IsDefault: true},
			{ID: "sys-loop", Name: "Desktop Audio", Kind: audiocapture.KindSystem, Channels: 2, SampleRate: 48000},
		},
		func(req audiocapture.StreamRequest) (audiocapture.Stream, error) {
			openCalls.Add(1)
			return &reusableSliceStream{format: audiocapture.PresetSpeech, chunks: 1}, nil
		},
	)
	mics, err := ListMicrophones(mixedBackend)
	if err != nil || len(mics) != 1 || mics[0].ID != "mic-1" {
		t.Fatalf("ListMicrophones must filter out KindSystem devices, got %+v err=%v", mics, err)
	}
	for _, badID := range []string{"system", "SYSTEM", "loopback:default", "monitor:sink0", "sink.monitor", "sys-loop", "unknown-id"} {
		if _, err := NewMicCapturer(MicOptions{DeviceID: badID, Backend: mixedBackend}); !errors.Is(err, ErrDisallowedAudioDevice) {
			t.Fatalf("DeviceID=%q expected ErrDisallowedAudioDevice, got %v", badID, err)
		}
	}
	if openCalls.Load() != 0 {
		t.Fatalf("disallowed DeviceIDs must be rejected before backend.Open, got %d open calls", openCalls.Load())
	}
	// Enumerated KindMicrophone ID is accepted cleanly.
	okMic, err := NewMicCapturer(MicOptions{DeviceID: "mic-1", Backend: mixedBackend})
	if err != nil {
		t.Fatalf("valid KindMicrophone DeviceID rejected: %v", err)
	}
	_ = okMic.Close()
}

func TestMicCapturerMaxDurationAsyncRequestStopNoDeadlockAndAbort(t *testing.T) {
	// Continuous non-realtime tone stream; MaxDuration=60ms (960 samples @ 16kHz) MUST trigger
	// async RequestStop() inside OnSamples without deadlocking and fire OnMaxDuration!
	maxHit := make(chan uint64, 1)
	tone := audiocapture.NewToneBackend(440, 0.2, audiocapture.PresetSpeech, 0, false)

	mc, err := NewMicCapturer(MicOptions{
		SampleRate:    16000,
		FrameDuration: 20 * time.Millisecond,
		MaxDuration:   60 * time.Millisecond,
		Backend:       tone,
		OnMaxDuration: func(ep uint64) {
			select {
			case maxHit <- ep:
			default:
			}
		},
	})
	if err != nil {
		t.Fatalf("NewMicCapturer maxDur: %v", err)
	}
	defer mc.Close()

	if err := mc.Start(5); err != nil {
		t.Fatalf("Start(5): %v", err)
	}

	select {
	case ep := <-maxHit:
		if ep != 5 {
			t.Fatalf("expected OnMaxDuration(5), got %d", ep)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("OnMaxDuration did not fire (possible deadlock inside OnSamples)")
	}

	// P1-5 regression: OnMaxDuration calling mc.Close() directly MUST NOT self-deadlock!
	closeDone := make(chan struct{}, 1)
	var selfCloseMC *MicCapturer
	selfCloseMC, err = NewMicCapturer(MicOptions{
		SampleRate:    16000,
		FrameDuration: 20 * time.Millisecond,
		MaxDuration:   20 * time.Millisecond, // Exact 320 samples (triggers immediately at >=).
		Backend:       audiocapture.NewToneBackend(440, 0.2, audiocapture.PresetSpeech, 320, false),
		OnMaxDuration: func(ep uint64) {
			_ = selfCloseMC.Close()
			select {
			case closeDone <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		t.Fatalf("NewMicCapturer selfClose: %v", err)
	}
	if err := selfCloseMC.Start(7); err != nil {
		t.Fatalf("Start(7): %v", err)
	}
	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("OnMaxDuration calling Close() self-deadlocked or exact-limit >= failed to fire")
	}
	selfCloseMC.WaitCallbacks()

	// P1-4 regression: Abort() during Start() opening hardware MUST win and return context.Canceled!
	openEntered := make(chan struct{})
	releaseOpen := make(chan struct{})
	slowBackend := audiocapture.NewFakeBackend(
		[]audiocapture.Device{{ID: "slow-mic", Name: "Slow", Kind: audiocapture.KindMicrophone, Channels: 1, SampleRate: 16000}},
		func(req audiocapture.StreamRequest) (audiocapture.Stream, error) {
			close(openEntered)
			<-releaseOpen
			return &reusableSliceStream{format: audiocapture.PresetSpeech, chunks: 2}, nil
		},
	)
	slowMC, err := NewMicCapturer(MicOptions{Backend: slowBackend})
	if err != nil {
		t.Fatalf("NewMicCapturer slow: %v", err)
	}
	defer slowMC.Close()
	startErrCh := make(chan error, 1)
	go func() {
		startErrCh <- slowMC.Start(8)
	}()
	<-openEntered
	slowMC.Abort()
	close(releaseOpen)
	if serr := <-startErrCh; !errors.Is(serr, context.Canceled) {
		t.Fatalf("Abort() during concurrent Start() must win with context.Canceled, got %v", serr)
	}
}

func TestStreamingPlayerClockAndChimeEchoSuppression(t *testing.T) {
	p, err := NewStreamingPlayer(media.DefaultPlaybackSampleRate, 1, 2*time.Second, 1)
	if err != nil {
		t.Fatalf("NewStreamingPlayer: %v", err)
	}
	defer p.Close()

	if err := p.PlayChime(media.ChimeListeningStart); err != nil {
		t.Fatalf("PlayChime: %v", err)
	}
	if !p.Clock().IsEchoSuppressed() {
		t.Fatal("PlayChime must engage PlaybackClock echo suppression window")
	}

	pcm := synthesizeSinePCM16(media.DefaultPlaybackSampleRate, 440, 300*time.Millisecond)
	if err := p.PushPCM16(1, pcm); err != nil {
		t.Fatalf("PushPCM16: %v", err)
	}
	if !p.Clock().IsAudible() {
		t.Fatal("PushPCM16 must mark PlaybackClock audible")
	}
	if err := p.Interrupt(2); err != nil {
		t.Fatalf("Interrupt(2): %v", err)
	}
	if snap := p.Clock().Snapshot(); snap.Epoch != 2 || snap.Speaking {
		t.Fatalf("expected PlaybackClock epoch=2 speaking=false after Interrupt, got %+v", snap)
	}
}
