package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	mygoui "github.com/egoist/mygo/ui"

	mygoadapter "github.com/web-casa/divemakeup/internal/adapters/mygo"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/media"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/privacy"
	"github.com/web-casa/divemakeup/internal/uiclient"
)

const (
	// DefaultTogglePTTHotkey registers via Carbon RegisterEventHotKey (macOS) / Win32 RegisterHotKey
	// (Windows) with zero Input Monitoring or Accessibility TCC prompts.
	DefaultTogglePTTHotkey = "CmdOrCtrl+Shift+Space"
	// DefaultEmergencyStopHotkey immediately ends the active session and clears overlays/audio.
	DefaultEmergencyStopHotkey = "CmdOrCtrl+Shift+Escape"
	maxMicBufferedFrames       = 6000 // ~120s @ 20ms safety ceiling
)

// DesktopAppOptions configures the M1 read-only Tutor desktop application.
type DesktopAppOptions struct {
	Lang                      Language
	ConfigPath                string
	AfterTCCRestart           bool
	ProviderOverride          string // Ephemeral CLI override (mock/qwen/gemini); NEVER written to config.json.
	SandboxID                 string // Optional startup offline sandbox (flyer_annotate/guide_finder/mock_form).
	EnableSelfPollutionMarker bool
	SmokeExit                 bool   // Strictly offline ProviderMock smoke check (zero disk/network touch) -> clean App.Quit.
	LauncherTicketPath        string // Optional one-shot RoleUI launcher control ticket (ADR-0004).
	LauncherTicketPointer     string // Optional non-secret pointer file to RoleUI launcher control ticket (zero-race).
	Logger                    *slog.Logger
}

// mygoPermissionAdapter narrows mygoadapter M1-only permission queries to SessionCore's interface.
type mygoPermissionAdapter struct{}

func (mygoPermissionAdapter) CheckAll() (control.PermissionSnapshot, error) {
	rep, err := mygoadapter.CheckAllM1Permissions()
	if err != nil {
		return control.PermissionSnapshot{
			ScreenRecording: string(mygoadapter.PermissionUnknown),
			Microphone:      string(mygoadapter.PermissionUnknown),
		}, err
	}
	return control.PermissionSnapshot{
		ScreenRecording: string(rep.ScreenRecording),
		Microphone:      string(rep.Microphone),
	}, nil
}

// mygoMicAdapter lazily opens mygoadapter.MicCapturer on first Start(sessionID, epoch) (never touching
// audio hardware prior to App.Run or user interaction; Pi P2-4), binds SessionID + Epoch provenance
// onto every tutor.AudioFrame (Pi P1-1), and aborts fail-closed if maxMicBufferedFrames is exceeded (Pi P2-9).
type mygoMicAdapter struct {
	mu           sync.Mutex
	capturer     *mygoadapter.MicCapturer
	curSessionID string
	buf          []tutor.AudioFrame
	capExceeded  bool
	closed       bool
	stopCh       chan struct{}
	drainWg      sync.WaitGroup
}

func newMyGoMicAdapter() *mygoMicAdapter {
	return &mygoMicAdapter{
		stopCh: make(chan struct{}),
	}
}

func (a *mygoMicAdapter) ensureOpenedLocked() error {
	if a.closed {
		return mygoadapter.ErrMicClosed
	}
	if a.capturer != nil {
		return nil
	}
	capHandle, err := mygoadapter.NewMicCapturer(mygoadapter.MicOptions{
		SampleRate: mygoadapter.DefaultMicSampleRate,
		HighPass:   true,
	})
	if err != nil {
		return err
	}
	a.capturer = capHandle
	a.drainWg.Add(1)
	go func() {
		defer a.drainWg.Done()
		for {
			select {
			case <-a.stopCh:
				return
			case fr, ok := <-capHandle.Frames():
				if !ok {
					return
				}
				a.mu.Lock()
				if a.curSessionID == "" || a.capExceeded {
					a.mu.Unlock()
					continue
				}
				if len(a.buf) >= maxMicBufferedFrames {
					// Fail closed on buffer cap: abort capture and drop buffered audio (never silently truncate; Pi P2-9).
					a.capExceeded = true
					a.buf = nil
					capHandle.Abort()
					a.mu.Unlock()
					continue
				}
				a.buf = append(a.buf, tutor.AudioFrame{
					SessionID: a.curSessionID,
					Epoch:     fr.Epoch,
					PCM16:     fr.PCM16,
				})
				a.mu.Unlock()
			}
		}
	}()
	return nil
}

func (a *mygoMicAdapter) Start(sessionID string, epoch uint64) error {
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("mic: sessionID is required")
	}
	a.mu.Lock()
	if err := a.ensureOpenedLocked(); err != nil {
		a.mu.Unlock()
		return err
	}
	a.curSessionID = sessionID
	a.buf = nil
	a.capExceeded = false
	capHandle := a.capturer
	a.mu.Unlock()
	return capHandle.Start(epoch)
}

func (a *mygoMicAdapter) StopAndCommit() ([]tutor.AudioFrame, error) {
	a.mu.Lock()
	capHandle := a.capturer
	sid := a.curSessionID
	a.mu.Unlock()
	if capHandle == nil {
		return nil, nil
	}

	tail, err := capHandle.StopAndCommit()
	a.mu.Lock()
	capHit := a.capExceeded
	out := slices.Clone(a.buf)
	a.buf = nil
	a.curSessionID = ""
	a.capExceeded = false
	a.mu.Unlock()

	if capHit {
		return nil, ErrPTTBlockedSafety
	}
	if err != nil {
		return nil, err
	}
	if tail != nil && len(tail.PCM16) > 0 && sid != "" {
		out = append(out, tutor.AudioFrame{
			SessionID: sid,
			Epoch:     tail.Epoch,
			PCM16:     tail.PCM16,
		})
	}
	return out, nil
}

func (a *mygoMicAdapter) Abort() {
	a.mu.Lock()
	capHandle := a.capturer
	a.curSessionID = ""
	a.buf = nil
	a.capExceeded = false
	a.mu.Unlock()
	if capHandle != nil {
		capHandle.Abort()
	}
}

func (a *mygoMicAdapter) Close() error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.closed = true
	capHandle := a.capturer
	a.curSessionID = ""
	a.buf = nil
	close(a.stopCh)
	a.mu.Unlock()

	var err error
	if capHandle != nil {
		err = capHandle.Close()
		a.drainWg.Wait()
	}
	return err
}

