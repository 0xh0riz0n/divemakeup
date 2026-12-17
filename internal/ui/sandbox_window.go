package ui

import (
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

// SandboxPreviewState drives the interactive offline visual practice sandbox window so users
// see the mock flyer/mixer/expense workspace AND live vector annotations painted directly on it.
type SandboxPreviewState struct {
	Lang       *ui.Signal[Language]
	Theme      *ui.Signal[ThemeMode]
	SandboxID  *ui.Signal[string]
	PassedText *ui.Signal[string]
	OverlayMgr *OverlayManager

	OnRerun   func(sandboxID string)
	OnClose   func()
	OnContext func(ctx *ui.Context)
}

// NewSandboxPreviewState constructs reactive state for the offline visual sandbox preview window.
func NewSandboxPreviewState(langSig *ui.Signal[Language], mgr *OverlayManager) *SandboxPreviewState {
	if langSig == nil {
		langSig = ui.NewSignal(LangZH)
	}
	return &SandboxPreviewState{
		Lang:       langSig,
		Theme:      ui.NewSignal(ThemeLight),
		SandboxID:  ui.NewSignal(tutor.SandboxFlyerAnnotateID),
		PassedText: ui.NewSignal(""),
		OverlayMgr: mgr,
	}
}

// SandboxWindowOptions configures the protected offline visual sandbox preview window.
func SandboxWindowOptions(state *SandboxPreviewState) mygo.WindowOptions {
	title := copyFor(state.Lang.Get()).OnbSandboxWindowTitle
	return mygo.WindowOptions{
		Title:         title,
		Width:         860,
		Height:        580,
		Hidden:        true,
		DisableResize: false,
		Content:       ui.View(func() { RenderSandboxPreview(state) }),
	}
}

var (
	sandboxShell = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(20),
		s.Gap(12),
		s.Background(tokCanvas),
	)
	sandboxHeaderRow = s.Of(
		s.Width(s.Fill),
		s.Gap(10),
		s.Align(s.Center),
	)
	sandboxCanvasStyle = s.Of(
		s.Width(s.Fill),
		s.Grow(1),
		s.Radius(14),
		s.Background(s.Hex("#FFFFFF")),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
		s.Shadow(shadowCard),
	)
)

// RenderSandboxPreview paints the active Clean-Room sandbox workspace (Flyer / GuideFinder / MockForm)
// and projects live annotations from OverlayManager onto the exact scaled target coordinates.
func RenderSandboxPreview(state *SandboxPreviewState) {
	ctx := ui.Current()
	mode := ThemeLight
	if state.Theme != nil {
		mode = state.Theme.Peek()
	}
	applyGlacierTheme(ctx, mode, false)
	if state.Theme != nil {
		ui.Watch(func() ThemeMode { return state.Theme.Get() }, func(next, _ ThemeMode) {
			applyGlacierTheme(ctx, next, false)
		})
	}
	if state.OnContext != nil {
		state.OnContext(ctx)
	}

	version := ui.NewSignal(0)
	var closed atomic.Bool
	subscribed := make(map[*OverlayStore]func())
	ensureSubscribed := func(displayID string) {
		if state.OverlayMgr == nil || closed.Load() {
			return
		}
		st, ok := state.OverlayMgr.StoreFor(displayID)
		if !ok || st == nil {
			return
		}
		if _, exists := subscribed[st]; exists {
			return
		}
		var pending atomic.Bool
		u := st.Subscribe(func() {
			if closed.Load() {
				return
			}
			if pending.CompareAndSwap(false, true) {
				ctx.Post(func() {
					pending.Store(false)
					if closed.Load() {
						return
					}
					version.Update(func(v int) int { return v + 1 })
				})
			}
		})
		subscribed[st] = u
	}
	for _, sb := range tutor.AllSandboxes() {
		ensureSubscribed(sb.DisplayID)
	}
	ui.Watch(func() string { return state.SandboxID.Get() }, func(nextID, _ string) {
		if spec, ok := tutor.SandboxByID(nextID); ok {
			ensureSubscribed(spec.DisplayID)
		}
		version.Update(func(v int) int { return v + 1 })
	})
	ui.OnCleanup(func() {
		closed.Store(true)
		for st, u := range subscribed {
			if u != nil {
				u()
			}
			delete(subscribed, st)
		}
	})

	ui.Column().Style(sandboxShell).Children(func() {
		ui.Row().Style(sandboxHeaderRow).Children(func() {
			renderIconTile(iconLayers, tokAccentSoft, tokAccent)
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(func() string {
					spec, ok := tutor.SandboxByID(state.SandboxID.Get())
					if !ok {
						return copyFor(state.Lang.Get()).OnbSandboxWindowTitle
					}
					if state.Lang.Get() == LangEN {
						return spec.TitleEN
					}
					return spec.TitleZH
				}).Style(stylePageTitle)
				ui.Text(func() string {
					return copyFor(state.Lang.Get()).OnbSandboxTargetLegend
				}).Style(styleMutedCaption)
			})
			ui.Dynamic(func() {
				if txt := strings.TrimSpace(state.PassedText.Get()); txt != "" {
					renderStatusPill(func() string { return txt }, func() statusTone { return toneOK })
				}
			})
		})

		canvas := ui.Box().Style(sandboxCanvasStyle).Draw(func(p *ui.Painter, r ui.Rect) {
			_ = version.Get()
			spec, ok := tutor.SandboxByID(state.SandboxID.Get())
			if !ok {
				spec = tutor.FlyerSandboxSpec()
			}
			paintSandboxWorkspace(p, r, spec, state.Lang.Get())

			if state.OverlayMgr != nil {
				_, rawItems, _ := state.OverlayMgr.SnapshotDisplay(spec.DisplayID)
				if len(rawItems) > 0 {
					scaled := scaleAnnotationsToRect(rawItems, spec.LogicalSize, r)
					PaintAnnotations(p, r, scaled, p.ReduceMotion())
				}
			}
		})
		ui.Watch(func() int {
			_ = state.SandboxID.Get()
			return version.Get()
		}, func(_, _ int) {
			canvas.Repaint()
		})

		ui.Row().Style(sandboxHeaderRow).Children(func() {
			ui.Spacer()
			ui.Row().Style(stylePrimaryPillBtn).Label(func() string { return copyFor(state.Lang.Get()).OnbRunSandboxBtn }).OnClick(func() {
				if state.OnRerun != nil {
					state.OnRerun(state.SandboxID.Get())
				}
			}).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).OnbRunSandboxBtn }).Style(
					s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true),
				)
			})
			ui.Row().Style(styleGhostPillBtn).Label(func() string { return copyFor(state.Lang.Get()).Cancel }).OnClick(func() {
				if state.OnClose != nil {
					state.OnClose()
				}
			}).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).Cancel }).Style(
					s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true),
				)
			})
		})
	})
}

