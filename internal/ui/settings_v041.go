package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/config"
)

// V041ControlSection holds reactive signals for v0.4.1 General & About controls:
// interactive global shortcut recorders (MyGo beta.14 ui.ShortcutRecorder) with recording-time
// global-shortcut pause, and strictly opt-in in-app GitHub Release checking (Codex P1-5, P1-11, Pi Shard 3).
type V041ControlSection struct {
	TogglePTTShortcut     *ui.Signal[ui.KeyShortcut]
	EmergencyStopShortcut *ui.Signal[ui.KeyShortcut]
	ShortcutStatusText    *ui.Signal[string]
	ShortcutStatusError   *ui.Signal[bool]

	CheckingUpdate    *ui.Signal[bool]
	UpdateStatusText  *ui.Signal[string]
	UpdateStatusError *ui.Signal[bool]
	UpdateReleaseURL  *ui.Signal[string]

	OnCheckUpdate       func(ctx context.Context) config.ReleaseCheckResult
	OnShortcutRecording func(recording bool) // Pauses/resumes active OS global shortcuts while recording (Pi Shard 3 P1-2).

	cancelMu     sync.Mutex
	updateCancel context.CancelFunc
	updatePostFn func(func())
	updateGen    atomic.Uint64
}

func parseShortcutOrDefault(acc, fallback string) ui.KeyShortcut {
	if ks, err := ui.ParseKeyShortcut(strings.TrimSpace(acc)); err == nil && !ks.IsZero() {
		return ks
	}
	if ks, err := ui.ParseKeyShortcut(fallback); err == nil {
		return ks
	}
	return ui.KeyShortcut{}
}

// NewV041ControlSection initializes shortcut recorder and update-check signals from cfg.
func NewV041ControlSection(cfg config.Config) *V041ControlSection {
	return &V041ControlSection{
		TogglePTTShortcut:     ui.NewSignal(parseShortcutOrDefault(cfg.UI.EffectiveTogglePTTHotkey(), config.DefaultTogglePTTHotkey)),
		EmergencyStopShortcut: ui.NewSignal(parseShortcutOrDefault(cfg.UI.EffectiveEmergencyStopHotkey(), config.DefaultEmergencyStopHotkey)),
		ShortcutStatusText:    ui.NewSignal(""),
		ShortcutStatusError:   ui.NewSignal(false),
		CheckingUpdate:        ui.NewSignal(false),
		UpdateStatusText:      ui.NewSignal(""),
		UpdateStatusError:     ui.NewSignal(false),
		UpdateReleaseURL:      ui.NewSignal(""),
	}
}

// SyncFromConfig refreshes shortcut signals and clears any stale checking state from authoritative config.
func (sec *V041ControlSection) SyncFromConfig(cfg config.Config) {
	if sec == nil {
		return
	}
	sec.TogglePTTShortcut.Set(parseShortcutOrDefault(cfg.UI.EffectiveTogglePTTHotkey(), config.DefaultTogglePTTHotkey))
	sec.EmergencyStopShortcut.Set(parseShortcutOrDefault(cfg.UI.EffectiveEmergencyStopHotkey(), config.DefaultEmergencyStopHotkey))
	sec.ShortcutStatusText.Set("")
	sec.ShortcutStatusError.Set(false)
	sec.CancelPendingUpdateCheck()
	sec.CheckingUpdate.Set(false)
}

// ApplyToConfig writes validated shortcut accelerators into cfg while preserving portable
// CmdOrCtrl defaults when the host-expanded binding is unchanged (Pi Shard 3 P2-1).
func (sec *V041ControlSection) ApplyToConfig(cfg *config.Config) {
	if sec == nil || cfg == nil {
		return
	}
	if ks := sec.TogglePTTShortcut.Get(); !ks.IsZero() {
		acc := ks.Accelerator()
		switch {
		case config.SameHostHotkey(acc, cfg.UI.EffectiveTogglePTTHotkey()) && strings.TrimSpace(cfg.UI.TogglePTTHotkey) != "":
			// Preserve existing portable accelerator string untouched.
		case config.SameHostHotkey(acc, config.DefaultTogglePTTHotkey):
			cfg.UI.TogglePTTHotkey = config.DefaultTogglePTTHotkey
		default:
			cfg.UI.TogglePTTHotkey = acc
		}
	} else {
		cfg.UI.TogglePTTHotkey = config.DefaultTogglePTTHotkey
	}

	if ks := sec.EmergencyStopShortcut.Get(); !ks.IsZero() {
		acc := ks.Accelerator()
		switch {
		case config.SameHostHotkey(acc, cfg.UI.EffectiveEmergencyStopHotkey()) && strings.TrimSpace(cfg.UI.EmergencyStopHotkey) != "":
			// Preserve existing portable accelerator string untouched.
		case config.SameHostHotkey(acc, config.DefaultEmergencyStopHotkey):
			cfg.UI.EmergencyStopHotkey = config.DefaultEmergencyStopHotkey
		default:
			cfg.UI.EmergencyStopHotkey = acc
		}
	} else {
		cfg.UI.EmergencyStopHotkey = config.DefaultEmergencyStopHotkey
	}
}

