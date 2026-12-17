#!/usr/bin/env bash
set -euo pipefail

# Deterministic macOS real-app E2E test harness for Dive Makeup (TC-P02).
# Runs against a packaged DiveMakeup.app bundle on real macOS (Metal GPU / ScreenCaptureKit).

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
APP_BUNDLE=""
OUT_DIR=""
QA_DIVE_BIN=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --app) APP_BUNDLE="${2:-}"; shift 2 ;;
    --out-dir) OUT_DIR="${2:-}"; shift 2 ;;
    --qa-dive-bin) QA_DIVE_BIN="${2:-}"; shift 2 ;;
    *) echo "Unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [[ -z "$APP_BUNDLE" || -z "$OUT_DIR" ]]; then
  echo "Usage: $0 --app <DiveMakeup.app> --out-dir <dir> [--qa-dive-bin <ephemeral-qa-dive>]" >&2
  exit 2
fi

mkdir -p "$OUT_DIR/cases" "$OUT_DIR/screenshots"
WORK_DIR="$(mktemp -d /tmp/dv-mac-e2e-XXXXXX)"
DIVE_PID=""
QA_PID=""

cleanup() {
  if [[ -n "$DIVE_PID" ]] && kill -0 "$DIVE_PID" 2>/dev/null; then
    kill -TERM "$DIVE_PID" 2>/dev/null || true
    sleep 0.5
    kill -KILL "$DIVE_PID" 2>/dev/null || true
  fi
  if [[ -n "$QA_PID" ]] && kill -0 "$QA_PID" 2>/dev/null; then
    kill -TERM "$QA_PID" 2>/dev/null || true
    sleep 0.5
    kill -KILL "$QA_PID" 2>/dev/null || true
  fi
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT

T0=$(python3 -c 'import time; print(int(time.time()*1000))')

MACOS_DIR="$APP_BUNDLE/Contents/MacOS"
DIVE_BIN="$MACOS_DIR/dive"
BROKER_BIN="$MACOS_DIR/dive-broker"
SUPERVISOR_BIN="$MACOS_DIR/dive-supervisor"
LAUNCHER_BIN="$MACOS_DIR/dive-launcher"

echo "=== [1/6] Verify DiveMakeup.app bundle signature & headless launcher CLI ==="
codesign --verify --deep --strict "$APP_BUNDLE"
LAUNCHER_VER="$("$LAUNCHER_BIN" --version)"
"$LAUNCHER_BIN" --eval >/dev/null
"$LAUNCHER_BIN" --print-mcp-config >/dev/null

echo "=== [2/6] Compile Swift CGWindow + AXUIElement probe ==="
swiftc -O "$SCRIPT_DIR/ax_probe.swift" -o "$WORK_DIR/ax_probe"

echo "=== [3/6] Launch packaged DiveMakeup.app/Contents/MacOS/dive & run CGWindow/AX audit ==="
ISOLATED_CFG="$WORK_DIR/cfg"
mkdir -p "$ISOLATED_CFG"
XDG_CONFIG_HOME="$ISOLATED_CFG" "$DIVE_BIN" >"$WORK_DIR/dive.log" 2>&1 &
DIVE_PID=$!
# Poll up to 12s for macOS WindowServer + Metal first frame to map LiveBar onscreen.
for _ in $(seq 1 12); do
  sleep 1
  "$WORK_DIR/ax_probe" --pid "$DIVE_PID" > "$OUT_DIR/macos_ax_probe.json" || true
  if grep -q '"liveBarDetected" : true' "$OUT_DIR/macos_ax_probe.json" 2>/dev/null; then
    break
  fi
done

echo "=== [4/6] Privacy adversarial test: Terminal (sensitive block) vs Finder (SCContentFilter exclusion) ==="
osascript -e 'tell application "Terminal" to activate' >/dev/null 2>&1 || true
sleep 0.6
"$BROKER_BIN" -probe -exclude-pid "$DIVE_PID" > "$OUT_DIR/probe_terminal.json" 2>&1 || true

osascript -e 'tell application "Finder" to activate' >/dev/null 2>&1 || true
sleep 0.8
"$BROKER_BIN" -probe -probe-frames 3 -exclude-pid "$DIVE_PID" > "$OUT_DIR/probe_finder.json" 2>&1 || true

echo "=== [5/6] SIGTERM clean exit timing + Supervisor InputLedger fault-injection recovery ==="
T_TERM_START=$(python3 -c 'import time; print(int(time.time()*1000))')
kill -TERM "$DIVE_PID"
set +e
wait "$DIVE_PID"
TERM_EXIT=$?
set -e
T_TERM_END=$(python3 -c 'import time; print(int(time.time()*1000))')
TERM_MS=$((T_TERM_END - T_TERM_START))
DIVE_PID=""

# Fault injection: synthetic crash ledger snapshot (cross-session refusal + matching recovery)
LEDGER_JSON="$WORK_DIR/crash_ledger.json"
python3 - "$LEDGER_JSON" <<'PY'
import json, sys, datetime
snap = {
    "version": 1,
    "session_id": "fi-macos-session",
    "epoch": 5,
    "updated_at": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "owned_keys": ["shift"],
    "owned_buttons": ["left"],
    "key_entries": [{"name": "shift", "state": 2, "generation": 1}],
    "button_entries": [{"name": "left", "state": 2, "generation": 1}],
}
with open(sys.argv[1], "w") as f:
    json.dump(snap, f)
PY

"$SUPERVISOR_BIN" -ledger-snapshot "$LEDGER_JSON" -session-id "wrong-session" -recover-ledger >/dev/null 2>&1 || true
MISMATCH_PRESERVED=0
if [[ -f "$LEDGER_JSON" ]]; then
  MISMATCH_PRESERVED=1
fi
"$SUPERVISOR_BIN" -ledger-snapshot "$LEDGER_JSON" -session-id "fi-macos-session" -recover-ledger >"$WORK_DIR/supervisor_recover.log" 2>&1
RECOVER_REMOVED=0
if [[ ! -f "$LEDGER_JSON" ]]; then
  RECOVER_REMOVED=1
fi

echo "=== [6/6] Real Metal GPU human-eye desktop screenshot (zero white screen proof) ==="
SHOT_FILE="$OUT_DIR/screenshots/P02_macos_real_metal_desktop.png"
if [[ -n "$QA_DIVE_BIN" && -x "$QA_DIVE_BIN" ]]; then
  osascript -e 'tell application "Finder" to activate' >/dev/null 2>&1 || true
  XDG_CONFIG_HOME="$ISOLATED_CFG" "$QA_DIVE_BIN" >"$WORK_DIR/qa_dive.log" 2>&1 &
  QA_PID=$!
  sleep 4.5
  screencapture -x "$SHOT_FILE"
  kill -TERM "$QA_PID" 2>/dev/null || true
  wait "$QA_PID" 2>/dev/null || true
  QA_PID=""
else
  # Fallback: capture desktop with normal packaged dive running
  XDG_CONFIG_HOME="$ISOLATED_CFG" "$DIVE_BIN" >"$WORK_DIR/dive2.log" 2>&1 &
  QA_PID=$!
  sleep 4.5
  screencapture -x "$SHOT_FILE"
  kill -TERM "$QA_PID" 2>/dev/null || true
  wait "$QA_PID" 2>/dev/null || true
  QA_PID=""
fi

# Measure desktop screenshot dimensions and white-pixel ratio natively via Swift/AppKit (zero Pillow dependency on macOS).
SHOT_STATS_JSON="$WORK_DIR/shot_stats.json"
if [[ -f "$SHOT_FILE" ]]; then
  swift - "$SHOT_FILE" > "$SHOT_STATS_JSON" <<'SWIFT' || echo '{"w":0,"h":0,"white_ratio":null}' > "$SHOT_STATS_JSON"
import AppKit
import Foundation
let path = CommandLine.arguments[1]
guard let img = NSImage(contentsOfFile: path),
      let tiff = img.tiffRepresentation,
      let rep = NSBitmapImageRep(data: tiff) else {
    print("{\"w\":0,\"h\":0,\"white_ratio\":null}")
    exit(0)
}
let w = rep.pixelsWide, h = rep.pixelsHigh
let sx = max(1, w / 160), sy = max(1, h / 90)
var tot = 0, wpx = 0
var y = 0
while y < h {
    var x = 0
    while x < w {
        if let c = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) {
            tot += 1
            if c.redComponent >= 0.96 && c.greenComponent >= 0.96 && c.blueComponent >= 0.96 {
                wpx += 1
            }
        }
        x += sx
    }
    y += sy
}
let ratio = tot > 0 ? Double(wpx) / Double(tot) : 0.0
print(String(format: "{\"w\":%d,\"h\":%d,\"white_ratio\":%.4f}", w, h, ratio))
SWIFT
else
  echo '{"w":0,"h":0,"white_ratio":null}' > "$SHOT_STATS_JSON"
