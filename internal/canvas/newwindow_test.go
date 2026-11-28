package canvas

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// newWindowModel is tmenuModel with the output seam recording every command and
// answering as tmux would: a window list for list-windows, an ID for new-window.
func newWindowModel() (*Model, *[]string) {
	m, _ := tmenuModel()
	var calls []string
	m.tmuxOut = func(args ...string) (string, error) {
		calls = append(calls, strings.Join(args, "|"))
		if args[0] == "list-windows" {
			return "0\n1\n4\n2", nil
		}
		return "@9", nil
	}
	return m, &calls
}

// created runs the command an input returned and returns what it reported.
func created(t *testing.T, cmd tea.Cmd) newWindowDone {
	t.Helper()
	if cmd == nil {
		t.Fatal("the input returned no command")
	}
	done, ok := cmd().(newWindowDone)
	if !ok {
		t.Fatalf("the command did not report a new window")
	}
	return done
}

const wantRead = "list-windows|-t|$1|-F|#{window_index}"

// With a card selected the command is session-qualified, detached, starts in the
// card's active pane's directory, and asks for the card to sit right of the selected
// one (@tw-place, spent once read) in the same tmux command line. It sets no
// @tw-origin: that would nest the window under the selected one in the tree, and `c`
// makes a top-level window.
func TestNewWindowKeyBuildsTheTaggedCommand(t *testing.T) {
	m, calls := newWindowModel()
	m.Tiles[1].Panes = []Pane{{ID: "%7", Path: "/other"}, {ID: "%8", Active: true, Path: "/work/a b#1"}}
	m.selectAndRaise(m.Tiles[1])

	done := created(t, pressKey(m, "c"))
	if done.err != nil || done.id != "@9" {
		t.Fatalf("reported %+v", done)
	}
	want := []string{wantRead,
		// index 5: one past the highest (4), never a gap (3)
		"new-window|-d|-P|-F|#{window_id}|-c|/work/a b##1|-t|$1:5|;|set-option|-w|-t|$1:5|@tw-place|right-of:@2"}
	if strings.Join(*calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(*calls, "\n"), strings.Join(want, "\n"))
	}
}

// With no card selected there is no tag and no start directory: the session default.
func TestNewWindowWithNothingSelectedTagsNothing(t *testing.T) {
	m, calls := newWindowModel()
	if m.selected() != nil {
		t.Fatal("setup: a card is selected")
	}
	created(t, pressKey(m, "c"))
	if got, want := strings.Join(*calls, "\n"), "new-window|-d|-P|-F|#{window_id}|-t|$1:"; got != want {
		t.Fatalf("commands:\n%s\nwant:\n%s", got, want)
	}
}

// A card whose panes report no directory gives the session default too.
func TestNewWindowWithoutAPanePathOmitsStartDirectory(t *testing.T) {
	m, calls := newWindowModel()
	m.selectAndRaise(m.Tiles[0])
	created(t, pressKey(m, "c"))
	if got := (*calls)[len(*calls)-1]; strings.Contains(got, "-c|") || !strings.Contains(got, "@tw-place|right-of:@1") {
		t.Fatalf("command %q", got)
	}
}

// The palette's row, by Enter and by click, and the `c` key run the same action. The bar's
// `+ New` button is gone (Bob, 2026-11-26).
func TestNewWindowFromThePaletteRowAndTheKey(t *testing.T) {
	cases := map[string]func(m *Model) tea.Cmd{
		"key c": func(m *Model) tea.Cmd { return pressKey(m, "c") },
		"palette, typed, Enter": func(m *Model) tea.Cmd {
			key(m, ">")
			for _, r := range "new win" {
				pressKey(m, string(r))
			}
			return pressKey(m, "enter")
		},
		"palette row, click": func(m *Model) tea.Cmd {
			key(m, ">")
			m.compose()
			y := visiblePaletteRow(m, "New window")
			if y < 0 {
				t.Fatal("no New window row drawn")
			}
			return clickTool(m, m.pal.rect.x+6, y)
		},
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			m, calls := newWindowModel()
			m.selectAndRaise(m.Tiles[2])
			created(t, input(m))
			if m.pal.open {
				t.Error("the palette stayed open")
			}
			if n := len(*calls); n != 2 || !strings.Contains((*calls)[1], "|set-option|-w|-t|$1:5|@tw-place|right-of:@3") {
				t.Fatalf("commands %q", *calls)
			}
		})
	}
}

// A failing tmux is no crash: the report carries the error and nothing is selected.
func TestNewWindowReportsTmuxFailure(t *testing.T) {
	m, _ := newWindowModel()
	m.tmuxOut = func(args ...string) (string, error) { return "", os.ErrNotExist }
	if done := created(t, pressKey(m, "c")); done.err == nil || done.id != "" {
		t.Fatalf("reported %+v", done)
	}
}

