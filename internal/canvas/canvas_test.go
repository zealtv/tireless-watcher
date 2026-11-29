package canvas

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
	"github.com/zealtv/tireless-watcher/internal/tmux"
)

func TestMapHelper(t *testing.T) {
	if os.Getenv("TW_MAP_HELPER") != "1" {
		return
	}
	for i, s := range os.Args {
		if s == "--" {
			if p := os.Getenv("TW_MAP_CPUPROFILE"); p != "" { // measurement only (cards_measure_test.go)
				if f, e := os.Create(p); e == nil {
					_ = pprof.StartCPUProfile(f)
				}
			}
			e := Run(os.Args[i+1:])
			pprof.StopCPUProfile()
			if e != nil {
				fmt.Fprintln(os.Stderr, e)
				os.Exit(1)
			}
			os.Exit(0)
		}
	}
	os.Exit(2)
}
func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	end := time.Now().Add(7 * time.Second)
	for time.Now().Before(end) {
		if f() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("deadline: %s", what)
}

// eventuallyDiagnosed is eventually plus a failure report: before failing it
// writes the tmux client state, the process table and Go goroutine stacks of the
// map process (SIGQUIT) under the scratch directory, so a timeout can be told
// apart as lost input, a blocked event loop or a blocked cleanup.
func (h *harness) eventuallyDiagnosed(t *testing.T, what string, f func() bool) {
	t.Helper()
	end := time.Now().Add(7 * time.Second)
	for time.Now().Before(end) {
		if f() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	clients, _ := h.c.Server.Run("list-clients", "-F", "#{client_name} #{client_pid} #{session_name}")
	windows, _ := h.c.Server.Run("list-windows", "-a", "-F", "#{session_name} #{window_id} #{window_name} #{pane_dead} #{pane_pid}")
	ps, _ := exec.Command("ps", "-axo", "pid,ppid,state,command").Output()
	modes, _ := h.c.Server.Run("list-panes", "-a", "-F", "#{session_name} #{pane_id} in_mode=#{pane_in_mode} #{pane_mode}")
	messages, _ := h.c.Server.Run("show-messages", "-t", h.c.Client)
	var report strings.Builder
	fmt.Fprintf(&report, "clients:\n%s\nwindows:\n%s\nmodes:\n%s\nmessages:\n%s\nps:\n", clients, windows, modes, messages)
	for _, line := range strings.Split(string(ps), "\n") {
		if !strings.Contains(line, h.scratch) && !strings.Contains(line, "TestMapHelper") && !strings.Contains(line, h.c.Server.Socket) {
			continue
		}
		report.WriteString(line + "\n")
		if strings.Contains(line, "TestMapHelper") && strings.Contains(line, "serve") {
			if f := strings.Fields(line); len(f) > 0 {
				exec.Command("kill", "-QUIT", f[0]).Run()
			}
		}
	}
	time.Sleep(time.Second)
	stacks, _ := os.ReadFile(h.scratch + "/keys.log")
	os.WriteFile(h.scratch+"/diagnosis.txt", []byte(report.String()+"\nhelper stderr:\n"+string(stacks)), 0600)
	t.Fatalf("deadline: %s; diagnosis in %s/diagnosis.txt", what, h.scratch)
}

type harness struct {
	c                      Context
	state, helper, scratch string
	windows                []string
	identities             string
	terminal               *os.File
	rows                   uint16 // the invoking client's height; 0 means 53
	mu                     sync.Mutex
	output                 strings.Builder
	// The last mouse press sgr sent: tmux 3.4's click timer (sgr, mouse_pty_test.go).
	pressed    bool
	lastButton int
	lastPress  time.Time
}

func (h *harness) text() string { h.mu.Lock(); defer h.mu.Unlock(); return h.output.String() }
func (h *harness) must(t *testing.T, args ...string) string {
	t.Helper()
	s, e := h.c.Server.Run(args...)
	if e != nil {
		t.Fatal(e)
	}
	return s
}

// clientNames is every client on the server, by name and PID: a map must add none
// (cards have no clients; the map switches the invoking client and nothing else).
func (h *harness) clientNames(t *testing.T) string {
	t.Helper()
	rows := strings.Fields(h.must(t, "list-clients", "-F", "#{client_name}|#{client_pid}"))
	sort.Strings(rows)
	return strings.Join(rows, "\n")
}

// leftovers is what a map that has gone must not leave on the server: a host
// session of this scope, or a key table named like a host's with no session. The
// second is what a killed map left for the life of the server (review M5), and no
// other check here saw it.
func (h *harness) leftovers() string {
	var rows []string
	sessions, _ := h.c.Server.Run("list-sessions", "-F", "#{session_name}\t#{TW_MAP_SCOPE}")
	live := map[string]bool{}
	for _, r := range strings.Split(sessions, "\n") {
		p := strings.Split(r, "\t")
		live[p[0]] = true
		if len(p) == 2 && p[1] == h.c.scope() {
			rows = append(rows, "session "+p[0])
		}
	}
	keys, _ := h.c.Server.Run("list-keys")
	seen := map[string]bool{}
	for _, line := range strings.Split(keys, "\n") {
		f := strings.Fields(line)
		for i := 0; i+1 < len(f); i++ {
			if f[i] == "-T" {
				if t := f[i+1]; hostTable.MatchString(t) && !live[t] && !seen[t] {
					seen[t] = true
					rows = append(rows, "key table "+t)
				}
				break
			}
		}
	}
	return strings.Join(rows, "\n")
}
func (h *harness) host() string {
	rows, _ := h.c.Server.Run("list-panes", "-a", "-F", "#{window_id}\t#{@tw_map_scope}")
	for _, row := range strings.Split(rows, "\n") {
		p := strings.Split(row, "\t")
		if len(p) == 2 && p[1] == h.c.scope() {
			return p[0]
		}
	}
	return ""
}
func (h *harness) hostSession() string {
	sids, _ := h.c.Server.Run("list-sessions", "-F", "#{session_id}")
	for _, sid := range strings.Fields(sids) {
		if r, e := h.c.readHost(sid); e == nil && r.Scope == h.c.scope() {
			return sid
		}
	}
	return ""
}
func (h *harness) identity() string {
	var all []string
	for _, w := range h.windows {
		s, _ := h.c.Server.Run("list-panes", "-t", h.c.Session+":"+w, "-F", "#{window_id} #{pane_id} #{pane_pid}")
		all = append(all, s)
	}
	return strings.Join(all, "\n")
}
func (h *harness) launch(t *testing.T) {
	t.Helper()
	clients := h.clientNames(t)
	if e := Launch(h.c, h.state, h.helper); e != nil {
		t.Fatal(e)
	}
	eventually(t, "map host", func() bool { return h.host() != "" })
	h.dismissHelp(t)
	if got := h.clientNames(t); got != clients {
		t.Fatalf("launching changed the clients:\n%s\nwas:\n%s", got, clients)
	}
}
func (h *harness) dismissHelp(t *testing.T) {
	t.Helper()
	s := h.newScreen()
	eventually(t, "launch help ready", func() bool { _, _, ok := s.find("Map controls"); return ok })
	h.terminal.Write([]byte(" "))
	eventually(t, "launch help dismissed", func() bool { _, _, ok := s.find("Map controls"); return !ok })
}

func newHarness(t *testing.T) *harness {
	return newHarnessColour(t, true)
}

// Colour assertions get an explicit helper environment, independent of the
// invoking test shell. The no-colour integration test opts out.
func newHarnessColour(t *testing.T, colour bool) *harness { return newHarnessSized(t, colour, 0) }

// newHarnessRows is a harness whose invoking client is rows tall (0: 53).
func newHarnessRows(t *testing.T, rows uint16) *harness { return newHarnessSized(t, true, rows) }

func newHarnessSized(t *testing.T, colour bool, rows uint16) *harness {
	t.Helper()
	if _, e := exec.LookPath("tmux"); e != nil {
		t.Skip("tmux unavailable")
	}
	root, e := filepath.Abs("../..")
	if e != nil {
		t.Fatal(e)
	}
	os.MkdirAll(filepath.Join(root, ".scratch"), 0700)
	scratch, e := os.MkdirTemp(filepath.Join(root, ".scratch"), "canvas-test-")
	if e != nil {
		t.Fatal(e)
	}
	h := &harness{rows: rows, scratch: scratch, state: filepath.Join(scratch, "state"), helper: filepath.Join(scratch, "helper")}
	h.c.Server = tmux.Server{Socket: fmt.Sprintf("tw-canvas-test-%d-%d", os.Getpid(), time.Now().UnixNano())}
	// Named, not left to automatic-rename: tmux 3.4 renamed it from stty to cat at
	// a later event, mid-test, and the saved layout's window names moved with it
	// (TestNativeEntryAndBindingReturnEndToEnd on spectre, 2026-11-28).
	h.c.Session = h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "fixture", "-n", "cat", "-x", "187", "-y", "53", "stty raw -echo; printf '\\033[?1000h\\033[?1002h\\033[?1003h\\033[?1006hINPUT_READY'; cat > "+quote(scratch+"/keys"))
	t.Cleanup(func() {
		if e := h.c.Server.Discard(); e != nil {
			t.Error(e)
		}
	})
	h.c.ServerPID = h.must(t, "display-message", "-p", "#{pid}")
	h.must(t, "set-option", "-g", "remain-on-exit", "on")
	h.must(t, "set-option", "-t", h.c.Session, "status", "off")
	// The outer pty never answers tmux's terminal queries, so tmux 3.4 gives it no RGB
	// feature and draws the map's truecolour cells in their nearest 256 colours (client_
	// termfeatures on spectre, 2026-11-28). Bob's terminal answers; say so for this one.
	h.must(t, "set-option", "-as", "terminal-features", ",xterm-256color:RGB")
	h.windows = append(h.windows, h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}"))
	for i := 1; i < 5; i++ {
		cmd := "sleep 10000"
		if i < 3 {
			cmd = "while :; do printf '\\033[3" + fmt.Sprint(i) + "mline 界 🪡\\033[0m\\n'; sleep .1; done"
		}
		w := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", fmt.Sprintf("varied-%d", i), cmd)
		h.windows = append(h.windows, w)
		if i%2 == 1 {
			h.must(t, "split-window", "-d", "-h", "-t", h.c.Session+":"+w, "cat")
		}
		if i == 4 {
			h.must(t, "split-window", "-d", "-v", "-t", h.c.Session+":"+w, "sleep 10000")
			h.must(t, "split-window", "-d", "-h", "-t", h.c.Session+":"+w, "cat")
		}
	}
	h.identities = h.identity()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	colourEnv := "unset NO_COLOR CLICOLOR\nexport CLICOLOR_FORCE=1\n"
	if !colour {
		colourEnv = "export NO_COLOR=1\nunset CLICOLOR_FORCE\n"
	}
	if e = os.WriteFile(h.helper, []byte("#!/bin/sh\n"+colourEnv+"export TW_MAP_HELPER=1\nexec "+quote(exe)+" -test.run=^TestMapHelper$ -- \"$@\" 2>>"+quote(scratch+"/keys.log")+"\n"), 0700); e != nil {
		t.Fatal(e)
	}
	h.attach(t, h.c.Session)
	return h
}

