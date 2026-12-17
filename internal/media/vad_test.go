package media

import (
	"testing"
	"time"
)

func TestEnergyVADAdaptiveFloorHysteresisAndEpochReset(t *testing.T) {
	cfg := DefaultEnergyVADConfig()
	cfg.StartMinFrames = 3
	cfg.MinUtteranceFrames = 6
	cfg.EndSilenceFrames = 4
	cfg.MaxUtteranceDur = 400 * time.Millisecond // 20 frames @ 20ms for fast deterministic test

	vad := NewEnergyVAD(1, cfg)

	// 1. Quiet frames adapt noise floor downward smoothly without triggering speech.
	for i := 0; i < 20; i++ {
		dec := vad.ProcessRMS(1, 0.005)
		if dec.Transition != VADNoChange || dec.Active {
			t.Fatalf("quiet frame %d falsely triggered VAD: %+v", i, dec)
		}
	}
	if vad.NoiseFloor() >= 0.009 {
		t.Fatalf("expected adaptive noise floor to drop below 0.009, got %.4f", vad.NoiseFloor())
	}

	// 2. Brief 2-frame click does NOT start speech (StartMinFrames=3).
	vad.ProcessRMS(1, 0.12)
	if dec := vad.ProcessRMS(1, 0.12); dec.Active {
		t.Fatalf("2-frame burst should not trigger speech yet: %+v", dec)
	}
	vad.ProcessRMS(1, 0.005) // resets loud streak

	// 3. Valid utterance: 3 loud start frames + 6 continuing frames + 4 silence frames -> VADSpeechEnded.
	var sawStart, sawEnd bool
	for i := 0; i < 9; i++ {
		dec := vad.ProcessRMS(1, 0.10)
		if dec.Transition == VADSpeechStarted {
			sawStart = true
		}
	}
	if !sawStart {
		t.Fatal("expected VADSpeechStarted")
	}
	for i := 0; i < 4; i++ {
		dec := vad.ProcessRMS(1, 0.004)
		if dec.Transition == VADSpeechEnded {
			sawEnd = true
		}
	}
	if !sawEnd {
		t.Fatal("expected VADSpeechEnded after trailing silence")
	}

	// 4. Max duration safety ceiling emits VADMaxDurationHit (never auto-commits).
	var sawMaxHit bool
	for i := 0; i < 25; i++ {
		dec := vad.ProcessRMS(1, 0.10)
		if dec.Transition == VADMaxDurationHit {
			sawMaxHit = true
			break
		}
	}
	if !sawMaxHit {
		t.Fatal("expected VADMaxDurationHit when utterance exceeds MaxUtteranceDur")
	}

	// 5. Stale epoch frames are dropped after Reset(2).
	vad.Reset(2)
	for i := 0; i < 5; i++ {
		if dec := vad.ProcessRMS(1, 0.25); dec.Active || dec.Transition != VADNoChange {
			t.Fatalf("stale epoch 1 frame was not rejected after Reset(2): %+v", dec)
		}
	}
}

func TestEchoGateUnified180msTailConservativeBargeInAndHeadphonesOptIn(t *testing.T) {
	now := time.Date(2026, 12, 17, 3, 10, 0, 0, time.UTC)
	nowFn := func() time.Time { return now }

	clk := NewPlaybackClock(1, DefaultMixerLatency, DefaultEchoTailSuppression, nowFn)
	gateCfg := DefaultEchoGateConfig()
	gateCfg.Route = AudioRouteUnknown // Conservative default
	gateCfg.VAD.StartMinFrames = 3
	gateCfg.BargeInMinFrames = 3
	gate := NewEchoGate(1, clk, gateCfg)

	// Queue 100ms of 24kHz TTS playback -> audible until +40ms(mixer)+100ms = +140ms;
	// echo tail lasts until +140ms + 180ms (DefaultEchoTailSuppression) = +320ms!
	clk.OnAudioQueued(1, 2400, 24000)

	// During playback + 180ms tail: moderate speaker echo (RMS=0.10) MUST be suppressed under Unknown/Speaker.
	now = now.Add(200 * time.Millisecond) // inside 180ms tail window (200ms < 320ms)
	if !clk.IsEchoSuppressed() {
		t.Fatal("expected PlaybackClock.IsEchoSuppressed() == true inside unified 180ms tail window")
	}
	for i := 0; i < 6; i++ {
		dec := gate.ProcessRMS(1, 0.10)
		if !dec.Suppressed || dec.VAD.Active {
			t.Fatalf("speaker echo frame %d must be suppressed inside 180ms tail: %+v", i, dec)
		}
	}

	// Deliberate near-field loud user barge-in (RMS=0.35 >= 0.22 for 3 consecutive frames) overrides speaker gate!
	var sawBargeIn bool
	for i := 0; i < 3; i++ {
		dec := gate.ProcessRMS(1, 0.35)
		if dec.BargeInOverride && !dec.Suppressed {
			sawBargeIn = true
		}
	}
	if !sawBargeIn {
		t.Fatal("expected high-energy near-field barge-in override during speaker gating")
	}

	// Reset and advance past unified 180ms tail (+330ms > +320ms) -> normal speech passes cleanly.
	gate.Reset(2)
	clk.OnStop(2, 100*time.Millisecond)
	now = now.Add(DefaultMixerLatency + DefaultEchoTailSuppression + 10*time.Millisecond)
	if clk.IsEchoSuppressed() {
		t.Fatal("expected echo tail expired after mixerLatency + DefaultEchoTailSuppression (180ms)")
	}
	for i := 0; i < 3; i++ {
		dec := gate.ProcessRMS(2, 0.10)
		if dec.Suppressed {
			t.Fatalf("post-tail frame %d should not be suppressed: %+v", i, dec)
		}
	}

	// Explicit user opt-in AudioRouteHeadphones allows full-duplex hands-free during active playback.
	gate.SetRoute(AudioRouteHeadphones, 3)
	clk.OnStop(3, 0)
	clk.OnAudioQueued(3, 4800, 24000)
	if !clk.IsEchoSuppressed() {
		t.Fatal("expected active playback echo window open")
	}
	var startedFullDuplex bool
	for i := 0; i < 3; i++ {
		dec := gate.ProcessRMS(3, 0.08)
		if dec.Suppressed {
			t.Fatalf("headphones route must not suppress frame %d: %+v", i, dec)
		}
		if dec.VAD.Transition == VADSpeechStarted {
			startedFullDuplex = true
		}
	}
	if !startedFullDuplex {
		t.Fatal("expected full-duplex VADSpeechStarted under AudioRouteHeadphones")
	}
}
