package canvas

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// These tests run the popup's real commands against a private tmux server (the
// harness's), through a map model with no terminal of its own.

// windowNames maps each window ID of Bob's session to its name, as tmux stores it.
// One display-message per window: a tab in a list-windows format makes tmux vis-escape
// the line, backslashes included.
func (h *harness) windowNames(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, id := range strings.Fields(h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")) {
		// q: keeps spaces and punctuation literal; the closing dot keeps Run's trim off them.
		out[id] = unquoteFormat(strings.TrimSuffix(h.must(t, "display-message", "-p", "-t", h.c.Session+":"+id, "#{q:window_name}."), "."))
	}
	return out
}

// popupModel is reviewModel with the layout store on a temp directory, read once.
func popupModel(t *testing.T, h *harness, dir string) (*Model, *time.Time) {
	t.Helper()
	m, now := reviewModel(t, h)
	m.layout, m.Viewport = loadLayout(dir)
	syncReview(t, m, now)
	m.compose()
	return m, now
}

func (m *Model) tileFor(t *testing.T, id string) *Tile {
	t.Helper()
	tile := m.tileByID(id)
	if tile == nil {
		t.Fatalf("no card for %s", id)
	}
	if !m.visible(tile) {
		t.Fatalf("card %s is off screen at %v", id, tile.at)
	}
	return tile
}

// choose right-clicks the card's title bar and picks an item by its label.
func (m *Model) choose(t *testing.T, id, label string) {
	t.Helper()
	tile := m.tileFor(t, id)
	x, y := m.titleCell(tile)
	rclick(m, x, y)
	if !m.tmenu.open || m.tmenu.id != id {
		t.Fatalf("right-click on %s's title bar opened %+v", id, m.tmenu)
	}
	row := popupRow(m, label)
	if row < 0 {
		t.Fatalf("no %q in the popup", label)
	}
	if cmd := lclick(m, m.tmenu.rect.x+3, row); cmd != nil {
		t.Fatalf("choosing %q ran something already", label)
	}
}

// Kill removes exactly the target window, by its ID and not its name, and nothing
// else in any session; every other window keeps its panes' processes.
func TestKillRemovesOnlyTheTargetWindow(t *testing.T) {
	h := newHarness(t)
	// Two windows with one name: a kill by name could take either.
	h.must(t, "rename-window", "-t", h.windows[1], "dup")
	h.must(t, "rename-window", "-t", h.windows[2], "dup")
	other := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "other-session", "-n", "dup", "sleep 10000")
	outside := h.must(t, "list-panes", "-s", "-t", other, "-F", "#{window_id} #{pane_pid}")
	m, _ := popupModel(t, h, t.TempDir())
	target := h.windows[2]
	before := h.geometry(t)

	m.choose(t, target, "Kill window")
	if h.windowNames(t)[target] == "" {
		t.Fatal("the window was killed before it was confirmed")
	}
	pressKey(m, "up") // to Kill
	cmd := pressKey(m, "enter")
	if cmd == nil {
		t.Fatal("confirming returned no command")
	}
	run(m, cmd)

	names := h.windowNames(t)
	if _, still := names[target]; still {
		t.Fatalf("the target window is still there: %v", names)
	}
	for _, w := range h.windows {
		if _, ok := names[w]; !ok && w != target {
			t.Fatalf("%s went with the target: %v", w, names)
		}
	}
	var want []string
	for _, line := range strings.Split(before, "\n") {
		if !strings.HasPrefix(line, target+" ") {
			want = append(want, line)
		}
	}
	if got := h.geometry(t); got != strings.Join(want, "\n") {
		t.Fatalf("another window or pane changed:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if got := h.must(t, "list-panes", "-s", "-t", other, "-F", "#{window_id} #{pane_pid}"); got != outside {
		t.Fatalf("another session changed: %q want %q", got, outside)
	}
	if m.tileByID(target) != nil || m.tileByID(h.windows[1]) == nil || m.tmenu.open || m.Err != nil {
		t.Fatalf("the card did not go like any closed window's: tile=%v menu=%v err=%v", m.tileByID(target), m.tmenu.open, m.Err)
	}
	if m.Selected >= 0 && m.selected().ID == target {
		t.Fatal("the dead card is still selected")
	}
}