// CancelPendingUpdateCheck cancels any in-flight GitHub Release HTTP probe on Settings close/hide,
// advances updateGen so late responses are discarded, and resets CheckingUpdate=false so the button
// can never stay permanently stuck (Codex P1-11, Pi Shard 3 P1-3).
func (sec *V041ControlSection) CancelPendingUpdateCheck() {
	if sec == nil {
		return
	}
	sec.updateGen.Add(1)
	sec.cancelMu.Lock()
	cancel := sec.updateCancel
	post := sec.updatePostFn
	sec.updateCancel = nil
	sec.cancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
	reset := func() {
		sec.CheckingUpdate.Set(false)
	}
	if post != nil {
		post(reset)
	} else {
		reset()
	}
}

func (sec *V041ControlSection) resetDefaultShortcuts(lang Language) {
	if sec == nil {
		return
	}
	sec.TogglePTTShortcut.Set(parseShortcutOrDefault(config.DefaultTogglePTTHotkey, config.DefaultTogglePTTHotkey))
	sec.EmergencyStopShortcut.Set(parseShortcutOrDefault(config.DefaultEmergencyStopHotkey, config.DefaultEmergencyStopHotkey))
	sec.ShortcutStatusError.Set(false)
	if lang == LangZH || lang == LangZHTW {
		sec.ShortcutStatusText.Set("已恢复默认全局快捷键（点击“保存更改”生效）")
	} else {
		sec.ShortcutStatusText.Set("Defaults restored (click Save Changes to apply)")
	}
}

