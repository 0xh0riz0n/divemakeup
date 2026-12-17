package mcpserver

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// ObservationTokenTTL bounds single-use observe-before-act UUID tokens to 30 seconds.
	ObservationTokenTTL = 30 * time.Second
	// MaxActiveObservationTokens caps in-memory observation tokens to prevent unbounded DoS growth (Pi P2-1).
	MaxActiveObservationTokens = 1024
	// MinLoopbackBearerBytes enforces >= 32 bytes of high-entropy auth material for optional HTTP MCP.
	MinLoopbackBearerBytes = 32
	// MaxLoopbackHTTPBodyBytes bounds optional HTTP MCP request bodies to 1 MiB.
	MaxLoopbackHTTPBodyBytes = 1 << 20
)

var (
	// ErrObservationUnknown fails closed when an MCP action references an unissued observation UUID.
	ErrObservationUnknown = errors.New("mcpserver: unknown observation token (observe-first required)")
	// ErrObservationAlreadyUsed forbids replaying a single-use observation UUID across multiple actions.
	ErrObservationAlreadyUsed = errors.New("mcpserver: observation token already consumed (fresh observation required)")
	// ErrObservationExpired rejects observation UUIDs older than 30s.
	ErrObservationExpired = errors.New("mcpserver: observation token expired (>30s TTL)")
	// ErrObservationEnvelopeStale rejects optimistic-lock mismatches on Epoch/DisplayRevision/TargetRevision.
	ErrObservationEnvelopeStale = errors.New("mcpserver: observation envelope stale (epoch or geometry revision changed)")
	// ErrObservationCapacityExceeded fails closed when active observation token table reaches MaxActiveObservationTokens.
	ErrObservationCapacityExceeded = errors.New("mcpserver: active observation token capacity exceeded (fail-closed)")
	// ErrNonLoopbackBind rejects any non-127.0.0.1 bind address or invalid port for optional HTTP MCP fail-closed.
	ErrNonLoopbackBind = errors.New("mcpserver: optional HTTP MCP MUST bind strictly to 127.0.0.1 with valid port")
	// ErrWeakBearerToken rejects Bearer tokens shorter than 32 bytes.
	ErrWeakBearerToken = errors.New("mcpserver: HTTP MCP bearer token must be >= 32 bytes")
)

// ObservationEnvelope binds a single-use observation token to exact epoch & geometry revisions.
type ObservationEnvelope struct {
	Epoch           uint64 `json:"epoch"`
	DisplayRevision uint64 `json:"display_revision"`
	TargetRevision  uint64 `json:"target_revision"`
}

type issuedObservation struct {
	id       string
	env      ObservationEnvelope
	issuedAt time.Time
	consumed bool
}

// ObserveFirstGuard enforces 30-second single-use observation UUIDs + Envelope optimistic locking
// with strict capacity bounds so external MCP agents cannot act blindly or exhaust memory.
type ObserveFirstGuard struct {
	mu      sync.Mutex
	ttl     time.Duration
	maxSize int
	nowFn   func() time.Time
	tokens  map[string]*issuedObservation
}

// NewObserveFirstGuard constructs a bounded 30s single-use observation guard.
func NewObserveFirstGuard(ttl time.Duration, nowFn func() time.Time) *ObserveFirstGuard {
	if ttl <= 0 {
		ttl = ObservationTokenTTL
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &ObserveFirstGuard{
		ttl:     ttl,
		maxSize: MaxActiveObservationTokens,
		nowFn:   nowFn,
		tokens:  make(map[string]*issuedObservation),
	}
}

// Issue mints a fresh single-use 128-bit observation UUID bound to env.
func (g *ObserveFirstGuard) Issue(env ObservationEnvelope) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	id := "obs-" + hex.EncodeToString(raw[:])
	now := g.nowFn()

	g.mu.Lock()
	defer g.mu.Unlock()
	for k, v := range g.tokens {
		if now.Sub(v.issuedAt) > g.ttl || v.consumed {
			delete(g.tokens, k)
		}
	}
	if len(g.tokens) >= g.maxSize {
		return "", ErrObservationCapacityExceeded
	}
	g.tokens[id] = &issuedObservation{
		id:       id,
		env:      env,
		issuedAt: now,
	}
	return id, nil
}

// Consume atomically validates TTL, single-use status, and Envelope optimistic lock.
func (g *ObserveFirstGuard) Consume(obsID string, current ObservationEnvelope) error {
	obsID = strings.TrimSpace(obsID)
	if obsID == "" {
		return ErrObservationUnknown
	}
	now := g.nowFn()
	g.mu.Lock()
	defer g.mu.Unlock()

	rec, ok := g.tokens[obsID]
	if !ok {
		return ErrObservationUnknown
	}
	if rec.consumed {
		return ErrObservationAlreadyUsed
	}
	if now.Sub(rec.issuedAt) > g.ttl {
		rec.consumed = true
		return ErrObservationExpired
	}
	if rec.env.Epoch != current.Epoch ||
		rec.env.DisplayRevision != current.DisplayRevision ||
		rec.env.TargetRevision != current.TargetRevision {
		rec.consumed = true
		return ErrObservationEnvelopeStale
	}
	rec.consumed = true
	return nil
}

