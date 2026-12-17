package ipc

import (
	"context"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func shortTestDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "dv-t-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	if runtime.GOOS != "windows" && ValidateSocketPath(filepath.Join(dir, "b.sock")) != nil {
		_ = os.RemoveAll(dir)
		dir, err = os.MkdirTemp("/tmp", "dv-t-")
		if err != nil {
			t.Fatalf("MkdirTemp /tmp: %v", err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestAuthenticatedIPCTransportEndToEndAndIsolation(t *testing.T) {
	dir := shortTestDir(t)
	sockPath := filepath.Join(dir, "b.sock")

	auth := NewAuthenticator(30 * time.Second)
	selfPeer, err := CurrentPeerIdentity()
	if err != nil {
		t.Fatalf("CurrentPeerIdentity: %v", err)
	}

	rtSecret, err := auth.RegisterPrincipal("runtime-1", domain.RoleRuntime, selfPeer)
	if err != nil {
		t.Fatalf("register runtime: %v", err)
	}
	uiSecret, err := auth.RegisterPrincipal("ui-1", domain.RoleUI, selfPeer)
	if err != nil {
		t.Fatalf("register ui: %v", err)
	}
	appSecret, err := auth.RegisterPrincipal("approval-1", domain.RoleApproval, selfPeer)
	if err != nil {
		t.Fatalf("register approval: %v", err)
	}
	supSecret, err := auth.RegisterPrincipal("supervisor-1", domain.RoleSupervisor, selfPeer)
	if err != nil {
		t.Fatalf("register supervisor: %v", err)
	}

	var disconnects atomic.Int32
	var approvalDisconnects atomic.Int32
	var receivedProposal atomic.Int32
	var receivedDecision atomic.Int32

	srv, err := NewServer(ServerConfig{
		SocketPath:    sockPath,
		Authenticator: auth,
		Handler: func(_ context.Context, principal VerifiedPrincipal, msgType string, payload []byte) (any, error) {
			switch msgType {
			case MsgActionProposal:
				receivedProposal.Add(1)
				return ProposalResponse{Result: domain.ActionResult{ActionID: "a1", Outcome: domain.OutcomeVerified}}, nil
			case MsgApprovalDecision:
				receivedDecision.Add(1)
				return map[string]bool{"ok": true}, nil
			case MsgSupervisorPing:
				return SupervisorPingResponse{SessionID: "sess-1", Epoch: 1, PID: os.Getpid(), MonitorHealthy: true}, nil
			case MsgEmergencyStop:
				return EmergencyStopResponse{OldEpoch: 1, NewEpoch: 2}, nil
			default:
				return nil, ErrForbiddenRole
			}
		},
		OnDisconnect: func(p VerifiedPrincipal) {
			disconnects.Add(1)
		},
		OnApprovalDisconnect: func(p VerifiedPrincipal) {
			approvalDisconnects.Add(1)
		},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() { _ = srv.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. RoleRuntime submits valid ActionProposal -> allowed.
	rtClient, err := Dial(ctx, sockPath, "runtime-1", rtSecret)
	if err != nil {
		t.Fatalf("dial runtime: %v", err)
	}
	var propResp ProposalResponse
	if err := rtClient.Call(ctx, MsgActionProposal, ProposalRequest{
		Proposal: domain.ActionProposal{ActionID: "a1", SessionID: "sess-1", Epoch: 1},
	}, &propResp); err != nil {
		t.Fatalf("runtime proposal failed: %v", err)
	}
	if propResp.Result.Outcome != domain.OutcomeVerified || receivedProposal.Load() != 1 {
		t.Fatalf("unexpected proposal response: %+v", propResp)
	}

	// 2. RoleRuntime attempting ApprovalSubscribe or ApprovalDecision MUST be rejected (ADR-0003).
	if err := rtClient.SubscribeApproval(ctx); err == nil || !strings.Contains(err.Error(), ErrForbiddenRole.Error()) {
		t.Fatalf("runtime must not subscribe approval; got err=%v", err)
	}
	if err := rtClient.Call(ctx, MsgApprovalDecision, ApprovalDecisionPayload{ChallengeID: "c1", Approved: true}, nil); err == nil {
		t.Fatal("runtime must not submit approval decision")
	}

	// 3. RoleUI attempting ActionProposal or LeaseAcquire MUST be rejected (ADR-0003 / Pi P1-2).
	uiClient, err := Dial(ctx, sockPath, "ui-1", uiSecret)
	if err != nil {
		t.Fatalf("dial ui: %v", err)
	}
	if err := uiClient.Call(ctx, MsgActionProposal, ProposalRequest{}, nil); err == nil || !strings.Contains(err.Error(), ErrForbiddenRole.Error()) {
		t.Fatalf("RoleUI must not submit ActionProposal; got err=%v", err)
	}
	if err := uiClient.Call(ctx, MsgLeaseAcquire, LeaseRequest{SessionID: "sess-1"}, nil); err == nil || !strings.Contains(err.Error(), ErrForbiddenRole.Error()) {
		t.Fatalf("RoleUI must not acquire write lease; got err=%v", err)
	}
	// RoleUI MAY invoke EmergencyStop.
	var stopResp EmergencyStopResponse
	if err := uiClient.Call(ctx, MsgEmergencyStop, EmergencyStopPayload{Reason: domain.RevokeEscTerminate, Detail: "user stop"}, &stopResp); err != nil {
		t.Fatalf("RoleUI emergency stop failed: %v", err)
	}
	if stopResp.NewEpoch != 2 {
		t.Fatalf("unexpected emergency stop response: %+v", stopResp)
	}
	_ = uiClient.Close()

	// 4. RoleApproval subscribes, receives broker-signed challenge (with nonce), and returns signed decision.
	appClient, err := Dial(ctx, sockPath, "approval-1", appSecret)
	if err != nil {
		t.Fatalf("dial approval: %v", err)
	}
	if err := appClient.SubscribeApproval(ctx); err != nil {
		t.Fatalf("SubscribeApproval failed: %v", err)
	}
	if !srv.ApprovalConnected() {
		t.Fatal("expected server to report ApprovalConnected=true")
	}
	// Duplicate concurrent RoleApproval subscriber MUST be rejected.
	appSecret2, err := auth.RegisterPrincipal("approval-2", domain.RoleApproval, selfPeer)
	if err != nil {
		t.Fatalf("register approval-2: %v", err)
	}
	appClient2, err := Dial(ctx, sockPath, "approval-2", appSecret2)
	if err != nil {
		t.Fatalf("dial approval-2: %v", err)
	}
	if err := appClient2.SubscribeApproval(ctx); err == nil || !strings.Contains(err.Error(), ErrApprovalAlreadyOpen.Error()) {
		t.Fatalf("expected duplicate approval subscriber rejection, got %v", err)
	}
	_ = appClient2.Close()

	const wantNonce = "broker-only-secret-nonce-123456"
	if err := srv.PushApprovalChallenge(ApprovalChallengePayload{
		ChallengeID:    "ch-1",
		ChallengeNonce: wantNonce,
		SessionID:      "sess-1",
		Epoch:          1,
		Summary:        "Click Submit",
	}); err != nil {
		t.Fatalf("PushApprovalChallenge failed: %v", err)
	}
	select {
	case prompt := <-appClient.Challenges():
		if prompt.ChallengeID != "ch-1" || prompt.ChallengeNonce != wantNonce {
			t.Fatalf("unexpected pushed challenge: %+v", prompt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for broker-signed approval challenge")
	}

	if err := appClient.Call(ctx, MsgApprovalDecision, ApprovalDecisionPayload{
		ChallengeID:    "ch-1",
		ChallengeNonce: wantNonce,
		Epoch:          1,
		Approved:       true,
	}, nil); err != nil {
		t.Fatalf("approval decision call failed: %v", err)
	}
	if receivedDecision.Load() != 1 {
		t.Fatalf("expected 1 approval decision, got %d", receivedDecision.Load())
	}

	// 5. RoleSupervisor ping works.
	supClient, err := Dial(ctx, sockPath, "supervisor-1", supSecret)
	if err != nil {
		t.Fatalf("dial supervisor: %v", err)
	}
	var pingResp SupervisorPingResponse
	if err := supClient.Call(ctx, MsgSupervisorPing, nil, &pingResp); err != nil {
		t.Fatalf("supervisor ping failed: %v", err)
	}
	if !pingResp.MonitorHealthy || pingResp.PID != os.Getpid() {
		t.Fatalf("unexpected ping resp: %+v", pingResp)
	}
	_ = supClient.Close()

	// 6. Dropping RoleApproval fires OnApprovalDisconnect and clears ApprovalConnected.
	_ = appClient.Close()
	_ = rtClient.Close()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !srv.ApprovalConnected() && approvalDisconnects.Load() == 1 && disconnects.Load() >= 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if srv.ApprovalConnected() || approvalDisconnects.Load() != 1 {
		t.Fatalf("expected approval disconnect callback, connected=%v count=%d", srv.ApprovalConnected(), approvalDisconnects.Load())
	}
}

func TestIPCPeerMismatchAndOneShotTicketFile(t *testing.T) {
	dir := shortTestDir(t)
	sockPath := filepath.Join(dir, "peer.sock")

	auth := NewAuthenticator(30 * time.Second)
	regPeer := PeerIdentity{PID: 4242, BinaryPath: "/usr/bin/expected-runtime"}
	secret, err := auth.RegisterPrincipal("rt-mismatch", domain.RoleRuntime, regPeer)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	// Inject mismatched OS peer (different PID) -> server MUST reject even with valid HMAC secret!
	srv, err := NewServer(ServerConfig{
		SocketPath:    sockPath,
		Authenticator: auth,
		PeerInspector: func(_ net.Conn) (PeerIdentity, error) {
			return PeerIdentity{PID: 9999, BinaryPath: "/usr/bin/impostor"}, nil
		},
		Handler: func(_ context.Context, _ VerifiedPrincipal, _ string, _ []byte) (any, error) {
			return map[string]bool{"ok": true}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() { _ = srv.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := Dial(ctx, sockPath, "rt-mismatch", secret)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.Close() }()

	if err := c.Call(ctx, MsgActionProposal, ProposalRequest{}, nil); err == nil {
		t.Fatalf("expected spoofed OS peer to be rejected fail-closed")
	}

	// One-shot 0600 ticket file must decode once and delete immediately.
	ticketPath := filepath.Join(dir, "approval.ticket")
	if err := WriteTicketFile(ticketPath, Ticket{
		PrincipalID: "approval-1",
		Role:        domain.RoleApproval,
		SocketPath:  sockPath,
		SecretHex:   hex.EncodeToString(secret),
	}); err != nil {
		t.Fatalf("WriteTicketFile: %v", err)
	}
	gotT, gotSecret, err := ConsumeTicketFile(ticketPath)
	if err != nil {
		t.Fatalf("ConsumeTicketFile: %v", err)
	}
	if gotT.PrincipalID != "approval-1" || len(gotSecret) != len(secret) || gotT.SecretHex != "" {
		t.Fatalf("unexpected consumed ticket: %+v", gotT)
	}
	if _, err := os.Stat(ticketPath); !os.IsNotExist(err) {
		t.Fatalf("ticket file must be deleted immediately after ConsumeTicketFile; err=%v", err)
	}

	// Codex P0-04: ConsumeTicketFile MUST NEVER delete non-ticket or malformed files!
	victimTxt := filepath.Join(dir, "important.txt")
	if err := os.WriteFile(victimTxt, []byte("precious user data"), 0o600); err != nil {
		t.Fatalf("write victim.txt: %v", err)
	}
	if _, _, err := ConsumeTicketFile(victimTxt); err == nil {
		t.Fatalf("expected non-.ticket file to fail")
	}
	if _, err := os.Stat(victimTxt); err != nil {
		t.Fatalf("P0-04 VIOLATION: ConsumeTicketFile deleted non-ticket file: %v", err)
	}

	malformedTicket := filepath.Join(dir, "malformed.ticket")
	if err := os.WriteFile(malformedTicket, []byte("not-a-divemakeup-ticket"), 0o600); err != nil {
		t.Fatalf("write malformed.ticket: %v", err)
	}
	if _, _, err := ConsumeTicketFile(malformedTicket); err == nil {
		t.Fatalf("expected malformed .ticket to fail")
	}
	if _, err := os.Stat(malformedTicket); err != nil {
		t.Fatalf("P0-04 VIOLATION: ConsumeTicketFile deleted malformed file: %v", err)
	}
}
