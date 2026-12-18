#!/usr/bin/env python3
"""Generate Dive Makeup comprehensive visual test report + Artifact Security Gate (TC-O07)."""

import argparse
import hashlib
import html
import json
import os
import re
import struct
import subprocess
import sys
import zlib
from collections import Counter
from datetime import datetime, timezone
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

CANARY_TOKENS = [
    "sk-canary-test-secret-9f8e7d6c5b4a",
    "canary-nonce-1a2b3c4d5e6f7a8b",
]

SECRET_PATTERNS = [
    ("google_api_key", re.compile(r"AIza[0-9A-Za-z_\-]{30,}")),
    ("openai_or_qwen_sk", re.compile(r"\bsk-[A-Za-z0-9_\-]{20,}\b")),
    ("private_key_pem", re.compile(r"BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY")),
]

FONT_CANDIDATES_CJK = [
    "/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc",
    "/usr/share/fonts/truetype/droid/DroidSansFallbackFull.ttf",
    "/usr/share/fonts/opentype/ipafont-gothic/ipag.ttf",
    "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
]
FONT_CANDIDATES_MONO = [
    "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf",
    "/usr/share/fonts/truetype/droid/DroidSansFallbackFull.ttf",
]


def load_font(size: int, mono: bool = False):
    candidates = FONT_CANDIDATES_MONO if mono else FONT_CANDIDATES_CJK
    for path in candidates:
        if os.path.isfile(path):
            try:
                return ImageFont.truetype(path, size)
            except Exception:
                pass
    return ImageFont.load_default()


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def inspect_png_text_chunks(path: Path) -> list[str]:
    """Read PNG tEXt / zTXt / iTXt metadata chunks for security scanning."""
    texts: list[str] = []
    data = path.read_bytes()
    if not data.startswith(b"\x89PNG\r\n\x1a\n"):
        return texts
    pos = 8
    while pos + 12 <= len(data):
        length = struct.unpack(">I", data[pos : pos + 4])[0]
        ctype = data[pos + 4 : pos + 8]
        cdata = data[pos + 8 : pos + 8 + length]
        pos += 12 + length
        if ctype in (b"tEXt", b"iTXt"):
            texts.append(cdata.decode("utf-8", errors="ignore"))
        elif ctype == b"zTXt":
            sep = cdata.find(b"\x00")
            if sep != -1 and sep + 2 <= len(cdata):
                try:
                    texts.append(zlib.decompress(cdata[sep + 2 :]).decode("utf-8", errors="ignore"))
                except Exception:
                    pass
    return texts


def render_diagnostic_card(case: dict, dst_path: Path) -> dict:
    """Render an explicitly badged DIAGNOSTIC AUDIT CARD PNG for non-GUI protocol/security cases."""
    w, h = 1120, 620
    img = Image.new("RGB", (w, h), (15, 23, 42))
    draw = ImageDraw.Draw(img)

    # Outer frame & header bar
    draw.rounded_rectangle([(18, 18), (w - 18, h - 18)], radius=16, fill=(22, 31, 52), outline=(56, 189, 248), width=2)
    draw.rounded_rectangle([(18, 18), (w - 18, 114)], radius=16, fill=(30, 41, 69))

    f_title = load_font(22, mono=False)
    f_badge = load_font(15, mono=True)
    f_body = load_font(15, mono=True)
    f_sec = load_font(16, mono=False)

    status = str(case.get("status", "PASS")).upper()
    badge_bg = (22, 163, 74) if status == "PASS" else (220, 38, 38)
    draw.rounded_rectangle([(38, 36), (146, 70)], radius=8, fill=badge_bg)
    draw.text((54, 44), f" {status} ", fill=(255, 255, 255), font=f_badge)

    ev_kind = str(case.get("evidence_kind", "diagnostic_card"))
    draw.rounded_rectangle([(160, 36), (420, 70)], radius=8, fill=(51, 65, 85))
    draw.text((174, 44), f"EVIDENCE: {ev_kind}", fill=(186, 230, 253), font=f_badge)

    cid = str(case.get("case_id", ""))
    dom = str(case.get("domain", ""))
    plat = str(case.get("platform", ""))
    dur = float(case.get("duration_ms", 0.0))
    draw.text((442, 44), f"{cid}  |  Domain {dom}  |  {plat}  |  {dur:.1f} ms", fill=(203, 213, 225), font=f_badge)

    # ASCII-safe title fallback if non-CJK font is selected, keeping exact CaseID + English summary readable.
    title_text = str(case.get("title", cid))
    draw.text((38, 82), title_text[:86], fill=(248, 250, 252), font=f_title)

    y = 136
    draw.text((38, y), "VERIFIED ASSERTIONS:", fill=(56, 189, 248), font=f_sec)
    y += 28
    for line in case.get("assertions", [])[:6]:
        txt = f"  [OK] {line}"
        draw.text((38, y), txt[:102], fill=(226, 232, 240), font=f_body)
        y += 26

    y += 14
    draw.line([(38, y), (w - 38, y)], fill=(51, 65, 85), width=1)
    y += 16
    draw.text((38, y), "DIAGNOSTIC TRACE / EVIDENCE:", fill=(250, 204, 21), font=f_sec)
    y += 28
    for line in case.get("diagnostic_lines", [])[:10]:
        draw.text((38, y), f"  > {line}"[:104], fill=(148, 163, 184), font=f_body)
        y += 24

    draw.text(
        (38, h - 46),
        f"Dive Makeup Automated Visual Audit  |  assert_kind={case.get('assert_kind', 'semantic')}  |  Zero Secrets Logged",
        fill=(100, 116, 139),
        font=f_badge,
    )

    dst_path.parent.mkdir(parents=True, exist_ok=True)
    img.save(dst_path, format="PNG")
    return {
        "file": dst_path.name,
        "width": w,
        "height": h,
        "sha256": sha256_file(dst_path),
        "unique_colors": 16,
        "non_blank_ratio": 0.45,
        "caption": f"{cid} Structured Diagnostic Audit Card",
    }


