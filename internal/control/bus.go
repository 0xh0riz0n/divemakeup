package control

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	defaultMaxAudioChunkBytes = 64 * 1024
	defaultMaxAudioTotalBytes = 2 * 1024 * 1024
)

var (
	// ErrAudioOverflow signals an explicit bounded audio queue overflow requiring recovery alignment.
	ErrAudioOverflow = errors.New("control: audio queue overflow; explicit recovery required")

	// ErrAudioChunkTooLarge indicates a single PCM chunk exceeds the per-chunk safety cap.
	ErrAudioChunkTooLarge = errors.New("control: audio chunk exceeds per-chunk byte limit")
)

// ControlEventKind classifies reliable control-plane events that MUST NOT be silently dropped.
type ControlEventKind string

const (
	EventProposal   ControlEventKind = "proposal"
	EventApproval   ControlEventKind = "approval"
	EventPermission ControlEventKind = "permission"
	EventRevocation ControlEventKind = "revocation"
)

// ControlEvent represents an ordered, reliable control-plane message.
type ControlEvent struct {
	Kind    ControlEventKind
	Epoch   uint64
	Payload any
}

// AudioChunk binds one ordered PCM payload to its originating execution epoch.
type AudioChunk struct {
	Epoch uint64
	PCM   []byte
}

// LatestSlot holds only the most recent lossy media item (e.g., screen frame or waveform meter).
// Slow consumers never stall producers, and consumed values are immediately zeroed to release references.
type LatestSlot[T any] struct {
	mu      sync.Mutex
	val     T
	hasVal  bool
	dropped atomic.Uint64
	notify  chan struct{}
}

// NewLatestSlot creates a keep-latest lossy slot.
func NewLatestSlot[T any]() *LatestSlot[T] {
	return &LatestSlot[T]{
		notify: make(chan struct{}, 1),
	}
}

// Publish overwrites the buffered value with the newest item.
func (s *LatestSlot[T]) Publish(v T) {
	s.mu.Lock()
	if s.hasVal {
		s.dropped.Add(1)
	}
	s.val = v
	s.hasVal = true
	s.mu.Unlock()

	select {
	case s.notify <- struct{}{}:
	default:
	}
}

// PublishIf atomically checks accept under lock before overwriting the buffered value.
func (s *LatestSlot[T]) PublishIf(v T, accept func(cur T, hasVal bool) bool) bool {
	s.mu.Lock()
	if accept != nil && !accept(s.val, s.hasVal) {
		s.mu.Unlock()
		return false
	}
	if s.hasVal {
		s.dropped.Add(1)
	}
	s.val = v
	s.hasVal = true
	s.mu.Unlock()

	select {
	case s.notify <- struct{}{}:
	default:
	}
	return true
}

// Clear drops any currently buffered value and releases its memory reference.
func (s *LatestSlot[T]) Clear() {
	s.ClearIf(nil)
}

// ClearIf atomically clears the buffered value when shouldClear is nil or returns true.
func (s *LatestSlot[T]) ClearIf(shouldClear func(cur T) bool) {
	s.mu.Lock()
	if s.hasVal && (shouldClear == nil || shouldClear(s.val)) {
		var zero T
		s.val = zero
		s.hasVal = false
	}
	s.mu.Unlock()
}

// WaitLatest blocks until a newer item arrives or ctx is cancelled.
// The internal slot is zeroed immediately upon delivery so large payloads can be GC'd promptly.
func (s *LatestSlot[T]) WaitLatest(ctx context.Context) (T, error) {
	for {
		s.mu.Lock()
		if s.hasVal {
			v := s.val
			var zero T
			s.val = zero
			s.hasVal = false
			s.mu.Unlock()
			return v, nil
		}
		s.mu.Unlock()

		select {
		case <-ctx.Done():
			var zero T
			return zero, ctx.Err()
		case <-s.notify:
		}
	}
}

// Dropped returns the count of superseded lossy items.
func (s *LatestSlot[T]) Dropped() uint64 {
	return s.dropped.Load()
}

