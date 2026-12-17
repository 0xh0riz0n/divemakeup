-- Hammerspoon deterministic macOS E2E helper for Dive Makeup
-- Intended for interactive MacBook / Apple Silicon verification with Accessibility permission granted.
-- Usage: hs -c 'dofile("qa/macos_e2e/hammerspoon_e2e.lua").run()'

local M = {}

function M.run()
  local report = { passed = true, checks = {} }
  local app = hs.application.find("Dive Makeup") or hs.application.find("dive")
  if not app then
    report.passed = false
    table.insert(report.checks, { name = "find_app", ok = false, note = "Dive Makeup is not running" })
    print(hs.json.encode(report))
    return report
  end

  -- 1. Window bounds & idle overlay occlusion check
  local screen = hs.screen.mainScreen():frame()
  local wins = app:allWindows()
  local fullscreenCount = 0
  for _, w in ipairs(wins) do
    local f = w:frame()
    if w:isVisible() and f.w >= screen.w * 0.9 and f.h >= screen.h * 0.9 then
      fullscreenCount = fullscreenCount + 1
    end
  end
  local idleOk = (fullscreenCount == 0)
  if not idleOk then report.passed = false end
  table.insert(report.checks, {
    name = "idle_no_fullscreen_occlusion",
    ok = idleOk,
    visible_windows = #wins,
    fullscreen_count = fullscreenCount,
  })

  -- 2. Double-Esc stop gesture test (two Escape taps 180ms apart)
  hs.eventtap.keyStroke({}, "escape", 10000)
  hs.timer.usleep(180000)
  hs.eventtap.keyStroke({}, "escape", 10000)
  table.insert(report.checks, { name = "double_esc_dispatched", ok = true })

  -- 3. Accessibility tree probe via hs.axuielement if installed
  if hs.axuielement then
    local axApp = hs.axuielement.applicationElement(app)
    local axWins = axApp and axApp:attributeValue("AXWindows") or {}
    table.insert(report.checks, { name = "ax_windows", ok = (#axWins >= 1), count = #axWins })
  end

  print(hs.json.encode(report))
  return report
end

return M
