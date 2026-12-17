# Dive Makeup

**Open-source, clean-room, 100% Go + MyGo Native GPU real-time AI Computer Use Companion & Agent Harness.**

- **License**: Apache-2.0 (100% Clean-Room implementation; zero AGPL/GPL/proprietary code or assets).
- **Architecture**: Zero-WebView native GPU desktop UI (`github.com/egoist/mygo v1.0.0-beta.13` Signals API) strictly decoupled from a Zero-MyGo pure-Go core (`CGO_ENABLED=0` across `darwin/arm64`, `darwin/amd64`, `windows/amd64`, `windows/arm64`).
- **Defense-in-Depth Isolation**:
  - **Unified Launcher (`cmd/dive-launcher`)**: See [ADR-0004](docs/adr/0004-unified-launcher-roleui-ipc.md). Single user-facing entry point for macOS `.app` and Windows MSIX/Portable packages. Launches **only** read-only `cmd/dive` by default (zero Accessibility/Input Monitoring prompts); starts controlled execution (`dive-broker` via inherited stdin pipe bootstrap, persistent `cmd/dive-approval`, and `dive-supervisor`) strictly after explicit in-UI double confirmation; provides dynamic `--mcp-stdio` provisioning with zero static ticket files.
  - **M1 Read-Only Tutor (`cmd/dive`)**: See [ADR-0002](docs/adr/0002-m1-readonly-boundaries.md). Links ZERO OS write/focus-injection, broker, launcher, or SQLite packages, and NEVER imports `internal/ipc` directly (all read-only `RoleUI` communication routes strictly through AST-verified `internal/uiclient`); requests ONLY Screen Recording + optional Microphone; enforces OS-level exact-WindowID own-window exclusion + `OwnWindowRegions` fallback masking + privacy hard floors (password managers, OS auth/lock, SecureInput, protected terminals); includes built-in 100% Native GPU Replay timeline.
  - **M1.5 Controlled Execution (`cmd/dive-broker`, `cmd/dive-approval`, `cmd/dive-supervisor`, `cmd/dive-runtime`)**: See [ADR-0003](docs/adr/0003-m15-controlled-execution.md). Sole login-session `SafetyBroker` over mutually authenticated OS-peer-verified + HMAC-SHA256 AF_UNIX IPC; fail-closed startup requiring live takeover monitor + target verifier; broker-exclusive challenge nonces delivered only to the minimal persistent `cmd/dive-approval` window (fresh armed pointer gesture, keyboard activation blocked); `InputLedger` ownership tracking & watchdog crash recovery; zero-CGO macOS CoreGraphics & Windows `SendInput` executors; L0–L3 tiered Decision Engine (`gemini-decision-2`, Cloudflare `clef-flash`, OpenCode Go `deepseek-v4.1-flash`).
  - **M2/M3 Durable Harness (`internal/store`, `internal/engine/classic`, `internal/mcpserver`, `cmd/dive-mcp`)**: Authoritative single-writer pure-Go SQLite WAL (`modernc.org/sqlite`, `synchronous=FULL`, `foreign_keys=ON`, `>= 3.51.3` guard) fenced strictly behind `dive-broker` IPC; sandboxed Markdown VFS (`notes.md`, `memory.md`, `preferences.md`, `shared/memory.md`, `task<N>/notes.md`) with per-principal ACLs; Dual Engine (Realtime Tutor + Classic OpenAI/Anthropic-compatible discrete planner with pre-dispatch intent persistence & fresh postcondition verification); official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk`) stdio server; `--doctor` and `--eval` offline CLI diagnostics.

## Quick Start

```bash
# Run all CI verification gates (toolchain, Zero-MyGo, ADR-0002/0004 allowlist,
# AST Gates 2b/2c/2d + uiclient-readonly, Gate 2e proposer/launcher isolation,
# 7 binaries x 4 targets CGO_ENABLED=0 builds, unit tests, CGO_ENABLED=1 -race, go vet)
./scripts/check_gates.sh

# Build all 7 sibling binaries for your platform, then launch via dive-launcher
go build -o bin/ ./cmd/...
./bin/dive-launcher --lang zh

# Run offline read-only diagnostics (zero network, zero secrets printed)
./bin/dive-launcher --doctor

