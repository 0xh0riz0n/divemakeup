# ADR-0003: M1.5 Controlled Write Execution, Authenticated Local IPC & L0–L3 Decision Engine

- **Status**: Accepted (Extended by `ADR-0004` for `cmd/dive-launcher`, inherited-pipe bootstrap, and narrow read-only `internal/uiclient`)
- **Date**: 2026-12-17
- **Extends**: `ADR-0002` (M1 Read-Only Boundaries), `AGENTS.md` §2–§3

## Context

With M1 (Read-Only Real-Time Tutor MVP) completed and verified on live cloud APIs (`Qwen3.8-Omni-Flash-Realtime`, `Gemini 4 Live`) and real dual-OS hardware (`macOS 14.8.9`, `Windows 11 Build 26100`), **M1.5** introduces controlled desktop write execution and a tiered L0–L3 Decision Engine while **strictly preserving** the M1 read-only guarantee of `./cmd/dive`.

## Architectural Decisions

### 1. Strict Process Isolation & Zero Weakening of `cmd/dive` (ADR-0002 Preserved)
- `./cmd/dive` remains **100% read-only** under all Gate 1/2/2b/2c/2d checks and NEVER links `internal/broker`, `internal/executor`, `internal/platform/takeover`, or `internal/ipc`.
- Controlled write execution is hosted exclusively in the independent, zero-MyGo **`cmd/dive-broker`** daemon, guarded by:
  - **`cmd/dive-approval`**: isolated MyGo approval dialog process that NEVER imports `internal/dsl`, `internal/ui`, `internal/broker`, `internal/ports`, `internal/privacy`, `internal/platform`, or `internal/executor`; communicates with `dive-broker` strictly over authenticated local IPC (`internal/ipc`) to receive exclusive `ApprovalChallenge` prompts and return signed `MsgApprovalDecision` verdicts after a fresh armed primary-pointer press-and-release gesture.
  - **`cmd/dive-supervisor`**: independent zero-MyGo watchdog that monitors `dive-broker` liveness and, on crash/unexpected exit, reads the atomic `0600` `InputLedger` snapshot and releases **ONLY** app-owned held keys/mouse buttons via the OS executor's release-only path.
  - **`cmd/dive-runtime`** / **`cmd/dive-mcp`**: untrusted proposer processes holding ZERO OS write handles; every action proposal traverses authenticated local IPC into `SafetyBroker`.

### 2. Strongly Authenticated Local IPC (`internal/ipc`)
- **Transport**: Local Unix domain socket (`AF_UNIX` stream, supported natively on macOS, Linux, and Windows 10 1803+/11 via Go stdlib `net.Listen("unix", ...)`), created inside a dedicated owner-only `0700` directory with `0600` socket permissions (and private ACL / owner verification on Windows).
- **Framing**: Length-prefixed JSON envelopes (`uint32` big-endian length header, hard cap `1 MiB`, strict read/write deadlines, zero unbounded allocations).
- **Defense-in-Depth Identity**:
  1. **OS Peer Credential Verification** at accept time (`LOCAL_PEERPID`/`LOCAL_PEERCRED` on macOS, `SO_PEERCRED` on Linux, `SIO_AF_UNIX_GETPEERPID` on Windows) yielding authoritative `PeerIdentity{PID, BinaryPath}` — NEVER trusting client-declared PIDs or roles.
  2. **Per-Instance 256-bit HMAC-SHA256 Session Key** provisioned out-of-band by `SafetyBroker` (via `0600` ephemeral ticket file or inherited pipe FD, NEVER command-line argv!) + strict per-principal monotonic replay cache (`VerifyWithPeer`).
  3. **Role Enforcement**: `MsgActionProposal`, `MsgLeaseAcquire`, and `MsgLeaseRelease` are allowed ONLY for `RoleRuntime`/`RoleMCP` (NEVER `RoleUI`); `MsgApprovalDecision` is allowed ONLY for `RoleApproval`; `MsgApprovalChallenge` is broker-signed with the `RoleApproval` session key and pushed ONLY to the sole authenticated `RoleApproval` connection (never readable by proposers); `MsgSupervisorPing` is bound to `RoleSupervisor`; `MsgEmergencyStop` is allowed for any verified role (`RoleSupervisor`/`RoleUI`/`RoleApproval`/`RoleRuntime`/`RoleMCP`).
  4. **Disconnect Semantics**: Dropping an authenticated proposer connection immediately revokes its write lease (`RevokeWriteLease`) and principal registration (`RevokePrincipal`). Dropping the `RoleApproval` connection immediately fails-closed all pending approval challenges and clears the approval sink until a fresh `RoleApproval` instance reconnects.

