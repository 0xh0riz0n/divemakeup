package ui

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/dsl"
)

// ReplayStep represents a single sanitized historical task step for native GPU Replay scrubbing.
// By design, internal/ui never imports internal/store or internal/broker (ADR-0002 M1 allowlist).
type ReplayStep struct {
	Seq         int
	ActionID    string
	ActionKind  string
	Summary     string
	Outcome     string
	Verified    bool
	LatencyMS   float64
	Annotations []dsl.AnnotationCommand
}

// ReplayStore is a pure lock-protected Go timeline backing the native Replay window.
type ReplayStore struct {
	mu     sync.RWMutex
	taskID string
	title  string
	steps  []ReplayStep
	index  int
}

// NewReplayStore creates an empty ReplayStore.
func NewReplayStore() *ReplayStore {
	return &ReplayStore{}
}

// Load replaces the active replay timeline and resets the playhead to step 0.
func (r *ReplayStore) Load(taskID, title string, steps []ReplayStep) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.taskID = taskID
	r.title = title
	r.steps = make([]ReplayStep, len(steps))
	for i, st := range steps {
		st.Annotations = slices.Clone(st.Annotations)
		r.steps[i] = st
	}
	r.index = 0
}

// Count returns the total number of loaded replay steps.
func (r *ReplayStore) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.steps)
}

// Current returns the currently selected step (if any), its 0-based index, and total step count.
func (r *ReplayStore) Current() (ReplayStep, int, int, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.steps) == 0 || r.index < 0 || r.index >= len(r.steps) {
		return ReplayStep{}, 0, len(r.steps), false
	}
	st := r.steps[r.index]
	st.Annotations = slices.Clone(st.Annotations)
	return st, r.index, len(r.steps), true
}

// Next advances the playhead by one step (clamped at len-1).
func (r *ReplayStore) Next() (ReplayStep, int, int, bool) {
	r.mu.Lock()
	if len(r.steps) > 0 && r.index < len(r.steps)-1 {
		r.index++
	}
	r.mu.Unlock()
	return r.Current()
}

// Prev moves the playhead back by one step (clamped at 0).
func (r *ReplayStore) Prev() (ReplayStep, int, int, bool) {
	r.mu.Lock()
	if r.index > 0 {
		r.index--
	}
	r.mu.Unlock()
	return r.Current()
}

// Reset jumps back to step 0.
func (r *ReplayStore) Reset() (ReplayStep, int, int, bool) {
	r.mu.Lock()
	r.index = 0
	r.mu.Unlock()
	return r.Current()
}

// ReplayUIState holds reactive MyGo Signals for the 100% Native GPU Replay timeline window.
// All Signal writes MUST occur on the Replay window UI thread via ui.Context.Post (AGENTS.md §3.4).
type ReplayUIState struct {
	Lang            *ui.Signal[Language]
	Theme           *ui.Signal[ThemeMode]
	TaskHeader      *ui.Signal[string]
	StepCounter     *ui.Signal[string]
	StepDetail      *ui.Signal[string]
	ExclusionBanner *ui.Signal[string]

	Store                *ReplayStore
	IsSharingActive      func() bool // Optional: when explicitly false, live capture is inactive so Replay doesn't emit spurious pause banners.
	ExclusionVerifier    func() bool
	OnSuspendSharing     func(reason string) bool // Returns true ONLY when screen sharing is confirmed suspended.
	OnProjectAnnotations func(cmds []dsl.AnnotationCommand)
	OnClearOverlay       func()
	OnClose              func()
	OnContext            func(ctx *ui.Context)
}

// NewReplayUIState initializes reactive signals for the Native GPU Replay timeline.
func NewReplayUIState(langSig *ui.Signal[Language], store *ReplayStore) *ReplayUIState {
	if langSig == nil {
		langSig = ui.NewSignal(LangZH)
	}
	if store == nil {
		store = NewReplayStore()
	}
	c := copyFor(langSig.Get())
	return &ReplayUIState{
		Lang:            langSig,
		Theme:           ui.NewSignal(ThemeLight),
		TaskHeader:      ui.NewSignal(c.ReplayTitle),
		StepCounter:     ui.NewSignal("0 / 0"),
		StepDetail:      ui.NewSignal(c.ReplayNoSteps),
		ExclusionBanner: ui.NewSignal(""),
		Store:           store,
	}
}

// EnforceCaptureExclusion verifies capture-side self-exclusion before revealing Replay content
// (AGENTS.md §2.4: NEVER rely solely on SetContentProtection(true) on macOS).
// Returns true ONLY when live sharing is inactive, capture exclusion is verified, OR
// OnSuspendSharing explicitly confirms screen sharing has been suspended fail-closed.
func (st *ReplayUIState) EnforceCaptureExclusion() bool {
	if st.IsSharingActive != nil && !st.IsSharingActive() {
		st.ExclusionBanner.Set("")
		return true
	}
	if st.ExclusionVerifier != nil && st.ExclusionVerifier() {
		st.ExclusionBanner.Set("")
		return true
	}
	const reason = "replay capture-side exclusion unverified; screen sharing suspended fail-closed"
	st.ExclusionBanner.Set(copyFor(st.Lang.Get()).ReplayExclusionWarn)
	if st.OnSuspendSharing != nil && st.OnSuspendSharing(reason) {
		return true
	}
	return false
}

