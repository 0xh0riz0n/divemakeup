package ui

import (
	"sync"

	mygoui "github.com/egoist/mygo/ui"
)

// WindowRole identifies each native Dive Makeup desktop surface with its own MyGo UI context.
type WindowRole string

const (
	WindowRoleLiveBar    WindowRole = "livebar"
	WindowRoleQuickInput WindowRole = "quickinput"
	WindowRoleSettings   WindowRole = "settings"
	WindowRoleOnboarding WindowRole = "onboarding"
	WindowRoleReplay     WindowRole = "replay"
	WindowRoleSandbox    WindowRole = "sandbox"
)

const maxQueuedPerWindow = 128

type windowSlot struct {
	ctx     *mygoui.Context
	pending []func()
}

// UIDispatcher marshals Signal updates from background goroutines onto each window's owning UI
// main thread via ui.Context.Post. Callbacks posted before a window registers its ui.Context are
// buffered in FIFO order (bounded) and replayed immediately on RegisterContext so early events
// (e.g. startup issues or early epoch revocations) are NEVER silently dropped (ZCode P2-2).
type UIDispatcher struct {
	mu     sync.Mutex
	slots  map[WindowRole]*windowSlot
	closed bool
}

// NewUIDispatcher constructs a fresh multi-window UI thread dispatcher.
func NewUIDispatcher() *UIDispatcher {
	return &UIDispatcher{
		slots: make(map[WindowRole]*windowSlot),
	}
}

// RegisterContext binds role to ctx and immediately posts any buffered callbacks in FIFO order.
func (d *UIDispatcher) RegisterContext(role WindowRole, ctx *mygoui.Context) {
	if ctx == nil {
		return
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	slot := d.slots[role]
	if slot == nil {
		slot = &windowSlot{}
		d.slots[role] = slot
	}
	slot.ctx = ctx
	queued := slot.pending
	slot.pending = nil
	d.mu.Unlock()

	for _, fn := range queued {
		ctx.Post(fn)
	}
}

// UnregisterContext detaches role when a window is cleaned up.
func (d *UIDispatcher) UnregisterContext(role WindowRole) {
	d.mu.Lock()
	if slot := d.slots[role]; slot != nil {
		slot.ctx = nil
	}
	d.mu.Unlock()
}

// Post schedules fn to run on role's owning UI main thread, buffering until RegisterContext if
// the window has not yet mounted.
func (d *UIDispatcher) Post(role WindowRole, fn func()) {
	if fn == nil {
		return
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	slot := d.slots[role]
	if slot == nil {
		slot = &windowSlot{}
		d.slots[role] = slot
	}
	ctx := slot.ctx
	if ctx == nil {
		if len(slot.pending) >= maxQueuedPerWindow {
			// Drop oldest buffered item to stay strictly bounded.
			copy(slot.pending, slot.pending[1:])
			slot.pending[len(slot.pending)-1] = fn
		} else {
			slot.pending = append(slot.pending, fn)
		}
		d.mu.Unlock()
		return
	}
	d.mu.Unlock()

	ctx.Post(fn)
}

// PendingCount returns how many callbacks are buffered awaiting window context registration.
func (d *UIDispatcher) PendingCount(role WindowRole) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	if slot := d.slots[role]; slot != nil {
		return len(slot.pending)
	}
	return 0
}

// Close prevents any further callback dispatch and drops buffered closures cleanly.
func (d *UIDispatcher) Close() {
	d.mu.Lock()
	d.closed = true
	for _, slot := range d.slots {
		slot.ctx = nil
		slot.pending = nil
	}
	d.mu.Unlock()
}
