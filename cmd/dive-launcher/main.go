package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/web-casa/divemakeup/internal/launcher"
)

// dive-launcher is the single user-facing entry point for Dive Makeup (ADR-0004).
// It is zero-MyGo, zero-broker, and zero-sqlite:
//   - Default mode launches ONLY read-only cmd/dive (no Accessibility/Input Monitoring prompts).
//   - Controlled execution (dive-broker + persistent dive-approval + dive-supervisor) starts ONLY
//     after explicit in-UI double-confirmation consent (or explicit --accept-execution-consent).
func main() {
	os.Exit(run())
}

// run encapsulates the launcher lifecycle so all deferred cleanups ALWAYS execute before process exit (Codex P2-05).
func run() int {
	langFlag := flag.String("lang", "zh", "UI language: zh or en")
	configFlag := flag.String("config", "", "Optional path to config.json")
	afterTCCFlag := flag.Bool("after-tcc-restart", false, "Resume macOS onboarding after Screen Recording TCC relaunch")
	providerFlag := flag.String("provider", "", "Optional provider override: mock, qwen, or gemini")
	sandboxFlag := flag.String("sandbox", "", "Optional startup offline sandbox: flyer_annotate, guide_finder, or mock_form")
	acceptExec := flag.Bool("accept-execution-consent", false, "Explicit CLI opt-in to enable controlled execution plane (required for --mcp-stdio)")
	mcpStdio := flag.Bool("mcp-stdio", false, "Provision a fresh RoleMCP session and serve official MCP over stdio (requires --accept-execution-consent)")
	printMCPConfig := flag.Bool("print-mcp-config", false, "Print ready-to-paste Claude Desktop / Cursor / Codex MCP config JSON and exit")
	doctorFlag := flag.Bool("doctor", false, "Run read-only offline diagnostics via sibling dive binary and exit")
	evalFlag := flag.Bool("eval", false, "Run deterministic offline evaluation suite via sibling dive binary and exit")
	versionFlag := flag.Bool("version", false, "Print Dive Makeup version and exit")
	flag.Parse()

	if *versionFlag {
		fmt.Printf("Dive Makeup %s\n", launcher.Version)
		return 0
	}

	if *printMCPConfig {
		exe, _ := os.Executable()
		snippet, err := launcher.MCPConfigJSON(exe)
		if err != nil {
			fmt.Fprintf(os.Stderr, "dive-launcher: format mcp config failed: %v\n", err)
			return 1
		}
		fmt.Print(snippet)
		return 0
	}

	if *mcpStdio && !*acceptExec {
		fmt.Fprintln(os.Stderr, "dive-launcher: fail-closed: --mcp-stdio requires explicit --accept-execution-consent")
		return 1
	}

	bins, err := launcher.DiscoverSiblingBinaries("")
	if err != nil {
		fmt.Fprintf(os.Stderr, "dive-launcher: sibling binary verification failed: %v\n", err)
		return 1
	}

	// Delegate --doctor and --eval straight to verified read-only sibling `dive` without touching IPC/broker.
	if *doctorFlag || *evalFlag {
		var args []string
		if *doctorFlag {
			args = append(args, "-doctor")
			if *configFlag != "" {
				args = append(args, "-config", *configFlag)
			}
		} else {
			args = append(args, "-eval")
		}
		cmd := exec.Command(bins.Dive, args...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				return ee.ExitCode()
			}
			fmt.Fprintf(os.Stderr, "dive-launcher: delegate failed: %v\n", err)
			return 1
		}
		return 0
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	orch, err := launcher.New(launcher.Config{
		RequireHealthyTakeover: true,
		Logger:                 logger,
	})
	if err != nil {
		logger.Error("failed to initialize dive-launcher orchestrator", "err", err)
		return 1
	}
	defer func() { _ = orch.Close(context.Background()) }()

	if *mcpStdio {
		if err := orch.RunMCPStdio(ctx, *acceptExec); err != nil {
			logger.Error("mcp stdio session exited with error", "err", err)
			return 1
		}
		return 0
	}

	var uiArgs []string
	if *langFlag != "" {
		uiArgs = append(uiArgs, "-lang", *langFlag)
	}
	if *configFlag != "" {
		uiArgs = append(uiArgs, "-config", *configFlag)
	}
	if *afterTCCFlag {
		uiArgs = append(uiArgs, "-after-tcc-restart")
	}
	if *providerFlag != "" {
		uiArgs = append(uiArgs, "-provider", *providerFlag)
	}
	if *sandboxFlag != "" {
		uiArgs = append(uiArgs, "-sandbox", *sandboxFlag)
	}

	if err := orch.RunUI(ctx, uiArgs, *acceptExec); err != nil {
		logger.Error("dive-launcher exited with error", "err", err)
		return 1
	}
	return 0
}
