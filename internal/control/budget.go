package control

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

var (
	// ErrBudgetExhausted indicates that a session exceeded its hard resource or cost limit.
	// Callers MUST stop new paid requests and NEVER silently switch to another cloud provider.
	ErrBudgetExhausted = errors.New("control: session budget exhausted")

	// ErrInvalidBudgetDelta indicates negative, NaN, or infinite usage input.
	ErrInvalidBudgetDelta = errors.New("control: invalid negative or non-finite budget delta")

	// ErrReservationNotFound indicates a commit attempted on a missing, released, or already settled reservation.
	ErrReservationNotFound = errors.New("control: reservation not active or already settled")

	// ErrInvalidResponseID indicates an empty response ID was passed to idempotent response accounting.
	ErrInvalidResponseID = errors.New("control: non-empty response_id is required")
)

// BudgetLimits defines multi-dimensional limits separated into three distinct boundaries
// (Codex P1-06 & Decision 7):
//  1. ProviderContextWindow: sliding context window limits (when SlidingContextWindow=true,
//     crossing triggers ContextWindowWarning for pruning/compression rather than killing the session).
//  2. ConnectionLifetime: MaxConnectionDuration triggers graceful transport rotation without
//     resetting total session spend or duration.
//  3. UserSpendingBudget: SoftCostWarningUSD (advisory alert) and MaxEstimatedCostUSD (hard stop),
//     plus hard MaxSessionDuration.
type BudgetLimits struct {
	MaxInputTokens        int64
	MaxOutputTokens       int64
	MaxAudioHistorySecs   float64
	MaxVideoHistorySecs   float64
	MaxImageFrames        int64
	SlidingContextWindow  bool // When true, provider context window thresholds warn instead of terminating session.
	MaxSessionDuration    time.Duration
	MaxConnectionDuration time.Duration
	SoftCostWarningUSD    float64 // Advisory warning threshold; does not terminate session.
	MaxEstimatedCostUSD   float64 // Hard user spending ceiling (0 = unlimited with warning only).
}

// DefaultQwenLimits returns provider-aligned defaults for Qwen3.8-Omni-Flash-Realtime.
func DefaultQwenLimits() BudgetLimits {
	return BudgetLimits{
		MaxInputTokens:        196608,
		MaxOutputTokens:       65536,
		MaxAudioHistorySecs:   600,
		MaxVideoHistorySecs:   240,
		MaxImageFrames:        1200,
		SlidingContextWindow:  true,
		MaxSessionDuration:    120 * time.Minute,
		MaxConnectionDuration: 120 * time.Minute,
		SoftCostWarningUSD:    1.0,
		MaxEstimatedCostUSD:   5.0,
	}
}

// DefaultGeminiLiveLimits returns provider-aligned defaults for Gemini 4 Live
// (131,072-token documented input context limit and 10-minute connection rotation window).
func DefaultGeminiLiveLimits() BudgetLimits {
	return BudgetLimits{
		MaxInputTokens:        131072,
		MaxOutputTokens:       65536,
		MaxAudioHistorySecs:   900,
		MaxVideoHistorySecs:   120, // Uncompressed ~2min; ContextWindowCompression extends session.
		MaxImageFrames:        600,
		SlidingContextWindow:  true,
		MaxSessionDuration:    60 * time.Minute,
		MaxConnectionDuration: 10 * time.Minute, // Rotate before GoAway.
		SoftCostWarningUSD:    1.0,
		MaxEstimatedCostUSD:   5.0,
	}
}

// BudgetUsage is a thread-safe snapshot of consumed and currently reserved resources
// cleanly separated across ProviderContextWindow, ConnectionLifetime, and UserSpendingBudget.
type BudgetUsage struct {
	InputTokens          int64
	OutputTokens         int64
	ReservedInputTokens  int64
	ReservedOutTokens    int64
	AudioHistorySecs     float64
	VideoHistorySecs     float64
	ImageFrames          int64
	EstimatedCostUSD     float64
	ReservedCostUSD      float64
	ConfirmedCostUSD     float64
	SessionElapsed       time.Duration
	ConnectionElapsed    time.Duration
	ConnectionRotations  uint64
	ContextWindowWarning bool
	ContextWarningReason string
	SoftCostWarning      bool
	Exhausted            bool
	ExhaustReason        string
}

