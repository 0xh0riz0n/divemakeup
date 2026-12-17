// Package realtime defines Dive Makeup's pure-Go, zero-MyGo real-time multimodal provider
// contracts, explicit capability negotiation flags, and sent-frame immutable geometry registry.
package realtime

import (
	"context"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

// ProviderCapabilities declares explicit, verified protocol abilities per provider so
// TutorEngine never assumes unverified features (Codex P0-11).
type ProviderCapabilities struct {
	SupportsOnDemandTurnImage     bool
	SupportsContinuousVideo       bool
	SupportsAudioInput            bool
	SupportsAudioOutput           bool
	SupportsStructuredAnnotations bool
	SupportsSessionResumption     bool
	SupportsResponseCancel        bool
	SupportsAudioTruncate         bool
	SupportsTextTurn              bool
	MaxImageBase64Bytes           int
	TargetMicSampleRate           int
	OutputSampleRate              int
}

// EventKind identifies canonical downstream messages emitted by a real-time Tutor provider.
type EventKind string

const (
	EventSessionReady      EventKind = "session_ready"
	EventTranscriptDelta   EventKind = "transcript_delta"
	EventTranscriptDone    EventKind = "transcript_done"
	EventAudioDelta        EventKind = "audio_delta"
	EventAudioDone         EventKind = "audio_done"
	EventAnnotationBatch   EventKind = "annotation_batch"
	EventToolCallCancelled EventKind = "tool_call_cancelled"
	EventTurnComplete      EventKind = "turn_complete"
	EventUsage             EventKind = "usage"
	EventWarning           EventKind = "warning"
	EventError             EventKind = "error"
	EventDisconnected      EventKind = "disconnected"
)

// UsageDelta carries billed token and cost data tied to a unique ResponseID for idempotent accounting.
type UsageDelta struct {
	ResponseID       string
	InputTokens      int64
	OutputTokens     int64
	ConfirmedCostUSD float64
	CostEstimated    bool // True when ConfirmedCostUSD is derived from conservative local pricing rather than billing API confirmation.
	Partial          bool // True for mid-turn incremental usage so TutorEngine preserves remaining reserved exposure until final settlement.
}

// Event is one versioned downstream event from a real-time Tutor provider.
type Event struct {
	Kind                 EventKind
	SessionID            string
	Epoch                uint64
	TurnID               string
	ResponseID           string
	ToolCallID           string
	CancelledToolCallIDs []string
	ObservedAt           time.Time
	Text                 string
	AudioPCM16           []byte // Downstream mono PCM16LE audio chunk (typically 24 kHz).
	AnnotationEnv        dsl.AnnotationEnvelope
	Annotations          []dsl.AnnotationCommand
	Usage                *UsageDelta
	ReasonCode           string
	Err                  error
}

// TurnInput packages one user prompt (text and/or PCM16 audio frames) optionally paired with a
// privacy-filtered ObservationSnapshot already recorded in SentFrameRegistry.
type TurnInput struct {
	SessionID   string
	Epoch       uint64
	TurnID      string
	Text        string
	AudioPCM16  [][]byte
	Observation *domain.ObservationSnapshot
}

// Provider abstracts offline Mock, Qwen3.8-Omni-Flash-Realtime, and Gemini 4 Live backends
// behind a single read-only, epoch-fenced streaming interface.
type Provider interface {
	Name() string
	Capabilities() ProviderCapabilities
	Connect(ctx context.Context, policy config.SessionPolicy) error
	SubmitTurn(ctx context.Context, in TurnInput) error
	CancelTurn(ctx context.Context, prevEpoch, newEpoch uint64) error
	Events() <-chan Event
	Close() error
}
