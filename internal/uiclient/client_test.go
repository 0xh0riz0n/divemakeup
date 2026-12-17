package uiclient

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/ipc"
)

func TestLauncherAndBrokerReadClientRoundTripAndConsentFailClosed(t *testing.T) {
	dir, err := os.MkdirTemp("", "dv-uic-")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: "/test/dive"}
	auth := ipc.NewAuthenticator(30 * time.Second)
	secLauncher, err := auth.RegisterPrincipal("ui-launch-1", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register ui-launch: %v", err)
	}
	secBroker, err := auth.RegisterPrincipal("ui-broker-1", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register ui-broker: %v", err)
	}

	sock := filepath.Join(dir, "c.sock")
	srv, err := ipc.NewServer(ipc.ServerConfig{
		SocketPath:    sock,
		Authenticator: auth,
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
		Handler: func(_ context.Context, _ ipc.VerifiedPrincipal, msgType string, payload []byte) (any, error) {
			switch msgType {
			case ipc.MsgUserIntent:
				var req ipc.UserIntentRequest
				_ = json.Unmarshal(payload, &req)
				if req.Action == "enable_execution" && req.ConsentAcknowledged {
					return ipc.UserIntentResponse{Mode: "controlled_exec", BrokerReady: true, ApprovalPID: 4242}, nil
				}
				return ipc.UserIntentResponse{Mode: "tutor", BrokerReady: false}, nil
			case ipc.MsgBrokerStatus:
				return ipc.BrokerStatusResponse{SessionID: "s1", Epoch: 3, MonitorHealthy: true, ApprovalReady: true}, nil
			case ipc.MsgTaskList:
				return ipc.TaskListResponse{Tasks: []ipc.TaskSummary{{ID: "t1", Title: "Demo", Status: "completed"}}}, nil
			case ipc.MsgTaskSteps:
				return ipc.TaskStepsResponse{
					TaskID: "t1",
					Steps: []ipc.TaskStepSummary{{
						Seq:             1,
						ActionID:        "a1",
						ActionKind:      "click",
						Summary:         "Click save",
						Outcome:         domain.OutcomeVerified,
						Verified:        true,
						AnnotationsJSON: `[{"op":"circle","points":[{"x":120,"y":80}],"radius":20,"color":"blue"}]`,
					}},
				}, nil
			case ipc.MsgEmergencyStop:
				return ipc.EmergencyStopResponse{OldEpoch: 3, NewEpoch: 4}, nil
			default:
				return nil, ipc.ErrForbiddenRole
			}
		},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	defer func() { _ = srv.Close() }()

	// Write ticket for LauncherClient and verify consumption deletes file.
	lTicket := filepath.Join(dir, "ui-launch.ticket")
	if err := ipc.WriteTicketFileExclusive(lTicket, ipc.Ticket{
		PrincipalID: "ui-launch-1",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secLauncher),
	}); err != nil {
		t.Fatalf("write launcher ticket: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	lc, err := DialLauncherTicket(ctx, lTicket)
	if err != nil {
		t.Fatalf("DialLauncherTicket: %v", err)
	}
	defer func() { _ = lc.Close() }()
	if _, err := os.Stat(lTicket); !os.IsNotExist(err) {
		t.Fatalf("expected ticket deleted after consume")
	}

	// Fail closed when consentAck == false.
	if _, err := lc.EnableExecution(ctx, false); err == nil {
		t.Fatalf("expected EnableExecution(false) to fail closed")
	}
	resp, err := lc.EnableExecution(ctx, true)
	if err != nil || resp.Mode != "controlled_exec" || resp.ApprovalPID != 4242 {
		t.Fatalf("EnableExecution(true) unexpected: resp=%+v err=%v", resp, err)
	}

	// Verify BrokerReadClient read-only calls + validated annotation decoding.
	bTicket := filepath.Join(dir, "ui-broker.ticket")
	if err := ipc.WriteTicketFileExclusive(bTicket, ipc.Ticket{
		PrincipalID: "ui-broker-1",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secBroker),
	}); err != nil {
		t.Fatalf("write broker ticket: %v", err)
	}
	bc, err := DialBrokerTicket(ctx, bTicket)
	if err != nil {
		t.Fatalf("DialBrokerTicket: %v", err)
	}
	defer func() { _ = bc.Close() }()

	tasks, err := bc.ListTasks(ctx, 10)
	if err != nil || len(tasks) != 1 || tasks[0].ID != "t1" {
		t.Fatalf("ListTasks unexpected: %+v err=%v", tasks, err)
	}
	steps, err := bc.ListTaskSteps(ctx, "t1", 0, 10)
	if err != nil || len(steps.Steps) != 1 {
		t.Fatalf("ListTaskSteps unexpected: %+v err=%v", steps, err)
	}
	// Codex P2-10: Outcome MUST be human-readable string ("verified"), NEVER uint8 Unicode control char!
	if steps.Steps[0].Outcome != "verified" {
		t.Fatalf("expected Outcome=\"verified\", got %q", steps.Steps[0].Outcome)
	}
	annots := steps.Steps[0].Annotations
	if len(annots) != 1 || annots[0].Op != dsl.AnnotCircle {
		t.Fatalf("ListTaskSteps validated annotations unexpected: %+v", annots)
	}
	// Invalid/malformed annotations are dropped fail-closed.
	if bad := DecodeValidatedAnnotations(`[{"op":"circle","points":[{"x":1,"y":2}],"radius":-5}]`); len(bad) != 0 {
		t.Fatalf("expected invalid negative-radius annotation dropped, got %+v", bad)
	}
	stopResp, err := bc.EmergencyStop(ctx, domain.RevokeEscTerminate, "user stop")
	if err != nil || stopResp.NewEpoch != 4 {
		t.Fatalf("EmergencyStop unexpected: %+v err=%v", stopResp, err)
	}
}