### 3. Pure-Go (`CGO_ENABLED=0`) Cross-Platform OS Input Executors (`internal/executor`)
- **Zero-MyGo & Broker-Exclusive**: `internal/executor` is added to `ZERO_MYGO_PKGS` (Gate 1) and explicitly forbidden from `cmd/dive` (Gate 2) and `cmd/dive-approval` (Gate 3).
- **Random Per-Process Source Tag**: `cmd/dive-broker` mints a CSPRNG non-zero `uint64` tag shared only between `takeover.Watcher.ExpectedSourceTag` and `executor`. `takeover.Watcher.SetAutomationActive(true)` is bracketed tightly around each OS dispatch; Escape keys ALWAYS trigger human takeover regardless of tag.
- **macOS (`darwin_executor.go`, `CGO_ENABLED=0` via `purego`)**:
  - Strictly non-variadic CoreGraphics bindings (ABI-safe across `darwin/arm64` and `darwin/amd64`): `CGEventCreateMouseEvent`, `CGEventCreateKeyboardEvent`, `CGEventKeyboardSetUnicodeString`, `CGEventCreate` + `CGEventSetType(kCGEventScrollWheel)` + `CGEventSetIntegerValueField` (avoiding C variadic `CGEventCreateScrollWheelEvent`), `CGEventPost(kCGHIDEventTap)`, `CGEventSetIntegerValueField(kCGEventSourceUserData, tag)`, and `CFRelease`.
  - Logarithmic pointer movement pacing (`deliberate` / `balanced` / `fast`), checking `ctx.Done()` between every interpolation step so human takeover aborts mid-move within `< 5ms`.
  - **`PeriodSubstitutionGuard`**: breaks double-space auto-period substitution reliably across target apps via explicit pause/non-coalesced space boundary handling without mutating global persistent user defaults that could leak across crashes.
  - Strict `InputLedger` ownership transitions (`BeginHold -> OS dispatch -> ConfirmHold / MarkUnknown / CancelPending`) where `InputPending` is included in crash-recovery release sets and re-hold rollback restores prior `InputOwned` state rather than deleting it.
- **Windows (`windows_executor.go`, `CGO_ENABLED=0` via `golang.org/x/sys/windows` `SendInput`)**:
  - Initializes Per-Monitor DPI Awareness V2 (`SetProcessDpiAwarenessContext`) so `GetSystemMetrics` aligns with physical pixels.
  - Compile-time verified 40-byte 64-bit `INPUT` struct layout (`structs.HostLayout`, tested across `windows/amd64` & `windows/arm64`).
  - Virtual-desktop absolute mouse coordinates (`MOUSEEVENTF_MOVE | MOUSEEVENTF_ABSOLUTE | MOUSEEVENTF_VIRTUALDESK`) normalized against `SM_XVIRTUALSCREEN..SM_CYVIRTUALSCREEN` (handling multi-monitor negative coordinates).
  - Unicode typing via `KEYEVENTF_UNICODE` UTF-16 surrogate pairs, hardware virtual-key codes for `press`/`hotkey`/`release`, and `dwExtraInfo = uintptr(sourceTag)`.
  - UIPI fail-closed enforcement: `SendInput` returning `0` on elevated targets maps cleanly to `OutcomeFailed` / `OutcomeRejected` without silent retry.
- **Linux / Other (`stub_executor.go`)**: clean deterministic stub returning `ErrExecutorUnsupported` (real XTest/Wayland Portal deferred to M3).

### 4. L0–L3 Tiered Decision Engine (`internal/decision`, Pure-Go Gate 2c Compliant)
- **Strict Advisory-Only Invariant**: `decision.Engine` NEVER holds write handles and NEVER downgrades deterministic L3 risk floors or bypasses `SafetyBroker` approval. Every risk-path error, timeout, refusal, low confidence, or malformed payload fails closed to `RiskL3HighRisk` via `EvaluateRiskFailClosed`.
- **Tiers & Official Verified Cloud Backends**:
  - **L0 (`LocalDecider`)**: deterministic microseconds heuristic rules (sensitive window, secure input, modal occlusion, UIPI integrity, self-pollution).
  - **L1 Dedicated Decision APIs (0 output tokens, single forward pass)**:
    - **Google `gemini-decision-2`** (`internal/decision/gemini_decision.go`): `POST https://generativelanguage.googleapis.com/v1beta/decisions`, header `x-goog-api-key`, supports `noul` / `choice` (`criteria` map) / `score` (`criteria` rubric), optional base64 JPEG visual state.
    - **Cloudflare Workers AI Clef** (`internal/decision/clef_decision.go`): `POST https://api.cloudflare.com/client/v4/accounts/{accountID}/ai/run/@cf/cloudflare/{clef-2|clef-flash}`, header `Authorization: Bearer`, `state` + `images` + `questions` (`noul`/`choice`/`score`).
  - **L2/L3 Structured Reasoning Fallback (`internal/decision/structured_decision.go`)**:
    - OpenAI-compatible structured JSON decider supporting OpenCode Go (`https://opencode.ai/zen/go/v1/chat/completions`, `deepseek-v4.1-flash`, `x-opencode-session` header) and generic OpenAI-compatible endpoints, with strict JSON schema validation, finite bounds checks, and fail-closed `Refusal` on parse/range violations.
- **Tiered `Router` + Bounded TTL Cache (`internal/decision/router.go`, `cache.go`)**:
  - Three explicit user strategies: `StrategySingle`, `StrategyHybrid` (L0 fast-path -> L1 dedicated Decision API -> L2/L3 fallback on unsupported/timeout), `StrategyLocalFirst` (L0 first, cloud only on local refusal/uncertainty).
  - Bounded LRU + monotonic TTL cache keyed by `(session_id, epoch, backend_name, observation_id, active_window_hash, target_region_digest, canonical_questions_hash)` — NEVER caches across different observations, epochs, or backends, and NEVER caches risk failures/refusals.
  - Strict zero-secret redaction: API keys stored in mutable `[]byte` / `SecretReader` interfaces, never logged or leaked into error strings.
