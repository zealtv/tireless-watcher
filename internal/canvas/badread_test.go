package canvas

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// stopServer stops the harness's tmux server (SIGSTOP) and returns the function
// that lets it run again; the test cleanup runs it too, before the harness discards
// the server. Only the private server's own pid is signalled.
func stopServer(t *testing.T, h *harness) (cont func()) {
	t.Helper()
	pid, err := strconv.Atoi(h.c.ServerPID)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	cont = func() { once.Do(func() { syscall.Kill(pid, syscall.SIGCONT) }) }
	t.Cleanup(cont)
	return cont
}

// The serving map reads tmux with ONE process (observe, with a host session), not
// the reads the model-only tests below use, and stalled(e) on that read is what keeps
// a timeout from ending the map (review M3, 2026-11-26: with the mark taken off, the
// model-only tests still passed). This drives observe as the real map has it, with a
// host session set, against a stopped server.
func TestTheServingReadMarksATimeoutAsAStall(t *testing.T) {
	h := newHarness(t)
	h.launch(t) // a real host session, as `serve` has
	m, now := reviewModel(t, h)
	syncReview(t, m, now)
	m.HostSession = h.hostSession() // observe reads the host record along with the windows
	cards := len(m.Tiles)
	stopServer(t, h)
	_, _, e := m.observe()
	var stall readStall
	if !errors.As(e, &stall) || !errors.Is(e, tmux.ErrTimeout) {
		t.Fatalf("a read that timed out came back as %v (%T), not a readStall", e, e)
	}
	if e := m.reconcile(); e != nil || m.readFailures != 1 || !strings.Contains(m.notice, "not answering") || len(m.Tiles) != cards {
		t.Fatalf("reconcile through the serving read: err=%v failures=%d notice=%q cards=%d of %d", e, m.readFailures, m.notice, len(m.Tiles), cards)
	}
}

// A stopped tmux server (review M1, 2026-11-25: kill -STOP for 4.5 s made the map
// quit) must not end the map. Each read that times out (Server.Run allows three
// seconds) shows a notice and is tried again at the next pulse; once the server
// runs again the notice goes and the cards are current. The private server's
// own socket is the only one touched.
func TestStoppedServerKeepsTheMapAndRecovers(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	syncReview(t, m, now)
	m.compose()
	pid, err := strconv.Atoi(h.c.ServerPID)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	cont := func() { syscall.Kill(pid, syscall.SIGCONT) }
	t.Cleanup(cont) // runs before the harness discards the server
	cards := len(m.Tiles)

	at := time.Now()
	for i := 1; i <= 2; i++ { // two timed-out reads: about six seconds
		at = at.Add(24 * time.Hour)
		_, cmd := m.Update(tick(at))
		if m.Err != nil || m.readFailures != i {
			t.Fatalf("after %d stalled reads: Err=%v failures=%d", i, m.Err, m.readFailures)
		}
		if cmd == nil {
			t.Fatal("the pulse stopped")
		}
		if !strings.Contains(ansi.Strip(m.view), "not answering") || len(m.Tiles) != cards {
			t.Fatalf("after %d stalled reads the bar says nothing, or cards went (%d of %d):\n%s", i, len(m.Tiles), cards, ansi.Strip(m.view))
		}
	}

	cont()
	at = at.Add(24 * time.Hour)
	m.Update(tick(at))
	if m.Err != nil || m.readFailures != 0 || m.notice != "" || strings.Contains(ansi.Strip(m.view), "not answering") {
		t.Fatalf("after the server ran again: Err=%v failures=%d notice=%q", m.Err, m.readFailures, m.notice)
	}
	if len(m.Tiles) != cards {
		t.Fatalf("%d cards after recovery, want %d", len(m.Tiles), cards)
	}
}