func (h *harness) attach(t *testing.T, target string) {
	t.Helper()
	var e error
	args := []string{"attach"}
	if target != "" {
		args = append(args, "-t", target)
	}
	primary := exec.Command("tmux", h.c.Server.Args(args...)...)
	primary.Env = tmux.CleanEnv()
	rows := h.rows
	if rows == 0 {
		rows = 53
	}
	h.terminal, e = pty.StartWithSize(primary, &pty.Winsize{Cols: 187, Rows: rows})
	if e != nil {
		t.Fatal(e)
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
		primary.Process.Kill()
		primary.Wait()
		h.terminal.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("primary drain stuck")
		}
	})
	eventually(t, "invoking client", func() bool {
		rows, _ := h.c.Server.Run("list-clients", "-F", "#{client_name}\t#{client_pid}")
		for _, row := range strings.Split(rows, "\n") {
			p := strings.Split(row, "\t")
			if len(p) == 2 && p[1] == strconv.Itoa(primary.Process.Pid) {
				h.c.Client, h.c.ClientPID = p[0], p[1]
				return true
			}
		}
		return false
	})
	t.Cleanup(func() {
		if t.Failed() {
			text := h.text()
			os.WriteFile(h.scratch+"/terminal.ansi", []byte(text), 0600)
			t.Logf("terminal tail: %q; full log %s/terminal.ansi", text[max(0, len(text)-2500):], h.scratch)
		}
	})
}