// DesktopApp wires the M1 read-only Tutor desktop surfaces (LiveBar + per-display GPU ScreenOverlay +
// QuickInput + Settings + Onboarding + Tray + Carbon/Win32 GlobalShortcut) together with SessionCore.
// By design, this package NEVER imports internal/broker or any OS write-execution handle.
type DesktopApp struct {
	Epochs         *domain.EpochController
	State          *control.StateMachine
	LiveBar        *LiveBarState
	Overlay        *OverlayStore
	OverlayManager *OverlayManager
	QuickInput     *QuickInputState
	Settings       *SettingsState
	Onboarding     *OnboardingUIState
	Replay         *ReplayUIState
	Dispatcher     *UIDispatcher
	Core           *SessionCore
	Parser         *dsl.StreamingCommandParser
	Tutor          *tutor.TutorEngine // Retained for offline FlyerAnnotate direct callers & backward compat.
	Logger         *slog.Logger

	opts             DesktopAppOptions
	primaryDisplayID string
	sandboxDisplayID string
	sandboxMu        sync.RWMutex
	sandboxInset     domain.Point

	ipcMu          sync.Mutex
	launcherClient *uiclient.LauncherClient
	brokerClient   *uiclient.BrokerReadClient
	replayLoadGen  atomic.Uint64

	liveBarPTTToken atomic.Uint64
	togglePTTToken  atomic.Uint64
	guidedToScreen  atomic.Bool
	smokeErr        atomic.Value

	stopOnce  sync.Once
	unsub     func()
	done      chan struct{}
	closeDone chan struct{}
}

// NewDesktopApp creates the M0/M1 read-only desktop assembly with default options.
func NewDesktopApp(lang Language, enableSelfPollutionMarker bool, logger *slog.Logger) *DesktopApp {
	return NewDesktopAppWithOptions(DesktopAppOptions{
		Lang:                      lang,
		EnableSelfPollutionMarker: enableSelfPollutionMarker,
		Logger:                    logger,
	})
}

