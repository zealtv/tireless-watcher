package canvas

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// serveProcess is the host pane's `serve` process: the pane runs `sh -c "serve;
// rescue"`, so serve is the shell's child.
func serveProcess(t *testing.T, h *harness) int {
	t.Helper()
	rows := h.must(t, "list-panes", "-a", "-F", "#{@tw_map_scope}\t#{pane_pid}")
	for _, row := range strings.Split(rows, "\n") {
		if p := strings.Split(row, "\t"); len(p) == 2 && p[0] == h.c.scope() {
			out, _ := exec.Command("pgrep", "-P", p[1]).Output()
			if f := strings.Fields(string(out)); len(f) == 1 {
				pid, _ := strconv.Atoi(f[0])
				return pid
			}
		}
	}
	return 0
}

// clientAt is where the invoking client is: its session and window IDs, or "" if
// it is no longer attached.
func clientAt(h *harness) string {
	rows, _ := h.c.Server.Run("list-clients", "-F", "#{client_name}\t#{session_id} #{window_id}")
	for _, row := range strings.Split(rows, "\n") {
		if p := strings.Split(row, "\t"); len(p) == 2 && p[0] == h.c.Client {
			return p[1]
		}
	}
	return ""
}

// A map killed with kill -9 (or by the OOM killer) must neither detach Bob's
// terminal nor strand it on a dead pane, and must leave no session or key table
// behind (review M5, 2026-11-25). Both outcomes the review saw are covered: tmux's
// defaults (the client detached) and remain-on-exit on (the client sat on a dead
// pane with every key sent to it).
func TestKilledMapReturnsTheClientAndLeavesNothing(t *testing.T) {
	for name, remain := range map[string]string{"stock config": "off", "remain-on-exit on": "on"} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.must(t, "set-option", "-g", "remain-on-exit", remain)
			if got := h.must(t, "show-options", "-gv", "detach-on-destroy"); remain == "off" && got != "on" {
				t.Fatalf("detach-on-destroy is %q, want tmux's default on", got)
			}
			origin := clientAt(h)
			if origin == "" {
				t.Fatal("the invoking client is not attached")
			}
			h.launch(t)
			if clientAt(h) == origin {
				t.Fatal("launch did not move the client to the map")
			}
			hostSession := h.hostSession()
			if hostSession == "" {
				t.Fatal("no host session")
			}
			pid := serveProcess(t, h)
			if pid == 0 {
				t.Fatal("found no serve process under the host pane")
			}
			if e := syscall.Kill(pid, syscall.SIGKILL); e != nil {
				t.Fatal(e)
			}
			eventually(t, "the client back on its origin window", func() bool { return clientAt(h) == origin })
			// rescue says why on Bob's own screen (review M3: only the string was tested).
			eventually(t, "the stop message on the client's screen", func() bool {
				return strings.Contains(h.text(), "tireless-watcher stopped unexpectedly")
			})
			eventually(t, "no tw-map session or key table left", func() bool {
				names, _ := h.c.Server.Run("list-sessions", "-F", "#{session_name}")
				keys, _ := h.c.Server.Run("list-keys")
				return !strings.Contains(names, "tw-map-") && !strings.Contains(keys, "tw-map-")
			})
			if h.host() != "" {
				t.Fatal("a host window is left")
			}
			if clientAt(h) != origin { // it stays there
				t.Fatalf("the client is at %q, want %q", clientAt(h), origin)
			}
		})
	}
}

// At launch, key tables named like a host's whose session has gone are removed (a
// map killed under an older build left one for the life of the server). Only exact
// host-table names with no session go: other names, other tools' tables, and the
// live host's own table stay.
func TestLaunchSweepsOnlyOrphanedHostTables(t *testing.T) {
	h := newHarness(t)
	orphan := "tw-map-0123456789abcdef01234567"
	keep := []string{"tw-map-notahost", "tw-map-0123456789ABCDEF01234567", "tw-map-0123456789abcdef0123456", "other-tool-table", "tw-map-0123456789abcdef01234567x"}
	for _, table := range append([]string{orphan}, keep...) {
		h.must(t, "bind-key", "-T", table, "Any", "send-keys")
	}
	h.launch(t)
	keys := h.must(t, "list-keys")
	if strings.Contains(keys, " "+orphan+" ") {
		t.Errorf("the orphaned table %s is still there", orphan)
	}
	for _, table := range keep {
		if !strings.Contains(keys, " "+table+" ") {
			t.Errorf("table %s was removed", table)
		}
	}
	live := "tw-map-" + hostInstance(t, h)
	if !strings.Contains(keys, " "+live+" ") {
		t.Errorf("the live host's own table %s is gone", live)
	}
}