func renderInteractiveShortcutsCard(state *SettingsState, c Copy) {
	sec := state.V041
	if sec == nil {
		renderShortcutRow(c.ShortcutVoiceLabel, []string{"Cmd / Ctrl", "Shift", "Space"})
		renderGlacierDivider()
		renderShortcutRow(c.ShortcutStopLabel, []string{"Cmd / Ctrl", "Alt", "Shift", "E"})
		return
	}
	lang := state.Lang.Get()
	isZH := lang == LangZH || lang == LangZHTW

	resetLabel := "Reset Defaults"
	if isZH {
		resetLabel = "恢复默认"
	}

	onRec := func(recording bool) {
		if sec.OnShortcutRecording != nil {
			sec.OnShortcutRecording(recording)
		}
	}

	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
		ui.Text(c.ShortcutVoiceLabel).Style(styleBodyLabel)
		ui.Spacer()
		ui.ShortcutRecorder(sec.TogglePTTShortcut).
			Label(c.ShortcutVoiceLabel).
			OnRecording(onRec).
			Validate(func(k ui.KeyShortcut) error {
				if k.IsZero() {
					return nil
				}
				acc := k.Accelerator()
				if err := config.ValidateHotkey(acc); err != nil {
					return err
				}
				if conflict, owner := config.DetectHotkeyConflict(acc); conflict {
					return fmt.Errorf("conflicts with %s", owner)
				}
				if stop := sec.EmergencyStopShortcut.Get(); !stop.IsZero() && config.HotkeysCollide(acc, stop.Accelerator()) {
					return config.ErrHotkeyCollision
				}
				return nil
			}).
			OnChange(func() {
				sec.ShortcutStatusText.Set("")
				sec.ShortcutStatusError.Set(false)
			})
	})

	renderGlacierDivider()

	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
		ui.Text(c.ShortcutStopLabel).Style(styleBodyLabel)
		ui.Spacer()
		ui.ShortcutRecorder(sec.EmergencyStopShortcut).
			Label(c.ShortcutStopLabel).
			OnRecording(onRec).
			Validate(func(k ui.KeyShortcut) error {
				if k.IsZero() {
					return config.ErrEmptyEmergencyStopHotkey
				}
				acc := k.Accelerator()
				if err := config.ValidateEmergencyStopHotkey(acc); err != nil {
					return err
				}
				if ptt := sec.TogglePTTShortcut.Get(); !ptt.IsZero() && config.HotkeysCollide(ptt.Accelerator(), acc) {
					return config.ErrHotkeyCollision
				}
				return nil
			}).
			OnChange(func() {
				// MyGo ShortcutRecorder Backspace/Clear bypasses Validate when clearing to zero;
				// immediately restore default Emergency Stop with clear user feedback (Pi Shard 3 P2-5).
				if sec.EmergencyStopShortcut.Get().IsZero() {
					sec.EmergencyStopShortcut.Set(parseShortcutOrDefault(config.DefaultEmergencyStopHotkey, config.DefaultEmergencyStopHotkey))
					sec.ShortcutStatusError.Set(true)
					if isZH {
						sec.ShortcutStatusText.Set("紧急停止快捷键不可清空，已自动恢复默认组合。")
					} else {
						sec.ShortcutStatusText.Set("Emergency Stop cannot be empty; restored default shortcut.")
					}
					return
				}
				sec.ShortcutStatusText.Set("")
				sec.ShortcutStatusError.Set(false)
			})
	})

	renderGlacierDivider()

	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
		ui.Dynamic(func() {
			msg := strings.TrimSpace(sec.ShortcutStatusText.Get())
			if msg == "" {
				hint := "Click a shortcut box to record a custom binding (active shortcuts pause while recording)."
				if isZH {
					hint = "点击右侧快捷键框即可录制自定义按键（录制期间自动暂停现有全局快捷键并拦截系统保留键冲突）。"
				}
				ui.Text(hint).Style(styleMutedCaption, style.Grow(1))
				return
			}
			col := tokStatusOKFg
			if sec.ShortcutStatusError.Get() {
				col = tokStatusDangerFg
			}
			ui.Text(msg).Style(style.FontSize(12), style.FontWeight(style.Medium), style.TextColor(col), style.Grow(1))
		})
		ui.Row().Style(styleGhostPillBtn, style.NoShrink(true)).Label(resetLabel).OnClick(func() {
			sec.resetDefaultShortcuts(lang)
		}).Children(func() {
			ui.Text(resetLabel).Style(style.FontSize(12), style.FontWeight(style.Medium), style.TextColor(tokInkPrimary), style.NoWrap(true))
		})
	})
}

