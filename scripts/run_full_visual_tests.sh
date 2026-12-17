#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

if [[ -d "${HOME}/.local/go1.27.5/bin" ]]; then
  export PATH="${HOME}/.local/go1.27.5/bin:$PATH"
fi
export GOTOOLCHAIN=local
export TMPDIR=/tmp

RUN_ID="${RUN_ID:-run-$(date -u +%Y%m%dT%H%M%SZ)}"
OUT_DIR="${OUT_DIR:-$ROOT_DIR/dist/test-report/$RUN_ID}"
mkdir -p "$OUT_DIR/cases" "$OUT_DIR/screenshots"

echo "=== [1/5] Test Dependency Isolation Gate (Codex P0-01: go list -deps -test) ==="
for tgt in "darwin/arm64" "darwin/amd64" "windows/amd64" "windows/arm64"; do
  GOOS="${tgt%/*}" GOARCH="${tgt#*/}"
  UI_TEST_DEPS="$(CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go list -test -deps ./internal/ui)"
  for forbidden in "internal/broker" "internal/store" "internal/launcher" "internal/executor" "internal/mcpserver" "modernc.org/sqlite"; do
    if grep -q "$forbidden" <<<"$UI_TEST_DEPS"; then
      echo "FAIL: internal/ui tests imported forbidden package $forbidden on $tgt" >&2
      exit 1
    fi
  done
  APP_TEST_DEPS="$(CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go list -test -deps ./cmd/dive-approval)"
  for forbidden in "internal/ui" "internal/dsl" "internal/broker" "internal/store" "internal/launcher"; do
    if grep -q "$forbidden" <<<"$APP_TEST_DEPS"; then
      echo "FAIL: cmd/dive-approval tests imported forbidden package $forbidden on $tgt" >&2
      exit 1
    fi
  done
done
echo "PASS: Test dependency isolation verified across all 4 release targets."

echo "=== [2/5] Running Local Visual Test Suites (Domains A-N, strictly offline) ==="
DIVEMAKEUP_LIVE_VISUAL=0 DIVEMAKEUP_VISUAL_OUT="$OUT_DIR" go test -v -count=1 -run "TestVisual" \
  ./internal/ui \
  ./cmd/dive-approval \
  ./internal/platform/takeover \
  ./tests/visualintegration

if [[ "${DIVEMAKEUP_LIVE_VISUAL:-0}" == "1" ]]; then
  echo "=== [3/5] Running Live Cloud Contract & Quality Visual Tests (TC-O01..O03) ==="
  DIVEMAKEUP_VISUAL_OUT="$OUT_DIR" DIVEMAKEUP_LIVE_VISUAL=1 go test -v -count=1 -run "TestVisualDomainO_LiveCloud" ./tests/visualintegration
else
  echo "=== [3/5] Skipping Live Cloud (set DIVEMAKEUP_LIVE_VISUAL=1 to enable) ==="
fi

echo "=== [4/5] Running TC-O06 (Clean Offline check_gates.sh + shellcheck + actionlint + Clean-Room scan) ==="
T0=$(date +%s%3N)
DIVEMAKEUP_LIVE_VISUAL=0 DIVEMAKEUP_VISUAL_OUT="" ./scripts/check_gates.sh
shellcheck scripts/package_macos.sh scripts/package_windows.sh scripts/check_gates.sh scripts/run_full_visual_tests.sh
actionlint .github/workflows/ci.yml .github/workflows/release.yml
# Clean-Room provenance guard on tracked public code & packaging templates
if grep -rn "Resume this task on user request" internal/ cmd/ docs/ packaging/ README.md 2>/dev/null; then
  echo "FAIL: Clean-Room prohibited verbatim phrase detected" >&2
  exit 1
fi
if grep -rn "NSAppleEventsUsageDescription" packaging/ 2>/dev/null; then
  echo "FAIL: Unused NSAppleEventsUsageDescription detected in packaging" >&2
  exit 1
fi
T1=$(date +%s%3N)
DUR_O06=$((T1 - T0))

cat > "$OUT_DIR/cases/TC-O06.json" <<JSON
{
  "case_id": "TC-O06",
  "domain": "O",
  "title": "四架构工程门禁、测试依赖隔离 (-test -deps)、Lint 与 Clean-Room 溯源防退化扫描",
  "status": "PASS",
  "platform": "linux-$(uname -m)",
  "evidence_kind": "diagnostic_card",
  "assert_kind": "semantic",
  "duration_ms": ${DUR_O06},
  "assertions": [
    "scripts/check_gates.sh PASS (4 targets x 7 CGO_ENABLED=0 binaries, AST, -race, vet)",
    "go list -test -deps verified zero isolation leaks in internal/ui and cmd/dive-approval across all 4 targets",
    "shellcheck & actionlint 0 errors / 0 warnings",
    "Clean-Room guard: zero prohibited verbatim phrases, zero unused NSAppleEventsUsageDescription"
  ],
  "diagnostic_lines": [
    "Gate 0-6 + 2b/2c/2d/2e: PASS",
    "Test isolation (4 targets): internal/ui & cmd/dive-approval clean",
    "Static lint: shellcheck (4 scripts) + actionlint (2 workflows) PASS",
    "Clean-Room provenance scan: PASS"
  ],
  "screenshots": [
    {
      "file": "O06_gates_packaging_cleanroom.png",
      "caption": "4-Arch Gates, Test Isolation, Lint & Clean-Room Provenance Dashboard"
    }
  ],
  "timestamp_utc": "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
}
JSON

echo "=== [5/5] Generating Interactive HTML/Markdown Visual Report + Security Gate (TC-O07) ==="
python3 scripts/gen_visual_report.py --run-dir "$OUT_DIR" --run-id "$RUN_ID"
mkdir -p "$(dirname "$OUT_DIR")"
ln -sfn "$OUT_DIR" "$(dirname "$OUT_DIR")/latest"
echo "DONE: $OUT_DIR/index.html"