// Reservation represents an atomic pre-flight budget hold for one in-flight paid request.
type Reservation struct {
	id        uint64
	inTokens  int64
	outTokens int64
	costUSD   float64
}

// maxTrackedResponseIDs caps deduplication memory while retaining every response ID across
// realistic multi-hour interactive sessions (65k responses >> typical 100-500 turn session).
const maxTrackedResponseIDs = 65536

// SessionBudget enforces hard session limits using monotonic clock readings, atomic pre-flight
// reservations, and ResponseID-idempotent accounting that persists across connection rotations.
type SessionBudget struct {
	mu                  sync.RWMutex
	limits              BudgetLimits
	startedAt           time.Time
	connectionStartedAt time.Time
	nowFn               func() time.Time
	usage               BudgetUsage
	nextResID           uint64
	activeReservations  map[uint64]Reservation
	seenResponseIDs     map[string]struct{}
	seenResponseOrder   []string
}

// NewSessionBudget creates a session budget tracker using the monotonic system clock.
func NewSessionBudget(limits BudgetLimits) *SessionBudget {
	return NewSessionBudgetWithClock(limits, time.Now)
}

// NewSessionBudgetWithClock creates a session budget tracker with an injected clock.
func NewSessionBudgetWithClock(limits BudgetLimits, nowFn func() time.Time) *SessionBudget {
	if nowFn == nil {
		nowFn = time.Now
	}
	start := nowFn()
	return &SessionBudget{
		limits:              limits,
		startedAt:           start,
		connectionStartedAt: start,
		nowFn:               nowFn,
		activeReservations:  make(map[uint64]Reservation),
		seenResponseIDs:     make(map[string]struct{}),
		seenResponseOrder:   make([]string, 0, 64),
	}
}

// AllowPaidRequest checks whether a new paid inference request is allowed under current limits.
func (b *SessionBudget) AllowPaidRequest() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refreshElapsedLocked()
	if b.usage.Exhausted {
		return fmt.Errorf("%w: %s", ErrBudgetExhausted, b.usage.ExhaustReason)
	}
	return nil
}

// Reserve atomically checks limits and reserves worst-case tokens and cost for an in-flight request,
// preventing concurrent callers from simultaneously slipping past the ceiling.
func (b *SessionBudget) Reserve(estInTokens, estOutTokens int64, estCostUSD float64) (Reservation, error) {
	if estInTokens < 0 || estOutTokens < 0 || !finiteNonNeg(estCostUSD) {
		return Reservation{}, ErrInvalidBudgetDelta
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.refreshElapsedLocked()
	if b.usage.Exhausted {
		return Reservation{}, fmt.Errorf("%w: %s", ErrBudgetExhausted, b.usage.ExhaustReason)
	}

	totIn, ok := addInt64Checked(b.usage.InputTokens, b.usage.ReservedInputTokens)
	if !ok {
		return Reservation{}, ErrBudgetExhausted
	}
	totIn, ok = addInt64Checked(totIn, estInTokens)
	if !ok || (!b.limits.SlidingContextWindow && b.limits.MaxInputTokens > 0 && totIn > b.limits.MaxInputTokens) {
		return Reservation{}, fmt.Errorf("%w: input token reservation exceeds limit", ErrBudgetExhausted)
	}

	totOut, ok := addInt64Checked(b.usage.OutputTokens, b.usage.ReservedOutTokens)
	if !ok {
		return Reservation{}, ErrBudgetExhausted
	}
	totOut, ok = addInt64Checked(totOut, estOutTokens)
	if !ok || (!b.limits.SlidingContextWindow && b.limits.MaxOutputTokens > 0 && totOut > b.limits.MaxOutputTokens) {
		return Reservation{}, fmt.Errorf("%w: output token reservation exceeds limit", ErrBudgetExhausted)
	}

	totCost := b.usage.EstimatedCostUSD + b.usage.ReservedCostUSD + estCostUSD
	if !finiteNonNeg(totCost) || (b.limits.MaxEstimatedCostUSD > 0 && totCost > b.limits.MaxEstimatedCostUSD) {
		return Reservation{}, fmt.Errorf("%w: cost reservation exceeds limit", ErrBudgetExhausted)
	}

	b.nextResID++
	res := Reservation{
		id:        b.nextResID,
		inTokens:  estInTokens,
		outTokens: estOutTokens,
		costUSD:   estCostUSD,
	}
	b.activeReservations[res.id] = res
	b.usage.ReservedInputTokens += estInTokens
	b.usage.ReservedOutTokens += estOutTokens
	b.usage.ReservedCostUSD += estCostUSD
	return res, nil
}

// ReleaseReservation releases an unused reservation (e.g., if a request fails before billing).
func (b *SessionBudget) ReleaseReservation(r Reservation) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.removeReservationLocked(r.id)
}

