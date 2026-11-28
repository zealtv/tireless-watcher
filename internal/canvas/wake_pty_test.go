package canvas

import (
	"strings"
	"testing"
	"time"
)

// While Bob's client shows another window the map polls nothing, and it still shows
// what changed while he was away the moment his client is back on the host: the
// hook on the host session wakes it (wake.go), so no key or click is needed.
func TestReturnToTheMapIsPromptAndAwayIsQuiet(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	s := h.newScreen()
	host, hostSession := h.host(), h.hostSession()
	eventually(t, "cards drawn", func() bool { _, _, ok := s.findTitle(h.windows[1]); return ok })

	// Away in plain tmux.
	h.must(t, "switch-client", "-c", h.c.Client, "-t", h.c.Session+":"+h.windows[0])
	eventually(t, "away", func() bool { cur, e := h.c.Validate(); return e == nil && cur == h.windows[0] })
	time.Sleep(1500 * time.Millisecond) // the map notices at its next one-second read, then goes quiet
	commands := func() map[string]bool {
		out := map[string]bool{}
		for _, line := range strings.Split(h.must(t, "show-messages", "-t", h.c.Client), "\n") {
			if strings.Contains(line, " command: ") && !strings.Contains(line, "show-messages") && !strings.Contains(line, "display-message") {
				out[line] = true
			}
		}
		return out
	}
	before := commands()
	time.Sleep(3 * time.Second)
	fresh := 0
	for line := range commands() {
		if !before[line] {
			fresh++
		}
	}
	// One safety read every five seconds is three tmux commands in one process; the
	// 1 Hz polling it replaces would be nine or more here.
	if fresh > 6 {
		t.Fatalf("the map issued %d tmux commands in three seconds away", fresh)
	}

	// A window is renamed while he is away; he comes back with no input at all.
	h.must(t, "rename-window", "-t", h.c.Session+":"+h.windows[1], "wakeme")
	h.must(t, "switch-client", "-c", h.c.Client, "-t", hostSession+":"+host)
	start := time.Now()
	for {
		if _, _, ok := s.find("wakeme"); ok {
			break
		}
		if time.Since(start) > 250*time.Millisecond {
			t.Fatalf("the map did not show the rename made while away within 250 ms of his return (waited %v)", time.Since(start))
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Logf("shown after %v", time.Since(start))
	h.quit()
	h.eventuallyDiagnosed(t, "exit", func() bool { return h.host() == "" && h.leftovers() == "" })
	// The waiter child exits with the map: nothing of ours still waits on the channel.
	out, _ := execOut("ps", "-axo", "command")
	// Match within one command line: other maps (other worktrees, Bob's own) may be
	// waiting on their own channels at the same time, on other sockets.
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, wakeChannel("")[:len("tw-map-wake-")]) && strings.Contains(line, h.c.Server.Socket) {
			t.Fatalf("a wait-for child outlived the map:\n%s", line)
		}
	}
}
