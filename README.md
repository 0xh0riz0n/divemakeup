<div align="center">

<p>
  <strong>English</strong> · <a href="./README.zh-CN.md">简体中文</a>
</p>

<p>
  <img src="./docs/assets/readme/en/hero.svg" width="100%" alt="Dive Makeup — Open-source cross-platform Skydive alternative, real-time visual desktop tutor and controllable AI Computer Use companion in 100% Go and MyGo Native GPU" />
</p>

<p>
  <strong>Open-source, cross-platform Skydive alternative</strong> — a 100% Go + MyGo Native GPU real-time visual desktop tutor &amp; controllable AI Computer Use companion for macOS 14+, Windows 10/11, and Linux (Wayland &amp; X11).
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
  <a href="#product-screenshots">Screenshots</a> ·
  <a href="#whats-new-in-v040">What's New in v0.4.0</a> ·
  <a href="#downloads--platform-support">Downloads</a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="#architecture--isolation">Architecture</a> ·
  <a href="#qa-fuzzing--real-os-e2e">QA &amp; Verification</a> ·
  <a href="#design-records--compliance">Compliance</a>
</p>

</div>

---

## Looking for an Open-Source Skydive Alternative?

If you like the live screen-annotation and voice-guided desktop workflow pioneered by **OpenAI Skydive**, but need **Windows 10/11 &amp; Linux support**, **macOS 14+ compatibility**, **open-source auditability**, or **bring-your-own models (BYOK) &amp; local `$0` tutoring**, **Dive Makeup** is built cleanly from scratch for that exact role:

| Dimension | OpenAI Skydive (Proprietary) | Dive Makeup v0.4.0 (Open-Source Alternative) |
| :--- | :--- | :--- |
| **OS Support** | macOS 26+ only at launch | **macOS 14+ (`arm64`/`amd64`)**, **Windows 10/11 (`amd64`/`arm64`)**, **Linux Wayland &amp; X11 (`amd64`/`arm64`)** |
| **License &amp; Runtime** | Closed-source companion inside ChatGPT | **100% Clean-Room Apache-2.0** pure Go + MyGo Native GPU (~30 MB RSS, zero Electron / WebView) |
| **Models &amp; Pricing** | Locked to ChatGPT Pro / Business Premium | **4-Tier BYOK Model Studio + 4 One-Click Profiles** — Realtime (Qwen Omni, Gemini Live, OpenAI Realtime, Custom), L1 Decision (L0 Local / Gemini Decision 2 / Cloudflare Clef / OpenAI Decisions `gpt-6-luna` / TypeSafe Jev / Flash), L2 Grounding (AX/UIA + SoM + VLM), L3 Planner + Independent STT/TTS &amp; CLI Subscription Bridges |
| **Default Permissions** | High-privilege desktop automation | **M1 Read-Only by Default** (zero OS write packages linked; explicit opt-in for M1.5 writes; S01–S28 security matrix) |
| **Agent Interop** | Closed runtime | **MCP 2.0 (`stdio` + loopback HTTP/SSE)** with Observe-First guard, `<15ms` preemptive stop, LIFO `ActionJournal` undo &amp; SQLite WAL VFS |

---

## Product Screenshots

Every screenshot below is captured directly from Dive Makeup `v0.4.0` running natively on real macOS 14, real Windows 11, and MyGo's native GPU renderer.

