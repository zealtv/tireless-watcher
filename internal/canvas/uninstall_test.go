package canvas

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// uninstallBed is a private tmux server with one ordinary session, a temporary
// state directory filled the way the map fills it, and a HOME of its own (so the
// printed hints read the test's files, never Bob's).
type uninstallBed struct {
	c     Context
	state string
	home  string
}

func newUninstallBed(t *testing.T) *uninstallBed {
	t.Helper()
	if _, e := exec.LookPath("tmux"); e != nil {
		t.Skip("tmux unavailable")
	}
	b := &uninstallBed{state: filepath.Join(t.TempDir(), "state"), home: t.TempDir()}
	t.Setenv("HOME", b.home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", filepath.Join(b.home, "xdg-state")) // never Bob's, even if --state were lost
	t.Setenv("CODEX_HOME", "")
	t.Setenv("TMUX", "")
	b.c.Server = tmux.Server{Socket: fmt.Sprintf("tw-uninstall-test-%d-%d", os.Getpid(), time.Now().UnixNano())}
	b.c.Session = b.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "work", "sleep 100000")
	t.Cleanup(func() {
		if e := b.c.Server.Discard(); e != nil {
			t.Error(e)
		}
	})
	b.c.ServerPID = b.must(t, "display-message", "-p", "#{pid}")
	b.must(t, "set-option", "-g", "remain-on-exit", "on")
	fill(t, b.state)
	return b
}

func (b *uninstallBed) must(t *testing.T, args ...string) string {
	t.Helper()
	s, e := b.c.Server.Run(args...)
	if e != nil {
		t.Fatal(e)
	}
	return s
}

func (b *uninstallBed) run(t *testing.T, extra ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	e := runUninstall(append([]string{"--socket", b.c.Server.Socket, "--state", b.state}, extra...), &out)
	return out.String(), e
}

// sessions is every session on the server, by name.
func (b *uninstallBed) sessions(t *testing.T) map[string]bool {
	t.Helper()
	got := map[string]bool{}
	for _, n := range strings.Fields(b.must(t, "list-sessions", "-F", "#{session_name}")) {
		got[n] = true
	}
	return got
}

// table is the bindings of one key table. It filters the whole list, since tmux's
// `list-keys -T <table>` leaves out an `Any` binding.
func (b *uninstallBed) table(t *testing.T, name string) string {
	t.Helper()
	var rows []string
	for _, line := range strings.Split(b.must(t, "list-keys"), "\n") {
		if f := strings.Fields(line); len(f) > 2 && f[1] == "-T" && f[2] == name {
			rows = append(rows, line)
		}
	}
	return strings.Join(rows, "\n")
}

func instanceToken(t *testing.T) string {
	t.Helper()
	token := make([]byte, 12)
	if _, e := rand.Read(token); e != nil {
		t.Fatal(e)
	}
	return hex.EncodeToString(token)
}

// testLayoutKey and otherLayoutKey are layout directory names in the map's shape
// (layoutDir's sha256, in hex).
const (
	testLayoutKey  = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	otherLayoutKey = "60303ae22b998861bce3b28f33eec1be758a213c86c93c076dbe9f558c11c752"
)

// fill gives a state directory what the map writes there: a scope lock, two layouts
// (one with the live-tile backup) and two glance files.
func fill(t *testing.T, state string) {
	t.Helper()
	writeTree(t, state, map[string]string{
		"0123456789abcdef01234567.lock":                                   "",
		"layouts/" + testLayoutKey + "/layout.json":                       "{}",
		"layouts/" + testLayoutKey + "/cards.json":                        "{}",
		"layouts/" + otherLayoutKey + "/layout.json":                      "{}",
		"layouts/" + otherLayoutKey + "/layout.pre-cards-1764300000.json": "{}",
		"glance/4242/%3":  ":agent;ok:● ready\n",
		"glance/4242/%12": ":htop\n",
	})
}

// writeTree writes each path (relative to dir) with its body, making its directories.
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for path, body := range files {
		p := filepath.Join(dir, path)
		if e := os.MkdirAll(filepath.Dir(p), 0o700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(body), 0o600); e != nil {
			t.Fatal(e)
		}
	}
}

