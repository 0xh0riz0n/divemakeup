package launcher

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/uiclient"
)

func createStubBinaries(t *testing.T, dir string) {
	t.Helper()
	for _, name := range []string{"dive", "dive-broker", "dive-approval", "dive-supervisor", "dive-runtime", "dive-mcp"} {
		p := filepath.Join(dir, binName(name))
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("write stub %s: %v", name, err)
		}
	}
}

func TestDiscoverSiblingBinariesRejectsMissingAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	if _, err := DiscoverSiblingBinaries(dir); err == nil {
		t.Fatalf("expected error when sibling binaries are missing")
	}

	createStubBinaries(t, dir)
	bins, err := DiscoverSiblingBinaries(dir)
	if err != nil {
		t.Fatalf("DiscoverSiblingBinaries valid dir: %v", err)
	}
	if bins.Dive == "" || bins.Broker == "" || bins.Approval == "" || bins.Supervisor == "" || bins.MCP == "" {
		t.Fatalf("unexpected empty sibling paths: %+v", bins)
	}

	if runtime.GOOS != "windows" {
		// Replacing a sibling binary with a symlink MUST fail closed (Codex P0-2).
		realTarget := filepath.Join(t.TempDir(), "evil-broker")
		if err := os.WriteFile(realTarget, []byte("evil"), 0o755); err != nil {
			t.Fatalf("write evil target: %v", err)
		}
		brokerPath := filepath.Join(dir, binName("dive-broker"))
		_ = os.Remove(brokerPath)
		if err := os.Symlink(realTarget, brokerPath); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		if _, err := DiscoverSiblingBinaries(dir); err == nil {
			t.Fatalf("expected symlinked sibling binary to be rejected fail-closed")
		}
	}
}

func TestOrchestratorControlIPCDefaultTutorModeAndConsentFailClosed(t *testing.T) {
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	stateDir := t.TempDir()

	launcherBin := filepath.Join(binDir, binName("dive-launcher"))
	if err := os.WriteFile(launcherBin, []byte("launcher"), 0o755); err != nil {
		t.Fatalf("write launcher stub: %v", err)
	}
	uiBin := filepath.Join(binDir, binName("dive"))
	if resolved, err := filepath.EvalSymlinks(uiBin); err == nil {
		uiBin = filepath.Clean(resolved)
	}
	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: uiBin}

	orch, err := New(Config{
		BinDir:         binDir,
		LauncherBinary: launcherBin,
		StateDir:       stateDir,
		PeerInspector:  func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
	})
	if err != nil {
		t.Fatalf("New Orchestrator: %v", err)
	}
	defer func() { _ = orch.Close(context.Background()) }()

	// Verify short AF_UNIX socket path enforcement (<= 96 bytes for Darwin/Windows).
	if err := ipc.ValidateSocketPath(orch.ControlSocketPath()); err != nil {
		t.Fatalf("control socket path invalid: %v", err)
	}
	if err := ipc.ValidateSocketPath(orch.BrokerSocketPath()); err != nil {
		t.Fatalf("broker socket path invalid: %v", err)
	}
	if orch.Mode() != "tutor" {
		t.Fatalf("default mode must be read-only tutor, got %q", orch.Mode())
	}

	// Provision RoleUI control ticket and verify uiclient.LauncherClient round-trip.
	tPath, err := orch.ProvisionControlUITicket(os.Getpid(), uiBin)
	if err != nil {
		t.Fatalf("ProvisionControlUITicket: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	lc, err := uiclient.DialLauncherTicket(ctx, tPath)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()

	st, err := lc.Status(ctx)
	if err != nil || st.Mode != "tutor" || st.BrokerReady {
		t.Fatalf("unexpected initial status: %+v err=%v", st, err)
	}

	// Unacknowledged execution enablement MUST fail closed both locally, via MCP stdio, and on launcher server (Codex P0-01)!
	if _, err := orch.EnableExecution(ctx, false); err == nil {
		t.Fatalf("EnableExecution(false) must fail closed")
	}
	if err := orch.RunMCPStdio(ctx, false); err == nil {
		t.Fatalf("RunMCPStdio(false) must fail closed without explicit execution consent")
	}
	if _, err := lc.EnableExecution(ctx, false); err == nil {
		t.Fatalf("uiclient EnableExecution(false) must fail closed")
	}

	// DisableExecution is idempotent in tutor mode.
	dis, err := lc.DisableExecution(ctx)
	if err != nil || dis.Mode != "tutor" || dis.BrokerReady {
		t.Fatalf("DisableExecution unexpected: %+v err=%v", dis, err)
	}

	// Verify MCP config generator produces valid zero-secret JSON invoking --mcp-stdio WITHOUT auto-consenting in args!
	snippet, err := MCPConfigJSON(launcherBin)
	if err != nil {
		t.Fatalf("MCPConfigJSON: %v", err)
	}
	var parsed struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(snippet), &parsed); err != nil {
		t.Fatalf("invalid MCP config JSON: %v", err)
	}
	srvCfg := parsed.MCPServers["divemakeup"]
	if len(srvCfg.Args) != 1 || srvCfg.Args[0] != "--mcp-stdio" {
		t.Fatalf("MCP config args must not silently auto-consent; got %v", srvCfg.Args)
	}
	if strings.Contains(snippet, "ticket") || strings.Contains(snippet, "secret") {
		t.Fatalf("unexpected secret/ticket in MCP config snippet")
	}
}

func TestOrchestratorRejectsOverlongRuntimeSocketPath(t *testing.T) {
	binDir := t.TempDir()
	createStubBinaries(t, binDir)
	longDir := filepath.Join(t.TempDir(), strings.Repeat("a", 95))
	if _, err := New(Config{
		BinDir:     binDir,
		RuntimeDir: longDir,
		StateDir:   t.TempDir(),
	}); err == nil {
		t.Fatalf("expected runtime dir producing >96-byte socket path to fail closed")
	}
}
