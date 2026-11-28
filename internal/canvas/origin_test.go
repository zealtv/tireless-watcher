package canvas

import (
	"strings"
	"testing"
	"time"
)

// originWorld is a discovered map over a private tmux server whose windows follow
// base-index base: five source windows (h.windows), the map's own host window last,
// the session's active window h.windows[0] as the map last read it, and every
// card on the first grid (three columns), so each window's "right of" spot has a
// distinct X.
func originWorld(t *testing.T, base string) (*harness, *Model, func(*Tile) int) {
	t.Helper()
	h := newHarness(t)
	if base != "0" {
		h.must(t, "set-option", "-g", "base-index", base)
		h.must(t, "move-window", "-r", "-t", h.c.Session)
	}
	m, _ := reviewModel(t, h)
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	h.must(t, "select-window", "-t", h.c.Session+":"+h.windows[0])
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	if m.activeWindow != h.windows[0] {
		t.Fatalf("active window read as %q, want %s", m.activeWindow, h.windows[0])
	}
	right := func(p *Tile) int { return p.Layout.Geometry.Position.X + p.Layout.Geometry.Reference.Width + 4 }
	return h, m, right
}

func (h *harness) newWindow(t *testing.T, args ...string) string {
	t.Helper()
	return h.must(t, append([]string{"new-window", "-P", "-F", "#{window_id}"}, append(args, "sleep 10000")...)...)
}

// besideOnly fails unless id's card sits to the right of want and of none of the
// other candidates (their X spots differ in originWorld).
func besideOnly(t *testing.T, m *Model, right func(*Tile) int, id string, want *Tile, others ...*Tile) {
	t.Helper()
	got := m.tileByID(id)
	if got == nil {
		t.Fatalf("no card for %s", id)
	}
	if got.NewSpot || got.Layout.Geometry.Position.X != right(want) {
		t.Fatalf("%s: x=%d newSpot=%v, want right of %s (x=%d)", id, got.Layout.Geometry.Position.X, got.NewSpot, want.ID, right(want))
	}
	for _, o := range others {
		if right(o) == right(want) {
			t.Fatalf("test setup: %s and %s share a right-hand spot", o.ID, want.ID)
		}
	}
}

func eachBase(t *testing.T, f func(t *testing.T, h *harness, m *Model, right func(*Tile) int)) {
	for _, base := range []string{"0", "1"} {
		t.Run("base-index-"+base, func(t *testing.T) {
			h, m, right := originWorld(t, base)
			f(t, h, m, right)
		})
	}
}

// Rule 1: a window made at the end of the list, away from Bob's active window,
// lands right of the window its @tw-origin names.
func TestOriginTagPlacesBesideNamedWindow(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		origin, active := m.tileByID(h.windows[2]), m.tileByID(h.windows[0])
		w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "tagged")
		h.must(t, "set-option", "-w", "-t", w, "@tw-origin", origin.ID)
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		besideOnly(t, m, right, w, origin, active)
	})
}

// A script that makes several windows at once tags each; the usual "one birth"
// guess stays silent for batches, but a tag still names its origin.
func TestOriginTagWorksForABatch(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		a, b := m.tileByID(h.windows[1]), m.tileByID(h.windows[2])
		first := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "batch-one")
		second := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "batch-two")
		untagged := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "batch-untagged")
		h.must(t, "set-option", "-w", "-t", first, "@tw-origin", a.ID)
		h.must(t, "set-option", "-w", "-t", second, "@tw-origin", b.ID)
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		besideOnly(t, m, right, first, a, b)
		besideOnly(t, m, right, second, b, a)
		if !m.tileByID(untagged).NewSpot {
			t.Fatal("an untagged window in a batch claimed a parent")
		}
	})
}

// A tag that names nothing usable (no such window, itself, the map's own host
// window, plain text) is ignored: the window takes the free lane in a batch.
func TestOriginTagIgnoredWhenItNamesNothingUsable(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		var ids []string
		for i, tag := range []string{"@99999", "self", h.c.Session, "words", "@"} {
			w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "bad-"+string(rune('a'+i)))
			if tag == "self" {
				tag = w
			}
			h.must(t, "set-option", "-w", "-t", w, "@tw-origin", tag)
			ids = append(ids, w)
		}
		host := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "bad-host")
		h.must(t, "set-option", "-w", "-t", host, "@tw-origin", m.Host)
		ids = append(ids, host)
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		for _, w := range ids {
			if got := m.tileByID(w); got == nil || !got.NewSpot {
				t.Fatalf("%s took a parent from a tag that names nothing usable: %+v", w, got)
			}
		}
	})
}