// RefreshFromStore updates UI signals on the Replay UI thread and projects the current step's
// read-only annotations onto the OverlayManager ONLY when capture exclusion or sharing suspension
// is confirmed (fail-closed). Returns true ONLY when Replay is safe to display.
func (st *ReplayUIState) RefreshFromStore() bool {
	c := copyFor(st.Lang.Get())
	if !st.EnforceCaptureExclusion() {
		st.TaskHeader.Set(c.ReplayHiddenTitle)
		st.StepCounter.Set("0 / 0")
		st.StepDetail.Set(c.ReplayHiddenDetail)
		if st.OnClearOverlay != nil {
			st.OnClearOverlay()
		}
		return false
	}
	step, idx, total, ok := st.Store.Current()
	if !ok {
		st.StepCounter.Set("0 / 0")
		st.StepDetail.Set(c.ReplayNoSteps)
		if st.OnClearOverlay != nil {
			st.OnClearOverlay()
		}
		return true
	}
	st.StepCounter.Set(fmt.Sprintf("%d / %d", idx+1, total))
	verStr := c.ReplayUnverified
	if step.Verified {
		verStr = c.ReplayVerified
	}
	st.StepDetail.Set(fmt.Sprintf("#%d [%s] %s — %s (%s, %.1f ms)",
		step.Seq, step.ActionKind, step.Summary, step.Outcome, verStr, step.LatencyMS))
	if st.OnProjectAnnotations != nil {
		st.OnProjectAnnotations(step.Annotations)
	}
	return true
}

// ReplayWindowOptions builds options for the 100% Native GPU Replay timeline window (zero WebView).
// Caller MUST also call win.SetContentProtection(true) AND pair with capture-side exclusion verification.
func ReplayWindowOptions(state *ReplayUIState) mygo.WindowOptions {
	title := copyFor(state.Lang.Get()).ReplayTitle
	return mygo.WindowOptions{
		Title:       title,
		Width:       580,
		Height:      270,
		Hidden:      true,
		AlwaysOnTop: true,
		Content:     ui.View(func() { RenderReplay(state) }),
	}
}

// NewReplayWindow creates the Native GPU Replay window and applies SetContentProtection(true)
// as defense-in-depth alongside capture-side exclusion verification in EnforceCaptureExclusion.
func NewReplayWindow(state *ReplayUIState) *mygo.Window {
	win := mygo.NewWindow(ReplayWindowOptions(state))
	applyWindowContentProtection(win)
	return win
}

var (
	replayShell = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(20),
		s.Gap(14),
		s.Background(tokCanvas),
	)
	replayRow = s.Of(
		s.Width(s.Fill),
		s.Gap(8),
		s.Align(s.Center),
	)
)

// RenderReplay renders the 100% Native MyGo Signals Glacier Ceramic Replay timeline panel.
func RenderReplay(state *ReplayUIState) {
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

	ui.Column().Style(replayShell).Children(func() {
		// Header Row
		ui.Row().Style(replayRow).Children(func() {
			renderIconTile(iconPlay, tokAccentSoft, tokAccent)
			ui.Text(state.TaskHeader).Style(stylePageTitle, s.Grow(1))
			renderStatusPill(func() string { return state.StepCounter.Get() }, func() statusTone { return toneAccent })
		})

		// Ceramic Step Detail Card
		ui.Column().Style(styleCard, s.Grow(1)).Children(func() {
			ui.Text(state.StepDetail).Style(s.FontSize(14), s.TextColor(tokInkPrimary))
			ui.Dynamic(func() {
				if warn := strings.TrimSpace(state.ExclusionBanner.Get()); warn != "" {
					renderGlacierDivider()
					ui.Text(warn).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokStatusWarnFg))
				}
			})
		})

		// Clean Playback Controls Row
		ui.Row().Style(replayRow).Children(func() {
			ui.Row().Style(styleGhostPillBtn).Label(func() string { return copyFor(state.Lang.Get()).ReplayPrev }).OnClick(func() {
				state.Store.Prev()
				state.RefreshFromStore()
			}).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).ReplayPrev }).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
			ui.Row().Style(stylePrimaryPillBtn).Label(func() string { return copyFor(state.Lang.Get()).ReplayNext }).OnClick(func() {
				state.Store.Next()
				state.RefreshFromStore()
			}).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).ReplayNext }).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
			})
			ui.Row().Style(styleGhostPillBtn).Label(func() string { return copyFor(state.Lang.Get()).ReplayReset }).OnClick(func() {
				state.Store.Reset()
				state.RefreshFromStore()
			}).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).ReplayReset }).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
			ui.Spacer()
			ui.Row().Style(styleGhostPillBtn).Label(func() string { return copyFor(state.Lang.Get()).ReplayClose }).OnClick(func() {
				if state.OnClearOverlay != nil {
					state.OnClearOverlay()
				}
				if state.OnClose != nil {
					state.OnClose()
				}
			}).Children(func() {
				ui.Text(func() string { return copyFor(state.Lang.Get()).ReplayClose }).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
			})
		})
	})
}