// ownedHost makes what a map killed with kill -9 leaves under remain-on-exit: its
// host session, with both creation-time markers and a dead pane, and its key table.
func (b *uninstallBed) ownedHost(t *testing.T) (name, table string) {
	t.Helper()
	r := hostRecord{Source: b.c.Session, Scope: b.c.scope(), Instance: instanceToken(t), Client: "/dev/ttys999", ClientPID: "1", Origin: "@0"}
	b.must(t, "new-session", "-d", "-s", "tw-map-"+r.Instance, "-e", "TW_MAP_SCOPE="+r.Scope, "-e", "TW_MAP_HOST="+r.value(), "true")
	b.must(t, "bind-key", "-T", r.table(), "Any", "send-keys")
	return "tw-map-" + r.Instance, r.table()
}

// Uninstall removes the tool's leftovers on the server, by marker and exact ID, and
// the tool's files in the state directory, and nothing that only looks like them.
func TestUninstallRemovesOnlyWhatTheToolMade(t *testing.T) {
	b := newUninstallBed(t)
	owned, ownedTable := b.ownedHost(t)
	// A launch that died after new-session: the scope marker and a bootstrap sleep.
	b.must(t, "new-session", "-d", "-s", "tw-map-abandoned", "-e", "TW_MAP_SCOPE="+b.c.scope(), "sleep 100000")
	// A host table whose session went first (review M5).
	orphan := "tw-map-" + instanceToken(t)
	b.must(t, "bind-key", "-T", orphan, "Any", "send-keys")

	// Look-alikes, none of them the tool's:
	twin := "tw-map-" + instanceToken(t) // a session named like a host, with no marker
	b.must(t, "new-session", "-d", "-s", twin, "sleep 100000")
	b.must(t, "bind-key", "-T", twin, "Any", "send-keys") // and a host-shaped table of that live name
	b.must(t, "new-session", "-d", "-s", "foreign-scope", "-e", "TW_MAP_SCOPE="+instanceToken(t), "sleep 100000")
	forged := hostRecord{Source: b.c.Session, Scope: instanceToken(t), Instance: instanceToken(t), Client: "/dev/ttys9", ClientPID: "1", Origin: "@0"}
	b.must(t, "new-session", "-d", "-s", "tw-map-"+forged.Instance, "-e", "TW_MAP_SCOPE="+forged.Scope, "-e", "TW_MAP_HOST="+forged.value(), "true")
	busy := "tw-map-" + instanceToken(t) // a host-shaped table that binds more than a host's
	b.must(t, "bind-key", "-T", busy, "Any", "send-keys")
	b.must(t, "bind-key", "-T", busy, "x", "display-message", "mine")
	// In the state directory, entries named or placed like the tool's that it never
	// writes there (review M1): each survives, and the report names it.
	lookalikes := map[string]string{
		"notes.txt":                     "Bob's",
		"zzzzzzzzzzzzzzzzzzzzzzzz.lock": "not a scope",
		"layouts/notes/x":               "Bob's",
		"layouts/README":                "Bob's",
		"layouts/" + strings.Repeat("e", 64) + "/layout.json": "{}",
		"layouts/" + strings.Repeat("e", 64) + "/extra.txt":   "Bob's",
		"glance/x/y":        "Bob's",
		"glance/4242/notes": "Bob's",
	}
	writeTree(t, b.state, lookalikes)
	keptNames := []string{"notes.txt", "zzzzzzzzzzzzzzzzzzzzzzzz.lock", "layouts/notes/", "layouts/README", "layouts/" + strings.Repeat("e", 64) + "/", "glance/x/", "glance/4242/notes"}
	if e := os.WriteFile(filepath.Join(b.home, ".tmux.conf"), []byte(binding+"\n"), 0o600); e != nil {
		t.Fatal(e)
	}

	before := b.sessions(t)
	out, e := b.run(t, "--dry-run")
	if e != nil {
		t.Fatalf("dry run: %v\n%s", e, out)
	}
	for _, want := range append([]string{"Would remove:", owned, ownedTable, "tw-map-abandoned", orphan, "2 layouts in", "2 glance files in", "rm ", binding, "~/.tmux.conf", "tireless-watcher appears in ~/.tmux.conf", "tireless-watcher hook"}, keptNames...) {
		if !strings.Contains(out, want) {
			t.Errorf("dry run does not say %q:\n%s", want, out)
		}
	}
	if got := b.sessions(t); len(got) != len(before) || b.table(t, orphan) == "" {
		t.Fatalf("the dry run removed something: %v", got)
	}
	if _, e := os.Stat(filepath.Join(b.state, "glance", "4242", "%3")); e != nil {
		t.Fatalf("the dry run removed state: %v", e)
	}

	out, e = b.run(t)
	if e != nil {
		t.Fatalf("uninstall: %v\n%s", e, out)
	}
	got := b.sessions(t)
	for _, gone := range []string{owned, "tw-map-abandoned"} {
		if got[gone] {
			t.Errorf("left the tool's session %s", gone)
		}
	}
	for _, kept := range []string{"work", twin, "foreign-scope", "tw-map-" + forged.Instance} {
		if !got[kept] {
			t.Errorf("removed %s, which is not the tool's", kept)
		}
	}
	for _, gone := range []string{ownedTable, orphan} {
		if b.table(t, gone) != "" {
			t.Errorf("left the tool's key table %s", gone)
		}
	}
	if !strings.Contains(b.table(t, twin), "send-keys") {
		t.Errorf("removed the table of live session %s", twin)
	}
	if !strings.Contains(b.table(t, busy), "mine") || !strings.Contains(b.table(t, busy), "send-keys") {
		t.Errorf("changed table %s, which binds more than a host's: %q", busy, b.table(t, busy))
	}
	if got, want := stateTree(t, b.state), sortedKeys(lookalikes); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("state directory holds:\n%s\nwant only the look-alikes:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(out, "Removed:") || !strings.Contains(out, "Kept in "+b.state) || !strings.Contains(out, "2 layouts in") {
		t.Errorf("report:\n%s", out)
	}
	for _, want := range keptNames {
		if !strings.Contains(out, want) {
			t.Errorf("report does not name %q as kept:\n%s", want, out)
		}
	}

	// With nothing of anyone else's in it, the state directory itself goes, and a
	// second run finds nothing on the server.
	if e := os.RemoveAll(b.state); e != nil {
		t.Fatal(e)
	}
	fill(t, b.state)
	if out, e = b.run(t); e != nil {
		t.Fatalf("second uninstall: %v\n%s", e, out)
	}
	if _, e := os.Stat(b.state); !os.IsNotExist(e) {
		t.Errorf("state directory still there: %v", e)
	}
	if !strings.Contains(out, "Nothing of the tool's was on tmux server") || !strings.Contains(out, b.state+"/layouts/ (2 layouts)") || !strings.Contains(out, b.state+"/glance/ (2 glance files)") || !strings.Contains(out, "  "+b.state+"/\n") {
		t.Errorf("second report:\n%s", out)
	}

	// A third run, with the state directory gone, reports no removal it did not make
	// (linux-run, 2026-11-28: it said "Removed: <state>/").
	if out, e = b.run(t); e != nil {
		t.Fatalf("third uninstall: %v\n%s", e, out)
	}
	if strings.Contains(out, b.state+"/") || !strings.Contains(out, "Removed:\n  nothing\n") || !strings.Contains(out, "Nothing of the tool's was in "+b.state+".") {
		t.Errorf("third report:\n%s", out)
	}
}

