// Package mock provides a pure-Go, deterministic offline realtime.Provider for
// zero-key, zero-network Tutor vertical-slice verification and Onboarding sandboxes.
package mock

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

const (
	mockMicSampleRate    = 16000
	mockOutputSampleRate = 24000
	mockEventBufSize     = 64
)

var (
	// ErrEpochRevoked reports a SubmitTurn targeting an epoch already revoked via CancelTurn (Codex P0-02).
	ErrEpochRevoked = errors.New("mock provider: turn epoch already revoked")
)

// ScriptFunc customizes how MockProvider responds to one TurnInput.
// Return false from emit to stop immediately when cancelled or closed.
type ScriptFunc func(ctx context.Context, in realtime.TurnInput, emit func(realtime.Event) bool)

// Options configures MockProvider behavior for both offline sandboxes and deterministic fault tests.
type Options struct {
	ChunkDelay time.Duration
	Script     ScriptFunc
	DisableUse bool // When true, suppresses EventUsage emission.
}

type activeTurn struct {
	epoch  uint64
	cancel context.CancelFunc
}

// Provider is a deterministic, zero-network realtime.Provider implementing both SpaceFramePx
// and SpaceTileNorm annotation replay, gentle PCM16 audio output, persisted revocation fencing,
// and race-free Connect/Close synchronization (Codex P0-02, P1-06).
type Provider struct {
	opts Options

	mu              sync.Mutex
	connected       bool
	closed          bool
	policy          config.SessionPolicy
	maxRevokedEpoch uint64
	nextTurnSeq     uint64
	activeTurns     map[uint64]activeTurn

	events    chan realtime.Event
	closeCh   chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup
}

// NewProvider creates an offline MockProvider ready for Connect().
func NewProvider(opts Options) *Provider {
	return &Provider{
		opts:        opts,
		activeTurns: make(map[uint64]activeTurn),
		events:      make(chan realtime.Event, mockEventBufSize),
		closeCh:     make(chan struct{}),
	}
}

func (p *Provider) Name() string {
	return string(config.ProviderMock)
}

func (p *Provider) Capabilities() realtime.ProviderCapabilities {
	return realtime.ProviderCapabilities{
		SupportsOnDemandTurnImage:     true,
		SupportsContinuousVideo:       false,
		SupportsAudioInput:            true,
		SupportsAudioOutput:           true,
		SupportsStructuredAnnotations: true,
		SupportsSessionResumption:     false,
		SupportsResponseCancel:        true,
		SupportsAudioTruncate:         false,
		SupportsTextTurn:              true,
		MaxImageBase64Bytes:           256 * 1024,
		TargetMicSampleRate:           mockMicSampleRate,
		OutputSampleRate:              mockOutputSampleRate,
	}
}

func (p *Provider) Connect(ctx context.Context, policy config.SessionPolicy) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errors.New("mock provider: closed")
	}
	p.policy = policy
	p.connected = true
	// Register Connect's ready-event emission in p.wg BEFORE unlocking so Close() can never
	// close p.events while Connect() is emitting (Codex P1-06).
	p.wg.Add(1)
	p.mu.Unlock()
	defer p.wg.Done()

	if !p.emit(ctx, realtime.Event{
		Kind:       realtime.EventSessionReady,
		SessionID:  policy.SessionID(),
		Epoch:      policy.Epoch(),
		ObservedAt: time.Now(),
	}) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("mock provider: closed during connect")
	}
	return nil
}

