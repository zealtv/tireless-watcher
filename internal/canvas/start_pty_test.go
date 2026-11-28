package canvas

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
	"github.com/zealtv/tireless-watcher/internal/tmux"
)

func launchBinary(t *testing.T, h *harness) string {
	t.Helper()
	bin := filepath.Join(h.scratch, "tireless-watcher")
	cmd := exec.Command("go", "build", "-race", "-o", bin, "../../cmd/tireless-watcher")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	return bin
}

func TestAutomaticInTmuxCommandAndBindingReturn(t *testing.T) {
	h := newHarness(t)
	h.helper = launchBinary(t, h)
	// The literal printed binding uses PATH, just as a user's config would.
	h.must(t, "set-environment", "PATH", h.scratch+":"+os.Getenv("PATH"))
	h.must(t, "set-environment", "-g", "PATH", h.scratch+":"+os.Getenv("PATH"))
	h.must(t, "set-environment", "XDG_STATE_HOME", h.state)
	h.must(t, "set-environment", "-g", "XDG_STATE_HOME", h.state)
	// Keep HOME temporary too, including for shells and tmux jobs.
	h.must(t, "set-environment", "HOME", h.scratch)
	h.must(t, "set-environment", "-g", "HOME", h.scratch)
	h.must(t, "bind", "m", "run-shell", "-b", "tireless-watcher")
	options := h.must(t, "show-options", "-t", h.c.Session)
	bindings := h.must(t, "list-keys")
	// A real pane process receives TMUX and launches with no identity flags.
	h.must(t, "respawn-pane", "-k", "-t", h.c.Session+":"+h.windows[0], command(h.helper)+"; exec /bin/sh")
	eventually(t, "automatic pane launch", func() bool { return h.host() != "" })
	h.dismissHelp(t)
	host, hostSession := h.host(), h.hostSession()
	pid := h.must(t, "display-message", "-p", "-t", host, "#{pane_pid}")
	s := h.newScreen()
	h.paletteChoose(t, s, "Back to tmux")
	eventually(t, "Back returns and suspends", func() bool {
		sid, w, e := h.c.clientLocation()
		return e == nil && sid == h.c.Session && w == h.windows[0]
	})
	if h.host() != host || h.must(t, "display-message", "-p", "-t", host, "#{pane_pid}") != pid {
		t.Fatal("Back stopped the map")
	}
	if !strings.Contains(h.must(t, "show-messages", "-t", h.c.Client), reopenMessage) {
		t.Fatal("missing return message")
	}
	// The optional one-line binding returns to the same live process.
	h.terminal.Write([]byte("\x02"))
	time.Sleep(80 * time.Millisecond)
	h.terminal.Write([]byte("m"))
	eventually(t, "binding returned to existing map", func() bool {
		sid, w, e := h.c.clientLocation()
		return e == nil && sid == hostSession && w == host
	})
	if h.must(t, "display-message", "-p", "-t", host, "#{pane_pid}") != pid {
		t.Fatal("binding restarted map")
	}
	// b also works with a selected tile. A shell command returns to the same map.
	eventually(t, "the map redrawn without the palette", func() bool { s.sync(); _, _, ok := s.find("Enter run"); return !ok })
	h.clickContent(t, s, h.windows[1])
	h.terminal.Write([]byte(">"))
	eventually(t, "Back key ready", func() bool { _, _, ok := s.find("Back to tmux"); return ok })
	h.terminal.Write([]byte("back"))
	time.Sleep(100 * time.Millisecond)
	h.terminal.Write([]byte("\r"))
	eventually(t, "Back returned to shell", func() bool {
		sid, _, e := h.c.clientLocation()
		return e == nil && sid == h.c.Session
	})
	h.terminal.Write([]byte(command(h.helper) + "\r"))
	eventually(t, "command returned to map", func() bool {
		sid, w, e := h.c.clientLocation()
		return e == nil && sid == hostSession && w == host
	})
	h.must(t, "bind", "m", "run-shell", "-b", "tireless-watcher")
	if h.host() != host || h.hostSession() != hostSession {
		t.Fatal("the binding created another map")
	}
	h.quit()
	h.eventuallyDiagnosed(t, "automatic quit", func() bool { return h.host() == "" && h.leftovers() == "" })
	if strings.Count(h.must(t, "show-messages", "-t", h.c.Client), reopenMessage) < 2 {
		t.Fatal("Quit omitted the return message")
	}
	if h.must(t, "show-options", "-t", h.c.Session) != options || h.must(t, "list-keys") != bindings {
		t.Fatal("launcher changed source options or bindings")
	}
}