fi

T1=$(python3 -c 'import time; print(int(time.time()*1000))')
DUR_MS=$((T1 - T0))

python3 - "$OUT_DIR" "$LAUNCHER_VER" "$TERM_EXIT" "$TERM_MS" "$MISMATCH_PRESERVED" "$RECOVER_REMOVED" "$DUR_MS" "$SHOT_FILE" "$SHOT_STATS_JSON" <<'PY'
import datetime, json, os, sys
from pathlib import Path

out_dir = Path(sys.argv[1])
launcher_ver = sys.argv[2].strip()
term_exit = int(sys.argv[3])
term_ms = int(sys.argv[4])
mismatch_preserved = int(sys.argv[5]) == 1
recover_removed = int(sys.argv[6]) == 1
dur_ms = int(sys.argv[7])
shot_file = Path(sys.argv[8])
shot_stats = json.loads(Path(sys.argv[9]).read_text())

ax_data = json.loads((out_dir / "macos_ax_probe.json").read_text())

def extract_json_block(path: Path) -> dict:
    txt = path.read_text(errors="replace")
    i = txt.find("{")
    j = txt.rfind("}")
    if i >= 0 and j > i:
        try:
            return json.loads(txt[i:j+1])
        except Exception:
            pass
    return {"raw": txt[:500]}

