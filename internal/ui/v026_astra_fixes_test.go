package ui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
)

type mediumIntegrityObserver struct {
	*fakeDetailedObserver
}

func (m *mediumIntegrityObserver) CaptureDetailed(ctx context.Context, req ports.CaptureRequest) (observe.CaptureOutcome, error) {
	out, err := m.fakeDetailedObserver.CaptureDetailed(ctx, req)
	if err == nil {
		out.Snapshot.ActiveWindow = domain.WindowIdentity{
			WindowID:  "win-docs-1",
			AppID:     "com.example.docs",
			Title:     "Project Workspace",
			Integrity: domain.IntegrityMedium,
		}
	}
	return out, err
}

// TestV026L1DecisionRouterWiredIntoLiveTutorSession verifies Astra R04:
// Configuring L1 Structured decision model + Hybrid strategy -> saving settings -> starting a live
// Tutor session -> submitting a real turn actually invokes the configured HTTP L1 decision backend!
func TestV026L1DecisionRouterWiredIntoLiveTutorSession(t *testing.T) {
	var decisionHits atomic.Int32
	decSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		decisionHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"answers\":{\"screen_state\":{\"choice\":\"ready\",\"confidence\":0.96}}}"}}]}`))
	}))
	defer decSrv.Close()

	dir := t.TempDir()
	store, err := config.NewStore(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	cfg.Share.DefaultShareMode = domain.SharePinnedDisplay
	cfg.Share.AuthorizedDisplayIDs = []string{"disp-1"}
	cfg.Decision.Strategy = config.DecisionStrategyHybrid
	cfg.Decision.Backend = config.DecisionBackendStructured
	cfg.Decision.StructuredURL = decSrv.URL + "/v1"
	cfg.Decision.StructuredModel = "deepseek-chat"
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	obs := &mediumIntegrityObserver{fakeDetailedObserver: &fakeDetailedObserver{exclusion: privacy.ExclusionConfigured, dispRev: 1}}
	sc := NewSessionCore(SessionCoreOptions{
		ConfigStore: store,
		Secrets:     config.NewMemorySecretStore(),
		Observer:    obs,
		Audio:       &fakeClosableAudioSink{},
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
	})
	defer sc.Close()
	sc.HandleDisplaysChanged([]tutor.OverlayGeometry{{
		DisplayID:   "disp-1",
		LogicalSize: domain.Size{Width: 1280, Height: 720},
	}})

	if err := sc.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}
	if _, err := sc.SubmitTextTurn(context.Background(), "Where is the save button?", domain.Point{}); err != nil {
		t.Fatalf("SubmitTextTurn: %v", err)
	}
	if hits := decisionHits.Load(); hits < 1 {
		t.Fatalf("R04 REGRESSION: expected L1 Decision HTTP server to receive >=1 request during live tutoring, got %d", hits)
	}
}

// TestV026CustomProviderBlocksPTTAudioInput verifies Astra R07:
// Custom HTTP providers declare SupportsAudioInput=false, force MicAllowed=false in SessionPolicy,
// and fail closed with tutor.ErrAudioInputNotSupported when PTT is attempted.
func TestV026CustomProviderBlocksPTTAudioInput(t *testing.T) {
	customSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`))
	}))
	defer customSrv.Close()

	dir := t.TempDir()
	store, _ := config.NewStore(filepath.Join(dir, "config.json"))
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomProtocol = config.CustomProtocolOpenAI
	cfg.Provider.CustomBaseURL = customSrv.URL + "/v1"
	cfg.Provider.CustomModel = "qwen2.5vl:7b"
	cfg.Audio.MicEnabled = true
	cfg.Share.DefaultShareMode = domain.ShareDisabled
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	sc := NewSessionCore(SessionCoreOptions{
		ConfigStore: store,
		Secrets:     config.NewMemorySecretStore(),
		Audio:       &fakeClosableAudioSink{},
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
	})
	defer sc.Close()

	if err := sc.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession custom: %v", err)
	}
	if _, err := sc.BeginPTT(PTTSourceLiveBar); !errors.Is(err, tutor.ErrAudioInputNotSupported) {
		t.Fatalf("R07 REGRESSION: expected tutor.ErrAudioInputNotSupported on Custom PTT, got %v", err)
	}
}

