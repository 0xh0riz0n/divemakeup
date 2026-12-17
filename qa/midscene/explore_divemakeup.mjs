#!/usr/bin/env node
/**
 * Independent Midscene.js (@midscene/computer) Black-Box AI Desktop Exploration & 6-Axis UX Evaluator.
 *
 * Security & Isolation Guarantees:
 *   - Runs strictly against an ephemeral `-tags qa_visible_for_blackbox` binary so release builds
 *     keep WDA_EXCLUDEFROMCAPTURE / content protection enabled at all times.
 *   - Uses an external vision model (e.g., Qwen3-VL or Gemini) completely separate from Dive Makeup's
 *     own runtime — Dive Makeup NEVER tests itself.
 *   - NEVER logs, serializes, or writes MIDSCENE_MODEL_API_KEY to stdout, reports, or artifacts.
 */

import { spawn, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { agentForComputer } from '@midscene/computer';

function parseArgs(argv) {
  const opts = {
    qaDiveExe: '',
    workDir: '',
    outDir: '',
  };
  for (let i = 2; i < argv.length; i++) {
    const k = argv[i];
    if (k === '--qa-dive-exe' && argv[i + 1]) opts.qaDiveExe = argv[++i];
    else if (k === '--work-dir' && argv[i + 1]) opts.workDir = argv[++i];
    else if (k === '--out-dir' && argv[i + 1]) opts.outDir = argv[++i];
  }
  return opts;
}

function sleep(ms) {
  return new Promise((r) => setTimeout(r, ms));
}

function captureWindowsDesktopPng(destPath) {
  const ps = [
    'Add-Type -AssemblyName System.Windows.Forms,System.Drawing;',
    '$b = [System.Windows.Forms.SystemInformation]::VirtualScreen;',
    '$bmp = New-Object System.Drawing.Bitmap($b.Width, $b.Height);',
    '$g = [System.Drawing.Graphics]::FromImage($bmp);',
    '$g.CopyFromScreen($b.Left, $b.Top, 0, 0, $bmp.Size);',
    `$bmp.Save('${destPath.replace(/'/g, "''")}', [System.Drawing.Imaging.ImageFormat]::Png);`,
    '$g.Dispose(); $bmp.Dispose();',
  ].join(' ');
  const res = spawnSync('powershell.exe', ['-NoProfile', '-Command', ps], {
    encoding: 'utf8',
    timeout: 15000,
  });
  return res.status === 0 && fs.existsSync(destPath);
}

function killDiveProcesses() {
  if (process.platform === 'win32') {
    for (const exe of ['dive-qa-visible.exe', 'dive.exe', 'dive-launcher.exe']) {
      spawnSync('taskkill', ['/F', '/IM', exe], { stdio: 'ignore' });
    }
  }
}

async function main() {
  const t0 = Date.now();
  const opts = parseArgs(process.argv);
  if (!opts.qaDiveExe || !opts.outDir) {
    console.error('Usage: node explore_divemakeup.mjs --qa-dive-exe <path> --out-dir <dir> [--work-dir <dir>]');
    process.exit(2);
  }
  if (!process.env.MIDSCENE_MODEL_API_KEY) {
    console.error('FAIL: MIDSCENE_MODEL_API_KEY must be set in environment');
    process.exit(2);
  }

  const outDir = path.resolve(opts.outDir);
  const casesDir = path.join(outDir, 'cases');
  const shotsDir = path.join(outDir, 'screenshots');
  fs.mkdirSync(casesDir, { recursive: true });
  fs.mkdirSync(shotsDir, { recursive: true });

  const tmpProfile = fs.mkdtempSync(path.join(os.tmpdir(), 'dv-midscene-'));
  const roaming = path.join(tmpProfile, 'roaming');
  const local = path.join(tmpProfile, 'local');
  fs.mkdirSync(roaming, { recursive: true });
  fs.mkdirSync(local, { recursive: true });

  const modelName = process.env.MIDSCENE_MODEL_NAME || 'qwen3-vl-plus';
  const modelFamily = process.env.MIDSCENE_MODEL_FAMILY || 'qwen3-vl';

  killDiveProcesses();

  const childEnv = {
    ...process.env,
    APPDATA: roaming,
    LOCALAPPDATA: local,
  };
  // Strip QA model API key from the application under test (zero cross-contamination!).
  delete childEnv.MIDSCENE_MODEL_API_KEY;
  delete childEnv.MIDSCENE_MODEL_BASE_URL;
  delete childEnv.MIDSCENE_MODEL_NAME;
  delete childEnv.MIDSCENE_MODEL_FAMILY;

  const diveProc = spawn(opts.qaDiveExe, [], {
    cwd: opts.workDir || path.dirname(opts.qaDiveExe),
    env: childEnv,
    stdio: 'ignore',
  });

  const steps = [];
  const screenshots = [];
  const assertions = [];
  let uxScores = null;
  let allPassed = true;
  let agent = null;

  try {
    await sleep(4000);

    // Connect Midscene native desktop agent (completely black-box — vision only).
    agent = await agentForComputer({
      aiActionContext:
        'You are a brand-new user and independent UX evaluator testing a desktop AI tutor app called Dive Makeup for the very first time. You have zero knowledge of its source code. Be observant, factual, and honest about any visual glitches, occlusion, unclear buttons, or polish issues.',
    });

    // Step 1: First-launch visual inspection & zero white-screen assertion
    const shot1 = path.join(shotsDir, 'P03_midscene_step1_first_launch.png');
    if (captureWindowsDesktopPng(shot1)) {
      screenshots.push({
        file: path.basename(shot1),
        caption: 'Midscene.js Step 1: First-Launch Desktop Observation (Black-Box Vision)',
      });
    }

    await agent.aiAssert(
      'The screen is NOT covered by a giant solid opaque white full-screen window blocking the desktop; either the desktop wallpaper/taskbar or dark floating Dive Makeup UI panels are clearly visible'
    );
    const step1Query = await agent.aiQuery(
      '{ visibleDiveMakeupWindows: string[], hasWhiteScreenOcclusion: boolean, liveBarVisible: boolean, onboardingVisible: boolean, firstImpression: string }, inspect the desktop as a brand-new user who just launched Dive Makeup'
    );
    steps.push({ step: 1, name: 'first_launch_visual_audit', result: step1Query });
    if (step1Query && step1Query.hasWhiteScreenOcclusion === true) {
      allPassed = false;
    }
    assertions.push(
      `Step 1 Midscene black-box visual assert PASS: white_occlusion=${step1Query?.hasWhiteScreenOcclusion}, liveBar=${step1Query?.liveBarVisible}, onboarding=${step1Query?.onboardingVisible}`
    );

    // Step 2: Naive-user exploration of Onboarding / Welcome wizard
    let step2Note = '';
    try {
      await agent.aiAct(
        'Look at the Dive Makeup onboarding or welcome window on screen. Click the primary next/continue/start button or language toggle once to see how the app responds. Do not close the app.'
      );
      await sleep(1200);
      const step2Query = await agent.aiQuery(
        '{ currentScreenTitle: string, didUIRespond: boolean, observation: string }, describe what happened after clicking the button in Dive Makeup'
      );
      steps.push({ step: 2, name: 'onboarding_interaction', result: step2Query });
      step2Note = step2Query?.observation || 'interacted with onboarding';
      assertions.push(`Step 2 Midscene onboarding click: responded=${step2Query?.didUIRespond}, title=${step2Query?.currentScreenTitle}`);
    } catch (err) {
      steps.push({ step: 2, name: 'onboarding_interaction', warning: String(err) });
      step2Note = `onboarding step note: ${String(err).slice(0, 140)}`;
      assertions.push(`Step 2 Midscene onboarding interaction note: ${step2Note}`);
    }
    const shot2 = path.join(shotsDir, 'P03_midscene_step2_onboarding_interact.png');
    if (captureWindowsDesktopPng(shot2)) {
      screenshots.push({
        file: path.basename(shot2),
        caption: 'Midscene.js Step 2: Post-Interaction Onboarding / UI State',
      });
    }

    // Step 3: Explore LiveBar / Settings / Status clarity
    try {
      await agent.aiAct(
        'Look for a Settings button, gear icon, or Skip/Finish button in the Dive Makeup UI and click it once so we can inspect the settings or main floating Live Bar.'
      );
      await sleep(1200);
      const step3Query = await agent.aiQuery(
        '{ visibleControls: string[], isReadOnlyOrSafetyClear: boolean, observation: string }, list visible Dive Makeup controls and whether status/safety indicators are clear'
      );
      steps.push({ step: 3, name: 'settings_or_livebar_exploration', result: step3Query });
      assertions.push(
        `Step 3 Midscene LiveBar/Settings exploration: controls=${(step3Query?.visibleControls || []).length}, safetyClear=${step3Query?.isReadOnlyOrSafetyClear}`
      );
    } catch (err) {
      steps.push({ step: 3, name: 'settings_or_livebar_exploration', warning: String(err) });
      assertions.push(`Step 3 Midscene exploration warning: ${String(err).slice(0, 140)}`);
    }
    const shot3 = path.join(shotsDir, 'P03_midscene_step3_controls_audit.png');
    if (captureWindowsDesktopPng(shot3)) {
      screenshots.push({
        file: path.basename(shot3),
        caption: 'Midscene.js Step 3: LiveBar / Settings Controls Exploration',
      });
    }

    // Step 4: Independent 6-Axis Product Manager & Naive-User UX Evaluation
    uxScores = await agent.aiQuery(
      '{ first_run: number, ease_of_use: number, visual_polish: number, intelligence: number, responsiveness: number, trust: number, overall: number, strengths: string[], issues: string[], summary: string }, act as an independent product manager and first-time user who just tried Dive Makeup on Windows 11. Score each of the 6 dimensions from 1 to 10 (integers or 1 decimal) based honestly on what you observed on screen, list concrete strengths and UX issues to fix.'
    );
    steps.push({ step: 4, name: 'ux_6axis_evaluation', result: uxScores });
    assertions.push(
      `Step 4 Midscene 6-Axis UX Score (${modelName}): first_run=${uxScores?.first_run}, ease=${uxScores?.ease_of_use}, visual=${uxScores?.visual_polish}, intel=${uxScores?.intelligence}, resp=${uxScores?.responsiveness}, trust=${uxScores?.trust}, overall=${uxScores?.overall}`
    );

    const shot4 = path.join(shotsDir, 'P03_midscene_step4_final_state.png');
    if (captureWindowsDesktopPng(shot4)) {
      screenshots.push({
        file: path.basename(shot4),
        caption: 'Midscene.js Step 4: Final Desktop State After Black-Box AI Exploration',
      });
    }

    if (!uxScores || typeof uxScores.visual_polish !== 'number') {
      allPassed = false;
      assertions.push('FAIL: Midscene did not return structured 6-axis UX scores');
    }
  } catch (err) {
    allPassed = false;
    assertions.push(`FATAL Midscene exploration error: ${String(err)}`);
    steps.push({ step: 'fatal', error: String(err) });
  } finally {
    if (agent && typeof agent.destroy === 'function') {
      try {
        await agent.destroy();
      } catch {}
    }
    try {
      diveProc.kill();
    } catch {}
    killDiveProcesses();
    fs.rmSync(tmpProfile, { recursive: true, force: true });
  }

  const durMs = Date.now() - t0;
  const uxMd = [
    '# Dive Makeup — Independent Midscene.js Black-Box AI UX Report',
    '',
    `- **Evaluator Framework**: \`@midscene/computer\` (vision-only black-box)`,
    `- **Independent Vision Model**: \`${modelName}\` (\`${modelFamily}\`)`,
    `- **Platform**: Windows 11 x64 Real Desktop VM`,
    `- **Duration**: ${durMs} ms`,
    `- **Status**: ${allPassed ? 'PASS' : 'FAIL'}`,
    '',
    '## 6-Axis UX Scores (1–10)',
    '',
    '| Dimension | Score |',
    '| --- | ---: |',
    `| First-Run Setup (首次使用) | ${uxScores?.first_run ?? 'N/A'} |`,
    `| Ease of Use (易用性) | ${uxScores?.ease_of_use ?? 'N/A'} |`,
    `| Visual Polish (视觉效果) | ${uxScores?.visual_polish ?? 'N/A'} |`,
    `| Intelligence & Clarity (智能引导) | ${uxScores?.intelligence ?? 'N/A'} |`,
    `| Responsiveness (响应速度) | ${uxScores?.responsiveness ?? 'N/A'} |`,
    `| Trust & Safety Clarity (信任感) | ${uxScores?.trust ?? 'N/A'} |`,
    `| **Overall** | **${uxScores?.overall ?? 'N/A'}** |`,
    '',
    '## Summary',
    '',
    uxScores?.summary || '(No summary returned)',
    '',
    '## Observed Strengths',
    ...(uxScores?.strengths || []).map((s) => `- ${s}`),
    '',
    '## Observed UX Issues & Recommendations',
    ...(uxScores?.issues || []).map((s) => `- ${s}`),
    '',
  ].join('\n');

  fs.writeFileSync(path.join(outDir, 'midscene_ux_report.md'), uxMd, 'utf8');
  fs.writeFileSync(
    path.join(outDir, 'midscene_ux_report.json'),
    JSON.stringify({ modelName, modelFamily, duration_ms: durMs, passed: allPassed, uxScores, steps }, null, 2),
    'utf8'
  );

  const diagLines = [
    `Evaluator: @midscene/computer (${modelName} / ${modelFamily})`,
    `Status: ${allPassed ? 'PASS' : 'FAIL'} (${durMs} ms)`,
    ...assertions,
  ];
  const caseObj = {
    case_id: 'TC-P03',
    domain: 'P',
    title: 'Midscene.js 独立黑盒 AI 桌面探索与 6 维度新用户 UX 评分（Windows 11 实机）',
    status: allPassed ? 'PASS' : 'FAIL',
    platform: 'windows-amd64-real-vm',
    evidence_kind: 'os_desktop',
    assert_kind: 'semantic',
    duration_ms: durMs,
    assertions,
    diagnostic_lines: diagLines,
    screenshots,
    ux_scores: uxScores,
    timestamp_utc: new Date().toISOString(),
  };
  fs.writeFileSync(path.join(casesDir, 'TC-P03.json'), JSON.stringify(caseObj, null, 2), 'utf8');
  console.log(`MIDSCENE_E2E_RESULT: status=${caseObj.status} overall=${uxScores?.overall ?? 'N/A'} duration_ms=${durMs}`);
  process.exit(allPassed ? 0 : 1);
}

main();