// NewDesktopAppWithOptions constructs the full M1 Step 6A desktop application shell.
func NewDesktopAppWithOptions(opts DesktopAppOptions) *DesktopApp {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Lang != LangEN {
		opts.Lang = LangZH
	}

	epochs := domain.NewEpochController()
	initialEpoch := epochs.Current()
	sm := control.NewStateMachine(initialEpoch)
	disp := NewUIDispatcher()

	// --smoke-exit MUST NEVER read or overwrite user config.json / onboarding.json (Pi P1-4).
	var cfgStore *config.Store
	var onbStore *config.OnboardingStore
	if !opts.SmokeExit {
		if st, err := config.NewStore(opts.ConfigPath); err == nil {
			cfgStore = st
		}
		if p, err := config.OnboardingPathForConfig(opts.ConfigPath); err == nil {
			if st, err := config.NewOnboardingStore(p); err == nil {
				onbStore = st
			}
		}
	}

	secrets := mygoadapter.NewSecretStore(config.DefaultServiceID)

	// Production self-pollution scan mode (Pi P0-1):
	// When --self-pollution-marker=false, use MarkerScanOSExclusionOnly so normal desktop magenta
	// content never causes false SafetyStop while keeping OS exact-WindowID exclusion + OwnWindowRegions
	// masking + ExclusionFailed fail-closed intact.
	markerMode := privacy.MarkerScanOSExclusionOnly
	if opts.EnableSelfPollutionMarker {
		markerMode = privacy.MarkerScanDefault
	}
	obs := observe.New(observe.Options{
		Privacy: privacy.Policy{
			MarkerScanMode: markerMode,
		},
	})

	var audioSink tutor.AudioSink
	var playbackClock *media.PlaybackClock
	if sp, err := mygoadapter.NewStreamingPlayer(24000, 1, 60*time.Second, initialEpoch); err == nil {
		audioSink = sp
		playbackClock = sp.Clock()
	}
	// Lazy mic adapter: does NOT open audio hardware until first BeginPTT (Pi P2-4).
	var micHandle MicCaptureHandle
	if !opts.SmokeExit {
		micHandle = newMyGoMicAdapter()
	}

	ovMgr := NewOverlayManager(initialEpoch, opts.EnableSelfPollutionMarker)
	ov, _ := ovMgr.BindDisplay(
		tutor.SandboxFlyerDisplayID,
		domain.Size{Width: tutor.SandboxFlyerWidth, Height: tutor.SandboxFlyerHeight},
		domain.Point{},
		1,
	)

	sharedLang := mygoui.NewSignal(opts.Lang)
	lb := NewLiveBarStateWithLang(sharedLang, initialEpoch)
	qi := NewQuickInputStateWithLang(sharedLang)

	app := &DesktopApp{
		Epochs:           epochs,
		State:            sm,
		LiveBar:          lb,
		Overlay:          ov,
		OverlayManager:   ovMgr,
		QuickInput:       qi,
		Dispatcher:       disp,
		Parser:           dsl.NewStreamingCommandParser(dsl.ModeTutorOnly),
		Logger:           opts.Logger,
		opts:             opts,
		sandboxDisplayID: tutor.SandboxFlyerDisplayID,
		done:             make(chan struct{}),
		closeDone:        make(chan struct{}),
	}

	core := NewSessionCore(SessionCoreOptions{
		ConfigStore:     cfgStore,
		OnboardingStore: onbStore,
		Secrets:         secrets,
		Observer:        obs,
		Mic:             micHandle,
		Audio:           audioSink,
		PlaybackClock:   playbackClock,
		Permissions:     mygoPermissionAdapter{},
		OverlayManager:  ovMgr,
		Epochs:          epochs,
		State:           sm,
		Logger:          opts.Logger,
		HostOS:          runtime.GOOS,
		MarkerEnabled:   opts.EnableSelfPollutionMarker,
		Callbacks: SessionCoreCallbacks{
			OnIssue: func(iss control.Issue) {
				cp := iss
				app.Dispatcher.Post(WindowRoleLiveBar, func() {
					app.LiveBar.SetIssue(&cp)
				})
			},
			OnIssueCleared: func() {
				app.Dispatcher.Post(WindowRoleLiveBar, func() {
					app.LiveBar.SetIssue(nil)
				})
			},
			OnPhaseChanged: func(phase control.SessionPhase, ep uint64) {
				app.Dispatcher.Post(WindowRoleLiveBar, func() {
					if ep > app.LiveBar.Epoch.Get() {
						app.LiveBar.Epoch.Set(ep)
					}
					app.LiveBar.SetPhase(phase)
				})
			},
			OnPTTChanged: func(active bool, _ PTTSource) {
				app.Dispatcher.Post(WindowRoleLiveBar, func() {
					if !active {
						app.liveBarPTTToken.Store(0)
						app.togglePTTToken.Store(0)
					}
					if app.LiveBar.Listening.Get() != active {
						app.LiveBar.Listening.Set(active)
					}
				})
			},
			OnTranscriptDone: func(ep uint64, turnID, _ string) {
				app.Logger.Info("tutor turn transcript done", "epoch", ep, "turn", turnID)
			},
			OnSandboxVerified: func(res tutor.SandboxResult) {
				st := app.Core.OnboardingState()
				app.Dispatcher.Post(WindowRoleOnboarding, func() {
					if app.Onboarding != nil {
						app.Onboarding.SetCompletedSandboxes(st.CompletedSandboxes)
					}
				})
			},
		},
	})
	app.Core = core

	// Apply ephemeral CLI overrides in memory ONLY (never overwriting user's config.json; Pi P1-4).
	initCfg := core.Config()
	if opts.SmokeExit {
		initCfg.Provider.Active = config.ProviderMock
		initCfg.Share.DefaultShareMode = domain.ShareDisabled
		initCfg.Share.AuthorizedDisplayIDs = []string{}
		_ = core.ApplyEphemeralConfig(initCfg)
	} else if opts.ProviderOverride != "" {
		cand := initCfg.Clone()
		cand.Provider.Active = config.ProviderID(strings.ToLower(strings.TrimSpace(opts.ProviderOverride)))
		if cand.Validate() == nil {
			initCfg = cand
			_ = core.ApplyEphemeralConfig(initCfg)
		}
	}

	// Always run ApplyStartupResume on non-smoke startup so stale PendingTCCRestart markers are consumed/expired (Pi P2-6).
	if !opts.SmokeExit {
		_, _ = core.ApplyStartupResume(opts.AfterTCCRestart)
	}

	keyConfigured := false
	if sk := initCfg.Provider.ActiveSecretKey(); sk != "" {
		if has, err := core.HasAPIKey(sk); err == nil {
			keyConfigured = has
		}
	}
	perms := control.PermissionSnapshot{
		ScreenRecording: string(mygoadapter.PermissionUnknown),
		Microphone:      string(mygoadapter.PermissionUnknown),
	}
	if !opts.SmokeExit {
		perms, _ = mygoPermissionAdapter{}.CheckAll()
	}
	app.Settings = NewSettingsState(sharedLang, initCfg, keyConfigured, nil)
	app.Onboarding = NewOnboardingUIState(sharedLang, core.OnboardingState(), perms)
	app.Replay = NewReplayUIState(sharedLang, NewReplayStore())
	app.Replay.ExclusionVerifier = core.IsExclusionVerified
	app.Replay.OnSuspendSharing = core.SuspendSharingForReplay
	app.Replay.OnClearOverlay = func() {
		app.OverlayManager.ClearAll(app.Epochs.Current())
	}
	app.Replay.OnProjectAnnotations = func(cmds []dsl.AnnotationCommand) {
		ep := app.Epochs.Current()
		app.OverlayManager.ClearAll(ep)
		if len(cmds) == 0 {
			return
		}
		targetDisplay := app.primaryOverlayDisplayID()
		for _, cmd := range cmds {
			_ = app.OverlayManager.Apply(targetDisplay, ep, cmd)
		}
	}

	// Wire per-window UI context registration into UIDispatcher.
	lb.OnContext = func(ctx *mygoui.Context) { app.Dispatcher.RegisterContext(WindowRoleLiveBar, ctx) }
	app.Settings.OnContext = func(ctx *mygoui.Context) { app.Dispatcher.RegisterContext(WindowRoleSettings, ctx) }
	app.Onboarding.OnContext = func(ctx *mygoui.Context) { app.Dispatcher.RegisterContext(WindowRoleOnboarding, ctx) }
	app.Replay.OnContext = func(ctx *mygoui.Context) { app.Dispatcher.RegisterContext(WindowRoleReplay, ctx) }

	// Pre-start offline sandbox when requested, in SmokeExit, or when user config is still default ProviderMock.
	if opts.SmokeExit || opts.SandboxID != "" || initCfg.Provider.Active == config.ProviderMock {
		startSandbox := opts.SandboxID
		if startSandbox == "" {
			startSandbox = tutor.SandboxFlyerAnnotateID
		}
		if _, ok := tutor.SandboxByID(startSandbox); !ok {
			startSandbox = tutor.SandboxFlyerAnnotateID
		}
		if err := core.StartSandboxSession(context.Background(), startSandbox); err == nil {
			core.opMu.Lock()
			app.Tutor = core.activeEngine
			core.opMu.Unlock()
		}
	}

	// Non-blocking coalesced epoch revocation consumer.
	evCh, unsub := epochs.Subscribe()
	app.unsub = unsub
	go func() {
		defer close(app.closeDone)
		for {
			select {
			case <-app.done:
				return
			case ev, ok := <-evCh:
				if !ok {
					return
				}
				sm.OnEpochRevoked(ev.NewEpoch)
				ovMgr.ClearAll(ev.NewEpoch)
				app.Dispatcher.Post(WindowRoleLiveBar, func() {
					if ev.NewEpoch <= lb.Epoch.Get() {
						return
					}
					lb.Epoch.Set(ev.NewEpoch)
					lb.AbortListening()
				})
			}
		}
	}()

	lb.OnStartLive = func() {
		go func() {
			if err := app.Core.StartLiveSession(context.Background()); err != nil {
				app.Logger.Warn("start live session failed", "err", err)
			}
		}()
	}
	lb.OnInterrupt = func() {
		rep := app.Core.InterruptReply(control.StopSourceLiveBarButton, "user clicked Interrupt in LiveBar")
		app.Logger.Info("tutor reply interrupted", "epoch", rep.NewEpoch, "phase", rep.ResultPhase)
	}
	lb.OnStop = func() {
		rep := app.Core.StopSession(control.StopSourceLiveBarButton, "user clicked Stop in LiveBar")
		app.Logger.Info("tutor session stopped", "epoch", rep.NewEpoch, "phase", rep.ResultPhase)
		app.propagateEmergencyStop("LiveBar Stop button")
	}
	lb.OnTogglePTT = func(listening bool) {
		if listening {
			tok, err := app.Core.BeginPTT(PTTSourceLiveBar)
			if err != nil {
				app.Dispatcher.Post(WindowRoleLiveBar, func() { lb.Listening.Set(false) })
				return
			}
			app.liveBarPTTToken.Store(tok)
			return
		}
		tok := app.liveBarPTTToken.Swap(0)
		if tok == 0 {
			return
		}
		go func(t uint64) {
			_, _, _ = app.Core.CommitPTT(context.Background(), PTTSourceLiveBar, t)
		}(tok)
	}
	lb.OnAbortPTT = func() {
		tok := app.liveBarPTTToken.Swap(0)
		app.Core.AbortPTT(PTTSourceLiveBar, tok, false)
	}

	// Wire Settings callbacks to SessionCore ReauthGate & write-only SecretStore.
	app.Settings.OnSaveKey = func(key config.SecretKey, rawBytes []byte) error {
		return app.Core.SaveAPIKey(key, rawBytes)
	}
	app.Settings.OnClearKey = func(key config.SecretKey) error {
		return app.Core.SaveAPIKey(key, nil)
	}
	app.Settings.OnProviderChanged = func(key config.SecretKey) bool {
		if key == "" {
			return false
		}
		has, err := app.Core.HasAPIKey(key)
		return err == nil && has
	}
	app.Settings.OnSaveConfig = func(cfg config.Config) error {
		_, _, err := app.Core.SaveConfig(cfg)
		return err
	}

	return app
}

// StartOfflineSandbox starts the wired offline FlyerAnnotate TutorEngine session (idempotent).
func (a *DesktopApp) StartOfflineSandbox(ctx context.Context) error {
	return a.StartSandbox(ctx, tutor.SandboxFlyerAnnotateID)
}