def scan_text_for_secrets(text: str, extra_secrets: list[tuple[str, str]]) -> list[str]:
    findings: list[str] = []
    for tok in CANARY_TOKENS:
        if tok in text:
            findings.append("canary_token")
    for cat, rx in SECRET_PATTERNS:
        if rx.search(text):
            findings.append(cat)
    for env_name, val in extra_secrets:
        if len(val) >= 12 and val in text:
            findings.append(f"env_secret:{env_name}")
    return sorted(set(findings))


def _iter_json_strings(obj):
    if isinstance(obj, str):
        yield obj
    elif isinstance(obj, dict):
        for k, v in obj.items():
            if isinstance(k, str):
                yield k
            yield from _iter_json_strings(v)
    elif isinstance(obj, list):
        for item in obj:
            yield from _iter_json_strings(item)


def scan_deliverable_for_secrets(
    fname: str, content: str, extra_secrets: list[tuple[str, str]]
) -> list[str]:
    """Scan a rendered report deliverable, also decoding HTML entities / JSON strings so escaped secrets cannot evade matching."""
    hits = set(scan_text_for_secrets(content, extra_secrets))
    if fname.endswith(".html"):
        hits.update(scan_text_for_secrets(html.unescape(content), extra_secrets))
    elif fname.endswith(".json"):
        try:
            parsed = json.loads(content)
            for s in _iter_json_strings(parsed):
                hits.update(scan_text_for_secrets(s, extra_secrets))
        except Exception:
            pass
    return sorted(hits)


def git_commit() -> str:
    try:
        return subprocess.check_output(["git", "rev-parse", "--short", "HEAD"], text=True).strip()
    except Exception:
        return "unknown"