func hostInstance(t *testing.T, h *harness) string {
	t.Helper()
	r, e := h.c.readHost(h.hostSession())
	if e != nil {
		t.Fatal(e)
	}
	return r.Instance
}

// The same way out on a real map: the terminal shrinks under 40x12, the map
// stays and says so, and `>` then q returns the client to its origin window
// and leaves nothing behind (review M1).
func TestSmallTerminalCanStillQuitTheMap(t *testing.T) {
	h := newHarness(t)
	origin := clientAt(h)
	h.launch(t)
	s := h.newScreen()
	if e := pty.Setsize(h.terminal, &pty.Winsize{Cols: 39, Rows: 20}); e != nil {
		t.Fatal(e)
	}
	eventually(t, "the too-small notice", func() bool { _, _, ok := s.findFrom(0, "too small"); return ok })
	eventually(t, "the notice names the way out", func() bool {
		s.sync()
		for y := 0; y < 6; y++ {
			if row, _ := s.rowText(y); strings.Contains(row, "> then q") {
				return true
			}
		}
		return false
	})
	h.quit()
	eventually(t, "the client back on its origin window", func() bool { return clientAt(h) == origin })
	eventually(t, "nothing left behind", func() bool { return h.host() == "" && h.leftovers() == "" })
}

// A map that dies of a failed start-up check (here a bad TW_NEW_WINDOW_PLACEMENT in
// tmux's own environment, which the launching shell did not have) still returns the
// client: rescue must not run the same check (reviewer L2, 2026-11-26: it did, so the
// pane closed, the client detached and the key table stayed).
func TestRescueRunsAfterServeFailsItsStartupChecks(t *testing.T) {
	h := launchHarness(t)
	h.must(t, "set-option", "-g", "remain-on-exit", "off")
	h.must(t, "set-environment", "-g", "TW_NEW_WINDOW_PLACEMENT", "rihgt")
	origin := clientAt(h)
	if e := Launch(h.c, h.state, h.helper); e != nil {
		t.Fatal(e)
	}
	eventually(t, "the client back on its origin window", func() bool { return clientAt(h) == origin })
	eventually(t, "nothing left behind", func() bool { return h.host() == "" && h.leftovers() == "" })
	if clientAt(h) != origin {
		t.Fatalf("the client is at %q, want %q", clientAt(h), origin)
	}
}

// rescue runs because serve died, and tmux may be slow or stopped at that moment (a
// server that stops for the five reads that end the map is still stopped when its
// cleanup runs). A timeout is not "the host is gone": rescue must wait for tmux, with
// the pane alive, and still return the client (reviewer L3, 2026-11-26: the first
// timed-out read made it return, the pane closed, and the client was left to
// whatever detach-on-destroy does).
func TestRescueWaitsOutAStalledServer(t *testing.T) {
	h := newHarness(t)
	h.must(t, "set-option", "-g", "remain-on-exit", "off") // tmux's default
	origin := clientAt(h)
	h.launch(t)
	pid := serveProcess(t, h)
	if pid == 0 {
		t.Fatal("found no serve process under the host pane")
	}
	// Kill the map, and stop tmux before rescue's first read (it takes a new process).
	if e := syscall.Kill(pid, syscall.SIGKILL); e != nil {
		t.Fatal(e)
	}
	cont := stopServer(t, h)
	time.Sleep(5 * time.Second) // longer than one timed-out read (3.2 s)
	cont()
	eventually(t, "the client back on its origin window", func() bool { return clientAt(h) == origin })
	eventually(t, "nothing left behind", func() bool { return h.host() == "" && h.leftovers() == "" })
}