// CommitReservation atomically settles a live reservation with actual usage.
// Committing a missing, already released, or already committed reservation returns
// ErrReservationNotFound without double-recording usage.
func (b *SessionBudget) CommitReservation(r Reservation, actualIn, actualOut int64, actualCostUSD float64) error {
	if actualIn < 0 || actualOut < 0 || !finiteNonNeg(actualCostUSD) {
		return ErrInvalidBudgetDelta
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.removeReservationLocked(r.id) {
		return ErrReservationNotFound
	}
	return b.recordTokensLocked(actualIn, actualOut, actualCostUSD, false)
}

// CommitReservationForResponse atomically settles a live pre-flight reservation against an
// idempotent provider responseID under one lock so Commit + response.done can NEVER double-charge.
func (b *SessionBudget) CommitReservationForResponse(r Reservation, responseID string, actualIn, actualOut int64, confirmedCostUSD float64) (applied bool, err error) {
	if responseID == "" {
		return false, ErrInvalidResponseID
	}
	if actualIn < 0 || actualOut < 0 || !finiteNonNeg(confirmedCostUSD) {
		return false, ErrInvalidBudgetDelta
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, dup := b.seenResponseIDs[responseID]; dup {
		b.removeReservationLocked(r.id)
		return false, nil
	}
	if !b.removeReservationLocked(r.id) {
		return false, ErrReservationNotFound
	}
	b.trackResponseIDLocked(responseID)
	return true, b.recordTokensLocked(actualIn, actualOut, confirmedCostUSD, true)
}

// SettlePartialReservation records an incremental mid-turn usage receipt idempotently while
// preserving the remaining unconsumed worst-case exposure in activeReservations[r.id] until
// the turn reaches final settlement (Codex M1 Step 5 P0-03).
func (b *SessionBudget) SettlePartialReservation(r Reservation, responseID string, actualIn, actualOut int64, confirmedCostUSD float64) (applied bool, err error) {
	if responseID == "" {
		return false, ErrInvalidResponseID
	}
	if actualIn < 0 || actualOut < 0 || !finiteNonNeg(confirmedCostUSD) {
		return false, ErrInvalidBudgetDelta
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, dup := b.seenResponseIDs[responseID]; dup {
		return false, nil
	}
	b.trackResponseIDLocked(responseID)
	if live, ok := b.activeReservations[r.id]; ok {
		decIn := min(live.inTokens, actualIn)
		decOut := min(live.outTokens, actualOut)
		decCost := math.Min(live.costUSD, confirmedCostUSD)
		live.inTokens -= decIn
		live.outTokens -= decOut
		live.costUSD -= decCost
		if live.costUSD < 0 {
			live.costUSD = 0
		}
		b.activeReservations[r.id] = live
		b.usage.ReservedInputTokens -= decIn
		if b.usage.ReservedInputTokens < 0 {
			b.usage.ReservedInputTokens = 0
		}
		b.usage.ReservedOutTokens -= decOut
		if b.usage.ReservedOutTokens < 0 {
			b.usage.ReservedOutTokens = 0
		}
		b.usage.ReservedCostUSD -= decCost
		if b.usage.ReservedCostUSD < 0 {
			b.usage.ReservedCostUSD = 0
		}
	}
	return true, b.recordTokensLocked(actualIn, actualOut, confirmedCostUSD, true)
}

// RecordTokens adds confirmed or estimated token usage and updates exhaustion state.
func (b *SessionBudget) RecordTokens(inTokens, outTokens int64, estCostUSD float64) error {
	if inTokens < 0 || outTokens < 0 || !finiteNonNeg(estCostUSD) {
		return ErrInvalidBudgetDelta
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.recordTokensLocked(inTokens, outTokens, estCostUSD, false)
}

// RecordResponseUsage records billed usage for a non-empty provider responseID idempotently so
// duplicate response.done deliveries across reconnects/retries can NEVER double-charge the
// user's spending budget. Returns applied=false (nil err) when responseID was already recorded.
func (b *SessionBudget) RecordResponseUsage(responseID string, inTokens, outTokens int64, confirmedCostUSD float64) (applied bool, err error) {
	if responseID == "" {
		return false, ErrInvalidResponseID
	}
	if inTokens < 0 || outTokens < 0 || !finiteNonNeg(confirmedCostUSD) {
		return false, ErrInvalidBudgetDelta
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	if _, dup := b.seenResponseIDs[responseID]; dup {
		return false, nil
	}
	b.trackResponseIDLocked(responseID)
	return true, b.recordTokensLocked(inTokens, outTokens, confirmedCostUSD, true)
}

func (b *SessionBudget) trackResponseIDLocked(responseID string) {
	if len(b.seenResponseOrder) >= maxTrackedResponseIDs {
		evict := b.seenResponseOrder[0]
		b.seenResponseOrder[0] = ""
		b.seenResponseOrder = b.seenResponseOrder[1:]
		delete(b.seenResponseIDs, evict)
	}
	b.seenResponseIDs[responseID] = struct{}{}
	b.seenResponseOrder = append(b.seenResponseOrder, responseID)
}

func (b *SessionBudget) recordTokensLocked(inTokens, outTokens int64, costUSD float64, confirmed bool) error {
	nextIn, ok := addInt64Checked(b.usage.InputTokens, inTokens)
	if !ok {
		b.usage.Exhausted = true
		b.usage.ExhaustReason = "input token counter overflow"
		return fmt.Errorf("%w: %s", ErrBudgetExhausted, b.usage.ExhaustReason)
	}
	nextOut, ok := addInt64Checked(b.usage.OutputTokens, outTokens)
	if !ok {
		b.usage.Exhausted = true
		b.usage.ExhaustReason = "output token counter overflow"
		return fmt.Errorf("%w: %s", ErrBudgetExhausted, b.usage.ExhaustReason)
	}
	nextCost := b.usage.EstimatedCostUSD + costUSD
	if !finiteNonNeg(nextCost) {
		b.usage.Exhausted = true
		b.usage.ExhaustReason = "estimated cost overflow"
		return fmt.Errorf("%w: %s", ErrBudgetExhausted, b.usage.ExhaustReason)
	}
	nextConfirmed := b.usage.ConfirmedCostUSD
	if confirmed {
		nextConfirmed += costUSD
		if !finiteNonNeg(nextConfirmed) {
			b.usage.Exhausted = true
			b.usage.ExhaustReason = "confirmed cost overflow"
			return fmt.Errorf("%w: %s", ErrBudgetExhausted, b.usage.ExhaustReason)
		}
	}

	b.usage.InputTokens = nextIn
	b.usage.OutputTokens = nextOut
	b.usage.EstimatedCostUSD = nextCost
	b.usage.ConfirmedCostUSD = nextConfirmed
	b.refreshElapsedLocked()
	if b.usage.Exhausted {
		return fmt.Errorf("%w: %s", ErrBudgetExhausted, b.usage.ExhaustReason)
	}
	return nil
}

// RecordMedia records uploaded audio/video history duration and image count.
func (b *SessionBudget) RecordMedia(audioSecs, videoSecs float64, frames int64) error {
	if !finiteNonNeg(audioSecs) || !finiteNonNeg(videoSecs) || frames < 0 {
		return ErrInvalidBudgetDelta
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	nextFrames, ok := addInt64Checked(b.usage.ImageFrames, frames)
	if !ok {
		b.usage.Exhausted = true
		b.usage.ExhaustReason = "image frame counter overflow"
		return fmt.Errorf("%w: %s", ErrBudgetExhausted, b.usage.ExhaustReason)
	}
	nextAudio := b.usage.AudioHistorySecs + audioSecs
	nextVideo := b.usage.VideoHistorySecs + videoSecs
	if !finiteNonNeg(nextAudio) || !finiteNonNeg(nextVideo) {
		b.usage.Exhausted = true
		b.usage.ExhaustReason = "media duration overflow"
		return fmt.Errorf("%w: %s", ErrBudgetExhausted, b.usage.ExhaustReason)
	}

	b.usage.AudioHistorySecs = nextAudio
	b.usage.VideoHistorySecs = nextVideo
	b.usage.ImageFrames = nextFrames
	b.refreshElapsedLocked()
	if b.usage.Exhausted {
		return fmt.Errorf("%w: %s", ErrBudgetExhausted, b.usage.ExhaustReason)
	}
	return nil
}

// MarkConnectionRotated resets ONLY the transport connection lifetime clock after a successful
// reconnect while strictly preserving cumulative session duration, spending totals, and
// ResponseID deduplication history.
func (b *SessionBudget) MarkConnectionRotated() {
	b.mu.Lock()
	b.connectionStartedAt = b.nowFn()
	b.usage.ConnectionElapsed = 0
	b.usage.ConnectionRotations++
	b.mu.Unlock()
}

// NeedsConnectionRotation reports whether the current transport connection approaches its hard lifetime.
func (b *SessionBudget) NeedsConnectionRotation(leadTime time.Duration) bool {
	if leadTime < 0 {
		leadTime = 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.limits.MaxConnectionDuration <= 0 {
		return false
	}
	elapsed := b.nowFn().Sub(b.connectionStartedAt)
	if elapsed < 0 {
		return false
	}
	return elapsed >= b.limits.MaxConnectionDuration-leadTime
}

// Snapshot returns the current usage state.
func (b *SessionBudget) Snapshot() BudgetUsage {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refreshElapsedLocked()
	return b.usage
}

func (b *SessionBudget) removeReservationLocked(id uint64) bool {
	res, ok := b.activeReservations[id]
	if !ok {
		return false
	}
	delete(b.activeReservations, id)
	b.usage.ReservedInputTokens -= res.inTokens
	b.usage.ReservedOutTokens -= res.outTokens
	b.usage.ReservedCostUSD -= res.costUSD
	if b.usage.ReservedInputTokens < 0 {
		b.usage.ReservedInputTokens = 0
	}
	if b.usage.ReservedOutTokens < 0 {
		b.usage.ReservedOutTokens = 0
	}
	if b.usage.ReservedCostUSD < 0 {
		b.usage.ReservedCostUSD = 0
	}
	return true
}

func (b *SessionBudget) refreshElapsedLocked() {
	now := b.nowFn()
	if d := now.Sub(b.startedAt); d >= 0 {
		b.usage.SessionElapsed = d
	}
	if d := now.Sub(b.connectionStartedAt); d >= 0 {
		b.usage.ConnectionElapsed = d
	}
	b.evaluateLocked()
}

func (b *SessionBudget) evaluateLocked() {
	// Advisory spending warning (does not terminate session).
	if b.limits.SoftCostWarningUSD > 0 && b.usage.EstimatedCostUSD >= b.limits.SoftCostWarningUSD {
		b.usage.SoftCostWarning = true
	}

	// Sliding provider context window checks warn instead of terminating when SlidingContextWindow is true.
	if b.limits.SlidingContextWindow {
		switch {
		case b.limits.MaxInputTokens > 0 && b.usage.InputTokens > b.limits.MaxInputTokens:
			b.usage.ContextWindowWarning = true
			b.usage.ContextWarningReason = "provider input context window threshold reached"
		case b.limits.MaxOutputTokens > 0 && b.usage.OutputTokens > b.limits.MaxOutputTokens:
			b.usage.ContextWindowWarning = true
			b.usage.ContextWarningReason = "provider output context window threshold reached"
		case b.limits.MaxAudioHistorySecs > 0 && b.usage.AudioHistorySecs > b.limits.MaxAudioHistorySecs:
			b.usage.ContextWindowWarning = true
			b.usage.ContextWarningReason = "provider audio history window threshold reached"
		case b.limits.MaxVideoHistorySecs > 0 && b.usage.VideoHistorySecs > b.limits.MaxVideoHistorySecs:
			b.usage.ContextWindowWarning = true
			b.usage.ContextWarningReason = "provider video history window threshold reached"
		case b.limits.MaxImageFrames > 0 && b.usage.ImageFrames > b.limits.MaxImageFrames:
			b.usage.ContextWindowWarning = true
			b.usage.ContextWarningReason = "provider image history window threshold reached"
		}
	}

	if b.usage.Exhausted {
		return
	}
	if !b.limits.SlidingContextWindow {
		switch {
		case b.limits.MaxInputTokens > 0 && b.usage.InputTokens > b.limits.MaxInputTokens:
			b.usage.Exhausted = true
			b.usage.ExhaustReason = "input token ceiling exceeded"
			return
		case b.limits.MaxOutputTokens > 0 && b.usage.OutputTokens > b.limits.MaxOutputTokens:
			b.usage.Exhausted = true
			b.usage.ExhaustReason = "output token ceiling exceeded"
			return
		case b.limits.MaxAudioHistorySecs > 0 && b.usage.AudioHistorySecs > b.limits.MaxAudioHistorySecs:
			b.usage.Exhausted = true
			b.usage.ExhaustReason = "audio history duration ceiling exceeded"
			return
		case b.limits.MaxVideoHistorySecs > 0 && b.usage.VideoHistorySecs > b.limits.MaxVideoHistorySecs:
			b.usage.Exhausted = true
			b.usage.ExhaustReason = "video history duration ceiling exceeded"
			return
		case b.limits.MaxImageFrames > 0 && b.usage.ImageFrames > b.limits.MaxImageFrames:
			b.usage.Exhausted = true
			b.usage.ExhaustReason = "image frame count ceiling exceeded"
			return
		}
	}
	switch {
	case b.limits.MaxSessionDuration > 0 && b.usage.SessionElapsed >= b.limits.MaxSessionDuration:
		b.usage.Exhausted = true
		b.usage.ExhaustReason = "session duration ceiling reached"
	case b.limits.MaxEstimatedCostUSD > 0 && b.usage.EstimatedCostUSD >= b.limits.MaxEstimatedCostUSD:
		b.usage.Exhausted = true
		b.usage.ExhaustReason = "estimated cost ceiling reached"
	}
}

func finiteNonNeg(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

func addInt64Checked(cur, delta int64) (int64, bool) {
	if delta < 0 || cur < 0 {
		return 0, false
	}
	if delta > math.MaxInt64-cur {
		return 0, false
	}
	return cur + delta, true
}