// StartSandbox activates any of the 3 canonical offline sandboxes (flyer_annotate, guide_finder, mock_form).
func (a *DesktopApp) StartSandbox(ctx context.Context, sandboxID string) error {
	if a.Core.ActiveSandboxID() == sandboxID {
		a.Core.opMu.Lock()
		eng := a.Core.activeEngine
		a.Core.opMu.Unlock()
		if eng != nil && eng.Phase() != control.SessionPhaseStopped {
			return nil
		}
	}
	if err := a.Core.StartSandboxSession(ctx, sandboxID); err != nil {
		return err
	}
	a.Core.opMu.Lock()
	a.Tutor = a.Core.activeEngine
	a.Core.opMu.Unlock()
	if spec, ok := tutor.SandboxByID(sandboxID); ok {
		a.sandboxMu.Lock()
		a.sandboxDisplayID = spec.DisplayID
		a.sandboxMu.Unlock()
		if st, ok := a.OverlayManager.StoreFor(spec.DisplayID); ok {
			a.Overlay = st
		}
	}
	return nil
}

// SubmitSandboxPrompt submits a text prompt paired with a fresh synthetic sandbox observation.
func (a *DesktopApp) SubmitSandboxPrompt(ctx context.Context, text string) (string, error) {
	sandboxID := a.Core.ActiveSandboxID()
	if sandboxID == "" {
		sandboxID = tutor.SandboxFlyerAnnotateID
	}
	if err := a.StartSandbox(ctx, sandboxID); err != nil {
		return "", err
	}
	a.sandboxMu.RLock()
	inset := a.sandboxInset
	a.sandboxMu.RUnlock()
	return a.Core.SubmitTextTurn(ctx, text, inset)
}

// SubmitActivePrompt routes QuickInput prompts cleanly to whichever session is active:
//   - Active live desktop session -> Core.SubmitTextTurn (physical capture + cloud/mock provider);
//   - Active offline sandbox -> Core.SubmitTextTurn (synthetic sandbox observation);
//   - Stopped session -> starts configured live session if BYOK provider is active, else offline sandbox (Pi P1-3).
func (a *DesktopApp) SubmitActivePrompt(ctx context.Context, text string) (string, error) {
	a.sandboxMu.RLock()
	inset := a.sandboxInset
	a.sandboxMu.RUnlock()

	if _, active := a.Core.ActivePolicy(); active {
		return a.Core.SubmitTextTurn(ctx, text, inset)
	}
	cfg := a.Core.Config()
	if cfg.Provider.Active != config.ProviderMock {
		if err := a.Core.StartLiveSession(ctx); err != nil {
			return "", err
		}
		return a.Core.SubmitTextTurn(ctx, text, inset)
	}
	return a.SubmitSandboxPrompt(ctx, text)
}

// Close shuts down SessionCore, Dispatcher, read-only IPC clients, and epoch listeners cleanly.
func (a *DesktopApp) Close() {
	a.stopOnce.Do(func() {
		a.ipcMu.Lock()
		bc := a.brokerClient
		lc := a.launcherClient
		a.brokerClient = nil
		a.launcherClient = nil
		a.ipcMu.Unlock()
		if bc != nil {
			_ = bc.Close()
		}
		if lc != nil {
			_ = lc.Close()
		}
		if a.Core != nil {
			a.Core.SetExtraExcludePIDs(nil)
		}
		a.Dispatcher.Close()
		if a.Core != nil {
			a.Core.Close()
		}
		if a.unsub != nil {
			a.unsub()
		}
		close(a.done)
		<-a.closeDone
	})
}

func (a *DesktopApp) primaryOverlayDisplayID() string {
	a.sandboxMu.RLock()
	physID := a.primaryDisplayID
	sbID := a.sandboxDisplayID
	a.sandboxMu.RUnlock()
	if physID != "" {
		return physID
	}
	if sbID != "" {
		return sbID
	}
	return tutor.SandboxFlyerDisplayID
}

func (a *DesktopApp) propagateEmergencyStop(detail string) {
	a.ipcMu.Lock()
	bc := a.brokerClient
	lc := a.launcherClient
	a.ipcMu.Unlock()
	if bc == nil && lc == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		confirmed := false
		if bc != nil {
			res, err := bc.EmergencyStop(ctx, domain.RevokeEscTerminate, detail)
			if err == nil && res.CleanupErr == "" {
				confirmed = true
			} else {
				a.Logger.Warn("broker direct emergency stop failed; falling back to launcher", "err", err, "cleanup_err", res.CleanupErr)
			}
		}
		// Codex P2-01: Fall back to launcher emergency stop channel whenever direct broker call fails!
		if !confirmed && lc != nil {
			if _, err := lc.EmergencyStop(ctx); err == nil {
				confirmed = true
			} else {
				a.Logger.Warn("launcher fallback emergency stop failed", "err", err)
			}
		}
		if !confirmed {
			a.Dispatcher.Post(WindowRoleLiveBar, func() {
				a.LiveBar.ExecStatusHint.Set("Emergency stop unconfirmed — verify broker process stopped")
			})
		}
	}()
}

func buildOfflineSandboxReplaySteps() (string, string, []ReplayStep) {
	sandboxes := tutor.AllSandboxes()
	steps := make([]ReplayStep, 0, len(sandboxes)*2)
	seq := 1
	for _, sb := range sandboxes {
		var cmds []dsl.AnnotationCommand
		for i, tgt := range sb.Targets {
			cx := tgt.LogicalRect.X + tgt.LogicalRect.Width/2
			cy := tgt.LogicalRect.Y + tgt.LogicalRect.Height/2
			cmds = append(cmds, dsl.AnnotationCommand{
				Op:     dsl.AnnotCircle,
				Points: []domain.Point{{X: cx, Y: cy}},
				Radius: 24,
				Color:  "blue",
				ID:     fmt.Sprintf("replay_%s_%d", sb.ID, i),
			})
		}
		steps = append(steps, ReplayStep{
			Seq:         seq,
			ActionID:    "sandbox-" + sb.ID,
			ActionKind:  "annotate",
			Summary:     fmt.Sprintf("%s (%d targets)", sb.TitleEN, len(sb.Targets)),
			Outcome:     "verified",
			Verified:    true,
			LatencyMS:   1.2,
			Annotations: cmds,
		})
		seq++
	}
	return "offline-sandboxes", "Dive Makeup Offline Sandboxes (Read-Only Replay)", steps
}

func selectOverlayBounds(d mygo.Display) mygo.Rectangle {
	if d.WorkArea.Width > 0 && d.WorkArea.Height > 0 {
		return d.WorkArea
	}
	if d.Bounds.Width > 0 && d.Bounds.Height > 0 {
		return d.Bounds
	}
	return mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 720}
}

func displayIDString(d mygo.Display) string {
	return strconv.FormatInt(d.ID, 10)
}

