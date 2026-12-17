package ui

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// OrbState selects the semantic visual energy of Dive Makeup's Living Glacier Glass Orb.
type OrbState int

const (
	OrbIdle OrbState = iota
	OrbListening
	OrbPaused
	OrbExec
	OrbSafetyStop
	OrbStopped
)

// RenderGlacierOrb renders Dive Makeup's signature translucent multi-layered optical glass sphere
// directly on the GPU canvas with soft outer aura, seamless radial Oklab crystal body, gently
// orbiting liquid caustic core (zero seam!), soft lower refractive bounce, and pearlescent
// top-left specular crescent. Respects OS + user ReduceMotion and repaints immediately on state changes.
func RenderGlacierOrb(size float32, stateFn func() OrbState, reduceMotionFn func() bool) ui.Element {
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

		// Compute smooth animation phase (frozen calmly at 0 when ReduceMotion is active).
		var phase float64
		if !reduce && (st == OrbIdle || st == OrbListening || st == OrbExec) {
			sec := float64(p.Now().UnixNano()) / 1e9
			switch st {
			case OrbListening:
				phase = sec * 3.4
			case OrbExec:
				phase = sec * 1.9
			default:
				phase = sec * 1.1
			}
			p.AnimationFrame()
		}

		var cCore, cMid, cDeep, cCaustic, cBounce, cHalo s.Color
		switch st {
		case OrbListening:
			cCore = s.Hex("#A7F3D0")
			cMid = s.Hex("#10B981")
			cDeep = s.Hex("#0284C7")
			cCaustic = s.RGBA(110, 231, 183, 0.55)
			cBounce = s.RGBA(56, 189, 248, 0.45)
			cHalo = s.RGBA(16, 185, 129, 0.26)
		case OrbExec:
			cCore = s.Hex("#FEF08A")
			cMid = s.Hex("#F59E0B")
			cDeep = s.Hex("#EA580C")
			cCaustic = s.RGBA(253, 224, 71, 0.50)
			cBounce = s.RGBA(251, 146, 60, 0.45)
			cHalo = s.RGBA(245, 158, 11, 0.25)
		case OrbSafetyStop:
			cCore = s.Hex("#FECACA")
			cMid = s.Hex("#EF4444")
			cDeep = s.Hex("#B91C1C")
			cCaustic = s.RGBA(252, 165, 165, 0.48)
			cBounce = s.RGBA(248, 113, 113, 0.40)
			cHalo = s.RGBA(239, 68, 68, 0.24)
		case OrbPaused, OrbStopped:
			cCore = s.Hex("#E2E8F0")
			cMid = s.Hex("#94A3B8")
			cDeep = s.Hex("#64748B")
			cCaustic = s.RGBA(241, 245, 249, 0.42)
			cBounce = s.RGBA(148, 163, 184, 0.32)
			cHalo = s.RGBA(100, 116, 139, 0.14)
		default: // OrbIdle — signature luminous Glacier Sky-to-Cobalt jewel
			cCore = s.Hex("#BAE6FD")
			cMid = s.Hex("#0EA5E9")
			cDeep = s.Hex("#2563EB")
			cCaustic = s.RGBA(125, 211, 252, 0.56)
			cBounce = s.RGBA(56, 189, 248, 0.48)
			cHalo = s.RGBA(14, 165, 233, 0.24)
		}

		// Subtle organic breathing scale for living states.
		breath := float32(0)
		if !reduce {
			if st == OrbListening {
				breath = float32(math.Sin(phase)) * (r.W * 0.04)
			} else if st == OrbIdle || st == OrbExec {
				breath = float32(math.Sin(phase)) * (r.W * 0.018)
			}
		}

		// 1. Soft diffuse outer aura halo.
		haloR := r.W * 0.50
		p.FillRadialGradient(r, ui.RadialGradient{
			Stops: []ui.GradientStop{
				{Color: cHalo, At: 0.42},
				{Color: s.Transparent, At: 1.0},
			},
			Center: ui.Point{X: 0.5, Y: 0.5},
			Radius: haloR,
		}, haloR)

		// 2. Inset main optical glass sphere (seamless Oklab depth gradient).
		inset := r.W*0.10 - breath*0.5
		if inset < 1 {
			inset = 1
		}
		sphere := ui.Rect{
			X: r.X + inset,
			Y: r.Y + inset,
			W: r.W - inset*2,
			H: r.H - inset*2,
		}
		rad := sphere.W * 0.5
		p.FillRadialGradient(sphere, ui.RadialGradient{
			Stops: []ui.GradientStop{
				{Color: cCore, At: 0.0},
				{Color: cMid, At: 0.56},
				{Color: cDeep, At: 1.0},
			},
			Center: ui.Point{X: 0.34, Y: 0.28},
			Radius: sphere.W * 0.82,
			Oklab:  true,
		}, rad)

		// 3. Seamless orbiting liquid caustic lobe (smooth radial, zero conic seam).
		cx := float32(0.50 + 0.16*math.Cos(phase))
		cy := float32(0.50 + 0.16*math.Sin(phase))
		p.FillRadialGradient(sphere, ui.RadialGradient{
			Stops: []ui.GradientStop{
				{Color: cCaustic, At: 0.0},
				{Color: s.Transparent, At: 0.72},
			},
			Center: ui.Point{X: cx, Y: cy},
			Radius: sphere.W * 0.52,
		}, rad)

		// 4. Soft lower-right internal caustic bounce glow (creates jewel translucency).
		p.FillRadialGradient(sphere, ui.RadialGradient{
			Stops: []ui.GradientStop{
				{Color: cBounce, At: 0.0},
				{Color: s.Transparent, At: 0.70},
			},
			Center: ui.Point{X: 0.72, Y: 0.78},
			Radius: sphere.W * 0.42,
		}, rad)

		// 5. Crisp top-left pearlescent specular glass highlight.
		specW := sphere.W * 0.46
		specH := sphere.H * 0.30
		spec := ui.Rect{
			X: sphere.X + sphere.W*0.14,
			Y: sphere.Y + sphere.H*0.11,
			W: specW,
			H: specH,
		}
		p.FillRadialGradient(spec, ui.RadialGradient{
			Stops: []ui.GradientStop{
				{Color: s.RGBA(255, 255, 255, 0.88), At: 0.0},
				{Color: s.RGBA(255, 255, 255, 0.22), At: 0.62},
				{Color: s.Transparent, At: 1.0},
			},
			Center: ui.Point{X: 0.44, Y: 0.34},
			Radius: specW * 0.62,
		}, specH*0.5)

		// 6. Delicate luminous glass rim stroke.
		p.Border(sphere, s.RGBA(255, 255, 255, 0.72), 1, rad)
	})

	// Guarantee immediate repaint whenever semantic OrbState or ReduceMotion changes,
	// including transitions out of non-animating states (OrbSafetyStop / OrbStopped / ReduceMotion).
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

// RenderVoiceWave draws 5 compact vertical pill bars pulsing smoothly while Listening is active.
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
			p.Fill(bar, s.Hex("#10B981"), barW*0.5)
		}
	})
	if activeFn != nil {
		ui.Watch(activeFn, func(_, _ bool) {
			el.Repaint()
		})
	}
	return el
}