<table>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/macos-real-desktop.png" width="100%" alt="Dive Makeup floating LiveBar on real macOS 14 Sonoma desktop" />
      <br /><sub><strong>Real macOS 14 Sonoma</strong> — Native menu bar icon + floating click-safe LiveBar</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/windows-real-desktop.png" width="100%" alt="Dive Makeup LiveBar and Onboarding on real Windows 11 24H2 desktop" />
      <br /><sub><strong>Real Windows 11 24H2 (D3D11)</strong> — Floating LiveBar + minimal-permission Onboarding</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-models.png" width="100%" alt="Dive Makeup Control Center 4-Tier Models and Keys" />
      <br /><sub><strong>4-Tier Model Studio (Realtime)</strong> — Qwen3.8 Omni, Gemini 4 Live, OpenAI Realtime &amp; Custom BYOK</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-decision.png" width="100%" alt="Dive Makeup Control Center L1 Decision Engine" />
      <br /><sub><strong>L0/L1 Decision Routing</strong> — Local Rules, Gemini Decision 2, Cloudflare Clef &amp; Fast Structured LLM</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-grounding.png" width="100%" alt="Dive Makeup Control Center Profiles and L2 Grounding" />
      <br /><sub><strong>One-Click Profiles &amp; L2 Grounding</strong> — Offline / Local / Hybrid / Flagship + AX → VLM hybrid grounding</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/control-center-permissions.png" width="100%" alt="Dive Makeup Control Center Screen and Permissions with multi-display cards" />
      <br /><sub><strong>Screen &amp; Permissions</strong> — Explicit per-display authorization with visual display cards</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/tutor-overlay-sandbox.png" width="100%" alt="Dive Makeup transparent Tutor Whiteboard Overlay on offline practice sandbox" />
      <br /><sub><strong>Whiteboard DSL v2 Overlay</strong> — Click-through vector callouts over built-in zero-key practice sandboxes</sub>
    </td>
    <td width="50%" align="center">
      <img src="./docs/screenshots/en/replay-timeline.png" width="100%" alt="Dive Makeup Native GPU Replay Timeline" />
      <br /><sub><strong>Native GPU Replay Timeline</strong> — Sanitized step-by-step audit playback with overlay projection</sub>
    </td>
  </tr>
</table>

---

## What's New in v0.4.0

`v0.4.0` completes the 5-phase engineering architecture across model flexibility, visual precision, defense-in-depth safety, `$0` local tutoring, and formal Linux support:

| Pillar | Capabilities Delivered in v0.4.0 |
| :--- | :--- |
| **4-Tier Model Studio &amp; Profiles** | 4 one-click profiles (`Offline Practice`, `Local Private`, `Balanced Hybrid`, `Flagship Cloud`), full L0/L1/L2/L3 + independent STT/TTS routing, opt-in CLI Subscription Bridges ([ADR-0006](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)), **auto key-clear on `BaseURL` change**, and prefix-mismatch guards. |
| **Precision Perception &amp; Grounding** | Hybrid **AX/UIA → SoM → Numbered Nav → VLM** grounding ([ADR-0005](docs/adr/0005-m15-optional-accessibility-boundaries.md)), 36-slot anti-overlap Set-of-Mark overlays, **Windows HDR SDR-White-Level LUT** calibration, adaptive capture cache, and 6-clock end-to-end latency telemetry. |
| **Defense-in-Depth Safety (S01–S28)** | 3-tier fail-closed approval policy with **8-language irreversible hard floors**, `needsHand` voice-approval ban, `patchMatches` &amp; PlanningWatch visual drift detection, **Read-to-Bottom + 350ms armed** `cmd/dive-approval`, **Private Mode (`FrameGuard`)**, `PasswordGuard` (`strict`/`blur`/`redact`), anti-poisoning VFS provenance, and LIFO **`ActionJournal` undo**. |
| **Whiteboard DSL v2 &amp; `$0` GuideMode** | 60fps progressive vector ink strokes, `bbox` feedback + incremental `erase(ids)`, fail-closed password-rect exclusion, **`$0` local GuideMode &amp; LocalWatcher**, live barge-in steering queue, safe workflow templates, and LiveBar geometry dodge. |
| **MCP 2.0 &amp; Formal Linux M4** | Observe-First Guard (30s single-use frame tokens), `<15ms` preemptive stop, loopback HTTP/SSE MCP bridge with constant-time Bearer + Host DNS-rebinding defense, **formal Linux Wayland/wlroots (8 transforms) + X11 support**, `--doctor --json`, `--bench --json`, opt-in `--check-update`, and **6-target `CGO_ENABLED=0` CI gates**. |

---

## How It Works

<p align="center">
  <img src="./docs/assets/readme/en/workflow.svg" width="100%" alt="Four-step safe visual tutoring and takeover workflow: Observe Privately, Guide Visually, Approve Writes, Takeover Anytime" />
</p>

