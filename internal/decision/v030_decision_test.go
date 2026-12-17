package decision

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestOpenAIDecisionsAndJevAdapters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/decisions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"decisions": []map[string]any{
					{"id": "risk", "value": "medium", "confidence": 0.92},
					{"id": "confirm", "value": true, "confidence": 0.95},
				},
			})
		case "/api/v1/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]string{
						"content": `{"risk":{"value":"high","confidence":0.88}}`,
					}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	qs := []Question{
		{
			Name:         "risk",
			Kind:         KindChoice,
			Instructions: "Classify risk level.",
			Choices: []ChoiceOption{
				{Value: "low", Description: "safe"},
				{Value: "medium", Description: "moderate"},
				{Value: "high", Description: "risky"},
			},
		},
		{
			Name:         "confirm",
			Kind:         KindPredicate,
			Instructions: "Requires confirmation?",
		},
	}

	oa, err := NewOpenAIDecisionEngine(OpenAIDecisionOptions{
		Name:       "openai_decisions",
		BaseURL:    srv.URL + "/v1",
		Model:      "gpt-6-luna",
		SecretFunc: StaticSecret([]byte("sk-proj-test")),
	})
	if err != nil {
		t.Fatalf("NewOpenAIDecisionEngine: %v", err)
	}
	defer oa.Close()

	ans, err := oa.Decide(context.Background(), sampleSafeObs(1, "obs-1"), qs)
	if err != nil {
		t.Fatalf("OpenAI decisions Decide: %v", err)
	}
	if ans["risk"].Choice == nil || *ans["risk"].Choice != "medium" || ans["confirm"].Probability == nil || *ans["confirm"].Probability < 0.9 {
		t.Fatalf("unexpected OpenAI decisions answers: %+v", ans)
	}

	jev, err := NewOpenAIDecisionEngine(OpenAIDecisionOptions{
		Name:       "jev",
		BaseURL:    srv.URL + "/api/v1",
		Model:      "typesafe/jev-1.14",
		SecretFunc: StaticSecret([]byte("sk-or-v1-test")),
	})
	if err != nil {
		t.Fatalf("NewOpenAIDecisionEngine(jev): %v", err)
	}
	defer jev.Close()

	jevAns, err := jev.Decide(context.Background(), sampleSafeObs(1, "obs-2"), qs[:1])
	if err != nil {
		t.Fatalf("Jev Decide: %v", err)
	}
	if jevAns["risk"].Choice == nil || *jevAns["risk"].Choice != "high" {
		t.Fatalf("expected high from Jev, got %+v", jevAns)
	}
}

func TestDirtyGridBFSStallBreakerAndDoneVerifier(t *testing.T) {
	imgA := image.NewRGBA(image.Rect(0, 0, 128, 72))
	imgB := image.NewRGBA(image.Rect(0, 0, 128, 72))
	// Paint a bright button change in the center of imgB.
	for y := 24; y < 48; y++ {
		for x := 40; x < 88; x++ {
			imgB.Set(x, y, color.RGBA{R: 240, G: 240, B: 240, A: 255})
		}
	}
	gA := ComputeLumaGrid64x36(imgA)
	gB := ComputeLumaGrid64x36(imgB)

	tracker := NewDirtyGridTracker(12, 2)
	_ = tracker.ObserveGrid(gA) // baseline

	d1 := tracker.ObserveGrid(gB)
	if d1.ChangedCells == 0 || len(d1.DirtyRects) != 1 || d1.LoopBroken {
		t.Fatalf("expected 1 dirty rect on real change, got %+v", d1)
	}

	// Two consecutive unchanged frames must trigger LoopBroken!
	d2 := tracker.ObserveGrid(gB)
	if d2.ChangedCells != 0 || d2.LoopBroken || d2.StallCount != 1 {
		t.Fatalf("expected stall=1 without break, got %+v", d2)
	}
	d3 := tracker.ObserveGrid(gB)
	if !d3.LoopBroken || d3.StallCount != 2 {
		t.Fatalf("expected LoopBroken on 2nd unchanged frame, got %+v", d3)
	}

	// DoneVerifier rejects hallucinated completion with zero change.
	win := domain.WindowIdentity{WindowID: "w-1", AppID: "com.apple.Notes", Title: "Draft", PID: 42}
	if v := VerifyDoneClaim(DoneEvidence{BeforeWindow: win, AfterWindow: win, PixelDiff: d2}); v.Accepted {
		t.Fatalf("DoneVerifier MUST reject zero-change completion: %+v", v)
	}
	// Accepts when pixel delta or window change exists.
	if v := VerifyDoneClaim(DoneEvidence{BeforeWindow: win, AfterWindow: win, PixelDiff: d1}); !v.Accepted {
		t.Fatalf("DoneVerifier should accept real pixel delta: %+v", v)
	}
	winAfter := win
	winAfter.Title = "Saved"
	if v := VerifyDoneClaim(DoneEvidence{BeforeWindow: win, AfterWindow: winAfter, PixelDiff: d2}); !v.Accepted {
		t.Fatalf("DoneVerifier should accept window title change: %+v", v)
	}
}