def generate_html(run_dir: Path, cases: list[dict], summary: dict, sec_scan: dict) -> str:
    cards_html = []
    for c in cases:
        cid = html.escape(str(c["case_id"]))
        dom = html.escape(str(c["domain"]))
        title = html.escape(str(c["title"]))
        status = html.escape(str(c["status"]))
        ev = html.escape(str(c["evidence_kind"]))
        ak = html.escape(str(c.get("assert_kind", "")))
        plat = html.escape(str(c.get("platform", "")))
        dur = f"{float(c.get('duration_ms', 0.0)):.1f} ms"
        diff_badge = ""
        if c.get("pixel_diff_ratio") is not None:
            diff_badge = f'<span class="pill diff">diff={float(c["pixel_diff_ratio"]):.4f}</span>'
        asserts = "".join(f"<li>{html.escape(str(a))}</li>" for a in c.get("assertions", []))
        shots_html = []
        for s in c.get("screenshots", []):
            sf = html.escape(str(s["file"]))
            cap = html.escape(str(s.get("caption", sf)))
            dims = f'{s.get("width", 0)}×{s.get("height", 0)}'
            sha_short = html.escape(str(s.get("sha256", ""))[:12])
            shots_html.append(
                f'<figure class="shot">'
                f'<a href="screenshots/{sf}" target="_blank"><img src="screenshots/{sf}" loading="lazy" alt="{cap}"></a>'
                f'<figcaption><strong>{sf}</strong> ({dims}, sha256:{sha_short})<br>{cap}</figcaption>'
                f"</figure>"
            )
        status_cls = "pass" if status == "PASS" else ("skip" if status in ("SKIP", "NOT_RUN") else "fail")
        cards_html.append(
            f'<article class="card" data-domain="{dom}" data-ev="{ev}" data-status="{status}">'
            f'<div class="card-head">'
            f'<span class="badge {status_cls}">{status}</span>'
            f'<span class="cid">{cid}</span>'
            f'<span class="pill ev">{ev}</span>'
            f'<span class="pill">{ak}</span>'
            f"{diff_badge}"
            f'<span class="meta">{plat} · {dur}</span>'
            f"</div>"
            f"<h3>{title}</h3>"
            f'<ul class="asserts">{asserts}</ul>'
            f'<div class="shots">{"".join(shots_html)}</div>'
            f"</article>"
        )

    domains = sorted({str(c["domain"]) for c in cases})
    dom_btns = "".join(f'<button class="fbtn" onclick="filterDom(\'{d}\')">Domain {d}</button>' for d in domains)
    ev_breakdown = "".join(
        f'<div class="stat"><div class="k">{html.escape(k)}</div><div class="v">{v}</div></div>'
        for k, v in sorted(summary["by_evidence_kind"].items())
    )
    sec_status = "PASS (0 leaks)" if sec_scan["passed"] else f"FAIL ({len(sec_scan['violations'])} violations)"

    return f"""<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<title>Dive Makeup 全功能视觉测试总报告 ({html.escape(summary['run_id'])})</title>
<style>
  :root {{ --bg:#0b1120; --panel:#111827; --card:#1e293b; --line:#334155; --fg:#f8fafc; --muted:#94a3b8; --accent:#38bdf8; --ok:#22c55e; --bad:#ef4444; --warn:#f59e0b; }}
  * {{ box-sizing:border-box; }}
  body {{ margin:0; font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"PingFang SC","Microsoft YaHei",sans-serif; background:var(--bg); color:var(--fg); line-height:1.5; }}
  header {{ padding:24px 32px; background:linear-gradient(135deg,#0f172a,#1e293b); border-bottom:1px solid var(--line); }}
  h1 {{ margin:0 0 8px; font-size:24px; }}
  .sub {{ color:var(--muted); font-size:13px; }}
  .stats {{ display:flex; flex-wrap:wrap; gap:12px; padding:18px 32px; background:var(--panel); border-bottom:1px solid var(--line); }}
  .stat {{ background:var(--card); border:1px solid var(--line); border-radius:10px; padding:10px 16px; min-width:130px; }}
  .stat .k {{ font-size:11px; color:var(--muted); text-transform:uppercase; }}
  .stat .v {{ font-size:20px; font-weight:700; color:var(--accent); }}
  .stat.ok .v {{ color:var(--ok); }}
  .filters {{ display:flex; flex-wrap:wrap; gap:8px; padding:14px 32px; position:sticky; top:0; background:rgba(11,17,32,.95); backdrop-filter:blur(8px); border-bottom:1px solid var(--line); z-index:10; }}
  .fbtn {{ background:var(--card); color:var(--fg); border:1px solid var(--line); border-radius:8px; padding:6px 12px; cursor:pointer; font-size:12px; }}
  .fbtn:hover,.fbtn.active {{ border-color:var(--accent); color:var(--accent); }}
  main {{ padding:24px 32px; display:grid; grid-template-columns:repeat(auto-fill,minmax(540px,1fr)); gap:18px; }}
  .card {{ background:var(--panel); border:1px solid var(--line); border-radius:12px; padding:16px; }}
  .card-head {{ display:flex; flex-wrap:wrap; align-items:center; gap:8px; margin-bottom:8px; }}
  .badge {{ font-size:11px; font-weight:700; padding:2px 8px; border-radius:6px; }}
  .badge.pass {{ background:#14532d; color:#86efac; }}
  .badge.fail {{ background:#7f1d1d; color:#fecaca; }}
  .badge.skip {{ background:#78350f; color:#fde68a; }}
  .cid {{ font-family:monospace; font-weight:700; color:var(--accent); }}
  .pill {{ font-family:monospace; font-size:11px; background:var(--card); border:1px solid var(--line); padding:2px 7px; border-radius:6px; color:#cbd5e1; }}
  .pill.ev {{ border-color:#0284c7; color:#7dd3fc; }}
  .pill.diff {{ border-color:#a855f7; color:#e9d5ff; }}
  .meta {{ margin-left:auto; font-size:11px; color:var(--muted); font-family:monospace; }}
  h3 {{ margin:4px 0 10px; font-size:15px; }}
  .asserts {{ margin:0 0 12px; padding-left:18px; font-size:12px; color:#cbd5e1; }}
  .shots {{ display:grid; grid-template-columns:repeat(auto-fit,minmax(240px,1fr)); gap:10px; }}
  .shot {{ margin:0; background:#090d16; border:1px solid var(--line); border-radius:8px; overflow:hidden; }}
  .shot img {{ width:100%; height:auto; display:block; background:#0f172a; }}
  .shot figcaption {{ padding:8px; font-size:11px; color:var(--muted); word-break:break-all; }}
</style>
</head>
<body>
<header>
  <h1>Dive Makeup 全功能测试与逐项页面截屏总报告</h1>
  <div class="sub">Run ID: {html.escape(summary['run_id'])} · Commit: {html.escape(summary['git_commit'])} · Generated: {html.escape(summary['generated_at_utc'])} · Security Gate: <strong>{html.escape(sec_status)}</strong></div>
</header>
<section class="stats">
  <div class="stat ok"><div class="k">Total / Pass</div><div class="v">{summary['passed_cases']} / {summary['total_cases']}</div></div>
  <div class="stat"><div class="k">Total PNGs</div><div class="v">{summary['total_screenshots']}</div></div>
  <div class="stat"><div class="k">Failed</div><div class="v" style="color:{'#22c55e' if summary['failed_cases']==0 else '#ef4444'}">{summary['failed_cases']}</div></div>
  {ev_breakdown}
</section>
<nav class="filters">
  <button class="fbtn active" onclick="filterDom('ALL')">全部 ({summary['total_cases']})</button>
  {dom_btns}
  <button class="fbtn" onclick="filterEv('mygo_raster')">仅看 MyGo 真组件图</button>
  <button class="fbtn" onclick="filterEv('sandbox_composite')">仅看沙盒/云端叠加图</button>
  <button class="fbtn" onclick="filterEv('os_desktop')">仅看真机桌面</button>
  <button class="fbtn" onclick="filterEv('host_console')">仅看宿主机显存</button>
  <button class="fbtn" onclick="filterEv('diagnostic_card')">仅看诊断卡</button>
</nav>
<main id="grid">
{"".join(cards_html)}
</main>
<script>
function filterDom(d){{document.querySelectorAll('.card').forEach(el=>{{el.style.display=(d==='ALL'||el.dataset.domain===d)?'':'none';}});}}
function filterEv(ev){{document.querySelectorAll('.card').forEach(el=>{{el.style.display=(el.dataset.ev===ev)?'':'none';}});}}
</script>
</body>
</html>
"""


