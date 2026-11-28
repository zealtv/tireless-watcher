package canvas

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// stallShim puts a `tmux` ahead of the real one on PATH that stops the private
// server (SIGSTOP) at one exact call, and lets it run again 3.1 s later, just after
// Server.Run has given up on that call (its limit is 3 s). The call is the nth
// standalone `command` (not a `;` chain) after arm() is called; the shim fires once.
// Only the pid in the pid file is signalled, and the cleanup resumes it. Call it
// before newHarness if the map process in the host pane should run the shim too (the
// pane takes its PATH from the server); call setServer once the server's pid is known.
//
// A fixed timer rather than a poll: the stall must start between two calls a few
// milliseconds apart (reviewer L3, 2026-11-26), which no test goroutine can time.
func stallShim(t *testing.T, command string, nth int) (arm func(), fired func() bool, setServer func(pid string)) {
	t.Helper()
	real, e := exec.LookPath("tmux")
	if e != nil {
		t.Skip("tmux unavailable")
	}
	dir := t.TempDir()
	script := `#!/bin/sh
D=` + quote(dir) + `
cmd=$5
for a in "$@"; do [ "$a" = ";" ] && chain=1; done
if [ -z "$chain" ] && [ "$cmd" = ` + quote(command) + ` ] && [ -e "$D/arm" ] && mkdir "$D/lock" 2>/dev/null; then
  n=$(cat "$D/n" 2>/dev/null || echo 0); n=$((n+1)); echo $n > "$D/n"
  if [ "$n" = ` + strconv.Itoa(nth) + ` ] && mv "$D/arm" "$D/fired" 2>/dev/null; then
    pid=$(cat "$D/pid")
    kill -STOP "$pid"
    ( sleep 3.1; kill -CONT "$pid" ) >/dev/null 2>&1 </dev/null &
  fi
  rmdir "$D/lock"
fi
exec ` + quote(real) + ` "$@"
`
	if e := os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	arm = func() {
		if e := os.WriteFile(filepath.Join(dir, "arm"), nil, 0600); e != nil {
			t.Fatal(e)
		}
	}
	fired = func() bool { _, e := os.Stat(filepath.Join(dir, "fired")); return e == nil }
	setServer = func(pid string) {
		if e := os.WriteFile(filepath.Join(dir, "pid"), []byte(pid), 0600); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { // before the harness discards the server
			if n, e := strconv.Atoi(pid); e == nil {
				syscall.Kill(n, syscall.SIGCONT)
			}
		})
	}
	return
}

// rescue reads the host, then asks where the client is. A stall that starts between
// those two calls is a timeout, not "the client moved away": rescue must wait for
// tmux and return the client, not go on to remove the host session with the client
// still on it (reviewer L3, 2026-11-26). The two reads here are a few milliseconds
// apart in life, so the shim stops the server at exactly the second.
func TestRescueReturnsTheClientWhenTmuxStallsBetweenItsReads(t *testing.T) {
	h := newHarness(t)
	h.must(t, "set-option", "-g", "remain-on-exit", "off") // tmux's default: the client detaches with its session
	origin := clientAt(h)
	if origin == "" {
		t.Fatal("the invoking client is not attached")
	}
	h.launch(t)
	hostSession, instance := h.hostSession(), hostInstance(t, h)
	arm, fired, setServer := stallShim(t, "list-clients", 1) // after the launch: the map in the pane keeps the real tmux
	setServer(h.c.ServerPID)
	arm()
	// What the host pane runs once serve has gone, here against a live map, so that
	// removing the host session ends the pane.
	if e := rescue(h.c, hostSession, instance); e != nil {
		t.Fatalf("rescue: %v", e)
	}
	if !fired() {
		t.Fatal("the shim never stopped the server: the test did not exercise the stall")
	}
	eventually(t, "the client back on its origin window", func() bool { return clientAt(h) == origin })
	eventually(t, "nothing left behind", func() bool { return h.host() == "" && h.leftovers() == "" })
}