func renderAboutUpdateCard(ctx *ui.Context, state *SettingsState, openURL func(string)) {
	sec := state.V041
	if sec == nil {
		return
	}
	lang := state.Lang.Get()
	isZH := lang == LangZH || lang == LangZHTW

	title := "Software updates"
	desc := "Checks GitHub only when you click. Nothing runs in the background."
	btnLabel := "Check for Updates"
	checkingLabel := "Checking..."
	openRelLabel := "Open Release"
	if isZH {
		title = "软件更新"
		desc = "只在你点击时联网检查，后台不会上传或下载任何内容。"
		btnLabel = "检查更新"
		checkingLabel = "检查中..."
		openRelLabel = "前往下载"
	}

	post := func(fn func()) {
		if ctx != nil {
			ctx.Post(fn)
		} else {
			fn()
		}
	}
	sec.cancelMu.Lock()
	sec.updatePostFn = post
	sec.cancelMu.Unlock()

	ui.Column().Style(styleCard).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
			ui.Column().Style(style.Gap(4), style.Grow(1)).Children(func() {
				ui.Text(title).Style(style.FontSize(16), style.FontWeight(style.Semibold), style.TextColor(tokInkPrimary))
				ui.Text(desc).Style(styleBodySub)
			})
			ui.Dynamic(func() {
				checking := sec.CheckingUpdate.Get()
				lbl := btnLabel
				if checking {
					lbl = checkingLabel
				}
				ui.Row().Style(styleGhostPillBtn, style.NoShrink(true)).Label(lbl).OnClick(func() {
					if sec.CheckingUpdate.Get() {
						return
					}
					sec.CancelPendingUpdateCheck()
					myGen := sec.updateGen.Add(1)
					sec.CheckingUpdate.Set(true)
					sec.UpdateStatusError.Set(false)
					sec.UpdateStatusText.Set(checkingLabel)
					sec.UpdateReleaseURL.Set("")

					reqCtx, cancel := context.WithCancel(context.Background())
					sec.cancelMu.Lock()
					sec.updateCancel = cancel
					sec.cancelMu.Unlock()

					checker := sec.OnCheckUpdate
					if checker == nil {
						checker = func(c context.Context) config.ReleaseCheckResult {
							return config.CheckLatestReleaseOptIn(c, AppVersion, true)
						}
					}
					go func() {
						defer cancel()
						res := checker(reqCtx)
						cancelled := reqCtx.Err() != nil
						post(func() {
							// Discard late results from superseded or cancelled generations (Pi Shard 3 P1-3).
							if sec.updateGen.Load() != myGen {
								return
							}
							sec.CheckingUpdate.Set(false)
							if cancelled {
								return
							}
							if res.Error != "" {
								sec.UpdateStatusError.Set(true)
								if isZH {
									sec.UpdateStatusText.Set("检查失败：" + res.Error)
								} else {
									sec.UpdateStatusText.Set("Check failed: " + res.Error)
								}
								return
							}
							sec.UpdateStatusError.Set(false)
							if res.UpdateAvail {
								sec.UpdateReleaseURL.Set(res.ReleaseURL)
								if isZH {
									sec.UpdateStatusText.Set(fmt.Sprintf("发现新版本 v%s（当前 v%s），下载后请核对 SHA256SUMS。", res.LatestVersion, res.CurrentVersion))
								} else {
									sec.UpdateStatusText.Set(fmt.Sprintf("Update available: v%s (current v%s). Verify SHA256SUMS before replacing.", res.LatestVersion, res.CurrentVersion))
								}
							} else {
								if isZH {
									sec.UpdateStatusText.Set(fmt.Sprintf("已是最新版本（v%s）", res.CurrentVersion))
								} else {
									sec.UpdateStatusText.Set(fmt.Sprintf("Up to date (v%s)", res.CurrentVersion))
								}
							}
						})
					}()
				}).Children(func() {
					ui.Text(lbl).Style(style.FontSize(13), style.FontWeight(style.Medium), style.TextColor(tokInkPrimary), style.NoWrap(true))
				})
			})
		})

		ui.Dynamic(func() {
			msg := strings.TrimSpace(sec.UpdateStatusText.Get())
			relURL := strings.TrimSpace(sec.UpdateReleaseURL.Get())
			if msg == "" {
				return
			}
			col := tokStatusOKFg
			if sec.UpdateStatusError.Get() {
				col = tokStatusDangerFg
			}
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
				ui.Text(msg).Style(style.FontSize(12), style.FontWeight(style.Medium), style.TextColor(col), style.Grow(1))
				if relURL != "" && config.ValidateReleaseHTMLURL(relURL) == nil {
					ui.Row().Style(stylePrimaryPillBtn, style.NoShrink(true)).Label(openRelLabel).OnClick(func() {
						openURL(relURL)
					}).Children(func() {
						ui.Text(openRelLabel).Style(style.FontSize(12), style.FontWeight(style.Semibold), style.TextColor(style.Hex("#FFFFFF")), style.NoWrap(true))
					})
				}
			})
		})
	})
}

// shortcutRegistrar abstracts mygo.GlobalShortcut so two-phase atomic rebinding and rollback
// can be deterministically unit-tested (Codex P1-5, Pi Shard 3 P1-1).
type shortcutRegistrar interface {
	Register(acc string, fn func()) error
	Unregister(acc string)
}

type mygoShortcutRegistrar struct{}

func (mygoShortcutRegistrar) Register(acc string, fn func()) error {
	return mygo.GlobalShortcut.Register(acc, fn)
}

func (mygoShortcutRegistrar) Unregister(acc string) {
	mygo.GlobalShortcut.Unregister(acc)
}