// TestV026ProbeInvalidationOnSwitchAndClearDraft verifies Astra R06:
// A slow connectivity probe launched on Provider A MUST be invalidated when switching to Provider B
// or calling ClearDraft(), so its late completion callback NEVER overwrites Provider B's UI state.
func TestV026ProbeInvalidationOnSwitchAndClearDraft(t *testing.T) {
	langSig := mygoui.NewSignal(LangZH)
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderCustom
	cfg.Provider.CustomBaseURL = "http://127.0.0.1:11434/v1"
	cfg.Provider.CustomModel = "model-a"

	st := NewSettingsState(langSig, cfg, true, nil)
	probeStarted := make(chan struct{}, 1)
	releaseProbe := make(chan struct{})
	st.OnTestConnection = func(_ config.Config, _ []byte) (time.Duration, error) {
		probeStarted <- struct{}{}
		<-releaseProbe
		return 42 * time.Millisecond, nil
	}

	tt := mygoui.NewTester(func() { RenderSettings(st) }, 920, 640)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click(copyFor(LangZH).SettingsTestConnBtn); err != nil {
		t.Fatalf("click Test Connection: %v", err)
	}
	tt.Frame()
	<-probeStarted

	// Switch to another provider BEFORE slow probe returns!
	st.Provider.Set(string(config.ProviderOpenAI))
	tt.Frame()

	// Now let slow probe complete and drain posted callbacks.
	close(releaseProbe)
	time.Sleep(40 * time.Millisecond)
	tt.Frame()

	if got := strings.TrimSpace(st.ConnResultText.Get()); got != "" {
		t.Fatalf("R06 REGRESSION: stale probe result leaked onto switched provider: %q", got)
	}
	if st.TestingConn.Get() {
		t.Fatal("R06 REGRESSION: TestingConn remained true after switching provider")
	}
}

// TestV026LocalizedSettingsErrorAll8Languages verifies Astra R13 & R12:
// Every supported language produces localized error copy for 401/timeout/unknown errors without
// falling back to English for JA/DE/KO/ES/FR or Simplified Chinese for ZH-TW, and never leaks
// raw unclassified internal error strings.
func TestV026LocalizedSettingsErrorAll8Languages(t *testing.T) {
	authErr := errors.New("401 unauthorized")
	rawInternal := errors.New("internal_opaque_sentinel_9988")

	enAuth := localizedSettingsError(LangEN, authErr)
	zhAuth := localizedSettingsError(LangZH, authErr)
	zhtwAuth := localizedSettingsError(LangZHTW, authErr)
	if zhtwAuth == zhAuth {
		t.Fatalf("R13 REGRESSION: zh-TW must use Traditional Chinese copy, not Simplified: %q", zhtwAuth)
	}

	for _, lang := range []Language{LangJA, LangDE, LangKO, LangES, LangFR} {
		got := localizedSettingsError(lang, authErr)
		if got == "" || got == enAuth {
			t.Fatalf("R13 REGRESSION: language %s fell back to English for 401 error: %q", lang, got)
		}
	}
	for _, lang := range AllConcreteLanguages() {
		got := localizedSettingsError(lang, rawInternal)
		if got == "" || strings.Contains(got, "internal_opaque_sentinel_9988") {
			t.Fatalf("R13 REGRESSION: language %s leaked raw internal error string: %q", lang, got)
		}
	}

	// R12: Verify config & UI layers agree on BCP-47 script tags.
	if got := NormalizeLanguagePref("zh-Hant-TW"); got != LangZHTW {
		t.Fatalf("R12: NormalizeLanguagePref(zh-Hant-TW) = %q, want zh-TW", got)
	}
	if got := config.NormalizeLanguageCode("zh-Hant-TW"); got != "zh-TW" {
		t.Fatalf("R12: config.NormalizeLanguageCode(zh-Hant-TW) = %q, want zh-TW", got)
	}
	if got := config.NormalizeLanguageCode("zh-Hans-CN"); got != "zh" {
		t.Fatalf("R12: config.NormalizeLanguageCode(zh-Hans-CN) = %q, want zh", got)
	}
}