func TestPaletteSwitchesSessionsAndCreatesOne(t *testing.T) {
	h := newHarness(t)
	h.helper = launchBinary(t, h)
	source := h.c.Session
	other := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "other", "sleep 10000")
	otherWindow := h.must(t, "display-message", "-p", "-t", other, "#{window_id}")
	options := h.must(t, "show-options", "-t", other)
	h.launch(t)
	s := h.newScreen()
	h.paletteChoose(t, s, "Switch to session other")
	h.c.Session = other
	eventually(t, "destination map", func() bool { return h.host() != "" })
	h.dismissHelp(t)
	eventually(t, "destination window", func() bool { _, _, ok := s.findTitle(otherWindow); return ok })
	h.c.Session = source
	identity := h.identity()
	h.c.Session = other
	if h.must(t, "show-options", "-t", other) != options || identity != h.identities {
		t.Fatal("session switch changed ordinary session")
	}
	// The palette lists the other sessions, not the one the map is in: choosing the current
	// session would do nothing, so there is no row for it.
	h.terminal.Write([]byte(">"))
	eventually(t, "palette open", func() bool { s.sync(); _, _, ok := s.find("Switch to session fixture"); return ok })
	if _, _, ok := s.find("Switch to session other"); ok {
		t.Fatal("the palette offers the session the map is already in")
	}
	h.terminal.Write([]byte("\x1b")) // Esc closes it again
	eventually(t, "palette closed", func() bool { s.sync(); _, _, ok := s.find("Enter run"); return !ok })
	h.paletteChoose(t, s, "New session")
	eventually(t, "third ordinary session", func() bool {
		all, e := sessions(h.c.Server)
		if e != nil || len(all) != 3 {
			return false
		}
		for _, ss := range all {
			if ss.ID != other && ss.ID != source {
				h.c.Session = ss.ID
				return true
			}
		}
		return false
	})
	eventually(t, "new session map", func() bool { return h.host() != "" })
	h.dismissHelp(t)
	h.quit()
	h.eventuallyDiagnosed(t, "new session exit", func() bool { return h.host() == "" && h.leftovers() == "" })
	if got := h.must(t, "list-sessions", "-F", "#{session_id}"); len(strings.Fields(got)) != 3 {
		t.Fatalf("owned sessions leaked: %s", got)
	}
}

func TestPaletteReusesDestinationMap(t *testing.T) {
	h := newHarness(t)
	h.helper = launchBinary(t, h)
	other := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "already-open", "sleep 10000")
	n := h.anotherClient(t, other)
	n.c.Session = other
	n.helper = h.helper
	if err := Launch(n.c, n.state, n.helper); err != nil {
		t.Fatal(err)
	}
	eventually(t, "destination host", func() bool { return n.host() != "" })
	host := n.host()
	pid := n.must(t, "display-message", "-p", "-t", host, "#{pane_pid}")
	h.launch(t)
	s := h.newScreen()
	h.paletteChoose(t, s, "Switch to session already-open")
	h.c.Session = other
	eventually(t, "same destination map", func() bool { sid, w, e := h.c.clientLocation(); return e == nil && sid == h.hostSession() && w == host })
	if got := h.must(t, "display-message", "-p", "-t", host, "#{pane_pid}"); got != pid {
		t.Fatal("destination map restarted")
	}
	if sid, _, e := n.c.clientLocation(); e != nil || sid != other {
		t.Fatalf("previous destination client was not returned: %s %v", sid, e)
	}
	h.dismissHelp(t)
	h.quit()
	h.eventuallyDiagnosed(t, "destination cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
}