// RebindGlobalShortcutAtomically registers newAcc BEFORE unregistering oldAcc when they differ,
// eliminating the race window where another process steals oldAcc during a failed swap (Codex P1-5).
func RebindGlobalShortcutAtomically(reg shortcutRegistrar, oldAcc, newAcc string, fn func()) (activeAcc string, err error) {
	oldAcc = strings.TrimSpace(oldAcc)
	newAcc = strings.TrimSpace(newAcc)
	if newAcc == "" {
		return oldAcc, errors.New("shortcut: empty target accelerator")
	}
	if (oldAcc == newAcc && oldAcc != "") || (oldAcc != "" && config.SameHostHotkey(oldAcc, newAcc)) {
		return oldAcc, nil
	}
	if err := reg.Register(newAcc, fn); err != nil {
		// Old binding was NEVER unregistered — remains active and intact.
		return oldAcc, err
	}
	if oldAcc != "" && oldAcc != newAcc {
		reg.Unregister(oldAcc)
	}
	return newAcc, nil
}

// RebindGlobalShortcutPairAtomically performs a true two-phase commit across BOTH Toggle PTT and
// Emergency Stop shortcuts (Pi Shard 3 P1-1):
//  1. Validates the pair (format, OS-reserved conflict, mutual collision).
//  2. Phase 1: Registers any newly changed shortcut(s) BEFORE unregistering any old shortcut;
//     if the second registration fails, immediately rolls back the first new registration so BOTH
//     old bindings remain intact with zero partial state drift.
//  3. Phase 2: Only after BOTH registrations succeed, unregisters replaced old shortcut(s).
func RebindGlobalShortcutPairAtomically(
	reg shortcutRegistrar,
	oldPTT, oldStop, newPTT, newStop string,
	pttFn, stopFn func(),
) (activePTT, activeStop string, err error) {
	oldPTT = strings.TrimSpace(oldPTT)
	oldStop = strings.TrimSpace(oldStop)
	newPTT = strings.TrimSpace(newPTT)
	newStop = strings.TrimSpace(newStop)
	if err := config.ValidateHotkeyPair(newPTT, newStop); err != nil {
		return oldPTT, oldStop, err
	}
	if newPTT == "" {
		newPTT = config.DefaultTogglePTTHotkey
	}
	if newStop == "" {
		newStop = config.DefaultEmergencyStopHotkey
	}

	pttSame := oldPTT != "" && (oldPTT == newPTT || config.SameHostHotkey(oldPTT, newPTT))
	stopSame := oldStop != "" && (oldStop == newStop || config.SameHostHotkey(oldStop, newStop))

	// Special case: user swaps PTT and Stop with each other (newPTT == oldStop || newStop == oldPTT).
	// Unregister only the overlapping old slot(s) and re-register atomically with full rollback on error.
	crossSwap := (!pttSame && oldStop != "" && config.SameHostHotkey(newPTT, oldStop)) ||
		(!stopSame && oldPTT != "" && config.SameHostHotkey(newStop, oldPTT))
	if crossSwap {
		if oldPTT != "" {
			reg.Unregister(oldPTT)
		}
		if oldStop != "" {
			reg.Unregister(oldStop)
		}
		if err := reg.Register(newPTT, pttFn); err != nil {
			if oldPTT != "" {
				_ = reg.Register(oldPTT, pttFn)
			}
			if oldStop != "" {
				_ = reg.Register(oldStop, stopFn)
			}
			return oldPTT, oldStop, err
		}
		if err := reg.Register(newStop, stopFn); err != nil {
			reg.Unregister(newPTT)
			if oldPTT != "" {
				_ = reg.Register(oldPTT, pttFn)
			}
			if oldStop != "" {
				_ = reg.Register(oldStop, stopFn)
			}
			return oldPTT, oldStop, err
		}
		return newPTT, newStop, nil
	}

	// Standard two-phase commit: register BOTH new shortcuts BEFORE unregistering ANY old shortcut.
	registeredNewPTT := false
	if !pttSame {
		if err := reg.Register(newPTT, pttFn); err != nil {
			return oldPTT, oldStop, err
		}
		registeredNewPTT = true
	}
	if !stopSame {
		if err := reg.Register(newStop, stopFn); err != nil {
			if registeredNewPTT {
				reg.Unregister(newPTT)
			}
			return oldPTT, oldStop, err
		}
	}

	// Phase 2: Both registrations succeeded — now unregister replaced old bindings cleanly.
	if !pttSame && oldPTT != "" {
		reg.Unregister(oldPTT)
	}
	if !stopSame && oldStop != "" {
		reg.Unregister(oldStop)
	}

	finalPTT := oldPTT
	if !pttSame {
		finalPTT = newPTT
	}
	finalStop := oldStop
	if !stopSame {
		finalStop = newStop
	}
	return finalPTT, finalStop, nil
}
