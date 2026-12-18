package takeover

import (
	"math"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestV041GentleMouseDeadZoneFailClosedAndBounds(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	w := newWithRunner(nil, Options{
		NowFn:             func() time.Time { return now },
		ExpectedSourceTag: 0xD17E,
	})

	// 1. Default (disabled): ANY physical pointer move triggers takeover immediately.
	w.RecordPointerBaseline(domain.Point{X: 100, Y: 100})
	if _, ok := w.processRawEvent(rawInputEvent{
		kind:     rawPointerMove,
		hasPoint: true,
		point:    domain.Point{X: 101, Y: 100},
	}); !ok {
		t.Fatal("default dead-zone=0 must trigger takeover on 1px pointer move")
	}

	// 2. Enable opt-in dead-zone with oversized inputs: MUST clamp to <= 24px and <= 250ms.
	w.SetGentleMouseDeadZone(500, 10*time.Second)
	if w.deadZoneMaxPx != MaxGentleMouseDeadZonePx || w.deadZoneMaxDur != MaxGentleMouseDeadZoneDur {
		t.Fatalf("dead-zone not clamped: px=%v dur=%v", w.deadZoneMaxPx, w.deadZoneMaxDur)
	}

	// 2b. Passing maxDur <= 0 MUST disable dead-zone fail-closed (Pi Shard 1 P2-5).
	w.SetGentleMouseDeadZone(12, 0)
	if w.deadZoneMaxPx != 0 || w.deadZoneMaxDur != 0 {
		t.Fatalf("maxDur<=0 must disable dead-zone, got px=%v dur=%v", w.deadZoneMaxPx, w.deadZoneMaxDur)
	}
	w.SetGentleMouseDeadZone(500, 10*time.Second)

	// 3. Unknown baseline MUST fail closed.
	w.ResetDeadZoneOnEpochChange()
	if _, ok := w.processRawEvent(rawInputEvent{
		kind:     rawPointerMove,
		hasPoint: true,
		point:    domain.Point{X: 100, Y: 100},
	}); !ok {
		t.Fatal("unknown baseline must fail closed and trigger takeover")
	}

	// 4. Missing coordinates or NaN coordinates MUST fail closed.
	w.RecordPointerBaseline(domain.Point{X: 200, Y: 200})
	if _, ok := w.processRawEvent(rawInputEvent{kind: rawPointerMove, hasPoint: false}); !ok {
		t.Fatal("missing coords must fail closed")
	}
	w.RecordPointerBaseline(domain.Point{X: 200, Y: 200})
	if _, ok := w.processRawEvent(rawInputEvent{
		kind:     rawPointerMove,
		hasPoint: true,
		point:    domain.Point{X: math.NaN(), Y: 200},
	}); !ok {
		t.Fatal("NaN coords must fail closed")
	}

	// 5. Tiny micro-jitter within <=12px and <=250ms from trusted baseline is absorbed.
	w.SetGentleMouseDeadZone(12, 200*time.Millisecond)
	w.RecordPointerBaseline(domain.Point{X: 300, Y: 300})
	if _, ok := w.processRawEvent(rawInputEvent{
		kind:     rawPointerMove,
		hasPoint: true,
		point:    domain.Point{X: 304, Y: 303}, // 5px
	}); ok {
		t.Fatal("5px micro-jitter within 12px dead-zone should be absorbed")
	}

	// 6. Accumulated slow continuous drift exceeding 12px MUST trigger takeover!
	now = now.Add(40 * time.Millisecond)
	if _, ok := w.processRawEvent(rawInputEvent{
		kind:     rawPointerMove,
		hasPoint: true,
		point:    domain.Point{X: 309, Y: 303}, // +5px => 10px
	}); ok {
		t.Fatal("10px total within 12px dead-zone still inside bound")
	}
	now = now.Add(40 * time.Millisecond)
	if _, ok := w.processRawEvent(rawInputEvent{
		kind:     rawPointerMove,
		hasPoint: true,
		point:    domain.Point{X: 314, Y: 303}, // +5px => 15px > 12px!
	}); !ok {
		t.Fatal("accumulated drift > deadZoneMaxPx MUST trigger takeover")
	}

	// 7. Sustained tiny wobble exceeding maxDur (200ms) MUST trigger takeover!
	w.RecordPointerBaseline(domain.Point{X: 400, Y: 400})
	if _, ok := w.processRawEvent(rawInputEvent{
		kind:     rawPointerMove,
		hasPoint: true,
		point:    domain.Point{X: 401, Y: 400},
	}); ok {
		t.Fatal("initial 1px jitter should be absorbed")
	}
	now = now.Add(220 * time.Millisecond)
	if _, ok := w.processRawEvent(rawInputEvent{
		kind:     rawPointerMove,
		hasPoint: true,
		point:    domain.Point{X: 402, Y: 400},
	}); !ok {
		t.Fatal("pointer move past deadZoneMaxDur MUST trigger takeover")
	}

	// 7b. Slow stepped drift (e.g. 20px every 600ms) MUST NOT silently reset window — MUST trigger takeover (Pi Shard 1 P1-4)!
	w.SetGentleMouseDeadZone(24, 250*time.Millisecond)
	w.RecordPointerBaseline(domain.Point{X: 500, Y: 500})
	if _, ok := w.processRawEvent(rawInputEvent{
		kind:     rawPointerMove,
		hasPoint: true,
		point:    domain.Point{X: 520, Y: 500},
	}); ok {
		t.Fatal("first 20px bump within 24px dead-zone absorbed")
	}
	now = now.Add(600 * time.Millisecond)
	if _, ok := w.processRawEvent(rawInputEvent{
		kind:     rawPointerMove,
		hasPoint: true,
		point:    domain.Point{X: 540, Y: 500}, // 600ms > 250ms AND total 40px > 24px!
	}); !ok {
		t.Fatal("slow stepped drift (20px every 600ms) MUST trigger takeover, never silently reset window")
	}

	// 8. Click, Drag, Wheel, KeyDown, and Esc ALWAYS trigger takeover regardless of dead-zone!
	for _, ev := range []rawInputEvent{
		{kind: rawMouseClick, hasPoint: true, point: domain.Point{X: 400, Y: 400}},
		{kind: rawMouseDrag, hasPoint: true, point: domain.Point{X: 401, Y: 400}},
		{kind: rawMouseWheel},
		{kind: rawKeyDown},
		{kind: rawEscapeDown},
	} {
		w.RecordPointerBaseline(domain.Point{X: 400, Y: 400})
		if _, ok := w.processRawEvent(ev); !ok {
			t.Fatalf("event kind %d MUST ALWAYS trigger takeover", ev.kind)
		}
	}
	// EscapeUp clears escDown without emitting a spurious takeover signal.
	if _, ok := w.processRawEvent(rawInputEvent{kind: rawEscapeUp}); ok {
		t.Fatal("rawEscapeUp must never emit takeover signal")
	}
}