// A server that keeps timing out does end the map, but only after maxReadFailures
// reads in a row, and the error says so; one read that works resets the count.
func TestAMapQuitsOnlyAfterSeveralTimedOutReadsInARow(t *testing.T) {
	timedOut := stalled(fmt.Errorf("tmux [list-clients]: %w (signal: killed)", tmux.ErrTimeout))
	m := &Model{}
	var answer error
	m.readOnce = func() error { return answer }
	if maxReadFailures < 3 {
		t.Fatalf("maxReadFailures is %d: \"several\" in a row means at least 3, or one stall of about 6 s ends the map", maxReadFailures)
	}
	answer = timedOut
	for i := 1; i < maxReadFailures; i++ {
		if e := m.reconcile(); e != nil {
			t.Fatalf("read %d of %d failed the map: %v", i, maxReadFailures, e)
		}
		if m.readFailures != i || m.notice == "" {
			t.Fatalf("read %d: failures=%d notice=%q", i, m.readFailures, m.notice)
		}
	}
	answer = nil // a read that works resets the count and clears the notice
	if e := m.reconcile(); e != nil || m.readFailures != 0 || m.notice != "" {
		t.Fatalf("recovery: %v failures=%d notice=%q", e, m.readFailures, m.notice)
	}
	answer = timedOut
	for i := 1; i < maxReadFailures; i++ {
		if e := m.reconcile(); e != nil {
			t.Fatalf("after a recovery, read %d of %d failed the map: %v", i, maxReadFailures, e)
		}
	}
	e := m.reconcile()
	if e == nil || !strings.Contains(e.Error(), "has not answered "+strconv.Itoa(maxReadFailures)+" reads in a row") {
		t.Fatalf("read %d returned %v", maxReadFailures, e)
	}
	// What the status line says when the map quits on it.
	msg := stoppedMessage(e)
	if !strings.HasPrefix(msg, "tireless-watcher stopped: tmux has not answered") || !strings.HasSuffix(msg, reopenMessage) || strings.Contains(msg, "\n") {
		t.Fatalf("the quit message is %q", msg)
	}
}

// An answer from tmux itself (no server is running there) is not a stall: it ends
// the map on the first read, as it always did.
func TestAnErrorFromTmuxEndsTheMapAtOnce(t *testing.T) {
	m := &Model{Context: Context{
		Server:    tmux.Server{Socket: "tw-no-such-server-" + strconv.Itoa(time.Now().Nanosecond())},
		Session:   "$1",
		Client:    "/dev/ttys999",
		ClientPID: "1",
		ServerPID: "1",
	}}
	if e := m.reconcile(); e == nil || m.readFailures != 0 {
		t.Fatalf("reconcile returned %v (failures %d)", e, m.readFailures)
	}
}

// A lost-ownership check is not a stalled read: it ends the map at once, as before.
func TestLostOwnershipStillEndsTheMapAtOnce(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	syncReview(t, m, now)
	m.Context.Client = "/dev/ttys-not-a-client" // the invoking client is not on this server
	e := m.reconcile()
	if e == nil || !strings.Contains(e.Error(), "detached or replaced") || m.readFailures != 0 {
		t.Fatalf("reconcile returned %v (failures %d)", e, m.readFailures)
	}
}

// The small-terminal notice never draws wider than the terminal, however narrow.
// (That a real map shows it, ignores keys and recovers is
// TestRealMapDrawsANoticeWhenSmallAndRecovers, which runs the map process behind a
// pty; the model alone did not take the path the real map takes: review M3.)
func TestSmallTerminalNoticeFitsTheTerminal(t *testing.T) {
	m, _ := tmenuModel()
	for _, sz := range []tea.WindowSizeMsg{{Width: 39, Height: 20}, {Width: 100, Height: 11}, {Width: 20, Height: 5}, {Width: 1, Height: 1}} {
		m.Update(sz)
		view := ansi.Strip(m.View())
		if sz.Width >= 20 && !strings.Contains(view, "too small") {
			t.Fatalf("%dx%d draws %q", sz.Width, sz.Height, view)
		}
		for _, line := range strings.Split(view, "\n") {
			if ansi.StringWidth(line) > sz.Width {
				t.Fatalf("%dx%d: line %q is wider than the terminal", sz.Width, sz.Height, line)
			}
		}
	}
}

