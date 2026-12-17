package tutor

import (
	"bytes"
	"image/jpeg"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
)

func TestAllThreeSandboxesDeterministicGraderAndAntiGaming(t *testing.T) {
	all := AllSandboxes()
	if len(all) != 3 {
		t.Fatalf("expected 3 canonical M1 sandboxes, got %d", len(all))
	}

	for _, spec := range all {
		t.Run(spec.ID, func(t *testing.T) {
			if got, ok := SandboxByID(spec.ID); !ok || got.DisplayID != spec.DisplayID {
				t.Fatalf("SandboxByID(%q) lookup failed", spec.ID)
			}
			if got, ok := SandboxByDisplayID(spec.DisplayID); !ok || got.ID != spec.ID {
				t.Fatalf("SandboxByDisplayID(%q) lookup failed", spec.DisplayID)
			}

			// Verify synthetic JPEG rendering & HiDPI + WorkArea inset projection across non-1280x720 scaling.
			inset := domain.Point{X: 0, Y: 25}
			obs, err := BuildSandboxObservation(spec.ID, FlyerObservationOptions{
				SessionID:       "sess-sb-" + spec.ID,
				Epoch:           1,
				DisplayRevision: 1,
				TargetRevision:  1,
				ScaleFactor:     1.5,
				OverlayInset:    inset,
				EncodedWidth:    960,
				EncodedHeight:   540,
			})
			if err != nil {
				t.Fatalf("BuildSandboxObservation(%s): %v", spec.ID, err)
			}
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(obs.EncodedJPEG))
			if err != nil || cfg.Width != 960 || cfg.Height != 540 {
				t.Fatalf("expected valid 960x540 JPEG, got %dx%d err=%v", cfg.Width, cfg.Height, err)
			}

			// Positive case: 3 distinct visible OverlayLocal annotations accurately covering each target (inset-adjusted).
			var goodCmds []dsl.AnnotationCommand
			for i, tgt := range spec.Targets {
				r := tgt.LogicalRect
				goodCmds = append(goodCmds, dsl.AnnotationCommand{
					Op: dsl.AnnotRect,
					ID: tgt.ID,
					Points: []domain.Point{
						{X: r.X - inset.X, Y: r.Y - inset.Y},
						{X: r.X + r.Width - inset.X, Y: r.Y + r.Height - inset.Y},
					},
					Color: []string{"red", "amber", "blue"}[i%3],
				})
			}
			res := VerifySandboxAnnotations(spec.ID, goodCmds, inset)
			if !res.Passed || len(res.MatchedTargets) != 3 || len(res.MissingTargets) != 0 {
				t.Fatalf("positive verification failed for %s: %+v", spec.ID, res)
			}

			// Anti-gaming negative 1: giant full-screen box covering all 3 targets MUST be rejected.
			giantRes := VerifySandboxAnnotations(spec.ID, []dsl.AnnotationCommand{
				{Op: dsl.AnnotRect, ID: "giant", Points: []domain.Point{{X: 0, Y: 0}, {X: 1280, Y: 720}}, Color: "red"},
			}, inset)
			if giantRes.Passed {
				t.Fatalf("anti-gaming failed: giant full-screen box passed %s", spec.ID)
			}

			// Anti-gaming negative 2: transparent invisible boxes (#FF000000) MUST be rejected.
			invisCmds := append([]dsl.AnnotationCommand(nil), goodCmds...)
			for i := range invisCmds {
				invisCmds[i].Color = "#FF000000"
			}
			if invisRes := VerifySandboxAnnotations(spec.ID, invisCmds, inset); invisRes.Passed {
				t.Fatalf("anti-gaming failed: invisible alpha annotations passed %s", spec.ID)
			}

			// Anti-gaming negative 3: 3 duplicate boxes stacked on target 0 ONLY MUST fail 1-to-1 bipartite matching.
			dupCmds := []dsl.AnnotationCommand{goodCmds[0], goodCmds[0], goodCmds[0]}
			dupCmds[1].ID = "dup-1"
			dupCmds[2].ID = "dup-2"
			if dupRes := VerifySandboxAnnotations(spec.ID, dupCmds, inset); dupRes.Passed || len(dupRes.MatchedTargets) != 1 {
				t.Fatalf("anti-gaming failed: stacked duplicates matched %+v", dupRes)
			}

			// Anti-gaming negative 4: shifted coordinates (missing overlay inset compensation) MUST fail.
			wrongInsetRes := VerifySandboxAnnotations(spec.ID, goodCmds, domain.Point{X: 0, Y: 200})
			if wrongInsetRes.Passed {
				t.Fatalf("shifted coordinates unexpectedly passed %s", spec.ID)
			}
		})
	}
}