func stripView(m *Model) string {
	m.compose()
	return ansi.Strip(m.view)
}

// --- on a real tmux server ------------------------------------------------------------

func tagOf(t *testing.T, h *harness, id string) string {
	t.Helper()
	return optionOf(t, h, id, "@tw-origin")
}

func optionOf(t *testing.T, h *harness, id, option string) string {
	t.Helper()
	return h.must(t, "show-options", "-wqv", "-t", h.c.Session+":"+id, option)
}

// The key makes one window in Bob's session, in the selected card's directory; its card
// appears beside the selected card and is selected, and the window carries no
// @tw-origin, @tw-parent or leftover @tw-place (it is top-level, and the request to sit
// beside the selected card was spent when the map read it); Bob's session stays on the
// window it was on; no window changes size.
func TestNewWindowOnTmuxPlacesBesideTheSelectedCardAndSelectsIt(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		origin := h.newWindow(t, "-d", "-c", dir)
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		h.must(t, "select-window", "-t", h.c.Session+":"+h.windows[0])
		src := m.tileByID(origin)
		m.selectAndRaise(src)
		before := h.geometry(t)
		active := h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}")
		have := h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")

		m.Away = false // Bob is on the map: keys reach it (the harness has no client there)
		run(m, pressKey(m, "c"))

		var fresh []string
		for _, id := range strings.Fields(h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")) {
			if !strings.Contains(have, id) {
				fresh = append(fresh, id)
			}
		}
		if len(fresh) != 1 {
			t.Fatalf("new windows in Bob's session: %v", fresh)
		}
		id := fresh[0]
		for _, o := range []string{"@tw-origin", "@tw-parent", "@tw-place"} {
			if got := optionOf(t, h, id, o); got != "" {
				t.Errorf("%s on a window made with c: %q", o, got)
			}
		}
		if p := m.family().parentOf(m.tileByID(id)); p != nil {
			t.Errorf("a window made with c nests under %s: it should be top-level", p.ID)
		}
		path, _ := filepath.EvalSymlinks(h.must(t, "display-message", "-p", "-t", h.c.Session+":"+id, "#{pane_current_path}"))
		if path != dir {
			t.Errorf("start directory %q, want %q", path, dir)
		}
		besideOnly(t, m, right, id, src, m.tileByID(h.windows[0]))
		if sel := m.selected(); sel == nil || sel.ID != id {
			t.Errorf("selected %s, want the new card %s", tid(m.selected()), id)
		}
		if got := h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}"); got != active {
			t.Errorf("Bob's session moved from %s to %s: the window was not made detached", active, got)
		}
		if after := h.geometry(t); !strings.HasPrefix(after, before) {
			t.Errorf("an existing window or pane changed:\n%s\nbefore:\n%s", after, before)
		}
	})
}

// With nothing selected the window carries no tag, and the new card is selected.
func TestNewWindowOnTmuxWithNothingSelected(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		have := h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")
		m.Away = false // Bob is on the map: keys reach it (the harness has no client there)
		run(m, pressKey(m, "c"))
		var fresh []string
		for _, id := range strings.Fields(h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")) {
			if !strings.Contains(have, id) {
				fresh = append(fresh, id)
			}
		}
		if len(fresh) != 1 {
			t.Fatalf("new windows: %v", fresh)
		}
		if got := tagOf(t, h, fresh[0]); got != "" {
			t.Errorf("tag %q on a window made with nothing selected", got)
		}
		if sel := m.selected(); sel == nil || sel.ID != fresh[0] {
			t.Errorf("selected %s, want the new card %s", tid(m.selected()), fresh[0])
		}
	})
}