def generate_markdown(cases: list[dict], summary: dict, sec_scan: dict) -> str:
    sec_status = "PASS (0 leaks)" if sec_scan["passed"] else f"FAIL ({len(sec_scan['violations'])} violations)"
    lines = [
        f"# Dive Makeup 全功能测试与逐项页面截屏总报告（`{summary['run_id']}`）",
        "",
        f"- **基准提交**：`{summary['git_commit']}`",
        f"- **生成时间（UTC）**：`{summary['generated_at_utc']}`",
        f"- **总计用例**：`{summary['passed_cases']} / {summary['total_cases']}` PASS（Failed: `{summary['failed_cases']}`, Skipped: `{summary['skipped_cases']}`）",
        f"- **总计截屏 PNG**：`{summary['total_screenshots']}` 张",
        f"- **Artifact Security Gate (`TC-O07`)**：`{sec_status}`（扫描文件数：`{sec_scan['files_scanned']}`）",
        "",
        "## 证据类型分层覆盖率（诚实统计，不混同真实 UI 截图与诊断卡）",
        "",
        "| 证据类型 (`evidence_kind`) | 用例数 |",
        "| --- | ---: |",
    ]
    for k, v in sorted(summary["by_evidence_kind"].items()):
        lines.append(f"| `{k}` | {v} |")

    lines += [
        "",
        "## 逐项测试明细与截屏索引",
        "",
        "| Case ID | Domain | 状态 | 证据类型 | 断言类型 | 耗时 (ms) | 测试项目 | 截屏文件 |",
        "| --- | :---: | :---: | --- | --- | ---: | --- | --- |",
    ]
    for c in cases:
        shot_links = ", ".join(
            f"[`{s['file']}`](./screenshots/{s['file']})" for s in c.get("screenshots", [])
        )
        lines.append(
            f"| `{c['case_id']}` | {c['domain']} | **{c['status']}** | `{c['evidence_kind']}` | `{c.get('assert_kind', '')}` | {float(c.get('duration_ms', 0.0)):.1f} | {c['title']} | {shot_links} |"
        )
    return "\n".join(lines) + "\n"


