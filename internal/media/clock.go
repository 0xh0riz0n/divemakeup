package media

import (
	"sync"
	"time"
)

const (
	// DefaultMixerLatency matches MyGo audio.LatencyInteractive (~40ms output pre-mix).
	DefaultMixerLatency = 40 * time.Millisecond

	// DefaultEchoTailSuppression adds a conservative acoustic room-decay window after speaker
	// output finishes so hands-free EchoGate does not trigger false self-barge-in.
	DefaultEchoTailSuppression = 180 * time.Millisecond

	// PositionUnavailable instructs PlaybackClock.OnStop to fall back to monotonic wall-clock
	// elapsed time when a mixer position cannot be queried. A zero duration (0) is treated as
	// an authoritative "nothing heard yet" reading rather than falling back to wall time.
	PositionUnavailable time.Duration = -1
)

// PlaybackClockSnapshot is a PII-free monotonic snapshot of audible speaker state.
type PlaybackClockSnapshot struct {
	Epoch                 uint64
	Speaking              bool
	Audible               bool
	EchoSuppressed        bool
	QueuedDuration        time.Duration
	LastPlayedBeforeStop  time.Duration
	EstimatedAudibleUntil time.Time
	TailSuppressionUntil  time.Time
}

// PlaybackClock maintains independent audible timelines for streaming speech and UI cue chimes
// (Codex P0-09 & M1 §3.2), combining them via max() so interrupting speech never truncates a
// still-playing chime's suppression window and overlapping chimes do not stack serially onto speech.
type PlaybackClock struct {
	mu              sync.RWMutex
	nowFn           func() time.Time
	mixerLatency    time.Duration
	tailSuppression time.Duration

	epoch                uint64
	speaking             bool
	turnStartedAt        time.Time
	queuedDur            time.Duration
	speechAudibleUntil   time.Time
	speechTailUntil      time.Time
	chimeAudibleUntil    time.Time
	chimeTailUntil       time.Time
	lastPlayedBeforeStop time.Duration
}

