package privacy

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func FuzzSensitiveClassifierAndSelfPollution(f *testing.F) {
	f.Add("com.apple.Finder", "Documents", false, false, false, "secret", []byte{255, 0, 255, 255, 0, 0, 0, 255}, 16, 16)
	f.Add("1Password", "Vault - Bank", false, false, false, "", []byte{255, 0, 255, 255}, 8, 8)
	f.Add("com.apple.Terminal", "zsh", false, false, true, "bank", []byte{10, 20, 30, 255}, 12, 12)
	f.Add("Safari", "Normal Page", true, false, true, "", []byte{}, 0, 0)
	f.Add("CustomApp", "SecretTitleXYZ987", false, true, false, "CustomKeyword", []byte{255, 0, 255, 100}, 4, 4)

	f.Fuzz(func(t *testing.T, appID, title string, secureInput, sensitiveApp, allowTerm bool, extraKW string, pix []byte, w, h int) {
		pol := DefaultPolicy()
		pol.AllowTerminals = allowTerm
		if strings.TrimSpace(extraKW) != "" {
			pol.SensitiveKeywords = append(pol.SensitiveKeywords, extraKW)
		}

		win := domain.WindowIdentity{
			AppID:         appID,
			Title:         title,
			IsSecureInput: secureInput,
			SensitiveApp:  sensitiveApp,
		}
		res := pol.ClassifyWindow(win)

		// Hard-floor invariants: OS SecureInput or OS-flagged SensitiveApp MUST ALWAYS match as HardFloor.
		if (secureInput || sensitiveApp) && (!res.Matched || !res.HardFloor) {
			t.Fatalf("hard-floor bypass: secure=%v sensitive=%v -> %+v", secureInput, sensitiveApp, res)
		}

		// Redaction invariant: ReasonCode must be a fixed category token, never echoing raw long window titles.
		if len(title) >= 12 && strings.Contains(res.ReasonCode, title) {
			t.Fatalf("ReasonCode leaked raw window title: %q", res.ReasonCode)
		}

		// Self-pollution scan on bounded RGBA image (max 64x64 for fast fuzzing).
		if w < 0 {
			w = -w
		}
		if h < 0 {
			h = -h
		}
		w %= 65
		h %= 65
		if w > 0 && h > 0 {
			img := image.NewRGBA(image.Rect(0, 0, w, h))
			if len(pix) > 0 {
				for i := range img.Pix {
					img.Pix[i] = pix[i%len(pix)]
				}
			}
			sp := DetectSelfPollutionMarker(img, DefaultSelfPollutionConfig())
			if sp.TotalCandidatePixels == 0 && sp.Polluted {
				t.Fatalf("Polluted=true with zero candidate pixels")
			}
			if sp.MatchedPixels > sp.TotalCandidatePixels {
				t.Fatalf("MatchedPixels (%d) > TotalCandidatePixels (%d)", sp.MatchedPixels, sp.TotalCandidatePixels)
			}
		}
	})
}

func BenchmarkDetectSelfPollution(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for y := 0; y < 1080; y++ {
		for x := 0; x < 1920; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 28, G: 36, B: 52, A: 255})
		}
	}
	cfg := DefaultSelfPollutionConfig()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := DetectSelfPollutionMarker(img, cfg)
		if res.Polluted {
			b.Fatalf("unexpected pollution on clean frame")
		}
	}
}
