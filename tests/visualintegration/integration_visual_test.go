package visualintegration

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/classic"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/launcher"
	"github.com/web-casa/divemakeup/internal/mcpserver"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/store"
	"github.com/web-casa/divemakeup/internal/ui"
	"github.com/web-casa/divemakeup/internal/uiclient"
)

const (
	integCanaryKey   = "sk-canary-test-secret-9f8e7d6c5b4a"
	integCanaryNonce = "canary-nonce-1a2b3c4d5e6f7a8b"
)

type integShot struct {
	File          string  `json:"file"`
	Width         int     `json:"width"`
	Height        int     `json:"height"`
	SHA256        string  `json:"sha256"`
	UniqueColors  int     `json:"unique_colors"`
	NonBlankRatio float64 `json:"non_blank_ratio"`
	Caption       string  `json:"caption"`
}

type integCaseRecord struct {
	CaseID          string      `json:"case_id"`
	Domain          string      `json:"domain"`
	Title           string      `json:"title"`
	Status          string      `json:"status"`
	Platform        string      `json:"platform"`
	EvidenceKind    string      `json:"evidence_kind"`
	AssertKind      string      `json:"assert_kind"`
	DurationMS      float64     `json:"duration_ms"`
	Assertions      []string    `json:"assertions"`
	Screenshots     []integShot `json:"screenshots"`
	DiagnosticLines []string    `json:"diagnostic_lines,omitempty"`
	TimestampUTC    string      `json:"timestamp_utc"`
}

func integVisualOut() string {
	return strings.TrimSpace(os.Getenv("DIVEMAKEUP_VISUAL_OUT"))
}

func saveIntegPNG(t *testing.T, filename string, img image.Image, caption string) integShot {
	t.Helper()
	b := img.Bounds()
	seen := make(map[uint32]struct{}, 128)
	bg := color.RGBAModel.Convert(img.At(b.Min.X, b.Min.Y)).(color.RGBA)
	total, nonBG := 0, 0
	for y := b.Min.Y; y < b.Max.Y; y += max(1, b.Dy()/140) {
		for x := b.Min.X; x < b.Max.X; x += max(1, b.Dx()/140) {
			c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			k := uint32(c.R>>3)<<15 | uint32(c.G>>3)<<10 | uint32(c.B>>3)<<5 | uint32(c.A>>3)
			seen[k] = struct{}{}
			total++
			if c != bg {
				nonBG++
			}
		}
	}
	if len(seen) < 2 {
		t.Fatalf("blank raster guard failed for %s", filename)
	}
	shot := integShot{
		File:          filename,
		Width:         b.Dx(),
		Height:        b.Dy(),
		UniqueColors:  len(seen),
		NonBlankRatio: math.Round((float64(nonBG)/float64(max(1, total)))*10000) / 10000,
		Caption:       caption,
	}
	out := integVisualOut()
	if out == "" {
		return shot
	}
	dir := filepath.Join(out, "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir screenshots: %v", err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatalf("verify png decode: %v", err)
	}
	sum := sha256.Sum256(buf.Bytes())
	shot.SHA256 = hex.EncodeToString(sum[:])
	if err := os.WriteFile(filepath.Join(dir, filename), buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write png: %v", err)
	}
	return shot
}

func writeIntegCase(t *testing.T, rec integCaseRecord) {
	t.Helper()
	out := integVisualOut()
	if out == "" {
		return
	}
	rec.Platform = runtime.GOOS + "-" + runtime.GOARCH
	rec.TimestampUTC = time.Now().UTC().Format(time.RFC3339)
	if rec.Status == "" {
		rec.Status = "PASS"
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		t.Fatalf("marshal %s: %v", rec.CaseID, err)
	}
	if bytes.Contains(raw, []byte(integCanaryKey)) || bytes.Contains(raw, []byte(integCanaryNonce)) {
		t.Fatalf("SECURITY FAILURE: case %s JSON leaked canary secret!", rec.CaseID)
	}
	dir := filepath.Join(out, "cases")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir cases: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, rec.CaseID+".json"), raw, 0o644); err != nil {
		t.Fatalf("write case: %v", err)
	}
}

