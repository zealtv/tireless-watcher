package canvas

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// clientRows is every tmux client: name and session, in the order tmux lists them.
func (h *harness) clientRows(t *testing.T) string {
	t.Helper()
	return h.must(t, "list-clients", "-F", "#{client_name} #{client_pid} #{session_name}")
}

// paneSizes is every source window's and pane's size and place, without the process
// IDs h.geometry also lists (these tests respawn a pane).
func (h *harness) paneSizes(t *testing.T) string {
	t.Helper()
	return h.must(t, "list-panes", "-s", "-t", h.c.Session, "-F", "#{window_id} #{window_width}x#{window_height} #{pane_id} #{pane_width}x#{pane_height}@#{pane_left},#{pane_top}")
}

// bells is every source window's bell flag.
func (h *harness) bells(t *testing.T) string {
	t.Helper()
	return h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id} bell=#{window_bell_flag} activity=#{window_activity_flag}")
}

// The live near view on the real map: the toggle shows each near pane's screen in
// the program's colours, a busy window several times a second, the program's own
// frame included, every pane of a split; it adds no tmux client, session or window,
// and changes no window's size and no bell flag; the setting survives a restart; off,
// the near card draws as mid (no pane output), again with nothing changed in tmux.
func TestLiveNearOnTheRealMap(t *testing.T) {
	h := newHarness(t)
	const framed = "│ LIVE-FRAME │"
	// windows[3] is split: both panes get a coloured marker. windows[2] counts.
	panes3 := strings.Fields(h.must(t, "list-panes", "-t", h.c.Session+":"+h.windows[3], "-F", "#{pane_id}"))
	if len(panes3) < 2 {
		t.Fatalf("windows[3] has panes %v", panes3)
	}
	h.must(t, "respawn-pane", "-k", "-t", panes3[0], "printf '\\033[31mRED-LIVE\\033[0m\\n│ LIVE-FRAME │\\n'; sleep 10000")
	h.must(t, "respawn-pane", "-k", "-t", panes3[1], "printf '\\033[1;34mSECOND-PANE-LIVE\\033[0m\\n'; sleep 10000")
	h.must(t, "respawn-pane", "-k", "-t", h.c.Session+":"+h.windows[2], "i=0; while :; do i=$((i+1)); printf 'TICK-%05d\\n' $i; sleep 0.1; done")
	h.launch(t)
	s := h.newScreen()
	eventually(t, "mid-style near card with the option off", func() bool { _, _, ok := s.find("sleep"); return ok })
	time.Sleep(2500 * time.Millisecond) // time enough for a capture to draw, were one made
	for _, out := range []string{"RED-LIVE", "SECOND-PANE-LIVE", framed} {
		if _, _, ok := s.find(out); ok {
			t.Fatalf("a near card with the option off shows pane output %q", out)
		}
	}
	clients, sizes, bells := h.clientRows(t), h.paneSizes(t), h.bells(t)

	h.paletteChoose(t, s, "Live near view")
	eventually(t, "the live screen with the program's frame", func() bool { _, _, ok := s.find(framed); return ok })
	eventually(t, "the second pane of the split", func() bool { _, _, ok := s.find("SECOND-PANE-LIVE"); return ok })
	// Colour: the R of RED-LIVE is red, the second pane's text bold blue.
	x, y, _ := s.find("RED-LIVE")
	if c := s.emu.CellAt(x, y); c == nil || c.Style.Fg == nil {
		t.Errorf("RED-LIVE has no colour: %+v", c)
	} else if r, g, b, _ := c.Style.Fg.RGBA(); r>>8 < 128 || g>>8 > 100 || b>>8 > 100 {
		t.Errorf("RED-LIVE is not red: %d,%d,%d", r>>8, g>>8, b>>8)
	}
	// About four updates a second for a busy window: the newest counter on screen
	// takes several different values in two and a half seconds (one capture a second
	// would show two or three).
	tick := regexp.MustCompile(`TICK-(\d{5})`)
	newest := map[string]bool{}
	for end := time.Now().Add(2500 * time.Millisecond); time.Now().Before(end); time.Sleep(40 * time.Millisecond) {
		s.sync()
		top := ""
		for y := 1; y < s.emu.Height(); y++ {
			row, _ := s.rowText(y)
			for _, m := range tick.FindAllStringSubmatch(row, -1) {
				if m[1] > top {
					top = m[1]
				}
			}
		}
		if top != "" {
			newest[top] = true
		}
	}
	if len(newest) < 6 {
		t.Errorf("a busy window's newest line took %d values in 2.5 s, want about ten (four updates a second)", len(newest))
	}
	// Nothing was attached or touched.
	if got := h.clientRows(t); got != clients {
		t.Errorf("tmux clients changed:\n%s\nwas:\n%s", got, clients)
	}
	if got := h.paneSizes(t); got != sizes {
		t.Errorf("window sizes changed:\n%s\nwas:\n%s", got, sizes)
	}
	if got := h.bells(t); got != bells {
		t.Errorf("bell or activity flags changed:\n%s\nwas:\n%s", got, bells)
	}
	if names := h.must(t, "list-sessions", "-F", "#{session_name}"); strings.Contains(names, "tw-view-") {
		t.Errorf("a view session exists: %s", names)
	}

	// Off: the card draws as mid again, and tmux is as it was.
	h.paletteChoose(t, s, "Live near view")
	eventually(t, "mid-style card back", func() bool {
		_, _, framedOn := s.find(framed)
		_, _, red := s.find("RED-LIVE")
		_, _, head := s.find("sleep")
		return head && !red && !framedOn
	})
	if got := h.clientRows(t); got != clients {
		t.Errorf("tmux clients changed after toggling off:\n%s\nwas:\n%s", got, clients)
	}
	if got := h.paneSizes(t); got != sizes {
		t.Errorf("window sizes changed after toggling off:\n%s\nwas:\n%s", got, sizes)
	}

	// On, then quit and start again: the setting was remembered.
	h.paletteChoose(t, s, "Live near view")
	eventually(t, "live again", func() bool { _, _, ok := s.find(framed); return ok })
	h.quit()
	h.eventuallyDiagnosed(t, "clean exit", func() bool { return h.host() == "" })
	if e := Launch(h.c, h.state, h.helper); e != nil {
		t.Fatal(e)
	}
	eventually(t, "map host", func() bool { return h.host() != "" })
	h.dismissHelp(t)
	s = h.newScreen()
	eventually(t, "live after a restart", func() bool { _, _, ok := s.find(framed); return ok })
	h.quit()
	h.eventuallyDiagnosed(t, "clean exit", func() bool { return h.host() == "" })
	if got := h.paneSizes(t); got != sizes {
		t.Errorf("window sizes changed by the end:\n%s\nwas:\n%s", got, sizes)
	}
}