// stateTree is every file under dir, relative to it, sorted.
func stateTree(t *testing.T, dir string) []string {
	t.Helper()
	var got []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, e error) error {
		if e == nil && !d.IsDir() {
			r, _ := filepath.Rel(dir, p)
			got = append(got, r)
		}
		return nil
	})
	sort.Strings(got)
	return got
}

func sortedKeys(m map[string]string) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// A lock another process holds in the state directory is a map or launcher at
// work, perhaps on another server: uninstall refuses and removes nothing.
func TestUninstallRefusesWhileTheStateIsLocked(t *testing.T) {
	b := newUninstallBed(t)
	owned, _ := b.ownedHost(t)
	f, e := lock(b.state, "0123456789abcdef01234567")
	if e != nil {
		t.Fatal(e)
	}
	defer unlock(f)
	out, e := b.run(t)
	if e == nil || !strings.Contains(e.Error(), "> then q then Enter") {
		t.Fatalf("uninstall did not refuse: %v\n%s", e, out)
	}
	if !b.sessions(t)[owned] {
		t.Error("removed a host session while refusing")
	}
	if _, e := os.Stat(filepath.Join(b.state, "layouts", testLayoutKey, "layout.json")); e != nil {
		t.Errorf("removed state while refusing: %v", e)
	}
}