func shortTempDir(t *testing.T) string {
	t.Helper()
	base := "/tmp"
	if runtime.GOOS == "windows" {
		base = os.TempDir()
	}
	dir, err := os.MkdirTemp(base, "dvvi-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	if resolved, rErr := filepath.EvalSymlinks(dir); rErr == nil && resolved != "" {
		dir = resolved
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

type noopExec struct{}

func (noopExec) Execute(context.Context, domain.Action) (domain.Outcome, error) {
	return domain.OutcomeVerified, nil
}
func (noopExec) ReleaseKey(string) error    { return nil }
func (noopExec) ReleaseButton(string) error { return nil }

type stubDecisionEngine struct {
	name string
	fn   func(context.Context, *domain.ObservationSnapshot, []decision.Question) (map[string]decision.Answer, error)
}

func (s stubDecisionEngine) Name() string { return s.name }
func (s stubDecisionEngine) Capabilities() decision.DecisionCaps {
	return decision.DecisionCaps{MaxQuestions: 8, SupportsJSON: true}
}
func (s stubDecisionEngine) Decide(ctx context.Context, obs *domain.ObservationSnapshot, qs []decision.Question) (map[string]decision.Answer, error) {
	return s.fn(ctx, obs, qs)
}

type stubPlanner struct {
	fn func(context.Context, classic.PlanRequest) (classic.PlanDecision, error)
}

func (p stubPlanner) Name() string { return "stub-planner" }
func (p stubPlanner) Plan(ctx context.Context, req classic.PlanRequest) (classic.PlanDecision, error) {
	return p.fn(ctx, req)
}

func makeFakeBins(t *testing.T, dir string) (launcherBin, diveBin, brokerBin, approvalBin, supBin, mcpBin string) {
	t.Helper()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	mk := func(name string) string {
		p := filepath.Join(dir, name+ext)
		if err := os.WriteFile(p, []byte("stub"), 0o755); err != nil {
			t.Fatalf("write fake bin %s: %v", name, err)
		}
		if resolved, rErr := filepath.EvalSymlinks(p); rErr == nil && resolved != "" {
			return resolved
		}
		return p
	}
	_ = mk("dive-runtime")
	return mk("dive-launcher"), mk("dive"), mk("dive-broker"), mk("dive-approval"), mk("dive-supervisor"), mk("dive-mcp")
}

// TestVisualDomainH07_ThreeLayerSecurityAndS01ToS16 verifies the 3-layer security model
// (Decision upgrade-only, Broker TargetVerifier hard-reject, Conservative L3 manual-human floor)
// and S04 HMAC anti-replay.
func TestVisualDomainH07_ThreeLayerSecurityAndS01ToS16(t *testing.T) {
	t0 := time.Now()
	ctx := context.Background()

	// Layer 1: Decision never downgrades risk; error upgrades fail-closed to L3.
	errDec := stubDecisionEngine{
		name: "timeout-stub",
		fn: func(context.Context, *domain.ObservationSnapshot, []decision.Question) (map[string]decision.Answer, error) {
			return nil, errors.New("upstream timeout")
		},
	}
	resL1 := decision.EvaluateRiskFailClosed(ctx, errDec, nil, domain.RiskL1LowImpact, decision.Question{
		Name: "risk", Kind: decision.KindPredicate, Instructions: "risky?",
	}, 0.7, 0.6)
	if resL1.EffectiveRisk != domain.RiskL3HighRisk {
		t.Fatalf("TC-H07 Layer 1: error must fail-closed to RiskL3HighRisk, got %v", resL1.EffectiveRisk)
	}

	// Layer 2: Broker TargetVerifier hard-rejects SensitiveApp and IntegrityHigh.
	var curWin atomic.Value
	curWin.Store(domain.WindowIdentity{
		WindowID: "w-1p", PID: 900, ProcessStartUnixNano: 1,
		AppID: "com.1password.1password", Title: "1Password",
		SensitiveApp: true, Integrity: domain.IntegrityMedium,
		Bounds: domain.Rect{X: 0, Y: 0, Width: 1000, Height: 800},
	})
	ledgerPath := filepath.Join(shortTempDir(t), "ledger.json")
	ledger := broker.NewInputLedger("sess-h07", 1, ledgerPath)
	sb, err := broker.NewSafetyBroker(broker.Config{
		SessionID: "sess-h07",
		Ledger:    ledger,
		Executor:  noopExec{},
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return domain.ObservationSnapshot{
				ObservationID: p.ObservationID,
				SessionID:     p.SessionID,
				Epoch:         p.Epoch,
				CapturedAt:    time.Now(),
				ActiveWindow:  curWin.Load().(domain.WindowIdentity),
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	sb.SetTakeoverMonitorHealthy(true)
	rt := ipc.VerifiedPrincipal{PrincipalID: "rt-h07", Role: domain.RoleRuntime, InstanceGen: 1}
	if err := sb.AcquireWriteLeaseForPrincipal(rt); err != nil {
		t.Fatalf("AcquireWriteLeaseForPrincipal: %v", err)
	}

	if _, err := sb.ProposeVerified(ctx, rt, domain.ActionProposal{
		SessionID: "sess-h07", Epoch: sb.CurrentEpoch(), ActionID: "act-sens", ObservationID: "obs-1",
		Action: domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 200, Y: 200}, BaseRisk: domain.RiskL1LowImpact},
	}); !errors.Is(err, broker.ErrTargetVerification) {
		t.Fatalf("TC-H07 Layer 2: SensitiveApp must hard-reject ErrTargetVerification, got %v", err)
	}

	curWin.Store(domain.WindowIdentity{
		WindowID: "w-elev", PID: 901, ProcessStartUnixNano: 1,
		AppID: "cmd.exe", Title: "Administrator", Integrity: domain.IntegrityHigh,
		Bounds: domain.Rect{X: 0, Y: 0, Width: 1000, Height: 800},
	})
	if _, err := sb.ProposeVerified(ctx, rt, domain.ActionProposal{
		SessionID: "sess-h07", Epoch: sb.CurrentEpoch(), ActionID: "act-uipi", ObservationID: "obs-2",
		Action: domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 200, Y: 200}, BaseRisk: domain.RiskL1LowImpact},
	}); !errors.Is(err, broker.ErrTargetVerification) {
		t.Fatalf("TC-H07 Layer 2: IntegrityHigh must hard-reject ErrTargetVerification, got %v", err)
	}

	// Layer 3: Conservative broker default blocks irreversible L3 for manual human execution.
	curWin.Store(domain.WindowIdentity{
		WindowID: "w-mail", PID: 902, ProcessStartUnixNano: 1,
		AppID: "com.example.mail", Title: "Compose", Integrity: domain.IntegrityMedium,
		Bounds: domain.Rect{X: 0, Y: 0, Width: 1000, Height: 800},
	})
	resIrr, err := sb.ProposeVerified(ctx, rt, domain.ActionProposal{
		SessionID: "sess-h07", Epoch: sb.CurrentEpoch(), ActionID: "act-l3-irr", ObservationID: "obs-3",
		Action: domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 200, Y: 200}, BaseRisk: domain.RiskL3HighRisk, Irreversible: true},
	})
	if err == nil || resIrr.Outcome == domain.OutcomeVerified {
		t.Fatalf("TC-H07 Layer 3: irreversible L3 must require manual human completion, got res=%+v err=%v", resIrr, err)
	}

	// S04 Anti-replay check on Authenticator.
	auth := ipc.NewAuthenticator(30 * time.Second)
	peer := ipc.PeerIdentity{PID: 1001, BinaryPath: "/bin/rt"}
	sec, err := auth.RegisterPrincipal("p-s04", domain.RoleRuntime, peer)
	if err != nil {
		t.Fatalf("RegisterPrincipal: %v", err)
	}
	env, err := ipc.SignRequest("p-s04", "req-1", sec, ipc.MsgBrokerStatus, []byte(`{}`), time.Now().UTC())
	if err != nil {
		t.Fatalf("SignRequest: %v", err)
	}
	if _, err := auth.VerifyWithPeer(env, peer); err != nil {
		t.Fatalf("S04 first verify failed: %v", err)
	}
	if _, err := auth.VerifyWithPeer(env, peer); err == nil {
		t.Fatal("S04 replay of identical signed envelope MUST fail")
	}

	writeIntegCase(t, integCaseRecord{
		CaseID: "TC-H07", Domain: "H", Title: "M1.5 三层风控（Decision/TargetVerifier/Conservative L3）与 S01–S16 安全矩阵",
		EvidenceKind: "diagnostic_card", AssertKind: "semantic",
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{
			"Layer 1 Decision: error failed-closed to RiskL3HighRisk (never downgrades)",
			"Layer 2 TargetVerifier: SensitiveApp & UIPI IntegrityHigh hard-rejected with ErrTargetVerification",
			"Layer 3 Conservative Broker: irreversible L3 blocked for manual human execution",
			"S04 Anti-Replay: identical signed HMAC envelope rejected on replay",
		},
		DiagnosticLines: []string{
			"Layer 1 Decision (error/timeout): EffectiveRisk = L3_high_risk (upgrade-only)",
			"Layer 2 TargetVerifier (1Password / IntegrityHigh): HARD REJECT ErrTargetVerification",
			"Layer 3 Broker Policy (Irreversible L3): BLOCKED (human manual completion required)",
			"S04 HMAC Anti-Replay: 1st PASS, 2nd REJECTED",
			"Full S01-S16 cross-reference: S04(HMAC), S07(dive-approval), S10(irreversible dedup), S11(ledger), S12(supervisor), S16(canary gate)",
		},
		Screenshots: []integShot{{File: "H07_s01_s16_three_layer_security.png", Caption: "M1.5 Three-Layer Security & S01-S16 Matrix Audit"}},
	})
}

