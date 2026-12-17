# Windows 11 Deterministic Real-Package E2E (`TC-P01`)

Runs against an unpacked Windows portable release bundle (`DiveMakeup-*-windows-amd64`) inside a real interactive Windows 11 desktop session.

## What It Verifies

1. **Idle Window & `WDA_EXCLUDEFROMCAPTURE` Audit**: Confirms no full-screen overlay blocks the desktop on startup, `LiveBar` is compact at top-center, and every Dive Makeup HWND enforces `GetWindowDisplayAffinity == 0x11`.
2. **Real Desktop Privacy Capture**: Captures the Windows desktop while the release `dive.exe` is active, confirming Dive Makeup windows stay excluded from OS screen capture.
3. **`pywinauto` UIA Traversal**: Connects via `pywinauto.Application(backend="uia")` to inspect live native accessibility windows and controls.
4. **Real Win32 Mouse Click-Through**: Opens a live backdrop target window behind Dive Makeup and sends real Win32 `SendInput` mouse clicks outside `LiveBar`, confirming background apps receive clicks unimpeded.
5. **Broker Force-Kill Fault Injection**: Spawns a live `dive-broker.exe -serve`, force-kills it, verifies cross-session snapshot isolation, and executes `dive-supervisor.exe -recover-ledger` to release held inputs (`VK_SHIFT`, `VK_LBUTTON`) and delete the stale snapshot with zero stuck keys.
6. **Stability & Resource Leak Probe**: Samples working-set RSS, Win32 handles, and GDI/User objects over `--soak-seconds` (default `30s`; pass `--soak-seconds 7200` for a 2-hour soak).
7. **Optional Ephemeral QA Visible Capture**: When `--qa-dive-exe` (built locally with `-tags qa_visible_for_blackbox`, never packaged) is supplied, captures human-eye desktop proof of dark `LiveBar` + `Onboarding` with zero white-screen occlusion.

## Usage

```powershell
python -m pip install pywinauto pillow
python qa/win_e2e/run_win11_e2e.py `
  --package-dir C:\dv-e2e\DiveMakeup-0.2.1-windows-amd64 `
  --out-dir C:\dv-e2e\out `
  --soak-seconds 30
```