func (p *Provider) SubmitTurn(ctx context.Context, in realtime.TurnInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errors.New("mock provider: closed")
	}
	if !p.connected {
		p.mu.Unlock()
		return errors.New("mock provider: not connected")
	}
	// Atomically reject revoked epochs even if CancelTurn arrived before SubmitTurn (Codex P0-02).
	if in.Epoch == 0 || in.Epoch <= p.maxRevokedEpoch {
		p.mu.Unlock()
		return ErrEpochRevoked
	}

	turnCtx, cancel := context.WithCancel(context.Background())
	p.nextTurnSeq++
	turnKey := p.nextTurnSeq
	p.activeTurns[turnKey] = activeTurn{epoch: in.Epoch, cancel: cancel}
	p.wg.Add(1)
	p.mu.Unlock()

	go func() {
		defer p.wg.Done()
		defer func() {
			p.mu.Lock()
			delete(p.activeTurns, turnKey)
			p.mu.Unlock()
			cancel()
		}()

		emitFn := func(ev realtime.Event) bool {
			return p.emit(turnCtx, ev)
		}
		if p.opts.Script != nil {
			p.opts.Script(turnCtx, in, emitFn)
			return
		}
		p.runDefaultFlyerScript(turnCtx, in, emitFn)
	}()

	return nil
}

func (p *Provider) CancelTurn(_ context.Context, prevEpoch, _ uint64) error {
	p.mu.Lock()
	if prevEpoch > p.maxRevokedEpoch {
		p.maxRevokedEpoch = prevEpoch
	}
	var toCancel []context.CancelFunc
	for k, turn := range p.activeTurns {
		if turn.epoch <= prevEpoch {
			toCancel = append(toCancel, turn.cancel)
			delete(p.activeTurns, k)
		}
	}
	p.mu.Unlock()

	for _, fn := range toCancel {
		fn()
	}
	return nil
}

func (p *Provider) Events() <-chan realtime.Event {
	return p.events
}

func (p *Provider) Close() error {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		var toCancel []context.CancelFunc
		for k, turn := range p.activeTurns {
			toCancel = append(toCancel, turn.cancel)
			delete(p.activeTurns, k)
		}
		p.mu.Unlock()

		for _, fn := range toCancel {
			fn()
		}
		close(p.closeCh)
		p.wg.Wait()
		close(p.events)
	})
	return nil
}

func (p *Provider) emit(ctx context.Context, ev realtime.Event) bool {
	if ev.ObservedAt.IsZero() {
		ev.ObservedAt = time.Now()
	}
	select {
	case <-ctx.Done():
		return false
	case <-p.closeCh:
		return false
	case p.events <- ev:
		return true
	}
}

func (p *Provider) sleepChunk(ctx context.Context) bool {
	if p.opts.ChunkDelay <= 0 {
		select {
		case <-ctx.Done():
			return false
		case <-p.closeCh:
			return false
		default:
			return true
		}
	}
	t := time.NewTimer(p.opts.ChunkDelay)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-p.closeCh:
		return false
	case <-t.C:
		return true
	}
}