func TestSessionSwitchPreservesMapMembership(t *testing.T) {
	h := newHarness(t)
	h.helper = launchBinary(t, h)
	source := h.c.Session
	other := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "other", "sleep 10000")
	h.launch(t)
	s := h.newScreen()
	h.clickContent(t, s, h.windows[0])
	h.terminal.Write([]byte(">"))
	eventually(t, "palette open", func() bool { s.sync(); _, _, ok := s.find("Enter run"); return ok })
	h.terminal.Write([]byte("remove")) // remove the selected window from the map
	time.Sleep(100 * time.Millisecond)
	h.terminal.Write([]byte("\r"))
	eventually(t, "source window removed from map", func() bool { s.sync(); _, _, ok := s.find("Enter run"); return !ok })
	h.paletteChoose(t, s, "Switch to session other")
	h.c.Session = other
	eventually(t, "other session's map", func() bool { return h.host() != "" })
	h.dismissHelp(t)
	h.paletteChoose(t, s, "Switch to session fixture")
	h.c.Session = source
	eventually(t, "source membership restored", func() bool { return h.host() != "" })
	h.dismissHelp(t)
	h.terminal.Write([]byte(">"))
	eventually(t, "the window off the map is retained", func() bool { s.sync(); _, _, ok := s.find("Add to map"); return ok })
	h.terminal.Write([]byte("quit to"))
	time.Sleep(100 * time.Millisecond)
	h.terminal.Write([]byte("\r"))
	h.eventuallyDiagnosed(t, "membership switch cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
	if h.identity() != h.identities {
		t.Fatal("switching maps changed original panes or processes")
	}
}

func externalProgram(t *testing.T, base *harness, bin string) *harness {
	t.Helper()
	h := &harness{c: base.c, state: base.state, scratch: base.scratch, helper: bin}
	cmd := exec.Command(bin, "--socket", h.c.Server.Socket, "--state", h.state)
	cmd.Env = tmux.CleanEnv()
	var err error
	h.terminal, err = pty.StartWithSize(cmd, &pty.Winsize{Cols: 187, Rows: 53})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 32768)
		for {
			n, e := h.terminal.Read(buf)
			if n > 0 {
				h.mu.Lock()
				h.output.Write(buf[:n])
				h.mu.Unlock()
			}
			if e != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		h.terminal.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("terminal drain stuck")
		}
		if t.Failed() {
			os.WriteFile(h.scratch+"/external.ansi", []byte(h.text()), 0600)
		}
	})
	return h
}

func (h *harness) adoptMapClient(t *testing.T) {
	t.Helper()
	eventually(t, "attached map client", func() bool {
		if h.c.ServerPID == "" {
			h.c.ServerPID, _ = h.c.Server.Run("display-message", "-p", "#{pid}")
		}
		rows, _ := h.c.Server.Run("list-sessions", "-F", "#{session_id}")
		for _, sid := range strings.Fields(rows) {
			r, e := h.c.readHost(sid)
			if e == nil {
				h.c.Session, h.c.Client, h.c.ClientPID = r.Source, r.Client, r.ClientPID
				return true
			}
		}
		return false
	})
}

func TestPlainTerminalPickerExistingAndNewSession(t *testing.T) {
	for _, create := range []bool{false, true} {
		t.Run(fmt.Sprint("new=", create), func(t *testing.T) {
			base := newHarness(t)
			bin := launchBinary(t, base)
			// No names are special: a user session with a tool-like name stays listed.
			base.must(t, "rename-session", "-t", base.c.Session, "tw-map-user")
			h := externalProgram(t, base, bin)
			eventually(t, "session picker", func() bool {
				return strings.Contains(ansi.Strip(h.text()), "tw-map-user") && strings.Contains(ansi.Strip(h.text()), "+ New session")
			})
			if create {
				h.terminal.Write([]byte("\x1b[B"))
				time.Sleep(80 * time.Millisecond)
				h.terminal.Write([]byte("\r"))
			} else {
				h.click(5, 2)
			}
			h.adoptMapClient(t)
			if (h.c.Session == base.c.Session) == create {
				t.Fatalf("wrong selected session %s", h.c.Session)
			}
			eventually(t, "plain terminal map", func() bool { return h.host() != "" })
			h.dismissHelp(t)
			h.quit()
			h.eventuallyDiagnosed(t, "plain terminal quit", func() bool { return h.host() == "" && h.leftovers() == "" })
			if sid, _, e := h.c.clientLocation(); e != nil || sid != h.c.Session {
				t.Fatalf("quit did not retain attached terminal: %s %v", sid, e)
			}
			if base.identity() != base.identities {
				t.Fatal("plain launch changed source processes")
			}
		})
	}
}

