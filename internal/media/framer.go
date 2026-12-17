package media

import (
	"encoding/binary"
	"math"
	"time"
)

const (
	// DefaultFrameDuration is the canonical 20ms audio packet cadence expected by realtime voice APIs
	// (640 bytes @ 16 kHz mono PCM16, 960 bytes @ 24 kHz mono PCM16).
	DefaultFrameDuration = 20 * time.Millisecond
)

// Float32ToPCM16LE converts normalized float32 samples in [-1, 1] to signed 16-bit little-endian
// PCM bytes in dst (must have len(dst) >= len(src)*2). Non-finite NaN/Inf values clamp safely to 0/±1.
func Float32ToPCM16LE(dst []byte, src []float32) int {
	n := min(len(src), len(dst)/2)
	for i := 0; i < n; i++ {
		v := float64(src[i])
		var s int16
		switch {
		case math.IsNaN(v):
			s = 0
		case v >= 1.0:
			s = 32767
		case v <= -1.0:
			s = -32768
		default:
			scaled := math.Round(v * 32767.0)
			if scaled > 32767 {
				scaled = 32767
			} else if scaled < -32768 {
				scaled = -32768
			}
			s = int16(scaled)
		}
		binary.LittleEndian.PutUint16(dst[i*2:i*2+2], uint16(s))
	}
	return n * 2
}

// PCMFramer accumulates arbitrary-sized microphone chunks (float32 or PCM16LE) and emits exact
// fixed-size PCM16LE frames (default 20ms: 640B @ 16kHz mono, 960B @ 24kHz mono).
// Not internally synchronized; owned by a single capture pipeline or protected by caller mutex.
type PCMFramer struct {
	sampleRate   int
	channels     int
	frameDur     time.Duration
	frameBytes   int
	pending      []byte
	scratchBytes []byte
}

// NewPCMFramer constructs a fixed-cadence PCM16LE framer.
func NewPCMFramer(sampleRate, channels int, frameDur time.Duration) (*PCMFramer, error) {
	if sampleRate < 8000 || sampleRate > 192000 || (channels != 1 && channels != 2) {
		return nil, ErrInvalidAudioConfig
	}
	if frameDur <= 0 {
		frameDur = DefaultFrameDuration
	}
	framesPerPacket := int((int64(sampleRate) * int64(frameDur)) / int64(time.Second))
	if framesPerPacket <= 0 {
		return nil, ErrInvalidAudioConfig
	}
	frameBytes := framesPerPacket * channels * 2
	return &PCMFramer{
		sampleRate:   sampleRate,
		channels:     channels,
		frameDur:     frameDur,
		frameBytes:   frameBytes,
		pending:      make([]byte, 0, frameBytes*2),
		scratchBytes: make([]byte, 0, frameBytes*2),
	}, nil
}

// SampleRate returns the configured sample rate in Hz.
func (f *PCMFramer) SampleRate() int { return f.sampleRate }

// Channels returns the configured channel count (1 or 2).
func (f *PCMFramer) Channels() int { return f.channels }

// FrameBytes returns the exact emitted byte size per packet (e.g. 640 @ 16kHz mono 20ms).
func (f *PCMFramer) FrameBytes() int { return f.frameBytes }

// FrameDuration returns the exact duration of one emitted packet.
func (f *PCMFramer) FrameDuration() time.Duration { return f.frameDur }

// PendingBytes returns how many partial bytes are buffered waiting to form the next full packet.
func (f *PCMFramer) PendingBytes() int { return len(f.pending) }

// Reset discards any partial buffered audio (called on Stop / Abort / epoch revocation).
func (f *PCMFramer) Reset() {
	clear(f.pending)
	f.pending = f.pending[:0]
}

// PushFloat32 converts src float32 samples into PCM16LE (copying immediately so caller buffers
// such as audiocapture.OnSamples can be safely reused) and invokes emit for each complete packet.
// Each slice passed to emit is freshly owned and safe for async channel delivery.
func (f *PCMFramer) PushFloat32(src []float32, emit func(frame []byte)) {
	if len(src) == 0 {
		return
	}
	need := len(src) * 2
	if cap(f.scratchBytes) < need {
		f.scratchBytes = make([]byte, need)
	}
	raw := f.scratchBytes[:need]
	Float32ToPCM16LE(raw, src)
	f.PushPCM16(raw, emit)
}

// PushPCM16 appends raw PCM16LE bytes and invokes emit for every complete fixed-size frame.
func (f *PCMFramer) PushPCM16(pcm16 []byte, emit func(frame []byte)) {
	if len(pcm16) == 0 {
		return
	}
	f.pending = append(f.pending, pcm16...)
	for len(f.pending) >= f.frameBytes {
		pkt := make([]byte, f.frameBytes)
		copy(pkt, f.pending[:f.frameBytes])
		remaining := copy(f.pending, f.pending[f.frameBytes:])
		clear(f.pending[remaining:])
		f.pending = f.pending[:remaining]
		if emit != nil {
			emit(pkt)
		}
	}
}

// FlushPadded pads any remaining partial tail with silence zeros to complete one exact frame
// (used on normal PTT release so final syllables are never truncated), then resets pending state.
// Returns nil if no partial bytes are buffered.
func (f *PCMFramer) FlushPadded() []byte {
	if len(f.pending) == 0 {
		return nil
	}
	pkt := make([]byte, f.frameBytes)
	copy(pkt, f.pending)
	clear(f.pending)
	f.pending = f.pending[:0]
	return pkt
}
