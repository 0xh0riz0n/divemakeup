<div align="center">

<p>
  <strong>English</strong> · <a href="./README.zh-CN.md">简体中文</a>
</p>

<p>
  <img src="./docs/assets/readme/en/hero.svg" width="100%" alt="Dive Makeup — Open-source cross-platform Skydive alternative, real-time visual desktop tutor and controllable AI Computer Use companion in 100% Go and MyGo Native GPU" />
</p>

<p>
  <strong>Open-source, cross-platform Skydive alternative</strong> — a 100% Go + MyGo Native GPU real-time visual desktop tutor &amp; controllable AI Computer Use companion for macOS 14+, Windows 10/11, and Linux.
</p>

<p>
  <a href="https://dive.makeup"><img src="https://img.shields.io/badge/Website-dive.makeup-2563EB?style=flat&labelColor=E8F3FF" alt="Website dive.makeup" /></a>
  <a href="https://github.com/web-casa/divemakeup/releases"><img src="https://img.shields.io/github/v/release/web-casa/divemakeup?style=flat&label=Release&labelColor=E8F3FF&color=2563EB" alt="Latest Release" /></a>
  <a href="https://github.com/web-casa/divemakeup/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/web-casa/divemakeup/ci.yml?branch=main&style=flat&label=CI&labelColor=E8F3FF&color=059669" alt="CI Status" /></a>
  <a href="./go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%C2%B7%20CGO%3D0-0284C7?style=flat&labelColor=E8F3FF" alt="Go 1.27.5 CGO=0" /></a>
  <a href="./docs/adr/0002-m1-readonly-boundaries.md"><img src="https://img.shields.io/badge/Default%20Mode-M1%20Read--Only-059669?style=flat&labelColor=ECFDF5" alt="M1 Read-Only Default" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-Apache--2.0-4F46E5?style=flat&labelColor=EEF2FF" alt="Apache-2.0 License" /></a>
</p>

<p>
  <a href="#looking-for-an-open-source-skydive-alternative">Skydive Alternative</a> ·
  <a href="#downloads--platform-support">Downloads</a> ·
  <a href="#how-it-works">How It Works</a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="#architecture--isolation">Architecture</a> ·
  <a href="#qa-fuzzing--real-os-e2e">QA &amp; Verification</a> ·
  <a href="#design-records--compliance">Compliance</a>
</p>

</div>

---

## Looking for an Open-Source Skydive Alternative?

If you like the live screen-annotation and voice-guided desktop workflow pioneered by **OpenAI Skydive**, but need **Windows support**, **macOS 14+ compatibility**, **open-source auditability**, or **bring-your-own models (BYOK)**, **Dive Makeup** is built cleanly from scratch for that exact role:

| Dimension | OpenAI Skydive (Proprietary) | Dive Makeup (Open-Source Alternative) |
| :--- | :--- | :--- |
| **OS Support** | macOS 26+ only at launch | **macOS 14+ (`arm64`/`amd64`)**, **Windows 10/11 (`amd64`/`arm64`)**, **Linux Preview** |
| **License & Source** | Closed-source companion inside ChatGPT | **100% Clean-Room Apache-2.0** pure Go + MyGo Native GPU |
| **Models & Pricing** | Locked to ChatGPT Pro / Business Premium | **3-Tier BYOK Models** — Realtime (Qwen Omni, Gemini Live, OpenAI Realtime, Custom), L1 Decision (Local/Gemini Decision 2/Cloudflare Clef/Flash), L3 Planner (DeepSeek, OpenAI, Claude, Ollama) |
| **Default Permissions** | High-privilege desktop automation | **M1 Read-Only by Default** (zero OS write packages linked; explicit opt-in for M1.5 writes) |
| **Agent Interop** | Closed runtime | **Official Go MCP SDK (`stdio`)** for Claude Desktop, Cursor &amp; Codex + SQLite WAL / VFS |

---

## Why Dive Makeup?

Most desktop AI agents either bundle a heavy browser shell or jump straight to blind mouse clicks. **Dive Makeup** is a clean-room, open-source desktop companion built in **100% Go + MyGo Native GPU** that starts as a lightweight **read-only visual tutor** and only unlocks OS input control when you explicitly opt in.

| Capability | What It Means for You |
| :--- | :--- |
| **~30 MB Native GPU UI** | Built on `github.com/egoist/mygo` Signals API with zero Electron and zero WebView. Fast startup, true `Alpha == 0` transparent click-through overlays, and crisp HiDPI rendering. |
| **Read-Only Tutor by Default** | The default `cmd/dive` UI binary compiles with **zero** OS write, broker, input-injection, or SQLite packages linked—enforced by CI AST allowlists across all 4 targets. |
| **Millisecond Human Takeover** | Double-Esc, the LiveBar Stop button, or physically touching your mouse/keyboard immediately revokes active write leases, clears overlays, and lets `dive-supervisor` release held keys. |
| **Open BYOK, 8 Languages & MCP** | Configure 3-tier models (Realtime + L1 Decision + L3 General Planner like DeepSeek/Claude/Ollama) with OS Keychain isolation, auto-follow 8 OS languages (`zh`/`en`/`zh-TW`/`ja`/`de`/`ko`/`es`/`fr`), and connect Claude Desktop, Cursor, or Codex via official Go MCP SDK (`stdio`). |