func TestPlainTerminalReusesRunningMap(t *testing.T) {
	base := newHarness(t)
	base.helper = launchBinary(t, base)
	base.launch(t)
	host, hostSession := base.host(), base.hostSession()
	pid := base.must(t, "display-message", "-p", "-t", host, "#{pane_pid}")
	h := externalProgram(t, base, base.helper)
	eventually(t, "picker for running map", func() bool { return strings.Contains(ansi.Strip(h.text()), "+ New session") })
	if text := ansi.Strip(h.text()); strings.Contains(text, "tw-view-") || strings.Contains(text, "tw-map-") {
		t.Fatal("picker exposed owned sessions")
	}
	h.terminal.Write([]byte("\r"))
	eventually(t, "new terminal owns same map", func() bool {
		r, e := h.c.readHost(hostSession)
		if e != nil || r.ClientPID == base.c.ClientPID {
			return false
		}
		h.c.Client, h.c.ClientPID = r.Client, r.ClientPID
		return true
	})
	if h.host() != host || h.must(t, "display-message", "-p", "-t", host, "#{pane_pid}") != pid {
		t.Fatal("plain launch duplicated or restarted map")
	}
	if sid, _, e := base.c.clientLocation(); e != nil || sid != base.c.Session {
		t.Fatalf("previous terminal not returned: %s %v", sid, e)
	}
	s := h.newScreen()
	eventually(t, "reused map drawn", func() bool { _, _, ok := s.findBar("Focus"); return ok })
	h.quit()
	h.eventuallyDiagnosed(t, "plain reuse cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
}

func TestPlainTerminalWithoutServer(t *testing.T) {
	root, e := filepath.Abs("../../.scratch")
	if e != nil {
		t.Fatal(e)
	}
	dir, e := os.MkdirTemp(root, "launch-no-server-")
	if e != nil {
		t.Fatal(e)
	}
	base := &harness{scratch: dir, state: filepath.Join(dir, "state"), c: Context{Server: tmux.Server{Socket: fmt.Sprintf("tw-launch-%d-%d", os.Getpid(), time.Now().UnixNano())}}}
	t.Cleanup(func() {
		if e := base.c.Server.Discard(); e != nil {
			t.Error(e)
		}
	})
	bin := launchBinary(t, base)
	h := externalProgram(t, base, bin)
	h.adoptMapClient(t)
	h.c.ServerPID = h.must(t, "display-message", "-p", "#{pid}")
	eventually(t, "new server map", func() bool { return h.host() != "" })
	if strings.Contains(ansi.Strip(h.text()), "tireless-watcher · Sessions") {
		t.Fatal("no-server case showed picker")
	}
	h.dismissHelp(t)
	h.quit()
	h.eventuallyDiagnosed(t, "new server cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
	all, err := sessions(h.c.Server)
	if err != nil || len(all) != 1 {
		t.Fatalf("expected ordinary created session: %v %v", all, err)
	}
}

func TestPrintBindingAndFriendlyNonterminal(t *testing.T) {
	dir, e := filepath.Abs("../../.scratch")
	if e != nil {
		t.Fatal(e)
	}
	os.MkdirAll(dir, 0700)
	dir, e = os.MkdirTemp(dir, "launch-command-")
	if e != nil {
		t.Fatal(e)
	}
	h := &harness{scratch: dir}
	bin := launchBinary(t, h)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--print-binding"}, binding},
		{nil, "tireless-watcher: run in a terminal or use " + binding},
		{[]string{"unexpected"}, "tireless-watcher: run in a terminal or use " + binding},
		{[]string{"--unknown"}, "tireless-watcher: run in a terminal or use " + binding},
	} {
		cmd := exec.Command(bin, tc.args...)
		cmd.Env = tmux.CleanEnv()
		out, e := cmd.CombinedOutput()
		if e != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Errorf("%v: %q %v", tc.args, out, e)
		}
	}
}