// quit leaves the map through its palette: `>` opens it, q picks "Quit to tmux" and
// Enter runs it.
func (h *harness) quit() {
	h.terminal.Write([]byte(">"))
	time.Sleep(200 * time.Millisecond)
	h.terminal.Write([]byte("q"))
	time.Sleep(100 * time.Millisecond)
	h.terminal.Write([]byte("\r"))
}

// paletteChoose opens the command palette (`>`), waits until it is drawn, and clicks
// the row that has label.
func (h *harness) paletteChoose(t *testing.T, s *screen, label string) {
	t.Helper()
	h.terminal.Write([]byte(">"))
	eventually(t, "palette open", func() bool { s.sync(); _, _, ok := s.find("Enter run"); return ok })
	var x, y int
	eventually(t, "palette row "+label, func() bool {
		var ok bool
		x, y, ok = s.find(label)
		return ok
	})
	h.click(x+1, y)
}

func TestFiveCardProcessLifecycle(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	eventually(t, "top bar", func() bool {
		text := ansi.Strip(h.text())
		return strings.Contains(text, "Focus") && strings.Contains(text, "Fit")
	})
	host := h.host()
	if host == "" {
		t.Fatal("missing marked host")
	}
	if e := Launch(h.c, h.state, h.helper); e != nil {
		t.Fatal(e)
	}
	alias := h.c
	alias.Server = tmux.Server{Path: h.must(t, "display-message", "-p", "#{socket_path}")}
	if e := Launch(alias, h.state, h.helper); e != nil {
		t.Fatal(e)
	}
	if e := Launch(h.c, filepath.Join(h.scratch, "alternate-lock-path"), h.helper); e != nil {
		t.Fatal(e)
	}
	if h.host() != host {
		t.Fatal("binding created a duplicate host")
	}
	// Bob leaves the map for each window in tmux itself and comes back: tmux sizes
	// the window to his client, and no source identity changes.
	for _, w := range h.windows {
		h.must(t, "switch-client", "-c", h.c.Client, "-t", h.c.Session+":"+w)
		eventually(t, "away", func() bool { cur, e := h.c.Validate(); return e == nil && cur == w })
		eventually(t, "native size", func() bool {
			return h.must(t, "display-message", "-p", "-t", h.c.Session+":"+w, "#{window_width}x#{window_height}") == "187x53"
		})
		clients := h.clientNames(t)
		if e := Launch(h.c, h.state, h.helper); e != nil {
			t.Fatal(e)
		}
		eventually(t, "back on the map", func() bool { cur, e := h.c.Validate(); return e == nil && cur == host })
		if got := h.clientNames(t); got != clients {
			t.Fatalf("returning to the map changed the clients:\n%s\nwas:\n%s", got, clients)
		}
		if h.identity() != h.identities {
			t.Fatal("panes or processes changed")
		}
	}
	// Click a card: it is selected. Keys the map has not assigned (q is typed into the palette,
	// not the map's) do nothing, and nothing reaches the window behind it.
	// (keys_pty_test.go drives the keys that are assigned.)
	h.click(10, 6)
	time.Sleep(200 * time.Millisecond)
	h.terminal.Write([]byte("q;iz?\x11"))
	time.Sleep(300 * time.Millisecond)
	if b, _ := os.ReadFile(h.scratch + "/keys"); len(b) != 0 {
		t.Fatalf("keys reached a window through the map: %q", b)
	}
	if h.host() != host {
		t.Fatal("a stray key (q) quit the map")
	}
	// `>` opens the palette; Esc closes it, and neither types anything into a window.
	// A lone Esc takes a while to arrive while the client is new (tmux joins it to the next
	// key), so wait for its effect on screen before sending anything else
	// (glean:wait-for-each-keys-effect-in-pty-tests).
	s := h.newScreen()
	h.terminal.Write([]byte(">"))
	eventually(t, "palette", func() bool { s.sync(); _, _, ok := s.find("Enter run"); return ok })
	h.terminal.Write([]byte("\x1b"))
	eventually(t, "palette closed by Esc", func() bool { s.sync(); _, _, ok := s.find("Enter run"); return !ok })
	time.Sleep(300 * time.Millisecond)
	if b, _ := os.ReadFile(h.scratch + "/keys"); len(b) != 0 {
		t.Fatalf("the palette's keys reached a window: %q", b)
	}
	// Rename, open and close windows while the map runs.
	h.must(t, "rename-window", "-t", h.c.Session+":"+h.windows[0], "renamed 界")
	w := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "newcomer", "cat")
	onScreen := func(sub string) bool { _, _, ok := s.find(sub); return ok }
	h.terminal.Write([]byte("s")) // the sidebar lists every window, wherever its card lies
	eventually(t, "the new window in the sidebar", func() bool { s.sync(); return onScreen("newcomer") })
	h.must(t, "kill-window", "-t", h.c.Session+":"+w)
	eventually(t, "the closed window gone from the sidebar", func() bool {
		s.sync()
		return onScreen("renamed 界") && !onScreen("newcomer")
	})
	h.quit()
	h.eventuallyDiagnosed(t, "explicit host cleanup with remain-on-exit", func() bool { return h.host() == "" && h.leftovers() == "" })
	if h.identity() != h.identities {
		t.Fatal("identity changed on quit")
	}
	if sessions := h.must(t, "list-sessions", "-F", "#{session_id}"); sessions != h.c.Session {
		t.Fatalf("leaked sessions %s", sessions)
	}
}
func TestFailureAndCrashRecovery(t *testing.T) {
	h := newHarness(t)
	for _, failure := range []string{"SIGTERM", "SIGINT", "SIGKILL", "detach"} {
		t.Run(failure, func(t *testing.T) {
			h.launch(t)
			host := h.host()
			// The pane runs `sh -c "serve; rescue"`: the signals go to serve, the map
			// itself (what pkill, the OOM killer or a crash reaches). The shell's pid is
			// the pane's; the SIGKILL case takes it down too, so that no rescue runs and
			// a stale host is left for the next launch to recover. The killed-map tests
			// (killed_map_test.go) cover rescue.
			shell := h.must(t, "display-message", "-p", "-t", h.hostSession()+":"+host, "#{pane_pid}")
			pid := strconv.Itoa(serveProcess(t, h))
			if failure == "detach" {
				other := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "other", "sleep 10000")
				h.must(t, "switch-client", "-c", h.c.Client, "-t", other)
				eventually(t, "session-switch cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
				h.must(t, "switch-client", "-c", h.c.Client, "-t", h.c.Session)
				h.must(t, "kill-session", "-t", other)
			} else {
				signal := "-" + failure
				if failure == "SIGKILL" {
					// The shell first: once it is dead the pane's hangup may take serve
					// before the second kill, which is then allowed to find it gone.
					exec.Command("kill", signal, shell, pid).Run()
				} else if e := exec.Command("kill", signal, pid).Run(); e != nil {
					t.Fatal(e)
				}
				if failure == "SIGKILL" {
					eventually(t, "dead marked host", func() bool {
						dead, _ := h.c.Server.Run("display-message", "-p", "-t", h.hostSession()+":"+host, "#{pane_dead}")
						return dead == "1"
					})
					sessions := h.must(t, "list-sessions", "-F", "#{session_id}")
					if len(strings.Fields(sessions)) < 2 {
						t.Fatal("crash recovery test needs stale sessions")
					}
					h.launch(t)
					if h.host() == host {
						t.Fatal("stale host reused")
					}
					h.quit()
				}
				eventually(t, "bounded failure cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
			}
			if h.identity() != h.identities {
				t.Fatal("failure changed originals")
			}
		})
	}
	// Revalidate PID and attachment before creating anything.
	bad := h.c
	bad.ClientPID = "99999999"
	if e := Launch(bad, h.state, h.helper); e == nil {
		t.Fatal("accepted replacement client")
	}
	bad = h.c
	bad.ServerPID = "99999999"
	if e := Launch(bad, h.state, h.helper); e == nil {
		t.Fatal("accepted replacement server")
	}
}
func TestCellClipping(t *testing.T) {
	var src, dst uv.Buffer
	src.Resize(6, 1)
	dst.Resize(4, 1)
	src.SetCell(1, 0, &uv.Cell{Content: "界", Width: 2})
	src.SetCell(4, 0, &uv.Cell{Content: "🪡", Width: 2})
	blit(&dst, &src, -2, 0, 0, 0, 3, 1)
	if got := dst.String(); strings.Contains(got, "界") || strings.Contains(got, "🪡") {
		t.Fatalf("clipped glyph leaked %q", got)
	}
	dst.Resize(6, 1)
	blit(&dst, &src, 0, 0, 0, 0, 6, 1)
	if !strings.Contains(dst.String(), "界") || !strings.Contains(dst.String(), "🪡") {
		t.Fatal("complete glyph lost")
	}
}

func TestBootstrapRecoveryAndForeignResources(t *testing.T) {
	h := newHarness(t)
	scope := h.c.scope()
	// A host session whose launch died before it wrote its record: it carries the
	// scope marker and nothing else. (The host used to be a window of Bob's own
	// session; that shape, and its recovery, went with review L1.)
	host := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "tw-map-abandoned", "-e", "TW_MAP_SCOPE="+scope, "sleep 100000")
	foreign := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "foreign-view", "-e", "TW_MAP_SCOPE=someone-else", "sleep 100000")
	if e := recoverOwned(h.c, scope); e != nil {
		t.Fatal(e)
	}
	for _, sid := range strings.Fields(h.must(t, "list-sessions", "-F", "#{session_id}")) {
		if sid == host {
			t.Fatal("creation-time host leaked")
		}
	}
	if got := h.must(t, "show-environment", "-t", foreign, "TW_MAP_SCOPE"); got != "TW_MAP_SCOPE=someone-else" {
		t.Fatal("foreign session changed")
	}
	if h.identity() != h.identities {
		t.Fatal("bootstrap recovery changed originals")
	}
}
