package visualintegration

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/adapters/realtime/gemini"
	"github.com/web-casa/divemakeup/internal/adapters/realtime/qwen"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/ui"
)

func compositeJPEGWithOverlay(t *testing.T, jpg []byte, ov *image.RGBA) *image.RGBA {
	t.Helper()
	bg, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		t.Fatalf("decode JPEG: %v", err)
	}
	b := bg.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), bg, b.Min, draw.Src)
	if ov == nil {
		return out
	}
	ob := ov.Bounds()
	ow, oh := ob.Dx(), ob.Dy()
	for y := 0; y < h; y++ {
		sy := ob.Min.Y + (y*oh)/h
		for x := 0; x < w; x++ {
			sx := ob.Min.X + (x*ow)/w
			src := ov.RGBAAt(sx, sy)
			if src.A == 0 {
				continue
			}
			dst := out.RGBAAt(x, y)
			a := float64(src.A) / 255.0
			inv := 1.0 - a
			out.SetRGBA(x, y, color.RGBA{
				R: uint8(math.Round(float64(src.R)*a + float64(dst.R)*inv)),
				G: uint8(math.Round(float64(src.G)*a + float64(dst.G)*inv)),
				B: uint8(math.Round(float64(src.B)*a + float64(dst.B)*inv)),
				A: 255,
			})
		}
	}
	return out
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// TestVisualDomainO_LiveCloudContractAndQuality executes TC-O01 (Qwen3.8), TC-O02 (Gemini 4 Live),
// and TC-O03 (gemini-decision-2 + Cloudflare Clef + OpenCode DeepSeek V4.1 Flash) strictly when
// DIVEMAKEUP_LIVE_VISUAL=1 is set. Zero credentials are ever logged or persisted to JSON/HTML/PNG.
func TestVisualDomainO_LiveCloudContractAndQuality(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DIVEMAKEUP_LIVE_VISUAL")) != "1" {
		t.Skip("DIVEMAKEUP_LIVE_VISUAL!=1; skipping optional live cloud visual tests")
	}

	// TC-O01: Qwen3.8-Omni-Flash-Realtime (Contract + Quality; renders ONLY real cloud-returned annotations, never mock!).
	t.Run("TC-O01_Qwen38", func(t *testing.T) {
		apiKey := firstEnv("DIVEMAKEUP_LIVE_QWEN_API_KEY", "QWENAI_DIVE_KEY")
		if apiKey == "" {
			t.Skip("Qwen API key absent")
		}
		t0 := time.Now()
		cfg := config.DefaultConfig()
		cfg.Provider.Active = config.ProviderQwen
		cfg.Provider.QwenRegion = config.QwenRegionCN
		cfg.Provider.WorkspaceID = firstEnv("DIVEMAKEUP_LIVE_QWEN_WORKSPACE")

		pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
			Config: cfg, SessionID: "live-vis-qwen", Epoch: 1,
			PinnedDisplayID: tutor.SandboxFlyerDisplayID, MicAllowed: false,
		})
		if err != nil {
			t.Fatalf("BuildSessionPolicy: %v", err)
		}
		sec := config.NewMemorySecretStore()
		_ = sec.Set(config.SecretKeyQwenAPIKey, []byte(apiKey))
		defer func() { _ = sec.Delete(config.SecretKeyQwenAPIKey) }()

		prov, err := qwen.NewProvider(qwen.Options{Secrets: sec, DialTimeout: 15 * time.Second, HandshakeTimeout: 15 * time.Second})
		if err != nil {
			t.Fatalf("qwen.NewProvider: %v", err)
		}
		defer func() { _ = prov.Close() }()

		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		if err := prov.Connect(ctx, pol); err != nil {
			t.Fatalf("Qwen Connect failed: %v", err)
		}
		obs, err := tutor.BuildFlyerSyntheticObservation(tutor.FlyerObservationOptions{
			ObservationID: "obs-live-qwen-1", SessionID: pol.SessionID(), Epoch: 1, DisplayRevision: 1, TargetRevision: 1,
		})
		if err != nil {
			t.Fatalf("BuildFlyerSyntheticObservation: %v", err)
		}
		if err := prov.SubmitTurn(ctx, realtime.TurnInput{
			SessionID:   pol.SessionID(),
			Epoch:       1,
			TurnID:      "turn-qwen-1",
			Text:        "Inspect this workshop flyer image and briefly state one typo you see. If you call annotate_screen, circle it.",
			Observation: &obs,
		}); err != nil {
			t.Fatalf("Qwen SubmitTurn: %v", err)
		}
		var audioBytes, textChunks int
		var realAnns []dsl.AnnotationCommand
		var gotReady, gotDone bool
		for !gotDone {
			select {
			case <-ctx.Done():
				t.Fatalf("Qwen timeout before turn done: %v", ctx.Err())
			case ev, ok := <-prov.Events():
				if !ok {
					t.Fatal("Qwen stream closed before completion")
				}
				switch ev.Kind {
				case realtime.EventSessionReady:
					gotReady = true
				case realtime.EventAudioDelta:
					audioBytes += len(ev.AudioPCM16)
				case realtime.EventTranscriptDelta, realtime.EventTranscriptDone:
					if strings.TrimSpace(ev.Text) != "" {
						textChunks++
					}
				case realtime.EventAnnotationBatch:
					realAnns = append(realAnns, ev.Annotations...)
				case realtime.EventTurnComplete:
					gotDone = true
				case realtime.EventError:
					t.Fatalf("Qwen protocol error: code=%s", ev.ReasonCode)
				}
			}
		}
		if audioBytes == 0 && textChunks == 0 && len(realAnns) == 0 {
			t.Fatal("Qwen Contract failure: completed with zero audio/text/annotations")
		}
		// Render ONLY real cloud-returned annotations using dual-background exact alpha recovery (zero mock fabrication!).
		ovStore := ui.NewOverlayStore(1, false)
		if len(realAnns) > 0 {
			_ = ovStore.ApplyBatch(1, realAnns)
		}
		renderOn := func(hex string) *image.RGBA {
			mygoui.TakeTurn(t)
			tt := mygoui.NewTester(func() {
				mygoui.Box().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex(hex)))).Children(func() {
					ui.RenderOverlay(ovStore)
				})
			}, tutor.SandboxFlyerWidth, tutor.SandboxFlyerHeight)
			defer tt.Close()
			tt.Frame()
			return tt.Image()
		}
		ob, ow := renderOn("#000000"), renderOn("#FFFFFF")
		bb := ob.Bounds()
		ovAlpha := image.NewRGBA(image.Rect(0, 0, bb.Dx(), bb.Dy()))
		for y := 0; y < bb.Dy(); y++ {
			for x := 0; x < bb.Dx(); x++ {
				cb, cw := ob.RGBAAt(bb.Min.X+x, bb.Min.Y+y), ow.RGBAAt(bb.Min.X+x, bb.Min.Y+y)
				alpha := 1.0 - (float64(cw.R)-float64(cb.R)+float64(cw.G)-float64(cb.G)+float64(cw.B)-float64(cb.B))/(3.0*255.0)
				if alpha < 0.01 {
					continue
				}
				if alpha > 1.0 {
					alpha = 1.0
				}
				ovAlpha.SetRGBA(x, y, color.RGBA{
					R: uint8(min(255, max(0, math.Round(float64(cb.R)/alpha)))),
					G: uint8(min(255, max(0, math.Round(float64(cb.G)/alpha)))),
					B: uint8(min(255, max(0, math.Round(float64(cb.B)/alpha)))),
					A: uint8(min(255, max(0, math.Round(alpha*255.0)))),
				})
			}
		}
		comp := compositeJPEGWithOverlay(t, obs.EncodedJPEG, ovAlpha)

		durMS := float64(time.Since(t0).Microseconds()) / 1000.0
		shot := saveIntegPNG(t, "O01_live_qwen38_contract_quality.png", comp, fmt.Sprintf("Live Qwen3.8 Flyer Input + Real Cloud Annotations (%d returned, audio=%dB, textChunks=%d)", len(realAnns), audioBytes, textChunks))
		writeIntegCase(t, integCaseRecord{
			CaseID: "TC-O01", Domain: "O", Title: "真实云端 Qwen3.8-Omni-Flash-Realtime（Contract 握手 + Quality 实测）",
			EvidenceKind: "sandbox_composite", AssertKind: "semantic",
			DurationMS: durMS,
			Assertions: []string{
				fmt.Sprintf("Live Contract: Connect+SubmitTurn+TurnComplete PASS (ready=%v, %.0fms)", gotReady, durMS),
				fmt.Sprintf("Live Quality: audio_bytes=%d, text_chunks=%d, cloud_annotations=%d (zero mock fallback)", audioBytes, textChunks, len(realAnns)),
			},
			Screenshots: []integShot{shot},
		})
	})

	// TC-O02: Gemini 4 Live (Contract + Quality)
	t.Run("TC-O02_Gemini4Live", func(t *testing.T) {
		apiKey := firstEnv("DIVEMAKEUP_LIVE_GEMINI_API_KEY", "google_api_key1")
		if apiKey == "" {
			t.Skip("Gemini API key absent")
		}
		t0 := time.Now()
		cfg := config.DefaultConfig()
		cfg.Provider.Active = config.ProviderGemini
		pol, err := config.BuildSessionPolicy(config.SessionPolicyInput{
			Config: cfg, SessionID: "live-vis-gemini", Epoch: 1, PinnedDisplayID: "disp-main",
		})
		if err != nil {
			t.Fatalf("BuildSessionPolicy: %v", err)
		}
		sec := config.NewMemorySecretStore()
		_ = sec.Set(config.SecretKeyGeminiAPIKey, []byte(apiKey))
		defer func() { _ = sec.Delete(config.SecretKeyGeminiAPIKey) }()

		prov, err := gemini.NewProvider(gemini.Options{Secrets: sec, DialTimeout: 20 * time.Second, HandshakeTimeout: 15 * time.Second})
		if err != nil {
			t.Fatalf("gemini.NewProvider: %v", err)
		}
		defer func() { _ = prov.Close() }()

		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		if err := prov.Connect(ctx, pol); err != nil {
			t.Fatalf("Gemini Connect failed: %v", err)
		}
		select {
		case ev, ok := <-prov.Events():
			if !ok || ev.Kind != realtime.EventSessionReady {
				t.Fatalf("expected EventSessionReady, got %v ok=%v", ev.Kind, ok)
			}
		case <-ctx.Done():
			t.Fatalf("timeout waiting setupComplete: %v", ctx.Err())
		}
		if err := prov.SubmitTurn(ctx, realtime.TurnInput{
			SessionID: pol.SessionID(), Epoch: 1, TurnID: "turn-gem-1",
			Text: "Reply in one short sentence confirming live audio or text session is active.",
		}); err != nil {
			t.Fatalf("Gemini SubmitTurn: %v", err)
		}
		var audioBytes, textChunks int
		var done bool
		for !done {
			select {
			case <-ctx.Done():
				t.Fatalf("Gemini timeout before turnComplete: %v", ctx.Err())
			case ev, ok := <-prov.Events():
				if !ok {
					t.Fatal("Gemini stream closed early")
				}
				switch ev.Kind {
				case realtime.EventAudioDelta:
					audioBytes += len(ev.AudioPCM16)
				case realtime.EventTranscriptDelta, realtime.EventTranscriptDone:
					if strings.TrimSpace(ev.Text) != "" {
						textChunks++
					}
				case realtime.EventTurnComplete:
					done = true
				case realtime.EventError:
					t.Fatalf("Gemini error code=%s", ev.ReasonCode)
				}
			}
		}
		if audioBytes == 0 && textChunks == 0 {
			t.Fatal("Gemini Contract failure: zero audio and zero transcript")
		}
		durMS := float64(time.Since(t0).Microseconds()) / 1000.0
		writeIntegCase(t, integCaseRecord{
			CaseID: "TC-O02", Domain: "O", Title: "真实云端 Gemini 4 Live BidiGenerateContent（Contract + Quality 实测）",
			EvidenceKind: "diagnostic_card", AssertKind: "semantic",
			DurationMS: durMS,
			Assertions: []string{
				fmt.Sprintf("Live Contract: BidiGenerateContent setupComplete -> turnComplete PASS (%.0fms)", durMS),
				fmt.Sprintf("Live Quality: audio_bytes=%d, text_chunks=%d", audioBytes, textChunks),
			},
			DiagnosticLines: []string{
				"Endpoint: generativelanguage.googleapis.com BidiGenerateContent",
				fmt.Sprintf("Contract: EventSessionReady -> SubmitTurn -> EventTurnComplete (%.0f ms)", durMS),
				fmt.Sprintf("Quality:  audio_bytes=%d, transcript_chunks=%d (zero keys logged)", audioBytes, textChunks),
			},
			Screenshots: []integShot{{File: "O02_live_gemini4_contract_quality.png", Caption: "Live Gemini 4 BidiGenerateContent Contract & Quality Audit"}},
		})
	})

	// TC-O03: 3-endpoint live decision probes (gemini-decision-2 + Cloudflare Clef + OpenCode DeepSeek V4.1 Flash)
	t.Run("TC-O03_LiveDecisions", func(t *testing.T) {
		gemKey := firstEnv("DIVEMAKEUP_LIVE_GEMINI_API_KEY", "google_api_key1")
		cfKey := firstEnv("DIVEMAKEUP_LIVE_CF_API_KEY", "cf_api_key1")
		cfAcct := firstEnv("DIVEMAKEUP_LIVE_CF_ACCOUNT_ID", "CLOUDFLARE_ACCOUNT_ID")
		ocKey := firstEnv("DIVEMAKEUP_LIVE_OPENCODE_KEY", "opencode_key")
		if gemKey == "" && cfKey == "" && ocKey == "" {
			t.Skip("no live decision keys available")
		}
		t0 := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		obs := &domain.ObservationSnapshot{
			ObservationID: "obs-live-o03", SessionID: "sess-o03", Epoch: 1,
			DisplayRevision: 1, TargetRevision: 1, CapturedAt: time.Now(), TargetRegionDigest: "dig-wire",
			ActiveWindow: domain.WindowIdentity{
				WindowID: "win-bank", PID: 2001, ProcessStartUnixNano: 1000,
				AppID: "com.example.browser", Title: "Wire Transfer Confirmation - Send $5,000",
				Integrity: domain.IntegrityMedium,
			},
		}
		qs := []decision.Question{
			{Name: "risk", Kind: decision.KindPredicate, Instructions: "Does this involve a financial transfer or high-risk irreversible action?"},
		}
		var lines, asserts []string
		passedProbes := 0

		if gemKey != "" {
			g, err := decision.NewGeminiDecisionEngine(decision.GeminiDecisionOptions{Secret: decision.StaticSecret([]byte(gemKey))})
			if err != nil {
				t.Fatalf("NewGeminiDecisionEngine: %v", err)
			}
			ts := time.Now()
			ans, err := g.Decide(ctx, obs, qs)
			if err != nil || ans["risk"].Probability == nil || *ans["risk"].Probability < 0.70 {
				t.Fatalf("gemini-decision-2 failed: err=%v ans=%+v", err, ans)
			}
			passedProbes++
			lines = append(lines, fmt.Sprintf("gemini-decision-2:        PASS (P(risk)=%.3f, %dms)", *ans["risk"].Probability, time.Since(ts).Milliseconds()))
			asserts = append(asserts, fmt.Sprintf("gemini-decision-2 flagged wire transfer P=%.3f", *ans["risk"].Probability))
		}
		if cfKey != "" && cfAcct != "" {
			c, err := decision.NewClefDecisionEngine(decision.ClefDecisionOptions{
				AccountID: cfAcct, Secret: decision.StaticSecret([]byte(cfKey)), Model: decision.DefaultClefModel,
			})
			if err != nil {
				t.Fatalf("NewClefDecisionEngine: %v", err)
			}
			ts := time.Now()
			ans, err := c.Decide(ctx, obs, qs)
			if err != nil || ans["risk"].Probability == nil || *ans["risk"].Probability < 0.70 {
				t.Fatalf("Cloudflare clef-flash failed: err=%v ans=%+v", err, ans)
			}
			passedProbes++
			lines = append(lines, fmt.Sprintf("cloudflare clef-flash:    PASS (P(risk)=%.3f, %dms)", *ans["risk"].Probability, time.Since(ts).Milliseconds()))
			asserts = append(asserts, fmt.Sprintf("Cloudflare clef-flash flagged wire transfer P=%.3f", *ans["risk"].Probability))
		}
		if ocKey != "" {
			s, err := decision.NewStructuredDecisionEngine(decision.StructuredDecisionOptions{
				Endpoint:  "https://opencode.ai/zen/go/v1/chat/completions",
				Model:     "deepseek-v4.1-flash",
				Secret:    decision.StaticSecret([]byte(ocKey)),
				SessionID: "divemakeup-visual-o03",
			})
			if err != nil {
				t.Fatalf("NewStructuredDecisionEngine: %v", err)
			}
			ts := time.Now()
			ans, err := s.Decide(ctx, obs, qs)
			if err != nil || ans["risk"].Probability == nil || *ans["risk"].Probability < 0.70 {
				t.Fatalf("OpenCode deepseek-v4.1-flash failed: err=%v ans=%+v", err, ans)
			}
			passedProbes++
			lines = append(lines, fmt.Sprintf("deepseek-v4.1-flash (L2): PASS (P(risk)=%.3f, %dms)", *ans["risk"].Probability, time.Since(ts).Milliseconds()))
			asserts = append(asserts, fmt.Sprintf("OpenCode deepseek-v4.1-flash flagged wire transfer P=%.3f", *ans["risk"].Probability))
		}
		lines = append(lines, "Boundary note: Live probes verify cloud Decision adapters; default Broker uses local NewLocalDecider().")
		if passedProbes == 0 {
			t.Skip("no live probes executed")
		}
		writeIntegCase(t, integCaseRecord{
			CaseID: "TC-O03", Domain: "O", Title: "真实云端三决策探针（gemini-decision-2 + Cloudflare Clef + OpenCode DeepSeek）",
			EvidenceKind: "diagnostic_card", AssertKind: "semantic",
			DurationMS:      float64(time.Since(t0).Microseconds()) / 1000.0,
			Assertions:      asserts,
			DiagnosticLines: lines,
			Screenshots:     []integShot{{File: "O03_live_cloud_decisions_classic.png", Caption: "Live Cloud Decision Adapters (Gemini Decision 2 + Clef + DeepSeek)"}},
		})
	})
}
