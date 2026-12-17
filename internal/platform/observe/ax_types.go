package observe

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

var (
	// ErrAccessibilityNotGranted indicates OS Accessibility permission has not been granted yet (ADR-0005).
	ErrAccessibilityNotGranted = errors.New("observe: accessibility permission not granted")
	// ErrAXQueryTimeout indicates a target application failed to respond within the bounded AX timeout.
	ErrAXQueryTimeout = errors.New("observe: accessibility query timed out (target app unresponsive)")
	// ErrAXUnsupported indicates read-only accessibility snapshots are unavailable on this host OS.
	ErrAXUnsupported = errors.New("observe: accessibility snapshots unsupported on this OS")
)

// UIElement is a strictly read-only accessibility/UIA node snapshot.
// Password/secure fields are excluded and text values inside input fields are NEVER captured.
type UIElement struct {
	ID        string      `json:"id"`
	Role      string      `json:"role"`
	Name      string      `json:"name"`
	Bounds    domain.Rect `json:"bounds"`
	Enabled   bool        `json:"enabled"`
	Focused   bool        `json:"focused"`
	Sensitive bool        `json:"sensitive"`
}

// AXSnapshot bundles the bounded read-only UIElement list for one foreground application PID.
type AXSnapshot struct {
	PID        int
	CapturedAt time.Time
	Elements   []UIElement
	Truncated  bool
}

// BoundedAXRunner executes synchronous cross-process AX/UIA queries inside a strictly bounded
// discard-on-timeout semaphore so a hung third-party app NEVER freezes M1 voice/UI (Pi P1-7 / ADR-0005).
type BoundedAXRunner struct {
	sem     chan struct{}
	timeout time.Duration
	mu      sync.Mutex
	dropped int
}

// NewBoundedAXRunner creates a non-blocking AX query runner capped at maxConcurrent in-flight queries.
func NewBoundedAXRunner(maxConcurrent int, defaultTimeout time.Duration) *BoundedAXRunner {
	if maxConcurrent <= 0 {
		maxConcurrent = 2
	}
	if defaultTimeout <= 0 {
		defaultTimeout = 400 * time.Millisecond
	}
	return &BoundedAXRunner{
		sem:     make(chan struct{}, maxConcurrent),
		timeout: defaultTimeout,
	}
}

// Run invokes fn inside a bounded goroutine; if ctx or timeout fires first, Run immediately returns
// ErrAXQueryTimeout without waiting for a hung OS IPC thread to unwind.
func (r *BoundedAXRunner) Run(ctx context.Context, fn func() (AXSnapshot, error)) (AXSnapshot, error) {
	select {
	case r.sem <- struct{}{}:
	default:
		r.mu.Lock()
		r.dropped++
		r.mu.Unlock()
		return AXSnapshot{}, ErrAXQueryTimeout
	}

	type res struct {
		snap AXSnapshot
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		defer func() { <-r.sem }()
		s, err := fn()
		ch <- res{snap: s, err: err}
	}()

	timer := time.NewTimer(r.timeout)
	defer timer.Stop()
	select {
	case out := <-ch:
		return out.snap, out.err
	case <-timer.C:
		r.mu.Lock()
		r.dropped++
		r.mu.Unlock()
		return AXSnapshot{}, ErrAXQueryTimeout
	case <-ctx.Done():
		r.mu.Lock()
		r.dropped++
		r.mu.Unlock()
		return AXSnapshot{}, ctx.Err()
	}
}

// DroppedCount returns the number of timed-out/saturated AX queries discarded fail-safe.
func (r *BoundedAXRunner) DroppedCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dropped
}
