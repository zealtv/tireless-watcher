package canvas

import (
	"strings"
	"testing"
)

// Bob, 2026-11-21: "An exiting pane should automatically close the pane. And then
// exiting the last pane should close the window." Panes that exit on their own (the
// shells are told to, through tmux, as the program itself would) close, then the
// window and its card go, with nothing in the product holding a dead pane open
// through remain-on-exit.
func TestExitClosesPaneThenWindowAndCard(t *testing.T) {
	h := newHarness(t)
	// The shared harness turns remain-on-exit on for its own diagnostics; Bob's tmux
	// has it off, and this test must meet tmux's default.
	h.must(t, "set-option", "-g", "remain-on-exit", "off")
	// varied-3 holds a pane and a split; make both ordinary shells.
	shells := h.windows[3]
	panes := strings.Fields(h.must(t, "list-panes", "-t", h.c.Session+":"+shells, "-F", "#{pane_id}"))
	if len(panes) != 2 {
		t.Fatalf("fixture window has %d panes", len(panes))
	}
	for _, p := range panes {
		h.must(t, "respawn-pane", "-k", "-t", p, "/bin/sh")
	}
	h.identities = h.identity()
	h.launch(t)
	s := h.newScreen()
	eventually(t, "shell card title", func() bool { _, _, ok := s.findTitle(shells); return ok })

	paneList := func() []string {
		out, _ := h.c.Server.Run("list-panes", "-t", h.c.Session+":"+shells, "-F", "#{pane_id}")
		return strings.Fields(out)
	}
	windowExists := func() bool {
		out, _ := h.c.Server.Run("list-windows", "-t", h.c.Session, "-F", "#{window_id}")
		return strings.Contains("\n"+out+"\n", "\n"+shells+"\n")
	}
	noRemainOnExit := func(when string) {
		t.Helper()
		if got := h.must(t, "show-options", "-gv", "remain-on-exit"); got != "off" {
			t.Fatalf("%s: global remain-on-exit is %q", when, got)
		}
		for _, w := range strings.Fields(h.must(t, "list-windows", "-a", "-F", "#{window_id}")) {
			if o := h.must(t, "show-options", "-w", "-t", w); strings.Contains(o, "remain-on-exit") {
				t.Fatalf("%s: window %s has %s", when, w, o)
			}
		}
		for _, p := range strings.Fields(h.must(t, "list-panes", "-a", "-F", "#{pane_id}")) {
			if o := h.must(t, "show-options", "-p", "-t", p); strings.Contains(o, "remain-on-exit") {
				t.Fatalf("%s: pane %s has %s", when, p, o)
			}
		}
	}
	noRemainOnExit("after launch")
	host := h.host()

	// First exit: the active pane closes, its neighbour and the window stay.
	active := h.must(t, "display-message", "-p", "-t", h.c.Session+":"+shells, "#{pane_id}")
	h.must(t, "send-keys", "-t", active, "exit", "Enter")
	eventually(t, "exited pane closed", func() bool { return len(paneList()) == 1 })
	if left := paneList(); left[0] == active || !windowExists() {
		t.Fatalf("expected the other pane to remain in the window, got %v (exited %s)", left, active)
	}
	if _, _, ok := s.findTitle(shells); !ok {
		t.Fatal("card vanished with a pane still alive")
	}

	// Second exit: the last pane closes and takes the window and its card with it.
	h.must(t, "send-keys", "-t", paneList()[0], "exit", "Enter")
	eventually(t, "window closed with its last pane", func() bool { return !windowExists() })
	eventually(t, "card removed", func() bool { _, _, ok := s.findTitle(shells); return !ok })
	if h.host() != host {
		t.Fatal("map host changed while a window closed")
	}
	for _, w := range h.windows {
		if w == shells {
			continue
		}
		if _, _, ok := s.findTitle(w); !ok {
			t.Fatalf("unrelated card %s lost", w)
		}
	}
	noRemainOnExit("after both exits")

	h.quit()
	h.eventuallyDiagnosed(t, "clean exit", func() bool { return h.host() == "" && h.leftovers() == "" })
}
