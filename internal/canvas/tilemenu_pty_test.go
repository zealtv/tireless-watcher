package canvas

import (
	"strings"
	"testing"
	"time"
)

// rclick is a right click, as the outer terminal sends it (SGR button 2).
func (h *harness) rclick(x, y int) {
	h.sgr(2, x, y, false)
	time.Sleep(15 * time.Millisecond)
	h.sgr(2, x, y, true)
	time.Sleep(15 * time.Millisecond)
}

// The popup end to end, by mouse, through the real map and the outer pty: right-click
// a title bar, rename in place, then kill with a confirmation. With tmux's own mouse
// on and off, since tmux sits between the terminal and the map in Bob's setup.
func TestTitleMenuEndToEnd(t *testing.T) {
	for _, mouse := range []string{"off", "on"} {
		t.Run("tmux mouse "+mouse, func(t *testing.T) { titleMenuEndToEnd(t, mouse) })
	}
}

func titleMenuEndToEnd(t *testing.T, mouse string) {
	h := newHarness(t)
	h.must(t, "set-option", "-g", "mouse", mouse)
	h.launch(t)
	s := h.newScreen()
	eventually(t, "five titles", func() bool {
		for _, w := range h.windows {
			if _, _, ok := s.findTitle(w); !ok {
				return false
			}
		}
		return true
	})
	rename, victim, bystander := h.windows[1], h.windows[2], h.windows[3]
	name := func(w string) string {
		return h.must(t, "display-message", "-p", "-t", h.c.Session+":"+w, "#{window_name}")
	}
	exists := func(w string) bool {
		out, _ := h.c.Server.Run("list-windows", "-t", h.c.Session, "-F", "#{window_id}")
		return strings.Contains(out, w)
	}
	before := h.geometry(t)
	// A right-click anywhere but a title bar does nothing: not on a body, not on canvas.
	bx, by := s.title(t, rename)
	h.rclick(bx+4, by+3)
	h.rclick(150, 40)
	time.Sleep(200 * time.Millisecond)
	if _, _, ok := s.find("Kill window"); ok {
		t.Fatal("a right-click off the title bar opened the menu")
	}

	open := func(w string) {
		t.Helper()
		x, y := s.title(t, w)
		h.rclick(x+2, y)
		eventually(t, "menu for "+w, func() bool { _, _, ok := s.find("Kill window"); return ok })
	}
	clickRow := func(label string) {
		t.Helper()
		x, y, ok := s.find(label)
		if !ok {
			t.Fatalf("no %q on screen", label)
		}
		h.click(x+1, y)
	}

	// Esc closes it and changes nothing.
	open(rename)
	h.terminal.Write([]byte("\x1b"))
	eventually(t, "Esc closed the menu", func() bool { _, _, ok := s.find("Kill window"); return !ok })
	// So does a click outside it.
	open(rename)
	h.click(150, 40)
	eventually(t, "a click outside closed the menu", func() bool { _, _, ok := s.find("Kill window"); return !ok })

	// Rename: prefilled, edited, saved with Enter.
	open(rename)
	oldName := name(rename)
	clickRow("Rename")
	eventually(t, "the input shows the name", func() bool { _, _, ok := s.find("Rename window"); return ok })
	h.terminal.Write([]byte("\x15renamed by mouse\r")) // Ctrl+U clears the prefill
	eventually(t, "tmux has the new name", func() bool { return name(rename) == "renamed by mouse" })
	eventually(t, "the card title follows", func() bool { _, _, ok := s.find("renamed by mouse"); return ok })
	if oldName == "renamed by mouse" || name(victim) == "renamed by mouse" {
		t.Fatal("the wrong window took the name")
	}

	// Kill: asks first; Cancel keeps the window.
	open(victim)
	clickRow("Kill window")
	eventually(t, "it asks", func() bool { _, _, ok := s.find("programs end"); return ok })
	if !exists(victim) {
		t.Fatal("killed before it was confirmed")
	}
	cx, cy, _ := s.find("Cancel")
	h.click(cx+1, cy)
	eventually(t, "Cancel closed the question", func() bool { _, _, ok := s.find("programs end"); return !ok })
	time.Sleep(200 * time.Millisecond)
	if !exists(victim) {
		t.Fatal("Cancel killed the window")
	}

	// Confirmed: the window goes, its card goes, nothing else does.
	open(victim)
	clickRow("Kill window")
	eventually(t, "it asks again", func() bool { _, _, ok := s.find("programs end"); return ok })
	cx, cy, _ = s.find("Cancel")
	h.click(cx+1, cy-1) // the Kill button is the row above Cancel
	eventually(t, "the window is gone", func() bool { return !exists(victim) })
	eventually(t, "its card is gone", func() bool { _, _, ok := s.findTitle(victim); return !ok })
	for _, w := range h.windows {
		if w == victim {
			continue
		}
		if !exists(w) {
			t.Fatalf("%s went with it", w)
		}
		if _, _, ok := s.findTitle(w); !ok {
			t.Fatalf("%s lost its card", w)
		}
	}
	if name(bystander) == "" || h.host() == "" {
		t.Fatal("the map went away with the window")
	}
	var want []string
	for _, line := range strings.Split(before, "\n") {
		if !strings.HasPrefix(line, victim+" ") {
			want = append(want, line)
		}
	}
	// The host window the map added is in the baseline's list too, so compare the
	// source windows only.
	after := h.geometry(t)
	for _, line := range want {
		if !strings.Contains(after, line) {
			t.Fatalf("a window or pane changed: %q is gone from\n%s", line, after)
		}
	}
	if k := h.keysFile(); k != "" {
		t.Fatalf("the menu's keys reached a program: %q", k)
	}
}
