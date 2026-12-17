package realtime

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

func testSnapshot(obsID, sessionID string, epoch, dispRev, targetRev uint64) domain.ObservationSnapshot {
	return domain.ObservationSnapshot{
		ObservationID:   obsID,
		SessionID:       sessionID,
		Epoch:           epoch,
		DisplayRevision: dispRev,
		TargetRevision:  targetRev,
		CapturedAt:      time.Now(),
		Layout: domain.CompositionLayout{
			TopologyRevision: dispRev,
			EncodedSize:      domain.Size{Width: 1280, Height: 720},
			Tiles: []domain.DisplayTransform{
				{
					DisplayID:          "disp-1",
					Authorized:         true,
					IsPrimaryActive:    true,
					TileRect:           domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720},
					UnrotatedPanelSize: domain.Size{Width: 1280, Height: 720},
					CropRect:           domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720},
					PhysicalBounds:     domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720},
					LogicalBounds:      domain.Rect{X: 0, Y: 0, Width: 1280, Height: 720},
					ScaleFactor:        1.0,
					RotationDegrees:    0,
				},
			},
		},
	}
}

func TestSentFrameRegistryRecordResolveAndDeepClone(t *testing.T) {
	reg := NewSentFrameRegistry(8)
	snap := testSnapshot("obs-1", "sess-1", 1, 2, 3)
	if err := reg.RecordSent("turn-1", snap); err != nil {
		t.Fatalf("RecordSent failed: %v", err)
	}
	// Mutate caller slice after RecordSent.
	snap.Layout.Tiles[0].DisplayID = "mutated"

	env := dsl.AnnotationEnvelope{
		SessionID:       "sess-1",
		Epoch:           1,
		TurnID:          "turn-1",
		ObservationID:   "obs-1",
		DisplayRevision: 2,
		TargetRevision:  3,
		Space:           dsl.SpaceFramePx,
	}
	rec, err := reg.ResolveForAnnotation(env, 1, 2, 3)
	if err != nil {
		t.Fatalf("ResolveForAnnotation failed: %v", err)
	}
	if rec.Layout.Tiles[0].DisplayID != "disp-1" || rec.TurnID != "turn-1" {
		t.Fatalf("registry did not preserve cloned layout/turnID: got %+v", rec)
	}

	// Mutate returned slice and verify registry stays intact.
	rec.Layout.Tiles[0].DisplayID = "mutated-out"
	rec2, err := reg.ResolveForAnnotation(env, 1, 2, 3)
	if err != nil {
		t.Fatalf("second ResolveForAnnotation failed: %v", err)
	}
	if rec2.Layout.Tiles[0].DisplayID != "disp-1" {
		t.Fatalf("registry did not clone output layout: got %q", rec2.Layout.Tiles[0].DisplayID)
	}
}

func TestSentFrameRegistryPendingCommitRollbackAndDuplicateRejection(t *testing.T) {
	reg := NewSentFrameRegistry(2)
	if err := reg.RecordSent("turn-1", testSnapshot("obs-1", "sess-1", 1, 1, 1)); err != nil {
		t.Fatalf("RecordSent 1 failed: %v", err)
	}
	if err := reg.RecordSent("turn-2", testSnapshot("obs-2", "sess-1", 1, 1, 1)); err != nil {
		t.Fatalf("RecordSent 2 failed: %v", err)
	}

	// Duplicate observation_id MUST be rejected instead of overwriting committed layout (P1-08).
	if err := reg.BeginPending("turn-dup", testSnapshot("obs-1", "sess-1", 1, 1, 1)); !errors.Is(err, ErrDuplicateObservationID) {
		t.Fatalf("expected ErrDuplicateObservationID, got %v", err)
	}

	// BeginPending + RollbackPending on a full registry MUST NOT evict committed obs-1 or leave obs-3 resolvable (P1-08).
	if err := reg.BeginPending("turn-3", testSnapshot("obs-3", "sess-1", 1, 1, 1)); err != nil {
		t.Fatalf("BeginPending obs-3 failed: %v", err)
	}
	// Synchronous resolution during pending submission succeeds.
	env3 := dsl.AnnotationEnvelope{SessionID: "sess-1", Epoch: 1, TurnID: "turn-3", ObservationID: "obs-3", DisplayRevision: 1, TargetRevision: 1, Space: dsl.SpaceFramePx}
	if _, err := reg.ResolveForAnnotation(env3, 1, 1, 1); err != nil {
		t.Fatalf("expected pending obs-3 resolvable during submission, got %v", err)
	}
	reg.RollbackPending("obs-3")
	if _, err := reg.ResolveForAnnotation(env3, 1, 1, 1); !errors.Is(err, ErrUnknownObservation) {
		t.Fatalf("expected rolled-back obs-3 unknown, got %v", err)
	}
	env1 := dsl.AnnotationEnvelope{SessionID: "sess-1", Epoch: 1, TurnID: "turn-1", ObservationID: "obs-1", DisplayRevision: 1, TargetRevision: 1, Space: dsl.SpaceFramePx}
	if _, err := reg.ResolveForAnnotation(env1, 1, 1, 1); err != nil {
		t.Fatalf("rolled-back pending send unexpectedly evicted committed obs-1: %v", err)
	}
}