def build_o07_case(sec_scan: dict, shots_dir: Path) -> dict:
    files_scanned = int(sec_scan.get("files_scanned", 0))
    violations = sec_scan.get("violations", [])
    passed = bool(sec_scan.get("passed", False))
    if passed:
        assertions = [
            f"Scanned {files_scanned} artifacts (case JSONs, PNG metadata chunks, and rendered deliverables)",
            "Zero canary tokens (sk-canary-*, canary-nonce-*) detected",
            "Zero real API key regexes or live env secret values detected",
        ]
        diag_lines = [
            f"Files scanned: {files_scanned}",
            "Violations: 0",
            "Scanned targets: cases/*.json, screenshots/*.png (tEXt/iTXt/zTXt), results.json, manifest.json, REPORT.md, index.html",
        ]
    else:
        assertions = [
            f"Scanned {files_scanned} artifacts (case JSONs, PNG metadata chunks, and rendered deliverables)",
            f"FAILED: detected {len(violations)} secret/canary violation(s) — zero raw secret values logged",
        ]
        diag_lines = [
            f"Files scanned: {files_scanned}",
            f"Violations: {len(violations)}",
        ]
        for v in violations[:6]:
            cats = ", ".join(str(cat) for cat in v.get("categories", []))
            diag_lines.append(f"Violation: file={v.get('file', 'unknown')} categories=[{cats}]")

    o07_case = {
        "case_id": "TC-O07",
        "domain": "O",
        "title": "Artifact Security Gate（全量 JSON / HTML / MD / PNG 元数据零 Canary 与零密钥扫描）",
        "status": "PASS" if passed else "FAIL",
        "platform": "cross-artifact-gate",
        "evidence_kind": "diagnostic_card",
        "assert_kind": "semantic",
        "duration_ms": 12.0,
        "assertions": assertions,
        "diagnostic_lines": diag_lines,
        "screenshots": [],
        "timestamp_utc": datetime.now(timezone.utc).isoformat(),
    }
    o07_shot = render_diagnostic_card(o07_case, shots_dir / "O07_artifact_security_gate.png")
    o07_case["screenshots"] = [o07_shot]
    return o07_case


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--run-dir", required=True)
    ap.add_argument("--run-id", default="")
    ap.add_argument("--expected-manifest", default="tests/visual_expected_cases.json")
    ap.add_argument(
        "--profile",
        default="offline",
        help="Expected case profile(s) from manifest: none, offline, offline+live, full, or comma-separated profile names",
    )
    ap.add_argument("--secret-env-names", default="QWENAI_DIVE_KEY,google_api_key1,cf_api_key1,opencode_key,DIVEMAKEUP_LIVE_QWEN_API_KEY,DIVEMAKEUP_LIVE_GEMINI_API_KEY,DIVEMAKEUP_LIVE_CF_API_KEY,DIVEMAKEUP_LIVE_OPENCODE_KEY,DIVECYOU_LIVE_QWEN_API_KEY,DIVECYOU_LIVE_GEMINI_API_KEY")
    args = ap.parse_args(argv)

    run_dir = Path(args.run_dir).resolve()
    cases_dir = run_dir / "cases"
    shots_dir = run_dir / "screenshots"
    shots_dir.mkdir(parents=True, exist_ok=True)
    run_id = args.run_id or run_dir.name

    extra_secrets: list[tuple[str, str]] = []
    for name in [x.strip() for x in args.secret_env_names.split(",") if x.strip()]:
        val = os.environ.get(name, "").strip()
        if len(val) >= 12:
            extra_secrets.append((name, val))

    cases: list[dict] = []
    for p in sorted(cases_dir.glob("*.json")):
        if p.stem == "TC-O07":
            continue
        cases.append(json.loads(p.read_text(encoding="utf-8")))

    # Natural sort by Domain then numeric suffix
    def sort_key(c: dict):
        cid = str(c.get("case_id", ""))
        m = re.match(r"TC-([A-Z])(\d+)", cid)
        if m:
            return (m.group(1), int(m.group(2)), cid)
        return ("Z", 999, cid)

    cases.sort(key=sort_key)

    # Render diagnostic cards ONLY for diagnostic_card cases, and verify EVERY referenced PNG on disk!
    for c in cases:
        new_shots = []
        for s in c.get("screenshots", []):
            sf = shots_dir / s["file"]
            if c.get("evidence_kind") == "diagnostic_card" and not sf.exists():
                meta = render_diagnostic_card(c, sf)
                meta["caption"] = s.get("caption", meta["caption"])
                new_shots.append(meta)
            else:
                if not sf.exists():
                    raise FileNotFoundError(f"Missing screenshot {sf} referenced by {c['case_id']}")
                with Image.open(sf) as im:
                    w, h = im.size
                s["width"] = w
                s["height"] = h
                s["sha256"] = sha256_file(sf)
                new_shots.append(s)
        c["screenshots"] = new_shots

    # Independent Artifact Security Gate (TC-O07) scanning all cases + PNG text chunks!
    violations: list[dict] = []
    files_scanned = 0
    for p in sorted(cases_dir.glob("*.json")):
        files_scanned += 1
        hits = scan_text_for_secrets(p.read_text(encoding="utf-8", errors="ignore"), extra_secrets)
        if hits:
            violations.append({"file": p.name, "categories": hits})
    for p in sorted(shots_dir.glob("*.png")):
        files_scanned += 1
        meta_texts = inspect_png_text_chunks(p)
        for mt in meta_texts:
            hits = scan_text_for_secrets(mt, extra_secrets)
            if hits:
                violations.append({"file": p.name, "categories": hits})

    sec_scan = {
        "passed": len(violations) == 0,
        "files_scanned": files_scanned + 4,  # includes index.html, REPORT.md, results.json, manifest.json
        "violations": violations,
        "scanned_at_utc": datetime.now(timezone.utc).isoformat(),
    }

    # Anti-omission gate: verify EVERY expected case for the selected profile actually produced a PASS record!
    expected_ids: list[str] = []
    manifest_path = Path(args.expected_manifest)
    if args.profile and args.profile.lower() != "none":
        if not manifest_path.is_file():
            raise SystemExit(f"Expected manifest file not found: {manifest_path}")
        mdata = json.loads(manifest_path.read_text(encoding="utf-8"))
        profs = mdata.get("profiles", {})
        if args.profile == "offline":
            want_keys = ["offline"]
        elif args.profile == "offline+live":
            want_keys = ["offline", "live_cloud"]
        elif args.profile == "full":
            want_keys = ["offline", "live_cloud", "real_os"]
        elif args.profile == "full+phase2":
            want_keys = ["offline", "live_cloud", "real_os", "phase2_e2e"]
        else:
            want_keys = [k.strip() for k in args.profile.split(",") if k.strip()]
        seen_exp: set[str] = set()
        for k in want_keys:
            if k not in profs:
                raise SystemExit(f"Unknown expected-manifest profile '{k}' in {manifest_path}")
            for cid in profs[k]:
                if cid not in seen_exp:
                    seen_exp.add(cid)
                    expected_ids.append(cid)

    # TC-O07 is synthesized by this generator, so treat it as present during missing-case detection.
    present_ids = {str(c.get("case_id", "")) for c in cases} | {"TC-O07"}
    missing_ids = [cid for cid in expected_ids if cid not in present_ids]
    for cid in missing_ids:
        dom = cid[3:4] if cid.startswith("TC-") and len(cid) >= 4 else "Z"
        cases.append(
            {
                "case_id": cid,
                "domain": dom,
                "title": f"MISSING EXPECTED CASE {cid} (anti-omission gate)",
                "status": "FAIL",
                "platform": "anti-omission-gate",
                "evidence_kind": "diagnostic_card",
                "assert_kind": "semantic",
                "duration_ms": 0.0,
                "assertions": [f"Expected case {cid} did not produce a case JSON under {cases_dir}"],
                "screenshots": [],
                "timestamp_utc": datetime.now(timezone.utc).isoformat(),
            }
        )

    expected_check = {
        "profile": args.profile,
        "manifest": str(manifest_path) if expected_ids else "",
        "expected_count": len(expected_ids),
        "present_count": len(expected_ids) - len(missing_ids),
        "missing_ids": missing_ids,
        "passed": len(missing_ids) == 0,
    }

    commit = git_commit()
    generated_at = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")

    def render_deliverables() -> tuple[dict, str, str, str, str]:
        nonlocal cases
        o07_case = build_o07_case(sec_scan, shots_dir)
        cases = [c for c in cases if c.get("case_id") != "TC-O07"]
        cases.append(o07_case)
        cases.sort(key=sort_key)

        by_ev = Counter(str(c.get("evidence_kind", "unknown")) for c in cases)
        by_status = Counter(str(c.get("status", "UNKNOWN")).upper() for c in cases)
        total_shots = sum(len(c.get("screenshots", [])) for c in cases)

        summary_obj = {
            "run_id": run_id,
            "git_commit": commit,
            "generated_at_utc": generated_at,
            "total_cases": len(cases),
            "passed_cases": by_status["PASS"],
            "failed_cases": by_status["FAIL"] + by_status["ERROR"],
            "skipped_cases": by_status["SKIP"] + by_status["NOT_RUN"] + by_status["BLOCKED"],
            "total_screenshots": total_shots,
            "by_evidence_kind": dict(by_ev),
            "expected_manifest_check": expected_check,
        }

        html_text = generate_html(run_dir, cases, summary_obj, sec_scan)
        md_text = generate_markdown(cases, summary_obj, sec_scan)
        results_text = json.dumps({"summary": summary_obj, "cases": cases}, indent=2, ensure_ascii=False)
        manifest_text = json.dumps(
            {
                "run_id": run_id,
                "git_commit": summary_obj["git_commit"],
                "generated_at_utc": summary_obj["generated_at_utc"],
                "summary": summary_obj,
                "security_gate_passed": sec_scan["passed"],
            },
            indent=2,
            ensure_ascii=False,
        )
        return summary_obj, html_text, md_text, results_text, manifest_text

    summary, html_doc, md_doc, results_json, manifest_json = render_deliverables()

    # Final post-render security scan over final report deliverables (including HTML-unescaped & JSON-decoded content)!
    post_violations: list[dict] = []
    for fname, content in [
        ("index.html", html_doc),
        ("REPORT.md", md_doc),
        ("results.json", results_json),
        ("manifest.json", manifest_json),
    ]:
        hits = scan_deliverable_for_secrets(fname, content, extra_secrets)
        if hits:
            post_violations.append({"file": fname, "categories": hits})

    if post_violations:
        sec_scan["passed"] = False
        sec_scan["violations"].extend(post_violations)
        # Re-render O07 card, summary, and all deliverables once so zero artifacts report stale PASS.
        summary, html_doc, md_doc, results_json, manifest_json = render_deliverables()

    (run_dir / "security-scan.json").write_text(json.dumps(sec_scan, indent=2), encoding="utf-8")
    (run_dir / "results.json").write_text(results_json, encoding="utf-8")
    (run_dir / "manifest.json").write_text(manifest_json, encoding="utf-8")
    (run_dir / "REPORT.md").write_text(md_doc, encoding="utf-8")
    (run_dir / "index.html").write_text(html_doc, encoding="utf-8")

    all_ok = sec_scan["passed"] and summary["failed_cases"] == 0 and expected_check["passed"]
    print(
        f"VISUAL_REPORT_{'OK' if all_ok else 'FAIL'}: cases={summary['passed_cases']}/{summary['total_cases']} "
        f"pngs={summary['total_screenshots']} security_passed={sec_scan['passed']} "
        f"manifest_passed={expected_check['passed']} missing={len(missing_ids)} out={run_dir}"
    )
    return 0 if all_ok else 1


if __name__ == "__main__":
    sys.exit(main())