// serve's own cleanup reads the host again after the map has quit. A timeout there
// is tmux not answering: the map must wait for it, return the client and say how to
// reopen, as after any quit. On master it read the timeout as "host ownership
// changed during cleanup", skipped all of that, and left rescue to return the client
// with "stopped unexpectedly" (reviewer L3, 2026-11-26).
func TestQuitWaitsOutAStallInItsCleanupRead(t *testing.T) {
	arm, fired, setServer := stallShim(t, "show-environment", 1) // first: the pane's map must run the shim
	h := newHarness(t)
	setServer(h.c.ServerPID)
	h.must(t, "set-option", "-g", "remain-on-exit", "off")
	origin := clientAt(h)
	if origin == "" {
		t.Fatal("the invoking client is not attached")
	}
	h.launch(t)
	mark := len(h.text())
	arm() // the cleanup's read is the first standalone show-environment from here
	h.quit()
	eventually(t, "the client back on its origin window", func() bool { return clientAt(h) == origin })
	eventually(t, "the reopen hint on the client's screen", func() bool {
		return strings.Contains(h.text()[mark:], "to reopen")
	})
	eventually(t, "nothing left behind", func() bool { return h.host() == "" && h.leftovers() == "" })
	if !fired() {
		t.Fatal("the shim never stopped the server: the test did not exercise the stall")
	}
	time.Sleep(300 * time.Millisecond) // a late "stopped unexpectedly" would be rescue's
	if strings.Contains(h.text()[mark:], "stopped unexpectedly") {
		t.Fatal("rescue had to return the client: serve's cleanup gave up on a timeout")
	}
}

// The return itself reads the host once more, in Validate, with the client already
// on the host session. A timeout there is tmux not answering, not "invoking client
// changed session": the return must be tried again, not given up with the client
// still on the host while the host is removed (reviewer M1, 2026-11-27). The shim
// stops the server at the quit's second standalone show-environment (the first is
// the cleanup's own read), which also needs serve's returnClientPatiently: with
// plain returnClient the timeout would reach serve unretried (reviewer L4).
func TestQuitWaitsOutAStallInTheReturnsOwnCheck(t *testing.T) {
	arm, fired, setServer := stallShim(t, "show-environment", 2)
	h := newHarness(t)
	setServer(h.c.ServerPID)
	h.must(t, "set-option", "-g", "remain-on-exit", "off")
	origin := clientAt(h)
	if origin == "" {
		t.Fatal("the invoking client is not attached")
	}
	h.launch(t)
	mark := len(h.text())
	arm()
	h.quit()
	eventually(t, "the client back on its origin window", func() bool { return clientAt(h) == origin })
	eventually(t, "the reopen hint on the client's screen", func() bool {
		return strings.Contains(h.text()[mark:], "to reopen")
	})
	eventually(t, "nothing left behind", func() bool { return h.host() == "" && h.leftovers() == "" })
	if !fired() {
		t.Fatal("the shim never stopped the server: the test did not exercise the stall")
	}
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(h.text()[mark:], "stopped unexpectedly") {
		t.Fatal("rescue had to return the client: serve's return gave up on a timeout")
	}
}

// A switch-client that times out stays in tmux's socket and runs when tmux wakes, so
// the retry finds the client already home. That is the return having happened: the
// message must still follow (reviewer L1, 2026-11-27: it was read as "moved away",
// and rescue said nothing).
func TestRescueSaysSoWhenItsSwitchClientRunsLate(t *testing.T) {
	h := newHarness(t)
	h.must(t, "set-option", "-g", "remain-on-exit", "off")
	origin := clientAt(h)
	if origin == "" {
		t.Fatal("the invoking client is not attached")
	}
	h.launch(t)
	hostSession, instance := h.hostSession(), hostInstance(t, h)
	arm, fired, setServer := stallShim(t, "switch-client", 1)
	setServer(h.c.ServerPID)
	mark := len(h.text())
	arm()
	if e := rescue(h.c, hostSession, instance); e != nil {
		t.Fatalf("rescue: %v", e)
	}
	if !fired() {
		t.Fatal("the shim never stopped the server: the test did not exercise the stall")
	}
	eventually(t, "the client back on its origin window", func() bool { return clientAt(h) == origin })
	eventually(t, "the stop message on the client's screen", func() bool {
		return strings.Contains(h.text()[mark:], "stopped unexpectedly")
	})
	eventually(t, "nothing left behind", func() bool { return h.host() == "" && h.leftovers() == "" })
}