func TestSentFrameRegistryRejectsUnknownStaleEpochTurnMismatchAndZeroRevisions(t *testing.T) {
	reg := NewSentFrameRegistry(8)
	// Reject zero revisions or TopologyRevision mismatch on insert (P1-09).
	badTopo := testSnapshot("obs-bad-topo", "sess-1", 1, 2, 1)
	badTopo.Layout.TopologyRevision = 99
	if err := reg.RecordSent("turn-1", badTopo); err == nil {
		t.Fatal("expected error for mismatched Layout.TopologyRevision")
	}
	if err := reg.RecordSent("turn-1", testSnapshot("obs-zero-target", "sess-1", 1, 2, 0)); err == nil {
		t.Fatal("expected error for zero TargetRevision")
	}

	if err := reg.RecordSent("turn-1", testSnapshot("obs-1", "sess-1", 2, 5, 7)); err != nil {
		t.Fatalf("RecordSent failed: %v", err)
	}

	baseEnv := dsl.AnnotationEnvelope{
		SessionID:       "sess-1",
		Epoch:           2,
		TurnID:          "turn-1",
		ObservationID:   "obs-1",
		DisplayRevision: 5,
		TargetRevision:  7,
		Space:           dsl.SpaceFramePx,
	}

	if _, err := reg.ResolveForAnnotation(baseEnv, 3, 5, 7); !errors.Is(err, ErrStaleAnnotationEpoch) {
		t.Fatalf("stale epoch err = %v, want ErrStaleAnnotationEpoch", err)
	}
	// Zero live revisions MUST fail closed (P1-09).
	if _, err := reg.ResolveForAnnotation(baseEnv, 2, 0, 7); !errors.Is(err, ErrObservationStaleGeometry) {
		t.Fatalf("zero live display rev err = %v, want ErrObservationStaleGeometry", err)
	}
	if _, err := reg.ResolveForAnnotation(baseEnv, 2, 5, 0); !errors.Is(err, ErrObservationStaleGeometry) {
		t.Fatalf("zero live target rev err = %v, want ErrObservationStaleGeometry", err)
	}

	wrongTurn := baseEnv
	wrongTurn.TurnID = "turn-2"
	if _, err := reg.ResolveForAnnotation(wrongTurn, 2, 5, 7); !errors.Is(err, ErrObservationMismatch) {
		t.Fatalf("wrong turn err = %v, want ErrObservationMismatch", err)
	}

	unknown := baseEnv
	unknown.ObservationID = "obs-missing"
	if _, err := reg.ResolveForAnnotation(unknown, 2, 5, 7); !errors.Is(err, ErrUnknownObservation) {
		t.Fatalf("unknown obs err = %v, want ErrUnknownObservation", err)
	}

	if _, err := reg.ResolveForAnnotation(baseEnv, 2, 6, 7); !errors.Is(err, ErrObservationStaleGeometry) {
		t.Fatalf("stale display rev err = %v, want ErrObservationStaleGeometry", err)
	}
	if _, err := reg.ResolveForAnnotation(baseEnv, 2, 5, 8); !errors.Is(err, ErrObservationStaleGeometry) {
		t.Fatalf("stale target rev err = %v, want ErrObservationStaleGeometry", err)
	}
}

func TestSentFrameRegistryFIFOEvictionAndClear(t *testing.T) {
	reg := NewSentFrameRegistry(3)
	for i := 1; i <= 4; i++ {
		if err := reg.RecordSent(fmt.Sprintf("turn-%d", i), testSnapshot(fmt.Sprintf("obs-%d", i), "sess-1", 1, 1, 1)); err != nil {
			t.Fatalf("RecordSent %d failed: %v", i, err)
		}
	}
	if reg.Len() != 3 {
		t.Fatalf("expected len 3, got %d", reg.Len())
	}

	env1 := dsl.AnnotationEnvelope{
		SessionID:       "sess-1",
		Epoch:           1,
		TurnID:          "turn-1",
		ObservationID:   "obs-1",
		DisplayRevision: 1,
		TargetRevision:  1,
		Space:           dsl.SpaceFramePx,
	}
	if _, err := reg.ResolveForAnnotation(env1, 1, 1, 1); !errors.Is(err, ErrUnknownObservation) {
		t.Fatalf("expected obs-1 to be FIFO evicted, got %v", err)
	}

	env4 := env1
	env4.TurnID = "turn-4"
	env4.ObservationID = "obs-4"
	if _, err := reg.ResolveForAnnotation(env4, 1, 1, 1); err != nil {
		t.Fatalf("expected obs-4 to be retained, got %v", err)
	}

	reg.Clear()
	if reg.Len() != 0 {
		t.Fatalf("expected len 0 after Clear, got %d", reg.Len())
	}
}