func paintSandboxWorkspace(p *ui.Painter, r ui.Rect, spec tutor.SandboxSpec, lang Language) {
	if p == nil || r.Empty() || spec.LogicalSize.Width <= 0 || spec.LogicalSize.Height <= 0 {
		return
	}
	sx := float64(r.W) / spec.LogicalSize.Width
	sy := float64(r.H) / spec.LogicalSize.Height

	// Clean glacier-white mock app frame.
	p.Fill(r, s.Hex("#F8FBFF"), 14)
	headerRect := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 36}
	p.Fill(headerRect, s.Hex("#EBF2FA"), 14)
	p.Border(r, s.Hex("#DCE6F2"), 1.5, 14)

	title := spec.TitleZH
	if lang == LangEN {
		title = spec.TitleEN
	}
	if tl := p.ShapeText(title, s.Of(s.FontSize(13), s.FontWeight(s.Semibold)), r.W-28); tl != nil {
		p.Text(tl, r.X+16, r.Y+9, s.Hex("#0F172A"))
	}

	// Render each deterministic sandbox target box with crisp readable label.
	for i, tgt := range spec.Targets {
		tr := ui.Rect{
			X: r.X + float32(tgt.LogicalRect.X*sx),
			Y: r.Y + float32(tgt.LogicalRect.Y*sy),
			W: float32(tgt.LogicalRect.Width * sx),
			H: float32(tgt.LogicalRect.Height * sy),
		}
		if tr.W < 24 {
			tr.W = 24
		}
		if tr.H < 20 {
			tr.H = 20
		}
		p.Fill(tr, s.Hex("#FFFFFF"), 10)
		p.Border(tr, s.Hex("#BAE6FD"), 1.5, 10)
		lbl := tgt.TitleZH
		if lang == LangEN {
			lbl = tgt.TitleEN
		}
		if lbl == "" {
			lbl = tgt.PosterText
		}
		if lbl == "" {
			lbl = fmt.Sprintf("Target %d", i+1)
		}
		if lay := p.ShapeText(lbl, s.Of(s.FontSize(11), s.FontWeight(s.Medium)), tr.W-12); lay != nil {
			p.Text(lay, tr.X+8, tr.Y+6, s.Hex("#0369A1"))
		}
		if tgt.PosterText != "" && tgt.PosterText != lbl && tr.H >= 38 {
			if sub := p.ShapeText(tgt.PosterText, s.Of(s.FontSize(10)), tr.W-12); sub != nil {
				p.Text(sub, tr.X+8, tr.Y+24, s.Hex("#475569"))
			}
		}
	}
}

func scaleAnnotationsToRect(cmds []dsl.AnnotationCommand, srcSize domain.Size, dst ui.Rect) []dsl.AnnotationCommand {
	if srcSize.Width <= 0 || srcSize.Height <= 0 || dst.W <= 0 || dst.H <= 0 {
		return cmds
	}
	sx := float64(dst.W) / srcSize.Width
	sy := float64(dst.H) / srcSize.Height
	sMin := sx
	if sy < sMin {
		sMin = sy
	}
	out := make([]dsl.AnnotationCommand, len(cmds))
	for i, cmd := range cmds {
		cp := cloneAnnotation(cmd)
		for j := range cp.Points {
			cp.Points[j].X *= sx
			cp.Points[j].Y *= sy
		}
		if cp.Radius > 0 {
			cp.Radius *= sMin
		}
		out[i] = cp
	}
	return out
}
