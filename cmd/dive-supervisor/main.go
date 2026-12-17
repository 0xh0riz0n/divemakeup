package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/executor"
	"github.com/web-casa/divemakeup/internal/ipc"
)

// recoverOwnedInputs reads the broker's atomic InputLedger snapshot and releases ONLY
// app-owned/indeterminate keys and buttons via a release-only OS executor (never touching human keys).
// If expectedSessionID is non-empty, mismatched session snapshots are left untouched (Codex P1-14).
func recoverOwnedInputs(logger *slog.Logger, snapshotPath, expectedSessionID string, releaser broker.Executor) error {
	snap, err := broker.ReadSnapshot(snapshotPath)
	if err != nil {
		if os.IsNotExist(err) {
			logger.Info("no residual ledger snapshot found; clean state")
			return nil
		}
		return fmt.Errorf("read ledger snapshot: %w", err)
	}
	if expectedSessionID != "" && snap.SessionID != expectedSessionID {
		logger.Warn("ledger snapshot belongs to a different session; refusing cross-session release/removal",
			"expected_session", expectedSessionID,
			"snapshot_session", snap.SessionID,
		)
		return nil
	}
	logger.Info("inspected crash-recovery ledger snapshot",
		"session_id", snap.SessionID,
		"epoch", snap.Epoch,
		"owned_keys", len(snap.OwnedKeys),
		"owned_buttons", len(snap.OwnedButtons),
	)
	if len(snap.OwnedKeys) == 0 && len(snap.OwnedButtons) == 0 {
		return nil
	}
	var errs []error
	for _, btn := range snap.OwnedButtons {
		if err := releaser.ReleaseButton(btn); err != nil {
			errs = append(errs, fmt.Errorf("release button %q: %w", btn, err))
		}
	}
	for _, k := range snap.OwnedKeys {
		if err := releaser.ReleaseKey(k); err != nil {
			errs = append(errs, fmt.Errorf("release key %q: %w", k, err))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	// All owned inputs confirmed released -> remove stale snapshot cleanly.
	_ = os.Remove(snapshotPath)
	logger.Info("crash-recovery released all app-owned inputs cleanly",
		"released_keys", len(snap.OwnedKeys),
		"released_buttons", len(snap.OwnedButtons),
	)
	return nil
}

// dive-supervisor is the minimal zero-MyGo watchdog process.
// If dive-broker crashes unexpectedly while holding keys/buttons, dive-supervisor reads
// the broker's atomic InputLedger snapshot and releases ONLY app-owned held inputs.
func main() {
	snapshotPath := flag.String("ledger-snapshot", "", "Path to dive-broker InputLedger snapshot JSON")
	expectedSession := flag.String("session-id", "", "Expected broker session ID bound to -ledger-snapshot (prevents cross-session ledger cleanup; Codex P1-14)")
	recoverLedger := flag.Bool("recover-ledger", false, "Release all app-owned keys/buttons recorded in -ledger-snapshot")
	ticketFile := flag.String("ticket-file", "", "Optional one-shot 0600 IPC ticket file to monitor dive-broker liveness")
	ticketStdin := flag.Bool("ticket-stdin", false, "Read one-shot broker ticket path from inherited stdin pipe (zero-race launcher mode)")
	pingInterval := flag.Duration("ping-interval", 500*time.Millisecond, "Broker liveness ping interval when -ticket-file or -ticket-stdin is set")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	resolvedTicket := *ticketFile
	if *ticketStdin {
		p, err := ipc.ReadTicketPathFromReader(os.Stdin)
		if err != nil {
			logger.Error("failed to read supervisor ticket path from stdin", "err", err)
			os.Exit(1)
		}
		resolvedTicket = p
	}

	if resolvedTicket != "" {
		ticket, secret, err := ipc.ConsumeTicketFile(resolvedTicket)
		if err != nil {
			logger.Error("failed to consume supervisor ticket", "err", err)
			os.Exit(1)
		}
		if ticket.Role != domain.RoleSupervisor {
			clear(secret)
			logger.Error("fail-closed: ticket role is not supervisor", "role", ticket.Role)
			os.Exit(1)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		client, err := ipc.Dial(ctx, ticket.SocketPath, ticket.PrincipalID, secret)
		clear(secret)
		cancel()
		if err != nil {
			logger.Error("failed to connect to broker IPC", "err", err)
			os.Exit(1)
		}
		defer func() { _ = client.Close() }()

		const maxConsecutivePingFailures = 3
		consecutiveFails := 0
		ticker := time.NewTicker(*pingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-client.Done():
				logger.Warn("broker IPC disconnected; initiating crash-recovery release")
				if *snapshotPath == "" {
					logger.Error("broker disconnected with no -ledger-snapshot configured (fail-closed)")
					os.Exit(1)
				}
				if err := recoverOwnedInputs(logger, *snapshotPath, *expectedSession, executor.NewReleaseOnly(0)); err != nil {
					logger.Error("crash recovery failed (fail-closed)", "err", err)
					os.Exit(1)
				}
				return
			case <-ticker.C:
				pCtx, pCancel := context.WithTimeout(context.Background(), 2*time.Second)
				var resp ipc.SupervisorPingResponse
				err := client.Call(pCtx, ipc.MsgSupervisorPing, nil, &resp)
				pCancel()
				if err == nil {
					consecutiveFails = 0
					continue
				}
				consecutiveFails++
				logger.Warn("broker ping failed", "attempt", consecutiveFails, "max", maxConsecutivePingFailures, "err", err)
				if consecutiveFails < maxConsecutivePingFailures {
					continue
				}
				logger.Error("broker missed consecutive liveness pings; initiating crash-recovery release")
				if *snapshotPath == "" {
					logger.Error("cannot recover owned inputs without -ledger-snapshot (fail-closed)")
					os.Exit(1)
				}
				if rErr := recoverOwnedInputs(logger, *snapshotPath, *expectedSession, executor.NewReleaseOnly(0)); rErr != nil {
					logger.Error("crash recovery failed (fail-closed)", "err", rErr)
					os.Exit(1)
				}
				return
			}
		}
	}

	if *snapshotPath == "" {
		fmt.Fprintln(os.Stderr, "dive-supervisor ready (no snapshot path provided)")
		return
	}

	if *recoverLedger {
		if err := recoverOwnedInputs(logger, *snapshotPath, *expectedSession, executor.NewReleaseOnly(0)); err != nil {
			logger.Error("ledger crash recovery failed", "err", err)
			os.Exit(1)
		}
		return
	}

	snap, err := broker.ReadSnapshot(*snapshotPath)
	if err != nil {
		if os.IsNotExist(err) {
			logger.Info("no residual ledger snapshot found; clean state")
			return
		}
		logger.Error("failed to read ledger snapshot", "err", err)
		os.Exit(1)
	}

	logger.Info("inspected crash-recovery ledger snapshot",
		"session_id", snap.SessionID,
		"epoch", snap.Epoch,
		"owned_keys", len(snap.OwnedKeys),
		"owned_buttons", len(snap.OwnedButtons),
	)
}