// A window that vanished between the popup opening and the command is "reconcile
// now": nothing fatal, the card goes.
func TestVanishedWindowIsNeverFatal(t *testing.T) {
	h := newHarness(t)
	m, now := popupModel(t, h, t.TempDir())
	gone := h.windows[3]

	// Killed after the confirmation, before the command ran.
	m.choose(t, gone, "Kill window")
	pressKey(m, "up") // to Kill
	cmd := pressKey(m, "enter")
	h.must(t, "kill-window", "-t", h.c.Session+":"+gone)
	run(m, cmd)
	if m.Err != nil || m.tileByID(gone) != nil {
		t.Fatalf("err=%v tile=%v", m.Err, m.tileByID(gone))
	}

	// Renamed after the window went.
	gone = h.windows[1]
	m.choose(t, gone, "Rename")
	typed(m, "x")
	cmd = pressKey(m, "enter")
	h.must(t, "kill-window", "-t", h.c.Session+":"+gone)
	run(m, cmd)
	if m.Err != nil || m.tileByID(gone) != nil {
		t.Fatalf("rename of a vanished window: err=%v tile=%v", m.Err, m.tileByID(gone))
	}

	// Killed while the popup is open: the next read closes it.
	gone = h.windows[4]
	m.choose(t, gone, "Rename")
	h.must(t, "kill-window", "-t", h.c.Session+":"+gone)
	syncReview(t, m, now)
	if m.Err != nil || m.tmenu.open || m.tileByID(gone) != nil {
		t.Fatalf("popup of a vanished window: err=%v open=%v", m.Err, m.tmenu.open)
	}
}

// Whatever Bob types reaches tmux as the name: rename-window expands formats and
// would run #(commands), so the name goes in escaped, and a leading - is no flag.
func TestRenameStoresEveryNameLiterally(t *testing.T) {
	h := newHarness(t)
	m, _ := popupModel(t, h, t.TempDir())
	target := h.windows[1]
	marker := filepath.Join(h.scratch, "ran")
	// A window outside the map's session, renamed by hand for comparison.
	hand := h.must(t, "new-session", "-d", "-P", "-F", "#{window_id}", "-s", "hand", "sleep 10000")
	for _, name := range []string{
		"plain", "-x", "--", "a b  c", "a#b", "#{pid}", "#(touch " + marker + ")", "#", "##", "x##y",
		"#[fg=red]z", "##[x", "界 name 🪡", "ends with space ", " leads", "a,b}", "$HOME `date`",
		// Not here: a backslash. tmux itself stores each one doubled (window_set_name
		// vis-encodes the name), for a hand-typed rename-window as much as this one.
	} {
		cmd := m.renameWindow(m.tileFor(t, target), name)
		if msg := cmd(); msg.(tileOpDone).err != nil {
			t.Fatalf("rename to %q: %v", name, msg.(tileOpDone).err)
		}
		want := name
		if !strings.Contains(name, "#") {
			// With no # the map sends the name as typed, so it gets what a hand-typed
			// rename-window gets. tmux 3.4 stores a $ escaped as \$ (Linux Mint 22.3,
			// 2026-11-28); tmux 3.7b stores it as typed.
			h.must(t, "rename-window", "-t", hand, "--", name)
			want = unquoteFormat(strings.TrimSuffix(h.must(t, "display-message", "-p", "-t", hand, "#{q:window_name}."), "."))
		}
		if got := h.windowNames(t)[target]; got != want {
			t.Fatalf("typed %q, tmux stored %q, a hand-typed rename stores %q", name, got, want)
		}
	}
	time.Sleep(300 * time.Millisecond) // a #( command would have run by now
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a window name ran a shell command")
	}
}

