package canvas

import (
	"strings"
	"testing"
	"time"
)

// Zoom against a real tmux server: cards go far below the minimum and mid above
// it, and no window changes size or identity at any zoom.
func TestZoomEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	s := h.newScreen()
	native := h.geometry(t)
	barHas := func(sub string) bool {
		s.sync()
		row, _ := s.rowText(0)
		return strings.Contains(row, sub)
	}
	clickBar := func(sub string) {
		t.Helper()
		var x int
		eventually(t, "bar item "+sub, func() bool { var ok bool; x, _, ok = s.findBar(sub); return ok })
		h.click(x, 0)
		time.Sleep(60 * time.Millisecond)
	}
	eventually(t, "five titles", func() bool {
		for _, w := range h.windows {
			if _, _, ok := s.findTitle(w); !ok {
				return false
			}
		}
		return true
	})
	// At 100% a card is mid: its panes show as boxes (the harness windows run cat,
	// sleep and a shell loop: the box border glyphs are on screen).
	if _, _, ok := s.find("╭"); !ok {
		t.Fatal("no pane boxes at 100%")
	}

	// Zoom out with the bar's −: 57x16 at 33% is 18x5, below 20x6, so far.
	for i := 0; i < 5; i++ {
		clickBar("−")
	}
	eventually(t, "zoomed out to 33%", func() bool { return barHas("33%") })
	eventually(t, "far cards have no pane boxes", func() bool { s.sync(); _, _, ok := s.find("╭"); return !ok })
	eventually(t, "windows labelled", func() bool {
		for _, w := range h.windows {
			if _, _, ok := s.find(w); !ok {
				return false
			}
		}
		return true
	})
	if got := h.geometry(t); got != native {
		t.Fatalf("zooming out changed the windows:\n%s\nwas:\n%s", got, native)
	}

	// The readout resets to 100%: pane boxes return; no window changed.
	clickBar("33%")
	eventually(t, "pane boxes return above the minimum", func() bool { s.sync(); _, _, ok := s.find("╭"); return ok })
	if got := h.geometry(t); got != native {
		t.Fatalf("zooming back changed the windows:\n%s\nwas:\n%s", got, native)
	}

	// Scroll over empty canvas zooms about the pointer.
	h.sgr(64, 100, 52, false)
	eventually(t, "wheel up zooms in", func() bool { return barHas("125%") })
	time.Sleep(150 * time.Millisecond)
	h.sgr(65, 100, 52, false) // and back out about the same point
	eventually(t, "wheel down zooms out", func() bool { return barHas("100%") })

	h.quit()
	h.eventuallyDiagnosed(t, "clean exit", func() bool { return h.host() == "" && h.leftovers() == "" })
	if h.identity() != h.identities {
		t.Fatal("identity changed")
	}
	if got := h.geometry(t); got != native {
		t.Fatalf("the map changed the windows by the time it quit:\n%s\nwas:\n%s", got, native)
	}
}

// A bell survives its card going far and coming back (zooming out to a rectangle
// and in again).
func TestBellSurvivesZoomingFarAndBack(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	s := h.newScreen()
	// A detached birth is placed to the right of the active source window;
	// choose the bottom-middle tile so the new live tile is on screen.
	h.must(t, "select-window", "-t", h.c.Session+":"+h.windows[4])
	w := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "ringer", "sleep 2; printf '\\a'; exec sh")
	eventually(t, "ringer card", func() bool { _, _, ok := s.findTitle(w); return ok })
	wantKind(t, s, w, KindBell, 12*time.Second)
	var x int
	eventually(t, "minus item", func() bool { var ok bool; x, _, ok = s.findBar("−"); return ok })
	for i := 0; i < 5; i++ {
		h.click(x, 0)
		time.Sleep(60 * time.Millisecond)
	}
	eventually(t, "far", func() bool { _, _, ok := s.findBar("33%"); return ok })
	var rx int
	eventually(t, "readout", func() bool { var ok bool; rx, _, ok = s.findBar("33%"); return ok })
	h.click(rx, 0)
	eventually(t, "mid again", func() bool { _, _, ok := s.findBar("100%"); return ok })
	time.Sleep(2500 * time.Millisecond)
	wantKind(t, s, w, KindBell, 4*time.Second)
	h.quit()
	h.eventuallyDiagnosed(t, "clean exit", func() bool { return h.host() == "" && h.leftovers() == "" })
}
