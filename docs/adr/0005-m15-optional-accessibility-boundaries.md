# ADR-0005: Optional Read-Only AX/UIA Observation, Windows HDR LUT & M1.5 Permission Boundaries

- **Status**: Accepted (`v0.3.1`, Phase 2)
- **Context**: Accurate desktop grounding (`@"target"` resolution, local numbered navigation, deictic `this/here` pointer resolution) and modern display fidelity (Windows HDR `SDR_WHITE_LEVEL`, `DWMWA_CLOAKED` filtering, Win10 capture-exclusion verification) require narrowly audited read-only native FFI calls in `internal/platform/observe`.

## Decision

1. **Default M1 Minimal Permission Guarantee Preserved**:
   - Default read-only Tutor sessions STILL request **ONLY** Screen Recording + optional Microphone.
   - macOS Accessibility (`AXIsProcessTrusted`) is strictly checked read-only without prompting in M1; if ungranted, `SnapshotUIElements` returns `ErrAccessibilityNotGranted` cleanly and grounding degrades to `vlm_only` ONLY when `Grounding.Mode == ax_then_vlm`.
   - If the user explicitly selects `Grounding.Mode == ax_only` (privacy-strict mode), missing AX permission MUST **fail closed** and MUST NEVER silently fall back to uploading screenshots.

2. **Strict Read-Only FFI Allowlist Discipline (Gate 2b)**:
   - Write/action AX & UIA symbols (`AXUIElementPerformAction`, `AXUIElementSetAttributeValue`, UIA `InvokePattern` write execution) remain **permanently forbidden** in `internal/platform/observe` and enforced by `scripts/check_readonly_ast.go -self-test`.
   - Only narrowly audited read-only query symbols are added to `allowedNativeSymbols`:
     - macOS: `ApplicationServices.framework`, `AXIsProcessTrusted`, `AXUIElementCreateApplication`, `AXUIElementCopyAttributeValue`, `AXUIElementCopyElementAtPosition`, `AXUIElementSetMessagingTimeout`, `AXValueGetValue` (strictly prevents hung third-party apps from freezing the observer thread).
     - Windows: `dwmapi.dll` (`DwmGetWindowAttribute` for `DWMWA_CLOAKED`), `user32.dll` (`GetDisplayConfigBufferSizes`, `QueryDisplayConfig`, `DisplayConfigGetDeviceInfo` for read-only HDR `SDR_WHITE_LEVEL`; `GetCursorPos`, `EnumChildWindows`, `GetClassNameW`, `GetWindowLongW`, `IsWindowEnabled` for read-only non-password control discovery).
   - Sensitive/password fields (`AXSecureTextField`, Win32 `ES_PASSWORD` edit controls) are flagged sensitive during read-only tree traversal and their text values are NEVER read.

3. **Bounded Non-Blocking Cross-Process Queries**:
   - Synchronous OS AX/UIA calls run inside a bounded discard-on-timeout worker with explicit per-call timeout (`<= 400ms`, `AXUIElementSetMessagingTimeout` on macOS) so a hung target application can never freeze M1 voice or UI responsiveness.