---

## How It Works

<p align="center">
  <img src="./docs/assets/readme/en/workflow.svg" width="100%" alt="Four-step safe visual tutoring and takeover workflow: Observe Privately, Guide Visually, Approve Writes, Takeover Anytime" />
</p>

- **Zero Self-Pollution**: Excludes its own floating LiveBar and annotation windows via native OS capture filters (`SCContentFilter` on macOS, `WDA_EXCLUDEFROMCAPTURE` on Windows) with region-mask fallback and automated self-pollution detection.
- **Privacy Hard Floors**: Automatically pauses or masks capture when password managers, OS authentication prompts, SecureInput fields, lock screens, or protected terminals take focus.
- **Built-In Offline Sandboxes & Replay**: Practice visual annotations with zero API key or network access across 3 built-in mock workspaces, and inspect steps on a 100% native GPU Replay timeline.

---

## Downloads & Platform Support

Download prebuilt installers from **[GitHub Releases](https://github.com/web-casa/divemakeup/releases)**.

| Platform | Architectures | Release Packages | Status |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`, `.app.tar.gz` | **Full Native** — ScreenCaptureKit, CoreGraphics, AudioCapture, CGEventTap; Developer ID signing & Apple notarization enabled on release builds |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`, `-portable.zip` | **Full Native** — DXGI Desktop Duplication, `WDA` exclusion, `SendInput`, low-level input hooks |
| **Linux** | `amd64`, `arm64` | `-preview.tar.gz`, `.deb`, `.rpm` | **Preview** — MyGo GTK4/Vulkan UI, 3 offline sandboxes, Replay, SQLite/VFS, `SO_PEERCRED` IPC, MCP stdio (native PipeWire/X11 capture & input fail closed until M4) |

---

## Quick Start

### 1. Build & Launch Locally

Requires **Go 1.27.5** (`GOTOOLCHAIN=local`). Always launch through `dive-launcher`, which orchestrates sibling binaries and defaults to read-only Tutor mode:

```bash
# Build all 7 sibling binaries
go build -o bin/ ./cmd/...

# Launch Dive Makeup (defaults to read-only M1 Tutor UI; pass --lang zh or --lang en)
./bin/dive-launcher --lang en
```

### 2. Offline Diagnostics, Zero-Network Eval & MCP Setup

```bash
# Verify local permissions, binaries, and privacy health (zero network, zero secrets printed)
./bin/dive-launcher --doctor

# Run deterministic offline evaluation suite (3 sandboxes + DSL parser + L0 Decision rules)
./bin/dive-launcher --eval

# Print ready-to-paste Claude Desktop / Cursor / Codex MCP stdio config JSON
./bin/dive-launcher --print-mcp-config
```

<details>
<summary><strong>Developer Gates & Reproducible Local Packaging Commands</strong></summary>

```bash
# Full CI verification suite (Zero-MyGo gate, ADR-0002/0004 allowlists, AST Gates 2b–2e,
# 7 binaries x 4 targets CGO_ENABLED=0 cross-compile, unit tests, CGO_ENABLED=1 -race, go vet)
./scripts/check_gates.sh

# Build reproducible installers locally
VERSION=0.2.5 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.2.5 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.2.5 ARCH=amd64 ./scripts/package_linux.sh
```

</details>

---

## Architecture & Isolation

Dive Makeup strictly separates its MyGo GPU interface from a **Zero-MyGo pure-Go core** (`CGO_ENABLED=0` across `darwin/arm64`, `darwin/amd64`, `windows/amd64`, `windows/arm64`). Even if the UI were ever swapped or compromised, write privileges remain fenced behind OS-verified, HMAC-authenticated IPC and an isolated approval process.

<p align="center">
  <img src="./docs/assets/readme/en/architecture.svg" width="100%" alt="Dive Makeup multi-process defense-in-depth isolation architecture across dive-launcher, read-only dive UI, M1.5 SafetyBroker plane, and M2/M3 harness" />
</p>

| Binary | Responsibility | Hard Isolation Gate |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | Unified `.app` / MSIX entry point, mode orchestrator, `--mcp-stdio`, `--print-mcp-config`, `--doctor`, `--eval` | Zero-MyGo (Gate 1), zero Broker/Executor/Store/SQLite (Gate 2e) |
| `cmd/dive` | Native GPU Read-Only Tutor UI, Onboarding, Settings, LiveBar Mode Switch, Native Replay | ADR-0002/0004 allowlist, AST Gates 2b–2d + `uiclient-readonly`, zero write/store/direct-IPC |
| `cmd/dive-broker` | Sole login-session `SafetyBroker`, OS-peer + HMAC-SHA256 AF_UNIX IPC server, OS executor, single-writer SQLite WAL | Zero-MyGo (Gate 1), fail-closed takeover monitor & target verification, inherited stdin pipe bootstrap |
| `cmd/dive-approval` | Minimal persistent isolated interactive approval window (fresh armed pointer gesture only; keyboard activation blocked) | Zero DSL/UI/`uiclient`/launcher/Broker/Executor/Store (Gate 3) |
| `cmd/dive-supervisor` | Broker watchdog & crash-recovery `InputLedger` key/button releaser (outside Windows Job Object) | Zero-MyGo (Gate 1) |
| `cmd/dive-runtime` | Dual-engine proposer (Realtime Tutor + Classic OpenAI/Anthropic-compat planner with L0–L3 Decision & verifier) | Zero-MyGo (Gate 1), zero Broker/Executor/Store (Gate 2e) |
| `cmd/dive-mcp` | Official Go MCP SDK (`stdio`) server exposing safe desktop tools to external coding agents | Zero-MyGo (Gate 1), zero Broker/Executor/Store (Gate 2e), stdout JSON-RPC only |

<details>
<summary><strong>Deep Dive: M1 / M1.5 / M2 / M3 Security & Persistence Boundaries</strong></summary>

- **Unified Launcher ([ADR-0004](docs/adr/0004-unified-launcher-roleui-ipc.md))**: Launches only read-only `cmd/dive` on startup (zero Accessibility or Input Monitoring prompts). Controlled execution (`dive-broker` via inherited stdin pipe bootstrap, `cmd/dive-approval`, and `dive-supervisor`) starts strictly after explicit in-UI double confirmation. Dynamic `--mcp-stdio` provisioning requires zero static ticket files.
- **M1 Read-Only Tutor ([ADR-0002](docs/adr/0002-m1-readonly-boundaries.md))**: Never imports `internal/ipc` directly; all read-only `RoleUI` calls route exclusively through AST-verified `internal/uiclient`. Requests only Screen Recording + optional Microphone.
- **M1.5 Controlled Execution ([ADR-0003](docs/adr/0003-m15-controlled-execution.md))**: Broker-exclusive `ApprovalChallenge` nonces delivered only to `cmd/dive-approval`; zero-CGO CoreGraphics (macOS) and `SendInput` (Windows) executors; L0–L3 tiered Decision Engine (`gemini-decision-2`, Cloudflare `clef-flash`, OpenCode Go `deepseek-v4.1-flash`).
- **M2/M3 Durable Harness (`internal/store`, `internal/engine/classic`, `internal/mcpserver`)**: Authoritative single-writer pure-Go SQLite WAL (`modernc.org/sqlite`, `synchronous=FULL`, `foreign_keys=ON`, `>= 3.51.3` guard) fenced strictly behind `dive-broker`; sandboxed Markdown VFS (`notes.md`, `memory.md`, `preferences.md`, `shared/memory.md`, `task<N>/notes.md`) with per-principal ACLs.

</details>

---

## QA, Fuzzing & Real-OS E2E

Dive Makeup combines Go native fuzzing, micro-benchmarks, deterministic visual regression manifests, and real-OS desktop automation:

```bash
# Run Go native fuzzing across 6 core packages (dsl, ipc, domain, privacy, realtime/{qwen,gemini}, store)
make fuzz FUZZ_TIME=10s

# Run micro-benchmarks (DSL parser, HMAC IPC framing, coordinate transforms, 1080p self-pollution scans)
make bench

# Run offline visual test suite with fail-closed anti-omission manifest check (78/78 expected cases)
make visual-offline
```

For real-OS desktop verification (`pywinauto` UIA + click-through + broker force-kill recovery on Windows 11, `CGWindow`/`AXUIElement` + privacy adversarial checks on macOS, and independent `@midscene/computer` black-box AI UX exploration), see **[`qa/README.md`](qa/README.md)**.

---

## Design Records & Compliance

Dive Makeup is a **100% Clean-Room** Apache-2.0 implementation with zero AGPL, GPL, unlicensed, or proprietary code or assets.

- [Glacier Ceramic & Liquid Glass Design Specification](docs/DESIGN.md)
- [Product Roadmap (`v0.2.5` – `v0.4.0`)](docs/ROADMAP.md)
- [ADR-0001: Architecture Baseline](docs/adr/0001-architecture-baseline.md)
- [ADR-0002: M1 Read-Only Boundaries](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003: M1.5 Controlled Execution & SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004: Unified Multi-Process Launcher & Read-Only RoleUI IPC](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [Clean-Room Provenance & Compliance](docs/CLEANROOM.md)
- [Microsoft Store 7.20 Disclosure Draft](docs/compliance/ms-store-7.20-draft.md)
- [Apache-2.0 License](LICENSE)

> **Trademark & Independence Notice**: *Skydive* and *ChatGPT* are products/trademarks of OpenAI. **Dive Makeup** is an independent, clean-room Apache-2.0 open-source Skydive alternative and is not affiliated with, sponsored by, or endorsed by OpenAI.
