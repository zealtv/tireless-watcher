package canvas

import (
	"strings"
	"testing"
	"time"
)

// selectedWindow is the card the screen draws selected, or "".
func (s *screen) selectedWindow(windows []string) string {
	for _, w := range windows {
		if _, g, _, ok := s.looks(w); ok && g == frameSelected.v {
			return w
		}
	}
	return ""
}

// The keys end to end, through the outer terminal's pty into the real map: Tab and
// the arrows select (and Bob's own session follows), Enter enters natively with
// nothing reaching any program, and the / filter enters its first match. Every key
// travels as the terminal sends it.
func TestKeyboardNavigationEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	s := h.newScreen()
	before := h.keysFile()

	h.terminal.Write([]byte("\t"))
	var first string
	eventually(t, "Tab selects a card", func() bool { first = s.selectedWindow(h.windows); return first != "" })
	eventually(t, "Bob's session follows the selection", func() bool {
		return h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}") == first
	})

	h.terminal.Write([]byte("\t"))
	var second string
	eventually(t, "Tab again moves on", func() bool { second = s.selectedWindow(h.windows); return second != "" && second != first })
	h.terminal.Write([]byte("\x1b[Z")) // Shift+Tab
	eventually(t, "Shift+Tab goes back", func() bool { return s.selectedWindow(h.windows) == first })

	// An arrow, then its hjkl twin, from the same card, land on the same neighbour.
	h.terminal.Write([]byte("\x1b[C")) // →
	var right string
	eventually(t, "right arrow moves", func() bool { right = s.selectedWindow(h.windows); return right != "" && right != first })
	h.terminal.Write([]byte("\x1b[D"))
	eventually(t, "left arrow returns", func() bool { return s.selectedWindow(h.windows) == first })
	h.terminal.Write([]byte("l"))
	eventually(t, "l matches the right arrow", func() bool { return s.selectedWindow(h.windows) == right })

	h.terminal.Write([]byte("\r"))
	eventually(t, "Enter entered native tmux at once", func() bool {
		sid, w, err := h.c.clientLocation()
		return err == nil && sid == h.c.Session && w == right
	})
	if delta := strings.TrimPrefix(h.keysFile(), before); delta != "" {
		t.Fatalf("a key reached a program: %q", delta)
	}

	// Back to the map, then filter by a window's name and enter its first match.
	if err := Launch(h.c, h.state, h.helper); err != nil {
		t.Fatal(err)
	}
	eventually(t, "back on the map", func() bool { sid, _, err := h.c.clientLocation(); return err == nil && sid == h.hostSession() })
	target := h.windows[len(h.windows)-1]
	name := h.must(t, "display-message", "-p", "-t", h.c.Session+":"+target, "#{window_name}")
	time.Sleep(300 * time.Millisecond)
	h.terminal.Write([]byte("/"))
	eventually(t, "the filter input shows in the bar", func() bool { _, _, ok := s.findBar("/▏"); return ok })
	h.terminal.Write([]byte(name))
	eventually(t, "the input holds the name", func() bool { _, _, ok := s.findBar("/" + name + "▏"); return ok })
	h.terminal.Write([]byte("\r"))
	eventually(t, "Enter entered the first match", func() bool {
		sid, w, err := h.c.clientLocation()
		return err == nil && sid == h.c.Session && w == target
	})
	if delta := strings.TrimPrefix(h.keysFile(), before); delta != "" {
		t.Fatalf("the filter's keys reached a program: %q", delta)
	}

	if err := Launch(h.c, h.state, h.helper); err != nil {
		t.Fatal(err)
	}
	eventually(t, "return for cleanup", func() bool { sid, _, err := h.c.clientLocation(); return err == nil && sid == h.hostSession() })
	h.quit()
	h.eventuallyDiagnosed(t, "cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
}