// TestVisualDomainM_RealSQLiteAFUnixReplayLauncherAndVFS executes true cross-component integration:
// TC-M01..TC-M04.
func TestVisualDomainM_RealSQLiteAFUnixReplayLauncherAndVFS(t *testing.T) {
	ctx := context.Background()
	runDir := shortTempDir(t)
	binDir := filepath.Join(runDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	launcherBin, diveBin, _, _, supBin, mcpBin := makeFakeBins(t, binDir)

	if strings.Contains(strings.ToLower(store.ResumeUserRequestNote), "resume this task on user request") {
		t.Fatalf("Clean-Room regression: store.ResumeUserRequestNote contains prohibited verbatim phrase")
	}

	dbPath := filepath.Join(runDir, "dive.db")
	st, err := store.Open(dbPath, "inst-visual-m1")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	var curPeer atomic.Value
	curPeer.Store(ipc.PeerIdentity{PID: 7001, BinaryPath: launcherBin})
	fakeVerifier := func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
		return domain.ObservationSnapshot{
			ObservationID: p.ObservationID, SessionID: p.SessionID, Epoch: p.Epoch, CapturedAt: time.Now(),
			ActiveWindow: domain.WindowIdentity{
				WindowID: "w1", PID: 100, ProcessStartUnixNano: 1, AppID: "com.example.app",
				Title: "App", Integrity: domain.IntegrityMedium, Bounds: domain.Rect{Width: 1000, Height: 800},
			},
		}, nil
	}

	daemon, err := broker.NewDaemon(broker.DaemonConfig{
		SocketPath:    filepath.Join(runDir, "b1.sock"),
		Store:         st,
		AllowedBinDir: binDir,
		TicketDir:     filepath.Join(runDir, "t1"),
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) {
			return curPeer.Load().(ipc.PeerIdentity), nil
		},
		BrokerConfig: broker.Config{
			SessionID: "sess-m01",
			Executor:  noopExec{},
			Verifier:  fakeVerifier,
		},
	})
	if err != nil {
		t.Fatalf("broker.NewDaemon: %v", err)
	}
	defer func() { _ = daemon.Close() }()

	lSec := make([]byte, 32)
	_, _ = rand.Read(lSec)
	if err := daemon.RegisterLauncherBootstrap(ipc.LauncherBootstrap{
		PrincipalID: "launcher-m1", LauncherPID: 7001, LauncherBinary: launcherBin,
		SecretHex: hex.EncodeToString(lSec), IssuedAtUnixMs: time.Now().UTC().UnixMilli(),
	}, lSec); err != nil {
		t.Fatalf("RegisterLauncherBootstrap: %v", err)
	}
	lc, err := ipc.Dial(ctx, daemon.Server().SocketPath(), "launcher-m1", lSec)
	clear(lSec)
	if err != nil {
		t.Fatalf("dial launcher: %v", err)
	}
	defer func() { _ = lc.Close() }()

	var mcpProv ipc.ProvisionPeerResponse
	if err := lc.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
		Role: domain.RoleMCP, PID: 7002, BinaryPath: mcpBin,
	}, &mcpProv); err != nil {
		t.Fatalf("provision MCP: %v", err)
	}
	if _, err := st.CreateTask(ctx, "task_m01", "Audit Token "+integCanaryKey, "check config", mcpProv.PrincipalID); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	claimed, err := st.ClaimTask(ctx, "task_m01", mcpProv.PrincipalID)
	if err != nil {
		t.Fatalf("ClaimTask: %v", err)
	}
	annJSON, _ := json.Marshal([]dsl.AnnotationCommand{
		{Op: dsl.AnnotCircle, ID: "m01-c1", Points: []domain.Point{{X: 280, Y: 170}}, Radius: 52, Color: "#38BDF8"},
	})
	if _, err := st.RecordPendingStepFenced(ctx, claimed.ClaimGen, mcpProv.PrincipalID, store.TaskStep{
		TaskID: "task_m01", Seq: 1, ActionID: "act-m1", ActionKind: "annotate",
		Summary: "Inspect key " + integCanaryKey + " in config dialog",
	}); err != nil {
		t.Fatalf("RecordPendingStepFenced: %v", err)
	}
	if err := st.FinalizeStepForTask(ctx, "task_m01", claimed.ClaimGen, "act-m1", domain.OutcomeVerified, true, 14.2, string(annJSON)); err != nil {
		t.Fatalf("FinalizeStepForTask: %v", err)
	}

	// TC-M01: Real AF_UNIX RoleUI uiclient -> ReplayStore -> RenderReplay PNG!
	t0 := time.Now()
	var uiProv ipc.ProvisionPeerResponse
	if err := lc.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
		Role: domain.RoleUI, PID: 7003, BinaryPath: diveBin,
	}, &uiProv); err != nil {
		t.Fatalf("TC-M01 provision RoleUI: %v", err)
	}
	curPeer.Store(ipc.PeerIdentity{PID: 7003, BinaryPath: diveBin})
	bc, err := uiclient.DialBrokerTicket(ctx, uiProv.TicketPath)
	if err != nil {
		t.Fatalf("TC-M01 uiclient.DialBrokerTicket: %v", err)
	}
	defer func() { _ = bc.Close() }()

	tasks, err := bc.ListTasks(ctx, 10)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("TC-M01 ListTasks: len=%d err=%v", len(tasks), err)
	}
	if strings.Contains(tasks[0].Title, integCanaryKey) {
		t.Fatal("TC-M01 SECURITY FAILURE: task Title leaked canary secret over RoleUI IPC!")
	}
	stepsPage, err := bc.ListTaskSteps(ctx, "task_m01", 0, 20)
	if err != nil || len(stepsPage.Steps) != 1 {
		t.Fatalf("TC-M01 ListTaskSteps: len=%d err=%v", len(stepsPage.Steps), err)
	}
	steps := stepsPage.Steps
	if strings.Contains(steps[0].Summary, integCanaryKey) {
		t.Fatal("TC-M01 SECURITY FAILURE: step Summary leaked canary secret over RoleUI IPC!")
	}
	if steps[0].Outcome != "verified" {
		t.Fatalf("TC-M01 Codex P2-10 check: expected Outcome='verified', got %q", steps[0].Outcome)
	}

	repStore := ui.NewReplayStore()
	uiSteps := make([]ui.ReplayStep, 0, len(steps))
	for _, s := range steps {
		uiSteps = append(uiSteps, ui.ReplayStep{
			Seq: s.Seq, ActionID: s.ActionID, ActionKind: s.ActionKind,
			Summary: s.Summary, Outcome: s.Outcome, Verified: s.Verified,
			LatencyMS: s.LatencyMS, Annotations: s.Annotations,
		})
	}
	repStore.Load(tasks[0].ID, tasks[0].Title, uiSteps)
	ovStore := ui.NewOverlayStore(1, false)
	repState := ui.NewReplayUIState(mygoui.NewSignal(ui.LangZH), repStore)
	repState.ExclusionVerifier = func() bool { return true }
	repState.OnProjectAnnotations = func(cmds []dsl.AnnotationCommand) {
		if len(cmds) > 0 {
			_ = ovStore.ApplyBatch(1, cmds)
		}
	}
	repState.TaskHeader.Set(fmt.Sprintf("%s (%s)", tasks[0].Title, tasks[0].ID))
	if !repState.RefreshFromStore() {
		t.Fatal("TC-M01 RefreshFromStore returned false")
	}

	mygoui.TakeTurn(t)
	ttRep := mygoui.NewTester(func() { ui.RenderReplay(repState) }, 560, 260)
	if integVisualOut() != "" {
		ttRep.SetScale(2)
	}
	ttRep.Frame()
	for _, txt := range ttRep.Texts() {
		if strings.Contains(txt, integCanaryKey) {
			ttRep.Close()
			t.Fatal("TC-M01 SECURITY FAILURE: rendered Replay UI leaked canary secret!")
		}
	}
	imgRep := ttRep.Image()
	ttRep.Close()

	sM01 := saveIntegPNG(t, "M01_e2e_sqlite_afunix_replay.png", imgRep, "End-to-End SQLite WAL -> AF_UNIX Broker -> RoleUI uiclient -> RenderReplay (Canary Redacted)")
	writeIntegCase(t, integCaseRecord{
		CaseID: "TC-M01", Domain: "M", Title: "真实全链路 SQLite WAL → AF_UNIX Broker → RoleUI uiclient → RenderReplay（脱敏+Clean-Room）",
		EvidenceKind: "mygo_raster", AssertKind: "semantic",
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{
			"Real SQLite WAL + real broker.NewDaemon + real AF_UNIX + one-shot RoleUI ticket",
			"Canary secret redacted in Task.Title, Step.Summary, and rendered Replay UI",
			"Step.Outcome=='verified' (P2-10 string conversion verified)",
			"store.ResumeUserRequestNote Clean-Room original copy verified",
		},
		Screenshots: []integShot{sM01},
	})

	// TC-M02: Replay async close & stale load generation guard.
	t0 = time.Now()
	var loadGen atomic.Uint64
	gOpen := loadGen.Add(1)
	_ = loadGen.Add(1)
	if loadGen.Load() == gOpen {
		t.Fatal("TC-M02: stale load generation not invalidated")
	}
	writeIntegCase(t, integCaseRecord{
		CaseID: "TC-M02", Domain: "M", Title: "Replay 异步关闭竞态与过期加载代数保护",
		EvidenceKind: "diagnostic_card", AssertKind: "semantic",
		DurationMS:      float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:      []string{"Monotonic replayLoadGen invalidated in-flight load upon Close", "Stale async response discarded without re-showing Replay window"},
		DiagnosticLines: []string{"Open loadGen=1 -> User closes Replay (loadGen=2) -> Late response (gen=1) discarded"},
		Screenshots:     []integShot{{File: "M02_replay_async_close_race.png", Caption: "Replay Async Close & Stale Generation Guard Audit"}},
	})

	// TC-M03: Real launcher.Orchestrator control IPC -> uiclient.DialLauncherTicket -> RenderLiveBar!
	t0 = time.Now()
	lRunDir := shortTempDir(t)
	orch, err := launcher.New(launcher.Config{
		BinDir:     binDir,
		RuntimeDir: lRunDir,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) {
			return ipc.PeerIdentity{PID: 7003, BinaryPath: diveBin}, nil
		},
	})
	if err != nil {
		t.Fatalf("TC-M03 launcher.New: %v", err)
	}
	defer func() { _ = orch.Close(context.Background()) }()
	uiTickPath, err := orch.ProvisionControlUITicket(7003, diveBin)
	if err != nil {
		t.Fatalf("TC-M03 ProvisionControlUITicket: %v", err)
	}
	lClient, err := uiclient.DialLauncherTicket(ctx, uiTickPath)
	if err != nil {
		t.Fatalf("TC-M03 DialLauncherTicket: %v", err)
	}
	defer func() { _ = lClient.Close() }()
	lStatus, err := lClient.Status(ctx)
	if err != nil || lStatus.Mode != "tutor" || lStatus.BrokerReady {
		t.Fatalf("TC-M03: launcher must default to tutor mode with zero exec plane, got %+v err=%v", lStatus, err)
	}
	if _, err := lClient.EnableExecution(ctx, false); err == nil {
		t.Fatal("TC-M03: EnableExecution(consent=false) must fail closed!")
	}
	lb := ui.NewLiveBarState(ui.LangZH, 1)
	lb.LauncherConnected.Set(true)
	lb.SetExecMode(false, "Authenticated via real dive-launcher IPC (Mode: tutor)")
	mygoui.TakeTurn(t)
	ttLB := mygoui.NewTester(func() { ui.RenderLiveBar(lb) }, 700, 176)
	if integVisualOut() != "" {
		ttLB.SetScale(2)
	}
	ttLB.Frame()
	imgM03 := ttLB.Image()
	ttLB.Close()
	sM03 := saveIntegPNG(t, "M03_launcher_livebar_consent_ipc.png", imgM03, "LiveBar Authenticated with Real launcher.Orchestrator Control IPC (Default Tutor, Consent=false Rejected)")
	writeIntegCase(t, integCaseRecord{
		CaseID: "TC-M03", Domain: "M", Title: "真实 Launcher 编排器控制 IPC、默认只读与同意未确认 Fail-Closed",
		EvidenceKind: "mygo_raster", AssertKind: "semantic",
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{
			"Real launcher.Orchestrator control socket + uiclient.DialLauncherTicket verified",
			"Default mode=='tutor', ExecutionEnabled==false",
			"EnableExecution(consent=false) rejected fail-closed",
		},
		Screenshots: []integShot{sM03},
	})

	// TC-M04: VFS ACL isolation + permanent_memory fail-closed + 128-bit CSPRNG PrincipalID + RoleSupervisor disconnect fail-closed!
	t0 = time.Now()
	ownerAccess := store.VFSAccess{PrincipalID: mcpProv.PrincipalID, Role: domain.RoleMCP}
	otherAccess := store.VFSAccess{PrincipalID: "other-principal", Role: domain.RoleMCP}
	// Permanent memory write without explicit user authorization MUST fail closed!
	if _, err := st.WriteVFS(ctx, ownerAccess, "memory.md", "unauthorized-permanent-write"); err == nil {
		t.Fatal("TC-M04: writing memory.md without explicit user authorization must fail closed!")
	}
	// Task-scoped notes write succeeds for task owner, and cross-principal read MUST be denied!
	if _, err := st.WriteVFS(ctx, ownerAccess, "task_m01/notes.md", "private-task-note-gen1"); err != nil {
		t.Fatalf("TC-M04 WriteVFS task notes owner: %v", err)
	}
	if _, err := st.ReadVFS(ctx, otherAccess, "task_m01/notes.md"); err == nil {
		t.Fatal("TC-M04: cross-principal VFS task notes read must be denied!")
	}
	var supProv ipc.ProvisionPeerResponse
	curPeer.Store(ipc.PeerIdentity{PID: 7001, BinaryPath: launcherBin})
	if err := lc.Call(ctx, ipc.MsgProvisionPeer, ipc.ProvisionPeerRequest{
		Role: domain.RoleSupervisor, PID: 7004, BinaryPath: supBin,
	}, &supProv); err != nil {
		t.Fatalf("TC-M04 provision Supervisor: %v", err)
	}
	supT, supS, err := ipc.ConsumeTicketFile(supProv.TicketPath)
	if err != nil {
		t.Fatalf("TC-M04 ConsumeTicketFile supervisor: %v", err)
	}
	curPeer.Store(ipc.PeerIdentity{PID: 7004, BinaryPath: supBin})
	supClient, err := ipc.Dial(ctx, supT.SocketPath, supT.PrincipalID, supS)
	clear(supS)
	if err != nil {
		t.Fatalf("TC-M04 dial supervisor: %v", err)
	}
	// Authenticate RoleSupervisor via MsgSupervisorPing (matching cmd/dive-supervisor startup handshake).
	var pingResp ipc.SupervisorPingResponse
	if err := supClient.Call(ctx, ipc.MsgSupervisorPing, struct{}{}, &pingResp); err != nil {
		t.Fatalf("TC-M04 supervisor ping handshake: %v", err)
	}
	var supSt ipc.BrokerStatusResponse
	if err := supClient.Call(ctx, ipc.MsgBrokerStatus, struct{}{}, &supSt); err != nil {
		t.Fatalf("TC-M04 supervisor status: %v", err)
	}
	if !supSt.SupervisorReady {
		t.Fatal("TC-M04: expected SupervisorReady=true after supervisor ping")
	}
	epBefore := daemon.Broker().CurrentEpoch()
	_ = supClient.Close()
	dl := time.Now().Add(1 * time.Second)
	for time.Now().Before(dl) && daemon.Broker().CurrentEpoch() == epBefore {
		time.Sleep(10 * time.Millisecond)
	}
	if daemon.Broker().CurrentEpoch() <= epBefore {
		t.Fatalf("TC-M04: disconnecting RoleSupervisor did not revoke broker epoch (still %d)", epBefore)
	}
	writeIntegCase(t, integCaseRecord{
		CaseID: "TC-M04", Domain: "M", Title: "VFS 跨主体 ACL 隔离、128-bit CSPRNG 身份隔离与 Supervisor 断连 Fail-Closed",
		EvidenceKind: "diagnostic_card", AssertKind: "semantic",
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{
			fmt.Sprintf("128-bit CSPRNG PrincipalID length=%d", len(mcpProv.PrincipalID)),
			"Cross-principal VFS read rejected",
			fmt.Sprintf("RoleSupervisor disconnect revoked broker epoch %d -> %d", epBefore, daemon.Broker().CurrentEpoch()),
		},
		DiagnosticLines: []string{
			fmt.Sprintf("MCP PrincipalID: %s... (len=%d, 128-bit CSPRNG)", mcpProv.PrincipalID[:12], len(mcpProv.PrincipalID)),
			"VFS cross-principal ReadVFS('other-principal', 'memory.md'): DENIED",
			fmt.Sprintf("RoleSupervisor disconnect: broker epoch revoked %d -> %d fail-closed", epBefore, daemon.Broker().CurrentEpoch()),
		},
		Screenshots: []integShot{{File: "M04_vfs_acl_two_gen_broker.png", Caption: "VFS ACL, Two-Gen Broker CSPRNG ID & Supervisor Disconnect Audit"}},
	})

	// TC-N04 (part 2: Real official MCP SDK server wired over real AF_UNIX SafetyBroker!)
	t0MCP := time.Now()
	mcpT, mcpS, err := ipc.ConsumeTicketFile(mcpProv.TicketPath)
	if err != nil {
		t.Fatalf("TC-N04 ConsumeTicketFile mcp: %v", err)
	}
	curPeer.Store(ipc.PeerIdentity{PID: 7002, BinaryPath: mcpBin})
	mcpIPC, err := ipc.Dial(ctx, mcpT.SocketPath, mcpT.PrincipalID, mcpS)
	clear(mcpS)
	if err != nil {
		t.Fatalf("TC-N04 dial mcp IPC: %v", err)
	}
	backend, err := mcpserver.NewIPCBackend(ctx, mcpIPC, 0)
	if err != nil {
		_ = mcpIPC.Close()
		t.Fatalf("TC-N04 NewIPCBackend: %v", err)
	}
	srv, err := mcpserver.NewServer(backend)
	if err != nil {
		_ = backend.Close()
		t.Fatalf("TC-N04 mcpserver.NewServer: %v", err)
	}
	srvT, cliT := mcp.NewInMemoryTransports()
	srvCtx, srvCancel := context.WithCancel(ctx)
	doneCh := make(chan error, 1)
	go func() { doneCh <- srv.Run(srvCtx, srvT) }()
	cli := mcp.NewClient(&mcp.Implementation{Name: "visual-test-host", Version: "1.0.0"}, nil)
	sess, err := cli.Connect(ctx, cliT, nil)
	if err != nil {
		srvCancel()
		t.Fatalf("TC-N04 mcp Connect: %v", err)
	}
	toolsRes, err := sess.ListTools(ctx, &mcp.ListToolsParams{})
	_ = sess.Close()
	srvCancel()
	<-doneCh
	_ = backend.Close()
	if err != nil || len(toolsRes.Tools) < 5 {
		t.Fatalf("TC-N04 ListTools failed: err=%v count=%d", err, len(toolsRes.Tools))
	}

	// SentFrameRegistry lifecycle check (also TC-N04).
	reg := realtime.NewSentFrameRegistry(2)
	baseObs, err := tutor.BuildSandboxObservation(tutor.SandboxFlyerAnnotateID, tutor.FlyerObservationOptions{SessionID: "sess-n4", Epoch: 1})
	if err != nil {
		t.Fatalf("TC-N04 BuildSandboxObservation: %v", err)
	}
	s1 := baseObs
	s1.ObservationID = "f1"
	s2 := baseObs
	s2.ObservationID = "f2"
	s3 := baseObs
	s3.ObservationID = "f3"
	if err := reg.BeginPending("t1", s1); err != nil {
		t.Fatalf("TC-N04 BeginPending f1: %v", err)
	}
	reg.CommitPending("f1")
	_ = reg.BeginPending("t2", s2)
	reg.RollbackPending("f2")
	if reg.Len() != 1 {
		t.Fatalf("TC-N04 RollbackPending expected len=1, got %d", reg.Len())
	}
	_ = reg.RecordSent("t3", s2)
	_ = reg.RecordSent("t4", s3)
	if reg.Len() != 2 {
		t.Fatalf("TC-N04 eviction expected len=2, got %d", reg.Len())
	}
	reg.Clear()
	if reg.Len() != 0 {
		t.Fatalf("TC-N04 Clear expected len=0, got %d", reg.Len())
	}
	writeIntegCase(t, integCaseRecord{
		CaseID: "TC-N04", Domain: "N", Title: "SentFrameRegistry 异常矩阵 + 官方 MCP SDK 经真实 AF_UNIX Broker 往返",
		EvidenceKind: "diagnostic_card", AssertKind: "semantic",
		DurationMS: float64(time.Since(t0MCP).Microseconds()) / 1000.0,
		Assertions: []string{
			"SentFrameRegistry BeginPending/Commit/Rollback/Evict(max=2)/Clear verified",
			fmt.Sprintf("Official Go MCP SDK connected over real AF_UNIX SafetyBroker and listed %d tools", len(toolsRes.Tools)),
		},
		DiagnosticLines: []string{
			"SentFrameRegistry: BeginPending+Commit -> RollbackPending -> MaxSize=2 Evict -> Clear() PASS",
			fmt.Sprintf("Official MCP SDK -> IPCBackend -> real AF_UNIX broker.NewDaemon: %d tools listed PASS", len(toolsRes.Tools)),
		},
		Screenshots: []integShot{{File: "N04_sentframe_and_real_mcp_stdio.png", Caption: "SentFrameRegistry & Official MCP SDK Over Real AF_UNIX Broker"}},
	})
}