// While the terminal is under 40x12 the map draws only its notice, but a terminal
// Bob cannot widen must not hold him: `>` then q, Enter (or "detach", Enter, or Esc)
// still work, and the notice says so (review M1, reviewer 2026-11-26: every key was
// dropped). The palette is unseen there, and takes every key while it is open.
func TestSmallTerminalKeepsTheWayOut(t *testing.T) {
	m, _ := tmenuModel()
	m.Update(tea.WindowSizeMsg{Width: 39, Height: 20})
	if !m.small || !strings.Contains(ansi.Strip(m.View()), "> then q, Enter") {
		t.Fatalf("small=%v, view %q: the notice does not name the way out", m.small, ansi.Strip(m.View()))
	}
	// Other keys do nothing, with the palette closed.
	if pressKey(m, "q") != nil || m.pal.open {
		t.Fatal("q acted with the palette closed")
	}
	if pressKey(m, "ctrl+]"); m.pal.open {
		t.Fatal("Ctrl+] opened the palette: it went on 2026-11-27")
	}
	pressKey(m, ">")
	if !m.pal.open {
		t.Fatal("> did not open the palette")
	}
	pressKey(m, "esc")
	if m.pal.open {
		t.Fatal("Esc did not close the palette")
	}
	// > then q, Enter quits to tmux, and "detach", Enter quits and detaches.
	for typed, detach := range map[string]bool{"q": false, "detach": true} {
		pressKey(m, ">")
		pressKey(m, ">") // the palette is unseen: a second press starts a fresh one, not text (review L3)
		for _, r := range typed {
			pressKey(m, string(r))
		}
		cmd := pressKey(m, "enter")
		if cmd == nil {
			t.Fatalf("%q, Enter after > did not quit", typed)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok || m.DetachOnQuit != detach {
			t.Fatalf("%q: quit=%v detach=%v, want a quit with detach=%v", typed, ok, m.DetachOnQuit, detach)
		}
		m.pal = cmdPalette{}
	}
}

// A map whose first size is already too small has not placed any card, but it must
// still ask tmux who owns it: a lost client is noticed at once, not when the
// terminal grows (reviewer 2026-11-26: it made no read at all).
func TestMapSmallFromTheStartStillReadsTmux(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	m.columns, m.tileSize = 0, Size{}
	m.Width, m.Height = 0, 0
	m.Update(tea.WindowSizeMsg{Width: 39, Height: 20})
	*now = now.Add(2 * time.Second)
	m.Update(tick(*now))
	if m.Err != nil || len(m.Tiles) != 0 {
		t.Fatalf("a healthy small map: Err=%v tiles=%d", m.Err, len(m.Tiles))
	}
	m.Context.Client = "/dev/ttys-not-a-client" // the invoking client is gone
	*now = now.Add(2 * time.Second)
	m.Update(tick(*now))
	if m.Err == nil || !strings.Contains(m.Err.Error(), "detached or replaced") {
		t.Fatalf("the pulse read no tmux while small: Err=%v", m.Err)
	}
	if len(m.Tiles) != 0 {
		t.Fatalf("%d cards were placed before the map was sized", len(m.Tiles))
	}
}

// The status line holds the first 160 characters of the reason. Server.Run's error
// used to start with the whole argument list (the read's format string runs to
// several hundred characters), which cut tmux's own words off: the message read
// "tmux [list-clients -F C ##{pid} … ##{windo…" (reviewer L4, 2026-11-26). A real
// error from tmux, the one a vanished session gives, must reach Bob with its cause.
func TestStopMessageKeepsTmuxsReason(t *testing.T) {
	h := newHarness(t)
	_, e := h.c.Server.Run("list-clients", "-F", "C\t#{pid}\t#{client_name}\t#{client_pid}\t#{session_id}\t#{window_id}", ";",
		"show-environment", "-t", "$999", ";",
		"list-panes", "-s", "-t", "$999", "-F", windowFormat)
	if e == nil {
		t.Fatal("tmux accepted a session that does not exist")
	}
	msg := stoppedMessage(e)
	if !strings.Contains(msg, "tmux list-clients: no such session: $999") || !strings.HasSuffix(msg, reopenMessage) {
		t.Fatalf("the stop message lost tmux's reason: %q", msg)
	}
	if n := len([]rune(msg)); n > 400 {
		t.Fatalf("the stop message runs to %d characters", n)
	}
}

// The stall notice draws at every width the map runs at (reviewer L5, 2026-11-26: it
// was dropped whole under about 90 columns, where the bar's buttons leave too
// little room for all of it). Beside the buttons while they leave room for its
// start; in their place when they do not.
func TestStallNoticeDrawsAtEveryWidth(t *testing.T) {
	for _, width := range []int{187, 100, 95, 91, 90, 85, 80, 70, 60, 50, 40} {
		m, _ := mouseModel()
		m.Width = width
		m.notice = "tmux is not answering (2 of 5) · retrying"
		m.markAll()
		m.compose()
		bar := strings.SplitN(ansi.Strip(m.view), "\n", 2)[0]
		if ansi.StringWidth(bar) != width {
			t.Errorf("width %d: the bar is %d cells wide: %q", width, ansi.StringWidth(bar), bar)
		}
		if !strings.Contains(bar, "tmux is not answering (2 of 5)") {
			t.Errorf("width %d: the notice is missing or cut before its count: %q", width, bar)
		}
		if width >= 100 && !strings.Contains(bar, "Focus") {
			t.Errorf("width %d: the buttons went though the notice fits beside them: %q", width, bar)
		}
	}
}

// Entering a window while tmux is not answering is a stalled read like any other:
// the map stays, says so, and counts it toward the five that end it (reviewer L7,
// 2026-11-26: enterWindow and backToWindow sent every error but errWindowGone to
// entryFailed, which quit on the first timeout). A stopped server delivers no keys,
// but a double-click entry waits 350 ms for tmux's own timer, and a server can stop
// in that time.
func TestEnteringAWindowDuringAStallKeepsTheMap(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	syncReview(t, m, now)
	m.HostSession = "$1" // as in `serve`: entry goes to tmux
	cards := len(m.Tiles)
	stopServer(t, h)
	if cmd := m.enterWindow(m.Tiles[1]); cmd != nil || m.Err != nil {
		t.Fatalf("a timed-out entry ended the map: cmd %v err %v", cmd != nil, m.Err)
	}
	if m.readFailures != 1 || !strings.Contains(m.notice, "not answering") || len(m.Tiles) != cards || m.Away {
		t.Fatalf("after the stalled entry: failures=%d notice=%q cards=%d of %d away=%v", m.readFailures, m.notice, len(m.Tiles), cards, m.Away)
	}
	// It counts toward the five like any other: the fifth ends the map, with a reason.
	m.readFailures = maxReadFailures - 1
	if cmd := m.entryFailed(stalled(fmt.Errorf("tmux select-window: %w", tmux.ErrTimeout))); cmd == nil || m.Err == nil || !strings.Contains(m.Err.Error(), "has not answered") {
		t.Fatalf("the fifth stalled entry: cmd %v err %v", cmd != nil, m.Err)
	}
}

// display-message runs strftime over its text, so a `%` in the reason (a pane id such
// as %3 is in tmux's own words) must be doubled or it shows as something else
// (reviewer L5, 2026-11-26: `%3` read `3`, `%H:%M` the time). Asked of a real tmux.
func TestStopMessageShowsPercentSignsAsTyped(t *testing.T) {
	h := newHarness(t)
	reason := "can't find pane: %3 · 100% done · %H:%M #{pid}"
	msg := stoppedMessage(errors.New(reason))
	if !strings.Contains(msg, "%%3") || !strings.Contains(msg, "100%% done") {
		t.Fatalf("the percent signs are not doubled: %q", msg)
	}
	want := "tireless-watcher stopped: " + reason + " · " + reopenMessage
	if got := h.must(t, "display-message", "-p", msg); got != want {
		t.Fatalf("tmux shows\n%q\nwant\n%q", got, want)
	}
}
