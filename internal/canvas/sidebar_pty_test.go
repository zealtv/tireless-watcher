package canvas

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The sidebar against a real tmux server, through the outer terminal's pty into the real
// map: s and the bar's ◧ open and close it, its rows list the windows in index order, a
// click on a row Fills that window and selects it (Bob's session follows), the wheel over
// it zooms nothing, and no window changes size. Each input goes only once the screen
// shows the one before took effect (glean:wait-for-each-keys-effect-in-pty-tests).
func TestSidebarEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	s := h.newScreen()
	native := h.geometry(t)
	eventually(t, "five titles", func() bool {
		for _, w := range h.windows {
			if _, _, ok := s.findTitle(w); !ok {
				return false
			}
		}
		return true
	})
	open := func() bool { s.sync(); return s.char(sidebarDefaultWidth-1, 3) == "│" }
	if open() {
		t.Fatal("the sidebar starts open with no saved layout")
	}
	readout := func(sub string) bool { s.sync(); row, _ := s.rowText(0); return strings.Contains(row, sub) }

	h.terminal.Write([]byte("s"))
	eventually(t, "s opens the sidebar", open)
	eventually(t, "its rows list the windows in order", func() bool {
		s.sync()
		for i := 1; i < 5; i++ { // the fixture's windows are indexed 0 to 4; 1 to 4 are named varied-<i>
			row, _ := s.rowText(1 + 2*i)
			if !strings.Contains(row, fmt.Sprintf("varied-%d", i)) {
				return false
			}
		}
		return true
	})
	// Cards are drawn right of the divider, not under it.
	for _, w := range h.windows {
		eventually(t, "card of "+w+" off the sidebar", func() bool {
			x, _, ok := s.findTitle(w)
			return !ok || x >= sidebarDefaultWidth // a card panned out of view is no failure
		})
	}

	// A click on the second window's row selects it and Fills it.
	h.click(4, 3)
	eventually(t, "the row's window is selected", func() bool { return s.selectedWindow(h.windows) == h.windows[1] })
	eventually(t, "Bob's session follows the click", func() bool {
		return h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}") == h.windows[1]
	})
	eventually(t, "Fill is lit on the bar", func() bool {
		s.sync()
		x, _, ok := s.findBar("Fill")
		return ok && !strings.Contains(s.char(x, 0), " ") && !readout("100%")
	})
	eventually(t, "the row is highlighted, with no marker", func() bool {
		s.sync()
		row, _ := s.rowText(3)
		hi, plain := s.emu.CellAt(0, 3), s.emu.CellAt(0, 1)
		return strings.HasPrefix(row, "varied-1") && hi != nil && hi.Style.Bg != nil && (plain == nil || plain.Style.Bg == nil)
	})

	// The wheel over the sidebar zooms nothing.
	zoom := func() string {
		s.sync()
		row, _ := s.rowText(0)
		i := strings.Index(row, "%")
		if i < 4 {
			return ""
		}
		return row[strings.LastIndex(row[:i], " ")+1 : i+1]
	}
	before := zoom()
	if before == "" || before == "100%" {
		t.Fatalf("Fill left the readout %q", before)
	}
	h.sgr(64, 4, 5, false)
	time.Sleep(250 * time.Millisecond)
	if after := zoom(); after != before {
		t.Fatalf("the wheel over the sidebar zoomed: %s → %s", before, after)
	}

	// The bar's ◧ closes it, then opens it again.
	x, _, ok := s.findBar("◧")
	if !ok {
		t.Fatal("no ◧ button")
	}
	h.click(x, 0)
	eventually(t, "◧ closes the sidebar", func() bool { return !open() })
	h.click(x, 0)
	eventually(t, "◧ opens it again", open)
	h.terminal.Write([]byte("s"))
	eventually(t, "s closes it", func() bool { return !open() })

	if got := h.geometry(t); got != native {
		t.Fatalf("the sidebar changed the windows:\n%s\nwas:\n%s", got, native)
	}
}