// Rule 2: `new-window -a -t X` inserts right after X; Bob's active window is
// elsewhere, and the new window is not active, so the old guess named the active one.
func TestMidListWindowTakesThePreviousWindowAsParent(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		origin, active := m.tileByID(h.windows[2]), m.tileByID(h.windows[0])
		w := h.newWindow(t, "-d", "-a", "-t", h.c.Session+":"+origin.ID, "-n", "inserted")
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		besideOnly(t, m, right, w, origin, active)
	})
}

// The same insertion, made without -d, makes the new window active: rule 2 still
// outranks tmux's last flag, which names the window Bob was on.
func TestMidListWindowOutranksTheLastFlag(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		origin, last := m.tileByID(h.windows[2]), m.tileByID(h.windows[1])
		h.must(t, "select-window", "-t", h.c.Session+":"+last.ID)
		w := h.newWindow(t, "-a", "-t", h.c.Session+":"+origin.ID, "-n", "inserted-active")
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		besideOnly(t, m, right, w, origin, last, m.tileByID(h.windows[0]))
	})
}

// An explicit tag outranks the index neighbour.
func TestOriginTagOutranksTheIndexNeighbour(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		tagged, neighbour, active := m.tileByID(h.windows[1]), m.tileByID(h.windows[2]), m.tileByID(h.windows[0])
		w := h.newWindow(t, "-d", "-a", "-t", h.c.Session+":"+neighbour.ID, "-n", "inserted-tagged")
		h.must(t, "set-option", "-w", "-t", w, "@tw-origin", tagged.ID)
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		besideOnly(t, m, right, w, tagged, neighbour, active)
	})
}

// Rule 3, what prefix-c did before: a window appended and selected takes the
// window Bob was on (tmux's last flag), even though the map last read another one
// as active.
func TestAppendedAndSelectedWindowTakesTheLastWindow(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		last, stale := m.tileByID(h.windows[1]), m.tileByID(h.windows[0])
		h.must(t, "select-window", "-t", h.c.Session+":"+last.ID) // not yet read: m.activeWindow still names windows[0]
		w := h.newWindow(t, "-t", h.c.Session+":", "-n", "prefix-c")
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		besideOnly(t, m, right, w, last, stale)
	})
}

// Rule 4: appended and detached, with no tag, the window sits beside the active
// window as the map last read it.
func TestAppendedDetachedWindowTakesTheActiveWindow(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		active, other := m.tileByID(h.windows[0]), m.tileByID(h.windows[2])
		w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "detached")
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		besideOnly(t, m, right, w, active, other)
	})
}

// A mid-list window whose predecessor is not on the map (the host's own window)
// falls through to the next rule instead of attaching to a card that is not there.
func TestMidListAfterTheHostWindowFallsThrough(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		active, other := m.tileByID(h.windows[0]), m.tileByID(h.windows[2])
		h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "after-host") // the host is no longer last
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		w := h.newWindow(t, "-d", "-a", "-t", h.c.Session+":"+m.Host, "-n", "right-after-host")
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		besideOnly(t, m, right, w, active, other)
	})
}

// The origin option rides in the one list-panes read, whatever its text holds.
func TestWindowsReadsOriginFromTheSameCall(t *testing.T) {
	h := newHarness(t)
	w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "tagged")
	h.must(t, "set-option", "-w", "-t", w, "@tw-origin", "@12\tx\ny")
	ws, e := h.c.windows()
	if e != nil {
		t.Fatal(e)
	}
	seen := false
	for _, x := range ws {
		switch {
		case x.ID == w:
			seen = true
			if x.Origin != "@12 x y" {
				t.Errorf("origin read as %q", x.Origin)
			}
		case x.Origin != "":
			t.Errorf("%s read origin %q without a tag", x.ID, x.Origin)
		}
	}
	if !seen || strings.Count(windowFormat, "@tw-origin") != 1 {
		t.Fatal("tagged window not read once")
	}
}

// lateWorld gives the map a clock the test advances by hand.
func lateWorld(t *testing.T, h *harness, m *Model) (advance func(time.Duration)) {
	t.Helper()
	tick := time.Now()
	m.clock = func() time.Time { return tick }
	return func(d time.Duration) {
		tick = tick.Add(d)
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
	}
}