// Run launches the MyGo native GPU desktop event loop wired to all 5 protected windows,
// dynamic multi-display Overlay rebuild, System Tray, and Carbon/Win32 GlobalShortcut.
func (a *DesktopApp) Run() error {
	defer a.Close()

	var quitting atomic.Bool
	offBeforeQuit := mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) {
		quitting.Store(true)
		a.Settings.ClearDraft()
		mygo.GlobalShortcut.UnregisterAll()
	})
	defer offBeforeQuit()
	offQuitCanceled := mygo.App.OnQuitCanceled(func() {
		quitting.Store(false)
	})
	defer offQuitCanceled()

	mygo.App.WhenReady(func() {
		// 1. LiveBar (non-focusing floating panel) with content protection on all workspaces,
		// anchored cleanly near top-center of the primary display WorkArea.
		liveOpts := LiveBarWindowOptions(a.LiveBar)
		if initDisplays := mygo.Screen.Displays(); len(initDisplays) > 0 {
			prim := initDisplays[0]
			for _, d := range initDisplays {
				if d.Primary {
					prim = d
					break
				}
			}
			wa := selectOverlayBounds(prim)
			x := wa.X + (wa.Width-liveOpts.Width)/2
			if x < wa.X {
				x = wa.X
			}
			y := wa.Y + 18
			liveOpts.Position = &mygo.Point{X: x, Y: y}
		}
		liveWin := mygo.NewWindow(liveOpts)
		applyWindowContentProtection(liveWin)
		liveWin.SetVisibleOnAllWorkspaces(true)
		liveWin.OnBlur(func() {
			a.Dispatcher.Post(WindowRoleLiveBar, func() { a.LiveBar.AbortListening() })
		})
		liveWin.OnHide(func() {
			a.Dispatcher.Post(WindowRoleLiveBar, func() { a.LiveBar.AbortListening() })
		})

		// 2. QuickInput window with explicit SetContentProtection(true).
		inputWin := mygo.NewWindow(QuickInputWindowOptions(a.QuickInput))
		applyWindowContentProtection(inputWin)
		inputWin.OnClose(func(e *mygo.CloseEvent) {
			if quitting.Load() {
				return
			}
			e.PreventDefault()
			inputWin.Hide()
		})

		// 3. Settings window (Password(true) key inputs + explicit SetContentProtection(true) + draft clear on close; Pi P1-5, P2-5).
		// Anchor cleanly below the always-on-top LiveBar on compact laptop displays (e.g. 1280x800) so LiveBar never overlaps Settings.
		settingsOpts := SettingsWindowOptions(a.Settings)
		if initDisplays := mygo.Screen.Displays(); len(initDisplays) > 0 {
			prim := initDisplays[0]
			for _, d := range initDisplays {
				if d.Primary {
					prim = d
					break
				}
			}
			wa := selectOverlayBounds(prim)
			topClearance := wa.Y + 132
			availH := (wa.Y + wa.Height) - topClearance - 16
			if availH >= 420 && settingsOpts.Height > availH {
				settingsOpts.Height = availH
			}
			sx := wa.X + (wa.Width-settingsOpts.Width)/2
			if sx < wa.X+12 {
				sx = wa.X + 12
			}
			sy := wa.Y + (wa.Height-settingsOpts.Height)/2
			if sy < topClearance {
				sy = topClearance
			}
			settingsOpts.Position = &mygo.Point{X: sx, Y: sy}
		}
		settingsWin := mygo.NewWindow(settingsOpts)
		applyWindowContentProtection(settingsWin)
		settingsWin.OnClose(func(e *mygo.CloseEvent) {
			a.Settings.ClearDraft()
			if quitting.Load() {
				return
			}
			e.PreventDefault()
			settingsWin.Hide()
		})

		// 4. Onboarding wizard window with explicit SetContentProtection(true) (Pi P1-5).
		// Anchor cleanly below LiveBar on compact displays (1280x800) so LiveBar never covers the title bar.
		onbOpts := OnboardingWindowOptions(a.Onboarding)
		if initDisplays := mygo.Screen.Displays(); len(initDisplays) > 0 {
			prim := initDisplays[0]
			for _, d := range initDisplays {
				if d.Primary {
					prim = d
					break
				}
			}
			wa := selectOverlayBounds(prim)
			topClearance := wa.Y + 138
			ox := wa.X + (wa.Width-onbOpts.Width)/2
			if ox < wa.X+12 {
				ox = wa.X + 12
			}
			oy := wa.Y + (wa.Height-onbOpts.Height)/2
			if oy < topClearance {
				oy = topClearance
			}
			onbOpts.Position = &mygo.Point{X: ox, Y: oy}
		}
		onbWin := mygo.NewWindow(onbOpts)
		applyWindowContentProtection(onbWin)
		onbWin.OnClose(func(e *mygo.CloseEvent) {
			if quitting.Load() {
				return
			}
			e.PreventDefault()
			onbWin.Hide()
		})

		// 4b. Built-in 100% Native GPU Replay timeline window (fail-closed exclusion + SetContentProtection(true)).
		replayWin := NewReplayWindow(a.Replay)
		closeReplay := func() {
			a.replayLoadGen.Add(1) // Invalidate any in-flight async Replay load (Codex P2-07).
			a.Core.SetReplayVisible(false)
			a.OverlayManager.ClearAll(a.Epochs.Current())
			replayWin.Hide()
		}
		replayWin.OnClose(func(e *mygo.CloseEvent) {
			if quitting.Load() {
				return
			}
			e.PreventDefault()
			closeReplay()
		})
		a.Replay.OnClose = closeReplay

		// 5. Dynamic per-display Overlay windows with complete destroy + security-flag rebuild (Pi P1-7)
		// and on-demand Show/Hide so idle startup NEVER places a full-screen window over user apps.
		overlayWins := make(map[string]*mygo.Window)
		var overlayUnsubs []func()
		clearOverlaySubscriptions := func() {
			for _, unsub := range overlayUnsubs {
				if unsub != nil {
					unsub()
				}
			}
			overlayUnsubs = nil
		}
		bindOverlayWindow := func(did string, bounds mygo.Rectangle, st *OverlayStore) *mygo.Window {
			w := mygo.NewWindow(OverlayWindowOptions(did, bounds, st))
			applyWindowContentProtection(w)
			w.SetVisibleOnAllWorkspaces(true)
			w.SetIgnoreMouseEvents(true)
			overlayWins[did] = w

			var shown atomic.Bool
			shown.Store(st.ShouldShow())
			var syncQueued atomic.Bool
			unsub := st.Subscribe(func() {
				if quitting.Load() {
					return
				}
				want := st.ShouldShow()
				if want == shown.Load() {
					return
				}
				if !syncQueued.CompareAndSwap(false, true) {
					return
				}
				mygo.RunOnMain(func() {
					syncQueued.Store(false)
					if quitting.Load() || overlayWins[did] != w {
						return
					}
					curWant := st.ShouldShow()
					if curWant == shown.Load() {
						return
					}
					if curWant {
						applyWindowContentProtection(w)
						w.SetVisibleOnAllWorkspaces(true)
						w.SetIgnoreMouseEvents(true)
						w.Show()
						shown.Store(true)
					} else {
						w.Hide()
						shown.Store(false)
					}
				})
			})
			overlayUnsubs = append(overlayUnsubs, unsub)
			return w
		}

		rebuildOverlaysOnMain := func() {
			clearOverlaySubscriptions()
			for id, w := range overlayWins {
				if w != nil {
					w.Destroy()
				}
				delete(overlayWins, id)
			}

			displays := mygo.Screen.Displays()
			geoms := make([]tutor.OverlayGeometry, 0, len(displays)+3)
			choices := make([]DisplayChoice, 0, len(displays))

			var primaryBounds mygo.Rectangle
			var primaryInset domain.Point
			if len(displays) > 0 {
				primaryBounds = selectOverlayBounds(displays[0])
				primaryInset = domain.Point{
					X: float64(primaryBounds.X - displays[0].Bounds.X),
					Y: float64(primaryBounds.Y - displays[0].Bounds.Y),
				}
				a.sandboxMu.Lock()
				a.sandboxInset = primaryInset
				a.sandboxMu.Unlock()
			} else {
				primaryBounds = mygo.Rectangle{X: 0, Y: 0, Width: tutor.SandboxFlyerWidth, Height: tutor.SandboxFlyerHeight}
			}

			for _, sb := range tutor.AllSandboxes() {
				geoms = append(geoms, tutor.OverlayGeometry{
					DisplayID:    sb.DisplayID,
					LogicalSize:  sb.LogicalSize,
					OverlayInset: primaryInset,
				})
			}

			for _, d := range displays {
				did := displayIDString(d)
				ovBounds := selectOverlayBounds(d)
				inset := domain.Point{
					X: float64(ovBounds.X - d.Bounds.X),
					Y: float64(ovBounds.Y - d.Bounds.Y),
				}
				geoms = append(geoms, tutor.OverlayGeometry{
					DisplayID:    did,
					LogicalSize:  domain.Size{Width: float64(d.Bounds.Width), Height: float64(d.Bounds.Height)},
					OverlayInset: inset,
				})
				lbl := strings.TrimSpace(d.Label)
				if lbl == "" {
					lbl = fmt.Sprintf("Display %s (%dx%d)", did, d.Bounds.Width, d.Bounds.Height)
				}
				choices = append(choices, DisplayChoice{ID: did, Label: lbl, Primary: d.Primary})
			}

			a.Core.HandleDisplaysChanged(geoms)
			a.Settings.SetDisplays(choices)

			if len(displays) == 0 {
				if st, ok := a.OverlayManager.StoreFor(tutor.SandboxFlyerDisplayID); ok {
					a.Overlay = st
					bindOverlayWindow(tutor.SandboxFlyerDisplayID, primaryBounds, st)
				}
				return
			}
			for _, d := range displays {
				did := displayIDString(d)
				st, ok := a.OverlayManager.StoreFor(did)
				if !ok {
					continue
				}
				ovBounds := selectOverlayBounds(d)
				bindOverlayWindow(did, ovBounds, st)
				if d.Primary {
					a.Overlay = st
					a.sandboxMu.Lock()
					a.primaryDisplayID = did
					a.sandboxMu.Unlock()
				}
			}
		}

		rebuildOverlaysOnMain()
		_ = mygo.Screen.OnDisplaysChanged(func() {
			rebuildOverlaysOnMain()
		})

		openSettings := func() {
			cfg := a.Core.Config()
			keySet := false
			if sk := cfg.Provider.ActiveSecretKey(); sk != "" {
				if has, err := a.Core.HasAPIKey(sk); err == nil {
					keySet = has
				}
			}
			a.Settings.SyncFromConfig(cfg, keySet)
			settingsWin.SetTitle(copyFor(a.Settings.Lang.Get()).SettingsTitle)
			settingsWin.Show()
			settingsWin.Focus()
		}
		openOnboarding := func() {
			onbWin.SetTitle(copyFor(a.Onboarding.Lang.Get()).OnbTitle)
			onbWin.Show()
			onbWin.Focus()
		}
		openReplay := func() {
			gen := a.replayLoadGen.Add(1)
			a.ipcMu.Lock()
			bc := a.brokerClient
			a.ipcMu.Unlock()
			showReplayOnUI := func(taskID, title string, steps []ReplayStep) {
				if a.replayLoadGen.Load() != gen {
					return
				}
				// Codex P1-25 & P2-07: Load store, enforce capture exclusion FIRST, and ONLY reveal
				// TaskHeader / replayWin when exclusion or sharing suspension is confirmed!
				a.Replay.Store.Load(taskID, title, steps)
				if !a.Replay.RefreshFromStore() {
					a.Core.SetReplayVisible(false)
					replayWin.Hide()
					return
				}
				a.Replay.TaskHeader.Set(title)
				a.Core.SetReplayVisible(true)
				replayWin.Show()
				replayWin.Focus()
			}
			if bc == nil {
				tid, title, steps := buildOfflineSandboxReplaySteps()
				a.Dispatcher.Post(WindowRoleReplay, func() { showReplayOnUI(tid, title, steps) })
				return
			}
			go func(client *uiclient.BrokerReadClient) {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				tasks, err := client.ListTasks(ctx, 20)
				if err != nil {
					a.Logger.Warn("load broker tasks for replay failed", "err", err)
					a.Dispatcher.Post(WindowRoleReplay, func() {
						showReplayOnUI("error", "Dive Makeup Replay (Broker Unavailable)", nil)
					})
					return
				}
				if len(tasks) == 0 {
					tid, title, steps := buildOfflineSandboxReplaySteps()
					a.Dispatcher.Post(WindowRoleReplay, func() { showReplayOnUI(tid, title, steps) })
					return
				}
				latest := tasks[0]
				page, err := client.ListTaskSteps(ctx, latest.ID, 0, 50)
				if err != nil {
					a.Logger.Warn("load broker task steps for replay failed", "err", err)
					a.Dispatcher.Post(WindowRoleReplay, func() {
						showReplayOnUI("error", "Dive Makeup Replay (Failed to Load Steps)", nil)
					})
					return
				}
				steps := make([]ReplayStep, 0, len(page.Steps))
				for _, st := range page.Steps {
					steps = append(steps, ReplayStep{
						Seq:         st.Seq,
						ActionID:    st.ActionID,
						ActionKind:  st.ActionKind,
						Summary:     st.Summary,
						Outcome:     st.Outcome,
						Verified:    st.Verified,
						LatencyMS:   st.LatencyMS,
						Annotations: st.Annotations,
					})
				}
				header := fmt.Sprintf("%s [%s]", latest.Title, latest.Status)
				if page.HasMore {
					header += " (+more)"
				}
				a.Dispatcher.Post(WindowRoleReplay, func() { showReplayOnUI(latest.ID, header, steps) })
			}(bc)
		}
		refreshPermissionsUI := func() {
			perms, _ := mygoPermissionAdapter{}.CheckAll()
			a.Onboarding.ScreenPermStatus.Set(perms.ScreenRecording)
			a.Onboarding.MicPermStatus.Set(perms.Microphone)
			st := a.Core.OnboardingState()
			needsRestart := mygoadapter.ScreenRecordingRelaunchRequired(
				runtime.GOOS,
				mygoadapter.PermissionStatus(perms.ScreenRecording),
				a.guidedToScreen.Load(),
			) && st.TCCRestartCount < control.MaxAutoTCCRestarts
			a.Onboarding.ShowRestartButton.Set(needsRestart)
		}
		runTogglePTT := func() {
			if tok := a.togglePTTToken.Swap(0); tok != 0 {
				go func(t uint64) {
					_, _, _ = a.Core.CommitPTT(context.Background(), PTTSourceGlobalToggle, t)
				}(tok)
				return
			}
			tok, err := a.Core.BeginPTT(PTTSourceGlobalToggle)
			if err != nil {
				return
			}
			a.togglePTTToken.Store(tok)
		}

		executeIssueAction := func(action control.IssueActionKind) {
			switch action {
			case control.ActionOpenScreenSettings:
				a.guidedToScreen.Store(true)
				_ = mygoadapter.OpenM1PermissionSettings(mygoadapter.PermissionScreenRecording)
				refreshPermissionsUI()
			case control.ActionOpenMicSettings:
				_ = mygoadapter.OpenM1PermissionSettings(mygoadapter.PermissionMicrophone)
				refreshPermissionsUI()
			case control.ActionRecheckPermissions:
				refreshPermissionsUI()
			case control.ActionRestartAfterTCC:
				if allowed, _ := a.Core.PrepareTCCRestart(); allowed {
					mygo.App.Relaunch("--after-tcc-restart")
				}
			case control.ActionOpenSettings, control.ActionSwitchProvider:
				openSettings()
			case control.ActionTryOfflineSandbox:
				go func() { _ = a.StartSandbox(context.Background(), tutor.SandboxFlyerAnnotateID) }()
			case control.ActionRetrySession, control.ActionResumeWhenSafe:
				go func() { _ = a.Core.StartLiveSession(context.Background()) }()
			case control.ActionEndSession:
				a.Core.StopSession(control.StopSourceLiveBarButton, "user clicked issue End Session")
				a.propagateEmergencyStop("Issue Banner End Session")
			case control.ActionContinueTextOnly, control.ActionDismiss:
				a.LiveBar.SetIssue(nil)
			}
		}

		var tray *mygo.Tray
		trayCB := TrayCallbacks{
			OnShowLiveBar: func() { liveWin.Show() },
			OnStartLive:   func() { go func() { _ = a.Core.StartLiveSession(context.Background()) }() },
			OnTogglePTT:   runTogglePTT,
			OnInterrupt:   func() { a.Core.InterruptReply(control.StopSourceTrayInterrupt, "tray interrupt") },
			OnStopSession: func() {
				a.Core.StopSession(control.StopSourceTrayQuit, "tray end session")
				a.propagateEmergencyStop("Tray Stop Session")
			},
			OnOpenSettings:   openSettings,
			OnOpenOnboarding: openOnboarding,
			OnOpenReplay:     openReplay,
			OnQuit:           func() { mygo.App.Quit() },
		}
		if t, err := SetupTray(a.LiveBar.Lang.Get(), trayCB); err == nil {
			tray = t
		} else {
			a.Logger.Warn("system tray unavailable on host", "err", err)
		}

		a.LiveBar.OnLangChange = func(lang Language) {
			c := copyFor(lang)
			inputWin.SetTitle(c.InputTitle)
			settingsWin.SetTitle(c.SettingsTitle)
			onbWin.SetTitle(c.OnbTitle)
			if tray != nil {
				tray.SetToolTip(c.TrayTooltip)
				tray.SetMenu(BuildTrayMenu(lang, trayCB))
			}
		}
		a.LiveBar.OnOpenInput = func() {
			inputWin.SetTitle(copyFor(a.QuickInput.Lang.Get()).InputTitle)
			inputWin.Show()
			inputWin.Focus()
		}
		a.LiveBar.OnOpenSetting = openSettings
		a.LiveBar.OnOpenGuide = openOnboarding
		a.LiveBar.OnOpenReplay = openReplay
		a.LiveBar.OnIssueAction = executeIssueAction

		// Wire two-step user consent mode switching strictly through dive-launcher's local control socket (ADR-0004).
		a.LiveBar.OnConfirmEnableExec = func() {
			a.ipcMu.Lock()
			lc := a.launcherClient
			a.ipcMu.Unlock()
			if lc == nil {
				return
			}
			go func(client *uiclient.LauncherClient) {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				st, err := client.EnableExecution(ctx, true)
				if err != nil {
					a.Logger.Warn("enable controlled execution failed", "err", err)
					a.Dispatcher.Post(WindowRoleLiveBar, func() {
						a.LiveBar.SetExecMode(false, "Execution unavailable: check OS Accessibility / Input Monitoring permissions")
					})
					return
				}
				if st.ApprovalPID > 0 {
					a.Core.SetExtraExcludePIDs([]int{st.ApprovalPID})
				}
				if st.BrokerTicketPath == "" {
					// Codex P1-24 / P1-11: Roll back execution plane if RoleUI read ticket is missing;
					// only clear ApprovalPID capture exclusion when DisableExecution succeeds.
					if _, dErr := client.DisableExecution(context.Background()); dErr == nil {
						a.Core.SetExtraExcludePIDs(nil)
					}
					a.Dispatcher.Post(WindowRoleLiveBar, func() {
						a.LiveBar.SetExecMode(false, "Execution failed: broker read ticket missing")
					})
					return
				}
				bc, bErr := uiclient.DialBrokerTicket(ctx, st.BrokerTicketPath)
				if bErr != nil {
					a.Logger.Warn("connect RoleUI broker read client failed; rolling back execution", "err", bErr)
					if _, dErr := client.DisableExecution(context.Background()); dErr == nil {
						a.Core.SetExtraExcludePIDs(nil)
					}
					a.Dispatcher.Post(WindowRoleLiveBar, func() {
						a.LiveBar.SetExecMode(false, "Execution failed: broker authentication error")
					})
					return
				}
				a.ipcMu.Lock()
				oldBC := a.brokerClient
				a.brokerClient = bc
				a.ipcMu.Unlock()
				if oldBC != nil {
					_ = oldBC.Close()
				}
				go func(readClient *uiclient.BrokerReadClient) {
					<-readClient.Done()
					a.ipcMu.Lock()
					stillMine := a.brokerClient == readClient
					if stillMine {
						a.brokerClient = nil
					}
					a.ipcMu.Unlock()
					if stillMine {
						a.Dispatcher.Post(WindowRoleLiveBar, func() {
							a.LiveBar.SetExecMode(false, "Broker connection closed — verify status")
						})
					}
				}(bc)
				a.Dispatcher.Post(WindowRoleLiveBar, func() {
					a.LiveBar.SetExecMode(true, "")
				})
			}(lc)
		}
		a.LiveBar.OnDisableExec = func() {
			a.ipcMu.Lock()
			lc := a.launcherClient
			bc := a.brokerClient
			a.brokerClient = nil
			a.ipcMu.Unlock()
			go func() {
				if bc != nil {
					_ = bc.Close()
				}
				var disableErr error
				if lc != nil {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					if _, err := lc.DisableExecution(ctx); err != nil {
						disableErr = err
						a.Logger.Warn("disable controlled execution reported error", "err", err)
					}
				}
				// Codex P1-25: Clear ApprovalPID exclusion ONLY AFTER DisableExecution has confirmed exit!
				if disableErr == nil {
					a.Core.SetExtraExcludePIDs(nil)
					a.Dispatcher.Post(WindowRoleLiveBar, func() {
						a.LiveBar.SetExecMode(false, "")
					})
					return
				}
				a.Dispatcher.Post(WindowRoleLiveBar, func() {
					a.LiveBar.ExecStatusHint.Set("Stop/cleanup unconfirmed — check broker process")
				})
			}()
		}

		// Connect to dive-launcher control socket when spawned under dive-launcher (optional; standalone cmd/dive stays pure M1).
		if a.opts.LauncherTicketPointer != "" || a.opts.LauncherTicketPath != "" {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				var lc *uiclient.LauncherClient
				var err error
				if a.opts.LauncherTicketPointer != "" {
					lc, err = uiclient.DialLauncherTicketPointer(ctx, a.opts.LauncherTicketPointer, 8*time.Second)
				} else {
					lc, err = uiclient.DialLauncherTicket(ctx, a.opts.LauncherTicketPath)
				}
				if err != nil {
					a.Logger.Warn("connect to dive-launcher control IPC failed; staying in pure read-only tutor mode", "err", err)
					return
				}
				// Codex P1-24: Verify first authenticated Status response BEFORE publishing LauncherConnected=true!
				st, sErr := lc.Status(ctx)
				if sErr != nil {
					_ = lc.Close()
					a.Logger.Warn("launcher mutual auth status check failed; staying in pure read-only tutor mode", "err", sErr)
					return
				}
				a.ipcMu.Lock()
				a.launcherClient = lc
				a.ipcMu.Unlock()
				a.Dispatcher.Post(WindowRoleLiveBar, func() {
					a.LiveBar.LauncherConnected.Set(true)
				})
				if st.Mode == "controlled_exec" {
					if st.ApprovalPID > 0 {
						a.Core.SetExtraExcludePIDs([]int{st.ApprovalPID})
					}
					a.Dispatcher.Post(WindowRoleLiveBar, func() {
						a.LiveBar.SetExecMode(true, "")
					})
				}
				<-lc.Done()
				a.ipcMu.Lock()
				if a.launcherClient == lc {
					a.launcherClient = nil
				}
				bc := a.brokerClient
				a.brokerClient = nil
				a.ipcMu.Unlock()
				if bc != nil {
					_ = bc.Close()
				}
				// Codex P1-16: Stop active screen sharing if launcher disappears unexpectedly!
				a.Core.StopSession(control.StopSourceDisconnect, "dive-launcher control connection closed")
				a.Dispatcher.Post(WindowRoleLiveBar, func() {
					a.LiveBar.LauncherConnected.Set(false)
					a.LiveBar.SetExecMode(false, "")
				})
			}()
		}

		a.QuickInput.OnClose = func() { inputWin.Hide() }
		a.QuickInput.OnSubmit = func(text string) {
			inputWin.Hide()
			go func(prompt string) {
				turnID, err := a.SubmitActivePrompt(context.Background(), prompt)
				if err != nil {
					a.Logger.Warn("prompt submission rejected", "epoch", a.Epochs.Current(), "err", err)
					return
				}
				a.Logger.Info("turn submitted", "epoch", a.Epochs.Current(), "turn", turnID, "len", len(prompt))
			}(text)
		}
		a.Settings.OnClose = func() {
			a.Settings.ClearDraft()
			settingsWin.Hide()
		}

		a.Onboarding.OnStart = func() {
			step := a.Core.AdvanceOnboardingFromWelcome()
			a.Onboarding.Step.Set(step)
			refreshPermissionsUI()
		}
		a.Onboarding.OnOpenScreenSetting = func() { executeIssueAction(control.ActionOpenScreenSettings) }
		a.Onboarding.OnOpenMicSetting = func() { executeIssueAction(control.ActionOpenMicSettings) }
		a.Onboarding.OnRecheckPerms = refreshPermissionsUI
		a.Onboarding.OnRestartAfterTCC = func() { executeIssueAction(control.ActionRestartAfterTCC) }
		a.Onboarding.OnSkipOffline = func() {
			_, _ = a.Core.CheckAndAdvanceOnboardingPermissions(false, true)
			step := a.Core.AdvanceOnboardingFromProvider(true)
			a.Onboarding.Step.Set(step)
		}
		a.Onboarding.OnContinuePerms = func() {
			ok, _ := a.Core.CheckAndAdvanceOnboardingPermissions(a.guidedToScreen.Load(), false)
			if ok {
				a.Onboarding.Step.Set(a.Core.OnboardingState().Step)
			}
			refreshPermissionsUI()
		}
		a.Onboarding.OnOpenSettings = openSettings
		a.Onboarding.OnSkipProvider = func() {
			a.Onboarding.Step.Set(a.Core.AdvanceOnboardingFromProvider(true))
		}
		a.Onboarding.OnRunSandbox = func(sandboxID string) {
			go func(id string) {
				if err := a.StartSandbox(context.Background(), id); err != nil {
					return
				}
				if spec, ok := tutor.SandboxByID(id); ok {
					_, _ = a.SubmitSandboxPrompt(context.Background(), spec.PromptEN)
				}
			}(sandboxID)
		}
		a.Onboarding.OnFinish = func() {
			a.Core.CompleteOnboarding()
			a.Onboarding.Step.Set(control.OnboardingStepComplete)
			onbWin.Hide()
			liveWin.Show()
		}

		if !a.opts.SmokeExit {
			if err := mygo.GlobalShortcut.Register(DefaultTogglePTTHotkey, runTogglePTT); err != nil {
				a.Logger.Warn("failed to register toggle-ptt global shortcut", "acc", DefaultTogglePTTHotkey, "err", err)
				iss := control.NewIssue(control.IssueHotkeyUnavailable)
				a.LiveBar.SetIssue(&iss)
			}
			if err := mygo.GlobalShortcut.Register(DefaultEmergencyStopHotkey, func() {
				a.Core.StopSession(control.StopSourceGlobalHotkey, "global emergency stop shortcut")
				a.propagateEmergencyStop("Global Emergency Stop Shortcut")
			}); err != nil {
				a.Logger.Warn("failed to register emergency stop global shortcut", "acc", DefaultEmergencyStopHotkey, "err", err)
				iss := control.NewIssue(control.IssueHotkeyUnavailable)
				a.LiveBar.SetIssue(&iss)
			}
		}

		if !a.opts.SmokeExit && (!a.Core.OnboardingState().Completed || a.opts.AfterTCCRestart) {
			refreshPermissionsUI()
			openOnboarding()
		}

		// Offline-only --smoke-exit: zero disk/network touch, polls pure read-only GradeSandbox (Pi P1-4, P2-9).
		if a.opts.SmokeExit {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				targetSandbox := a.Core.ActiveSandboxID()
				if targetSandbox == "" {
					targetSandbox = tutor.SandboxFlyerAnnotateID
				}
				if _, err := a.SubmitSandboxPrompt(ctx, "smoke verify "+targetSandbox); err != nil {
					a.smokeErr.Store(err)
					mygo.App.Quit()
					return
				}
				deadline := time.Now().Add(4 * time.Second)
				for time.Now().Before(deadline) {
					a.sandboxMu.RLock()
					inset := a.sandboxInset
					a.sandboxMu.RUnlock()
					res := a.Core.GradeSandbox(targetSandbox, inset)
					if res.Passed {
						mygo.App.Quit()
						return
					}
					time.Sleep(25 * time.Millisecond)
				}
				a.smokeErr.Store(fmt.Errorf("smoke-exit: %s deterministic verification did not pass in time", targetSandbox))
				mygo.App.Quit()
			}()
		}
	})

	if err := mygo.App.Run(); err != nil {
		return err
	}
	if v := a.smokeErr.Load(); v != nil {
		if err, ok := v.(error); ok && err != nil {
			return err
		}
	}
	return nil
}