// Rename acts on Bob's window by ID, the card title and the layout binding follow,
// and the new name restores the same place after a quit and relaunch.
func TestRenameFollowsTheLayoutAcrossSaveAndReload(t *testing.T) {
	h := newHarness(t)
	h.must(t, "rename-window", "-t", h.windows[1], "wanderer")
	h.must(t, "rename-window", "-t", h.windows[2], "wanderer") // same name: the ID decides
	dir := t.TempDir()
	m, _ := popupModel(t, h, dir)
	target := h.windows[2]
	tile := m.tileFor(t, target)
	tile.Layout.Geometry.Position = Point{120, 33}
	tile.Layout.Geometry.Reference = Size{44, 11}
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	// Only the windows the fixture named itself: the first one, and the map's host, are
	// automatically named by tmux after their running program, which changes under us.
	before := map[string]string{}
	for _, w := range h.windows[1:] {
		before[w] = h.windowNames(t)[w]
	}

	m.choose(t, target, "Rename")
	if string(m.tmenu.text) != "wanderer" {
		t.Fatalf("not prefilled: %q", string(m.tmenu.text))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	typed(m, "mapped home")
	run(m, pressKey(m, "enter"))

	names := h.windowNames(t)
	for id, name := range before {
		want := name
		if id == target {
			want = "mapped home"
		}
		if names[id] != want {
			t.Fatalf("window %s is %q, want %q (all: %v)", id, names[id], want, names)
		}
	}
	if tile.Name != "mapped home" || !strings.Contains(tile.displayName(), "mapped home") {
		t.Fatalf("the card title did not follow: %q", tile.displayName())
	}
	// The layout file keeps the card's place under its new name.
	data, err := os.ReadFile(filepath.Join(dir, "layout.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f layoutFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	saved := f.Windows["mapped home"]
	if len(saved) != 1 || saved[0].Geometry.Position != (Point{120, 33}) || saved[0].Geometry.Reference != (Size{44, 11}) {
		t.Fatalf("layout under the new name: %+v", f.Windows)
	}
	if len(f.Windows["wanderer"]) != 1 {
		t.Fatalf("the other wanderer lost its record: %+v", f.Windows)
	}

	// A new map over the same state finds the card where it was.
	m2, _ := popupModel(t, h, dir)
	t2 := m2.tileByID(target)
	if t2 == nil || t2.Name != "mapped home" || t2.Layout.Geometry != tile.Layout.Geometry {
		t.Fatalf("after reload: %+v", t2)
	}
}

// Killing the last window of Bob's session is allowed, and it ends the session: the
// question has said so, and the map, which can no longer read it, stops.
func TestKillingTheLastWindowEndsTheSession(t *testing.T) {
	h := newHarness(t)
	m, now := popupModel(t, h, t.TempDir())
	keep := h.windows[4]
	for _, w := range append(append([]string{}, h.windows[:4]...), m.Host) {
		h.must(t, "kill-window", "-t", h.c.Session+":"+w)
	}
	syncReview(t, m, now)
	if m.sessionWindows != 1 || len(m.Tiles) != 1 {
		t.Fatalf("setup: %d windows in the session, %d cards", m.sessionWindows, len(m.Tiles))
	}
	m.Away = false // the harness's host window went too, so the read said Bob is elsewhere
	m.markAll()
	m.compose()
	m.choose(t, keep, "Kill window")
	if !m.tmenu.last || !strings.Contains(ansi.Strip(m.view), "closes the map") {
		t.Fatal("the question does not say it is the last window")
	}
	if cmd := pressKey(m, "enter"); cmd != nil || m.tmenu.open {
		t.Fatal("Enter on the default killed the last window")
	}
	m.choose(t, keep, "Kill window")
	pressKey(m, "up") // to Kill
	cmd := pressKey(m, "enter")
	if cmd == nil {
		t.Fatal("the kill was blocked")
	}
	run(m, cmd)
	if _, err := h.c.Server.Run("has-session", "-t", h.c.Session); err == nil {
		t.Fatal("the session survived its last window")
	}
	if m.Err == nil {
		t.Fatal("the map did not stop with its session")
	}
}
