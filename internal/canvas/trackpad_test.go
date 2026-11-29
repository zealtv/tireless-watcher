package canvas

import (
	"bufio"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// The probe log of Bob's MacBook trackpad, 2026-11-25 13:07–13:08 AEDT, copied from
// loom:shift-scroll-fine-zoom (probe-events-2026-11-25.log). Four gestures, in order:
// two-finger scroll, Shift + two-finger scroll, sideways swipe, Shift + sideways swipe.
// Each mixes in events on the other axis.
const trackpadLog = "testdata/trackpad/probe-2026-11-25.log"

type probeEvent struct {
	at    time.Duration // since the log's first event
	b     tea.MouseButton
	shift bool
	x, y  int
}

func (e probeEvent) sideways() bool {
	return e.b == tea.MouseButtonWheelLeft || e.b == tea.MouseButtonWheelRight
}

var probeLine = regexp.MustCompile(`^(\d+):(\d+):(\d+)\.(\d+) button=%!s\(tea.MouseButton=(\d+)\s*\) action=press\s+shift=(\w+) .* x=(\d+) y=(\d+)$`)

// probeGestures reads the log and splits it into gestures at gaps over a second.
func probeGestures(t *testing.T) [][]probeEvent {
	t.Helper()
	f, err := os.Open(filepath.FromSlash(trackpadLog))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var all []probeEvent
	var t0 time.Duration
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := probeLine.FindStringSubmatch(sc.Text())
		if p == nil {
			t.Fatalf("unreadable probe line %q", sc.Text())
		}
		n := func(i int) int { v, _ := strconv.Atoi(p[i]); return v }
		at := time.Duration(n(1))*time.Hour + time.Duration(n(2))*time.Minute + time.Duration(n(3))*time.Second + time.Duration(n(4))*time.Millisecond
		if len(all) == 0 {
			t0 = at
		}
		b := map[int]tea.MouseButton{4: tea.MouseButtonWheelUp, 5: tea.MouseButtonWheelDown, 6: tea.MouseButtonWheelLeft, 7: tea.MouseButtonWheelRight}[n(5)]
		all = append(all, probeEvent{at: at - t0, b: b, shift: p[6] == "true", x: n(7), y: n(8)})
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	var gs [][]probeEvent
	for i, e := range all {
		if i == 0 || e.at-all[i-1].at > time.Second {
			gs = append(gs, nil)
		}
		gs[len(gs)-1] = append(gs[len(gs)-1], e)
	}
	if len(gs) != 4 {
		t.Fatalf("the probe log split into %d gestures, want 4", len(gs))
	}
	return gs
}

// replay feeds a gesture to the map at its recorded times, from start.
func replay(m *Model, now *time.Time, start time.Time, g []probeEvent) {
	for _, e := range g {
		*now = start.Add(e.at - g[0].at)
		wheel(m, e.b, e.x, e.y, false, e.shift)
	}
}

// onAxis keeps a gesture's events on the axis of its first event: what Bob meant.
func onAxis(g []probeEvent) []probeEvent {
	var out []probeEvent
	for _, e := range g {
		if e.sideways() == g[0].sideways() {
			out = append(out, e)
		}
	}
	return out
}

// Each of Bob's real gestures, strays and all, leaves the camera exactly where the
// same gesture without its strays does: a scroll's sideways strays do not drift the
// view, and a swipe's vertical strays do not step the zoom (Bob, 2026-11-28: "handle
// the stray sideways pans, keep horizontal scroll, veritcal zoom").
func TestTrackpadStraysAreDroppedFromEachBurst(t *testing.T) {
	names := []string{"two-finger scroll", "Shift + two-finger scroll", "sideways swipe", "Shift + sideways swipe"}
	for i, g := range probeGestures(t) {
		strays := len(g) - len(onAxis(g))
		if strays == 0 {
			t.Fatalf("%s: the probe holds no strays to drop", names[i])
		}
		m, now := mouseModel()
		later(now, time.Second)
		start := *now
		z0 := m.zoom()
		for _, e := range g {
			*now = start.Add(e.at - g[0].at)
			wheel(m, e.b, e.x, e.y, false, e.shift)
			if g[0].sideways() && m.zoom() != z0 {
				t.Errorf("%s: a vertical stray at +%v (%v) moved the zoom %v -> %v", names[i], e.at-g[0].at, e.b, z0, m.zoom())
				break
			}
		}

		clean, cnow := mouseModel()
		later(cnow, time.Second)
		replay(clean, cnow, start, onAxis(g))
		if m.Viewport.Position != clean.Viewport.Position || m.zoom() != clean.zoom() {
			t.Errorf("%s with its %d strays: view %v zoom %v; without them %v zoom %v", names[i], strays,
				m.Viewport.Position, m.zoom(), clean.Viewport.Position, clean.zoom())
		}
	}
}

// The plain scroll's own sideways strays, alone: the world column under the pointer
// stays put through every event of the zoom (review M3 measured 8–12 cells of drift
// before the lock).
func TestTrackpadScrollDoesNotDriftSideways(t *testing.T) {
	g := probeGestures(t)[0]
	m, now := mouseModel()
	later(now, time.Second)
	start := *now
	px := float64(g[0].x)
	wx := m.Viewport.Position.X + px/m.zoom()
	zoomed := false
	for _, e := range g {
		*now = start.Add(e.at - g[0].at)
		wheel(m, e.b, e.x, e.y, false, e.shift)
		zoomed = zoomed || m.zoom() != 1
		if gx := m.Viewport.Position.X + px/m.zoom(); math.Abs(gx-wx) > 1e-9 {
			t.Fatalf("at +%v (%v) the world column under the pointer moved %v -> %v (zoom %v)", e.at-g[0].at, e.b, wx, gx, m.zoom())
		}
	}
	if !zoomed {
		t.Fatal("the scroll never zoomed")
	}
}

// A burst ends after wheelBurstGap with no wheel event: a sideways swipe just past the
// gap after a zoom pans, a sideways event inside it is a stray of the zoom.
func TestTrackpadPanRightAfterAZoomPans(t *testing.T) {
	gs := probeGestures(t)
	scroll, swipe := gs[0], onAxis(gs[2])
	end := scroll[len(scroll)-1].at - scroll[0].at

	m, now := mouseModel()
	later(now, time.Second)
	start := *now
	replay(m, now, start, scroll)
	z, before := m.zoom(), m.Viewport.Position
	replay(m, now, start.Add(end+wheelBurstGap+time.Millisecond), swipe)
	if m.Viewport.Position.X == before.X || m.zoom() != z {
		t.Errorf("a swipe just past the gap after a zoom: view X %v -> %v, zoom %v -> %v", before.X, m.Viewport.Position.X, z, m.zoom())
	}

	// The same swipe's first event inside the gap belongs to the zoom's burst.
	m, now = mouseModel()
	later(now, time.Second)
	replay(m, now, start, scroll)
	before = m.Viewport.Position
	*now = start.Add(end + wheelBurstGap/2)
	wheel(m, swipe[0].b, swipe[0].x, swipe[0].y, false, false)
	if m.Viewport.Position != before {
		t.Errorf("a sideways event inside the gap panned: %v -> %v", before, m.Viewport.Position)
	}
}