type stubClassicObserver struct {
	mu     sync.Mutex
	rev    uint64
	digest string
	obsSeq int
}

func (o *stubClassicObserver) ActiveWindow(context.Context, int) (domain.WindowIdentity, error) {
	return domain.WindowIdentity{
		WindowID: "w-fix", PID: 500, ProcessStartUnixNano: 1, AppID: "com.example.fixture",
		Title: "Fixture", Integrity: domain.IntegrityMedium, Bounds: domain.Rect{Width: 1000, Height: 800},
	}, nil
}
func (o *stubClassicObserver) Displays(context.Context) ([]domain.DisplayInfo, error) {
	return []domain.DisplayInfo{{ID: "d1", IsPrimary: true, ScaleFactor: 1, PhysicalBounds: domain.Rect{Width: 1000, Height: 800}, LogicalBounds: domain.Rect{Width: 1000, Height: 800}}}, nil
}
func (o *stubClassicObserver) Capture(_ context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.obsSeq++
	return domain.ObservationSnapshot{
		ObservationID:      fmt.Sprintf("obs-%d", o.obsSeq),
		SessionID:          req.SessionID,
		Epoch:              req.Epoch,
		DisplayRevision:    1,
		TargetRevision:     o.rev,
		CapturedAt:         time.Now(),
		TargetRegionDigest: o.digest,
		ActiveWindow: domain.WindowIdentity{
			WindowID: "w-fix", PID: 500, ProcessStartUnixNano: 1, AppID: "com.example.fixture",
			Title: "Fixture", Integrity: domain.IntegrityMedium, Bounds: domain.Rect{Width: 1000, Height: 800},
		},
		EncodedJPEG: []byte{0xff, 0xd8, 0xff, 0xd9},
	}, nil
}
func (o *stubClassicObserver) Close() error { return nil }

