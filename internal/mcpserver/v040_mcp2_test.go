package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestObserveFirstGuardSingleUseTTLEnvelopeLock(t *testing.T) {
	now := time.Now()
	g := NewObserveFirstGuard(30*time.Second, func() time.Time { return now })
	env := ObservationEnvelope{Epoch: 2, DisplayRevision: 10, TargetRevision: 5}

	id, err := g.Issue(env)
	if err != nil || !strings.HasPrefix(id, "obs-") {
		t.Fatalf("Issue failed: id=%q err=%v", id, err)
	}
	if err := g.Consume(id, env); err != nil {
		t.Fatalf("first Consume failed: %v", err)
	}
	if err := g.Consume(id, env); !errors.Is(err, ErrObservationAlreadyUsed) {
		t.Fatalf("expected ErrObservationAlreadyUsed, got %v", err)
	}

	id2, _ := g.Issue(env)
	if err := g.Consume(id2, ObservationEnvelope{Epoch: 3, DisplayRevision: 10, TargetRevision: 5}); !errors.Is(err, ErrObservationEnvelopeStale) {
		t.Fatalf("expected ErrObservationEnvelopeStale, got %v", err)
	}

	id3, _ := g.Issue(env)
	now = now.Add(31 * time.Second)
	if err := g.Consume(id3, env); !errors.Is(err, ErrObservationExpired) {
		t.Fatalf("expected ErrObservationExpired, got %v", err)
	}
}

func TestPreemptiveStopSanitizeHandoffAndLoopbackHTTPAuth(t *testing.T) {
	// 1. Preemptive session_stop generation safety: old done() MUST NOT clear a newer registration (Pi P1-6).
	var ps PreemptiveStopController
	_, doneOld := ps.RegisterActive(context.Background())
	ctxNew, doneNew := ps.RegisterActive(context.Background())
	defer doneNew()
	doneOld() // finishes older registration after newer one is active
	lat := ps.Preempt()
	if ctxNew.Err() == nil || lat > 15*time.Millisecond {
		t.Fatalf("preemptive stop must still cancel newer active tool (<15ms), err=%v lat=%v", ctxNew.Err(), lat)
	}

	// 2. Handoff confirm sanitizer projects strictly onto allowlist struct (zero pixel/text wire keys; Pi P2-3).
	san := SanitizeRemoteConfirmPrompt(RemoteConfirmPrompt{
		ChallengeID:       "ch-1",
		ActionKind:        "click",
		RiskLabel:         "L3_high_risk",
		TargetAppID:       "Safari",
		Summary:           "Confirm checkout",
		ScreenshotPreview: []byte{0xff, 0xd8, 0xff, 0xe0},
		WindowTextBody:    "Card 4111-1111-1111-1111",
	})
	rawJSON, _ := json.Marshal(san)
	if strings.Contains(string(rawJSON), "4111") || strings.Contains(string(rawJSON), "screenshot") || strings.Contains(string(rawJSON), "window_text") {
		t.Fatalf("SanitizedRemoteConfirm MUST physically omit preview/body fields: %s", string(rawJSON))
	}

	// 3. Loopback HTTP MCP rejects 0.0.0.0, invalid port, short token, Origin, non-loopback Host, and wrong Bearer.
	if err := ValidateLoopbackListenAddr("0.0.0.0:8080"); !errors.Is(err, ErrNonLoopbackBind) {
		t.Fatalf("0.0.0.0 must be rejected, got %v", err)
	}
	if err := ValidateLoopbackListenAddr("127.0.0.1:99999"); !errors.Is(err, ErrNonLoopbackBind) {
		t.Fatalf("out-of-range port must be rejected, got %v", err)
	}
	if err := ValidateLoopbackListenAddr("127.0.0.1:8080"); err != nil {
		t.Fatalf("127.0.0.1:8080 must be accepted, got %v", err)
	}
	if _, err := NewLoopbackHTTPAuthMiddleware([]byte("short"), http.NotFoundHandler()); !errors.Is(err, ErrWeakBearerToken) {
		t.Fatalf("short bearer token must fail, got %v", err)
	}
	tok := []byte("0123456789abcdef0123456789abcdef")
	mw, err := NewLoopbackHTTPAuthMiddleware(tok, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	if err != nil {
		t.Fatalf("NewLoopbackHTTPAuthMiddleware: %v", err)
	}

	reqOrigin := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", nil)
	reqOrigin.Header.Set("Origin", "https://evil.example")
	reqOrigin.Header.Set("Authorization", "Bearer "+string(tok))
	recOrigin := httptest.NewRecorder()
	mw.ServeHTTP(recOrigin, reqOrigin)
	if recOrigin.Code != http.StatusForbidden {
		t.Fatalf("Origin header must return 403, got %d", recOrigin.Code)
	}

	// DNS rebinding Host header rejected.
	reqRebind := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", nil)
	reqRebind.Host = "evil.rebind.example:8080"
	reqRebind.Header.Set("Authorization", "Bearer "+string(tok))
	recRebind := httptest.NewRecorder()
	mw.ServeHTTP(recRebind, reqRebind)
	if recRebind.Code != http.StatusForbidden {
		t.Fatalf("non-loopback Host header must return 403, got %d", recRebind.Code)
	}

	reqBad := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", nil)
	reqBad.Header.Set("Authorization", "Bearer wrong")
	recBad := httptest.NewRecorder()
	mw.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("wrong Bearer must return 401, got %d", recBad.Code)
	}

	reqOK := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", nil)
	reqOK.Header.Set("Authorization", "Bearer "+string(tok))
	recOK := httptest.NewRecorder()
	mw.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("valid Bearer must return 200, got %d", recOK.Code)
	}
}
