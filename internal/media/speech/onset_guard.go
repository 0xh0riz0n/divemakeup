package speech

import (
	"strings"
	"sync"
	"time"
)

// DefaultOnsetWatchdog is the hard upper bound for an acoustic onset queue pre-lock so a transient
// audio glitch can never permanently deadlock action dispatch (Valen-Team duplex pattern).
const DefaultOnsetWatchdog = 3 * time.Second

// OnsetGuard pre-locks queued automation/reply execution the instant user voice energy starts,
// carrying a monotonic lock token through intent adjudication and auto-expiring after Watchdog.
type OnsetGuard struct {
	mu       sync.Mutex
	locked   bool
	token    uint64
	lockedAt time.Time
	watchdog time.Duration
	nowFn    func() time.Time
}

// NewOnsetGuard constructs an OnsetGuard with a bounded watchdog duration (default 3s).
func NewOnsetGuard(watchdog time.Duration) *OnsetGuard {
	if watchdog <= 0 {
		watchdog = DefaultOnsetWatchdog
	}
	return &OnsetGuard{
		watchdog: watchdog,
		nowFn:    time.Now,
	}
}

// AcquireOnset engages or refreshes the acoustic onset pre-lock and returns its token.
func (g *OnsetGuard) AcquireOnset() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.token++
	g.locked = true
	g.lockedAt = g.nowFn()
	return g.token
}

// Release releases the pre-lock iff token matches the active lock (stale releases are no-ops).
func (g *OnsetGuard) Release(token uint64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.locked || g.token != token {
		return false
	}
	g.locked = false
	return true
}

// ForceClear unconditionally unlocks (used on session Stop/Reset).
func (g *OnsetGuard) ForceClear() {
	g.mu.Lock()
	g.locked = false
	g.mu.Unlock()
}

// IsLocked reports whether queued actions should hold pending acoustic adjudication,
// automatically expiring after the watchdog interval.
func (g *OnsetGuard) IsLocked() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.locked {
		return false
	}
	if g.nowFn().Sub(g.lockedAt) >= g.watchdog {
		g.locked = false
		return false
	}
	return true
}

var zhRevisionCues = []string{
	"不对", "不是", "改成", "换个", "换成", "等一下", "等会", "先别", "别点", "算了", "重新", "说错了",
}

var enRevisionCues = []string{
	"actually", "wait", "never mind", "nevermind", "scratch that", "no wait", "i meant", "change that", "instead", "hold on",
}

// ContainsRevisionCue reports whether partial transcript text ends with or signals a bilingual
// mid-utterance self-correction, instructing VAD/endpointing to extend the silence window rather
// than committing a half-revised instruction (Valen-Team voice-flow pattern).
func ContainsRevisionCue(partialTranscript string) bool {
	s := strings.TrimSpace(partialTranscript)
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	for _, cue := range zhRevisionCues {
		if strings.Contains(s, cue) {
			return true
		}
	}
	for _, cue := range enRevisionCues {
		if strings.Contains(lower, cue) {
			return true
		}
	}
	return false
}

// EffectiveSilenceDeadline extends baseSilence when the partial transcript contains a revision cue.
func EffectiveSilenceDeadline(baseSilence time.Duration, partialTranscript string) time.Duration {
	if baseSilence <= 0 {
		baseSilence = 320 * time.Millisecond
	}
	if ContainsRevisionCue(partialTranscript) {
		ext := baseSilence * 2
		if ext < 750*time.Millisecond {
			ext = 750 * time.Millisecond
		}
		if ext > 1800*time.Millisecond {
			ext = 1800 * time.Millisecond
		}
		return ext
	}
	return baseSilence
}
