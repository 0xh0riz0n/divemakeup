# Midscene.js Black-Box AI Exploration & 6-Axis UX Evaluation (`TC-P03`)

Uses [`@midscene/computer`](https://midscenejs.com) with an **independent vision model** (separate from Dive Makeup's own agent runtime) to operate Dive Makeup purely by looking at real desktop screenshots as a brand-new user with zero source-code knowledge.

## Why `-tags qa_visible_for_blackbox` Is Required Here

Normal release builds of Dive Makeup enable OS-level `WDA_EXCLUDEFROMCAPTURE` (`SetContentProtection(true)`) so screen-capture pipelines cannot record Dive Makeup's own UI. Because Midscene.js relies on real desktop screenshots, black-box vision QA builds an **ephemeral** binary strictly for this test:

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build \
  -tags qa_visible_for_blackbox -ldflags="-H=windowsgui" \
  -o /tmp/dive-qa-visible.exe ./cmd/dive
```

`scripts/check_gates.sh` and every release packaging script fail closed if `qa_visible_for_blackbox` ever enters release builds.

## Supported Vision Models

Set environment variables before running (never commit API keys):

### Qwen3-VL (DashScope)
```powershell
$env:MIDSCENE_MODEL_BASE_URL = "https://dashscope.aliyuncs.com/compatible-mode/v1"
$env:MIDSCENE_MODEL_API_KEY  = "<your-key>"
$env:MIDSCENE_MODEL_NAME     = "qwen3-vl-plus"
$env:MIDSCENE_MODEL_FAMILY   = "qwen3-vl"
```

### Google Gemini
```powershell
$env:MIDSCENE_MODEL_BASE_URL = "https://generativelanguage.googleapis.com/v1beta/openai/"
$env:MIDSCENE_MODEL_API_KEY  = "<your-key>"
$env:MIDSCENE_MODEL_NAME     = "gemini-3-flash"
$env:MIDSCENE_MODEL_FAMILY   = "gemini"
```

## Run

```powershell
cd qa/midscene
npm install
node explore_divemakeup.mjs `
  --qa-dive-exe C:\dv-e2e\dive-qa-visible.exe `
  --work-dir C:\dv-e2e\DiveMakeup-0.2.1-windows-amd64 `
  --out-dir C:\dv-e2e\out
```

Outputs:
- `cases/TC-P03.json` (integrates directly into `scripts/gen_visual_report.py`)
- `screenshots/P03_midscene_step*.png`
- `midscene_ux_report.md` & `midscene_ux_report.json` (6-axis PM & naive-user score)