func (p *Provider) runDefaultFlyerScript(ctx context.Context, in realtime.TurnInput, emit func(realtime.Event) bool) {
	spec := tutor.FlyerSandboxSpec()
	if in.Observation != nil && len(in.Observation.Layout.Tiles) > 0 {
		if matched, ok := tutor.SandboxByDisplayID(in.Observation.Layout.Tiles[0].DisplayID); ok {
			spec = matched
		}
	}

	var chunks []string
	switch spec.ID {
	case tutor.SandboxGuideFinderID:
		chunks = []string{
			"Located 3 audio desk controls: ",
			"1) Input Gain Trim at top-left, ",
			"2) Noise Gate Threshold at center, ",
			"3) Export Master WAV at bottom-right.",
		}
	case tutor.SandboxMockFormID:
		chunks = []string{
			"Found 3 expense form issues (read-only): ",
			"1) USX is not a valid currency code, ",
			"2) Total amount -420.00 cannot be negative, ",
			"3) Receipt attachment is missing.",
		}
	default:
		chunks = []string{
			"Found 3 flyer mistakes: ",
			"1) Feb 30 is an invalid date, ",
			"2) 14:00 - 13:00 is reversed, ",
			"3) htp:// is missing a t.",
		}
	}
	full := ""
	for _, c := range chunks {
		if !p.sleepChunk(ctx) {
			return
		}
		full += c
		if !emit(realtime.Event{
			Kind:      realtime.EventTranscriptDelta,
			SessionID: in.SessionID,
			Epoch:     in.Epoch,
			TurnID:    in.TurnID,
			Text:      c,
		}) {
			return
		}
	}
	if !emit(realtime.Event{
		Kind:      realtime.EventTranscriptDone,
		SessionID: in.SessionID,
		Epoch:     in.Epoch,
		TurnID:    in.TurnID,
		Text:      full,
	}) {
		return
	}

	// Emit two deterministic annotation batches when an observation is attached:
	// Batch 1 exercises SpaceFramePx (rect + circle + label);
	// Batch 2 exercises SpaceTileNorm [0..1000] (rect + line + platter).
	if in.Observation != nil && len(in.Observation.Layout.Tiles) > 0 && len(spec.Targets) >= 3 {
		tile := in.Observation.Layout.Tiles[0]
		if !p.sleepChunk(ctx) {
			return
		}

		// Target 1 -> SpaceFramePx rect + label.
		dTarget := spec.Targets[0].LogicalRect
		dTL, err1 := in.Observation.Layout.MapDesktopLogicalToModel(tile.DisplayID, domain.Point{X: dTarget.X, Y: dTarget.Y})
		dBR, err2 := in.Observation.Layout.MapDesktopLogicalToModel(tile.DisplayID, domain.Point{X: dTarget.X + dTarget.Width, Y: dTarget.Y + dTarget.Height})

		// Target 2 -> SpaceFramePx circle at exact center.
		tTarget := spec.Targets[1].LogicalRect
		tCenter, err3 := in.Observation.Layout.MapDesktopLogicalToModel(tile.DisplayID, domain.Point{
			X: tTarget.X + tTarget.Width/2,
			Y: tTarget.Y + tTarget.Height/2,
		})
		tRadiusPx := 36.0 * (tile.ContentTileRect().Height / tile.LogicalBounds.Height)

		idBox1, idLbl1, idCir2 := spec.ID+"-target1-box", spec.ID+"-target1-label", spec.ID+"-target2-circle"
		idBox3, idArr3, idNote3 := spec.ID+"-target3-box", spec.ID+"-target3-arrow", spec.ID+"-target3-note"
		if spec.ID == tutor.SandboxFlyerAnnotateID {
			idBox1, idLbl1, idCir2 = "flyer-date-box", "flyer-date-label", "flyer-time-circle"
			idBox3, idArr3, idNote3 = "flyer-rsvp-box", "flyer-rsvp-arrow", "flyer-rsvp-note"
		}

		if err1 == nil && err2 == nil && err3 == nil {
			if !emit(realtime.Event{
				Kind:      realtime.EventAnnotationBatch,
				SessionID: in.SessionID,
				Epoch:     in.Epoch,
				TurnID:    in.TurnID,
				AnnotationEnv: dsl.AnnotationEnvelope{
					SessionID:       in.SessionID,
					Epoch:           in.Epoch,
					TurnID:          in.TurnID,
					ObservationID:   in.Observation.ObservationID,
					DisplayRevision: in.Observation.DisplayRevision,
					TargetRevision:  in.Observation.TargetRevision,
					TileID:          tile.DisplayID,
					Space:           dsl.SpaceFramePx,
				},
				Annotations: []dsl.AnnotationCommand{
					{
						Op:     dsl.AnnotRect,
						ID:     idBox1,
						Points: []domain.Point{dTL, dBR},
						Color:  "red",
					},
					{
						Op:     dsl.AnnotLabel,
						ID:     idLbl1,
						Points: []domain.Point{dTL},
						Color:  "red",
						Text:   spec.Targets[0].TitleEN,
					},
					{
						Op:     dsl.AnnotCircle,
						ID:     idCir2,
						Points: []domain.Point{tCenter},
						Radius: tRadiusPx,
						Color:  "amber",
					},
				},
			}) {
				return
			}
		}

		// Target 3 -> SpaceTileNorm [0..1000] rect + arrow line + platter.
		if !p.sleepChunk(ctx) {
			return
		}
		rTarget := spec.Targets[2].LogicalRect
		nx0 := (rTarget.X / spec.LogicalSize.Width) * 1000.0
		ny0 := (rTarget.Y / spec.LogicalSize.Height) * 1000.0
		nx1 := ((rTarget.X + rTarget.Width) / spec.LogicalSize.Width) * 1000.0
		ny1 := ((rTarget.Y + rTarget.Height) / spec.LogicalSize.Height) * 1000.0
		ncx := ((rTarget.X + rTarget.Width/2) / spec.LogicalSize.Width) * 1000.0
		ncy := ((rTarget.Y + rTarget.Height/2) / spec.LogicalSize.Height) * 1000.0

		if !emit(realtime.Event{
			Kind:      realtime.EventAnnotationBatch,
			SessionID: in.SessionID,
			Epoch:     in.Epoch,
			TurnID:    in.TurnID,
			AnnotationEnv: dsl.AnnotationEnvelope{
				SessionID:       in.SessionID,
				Epoch:           in.Epoch,
				TurnID:          in.TurnID,
				ObservationID:   in.Observation.ObservationID,
				DisplayRevision: in.Observation.DisplayRevision,
				TargetRevision:  in.Observation.TargetRevision,
				TileID:          tile.DisplayID,
				Space:           dsl.SpaceTileNorm,
			},
			Annotations: []dsl.AnnotationCommand{
				{
					Op:     dsl.AnnotRect,
					ID:     idBox3,
					Points: []domain.Point{{X: nx0, Y: ny0}, {X: nx1, Y: ny1}},
					Color:  "blue",
				},
				{
					Op:     dsl.AnnotLine,
					ID:     idArr3,
					Points: []domain.Point{{X: ncx, Y: math.Max(0, ny0-90)}, {X: ncx, Y: ncy}},
					Color:  "blue",
				},
				{
					Op:     dsl.AnnotPlatter,
					ID:     idNote3,
					Points: []domain.Point{{X: nx0, Y: ny0}},
					Color:  "blue",
					Text:   spec.Targets[2].TitleEN,
				},
			},
		}) {
			return
		}
	}

	// Emit 3 short deterministic 20ms PCM16LE mono 24 kHz voice frames (960 bytes each).
	frame := synthMockVoiceFrame(mockOutputSampleRate, 20*time.Millisecond, 440)
	for i := 0; i < 3; i++ {
		if !p.sleepChunk(ctx) {
			return
		}
		if !emit(realtime.Event{
			Kind:       realtime.EventAudioDelta,
			SessionID:  in.SessionID,
			Epoch:      in.Epoch,
			TurnID:     in.TurnID,
			AudioPCM16: frame,
		}) {
			return
		}
	}
	if !emit(realtime.Event{
		Kind:      realtime.EventAudioDone,
		SessionID: in.SessionID,
		Epoch:     in.Epoch,
		TurnID:    in.TurnID,
	}) {
		return
	}

	if !p.opts.DisableUse {
		if !emit(realtime.Event{
			Kind:       realtime.EventUsage,
			SessionID:  in.SessionID,
			Epoch:      in.Epoch,
			TurnID:     in.TurnID,
			ResponseID: "mock-resp-" + in.TurnID,
			Usage: &realtime.UsageDelta{
				ResponseID:       "mock-resp-" + in.TurnID,
				InputTokens:      128,
				OutputTokens:     64,
				ConfirmedCostUSD: 0,
			},
		}) {
			return
		}
	}

	_ = emit(realtime.Event{
		Kind:      realtime.EventTurnComplete,
		SessionID: in.SessionID,
		Epoch:     in.Epoch,
		TurnID:    in.TurnID,
	})
}

func synthMockVoiceFrame(sampleRate int, dur time.Duration, freqHz float64) []byte {
	samples := int(math.Round(float64(sampleRate) * dur.Seconds()))
	if samples <= 0 {
		samples = 480
	}
	pcm := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		t := float64(i) / float64(sampleRate)
		v := math.Sin(2*math.Pi*freqHz*t) * 0.15
		s16 := int16(math.Round(v * 32767.0))
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(s16))
	}
	return pcm
}