// The race docs/reference.md warns about: the map reads a new window in the moment
// between its creation and its tag. A card placed by a reading less than three
// seconds ago, which Bob has not touched, moves beside the origin once the tag shows.
func TestLateOriginTagReplacesAFreshCard(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		advance := lateWorld(t, h, m)
		origin, active := m.tileByID(h.windows[2]), m.tileByID(h.windows[0])
		w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "late")
		advance(time.Second) // read without a tag: beside the active window
		besideOnly(t, m, right, w, active, origin)
		h.must(t, "set-option", "-w", "-t", w, "@tw-origin", origin.ID)
		advance(time.Second)
		besideOnly(t, m, right, w, origin, active)
		// Once is enough: a later change of tag does not chase.
		h.must(t, "set-option", "-w", "-t", w, "@tw-origin", m.tileByID(h.windows[1]).ID)
		advance(time.Second)
		besideOnly(t, m, right, w, origin, active)
	})
}

// A card in a batch (the free lane, marked new) also takes its late tag, and
// loses the mark.
func TestLateOriginTagTakesACardOffTheFreeLane(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		advance := lateWorld(t, h, m)
		origin, other := m.tileByID(h.windows[1]), m.tileByID(h.windows[2])
		a := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "lane-a")
		b := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "lane-b")
		advance(time.Second)
		if !m.tileByID(a).NewSpot || !m.tileByID(b).NewSpot {
			t.Fatal("a batch should start on the free lane")
		}
		h.must(t, "set-option", "-w", "-t", a, "@tw-origin", origin.ID)
		advance(time.Second)
		besideOnly(t, m, right, a, origin, other)
		if !m.tileByID(b).NewSpot {
			t.Fatal("the untagged window left the lane")
		}
	})
}

// A tag that arrives after three seconds leaves the card where it is.
func TestLateOriginTagAfterThreeSecondsLeavesTheCardAlone(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		advance := lateWorld(t, h, m)
		origin, active := m.tileByID(h.windows[2]), m.tileByID(h.windows[0])
		w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "old")
		advance(time.Second)
		advance(3 * time.Second)
		h.must(t, "set-option", "-w", "-t", w, "@tw-origin", origin.ID)
		advance(time.Second)
		besideOnly(t, m, right, w, active, origin)
	})
}

// Bob's touch inside the three seconds stops it too: a drag or a corner resize
// changes the geometry placement gave the card.
func TestLateOriginTagAfterBobMovedOrResizedTheCard(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		advance := lateWorld(t, h, m)
		origin := m.tileByID(h.windows[2])
		moved := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "moved")
		resized := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "resized")
		advance(500 * time.Millisecond)
		m.tileByID(moved).Layout.Geometry.Position.X += 3
		m.tileByID(resized).Layout.Geometry.Reference.Width += 6
		want := map[string]Geometry{moved: m.tileByID(moved).Layout.Geometry, resized: m.tileByID(resized).Layout.Geometry}
		for w := range want {
			h.must(t, "set-option", "-w", "-t", w, "@tw-origin", origin.ID)
		}
		advance(500 * time.Millisecond)
		for w, g := range want {
			if got := m.tileByID(w).Layout.Geometry; got != g {
				t.Errorf("%s moved from %+v to %+v after Bob touched it", w, g, got)
			}
		}
	})
}

// staleSpot is where a card named "ghost" sat in an earlier life of the map; its
// window is gone, so the saved record for that name waits for a same-name window.
var staleSpot = Point{900, 500}

// ghostWorld gives the map a layout store and leaves it holding a record for the
// absent name "ghost" at staleSpot.
func ghostWorld(t *testing.T, h *harness, m *Model) {
	t.Helper()
	m.layout, _ = loadLayout(t.TempDir())
	old := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "ghost")
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	g := m.tileByID(old)
	if g == nil {
		t.Fatalf("no card for %s", old)
	}
	g.Layout.Geometry.Position = staleSpot
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	h.must(t, "kill-window", "-t", old)
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	if m.tileByID(old) != nil {
		t.Fatal("the ghost's card outlived its window")
	}
}

// A saved record for an absent name must not beat an explicit @tw-origin: the one
// who made the window said where it belongs (the coordinator's report, 2026-11-22).
func TestOriginTagBeatsASavedRecordForAnAbsentName(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		ghostWorld(t, h, m)
		origin, active := m.tileByID(h.windows[2]), m.tileByID(h.windows[0])
		w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "ghost")
		h.must(t, "set-option", "-w", "-t", w, "@tw-origin", origin.ID)
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		besideOnly(t, m, right, w, origin, active)
		// The stale record is spent: a later save keeps the new place, and the old
		// spot does not come back for the next window of that name.
		if e := m.saveLayout(); e != nil {
			t.Fatal(e)
		}
		for _, r := range m.layout.records {
			if r.name == "ghost" && r.window.Geometry.Position == staleSpot {
				t.Fatalf("the stale record for %q survived the tagged window", r.name)
			}
		}
	})
}

