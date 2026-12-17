package broker

import (
	"sync"
	"time"
)

// QuietPeriodConfig defines independent cooldown windows after physical human input
// (pointer movement, keyboard press, mouse click) before automation may resume.
type QuietPeriodConfig struct {
	Pointer  time.Duration
	Keyboard time.Duration
	Click    time.Duration
}

// DefaultQuietPeriodConfig returns conservative human-priority cooldowns.
func DefaultQuietPeriodConfig() QuietPeriodConfig {
	return QuietPeriodConfig{
		Pointer:  500 * time.Millisecond,
		Keyboard: 800 * time.Millisecond,
		Click:    800 * time.Millisecond,
	}
}

// QuietPeriodGuard tracks recent physical user activity to prevent fighting over the desktop.
// All timestamps preserve Go's monotonic clock reading so wall-clock jumps cannot bypass cooldowns.
type QuietPeriodGuard struct {
	mu           sync.RWMutex
	cfg          QuietPeriodConfig
	nowFn        func() time.Time
	lastPointer  time.Time
	lastKeyboard time.Time
	lastClick    time.Time
}

// NewQuietPeriodGuard initializes a guard with cfg using the monotonic system clock.
func NewQuietPeriodGuard(cfg QuietPeriodConfig) *QuietPeriodGuard {
	return &QuietPeriodGuard{
		cfg:   cfg,
		nowFn: time.Now,
	}
}

// NewQuietPeriodGuardWithClock initializes a guard with a custom clock (useful for deterministic tests).
func NewQuietPeriodGuardWithClock(cfg QuietPeriodConfig, nowFn func() time.Time) *QuietPeriodGuard {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &QuietPeriodGuard{
		cfg:   cfg,
		nowFn: nowFn,
	}
}

func (g *QuietPeriodGuard) RecordPointer() {
	g.mu.Lock()
	g.lastPointer = g.nowFn()
	g.mu.Unlock()
}

func (g *QuietPeriodGuard) RecordKeyboard() {
	g.mu.Lock()
	g.lastKeyboard = g.nowFn()
	g.mu.Unlock()
}

func (g *QuietPeriodGuard) RecordClick() {
	g.mu.Lock()
	g.lastClick = g.nowFn()
	g.mu.Unlock()
}

// Active reports whether any quiet period is still active and returns the remaining wait.
func (g *QuietPeriodGuard) Active() (bool, time.Duration) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	now := g.nowFn()
	var maxRem time.Duration
	check := func(ts time.Time, dur time.Duration) {
		if ts.IsZero() || dur <= 0 {
			return
		}
		elapsed := now.Sub(ts)
		if elapsed < 0 {
			// Guard defensively if an injected test clock moves backward.
			if dur > maxRem {
				maxRem = dur
			}
			return
		}
		if rem := dur - elapsed; rem > maxRem {
			maxRem = rem
		}
	}
	check(g.lastPointer, g.cfg.Pointer)
	check(g.lastKeyboard, g.cfg.Keyboard)
	check(g.lastClick, g.cfg.Click)
	return maxRem > 0, maxRem
}