// A timeout is tmux not answering, never "not there" or "not ours": uninstall stops
// with nothing removed, and says to try again (glean:read-a-tmux-timeout-as-no-answer).
func TestUninstallRemovesNothingWhenTmuxDoesNotAnswer(t *testing.T) {
	arm, fired, setServer := stallShim(t, "show-environment", 1)
	b := newUninstallBed(t)
	owned, table := b.ownedHost(t)
	setServer(b.c.ServerPID)
	arm()
	out, e := b.run(t)
	if !fired() {
		t.Fatal("the shim never stopped the server: the test did not exercise the stall")
	}
	if e == nil || !strings.Contains(e.Error(), "did not answer, so nothing was removed") {
		t.Fatalf("uninstall went on past a timeout: %v\n%s", e, out)
	}
	eventually(t, "the server answering again", func() bool { _, e := b.c.Server.Run("display-message", "-p", "."); return e == nil })
	if !b.sessions(t)[owned] || b.table(t, table) == "" {
		t.Error("removed the host after a timeout")
	}
	if _, e := os.Stat(filepath.Join(b.state, "glance", "4242", "%3")); e != nil {
		t.Errorf("removed state after a timeout: %v", e)
	}
}

// With no server at the socket, uninstall still removes the state and says it looked
// nowhere else.
func TestUninstallWithNoServer(t *testing.T) {
	b := newUninstallBed(t)
	b.c.Server.Run("kill-server")
	out, e := b.run(t)
	if e != nil {
		t.Fatalf("uninstall: %v\n%s", e, out)
	}
	if !strings.Contains(out, "No tmux server runs at") {
		t.Errorf("report:\n%s", out)
	}
	if _, e := os.Stat(b.state); !os.IsNotExist(e) {
		t.Errorf("state directory still there: %v", e)
	}
}

// While a real map runs on the server, uninstall refuses and says how to quit it;
// once the map has quit, it goes ahead.
func TestUninstallRefusesWhileAMapRuns(t *testing.T) {
	h := newHarness(t)
	t.Setenv("HOME", t.TempDir())
	h.launch(t)
	host := h.hostSession()
	var out bytes.Buffer
	e := runUninstall([]string{"--socket", h.c.Server.Socket, "--state", h.state}, &out)
	if e == nil || !strings.Contains(e.Error(), "a map is running") || !strings.Contains(e.Error(), "> then q then Enter") {
		t.Fatalf("uninstall did not refuse: %v\n%s", e, out.String())
	}
	if h.hostSession() != host {
		t.Fatal("uninstall touched the running map's host")
	}
	if _, e := os.Stat(h.state); e != nil {
		t.Fatalf("uninstall touched the running map's state: %v", e)
	}
	h.quit()
	eventually(t, "the map gone", func() bool { return h.host() == "" && h.leftovers() == "" })
	out.Reset()
	if e := runUninstall([]string{"--socket", h.c.Server.Socket, "--state", h.state}, &out); e != nil {
		t.Fatalf("uninstall after quitting: %v\n%s", e, out.String())
	}
	if _, e := os.Stat(h.state); !os.IsNotExist(e) {
		t.Errorf("state directory still there: %v", e)
	}
	if h.identity() != h.identities {
		t.Fatal("uninstall changed the user's windows")
	}
}