// PreemptiveStopController provides <15ms out-of-band session_stop preemption independent of blocked tool handlers,
// using generation-bound registration IDs so finishing an older call can never clear a newer active call (Pi P1-6).
type PreemptiveStopController struct {
	mu           sync.Mutex
	nextID       uint64
	activeID     uint64
	activeCancel context.CancelFunc
	stoppedCount uint64
}

// RegisterActive binds a cancellable child context for the currently executing MCP tool call.
func (p *PreemptiveStopController) RegisterActive(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	p.mu.Lock()
	if p.activeCancel != nil {
		p.activeCancel()
	}
	p.nextID++
	myID := p.nextID
	p.activeID = myID
	p.activeCancel = cancel
	p.mu.Unlock()

	return ctx, func() {
		p.mu.Lock()
		if p.activeID == myID {
			p.activeID = 0
			p.activeCancel = nil
		}
		p.mu.Unlock()
		cancel()
	}
}

// Preempt immediately cancels any in-flight tool execution without waiting on the tool queue (<15ms).
func (p *PreemptiveStopController) Preempt() (latency time.Duration) {
	t0 := time.Now()
	p.mu.Lock()
	cancel := p.activeCancel
	p.activeID = 0
	p.activeCancel = nil
	p.stoppedCount++
	if cancel != nil {
		cancel()
	}
	p.mu.Unlock()
	return time.Since(t0)
}

// RemoteConfirmPrompt represents an internal broker confirmation payload prior to remote MCP Handoff sanitization.
type RemoteConfirmPrompt struct {
	ChallengeID       string `json:"challenge_id"`
	ActionKind        string `json:"action_kind"`
	RiskLabel         string `json:"risk_label"`
	TargetAppID       string `json:"target_app_id"`
	Summary           string `json:"summary"`
	ScreenshotPreview []byte `json:"screenshot_preview,omitempty"`
	WindowTextBody    string `json:"window_text_body,omitempty"`
}

// SanitizedRemoteConfirm is the strict positive-allowlist wire struct sent to external MCP callers during Handoff.
// By design it physically omits screenshot previews, window titles, and raw body text (Pi P2-3).
type SanitizedRemoteConfirm struct {
	ChallengeID string `json:"challenge_id"`
	ActionKind  string `json:"action_kind"`
	RiskLabel   string `json:"risk_label"`
	TargetAppID string `json:"target_app_id"`
	Summary     string `json:"summary"`
}

// SanitizeRemoteConfirmPrompt projects in onto the strict allowlist SanitizedRemoteConfirm struct,
// physically excluding screenshot previews and raw window text before forwarding to external MCP callers.
func SanitizeRemoteConfirmPrompt(in RemoteConfirmPrompt) SanitizedRemoteConfirm {
	return SanitizedRemoteConfirm{
		ChallengeID: strings.TrimSpace(in.ChallengeID),
		ActionKind:  strings.TrimSpace(in.ActionKind),
		RiskLabel:   strings.TrimSpace(in.RiskLabel),
		TargetAppID: strings.TrimSpace(in.TargetAppID),
		Summary:     strings.TrimSpace(in.Summary),
	}
}

// ValidateLoopbackListenAddr verifies addr binds strictly to IPv4 127.0.0.1 or IPv6 ::1 with a valid port (1..65535).
func ValidateLoopbackListenAddr(addr string) error {
	host, portStr, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return ErrNonLoopbackBind
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return ErrNonLoopbackBind
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return ErrNonLoopbackBind
	}
	return nil
}

func isLoopbackHostHeader(hostHeader string) bool {
	h := strings.TrimSpace(hostHeader)
	if h == "" {
		return true
	}
	if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		h = parsedHost
	}
	h = strings.Trim(strings.ToLower(h), "[]")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// NewLoopbackHTTPAuthMiddleware enforces >= 32-byte constant-time SHA-256 Bearer auth (zero length leak),
// blocks cross-origin Origin headers, rejects non-loopback Host headers (anti-DNS-rebinding),
// and caps request body size to 1 MiB (Pi P2-2).
func NewLoopbackHTTPAuthMiddleware(bearerToken []byte, next http.Handler) (http.Handler, error) {
	if len(bearerToken) < MinLoopbackBearerBytes {
		return nil, ErrWeakBearerToken
	}
	if next == nil {
		return nil, errors.New("mcpserver: nil HTTP handler")
	}
	expectedHash := sha256.Sum256(bearerToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" {
			http.Error(w, "forbidden cross-origin request", http.StatusForbidden)
			return
		}
		if !isLoopbackHostHeader(r.Host) {
			http.Error(w, "forbidden non-loopback host header", http.StatusForbidden)
			return
		}
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		gotHash := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
		if subtle.ConstantTimeCompare(gotHash[:], expectedHash[:]) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxLoopbackHTTPBodyBytes)
		next.ServeHTTP(w, r)
	}), nil
}