- **Zero Self-Pollution**: Excludes its own floating LiveBar and annotation windows via native OS capture filters (`SCContentFilter` on macOS, `WDA_EXCLUDEFROMCAPTURE` on Windows, Portal/X11 exclusion on Linux) with region-mask fallback and automated self-pollution detection.
- **Privacy Hard Floors**: Automatically pauses or masks capture when password managers, OS authentication prompts, SecureInput fields, lock screens, or protected terminals take focus—plus explicit **Private Mode** locking capture to a single authorized app PID.
- **Built-In Offline Sandboxes &amp; Replay**: Practice visual annotations with zero API key or network access across 3 built-in mock workspaces, and inspect steps on a 100% native GPU Replay timeline.

---

## Downloads &amp; Platform Support

Download prebuilt installers from **[GitHub Releases](https://github.com/web-casa/divemakeup/releases)**.

| Platform | Architectures | Release Packages | Status |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`, `.app.tar.gz` | **Full Native** — ScreenCaptureKit, CoreGraphics, AudioCapture, CGEventTap, optional AX grounding; Developer ID signing &amp; Apple notarization enabled on releases |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`, `-portable.zip` | **Full Native** — DXGI Desktop Duplication, HDR LUT tone-mapping, `WDA` exclusion, `SendInput`, Win32 UIA grounding &amp; low-level input hooks |
| **Linux (Wayland &amp; X11)** | `amd64`, `arm64` | `.deb`, `.rpm`, `.tar.gz` | **Formal M4 Support** — MyGo GTK4/Vulkan UI, XDG Desktop Portal / PipeWire + X11 capture, 8-transform wlroots geometry, `SO_PEERCRED` IPC, and MCP 2.0 |

---

## Quick Start

### 1. Build &amp; Launch Locally

Requires **Go 1.27.5** (`GOTOOLCHAIN=local`). Always launch through `dive-launcher`, which orchestrates sibling binaries and defaults to read-only Tutor mode:

```bash
# Build all 7 sibling binaries
go build -o bin/ ./cmd/...

# Launch Dive Makeup (defaults to read-only M1 Tutor UI; follows OS language across 8 locales)
./bin/dive-launcher --lang en
```

### 2. Diagnostics, Benchmarks, Zero-Network Eval &amp; MCP Setup

```bash
# Strictly read-only health check (zero network, zero secrets printed; supports --json)
./bin/dive-launcher --doctor --json

# Run built-in local micro-benchmarks (DSL parse p95, canvas error, stall rate)
./bin/dive-launcher --bench --json

# Run deterministic offline evaluation suite (3 sandboxes + DSL parser + L0 Decision rules)
./bin/dive-launcher --eval

# Print ready-to-paste Claude Desktop / Cursor / Codex MCP stdio config JSON
./bin/dive-launcher --print-mcp-config
```

<details>
<summary><strong>Developer Gates, License Audit &amp; Reproducible Local Packaging Commands</strong></summary>

```bash
# Full CI verification suite (Zero-MyGo gate, ADR-0002/0004/0005/0006 allowlists, AST Gates 2b–2e,
# 7 binaries x 6 targets CGO_ENABLED=0 cross-compile, unit tests, CGO_ENABLED=1 -race, go vet)
./scripts/check_gates.sh

# Audit all third-party Go module licenses (enforces permissive MIT/BSD/ISC/Apache-2.0 only)
./scripts/check_third_party_licenses.sh

# Build reproducible installers locally
VERSION=0.4.0 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.4.0 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.4.0 ARCH=amd64 ./scripts/package_linux.sh
```

</details>

---

## Architecture &amp; Isolation

Dive Makeup strictly separates its MyGo GPU interface from a **Zero-MyGo pure-Go core** (`CGO_ENABLED=0` across all 6 targets: `darwin/arm64`, `darwin/amd64`, `windows/amd64`, `windows/arm64`, `linux/amd64`, `linux/arm64`). Even if the UI were ever swapped or compromised, write privileges remain fenced behind OS-verified, HMAC-authenticated IPC and an isolated approval process.

<p align="center">
  <img src="./docs/assets/readme/en/architecture.svg" width="100%" alt="Dive Makeup multi-process defense-in-depth isolation architecture across dive-launcher, read-only dive UI, M1.5 SafetyBroker plane, and M2/M3 harness" />
</p>

| Binary | Responsibility | Hard Isolation Gate |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | Unified `.app` / MSIX / Linux entry point, mode orchestrator, `--mcp-stdio`, `--print-mcp-config`, `--doctor`, `--bench`, `--eval` | Zero-MyGo (Gate 1), zero Broker/Executor/Store/SQLite (Gate 2e) |
| `cmd/dive` | Native GPU Read-Only Tutor UI, Onboarding, 4-Tier Control Center, LiveBar Mode Switch, Whiteboard Overlay, Native Replay | ADR-0002/0004 allowlist, AST Gates 2b–2d + `uiclient-readonly`, zero write/store/direct-IPC |
| `cmd/dive-broker` | Sole login-session `SafetyBroker`, OS-peer + HMAC-SHA256 AF_UNIX IPC server, OS executor, `ActionJournal` undo, single-writer SQLite WAL | Zero-MyGo (Gate 1), fail-closed takeover monitor &amp; target verification, inherited stdin pipe bootstrap |
| `cmd/dive-approval` | Minimal persistent isolated interactive approval window (read-to-bottom + 350ms armed fresh pointer gesture only; keyboard activation blocked) | Zero DSL/UI/`uiclient`/launcher/Broker/Executor/Store (Gate 3) |
| `cmd/dive-supervisor` | Broker watchdog &amp; crash-recovery `InputLedger` key/button releaser (outside Windows Job Object) | Zero-MyGo (Gate 1) |
| `cmd/dive-runtime` | Dual-engine proposer (Realtime Tutor + Classic OpenAI/Anthropic-compat planner with L0–L3 Decision, AX/SoM grounding &amp; verifier) | Zero-MyGo (Gate 1), zero Broker/Executor/Store (Gate 2e) |
| `cmd/dive-mcp` | Official Go MCP SDK (`stdio` + loopback HTTP/SSE) server with Observe-First guard and `<15ms` preemptive stop | Zero-MyGo (Gate 1), zero Broker/Executor/Store (Gate 2e), stdout JSON-RPC only |

---

## QA, Fuzzing &amp; Real-OS E2E

Dive Makeup combines Go native fuzzing, golden protocol contract fixtures (`tests/fixtures/protocol_fixtures.jsonl`), S01–S28 adversarial security tests, deterministic visual regression manifests, and real-OS desktop verification:

```bash
# Run Go native fuzzing across 6 core packages (dsl, ipc, domain, privacy, realtime/{qwen,gemini}, store)
make fuzz FUZZ_TIME=10s

# Run micro-benchmarks (DSL parser, HMAC IPC framing, coordinate transforms, 1080p self-pollution scans)
make bench

# Run offline visual test suite with fail-closed anti-omission manifest check (78/78 expected cases)
make visual-offline
```

For real-OS desktop verification (`pywinauto` UIA + click-through + broker force-kill recovery on Windows 11, `CGWindow`/`AXUIElement` + privacy adversarial checks on macOS, Ubuntu X11/Wayland tests, and independent `@midscene/computer` black-box AI UX exploration), see **[`qa/README.md`](qa/README.md)**.

---

## Design Records &amp; Compliance

Dive Makeup is a **100% Clean-Room** Apache-2.0 implementation with zero AGPL, GPL, unlicensed, or proprietary code or assets.

- [Glacier Ceramic &amp; Liquid Glass Design Specification](docs/DESIGN.md)
- [Product Roadmap (`v0.2.5` – `v0.4.0`)](docs/ROADMAP.md)
- [ADR-0001: Architecture Baseline](docs/adr/0001-architecture-baseline.md)
- [ADR-0002: M1 Read-Only Boundaries](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003: M1.5 Controlled Execution &amp; SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004: Unified Multi-Process Launcher &amp; Read-Only RoleUI IPC](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [ADR-0005: M1.5 Optional Accessibility Grounding Boundaries](docs/adr/0005-m15-optional-accessibility-boundaries.md)
- [ADR-0006: Opt-In CLI Subscription Bridge Trust Boundary](docs/adr/0006-cli-subscription-bridge-trust-boundary.md)
- [Clean-Room Provenance &amp; Compliance](docs/CLEANROOM.md)
- [Microsoft Store 7.20 Disclosure Draft](docs/compliance/ms-store-7.20-draft.md)
- [Apache-2.0 License](LICENSE)

> **Trademark &amp; Independence Notice**: *Skydive* and *ChatGPT* are products/trademarks of OpenAI. **Dive Makeup** is an independent, clean-room Apache-2.0 open-source Skydive alternative and is not affiliated with, sponsored by, or endorsed by OpenAI.