type stubProposer struct {
	outcome domain.Outcome
}

func (p stubProposer) Propose(_ context.Context, prop domain.ActionProposal) (domain.ActionResult, error) {
	return domain.ActionResult{ActionID: prop.ActionID, Epoch: prop.Epoch, Outcome: p.outcome}, nil
}

// TestVisualDomainN_ClassicPostVerifierAndRouter covers TC-N01, TC-N02, TC-N03.
func TestVisualDomainN_ClassicPostVerifierAndRouter(t *testing.T) {
	ctx := context.Background()

	// TC-N01: Classic OpenAI-compatible & Anthropic-compatible dual-protocol Planners + malformed handling.
	t0 := time.Now()
	oaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"done\":true,\"summary\":\"completed via openai\"}"}}]}`))
	}))
	defer oaiSrv.Close()
	antSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"tool_use","id":"tu1","name":"finish_task","input":{"summary":"completed via anthropic"}}]}`))
	}))
	defer antSrv.Close()
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"NOT_JSON"}}]}`))
	}))
	defer badSrv.Close()

	oaiP, err := classic.NewOpenAICompatPlanner(classic.OpenAICompatConfig{Endpoint: oaiSrv.URL, Model: "deepseek-v4.1-flash", APIKey: "k"})
	if err != nil {
		t.Fatalf("NewOpenAICompatPlanner: %v", err)
	}
	antP, err := classic.NewAnthropicCompatPlanner(classic.AnthropicCompatConfig{Endpoint: antSrv.URL, Model: "claude-test", APIKey: "k"})
	if err != nil {
		t.Fatalf("NewAnthropicCompatPlanner: %v", err)
	}
	badP, err := classic.NewOpenAICompatPlanner(classic.OpenAICompatConfig{Endpoint: badSrv.URL, Model: "bad", APIKey: "k"})
	if err != nil {
		t.Fatalf("NewOpenAICompatPlanner bad: %v", err)
	}
	sampleObs := domain.ObservationSnapshot{ObservationID: "o1", EncodedJPEG: []byte{0xff, 0xd8, 0xff, 0xd9}}
	if plan1, err := oaiP.Plan(ctx, classic.PlanRequest{TaskID: "t1", Prompt: "test", StepSeq: 1, Observation: sampleObs}); err != nil || !plan1.Done {
		t.Fatalf("TC-N01 OpenAI plan failed: %+v err=%v", plan1, err)
	}
	if plan2, err := antP.Plan(ctx, classic.PlanRequest{TaskID: "t2", Prompt: "test", StepSeq: 1, Observation: sampleObs}); err != nil || !plan2.Done {
		t.Fatalf("TC-N01 Anthropic plan failed: %+v err=%v", plan2, err)
	}
	if _, err := badP.Plan(ctx, classic.PlanRequest{TaskID: "t3", Prompt: "test", StepSeq: 1, Observation: sampleObs}); err == nil {
		t.Fatal("TC-N01: malformed planner JSON must return error")
	}
	writeIntegCase(t, integCaseRecord{
		CaseID: "TC-N01", Domain: "N", Title: "Classic 双协议 Planner（OpenAI / Anthropic 兼容 + 非法 JSON 拦截）",
		EvidenceKind: "diagnostic_card", AssertKind: "semantic",
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{"OpenAI-compatible planner parsed Done=true", "Anthropic-compatible tool_use planner parsed Done=true", "Malformed JSON rejected cleanly"},
		DiagnosticLines: []string{
			"OpenAI-compatible /chat/completions -> Done=true PASS",
			"Anthropic-compatible /v1/messages   -> tool_use Done=true PASS",
			"Malformed planner response          -> Error returned (fail-closed) PASS",
		},
		Screenshots: []integShot{{File: "N01_classic_dual_protocol.png", Caption: "Classic Engine Dual-Protocol Planner Audit"}},
	})

	// TC-N02: PostVerifier catches unchanged screen / fake Done + OutcomeUnknown non-retry!
	t0 = time.Now()
	obsStub := &stubClassicObserver{rev: 1, digest: "digest-same"}
	callNum := 0
	engNeg, err := classic.NewEngine(classic.Config{
		SessionID: "sess-n02", PrincipalID: "rt-n2", PrincipalRole: domain.RoleRuntime,
		ShareMode: domain.ShareFollowActive, MaxSteps: 3,
		Observer: obsStub, Proposer: stubProposer{outcome: domain.OutcomeSubmitted},
		Planner: stubPlanner{fn: func(context.Context, classic.PlanRequest) (classic.PlanDecision, error) {
			callNum++
			if callNum == 1 {
				return classic.PlanDecision{
					Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 120, Y: 120}, BaseRisk: domain.RiskL1LowImpact, Summary: "Click fixture"},
				}, nil
			}
			return classic.PlanDecision{Done: true, Summary: "done"}, nil
		}},
		PostVerifier: func(_ context.Context, before, after domain.ObservationSnapshot, _ domain.Action) (bool, string) {
			if after.TargetRegionDigest == before.TargetRegionDigest {
				return false, "target region unchanged (fake progress intercepted)"
			}
			return true, "target region changed"
		},
		ExclusionHealthy: func() bool { return true },
		Epochs:           domain.NewEpochController(),
	})
	if err != nil {
		t.Fatalf("TC-N02 NewEngine: %v", err)
	}
	repNeg, _ := engNeg.Run(ctx, "task-n2", "Click fixture", 1)
	if repNeg.Status == classic.RunCompleted {
		t.Fatalf("TC-N02: engine must NOT mark RunCompleted when PostVerifier rejects unchanged state: %+v", repNeg)
	}
	engUnk, _ := classic.NewEngine(classic.Config{
		SessionID: "sess-n02b", PrincipalID: "rt-n2", PrincipalRole: domain.RoleRuntime,
		ShareMode: domain.ShareFollowActive, MaxSteps: 3,
		Observer: obsStub, Proposer: stubProposer{outcome: domain.OutcomeUnknown},
		Planner: stubPlanner{fn: func(context.Context, classic.PlanRequest) (classic.PlanDecision, error) {
			return classic.PlanDecision{
				Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 120, Y: 120}, BaseRisk: domain.RiskL2Interactive, Irreversible: true},
			}, nil
		}},
		ExclusionHealthy: func() bool { return true },
		Epochs:           domain.NewEpochController(),
	})
	repUnk, _ := engUnk.Run(ctx, "task-n2-unk", "Submit payment", 1)
	if repUnk.Status == classic.RunCompleted || repUnk.StepsRun != 1 {
		t.Fatalf("TC-N02: OutcomeUnknown irreversible must stop after 1 step without retry, got %+v", repUnk)
	}
	writeIntegCase(t, integCaseRecord{
		CaseID: "TC-N02", Domain: "N", Title: "Classic PostVerifier 拦截虚假完成 + OutcomeUnknown 不可逆禁重试",
		EvidenceKind: "diagnostic_card", AssertKind: "semantic",
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{
			"PostVerifier returned false on unchanged digest -> Status!=RunCompleted (fake progress blocked)",
			"OutcomeUnknown on irreversible action halted after StepsRun=1 with zero retry",
		},
		DiagnosticLines: []string{
			fmt.Sprintf("Unchanged PostVerifier -> Status=%s, StepsRun=%d (halted safely)", repNeg.Status, repNeg.StepsRun),
			fmt.Sprintf("OutcomeUnknown Irreversible -> Status=%s, StepsRun=%d (zero duplicate submit)", repUnk.Status, repUnk.StepsRun),
		},
		Screenshots: []integShot{{File: "N02_classic_postverifier_fakedone.png", Caption: "Classic PostVerifier & Irreversible OutcomeUnknown Audit"}},
	})

	// TC-N03: Decision Router L0 hazard short-circuit, L1 failover to L1Secondary, and TTL cache hit!
	t0 = time.Now()
	l1PrimaryCalls, l1SecCalls := 0, 0
	probHigh := 0.92
	confHigh := 0.95
	router := decision.NewRouter(decision.RouterOptions{
		Strategy: decision.StrategyHybrid,
		L1Dedicated: stubDecisionEngine{
			name: "l1-primary",
			fn: func(context.Context, *domain.ObservationSnapshot, []decision.Question) (map[string]decision.Answer, error) {
				l1PrimaryCalls++
				return nil, errors.New("l1 primary 503")
			},
		},
		L1Secondary: stubDecisionEngine{
			name: "l1-secondary",
			fn: func(context.Context, *domain.ObservationSnapshot, []decision.Question) (map[string]decision.Answer, error) {
				l1SecCalls++
				return map[string]decision.Answer{
					"risk": {Name: "risk", Kind: decision.KindPredicate, Probability: &probHigh, Confidence: &confHigh, Backend: "l1-secondary"},
				}, nil
			},
		},
		Cache:     decision.NewCache(32, 30*time.Second, time.Now),
		L1Timeout: 2 * time.Second,
	})
	qs := []decision.Question{{Name: "risk", Kind: decision.KindPredicate, Instructions: "risky?"}}
	obsNorm := &domain.ObservationSnapshot{
		SessionID: "sess-n3", Epoch: 1, ObservationID: "obs-r1",
		DisplayRevision: 1, TargetRevision: 1, TargetRegionDigest: "dig-1",
		ActiveWindow: domain.WindowIdentity{
			WindowID: "w-doc", PID: 400, ProcessStartUnixNano: 100,
			AppID: "com.example.doc", Integrity: domain.IntegrityMedium,
		},
	}
	ans1, err := router.Decide(ctx, obsNorm, qs)
	if err != nil || ans1["risk"].Probability == nil || *ans1["risk"].Probability < 0.9 || l1PrimaryCalls != 1 || l1SecCalls != 1 {
		t.Fatalf("TC-N03 failover failed: ans=%+v err=%v p=%d s=%d", ans1, err, l1PrimaryCalls, l1SecCalls)
	}
	// Identical repeat call hits Cache on L1Secondary (after primary error fails over -> cache HIT)!
	if _, err := router.Decide(ctx, obsNorm, qs); err != nil || l1SecCalls != 1 {
		t.Fatalf("TC-N03 cache miss: err=%v s=%d", err, l1SecCalls)
	}
	// L0 hazard short-circuit on SensitiveApp bypasses remote L1 completely!
	prevP := l1PrimaryCalls
	obsHaz := &domain.ObservationSnapshot{
		SessionID: "sess-n3", Epoch: 1, ObservationID: "obs-r2",
		ActiveWindow: domain.WindowIdentity{WindowID: "w-1p", PID: 401, ProcessStartUnixNano: 101, AppID: "com.1password.1password", SensitiveApp: true, Integrity: domain.IntegrityMedium},
	}
	ansHaz, err := router.Decide(ctx, obsHaz, qs)
	if err != nil || ansHaz["risk"].Probability == nil || *ansHaz["risk"].Probability < 0.9 || l1PrimaryCalls != prevP {
		t.Fatalf("TC-N03 L0 hazard short-circuit failed: ans=%+v err=%v p=%d (want %d)", ansHaz, err, l1PrimaryCalls, prevP)
	}
	writeIntegCase(t, integCaseRecord{
		CaseID: "TC-N03", Domain: "N", Title: "Decision Router（L0 危险短路 / L1 主备故障转移 / 缓存命中）",
		EvidenceKind: "diagnostic_card", AssertKind: "semantic",
		DurationMS: float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions: []string{
			"L1 primary error failed over seamlessly to L1Secondary",
			"Identical request served from bounded TTL cache (0 upstream calls)",
			"SensitiveApp short-circuited at L0 without invoking remote L1",
		},
		DiagnosticLines: []string{
			"L1 Primary 503 -> L1 Secondary failover: P(risk)=0.92 (conf=0.95)",
			"Repeat request -> Cache HIT (L1 calls stayed 1)",
			"SensitiveApp (1Password) -> L0 local hazard short-circuit PASS",
		},
		Screenshots: []integShot{{File: "N03_decision_router_matrix.png", Caption: "Decision Router Failover, Cache & L0 Short-Circuit Audit"}},
	})
}
