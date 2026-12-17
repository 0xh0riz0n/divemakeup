package ports

import (
	"context"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

// CaptureRequest controls privacy-filtered observation parameters.
// Zero-value ShareMode (domain.ShareDisabled) MUST ALWAYS fail closed.
type CaptureRequest struct {
	SessionID            string
	Epoch                uint64
	ShareMode            domain.ShareMode
	AuthorizedDisplayIDs []string // Required for SharePinnedDisplay / ShareExplicitDisplays; optional filter for ShareFollowActive.
	SingleWindowID       string   // Optional strict single-window capture override (currently fail-closed).
	IncludeSecondaryTile bool
	MaxLongEdgePx        int
	MaxEncodedBytes      int // Optional hard ceiling on final JPEG bytes (0 = policy default / unconstrained).
}

// Observer provides read-only desktop perception. It intentionally exposes NO write/focus capability.
type Observer interface {
	Displays(ctx context.Context) ([]domain.DisplayInfo, error)
	ActiveWindow(ctx context.Context, excludePID int) (domain.WindowIdentity, error)
	Capture(ctx context.Context, req CaptureRequest) (domain.ObservationSnapshot, error)
}

// Annotator renders read-only visual guidance onto ScreenOverlay windows.
type Annotator interface {
	Apply(ctx context.Context, epoch uint64, cmd dsl.AnnotationCommand) error
	ClearAll(ctx context.Context, epoch uint64) error
}

// ActionProposer submits versioned desktop write proposals to the sole trusted Safety Broker.
// No Runtime, Tutor, UI, or MCP component ever holds direct OS input injection handles.
type ActionProposer interface {
	Propose(ctx context.Context, proposal domain.ActionProposal) (domain.ActionResult, error)
}

// TakeoverSignal describes an observed user takeover or safety interrupt.
type TakeoverSignal struct {
	Reason     domain.RevocationReason
	Detail     string
	ObservedAt time.Time
}

// TakeoverWatcher monitors OS-level human interrupts and reports monitor liveness.
type TakeoverWatcher interface {
	Start(ctx context.Context, onSignal func(TakeoverSignal)) error
	Healthy() bool
}

// TurnMode distinguishes Push-to-Talk (server VAD disabled) from hands-free duplex operation.
type TurnMode string

const (
	TurnModePTT       TurnMode = "ptt"
	TurnModeHandsFree TurnMode = "hands_free"
)

// MediaTransport abstracts real-time audio/video transport (Qwen3.8 Omni, Gemini 4 Live,
// local llama.cpp-omni adapter, or future Pion WebRTC transport).
type MediaTransport interface {
	Name() string
	Connect(ctx context.Context, turnMode TurnMode) error
	SendAudioPCM(ctx context.Context, pcm []byte, sampleRateHz int) error
	SendVideoFrame(ctx context.Context, snap domain.ObservationSnapshot) error
	CommitUserTurn(ctx context.Context) error // Used in PTT mode when server VAD is disabled.
	Interrupt(ctx context.Context, epoch uint64, playedAudioMs int64) error
	Close() error
}

// ControlMessage represents a structured control-plane event separated from lossy media.
type ControlMessage struct {
	Type      string
	SessionID string
	Epoch     uint64
	TurnID    string
	Payload   []byte
}

// ControlTransport carries ordered, reliable control-plane events (commands, results, NACKs, safety).
type ControlTransport interface {
	Send(ctx context.Context, msg ControlMessage) error
	Receive(ctx context.Context) (ControlMessage, error)
	Close() error
}

// SecretsStore abstracts OS credential storage (Keychain / Windows Credential Manager) without coupling core packages to MyGo.
type SecretsStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}
