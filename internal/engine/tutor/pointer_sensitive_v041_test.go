package tutor

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

func TestV041TutorEngineBlocksLiveAnnotPointerOverSensitivePasswordRect(t *testing.T) {
	pol := testPolicy(t, domain.SharePinnedDisplay, SandboxFlyerDisplayID, false)

	obs, err := BuildFlyerSyntheticObservation(FlyerObservationOptions{
		ObservationID:   "obs-ptr-sens",
		SessionID:       pol.SessionID(),
		Epoch:           1,
		DisplayRevision: 1,
		TargetRevision:  1,
		ScaleFactor:     1.0,
		EncodedWidth:    SandboxFlyerWidth,
		EncodedHeight:   SandboxFlyerHeight,
	})
	if err != nil {
		t.Fatalf("BuildFlyerSyntheticObservation: %v", err)
	}
	// Mark a password field rectangle in OverlayLocal DIP space covering (480, 260).
	obs.SensitiveRects = []domain.Rect{{X: 420, Y: 240, Width: 180, Height: 48}}

	ov := newFakeOverlaySink(1, 1, 1, OverlayGeometry{
		DisplayID:        SandboxFlyerDisplayID,
		LogicalSize:      domain.Size{Width: SandboxFlyerWidth, Height: SandboxFlyerHeight},
		OverlayInset:     domain.Point{X: 0, Y: 0},
		GeometryRevision: 1,
	})

	var mu sync.Mutex
	var degradedCodes []string
	doneCh := make(chan struct{}, 1)

	prov := newStubProvider(func(_ context.Context, in realtime.TurnInput, emit func(realtime.Event)) error {
		// 1. Live AnnotPointer overlapping SensitiveRects MUST be rejected fail-closed!
		emit(realtime.Event{
			Kind:      realtime.EventAnnotationBatch,
			SessionID: in.SessionID,
			Epoch:     in.Epoch,
			TurnID:    in.TurnID,
			AnnotationEnv: dsl.AnnotationEnvelope{
				SessionID:       in.SessionID,
				Epoch:           in.Epoch,
				TurnID:          in.TurnID,
				ObservationID:   in.Observation.ObservationID,
				DisplayRevision: 1,
				TargetRevision:  1,
				TileID:          SandboxFlyerDisplayID,
				Space:           dsl.SpaceFramePx,
			},
			Annotations: []dsl.AnnotationCommand{
				{Op: dsl.AnnotPointer, ID: "blocked-ptr", Points: []domain.Point{{X: 480, Y: 260}}, Color: "blue"},
			},
		})
		// 2. Live AnnotPointer safely outside SensitiveRects MUST render cleanly!
		emit(realtime.Event{
			Kind:      realtime.EventAnnotationBatch,
			SessionID: in.SessionID,
			Epoch:     in.Epoch,
			TurnID:    in.TurnID,
			AnnotationEnv: dsl.AnnotationEnvelope{
				SessionID:       in.SessionID,
				Epoch:           in.Epoch,
				TurnID:          in.TurnID,
				ObservationID:   in.Observation.ObservationID,
				DisplayRevision: 1,
				TargetRevision:  1,
				TileID:          SandboxFlyerDisplayID,
				Space:           dsl.SpaceFramePx,
			},
			Annotations: []dsl.AnnotationCommand{
				{Op: dsl.AnnotPointer, ID: "safe-ptr", Points: []domain.Point{{X: 120, Y: 120}}, Color: "blue"},
			},
		})
		emit(realtime.Event{Kind: realtime.EventTurnComplete, SessionID: in.SessionID, Epoch: in.Epoch, TurnID: in.TurnID})
		return nil
	})

	eng, err := NewTutorEngine(Options{
		Policy:   pol,
		Provider: prov,
		Overlay:  ov,
		Callbacks: Callbacks{
			OnDegradedNotice: func(n DegradedNotice) {
				mu.Lock()
				degradedCodes = append(degradedCodes, n.Code)
				mu.Unlock()
			},
			OnTurnComplete: func(_ uint64, _ string) { doneCh <- struct{}{} },
		},
	})
	if err != nil {
		t.Fatalf("NewTutorEngine: %v", err)
	}
	defer func() { _ = eng.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := eng.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := eng.SubmitTurn(ctx, TurnRequest{Text: "Point to button", Observation: &obs, ObservationSource: SourceOfflineSandbox}); err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}
	select {
	case <-doneCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for turn completion")
	}

	mu.Lock()
	codes := append([]string(nil), degradedCodes...)
	mu.Unlock()
	foundSensitiveBlock := false
	for _, c := range codes {
		if c == "annotation_over_sensitive_rect" {
			foundSensitiveBlock = true
		}
	}
	if !foundSensitiveBlock {
		t.Fatalf("expected annotation_over_sensitive_rect degraded notice, got %v", codes)
	}

	items := ov.Items(SandboxFlyerDisplayID)
	if len(items) != 1 || items[0].ID != "safe-ptr" {
		t.Fatalf("expected ONLY safe-ptr applied (blocked-ptr dropped), got %+v", items)
	}
}
