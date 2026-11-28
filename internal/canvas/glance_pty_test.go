package canvas

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// screenRows is every row of the emulated screen as text, trailing space cut.
func (s *screen) screenRows() []string {
	s.sync()
	var out []string
	for y := 0; y < s.emu.Height(); y++ {
		row, _ := s.rowText(y)
		out = append(out, strings.TrimRight(row, " "))
	}
	return out
}

// Glance on the real map: options set on a pane of a real tmux server reach the card
// through the one list-panes the map already runs, at near (live view off), mid and
// near with the live view on; and the map never changes a window's size. With
// TW_GLANCE_CAPTURE_DIR set the screens are saved there, one file a zoom (the stitch's
// captures for Bob's tour).
func TestGlanceOnTheRealMap(t *testing.T) {
	h := newHarness(t)
	panes3 := strings.Fields(h.must(t, "list-panes", "-t", h.c.Session+":"+h.windows[3], "-F", "#{pane_id}"))
	if len(panes3) < 2 {
		t.Fatalf("windows[3] has panes %v", panes3)
	}
	h.must(t, "set-option", "-p", "-t", panes3[0], "@tw-glance-far", tourFar)
	h.must(t, "set-option", "-p", "-t", panes3[0], "@tw-glance-mid", tourMid)
	sizes := h.paneSizes(t)
	h.launch(t)
	s := h.newScreen()
	h.terminal.Write([]byte("3")) // select window 3's card, centred
	capture := func(name string) {
		t.Helper()
		if dir := os.Getenv("TW_GLANCE_CAPTURE_DIR"); dir != "" {
			os.MkdirAll(dir, 0o755)
			if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(strings.Join(s.screenRows(), "\n")+"\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
	}
	eventually(t, "the badge line at near", func() bool { s.sync(); _, _, ok := s.find("loom ◐2 ●1 ‖1"); return ok })
	eventually(t, "the list at near", func() bool { s.sync(); _, _, ok := s.find("◐ tour-polish"); return ok })
	capture("near-live-off")
	// Zoom out: the rungs 75, 60, 50 and 40 per cent.
	for _, z := range []string{"75", "60", "50", "40"} {
		h.terminal.Write([]byte("-"))
		eventually(t, "zoom "+z+"%", func() bool { s.sync(); _, _, ok := s.findBar(z + "%"); return ok })
		s.sync()
		capture("mid-" + z)
		if z == "75" {
			if _, _, ok := s.find("loom ◐2 ●1 ‖1"); !ok {
				t.Errorf("no badge line at 75%%:\n%s", strings.Join(s.screenRows(), "\n"))
			}
			if _, _, ok := s.find("tour-polish"); !ok {
				t.Errorf("no list at 75%%:\n%s", strings.Join(s.screenRows(), "\n"))
			}
		}
	}
	// Near with the live view on: the badge line heads the screen.
	h.terminal.Write([]byte("0"))
	eventually(t, "100%", func() bool { s.sync(); _, _, ok := s.findBar("100%"); return ok })
	h.paletteChoose(t, s, "Live near view")
	eventually(t, "live on: the list is gone, the badge line stays", func() bool {
		s.sync()
		_, _, head := s.find("loom ◐2 ●1 ‖1")
		_, _, list := s.find("◐ tour-polish")
		return head && !list
	})
	capture("near-live-on")
	if got := h.paneSizes(t); got != sizes {
		t.Errorf("window sizes changed:\n%s\nwas:\n%s", got, sizes)
	}
}

// Glance on far cards, on the real map (glance-on-far-cards): a window's panes carry
// options set on a real tmux server, and the card at 33, 25 and 20 per cent draws the
// bands: one glance pane, two, and one beside an agent. With TW_GLANCE_CAPTURE_DIR set
// the screens are saved there, one file a card and zoom ("far-33-one.txt").
func TestGlanceOnFarCardsOnTheRealMap(t *testing.T) {
	h := newHarness(t)
	ps := strings.Fields(h.must(t, "list-panes", "-t", h.c.Session+":"+h.windows[3], "-F", "#{pane_id}"))
	if len(ps) < 2 {
		t.Fatalf("windows[3] has panes %v", ps)
	}
	set := func(pane, opt, val string) {
		t.Helper()
		if val == "" {
			h.must(t, "set-option", "-pu", "-t", pane, opt)
			return
		}
		h.must(t, "set-option", "-p", "-t", pane, opt, val)
	}
	const (
		mootFar = ":moot;ok:● 2;quiet:●? 1"
		mootMid = "ok:● ai-kit · run glance;ok:● coordinator · waiting;quiet:● tireless-watcher · 3d"
	)
	cases := []struct {
		name  string
		apply func()
	}{
		{"one", func() {
			set(ps[0], "@tw-glance-far", tourFar)
			set(ps[0], "@tw-glance-mid", tourMid)
		}},
		{"two", func() {
			set(ps[1], "@tw-glance-far", mootFar)
			set(ps[1], "@tw-glance-mid", mootMid)
		}},
		{"agent", func() {
			set(ps[1], "@tw-glance-far", "")
			set(ps[1], "@tw-glance-mid", "")
			set(ps[1], "@tw_status", "work")
			set(ps[1], "@tw_status_text", "claude working")
		}},
	}
	sizes := h.paneSizes(t)
	h.launch(t)
	s := h.newScreen()
	h.terminal.Write([]byte("3"))
	eventually(t, "card 3 selected", func() bool { s.sync(); _, _, ok := s.findBar("100%"); return ok })
	capture := func(name string) {
		t.Helper()
		if dir := os.Getenv("TW_GLANCE_CAPTURE_DIR"); dir != "" {
			os.MkdirAll(dir, 0o755)
			if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(strings.Join(s.screenRows(), "\n")+"\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
	}
	// One press of "-" a rung, each waited for before the next (a burst of keys can merge).
	rungs := []string{"75", "60", "50", "40", "33", "25", "20"}
	at := 0
	zoomTo := func(z string) {
		t.Helper()
		for at < len(rungs) && rungs[at] != z {
			h.terminal.Write([]byte("-"))
			at++
			r := rungs[at-1]
			eventually(t, "zoom "+r+"%", func() bool { s.sync(); _, _, ok := s.findBar(r + "%"); return ok })
		}
		if at < len(rungs) {
			h.terminal.Write([]byte("-"))
			at++
			eventually(t, "zoom "+z+"%", func() bool { s.sync(); _, _, ok := s.findBar(z + "%"); return ok })
		}
	}
	for _, z := range []string{"33", "25", "20"} {
		zoomTo(z)
		for _, c := range cases {
			c.apply()
			// What each case must show, where the card has the room (at 20% it has two body
			// rows: the headline and the badge line, or the badge line and a list row).
			want := map[string]string{"one": "loom ◐2", "two": "moot ●2", "agent": "claude"}[c.name]
			if z == "20" && c.name != "agent" {
				want = "loom"
			}
			eventually(t, c.name+" at "+z+"%: "+want, func() bool {
				s.sync()
				_, _, ok := s.find(want)
				_, _, agent := s.find("claude") // the agent's status clears a read after it is unset
				return ok && (agent == (c.name == "agent"))
			})
			s.sync()
			capture("far-" + z + "-" + c.name)
			if _, _, ok := s.find("loom ◐2"); c.name == "agent" && z != "20" && !ok {
				t.Errorf("%s%%: the glance pane's badge line is missing beside the agent:\n%s", z, strings.Join(s.screenRows(), "\n"))
			}
		}
		// Back to the one-pane case for the next zoom.
		set(ps[1], "@tw_status", "")
		set(ps[1], "@tw_status_text", "")
	}
	if got := h.paneSizes(t); got != sizes {
		t.Errorf("window sizes changed:\n%s\nwas:\n%s", got, sizes)
	}
}