// Where tmux would have filled a gap in the numbering, the request still lands on the
// new window and on no other (a target such as the session's last window would tag
// the wrong one, and that window's card would move beside the selected one).
func TestNewWindowTagsOnlyTheNewWindowWhenNumbersHaveAGap(t *testing.T) {
	h, m, right := originWorld(t, "1")
	h.must(t, "set-option", "-g", "renumber-windows", "off")
	h.must(t, "kill-window", "-t", h.c.Session+":"+h.windows[1])
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	m.selectAndRaise(m.tileByID(h.windows[2]))
	have := h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")
	before := map[string]Point{}
	for _, tl := range m.Tiles {
		before[tl.ID] = tl.Layout.Geometry.Position
	}

	m.Away = false // Bob is on the map: keys reach it (the harness has no client there)
	run(m, pressKey(m, "c"))

	fresh := 0
	for _, id := range strings.Fields(h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")) {
		tl := m.tileByID(id)
		if tl == nil {
			if id == m.Host {
				continue // the map's own window has no card
			}
			t.Fatalf("no card for %s", id)
		}
		if strings.Contains(have, id) {
			if tl.Layout.Geometry.Position != before[id] {
				t.Errorf("existing card %s moved from %v to %v", id, before[id], tl.Layout.Geometry.Position)
			}
			continue
		}
		fresh++
		if got := tl.Layout.Geometry.Position.X; got != right(m.tileByID(h.windows[2])) {
			t.Errorf("new card %s at x=%d, want right of %s (x=%d)", id, got, h.windows[2], right(m.tileByID(h.windows[2])))
		}
	}
	if fresh != 1 {
		t.Errorf("%d new windows, want 1", fresh)
	}
	for _, id := range strings.Fields(h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")) {
		for _, o := range []string{"@tw-origin", "@tw-parent", "@tw-place"} {
			if got := optionOf(t, h, id, o); got != "" {
				t.Errorf("%s on %s: %q, want none", o, id, got)
			}
		}
	}
}

// --- C: a child of the selected window (window-tree) -----------------------------------

// `C` makes the window as a child of the selected one: @tw-parent names it by exact ID,
// and @tw-place asks for its card right of the card at the end of that window's row (the
// window itself while it has no children), so the new card lands after its siblings. It
// sets no @tw-origin: that would read as belonging.
func TestNewChildWindowBuildsTheParentedCommand(t *testing.T) {
	m, calls := newWindowModel()
	m.selectAndRaise(m.Tiles[1])
	done := created(t, pressKey(m, "C"))
	if done.err != nil || done.id != "@9" {
		t.Fatalf("reported %+v", done)
	}
	want := []string{wantRead,
		"new-window|-d|-P|-F|#{window_id}|-t|$1:5|;|set-option|-w|-t|$1:5|@tw-parent|@2|;|set-option|-w|-t|$1:5|@tw-place|right-of:@2"}
	if strings.Join(*calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(*calls, "\n"), strings.Join(want, "\n"))
	}
}

// The new child goes after the rightmost child the window already has, wherever Bob has
// dragged them.
func TestNewChildWindowGoesAtTheEndOfTheRow(t *testing.T) {
	m, calls := newWindowModel()
	// tmenuModel's cards: @1, @2, @3. Make @2 and @3 children of @1; @3 is the one on the right.
	m.Tiles[1].parent, m.Tiles[2].parent = "@1", "@1"
	m.Tiles[1].Layout.Geometry.Position.X = 200
	m.Tiles[2].Layout.Geometry.Position.X = 100
	m.refreshStatuses()
	m.selectAndRaise(m.Tiles[0])
	created(t, pressKey(m, "C"))
	if got := (*calls)[len(*calls)-1]; !strings.HasSuffix(got, "@tw-parent|@1|;|set-option|-w|-t|$1:5|@tw-place|right-of:@2") {
		t.Fatalf("command %q: want the place right of the rightmost child @2", got)
	}
}

// With nothing selected there is no parent to name: C makes a top-level window.
func TestNewChildWindowWithNothingSelectedMakesATopLevelWindow(t *testing.T) {
	m, calls := newWindowModel()
	created(t, pressKey(m, "C"))
	if got, want := strings.Join(*calls, "\n"), "new-window|-d|-P|-F|#{window_id}|-t|$1:"; got != want {
		t.Fatalf("commands:\n%s\nwant:\n%s", got, want)
	}
}

