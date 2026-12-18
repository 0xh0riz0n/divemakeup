package ui

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// OrbState selects the semantic mood of Dive Makeup's flat mascot ("Dive").
type OrbState int

const (
	OrbIdle OrbState = iota
	OrbListening
	OrbPaused
	OrbExec
	OrbSafetyStop
	OrbStopped
)

// mascotPalette is the flat two-tone body gradient plus face ink for each OrbState. Status is always
// paired with the LiveBar's text label, never conveyed by color alone.
type mascotPalette struct {
	top, bottom, ink, halo s.Color
}

func mascotColors(st OrbState) mascotPalette {
	switch st {
	case OrbListening:
		return mascotPalette{s.Hex("#5EEAD4"), s.Hex("#0EA5A4"), s.Hex("#06343A"), s.RGBA(20, 184, 166, 0.22)}
	case OrbExec:
		return mascotPalette{s.Hex("#FCD34D"), s.Hex("#F59E0B"), s.Hex("#4A2A04"), s.RGBA(245, 158, 11, 0.20)}
	case OrbSafetyStop:
		return mascotPalette{s.Hex("#FCA5A5"), s.Hex("#EF4444"), s.Hex("#4C0B0B"), s.RGBA(239, 68, 68, 0.20)}
	case OrbPaused, OrbStopped:
		return mascotPalette{s.Hex("#CBD5E1"), s.Hex("#94A3B8"), s.Hex("#1E293B"), s.RGBA(100, 116, 139, 0.14)}
	default:
		return mascotPalette{s.Hex("#38BDF8"), s.Hex("#2563EB"), s.Hex("#0B1B4D"), s.RGBA(37, 99, 235, 0.16)}
	}
}