# Run deterministic zero-network evaluation suite (3 sandboxes + DSL + L0 Decision)
./bin/dive-launcher --eval

# Print ready-to-paste Claude Desktop / Cursor / Codex MCP config JSON
./bin/dive-launcher --print-mcp-config

# Package reproducible desktop installers (macOS .app/.dmg, Windows Portable ZIP/MSIX, Linux Preview .tar.gz/.deb/.rpm)
VERSION=0.2.0 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.2.0 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.2.0 ARCH=amd64 ./scripts/package_linux.sh
```

## Platform Support & Release Packages

| Platform | Architectures | Release Packages | Status |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`, `.app.tar.gz` | Full Native (ScreenCaptureKit, CoreGraphics, AudioCapture, CGEventTap) |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`, `-portable.zip` | Full Native (DXGI Duplication, WDA exclusion, SendInput, WH_KEYBOARD_LL/WH_MOUSE_LL) |
| **Linux** | `amd64`, `arm64` | `-preview.tar.gz`, `.deb`, `.rpm` | **Preview** (MyGo GTK4/Vulkan UI, 3 offline sandboxes, Replay, SQLite/VFS, `SO_PEERCRED` IPC, MCP stdio; native PipeWire/X11 screen capture & input execution fail closed until M4) |

## Architecture & Binaries

| Binary | Role | Hard Isolation Gate |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | Single user-facing entry point (`.app` / MSIX), mode orchestrator, `--mcp-stdio`, `--print-mcp-config`, `--doctor`, `--eval` | Zero-MyGo (Gate 1), Zero Broker/Executor/Store/SQLite (Gate 2e) |
| `cmd/dive` | Native GPU Read-Only Tutor UI, Onboarding, Settings, LiveBar Mode Switch, Native Replay | ADR-0002/0004 allowlist, AST Gates 2b/2c/2d + `uiclient-readonly`, zero write/store/direct-IPC |
| `cmd/dive-broker` | Sole trusted `SafetyBroker`, mutually authenticated AF_UNIX IPC server, OS executor, single-writer SQLite WAL | Zero-MyGo (Gate 1), fail-closed takeover monitor & target verification, inherited stdin pipe bootstrap |
| `cmd/dive-approval` | Minimal persistent isolated interactive approval window (fresh armed pointer gesture only) | Zero DSL/UI/uiclient/launcher/Broker/Executor/Store (Gate 3) |
| `cmd/dive-supervisor` | Broker watchdog & crash-recovery `InputLedger` input releaser (outside Windows Job Object) | Zero-MyGo (Gate 1) |
| `cmd/dive-runtime` | Realtime & Classic (OpenAI/Anthropic-compat) proposer over authenticated IPC | Zero-MyGo (Gate 1), Zero Broker/Executor/Store (Gate 2e) |
| `cmd/dive-mcp` | Official Go MCP SDK stdio server for external coding agents | Zero-MyGo (Gate 1), Zero Broker/Executor/Store (Gate 2e), stdout JSON-RPC only |

## QA, Fuzzing & Real-OS E2E

```bash
# Run Go native fuzzing across 6 core packages (dsl, ipc, domain, privacy, realtime/{qwen,gemini}, store)
make fuzz FUZZ_TIME=10s

# Run micro-benchmarks for DSL parsing, HMAC IPC framing, coordinate transforms, and 1080p self-pollution scans
make bench

# Run offline visual test suite with fail-closed anti-omission manifest check (78/78 expected cases)
make visual-offline
```

For real-OS desktop E2E (`pywinauto` UIA + click-through + broker force-kill recovery on Windows 11, `CGWindow`/`AXUIElement` + privacy adversarial checks on macOS, and independent `@midscene/computer` black-box AI UX exploration), see [`qa/README.md`](qa/README.md).

## Compliance & Design Records

- [ADR-0002: M1 Read-Only Boundaries](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003: M1.5 Controlled Execution & SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004: Unified Multi-Process Launcher & Read-Only RoleUI IPC](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [Clean-Room Provenance & Compliance](docs/CLEANROOM.md)
- [Microsoft Store 7.20 Disclosure Draft](docs/compliance/ms-store-7.20-draft.md)
