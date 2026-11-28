package canvas

import (
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// These run the real map (its own process, on a private server, behind the harness
// pty), so a read of tmux takes the path the serving map takes and a message to the
// client goes through the real quit (review M3, 2026-11-26: the model-only versions
// kept passing with `stalled(e)` taken off the serving read).

// The server stops long enough for at least one read to time out (the map reads
// every one to two seconds, and a read gives up after three) but for fewer than five
// in a row. The map must still be there when it runs again, and read
// tmux: a status set afterwards shows on its card. With a timeout counted as an
// ordinary error the map ends on its first stalled read, and nothing draws.
func TestRealMapRidesOutAStoppedServer(t *testing.T) {
	h := newHarness(t)
	origin := clientAt(h)
	h.launch(t)
	s := h.newScreen()
	eventually(t, "the cards", func() bool { _, _, ok := s.find("varied-1"); return ok })
	cont := stopServer(t, h)
	time.Sleep(6 * time.Second) // a read starts within about two seconds and times out three later
	cont()
	w := h.windows[3]
	h.must(t, "set-option", "-w", "-t", w, "@tw_status", "wait")
	wantKind(t, s, w, KindWait, 10*time.Second)
	if h.host() == "" || clientAt(h) == origin {
		t.Fatalf("the map ended: host %q, client at %q (origin %q)", h.host(), clientAt(h), origin)
	}
}

// Five reads in a row that time out end the map, and the reason reaches Bob: the
// client is back on its window, and its message line carried the stop message.
// (This takes the half-minute that five stalled reads do.)
func TestRealMapStopsWithAReasonAfterFiveStalledReads(t *testing.T) {
	if testing.Short() {
		t.Skip("takes half a minute")
	}
	h := newHarness(t)
	origin := clientAt(h)
	h.launch(t)
	cont := stopServer(t, h)
	time.Sleep(32 * time.Second) // five reads of 3.2 s with a pulse between them: about 20 s
	cont()
	eventually(t, "the client back on its origin window", func() bool { return clientAt(h) == origin })
	eventually(t, "nothing left behind", func() bool { return h.host() == "" && h.leftovers() == "" })
	eventually(t, "the stop message on the client's screen", func() bool {
		return strings.Contains(h.text(), "tireless-watcher stopped: tmux has not answered 5 reads in a row")
	})
}

// resizeTerminal gives the outer client a new size, and the emulated screen with it.
func resizeTerminal(t *testing.T, h *harness, s *screen, cols, rows int) {
	t.Helper()
	s.sync()
	if e := pty.Setsize(h.terminal, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}); e != nil {
		t.Fatal(e)
	}
	s.emu.Resize(cols, rows)
}

// has says some row of the screen, the top one too, holds sub.
func (s *screen) has(sub string) bool {
	s.sync()
	for y := 0; y < s.emu.Height(); y++ {
		if row, _ := s.rowText(y); strings.Contains(row, sub) {
			return true
		}
	}
	return false
}

// A terminal under 40x12 gets a notice and the real map keeps running: keys do
// nothing, and the cards draw again once the terminal grows (before the fix it quit).
func TestRealMapDrawsANoticeWhenSmallAndRecovers(t *testing.T) {
	h := newHarness(t)
	origin := clientAt(h)
	h.launch(t)
	s := h.newScreen()
	eventually(t, "the cards", func() bool { _, _, ok := s.find("varied-1"); return ok })
	windows := h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")

	for _, sz := range []struct {
		cols, rows int
		size       string
	}{{39, 20, "39x20"}, {100, 11, "100x11"}} {
		resizeTerminal(t, h, s, sz.cols, sz.rows)
		eventually(t, sz.size+" draws the notice", func() bool {
			return s.has("too small") && s.has(sz.size+" now")
		})
		if s.has("varied-1") {
			t.Fatalf("%s still draws cards", sz.size)
		}
		// Keys do nothing while it is small: `c` would make windows.
		h.terminal.Write([]byte("c"))
		time.Sleep(500 * time.Millisecond)
		if got := h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}"); got != windows {
			t.Fatalf("%s: a key acted while small; windows were\n%s\nnow\n%s", sz.size, windows, got)
		}
		if h.host() == "" || clientAt(h) == origin {
			t.Fatalf("%s: the map ended", sz.size)
		}
	}

	resizeTerminal(t, h, s, 187, 53)
	eventually(t, "the cards draw again", func() bool {
		return s.has("varied-1") && !s.has("too small")
	})
}