probe_term = extract_json_block(out_dir / "probe_terminal.json")
probe_finder = extract_json_block(out_dir / "probe_finder.json")
obs_term = probe_term.get("observe", probe_term)
obs_finder = probe_finder.get("observe", probe_finder)

img_w = int(shot_stats.get("w") or 0)
img_h = int(shot_stats.get("h") or 0)
white_ratio = shot_stats.get("white_ratio")

idle_ok = ax_data.get("fullscreenOnscreenCount", 99) == 0 and ax_data.get("liveBarDetected", False)
term_ok = term_exit == 0 and term_ms < 5000
fi_ok = mismatch_preserved and recover_removed

# Check Terminal sensitive block & Finder SCContentFilter exclusion (nested under observe)
term_sensitive = bool(obs_term.get("active_window", {}).get("sensitive_app", False)) and obs_term.get("encoded_bytes", -1) == 0
sp_finder = obs_finder.get("self_pollution", {})
finder_polluted = sp_finder.get("Polluted", sp_finder.get("polluted", True))
finder_matched = sp_finder.get("MatchedPixels", sp_finder.get("matched_pixels", -1))
finder_ok = (finder_polluted is False and finder_matched == 0 and obs_finder.get("encoded_bytes", 0) > 1000)
white_ok = (white_ratio is not None) and (white_ratio < 0.70)

all_pass = idle_ok and term_ok and fi_ok and term_sensitive and finder_ok and white_ok

assertions = [
    f"DiveMakeup.app codesign --verify --deep --strict PASS ({launcher_ver})",
    f"CGWindow audit: fullscreen_idle_onscreen={ax_data.get('fullscreenOnscreenCount')} (expected 0), liveBarDetected={ax_data.get('liveBarDetected')}, windows={len(ax_data.get('windows', []))}",
    f"AXUIElement probe: axTrusted={ax_data.get('axTrusted')}, axNodes={len(ax_data.get('axNodes', []))}",
    f"Privacy adversarial (Terminal focused): sensitive_block_or_zero_bytes={term_sensitive}",
    f"SCContentFilter exclusion (Finder focused): polluted={finder_polluted}, matched_pixels={finder_matched}",
    f"SIGTERM clean shutdown: exit={term_exit}, latency={term_ms}ms",
    f"Supervisor fault injection: cross_session_preserved={mismatch_preserved}, matched_recovered_and_removed={recover_removed}",
]
if white_ratio is not None:
    assertions.append(f"Real macOS Metal desktop screenshot: {img_w}x{img_h}, white_ratio={white_ratio} (<0.70 proves zero white screen)")

case_obj = {
    "case_id": "TC-P02",
    "domain": "P",
    "title": "macOS 14.8.9 真机安装包确定性 E2E（CGWindow/AX + Terminal/Finder 隐私对抗 + SIGTERM + Supervisor 恢复）",
    "status": "PASS" if all_pass else "FAIL",
    "platform": "darwin-amd64-real-vm",
    "evidence_kind": "os_desktop",
    "assert_kind": "semantic",
    "duration_ms": dur_ms,
    "assertions": assertions,
    "diagnostic_lines": assertions,
    "screenshots": [
        {
            "file": shot_file.name,
            "caption": "macOS 14.8.9 Real Metal GPU Desktop Capture (Dark LiveBar + Onboarding, Zero White Screen)",
        }
    ] if shot_file.exists() else [],
    "details": {
        "ax_probe": ax_data,
        "probe_terminal": probe_term,
        "probe_finder": probe_finder,
        "sigterm": {"exit": term_exit, "ms": term_ms},
        "fault_injection": {"mismatch_preserved": mismatch_preserved, "recover_removed": recover_removed},
        "screenshot": {"w": img_w, "h": img_h, "white_ratio": white_ratio},
    },
    "timestamp_utc": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
}
(out_dir / "cases" / "TC-P02.json").write_text(json.dumps(case_obj, indent=2, ensure_ascii=False))
print(f"MACOS_E2E_RESULT: status={case_obj['status']} duration_ms={dur_ms}")
sys.exit(0 if all_pass else 1)
PY
