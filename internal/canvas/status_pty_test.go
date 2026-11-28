package canvas

import (
	"image/color"
	"strings"
	"testing"
	"time"
)

// These tests run the real map against a private tmux server and read the
// result off the emulated screen: the colour of each tile's border and the words
// in its title bar. Every state is produced by a real window.

// hueIs says a colour read off the screen is want, or want dimmed (a tile that is
// not selected is dimmed while another tile is).
func hueIs(got, want color.Color) bool {
	return sameColour(got, want) || sameColour(got, dimColour(want))
}

func sameColour(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == b
	}
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	return ar == br && ag == bg && ab == bb
}

// looks reads a tile off the screen: its left border cell's colour and glyph on
// the title row, and the title row's text.
func (s *screen) looks(window string) (hue color.Color, glyph, title string, ok bool) {
	x, y, found := s.findTitle(window)
	if !found || x < 1 {
		return nil, "", "", false
	}
	s.sync()
	c := s.emu.CellAt(x-1, y)
	if c == nil {
		return nil, "", "", false
	}
	row, _ := s.rowText(y)
	return c.Style.Fg, c.Content, row, true
}

// wantKind waits until the tile's border has the colour of kind k and, for a
// status kind, its title bar shows the kind's mark (active and quiet have none).
func wantKind(t *testing.T, s *screen, window string, k Kind, within time.Duration) {
	t.Helper()
	want := colourOf(Looks[k].Fill)
	end := time.Now().Add(within)
	var hue color.Color
	var title string
	for time.Now().Before(end) {
		var ok bool
		if hue, _, title, ok = s.looks(window); ok && hueIs(hue, want) && strings.Contains(title, markFor(k)) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s never showed kind %v (colour %v, label %q); last border colour %v, title row %q", window, k, Looks[k].Fill, Looks[k].Label, hue, strings.TrimSpace(title))
}

// notKind waits until the tile stops showing kind k.
func notKind(t *testing.T, s *screen, window string, k Kind, within time.Duration) {
	t.Helper()
	want := colourOf(Looks[k].Fill)
	end := time.Now().Add(within)
	for time.Now().Before(end) {
		if hue, _, _, ok := s.looks(window); ok && !hueIs(hue, want) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s still shows kind %v after %v", window, k, within)
}

func (h *harness) launchSilence(t *testing.T, silence time.Duration, viewers int) {
	t.Helper()
	if e := LaunchWith(h.c, h.state, h.helper, silence); e != nil {
		t.Fatal(e)
	}
	h.dismissHelp(t)
}

func TestEveryStateEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.launchSilence(t, 3*time.Second, 5)
	s := h.newScreen()
	// The harness's windows: @0 idle and selected, two that stream, two idle.
	// Added now, with the map running: one that rings the bell, one whose pane dies.
	// A detached birth is placed to the right of the active source window;
	// choose the bottom-middle tile so the new live tile is on screen.
	h.must(t, "select-window", "-t", h.c.Session+":"+h.windows[4])
	ringer := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "ringer", "sleep 2; printf '\\a'; exec sh")
	eventually(t, "ringer landed", func() bool { _, _, ok := s.findTitle(ringer); return ok })
	dier := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "dier", "sleep 2; exit 3")
	// The seventh card sits below the fold of the 187x53 terminal.
	const within = 12 * time.Second

	// Pane died, bell, output while unviewed, silent: one real window each.
	wantKind(t, s, ringer, KindBell, within)
	wantKind(t, s, h.windows[1], KindActive, within) // streams a line every 100 ms
	wantKind(t, s, h.windows[3], KindSilent, within)

	// Nothing is selected to begin with. Click the first window's content: it is
	// selected (heavy double frame), and silent together keeps the quiet hue.
	h.clickContent(t, s, h.windows[0])
	eventually(t, "selected tile has the heavy frame", func() bool {
		_, glyph, _, _ := s.looks(h.windows[0])
		return glyph == frameSelected.v
	})
	wantKind(t, s, h.windows[0], KindSilent, within)

	// The seventh tile sits in a third row below the screen: pan down to it by
	// dragging empty canvas, and back. (The top bar's count, below, shows it even
	// while it is out of view.)
	rx, ry := s.title(t, ringer)
	h.dragTo(100, 52, 100, 40, true)
	wantKind(t, s, dier, KindDead, within)
	h.dragTo(100, 40, 100, 52, true)
	eventually(t, "panned back", func() bool { x, y, ok := s.findTitle(ringer); return ok && x+1 == rx && y == ry })

	// The top bar counts what is wrong, as marks with numbers, for tiles off
	// screen too.
	eventually(t, "counts in the top bar", func() bool {
		s.sync()
		row, _ := s.rowText(0)
		return strings.Contains(row, "💀1 🔔1")
	})

	// Looking at the bell tile acknowledges it: select it by clicking.
	h.clickContent(t, s, ringer)
	notKind(t, s, ringer, KindBell, 4*time.Second)
	_, glyph, _, _ := s.looks(ringer)
	if glyph != frameSelected.v {
		t.Errorf("selected tile's side is %q, want %q", glyph, frameSelected.v)
	}
	// Selecting nothing keeps it acknowledged: no new ring came.
	h.click(100, 52)
	time.Sleep(2500 * time.Millisecond)
	if hue, _, _, _ := s.looks(ringer); hueIs(hue, colourOf(Looks[KindBell].Fill)) {
		t.Fatal("bell came back without a new ring")
	}
	// Selecting another card moves the source session's current window off the
	// ringer; a new ring then raises the bell again.
	h.clickContent(t, s, h.windows[1])
	h.must(t, "send-keys", "-t", h.c.Session+":"+ringer, "printf '\\a'", "Enter")
	wantKind(t, s, ringer, KindBell, within)
	// Showing the window in tmux itself is what tmux counts as viewing: the flag clears.
	h.must(t, "switch-client", "-c", h.c.Client, "-t", h.c.Session+":"+ringer)
	eventually(t, "tmux shows the ringer", func() bool { cur, e := h.c.Validate(); return e == nil && cur == ringer })
	eventually(t, "tmux flag cleared", func() bool {
		return h.must(t, "display-message", "-p", "-t", h.c.Session+":"+ringer, "#{window_bell_flag}") == "0"
	})
	if e := Launch(h.c, h.state, h.helper); e != nil {
		t.Fatal(e)
	}
	eventually(t, "back on the map", func() bool { cur, e := h.c.Validate(); return e == nil && cur == h.host() })
	notKind(t, s, ringer, KindBell, 4*time.Second)

	// Nothing here set a monitor option on any window, and none is set now.
	for _, w := range append(h.windows, ringer, dier) {
		for _, o := range []string{"monitor-activity", "monitor-bell", "monitor-silence"} {
			if got := h.must(t, "show-options", "-w", "-t", w, o); got != "" {
				t.Errorf("%s: %s", w, got)
			}
		}
	}
	h.quit()
	eventually(t, "map gone", func() bool { return h.host() == "" && h.leftovers() == "" })
	if h.identity() != h.identities {
		t.Fatal("originals changed")
	}
}

// NO_COLOR still preserves marks and frame shapes in the real rendered map.
func TestNoColourStatusEndToEnd(t *testing.T) {
	h := newHarnessColour(t, false)
	w := h.windows[3]
	h.must(t, "set-option", "-w", "-t", w, "@tw_status", "wait")
	h.launch(t)
	s := h.newScreen()
	eventually(t, "uncoloured wait mark", func() bool {
		hue, glyph, title, ok := s.looks(w)
		return ok && hue == nil && glyph == framePlain.v && strings.Contains(title, "⏳")
	})
	h.quit()
	eventually(t, "no-colour cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
}