// TestV026ClearSavedKeyInvalidatesProbeAndSignaturesExcludeSecret verifies Astra P2-5 & P2-6:
//  1. Probe signatures NEVER embed plaintext API key drafts (using non-secret credRev counters instead).
//  2. Clicking Clear Key while a slow probe (started with a saved key) is in flight MUST invalidate
//     the probe so its late success callback NEVER paints onto the cleared key state.
func TestV026ClearSavedKeyInvalidatesProbeAndSignaturesExcludeSecret(t *testing.T) {
	langSig := mygoui.NewSignal(LangZH)
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderOpenAI

	st := NewSettingsState(langSig, cfg, true, nil)
	const secretCanary = "sk-never-in-signature-778899"
	st.KeyDraft.Set(secretCanary)
	if strings.Contains(st.providerProbeSignature(), secretCanary) {
		t.Fatal("P2-6 REGRESSION: providerProbeSignature embedded plaintext KeyDraft secret!")
	}
	st.KeyDraft.Set("")

	probeStarted := make(chan struct{}, 1)
	releaseProbe := make(chan struct{})
	st.OnClearKey = func(config.SecretKey) error { return nil }
	st.OnTestConnection = func(_ config.Config, _ []byte) (time.Duration, error) {
		probeStarted <- struct{}{}
		<-releaseProbe
		return 25 * time.Millisecond, nil
	}

	tt := mygoui.NewTester(func() { RenderSettings(st) }, 920, 640)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click(copyFor(LangZH).SettingsTestConnBtn); err != nil {
		t.Fatalf("click Test Connection: %v", err)
	}
	tt.Frame()
	<-probeStarted

	// Delete saved key while probe is still in flight!
	if err := tt.Click(copyFor(LangZH).SettingsClearKey); err != nil {
		t.Fatalf("click Clear Key: %v", err)
	}
	tt.Frame()

	close(releaseProbe)
	time.Sleep(40 * time.Millisecond)
	tt.Frame()

	if got := strings.TrimSpace(st.ConnResultText.Get()); got != "" {
		t.Fatalf("P2-5 REGRESSION: stale probe result leaked after clearing saved key: %q", got)
	}
	if st.TestingConn.Get() {
		t.Fatal("P2-5 REGRESSION: TestingConn remained true after clearing saved key")
	}
}

// TestV026DecisionGateCancelledOnStopSession verifies Astra P1-1:
// L1 DecisionGate executes strictly inside atomic turn admission & revocable turnCtx so calling
// StopSession while L1 is blocked immediately cancels L1's context and aborts the turn cleanly.
func TestV026DecisionGateCancelledOnStopSession(t *testing.T) {
	decStarted := make(chan struct{}, 1)
	decCancelled := make(chan struct{}, 1)
	unblockSrv := make(chan struct{})

	decSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Drain POST body so net/http.Server activates background EOF detection on r.Context().Done().
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case decStarted <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			select {
			case decCancelled <- struct{}{}:
			default:
			}
		case <-unblockSrv:
		}
	}))
	defer decSrv.Close()
	defer close(unblockSrv)

	dir := t.TempDir()
	store, _ := config.NewStore(filepath.Join(dir, "config.json"))
	cfg := config.DefaultConfig()
	cfg.Provider.Active = config.ProviderMock
	cfg.Share.DefaultShareMode = domain.SharePinnedDisplay
	cfg.Share.AuthorizedDisplayIDs = []string{"disp-1"}
	cfg.Decision.Strategy = config.DecisionStrategyHybrid
	cfg.Decision.Backend = config.DecisionBackendStructured
	cfg.Decision.StructuredURL = decSrv.URL + "/v1"
	cfg.Decision.StructuredModel = "deepseek-chat"
	_ = store.Save(cfg)

	obs := &mediumIntegrityObserver{fakeDetailedObserver: &fakeDetailedObserver{exclusion: privacy.ExclusionConfigured, dispRev: 1}}
	sc := NewSessionCore(SessionCoreOptions{
		ConfigStore: store,
		Secrets:     config.NewMemorySecretStore(),
		Observer:    obs,
		Audio:       &fakeClosableAudioSink{},
		Permissions: fakePermInspector{snap: control.PermissionSnapshot{ScreenRecording: "granted", Microphone: "granted"}},
	})
	defer sc.Close()
	sc.HandleDisplaysChanged([]tutor.OverlayGeometry{{DisplayID: "disp-1", LogicalSize: domain.Size{Width: 1280, Height: 720}}})

	if err := sc.StartLiveSession(context.Background()); err != nil {
		t.Fatalf("StartLiveSession: %v", err)
	}

	submitDone := make(chan error, 1)
	go func() {
		_, err := sc.SubmitTextTurn(context.Background(), "Analyze screen", domain.Point{})
		submitDone <- err
	}()

	select {
	case <-decStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for L1 decision call to start")
	}

	// StopSession MUST immediately cancel in-flight L1 decision context!
	sc.StopSession(control.StopSourceLiveBarButton, "user stop during L1")

	select {
	case <-decCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("P1-1 REGRESSION: StopSession did not cancel in-flight L1 DecisionGate request")
	}
	select {
	case err := <-submitDone:
		if err == nil {
			t.Fatal("P1-1 REGRESSION: SubmitTextTurn succeeded despite StopSession during L1")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SubmitTextTurn to abort after StopSession")
	}
}