// EventBus separates lossy media, ordered byte-bounded audio, reliable control events,
// and an independent atomic fast-path emergency stop.
type EventBus struct {
	frames *LatestSlot[domain.ObservationSnapshot]

	audioMu           sync.Mutex
	audioQueue        []AudioChunk
	audioNotify       chan struct{}
	audioBytesQueued  int64
	maxAudioCount     int
	maxAudioChunkByte int
	maxAudioTotalByte int64

	controlCh chan ControlEvent
	epochs    *domain.EpochController
	state     *StateMachine

	stopHookMu sync.RWMutex
	onStopHook func(reason domain.RevocationReason, detail string)
}

// NewEventBus creates a reliability-differentiated bus wired to the authoritative EpochController.
func NewEventBus(epochs *domain.EpochController, state *StateMachine, audioBuf, controlBuf int) *EventBus {
	if audioBuf <= 0 {
		audioBuf = 64
	}
	if controlBuf <= 0 {
		controlBuf = 128
	}
	return &EventBus{
		frames:            NewLatestSlot[domain.ObservationSnapshot](),
		audioQueue:        make([]AudioChunk, 0, audioBuf),
		audioNotify:       make(chan struct{}, 1),
		maxAudioCount:     audioBuf,
		maxAudioChunkByte: defaultMaxAudioChunkBytes,
		maxAudioTotalByte: defaultMaxAudioTotalBytes,
		controlCh:         make(chan ControlEvent, controlBuf),
		epochs:            epochs,
		state:             state,
	}
}

// SetEmergencyStopHook registers an optional broker cleanup bridge invoked during TriggerEmergencyStop
// after lock-free epoch revocation has already taken effect.
func (b *EventBus) SetEmergencyStopHook(fn func(reason domain.RevocationReason, detail string)) {
	b.stopHookMu.Lock()
	b.onStopHook = fn
	b.stopHookMu.Unlock()
}

// PublishFrame deep-copies EncodedJPEG, drops frames with zero or revoked epochs,
// and atomically revalidates epoch ordering under the slot lock so a delayed stale-epoch
// producer can NEVER overwrite a newer-epoch frame.
func (b *EventBus) PublishFrame(snap domain.ObservationSnapshot) {
	if snap.Epoch == 0 {
		return
	}
	if b.epochs != nil && !b.epochs.IsValid(snap.Epoch) {
		return
	}
	snap.EncodedJPEG = bytes.Clone(snap.EncodedJPEG)
	b.frames.PublishIf(snap, func(cur domain.ObservationSnapshot, hasVal bool) bool {
		if b.epochs != nil && !b.epochs.IsValid(snap.Epoch) {
			return false
		}
		if hasVal && snap.Epoch < cur.Epoch {
			return false
		}
		return true
	})
}

// Frames returns the keep-latest frame slot.
func (b *EventBus) Frames() *LatestSlot[domain.ObservationSnapshot] {
	return b.frames
}

// WaitValidFrame blocks until a frame matching the current active epoch arrives or ctx cancels.
// Any frame with epoch 0 or whose epoch was revoked before consumption is silently skipped.
func (b *EventBus) WaitValidFrame(ctx context.Context) (domain.ObservationSnapshot, error) {
	for {
		snap, err := b.frames.WaitLatest(ctx)
		if err != nil {
			return domain.ObservationSnapshot{}, err
		}
		if snap.Epoch == 0 {
			continue
		}
		if b.epochs != nil && !b.epochs.IsValid(snap.Epoch) {
			continue
		}
		return snap, nil
	}
}

// PushAudioForEpoch appends an ordered PCM chunk bound to an explicit non-zero epoch,
// subject to both chunk count and total byte caps. Zero or stale-epoch chunks are discarded
// cleanly; full queues return explicit ErrAudioOverflow.
func (b *EventBus) PushAudioForEpoch(epoch uint64, chunk []byte) error {
	if epoch == 0 {
		return nil
	}
	if b.epochs != nil && !b.epochs.IsValid(epoch) {
		return nil
	}
	if len(chunk) > b.maxAudioChunkByte {
		return ErrAudioChunkTooLarge
	}
	size := int64(len(chunk))
	cp := bytes.Clone(chunk)

	b.audioMu.Lock()
	if b.epochs != nil && !b.epochs.IsValid(epoch) {
		b.audioMu.Unlock()
		return nil
	}
	if len(b.audioQueue) >= b.maxAudioCount || b.audioBytesQueued+size > b.maxAudioTotalByte {
		b.audioMu.Unlock()
		return ErrAudioOverflow
	}
	b.audioQueue = append(b.audioQueue, AudioChunk{Epoch: epoch, PCM: cp})
	b.audioBytesQueued += size
	b.audioMu.Unlock()

	select {
	case b.audioNotify <- struct{}{}:
	default:
	}
	return nil
}