// RenderGlacierOrb draws Dive Makeup's flat Fluent-style mascot: a two-tone gradient disc with a simple
// face whose expression follows the session state (happy arcs when idle, open attentive eyes while
// listening or acting, sleepy lines when paused/stopped, alert dots on a safety stop). It bobs and blinks
// gently, listening adds a soft pulsing halo, and every motion freezes under OS or user Reduce Motion.
// There is no 3D shading, specular highlight, or glass: the character matches the onboarding art.
func RenderGlacierOrb(size float32, stateFn func() OrbState, reduceMotionFn func() bool) ui.Element {
	// Reused per mascot instance so the always-visible animation allocates no paths per frame.
	var eyePaths [2]ui.Path
	var mouthPath ui.Path
	el := ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		if p == nil || r.Empty() {
			return
		}
		st := OrbIdle
		if stateFn != nil {
			st = stateFn()
		}
		reduce := p.ReduceMotion()
		if reduceMotionFn != nil && reduceMotionFn() {
			reduce = true
		}
		pal := mascotColors(st)

		var sec float64
		animating := !reduce && (st == OrbIdle || st == OrbListening || st == OrbExec)
		if animating {
			sec = float64(p.Now().UnixNano()) / 1e9
			if st == OrbListening {
				p.AnimationFrame()
			} else {
				p.AnimationFrameRate(30) // slow idle bob needs no display-rate repaint
			}
		}

		cx := r.X + r.W*0.5
		cy := r.Y + r.H*0.5
		radius := r.W * 0.40

		// Gentle bob (idle/exec) or lively bounce (listening).
		if animating {
			amp := float64(r.W) * 0.025
			freq := 1.6
			if st == OrbListening {
				amp = float64(r.W) * 0.035
				freq = 3.2
			}
			cy += float32(math.Sin(sec*freq) * amp)
		}

		// Soft flat halo: static for idle, breathing while listening.
		haloR := r.W * 0.5
		if st == OrbListening && animating {
			haloR = r.W * float32(0.44+0.06*(0.5+0.5*math.Sin(sec*4.2)))
		}
		if st == OrbListening || st == OrbSafetyStop {
			p.Fill(ui.Rect{X: cx - haloR, Y: r.Y + r.H*0.5 - haloR, W: haloR * 2, H: haloR * 2}, pal.halo, haloR)
		}

		body := ui.Rect{X: cx - radius, Y: cy - radius, W: radius * 2, H: radius * 2}
		p.FillGradient(body, ui.LinearGradient{From: pal.top, To: pal.bottom, Angle: 155, Oklab: true}, radius)

		// Face geometry (relative to body).
		eyeDX := radius * 0.36
		eyeY := cy - radius*0.04
		eyeW := radius * 0.26
		stroke := radius * 0.14
		if stroke < 1.4 {
			stroke = 1.4
		}

		// Blink every ~3.8s for ~140ms when eyes are open.
		blink := float32(1)
		if animating && (st == OrbListening || st == OrbExec) {
			if math.Mod(sec, 3.8) < 0.14 {
				blink = 0.15
			}
		}

		for i, side := range [2]float32{-1, 1} {
			ex := cx + side*eyeDX
			switch st {
			case OrbIdle:
				// Happy closed arcs (∩).
				path := eyePaths[i].Reset().MoveTo(ex-eyeW*0.5, eyeY+eyeW*0.22).
					QuadTo(ex, eyeY-eyeW*0.62, ex+eyeW*0.5, eyeY+eyeW*0.22)
				p.StrokePath(path, stroke, pal.ink)
			case OrbPaused, OrbStopped:
				// Sleepy flat lines.
				p.Line(ex-eyeW*0.46, eyeY+eyeW*0.1, ex+eyeW*0.46, eyeY+eyeW*0.1, stroke, pal.ink)
			default:
				// Open attentive eyes (listening / exec / safety).
				eh := eyeW * 0.78 * blink
				if eh < stroke {
					eh = stroke
				}
				ew := eyeW * 0.62
				if st == OrbSafetyStop {
					ew *= 0.82
					eh = eyeW * 0.62
				}
				p.Fill(ui.Rect{X: ex - ew*0.5, Y: eyeY - eh*0.5, W: ew, H: eh}, pal.ink, ew*0.5)
			}
		}

		// A small mouth only when speaking-ready states need extra expression.
		switch st {
		case OrbListening:
			mw := radius * 0.30
			my := cy + radius*0.34
			path := mouthPath.Reset().MoveTo(cx-mw*0.5, my).QuadTo(cx, my+mw*0.55, cx+mw*0.5, my)
			p.StrokePath(path, stroke*0.85, pal.ink)
		case OrbSafetyStop:
			mw := radius * 0.18
			my := cy + radius*0.38
			p.Line(cx-mw*0.5, my, cx+mw*0.5, my, stroke*0.85, pal.ink)
		}
	})

	if stateFn != nil {
		ui.Watch(stateFn, func(_, _ OrbState) {
			el.Repaint()
		})
	}
	if reduceMotionFn != nil {
		ui.Watch(reduceMotionFn, func(_, _ bool) {
			el.Repaint()
		})
	}
	return el
}

// RenderVoiceWave draws 5 compact rounded bars pulsing smoothly while Listening is active.
func RenderVoiceWave(activeFn func() bool, reduceMotionFn func() bool) ui.Element {
	el := ui.Box().Style(s.Width(26), s.Height(18), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		if p == nil || r.Empty() || activeFn == nil || !activeFn() {
			return
		}
		reduce := p.ReduceMotion()
		if reduceMotionFn != nil && reduceMotionFn() {
			reduce = true
		}
		var t float64
		if !reduce {
			t = float64(p.Now().UnixNano()) / 1e9 * 7.5
			p.AnimationFrame()
		}
		baseH := [5]float32{0.35, 0.72, 1.0, 0.68, 0.40}
		barW := float32(3)
		gap := float32(2.5)
		totalW := float32(5)*barW + float32(4)*gap
		startX := r.X + (r.W-totalW)*0.5
		for i := 0; i < 5; i++ {
			frac := baseH[i]
			if !reduce {
				wave := float32(0.5 + 0.5*math.Sin(t+float64(i)*1.15))
				frac = 0.28 + 0.72*wave*baseH[i]
			}
			h := r.H * frac
			if h < 4 {
				h = 4
			}
			bar := ui.Rect{
				X: startX + float32(i)*(barW+gap),
				Y: r.Y + (r.H-h)*0.5,
				W: barW,
				H: h,
			}
			p.Fill(bar, s.Hex("#0EA5A4"), barW*0.5)
		}
	})
	if activeFn != nil {
		ui.Watch(activeFn, func(_, _ bool) {
			el.Repaint()
		})
	}
	return el
}
