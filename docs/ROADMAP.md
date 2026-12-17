# Dive Makeup Product Roadmap

> **Positioning**: 100% Clean-Room Apache-2.0 open-source Skydive alternative built with pure Go + MyGo native GPU UI (zero Electron, zero WebView), strict read-only Tutor isolation, and isolated controlled execution.

---

## Shipped Baselines

- **`v0.2.0` – `v0.2.3`**: Unified multi-process launcher (`ADR-0004`), M1 Read-Only Tutor (`ADR-0002`), M1.5 Controlled Execution & `SafetyBroker` (`ADR-0003`), M2/M3 SQLite WAL + VFS + Official MCP stdio server, Go Fuzzing & anti-omission visual QA, Apple Developer ID signing & notarization pipeline.
- **`v0.2.4` (Current — Glacier Ceramic & Liquid Glass UI)**:
  - Complete visual & UX redesign ([DESIGN.md](DESIGN.md)): light-first Glacier Ceramic & Dark Midnight themes with live cross-window sync, single-row `520×66` Liquid Glass LiveBar with Living Glacier Orb, 6-tab `780×560` Unified Control Center, zero-scrollbar `640×520` Onboarding, Spotlight `540×108` QuickInput.
  - Dual-OS real-desktop (`macOS 14.8.9` + `Windows 11 24H2`) hardware-framebuffer (`O1`) verification & 4 real-OS fixes: dynamic non-clipping Issue/Consent banner heights, zero duplicate Onboarding/LiveBar permission banners, Spotlight QuickInput auto-dismiss on blur, and direct LiveBar `•••` Quit with 0 orphan processes.

---

## Planned High-Value Features

### `v0.2.5` — First-Day Confidence & Native Verification (`P0`)

| Priority | Feature | User Value | Architectural Guardrail |
| :---: | :--- | :--- | :--- |
| **P0** | **One-Click Model "Test Connection" (`doctor_ping`)** | Verify Qwen / Gemini API key, region (`cn` / `intl`), and Workspace ID within ~1s directly inside Control Center **Models & Keys** right after Save — never wait until starting a live session to discover a misconfigured key or region. | Read-only probe only; never logs or echoes credentials; reuses `ZeroBytes` secret-store boundary. |
| **P0** | **Interactive Voice & Hotkey Tryout in Onboarding** | Let first-time users press the global shortcut once and speak a short test phrase with live level metering right inside Onboarding — proving mic and shortcuts genuinely work on their machine with zero cloud account needed. | M1 minimal permissions only (Screen Recording + optional Mic); zero Accessibility/Input Monitoring prompts. |
| **P0** | **Native ARM64 Hardware & Long-Soak Certification** | Run native verification on physical Apple Silicon (`darwin/arm64`) and Windows ARM64 (`windows/arm64`), multi-monitor mixed-DPI / rotation topologies, and 8h/24h memory/handle soak stability checks. | Keep `CGO_ENABLED=0` across all 4 release targets and 0-flake `-race` CI. |

---

### `v0.3.0` — Open Model Ecosystem & Visual Trust (`P1`)

| Priority | Feature | User Value | Architectural Guardrail |
| :---: | :--- | :--- | :--- |
| **P1** | **Custom OpenAI-Compatible / OpenRouter / Local Ollama Providers** | Remove vendor lock-in beyond Qwen & Gemini by supporting arbitrary OpenAI-compatible endpoints, OpenRouter, and local Ollama vision/text models directly from Control Center **Models & Keys**. | Strict provider capability declarations (never fake native realtime audio on text-only models); secret isolation per provider. |
| **P1** | **Controlled Execution Visual Target Reticle Preview** | Whenever `cmd/dive-approval` requests user confirmation for a click/drag action, paint a crisp high-contrast targeting reticle at the exact `(x, y)` target on the transparent Overlay so users see *exactly where AI intends to click* before approving. | Reticle is strictly read-only on Overlay; `cmd/dive-approval` remains isolated with zero Overlay/DSL imports (`Gate 3`) and armed pointer-only confirmation. |
| **P1** | **Visual Per-App Privacy Exclusions Picker** | Let users toggle excluded apps (e.g., WeChat, Telegram, banking browsers, custom work apps) directly in Control Center **Privacy & Budget**, turning background privacy protection into an explicit, transparent control. | Password managers, lock screen, and macOS Secure Input remain non-disableable hard floors (`internal/privacy`). |

---

### `v0.4.0` — Local-First Voice, Streaming Performance & Observability (`P2`)

| Priority | Feature | User Value | Architectural Guardrail |
| :---: | :--- | :--- | :--- |
| **P2** | **Offline / Local Speech-to-Text Mode** | Pair local Whisper or OS-native speech recognition with any multimodal/classic vision model so users can speak naturally even without cloud realtime audio quotas. | Zero-MyGo core media/STT interface; strictly opt-in model downloads. |
| **P2** | **Live Latency & Estimated Cost Micro-Indicator** | Optional compact indicator in LiveBar / Control Center displaying live turn latency (`ms`) and estimated session spend against configured soft/hard budget caps. | Single-row compact LiveBar discipline preserved (`520×66` default); zero telemetry leakage. |
| **P2** | **Hands-Free Continuous Voice (`M2.5`) & Persistent Frame Streaming** | Enable hands-free continuous conversation with acoustic echo-gating plus persistent `SCStream` (macOS) / DXGI Desktop Duplication (Windows) adaptive frame queues with backpressure and FPS degradation. | Preserves sub-250ms emergency stop audio mute and deterministic latest-frame coalescing. |
