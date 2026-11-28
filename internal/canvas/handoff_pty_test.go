package canvas

import (
	"fmt"
	"os/exec"
	"testing"
	"time"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

func (h *harness) barClick(t *testing.T, s *screen, label string) {
	t.Helper()
	var x int
	eventually(t, label+" bar", func() bool { var ok bool; x, _, ok = s.findBar(label); return ok })
	h.click(x, 0)
}

func (h *harness) anotherClient(t *testing.T, target string) *harness {
	t.Helper()
	n := &harness{c: Context{Server: h.c.Server, ServerPID: h.c.ServerPID, Session: h.c.Session}, state: h.state, helper: h.helper, scratch: h.scratch, windows: h.windows, identities: h.identities}
	n.attach(t, target)
	return n
}

func TestMapClientHandoffAndHostAlias(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	host, session := h.host(), h.hostSession()
	// A binding expanded inside the host supplies its session, not the source.
	inside := h.c
	inside.Session = session
	inside.Server = tmux.Server{Path: h.must(t, "display-message", "-p", "#{socket_path}")}
	if e := Launch(inside, h.state, h.helper); e != nil {
		t.Fatal(e)
	}
	if h.host() != host {
		t.Fatal("host alias duplicated map")
	}
	n := h.anotherClient(t, h.c.Session)
	if e := Launch(n.c, h.state, h.helper); e != nil {
		t.Fatal(e)
	}
	eventually(t, "new invoker", func() bool { r, e := n.c.readHost(session); return e == nil && r.ClientPID == n.c.ClientPID })
	if sid, _, e := h.c.clientLocation(); e != nil || sid != h.c.Session {
		t.Fatalf("previous client not returned: %s %v", sid, e)
	}
	eventually(t, "same map on new client", func() bool { sid, w, e := n.c.clientLocation(); return e == nil && sid == session && w == host })
	s := n.newScreen()
	eventually(t, "menu bar on new client", func() bool { _, _, ok := s.findBar("Focus"); return ok })
	n.quit()
	n.eventuallyDiagnosed(t, "handoff cleanup", func() bool { return n.host() == "" && n.leftovers() == "" })
	if sid, w, e := n.c.clientLocation(); e != nil || sid != n.c.Session || w != n.windows[0] {
		t.Fatalf("new invoker not returned: %s %s %v", sid, w, e)
	}
	if h.identity() != h.identities {
		t.Fatal("handoff changed source")
	}
}

func TestHostCrashRecoveryFromAnotherClientPreservesForeignResources(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	oldSession, oldWindow := h.hostSession(), h.host()
	r, e := h.c.readHost(oldSession)
	if e != nil {
		t.Fatal(e)
	}
	foreign := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "tw-map-lookalike", "-e", "TW_MAP_SCOPE=someone-else", "sleep 10000")
	h.must(t, "bind-key", "-T", "tw-map-foreign", "Any", "display-message", "foreign")
	foreignKeys := h.must(t, "list-keys", "-T", "tw-map-foreign")
	pid := h.must(t, "display-message", "-p", "-t", oldWindow, "#{pane_pid}")
	if e := exec.Command("kill", "-KILL", pid).Run(); e != nil {
		t.Fatal(e)
	}
	eventually(t, "dead host for recovery", func() bool { return h.must(t, "display-message", "-p", "-t", oldWindow, "#{pane_dead}") == "1" })
	n := h.anotherClient(t, h.c.Session)
	n.c.Server = tmux.Server{Path: h.must(t, "display-message", "-p", "#{socket_path}")}
	n.launch(t)
	if n.host() == oldWindow || n.hostSession() == oldSession {
		t.Fatal("reused crashed host")
	}
	if _, e := h.c.Server.Run("list-keys", "-T", r.table()); e == nil {
		t.Fatal("stale host table remains")
	}
	if sid, _, e := h.c.clientLocation(); e != nil || sid != h.c.Session {
		t.Fatalf("old client not restored: %s %v", sid, e)
	}
	n.quit()
	n.eventuallyDiagnosed(t, "recovery cleanup", func() bool { return n.host() == "" && n.leftovers() == "" })
	if h.must(t, "show-environment", "-t", foreign, "TW_MAP_SCOPE") != "TW_MAP_SCOPE=someone-else" || h.must(t, "list-keys", "-T", "tw-map-foreign") != foreignKeys || h.identity() != h.identities {
		t.Fatal("recovery touched a foreign resource or source pane")
	}
}