// NewPlaybackClock creates a monotonic audible output clock starting at initialEpoch.
func NewPlaybackClock(initialEpoch uint64, mixerLatency, tailSuppression time.Duration, nowFn func() time.Time) *PlaybackClock {
	if mixerLatency <= 0 {
		mixerLatency = DefaultMixerLatency
	}
	if tailSuppression <= 0 {
		tailSuppression = DefaultEchoTailSuppression
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &PlaybackClock{
		nowFn:           nowFn,
		mixerLatency:    mixerLatency,
		tailSuppression: tailSuppression,
		epoch:           initialEpoch,
	}
}

// OnAudioQueued advances the speech audible deadline when frames for epoch are queued for playback.
// Stale-epoch calls (epoch == 0 || epoch != current) are ignored cleanly.
func (c *PlaybackClock) OnAudioQueued(epoch uint64, frames int, sampleRate int) {
	if epoch == 0 || frames <= 0 || sampleRate <= 0 {
		return
	}
	dur := time.Duration(int64(frames) * int64(time.Second) / int64(sampleRate))
	if dur <= 0 {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != c.epoch {
		return
	}
	now := c.nowFn()
	if !c.speaking {
		c.speaking = true
		c.turnStartedAt = now
	}
	c.queuedDur += dur

	base := now.Add(c.mixerLatency)
	if c.speechAudibleUntil.After(base) {
		base = c.speechAudibleUntil
	}
	c.speechAudibleUntil = base.Add(dur)
	c.speechTailUntil = c.speechAudibleUntil.Add(c.tailSuppression)
}

// OnChimePlayed updates the independent chime audible/echo-suppression timeline so UI cues
// overlap speech cleanly via max() without inflating speech duration or being cut by speech Stop().
func (c *PlaybackClock) OnChimePlayed(dur time.Duration) {
	if dur <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.nowFn()
	chimeEnd := now.Add(c.mixerLatency + dur)
	if chimeEnd.After(c.chimeAudibleUntil) {
		c.chimeAudibleUntil = chimeEnd
	}
	tail := chimeEnd.Add(c.tailSuppression)
	if tail.After(c.chimeTailUntil) {
		c.chimeTailUntil = tail
	}
}

// OnStop records heard playback duration, advances epoch monotonically, truncates ONLY the
// speech audible deadline to the hardware mixer tail, and leaves any active chime timeline intact.
// A mixerPosition >= 0 is authoritative (including 0 = unheard); pass PositionUnavailable (-1)
// to fall back to monotonic elapsed time clamped by queuedDur.
func (c *PlaybackClock) OnStop(newEpoch uint64, mixerPosition time.Duration) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.nowFn()
	var played time.Duration
	if mixerPosition >= 0 {
		played = mixerPosition
	} else if c.speaking && !c.turnStartedAt.IsZero() {
		elapsed := now.Sub(c.turnStartedAt)
		if elapsed > 0 {
			played = min(elapsed, c.queuedDur)
		}
	}
	if played < 0 {
		played = 0
	}
	if c.queuedDur > 0 && played > c.queuedDur {
		played = c.queuedDur
	}

	if newEpoch > c.epoch {
		c.epoch = newEpoch
	}
	c.lastPlayedBeforeStop = played
	wasSpeechAudible := c.speaking || now.Before(c.speechAudibleUntil)
	c.speaking = false
	c.turnStartedAt = time.Time{}
	c.queuedDur = 0

	if wasSpeechAudible {
		// Hardware mixer holds at most mixerLatency of already-mixed speech samples after Stop().
		stopAudible := now.Add(c.mixerLatency)
		if c.speechAudibleUntil.IsZero() || stopAudible.Before(c.speechAudibleUntil) {
			c.speechAudibleUntil = stopAudible
		}
		c.speechTailUntil = c.speechAudibleUntil.Add(c.tailSuppression)
	}
	return played
}

// OnNaturalEnd marks natural speech playback completion for epoch without truncating acoustic decay tail.
func (c *PlaybackClock) OnNaturalEnd(epoch uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != c.epoch {
		return
	}
	now := c.nowFn()
	c.speaking = false
	c.turnStartedAt = time.Time{}
	c.queuedDur = 0
	if c.speechAudibleUntil.After(now.Add(c.mixerLatency)) {
		c.speechAudibleUntil = now.Add(c.mixerLatency)
	}
	c.speechTailUntil = c.speechAudibleUntil.Add(c.tailSuppression)
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func (c *PlaybackClock) combinedDeadlinesLocked() (audibleUntil, tailUntil time.Time) {
	return maxTime(c.speechAudibleUntil, c.chimeAudibleUntil), maxTime(c.speechTailUntil, c.chimeTailUntil)
}

// IsAudible reports whether Dive Makeup audio (TTS or chime) is currently estimated to be audible.
func (c *PlaybackClock) IsAudible() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	audibleUntil, _ := c.combinedDeadlinesLocked()
	return !audibleUntil.IsZero() && c.nowFn().Before(audibleUntil)
}

// IsEchoSuppressed reports whether hands-free EchoGate should suppress mic energy as speaker tail.
func (c *PlaybackClock) IsEchoSuppressed() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, tailUntil := c.combinedDeadlinesLocked()
	return !tailUntil.IsZero() && c.nowFn().Before(tailUntil)
}

// LastPlayedBeforeStop returns the recorded heard duration from the most recent OnStop call.
func (c *PlaybackClock) LastPlayedBeforeStop() time.Duration {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.lastPlayedBeforeStop
}

// Snapshot returns a point-in-time non-PII view of the audible clock state.
func (c *PlaybackClock) Snapshot() PlaybackClockSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	now := c.nowFn()
	audibleUntil, tailUntil := c.combinedDeadlinesLocked()
	return PlaybackClockSnapshot{
		Epoch:                 c.epoch,
		Speaking:              c.speaking,
		Audible:               !audibleUntil.IsZero() && now.Before(audibleUntil),
		EchoSuppressed:        !tailUntil.IsZero() && now.Before(tailUntil),
		QueuedDuration:        c.queuedDur,
		LastPlayedBeforeStop:  c.lastPlayedBeforeStop,
		EstimatedAudibleUntil: audibleUntil,
		TailSuppressionUntil:  tailUntil,
	}
}