// On a real server: C makes one window, detached, a child of the selected one, its card
// after the selected card's existing children, selected; nothing else changes. The
// parent is stored in tmux by exact ID, so it survives a restart of the map.
func TestNewChildWindowOnTmux(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		parent := m.tileByID(h.windows[2])
		have := h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")
		active := h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}")
		before := h.geometry(t)
		m.selectAndRaise(parent)
		m.Away = false // Bob is on the map: keys reach it (the harness has no client there)

		done := created(t, pressKey(m, "C"))
		if done.err != nil {
			t.Fatalf("C failed: %v", done.err)
		}
		m.Update(done)
		first := freshWindow(t, h, have)
		if got := optionOf(t, h, first, "@tw-parent"); got != parent.ID {
			t.Errorf("@tw-parent on the new window: %q, want %s", got, parent.ID)
		}
		for _, o := range []string{"@tw-place", "@tw-origin"} {
			if got := optionOf(t, h, first, o); got != "" {
				t.Errorf("%s on the new child: %q (a request that is spent, and no origin)", o, got)
			}
		}
		if p := m.family().parentOf(m.tileByID(first)); p == nil || p.ID != parent.ID {
			t.Errorf("the new window nests under %v, want %s", p, parent.ID)
		}
		besideOnly(t, m, right, first, parent, m.tileByID(h.windows[0]))
		if sel := m.selected(); sel == nil || sel.ID != first {
			t.Errorf("selected %s, want the new card %s", tid(m.selected()), first)
		}
		if got := h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}"); got != active {
			t.Errorf("Bob's session moved from %s to %s: the window was not made detached", active, got)
		}
		if after := h.geometry(t); !strings.HasPrefix(after, before) {
			t.Errorf("an existing window or pane changed:\n%s\nbefore:\n%s", after, before)
		}

		// A second child from the parent goes after the first.
		have = h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")
		m.selectAndRaise(parent)
		m.Away = false // the reading after the first press found Bob's session off the map again
		run(m, pressKey(m, "C"))
		second := freshWindow(t, h, have)
		if got := optionOf(t, h, second, "@tw-parent"); got != parent.ID {
			t.Errorf("@tw-parent on the second child: %q, want %s", got, parent.ID)
		}
		if got := optionOf(t, h, second, "@tw-origin"); got != "" {
			t.Errorf("@tw-origin on the second child: %q, want none", got)
		}
		if a, b := m.tileByID(first), m.tileByID(second); b.Layout.Geometry.Position.X <= a.Layout.Geometry.Position.X {
			t.Errorf("the second child at x=%d is not after the first at x=%d", b.Layout.Geometry.Position.X, a.Layout.Geometry.Position.X)
		}
		// An orchestrator in the first child tags its row's first window @tw-origin with it
		// (ai-kit's orchestrate): that window belongs to the child, and the child's own
		// parent is still the window C was pressed on (review H2).
		w := h.newWindow(t, "-d", "-t", h.c.Session+":")
		h.must(t, "set-option", "-w", "-t", w, "@tw-origin", first)
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		if p := m.family().parentOf(m.tileByID(w)); p == nil || p.ID != first {
			t.Errorf("a row window tagged @tw-origin %s nests under %v, want %s", first, p, first)
		}
		if p := m.family().parentOf(m.tileByID(first)); p == nil || p.ID != parent.ID {
			t.Errorf("the child nests under %v, want %s", p, parent.ID)
		}
		// The parent goes: its children are top-level (an origin the map wrote for placement
		// would have re-nested the later one under the first; review M1).
		h.must(t, "kill-window", "-t", h.c.Session+":"+parent.ID)
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		for _, c := range []string{first, second} {
			if p := m.family().parentOf(m.tileByID(c)); p != nil {
				t.Errorf("%s nests under %s after its parent went, want top-level", c, p.ID)
			}
		}
	})
}

// freshWindow is the one window in Bob's session that was not in have.
func freshWindow(t *testing.T, h *harness, have string) string {
	t.Helper()
	var fresh []string
	for _, id := range strings.Fields(h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_id}")) {
		if !strings.Contains(have, id) {
			fresh = append(fresh, id)
		}
	}
	if len(fresh) != 1 {
		t.Fatalf("new windows in Bob's session: %v", fresh)
	}
	return fresh[0]
}

// C is on the key table.
func TestChildKeyIsInTheKeyTable(t *testing.T) {
	found := false
	for _, r := range keyTableRows() {
		if strings.Contains(r[0], "C") && strings.Contains(r[1], "child") {
			found = true
		}
	}
	if !found {
		t.Error("the key table does not name C")
	}
}

// TW_NEW_WINDOW_PLACEMENT=free holds for c and C with a card selected: the command asks for
// no place, and C still declares the parent (review L4).
func TestNewWindowPlacementFreeAsksForNoPlace(t *testing.T) {
	for _, key := range []string{"c", "C"} {
		t.Run(key, func(t *testing.T) {
			m, calls := newWindowModel()
			m.placement = "free"
			m.selectAndRaise(m.Tiles[1])
			created(t, pressKey(m, key))
			got := (*calls)[len(*calls)-1]
			if strings.Contains(got, "@tw-place") {
				t.Errorf("command %q asks for a place under free placement", got)
			}
			if hasParent := strings.Contains(got, "@tw-parent|@2"); hasParent != (key == "C") {
				t.Errorf("command %q: @tw-parent present=%v for %s", got, hasParent, key)
			}
		})
	}
}

// The bar has no `+ New` button any more: new window is `c` and the palette's row.
func TestTheBarHasNoNewButton(t *testing.T) {
	m, _ := mouseModel()
	m.Width = 120
	m.compose()
	for _, z := range m.bar {
		if z.key == "new" {
			t.Fatal("the bar still has a New button")
		}
	}
	if strings.Contains(strings.Split(stripView(m), "\n")[0], "+ New") {
		t.Fatal("the bar still says + New")
	}
}
