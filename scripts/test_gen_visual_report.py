#!/usr/bin/env python3
"""Unit tests for scripts/gen_visual_report.py (Issue #3 & PR #2 regression suite)."""

import json
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

from PIL import Image

SCRIPTS_DIR = Path(__file__).resolve().parent
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

import gen_visual_report as gvr  # noqa: E402


class TestVisualReportSecurityAndManifest(unittest.TestCase):
    def _create_clean_run(self, root: Path) -> Path:
        run_dir = root / "run-test"
        cases_dir = run_dir / "cases"
        shots_dir = run_dir / "screenshots"
        cases_dir.mkdir(parents=True, exist_ok=True)
        shots_dir.mkdir(parents=True, exist_ok=True)

        img_path = shots_dir / "A01_clean.png"
        Image.new("RGB", (64, 48), (240, 248, 255)).save(img_path, format="PNG")

        case_payload = {
            "case_id": "TC-A01",
            "domain": "A",
            "title": "Clean UI Case",
            "status": "PASS",
            "platform": "unit-test",
            "evidence_kind": "mygo_raster",
            "assert_kind": "appeared",
            "duration_ms": 5.0,
            "assertions": ["Rendered cleanly"],
            "screenshots": [{"file": "A01_clean.png", "caption": "Clean shot"}],
        }
        (cases_dir / "TC-A01.json").write_text(json.dumps(case_payload), encoding="utf-8")
        return run_dir

    def test_missing_manifest_fails_closed_for_active_profile(self):
        with tempfile.TemporaryDirectory() as td:
            run_dir = self._create_clean_run(Path(td))
            missing_manifest = Path(td) / "does-not-exist.json"
            with self.assertRaises(SystemExit) as cm:
                gvr.main(
                    [
                        "--run-dir",
                        str(run_dir),
                        "--expected-manifest",
                        str(missing_manifest),
                        "--profile",
                        "offline",
                    ]
                )
            self.assertIn("Expected manifest file not found", str(cm.exception))

    def test_post_render_secret_violation_reflected_in_all_deliverables_and_o07_card(self):
        """Regression test for Issue #3: a secret appearing ONLY in rendered deliverables
        (e.g., via run_id) must flip TC-O07, O07 PNG badge, summary.failed_cases,
        index.html, REPORT.md, results.json, and manifest.json to FAIL."""
        with tempfile.TemporaryDirectory() as td:
            run_dir = self._create_clean_run(Path(td))
            canary_run_id = f"run-{gvr.CANARY_TOKENS[0]}"

            rc = gvr.main(
                [
                    "--run-dir",
                    str(run_dir),
                    "--run-id",
                    canary_run_id,
                    "--profile",
                    "none",
                ]
            )
            self.assertEqual(rc, 1)

            sec_scan = json.loads((run_dir / "security-scan.json").read_text(encoding="utf-8"))
            self.assertFalse(sec_scan["passed"])
            viol_files = {v["file"] for v in sec_scan["violations"]}
            self.assertTrue({"index.html", "REPORT.md", "results.json", "manifest.json"}.issubset(viol_files))

            results = json.loads((run_dir / "results.json").read_text(encoding="utf-8"))
            self.assertEqual(results["summary"]["failed_cases"], 1)
            self.assertEqual(results["summary"]["passed_cases"], 1)
            o07_cases = [c for c in results["cases"] if c["case_id"] == "TC-O07"]
            self.assertEqual(len(o07_cases), 1)
            self.assertEqual(o07_cases[0]["status"], "FAIL")
            # Raw canary must never be echoed into TC-O07 diagnostic lines or assertions.
            for line in o07_cases[0]["assertions"] + o07_cases[0]["diagnostic_lines"]:
                self.assertNotIn(gvr.CANARY_TOKENS[0], line)

            manifest = json.loads((run_dir / "manifest.json").read_text(encoding="utf-8"))
            self.assertFalse(manifest["security_gate_passed"])
            self.assertEqual(manifest["summary"]["failed_cases"], 1)

            md_doc = (run_dir / "REPORT.md").read_text(encoding="utf-8")
            self.assertIn("FAIL (", md_doc)
            self.assertNotIn("PASS (0 leaks)", md_doc)
            self.assertIn("| `TC-O07` | O | **FAIL** |", md_doc)

            html_doc = (run_dir / "index.html").read_text(encoding="utf-8")
            self.assertIn("Security Gate: <strong>FAIL (", html_doc)
            self.assertNotIn("PASS (0 leaks)", html_doc)
            self.assertIn('<span class="badge fail">FAIL</span><span class="cid">TC-O07</span>', html_doc)

            # Verify O07 PNG badge pixel at (54, 50) switched from green (22, 163, 74) to red (220, 38, 38).
            with Image.open(run_dir / "screenshots" / "O07_artifact_security_gate.png") as im:
                badge_rgb = im.getpixel((44, 44))
            self.assertEqual(badge_rgb, (220, 38, 38))

    def test_html_escaped_env_secret_detected_in_index_html(self):
        """Regression test for Issue #3 point 2: env secrets containing HTML special
        characters (<, >, &, ', ") must still be caught in index.html via html.unescape."""
        tricky_secret = 'sec<ret>&"quote\'12345'
        with tempfile.TemporaryDirectory() as td:
            run_dir = self._create_clean_run(Path(td))
            # Direct scan_deliverable_for_secrets verification on escaped HTML
            escaped_html = (
                "<html><body><div>"
                + "sec&lt;ret&gt;&amp;&quot;quote&#x27;12345"
                + "</div></body></html>"
            )
            hits = gvr.scan_deliverable_for_secrets(
                "index.html", escaped_html, [("TEST_TRICKY_KEY", tricky_secret)]
            )
            self.assertEqual(hits, ["env_secret:TEST_TRICKY_KEY"])

            # End-to-end verification via main() with tricky secret injected via run_id
            with mock.patch.dict(os.environ, {"TEST_TRICKY_KEY": tricky_secret}, clear=False):
                rc = gvr.main(
                    [
                        "--run-dir",
                        str(run_dir),
                        "--run-id",
                        f"run-{tricky_secret}",
                        "--profile",
                        "none",
                        "--secret-env-names",
                        "TEST_TRICKY_KEY",
                    ]
                )
            self.assertEqual(rc, 1)
            sec_scan = json.loads((run_dir / "security-scan.json").read_text(encoding="utf-8"))
            html_hits = [v for v in sec_scan["violations"] if v["file"] == "index.html"]
            self.assertTrue(html_hits, "expected index.html violation for HTML-escaped env secret")
            self.assertIn("env_secret:TEST_TRICKY_KEY", html_hits[0]["categories"])

            # JSON-escaped secret containing quotes/backslashes must also be caught in results.json
            json_hits = [v for v in sec_scan["violations"] if v["file"] == "results.json"]
            self.assertTrue(json_hits, "expected results.json violation for JSON-escaped env secret")
            self.assertIn("env_secret:TEST_TRICKY_KEY", json_hits[0]["categories"])

    def test_clean_run_passes_with_zero_violations(self):
        with tempfile.TemporaryDirectory() as td:
            run_dir = self._create_clean_run(Path(td))
            rc = gvr.main(["--run-dir", str(run_dir), "--run-id", "run-clean", "--profile", "none"])
            self.assertEqual(rc, 0)

            sec_scan = json.loads((run_dir / "security-scan.json").read_text(encoding="utf-8"))
            self.assertTrue(sec_scan["passed"])
            self.assertEqual(sec_scan["violations"], [])

            results = json.loads((run_dir / "results.json").read_text(encoding="utf-8"))
            self.assertEqual(results["summary"]["failed_cases"], 0)
            self.assertEqual(results["summary"]["passed_cases"], 2)

            with Image.open(run_dir / "screenshots" / "O07_artifact_security_gate.png") as im:
                badge_rgb = im.getpixel((44, 44))
            self.assertEqual(badge_rgb, (22, 163, 74))


if __name__ == "__main__":
    unittest.main()
