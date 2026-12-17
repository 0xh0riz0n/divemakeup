# macOS Deterministic Real-App E2E (`TC-P02`)

Verifies a packaged `DiveMakeup.app` bundle on real macOS (Metal GPU + ScreenCaptureKit):

1. `codesign --verify --deep --strict` + headless `dive-launcher --version/--eval/--print-mcp-config`.
2. Swift `CGWindowListCopyWindowInfo` + `AXUIElement` audit (`ax_probe.swift`): confirms zero full-screen idle occlusion, compact top-center `LiveBar`, and native NSAccessibility exposure.
3. Privacy adversarial check: focuses `Terminal` (`sensitive_app` fail-closed `encoded_bytes=0`) vs `Finder` (`SCContentFilter` exclusion `Polluted=false, MatchedPixels=0`).
4. `SIGTERM` clean shutdown latency (`< 2s`, exit code `0`).
5. `dive-supervisor` crash-recovery fault injection (cross-session mismatch refusal + matching session release & snapshot deletion).
6. Real Metal GPU desktop screenshot verifying dark `LiveBar` + `Onboarding` with zero giant white-screen bug.

Also includes `hammerspoon_e2e.lua` for interactive Apple Silicon MacBook regression runs with Hammerspoon.
