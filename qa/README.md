# Dive Makeup Phase 2 Real-OS QA Harness (`qa/`)

Independent real-OS E2E, fault-injection, stability, and black-box AI exploration harnesses that validate shipped packages on real Windows 11 and macOS desktops.

## Components

| Harness | Case ID | Target OS | Technology |
| --- | --- | --- | --- |
| [`qa/win_e2e/run_win11_e2e.py`](win_e2e/run_win11_e2e.py) | `TC-P01` | Windows 11 x64 | `pywinauto` UIA, Win32 `WDA_EXCLUDEFROMCAPTURE` audit, real click-through backdrop, broker force-kill + `dive-supervisor` recovery, RSS/Handle soak |
| [`qa/macos_e2e/run_macos_e2e.sh`](macos_e2e/run_macos_e2e.sh) | `TC-P02` | macOS 14+ | `codesign`, Swift `CGWindow` + `AXUIElement` (`ax_probe.swift`), Terminal/Finder privacy adversarial, `SIGTERM` latency, `dive-supervisor` recovery, Metal screenshot (+ `hammerspoon_e2e.lua`) |
| [`qa/midscene/explore_divemakeup.mjs`](midscene/explore_divemakeup.mjs) | `TC-P03` | Windows 11 / macOS | `@midscene/computer` independent vision-model black-box exploration + 6-axis naive-user UX score |
| [`qa/run_pve_e2e.py`](run_pve_e2e.py) | — | Proxmox VE Lab | Safe VM lifecycle helper with hardcoded protected-VMID deny-list |

## Security Boundaries

- Release packages ALWAYS enforce `SetContentProtection(true)` (`WDA_EXCLUDEFROMCAPTURE=0x11` on Windows) and capture-side exclusion.
- Black-box vision tools (Midscene.js) run ONLY against an ephemeral `-tags qa_visible_for_blackbox` binary kept in a temporary directory. `scripts/check_gates.sh` and all packaging scripts fail closed if `qa_visible_for_blackbox` ever enters a release build.
- All outputs integrate with `scripts/gen_visual_report.py --profile full+phase2` and pass the automated Artifact Security Gate (`TC-O07`, zero secret/path leakage).