func TestMarkedHostBootstrapRecovery(t *testing.T) {
	h := newHarness(t)
	for _, tableCreated := range []bool{false, true} {
		r := hostRecord{Source: h.c.Session, Scope: h.c.scope(), Instance: "0123456789abcdef01234567", Client: h.c.Client, ClientPID: h.c.ClientPID, Origin: h.windows[0]}
		sid := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "tw-map-bootstrap", "-e", "TW_MAP_SCOPE="+r.Scope, "-e", "TW_MAP_HOST="+r.value(), "sleep 10000")
		if tableCreated {
			h.must(t, "bind-key", "-T", r.table(), "Any", "send-keys")
		}
		h.must(t, "switch-client", "-c", h.c.Client, "-t", sid)
		if e := recoverOwned(h.c, h.c.scope()); e != nil {
			t.Fatal(e)
		}
		if got := h.must(t, "list-sessions", "-F", "#{session_id}"); got != h.c.Session {
			t.Fatalf("bootstrap session leaked: %s", got)
		}
		if _, e := h.c.Server.Run("list-keys", "-T", r.table()); e == nil {
			t.Fatal("bootstrap table leaked")
		}
		if h.identity() != h.identities {
			t.Fatal("bootstrap changed source")
		}
	}
}

func TestQuitAndDetachReturnsBeforePlainAttach(t *testing.T) {
	for _, byMouse := range []bool{false, true} {
		t.Run(fmt.Sprint("mouse=", byMouse), func(t *testing.T) {
			h := newHarness(t)
			bindings := h.must(t, "list-keys")
			h.launch(t)
			s := h.newScreen()
			eventually(t, "menu bar", func() bool { _, _, ok := s.findBar("Focus"); return ok })
			h.terminal.Write([]byte(">"))
			eventually(t, "both exits", func() bool { _, _, q := s.find("Quit to tmux"); _, _, d := s.find("Quit and detach"); return q && d })
			if byMouse {
				x, y, ok := s.find("Quit and detach")
				if !ok {
					t.Fatal("missing detach row")
				}
				h.click(x, y)
			} else {
				h.terminal.Write([]byte("detach"))
				time.Sleep(100 * time.Millisecond)
				h.terminal.Write([]byte("\r"))
			}
			h.eventuallyDiagnosed(t, "detach cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
			if _, _, e := h.c.clientLocation(); e == nil {
				t.Fatal("invoking client stayed attached")
			}
			if h.identity() != h.identities || h.must(t, "list-keys") != bindings {
				t.Fatal("detach changed source or leaked table")
			}
			if got := h.must(t, "list-sessions", "-F", "#{session_id}"); got != h.c.Session {
				t.Fatalf("owned session remains: %s", got)
			}
			n := h.anotherClient(t, "") // deliberately ordinary `tmux attach`, no target
			if sid, w, e := n.c.clientLocation(); e != nil || sid != h.c.Session || w != h.windows[0] {
				t.Fatalf("plain attach: %s %s %v", sid, w, e)
			}
			// Ordinary tmux prefix works again after either exit.
			n.terminal.Write([]byte("\x02"))
			time.Sleep(80 * time.Millisecond)
			n.terminal.Write([]byte("n"))
			eventually(t, "native prefix after attach", func() bool { _, w, e := n.c.clientLocation(); return e == nil && w == h.windows[1] })

		})
	}
}