// Without a tag the saved place still holds.
func TestUntaggedWindowStillTakesItsSavedRecord(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		ghostWorld(t, h, m)
		w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "ghost")
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		if got := m.tileByID(w).Layout.Geometry.Position; got != staleSpot {
			t.Fatalf("untagged ghost at %v, want its saved %v", got, staleSpot)
		}
	})
}

// A tag that names nothing usable gives no place, so the saved record applies.
func TestUnusableOriginTagLeavesTheSavedRecordInForce(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		ghostWorld(t, h, m)
		w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "ghost")
		h.must(t, "set-option", "-w", "-t", w, "@tw-origin", "@9999")
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		if got := m.tileByID(w).Layout.Geometry.Position; got != staleSpot {
			t.Fatalf("ghost with a dead tag at %v, want its saved %v", got, staleSpot)
		}
	})
}

// A window read before its tag takes its saved place; the tag that follows within
// three seconds moves it beside the origin, if Bob has not touched the card.
func TestLateOriginTagMovesARestoredCard(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		ghostWorld(t, h, m)
		advance := lateWorld(t, h, m)
		origin, active := m.tileByID(h.windows[2]), m.tileByID(h.windows[0])
		w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "ghost")
		advance(time.Second) // read without a tag: the saved place
		if got := m.tileByID(w).Layout.Geometry.Position; got != staleSpot {
			t.Fatalf("untagged ghost at %v, want its saved %v", got, staleSpot)
		}
		h.must(t, "set-option", "-w", "-t", w, "@tw-origin", origin.ID)
		advance(time.Second)
		besideOnly(t, m, right, w, origin, active)
	})
}

// Bob's touch, or three seconds, leave a restored card where it is.
func TestLateOriginTagLeavesATouchedOrOldRestoredCardAlone(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		ghostWorld(t, h, m)
		advance := lateWorld(t, h, m)
		origin := m.tileByID(h.windows[2])
		w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "ghost")
		advance(500 * time.Millisecond)
		m.tileByID(w).Layout.Geometry.Position.X += 3
		want := m.tileByID(w).Layout.Geometry
		h.must(t, "set-option", "-w", "-t", w, "@tw-origin", origin.ID)
		advance(500 * time.Millisecond)
		if got := m.tileByID(w).Layout.Geometry; got != want {
			t.Fatalf("a card Bob moved went from %+v to %+v", want, got)
		}
		// An old one: kill it, bring it back, wait out the window before tagging.
		h.must(t, "kill-window", "-t", w)
		advance(time.Second)
		old := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "ghost")
		advance(time.Second)
		advance(3 * time.Second)
		h.must(t, "set-option", "-w", "-t", old, "@tw-origin", origin.ID)
		advance(time.Second)
		if got := m.tileByID(old).Layout.Geometry.Position; got != want.Position {
			t.Fatalf("a card older than three seconds moved to %v", got)
		}
	})
}

// A window that appears carrying @tw-place for a mapped card is placed beside it and
// claims the layout's record for its name, as an @tw-origin window does: a stale record
// (here a window Bob took off the map, then killed) must not hide the new window. `c`
// writes @tw-place, and the default name of its windows repeats (review M2, 2026-11-26).
func TestPlaceTagClaimsAStaleOffMapRecord(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		m.layout, _ = loadLayout(t.TempDir())
		gone := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "dup")
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		m.setMapped(gone, false)
		h.must(t, "kill-window", "-t", h.c.Session+":"+gone)
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		beside := m.tileByID(h.windows[2])
		w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "dup")
		h.must(t, "set-option", "-w", "-t", w, "@tw-place", "right-of:"+beside.ID)
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		got := m.tileByID(w)
		if got == nil || got.Layout.OffMap {
			t.Fatalf("the new window's card %v is off the map: it took the stale record", got != nil)
		}
		if x := got.Layout.Geometry.Position.X; x != right(beside) {
			t.Errorf("the new card is at x=%d, want right of %s (x=%d)", x, beside.ID, right(beside))
		}
		if e := m.saveLayout(); e != nil {
			t.Fatal(e)
		}
		for _, r := range m.layout.records {
			if r.name == "dup" && r.window.OffMap {
				t.Errorf("the stale off-map record for %q survived the new window", r.name)
			}
		}
	})
}