// WaitValidAudio blocks until an audio chunk for the current epoch arrives or ctx cancels,
// automatically discarding any queued audio from zero/revoked epochs while preserving strict FIFO order.
func (b *EventBus) WaitValidAudio(ctx context.Context) (AudioChunk, error) {
	for {
		b.audioMu.Lock()
		for len(b.audioQueue) > 0 {
			item := b.audioQueue[0]
			b.audioQueue[0] = AudioChunk{}
			b.audioQueue = b.audioQueue[1:]
			b.audioBytesQueued -= int64(len(item.PCM))
			if len(b.audioQueue) == 0 {
				b.audioQueue = b.audioQueue[:0]
			}
			if item.Epoch == 0 || (b.epochs != nil && !b.epochs.IsValid(item.Epoch)) {
				continue
			}
			b.audioMu.Unlock()
			return item, nil
		}
		b.audioMu.Unlock()

		select {
		case <-ctx.Done():
			return AudioChunk{}, ctx.Err()
		case <-b.audioNotify:
		}
	}
}

// DrainStaleAudio compacts the audio queue in place, removing chunks from zero or revoked epochs
// while strictly preserving FIFO order of all valid chunks without drops or reordering.
func (b *EventBus) DrainStaleAudio() {
	b.audioMu.Lock()
	defer b.audioMu.Unlock()
	if len(b.audioQueue) == 0 {
		return
	}
	kept := b.audioQueue[:0]
	var keptBytes int64
	for _, item := range b.audioQueue {
		if item.Epoch == 0 || (b.epochs != nil && !b.epochs.IsValid(item.Epoch)) {
			continue
		}
		kept = append(kept, item)
		keptBytes += int64(len(item.PCM))
	}
	for i := len(kept); i < len(b.audioQueue); i++ {
		b.audioQueue[i] = AudioChunk{}
	}
	b.audioQueue = kept
	b.audioBytesQueued = keptBytes
}

// EmitControl delivers a reliable control event; it blocks until delivered or ctx expires
// and NEVER silently drops control events.
func (b *EventBus) EmitControl(ctx context.Context, ev ControlEvent) error {
	select {
	case b.controlCh <- ev:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ControlChan exposes reliable control events.
func (b *EventBus) ControlChan() <-chan ControlEvent {
	return b.controlCh
}

// Epochs returns the authoritative EpochController wired to this bus.
func (b *EventBus) Epochs() *domain.EpochController {
	return b.epochs
}

// State returns the optional StateMachine wired to this bus.
func (b *EventBus) State() *StateMachine {
	return b.state
}

// TriggerEmergencyStop executes the non-blocking atomic revocation fast path FIRST
// so a saturated control channel can never delay emergency authorization revocation.
func (b *EventBus) TriggerEmergencyStop(reason domain.RevocationReason, detail string) domain.EpochEvent {
	ev := b.epochs.Revoke(reason, detail)
	b.FinalizeEmergencyStop(ev, reason, detail)
	return ev
}

// FinalizeEmergencyStop completes bus-level cleanup and hook dispatch for an already-issued
// EpochEvent without issuing a duplicate epoch revocation.
func (b *EventBus) FinalizeEmergencyStop(ev domain.EpochEvent, reason domain.RevocationReason, detail string) {
	if b.state != nil {
		b.state.OnEpochRevoked(ev.NewEpoch)
	}
	b.frames.ClearIf(func(cur domain.ObservationSnapshot) bool {
		return cur.Epoch < ev.NewEpoch
	})
	b.DrainStaleAudio()

	b.stopHookMu.RLock()
	hook := b.onStopHook
	b.stopHookMu.RUnlock()
	if hook != nil {
		hook(reason, detail)
	}

	// Best-effort async notification after atomic revocation has already taken effect.
	select {
	case b.controlCh <- ControlEvent{Kind: EventRevocation, Epoch: ev.NewEpoch, Payload: ev}:
	default:
	}
}
