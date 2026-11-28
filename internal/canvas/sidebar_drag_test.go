package canvas

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// sidebar-drag-and-drop (2026-11-27): a row dropped on another becomes its child, on the
// foot top-level; a drop on itself or its own descendant, or anywhere else, writes nothing.

// dragModel is treeSide (A @1; B @2 under A; C @3 under B; D @4 top-level, two lines a
// row: A on screen row 1, B on 3, C on 5, D on 7) with every tmux call recorded.
func dragModel() (*Model, *[]string) {
	m := treeSide()
	var calls []string
	m.tmuxRun = func(args ...string) error { calls = append(calls, strings.Join(args, "|")); return nil }
	return m, &calls
}

// rowY is the screen row of the first line of window id's sidebar row.
func rowY(t *testing.T, m *Model, id string) int {
	t.Helper()
	lns, _ := m.sidebarShape(len(m.sidebarRows()))
	for i, r := range m.sidebarRows() {
		if r.tile.ID == id {
			return 1 + (i-m.sidebar.scroll)*lns
		}
	}
	t.Fatalf("no row for %s", id)
	return 0
}

// rowDragTo presses at (x0, y0), moves through the cells given and releases at the last. It
// returns the command the release gave, run at once so its tmux call shows in calls.
func rowDragTo(m *Model, x0, y0 int, via ...[2]int) {
	m.Update(ev(tea.MouseActionPress, tea.MouseButtonLeft, x0, y0))
	for _, c := range via {
		m.Update(ev(tea.MouseActionMotion, tea.MouseButtonLeft, c[0], c[1]))
	}
	end := via[len(via)-1]
	_, cmd := m.Update(ev(tea.MouseActionRelease, tea.MouseButtonLeft, end[0], end[1]))
	if cmd != nil {
		cmd() // the tmux write; its result is not fed back (no server here)
	}
}

func treeOf(m *Model) string { return parents(m) }

// A row dropped onto another makes its window that one's child: @tw-parent is written on
// the dropped window by ID, and the sidebar shows the new tree at once, the new parent's
// family open.
func TestDropOnARowMakesItsChild(t *testing.T) {
	m, calls := dragModel()
	m.sidebar.folded = map[string]bool{"@1": true}
	m.markAll()
	m.compose()
	// A is folded: its row heads D's drop. D is on row 2 now (A, then D).
	rowDragTo(m, 5, rowY(t, m, "@4"), [2]int{5, rowY(t, m, "@4") + 1}, [2]int{5, rowY(t, m, "@1")})
	if got := strings.Join(*calls, " ; "); got != "set-option|-w|-t|:@4|@tw-parent|@1" {
		t.Fatalf("tmux calls %q", got)
	}
	if got := treeOf(m); got != "@2>@1 @3>@2 @4>@1" {
		t.Fatalf("tree %q", got)
	}
	if got := rowNames(m); got != "A B C D" || m.sidebar.folded["@1"] {
		t.Fatalf("rows %q, A folded %v: the family should open to show the dropped window", got, m.sidebar.folded["@1"])
	}
}

// A drag is not a click: nothing is selected, filled or entered, and the card stays put.
func TestRowDragSelectsAndMovesNothing(t *testing.T) {
	m, _ := dragModel()
	sel, pos, z, v := m.Selected, m.Tiles[3].Layout.Geometry, m.zoom(), m.Viewport
	rowDragTo(m, 5, rowY(t, m, "@4"), [2]int{5, rowY(t, m, "@4") + 2}, [2]int{5, rowY(t, m, "@1")})
	if m.Selected != sel || m.Tiles[3].Layout.Geometry != pos || m.zoom() != z || m.Viewport != v {
		t.Fatalf("a row drag changed the selection (%d→%d), the card, or the camera", sel, m.Selected)
	}
	if !m.lastClick.at.IsZero() {
		t.Error("a drag left a click behind that a second click could pair with")
	}
}

// A row dropped on the blank space under the list makes it top-level, by writing @tw-parent
// as none: unsetting it would give the window back to its @tw-origin chain.
func TestDropOnTheBlankFootMakesItTopLevel(t *testing.T) {
	m, calls := dragModel()
	rowDragTo(m, 5, rowY(t, m, "@3"), [2]int{5, rowY(t, m, "@3") + 2}, [2]int{5, 20})
	if got := strings.Join(*calls, " ; "); got != "set-option|-w|-t|:@3|@tw-parent|none" {
		t.Fatalf("tmux calls %q", got)
	}
	if got := treeOf(m); got != "@2>@1" {
		t.Fatalf("tree %q, want C top-level", got)
	}
}

// With the list filling the height there is no blank: the foot's heading takes the drop too.
func TestDropOnTheOffTheMapHeadingMakesItTopLevel(t *testing.T) {
	m, off := footModel()
	_ = off
	m.Tiles[1].parent = "@1" // beta under alpha
	var calls []string
	m.tmuxRun = func(args ...string) error { calls = append(calls, strings.Join(args, "|")); return nil }
	m.markAll()
	m.compose()
	f := m.sidebarFoot()
	if !f.heading {
		t.Fatal("no heading")
	}
	rowDragTo(m, 5, rowY(t, m, "@2"), [2]int{5, rowY(t, m, "@2") + 2}, [2]int{5, f.y})
	if got := strings.Join(calls, " ; "); got != "set-option|-w|-t|:@2|@tw-parent|none" {
		t.Fatalf("tmux calls %q", got)
	}
	if m.Tiles[2].Layout.OffMap != true {
		t.Error("the drop brought the off-map window back")
	}
}

// A drop on the dragged row itself or on a window under it is refused: nothing is written.
func TestRefusedDropsWriteNothing(t *testing.T) {
	for _, onto := range []string{"@1", "@2", "@3"} { // A itself, its child, its grandchild
		m, calls := dragModel()
		rowDragTo(m, 5, rowY(t, m, "@1"), [2]int{5, rowY(t, m, "@1") + 2}, [2]int{5, rowY(t, m, onto)})
		if len(*calls) != 0 {
			t.Errorf("drop of A on %s wrote %v", onto, *calls)
		}
		if got := treeOf(m); got != "@2>@1 @3>@2" {
			t.Errorf("drop of A on %s changed the tree to %q", onto, got)
		}
	}
}

// While dragging, the row under the pointer shows where the drop would go: → for a drop that
// would work, ✗ for one that would be refused, and "top level" over the foot.
func TestDragShowsWhereTheDropWouldGo(t *testing.T) {
	m, _ := dragModel()
	m.Update(ev(tea.MouseActionPress, tea.MouseButtonLeft, 5, rowY(t, m, "@2")))
	at := func(y int) string {
		m.Update(ev(tea.MouseActionMotion, tea.MouseButtonLeft, 5, y))
		return side(lines(m)[y])
	}
	blank := 1 + len(m.sidebarRows())*2 // the first line under the rows
	if got := at(rowY(t, m, "@4")); !strings.HasPrefix(got, "→") {
		t.Errorf("over D: %q", got)
	}
	if got := at(rowY(t, m, "@3")); !strings.HasPrefix(got, "✗") { // B onto its own child C
		t.Errorf("over its own child: %q", got)
	}
	if got := at(rowY(t, m, "@2")); !strings.HasPrefix(got, "✗") { // onto itself
		t.Errorf("over itself: %q", got)
	}
	if at(20); !strings.Contains(side(lines(m)[blank]), "→ top level") {
		t.Errorf("over the foot: %q", side(lines(m)[blank]))
	}
	// Over the canvas it shows nothing, and the mark is gone once the drag is over.
	m.Update(ev(tea.MouseActionMotion, tea.MouseButtonLeft, 60, 10))
	for _, l := range lines(m) {
		if s := side(l); strings.Contains(s, "→") || strings.Contains(s, "✗") || strings.Contains(s, "top level") {
			t.Fatalf("a mark shows with the pointer over the canvas: %q", s)
		}
	}
	m.Update(ev(tea.MouseActionRelease, tea.MouseButtonLeft, 60, 10))
}

// A release anywhere else cancels: the canvas, the bar, the divider.
func TestReleaseElsewhereCancelsTheDrag(t *testing.T) {
	for name, at := range map[string][2]int{"canvas": {60, 10}, "bar": {10, 0}, "divider": {sidebarDefaultWidth - 1, 3}} {
		m, calls := dragModel()
		// C is not top-level, so a drop on the foot would write: the release must have cancelled.
		rowDragTo(m, 5, rowY(t, m, "@3"), [2]int{5, rowY(t, m, "@3") + 2}, at)
		if len(*calls) != 0 || treeOf(m) != "@2>@1 @3>@2" {
			t.Errorf("release on the %s: calls %v, tree %q", name, *calls, treeOf(m))
		}
	}
}

// A press that does not move past the slop is still a click; two are a double-click.
func TestPressWithoutMovingIsStillAClick(t *testing.T) {
	m, calls := dragModel()
	y := rowY(t, m, "@4")
	m.Update(ev(tea.MouseActionPress, tea.MouseButtonLeft, 5, y))
	m.Update(ev(tea.MouseActionMotion, tea.MouseButtonLeft, 6, y+1)) // jitter, inside the slop
	m.Update(ev(tea.MouseActionRelease, tea.MouseButtonLeft, 6, y+1))
	if len(*calls) != 0 {
		t.Fatalf("a click wrote %v", *calls)
	}
	if got := m.selected(); got == nil || got.ID != "@4" {
		t.Fatalf("the click did not select D: %s", tid(got))
	}
}

// A parent dragged moves alone: its children stay under it in the tree, since they name it.
func TestDraggedParentTakesItsChildrenInTheTree(t *testing.T) {
	m, calls := dragModel()
	rowDragTo(m, 5, rowY(t, m, "@2"), [2]int{5, rowY(t, m, "@2") + 2}, [2]int{5, rowY(t, m, "@4")})
	if got := strings.Join(*calls, " ; "); got != "set-option|-w|-t|:@2|@tw-parent|@4" {
		t.Fatalf("tmux calls %q: only B is written", got)
	}
	if got := treeOf(m); got != "@2>@4 @3>@2" {
		t.Fatalf("tree %q", got)
	}
	if got := rowNames(m); got != "A D B C" {
		t.Fatalf("rows %q", got)
	}
}

// Dropping a window where it already is writes nothing.
func TestDropWhereItIsWritesNothing(t *testing.T) {
	m, calls := dragModel()
	rowDragTo(m, 5, rowY(t, m, "@3"), [2]int{5, rowY(t, m, "@3") - 2}, [2]int{5, rowY(t, m, "@2")}) // C onto its parent B
	rowDragTo(m, 5, rowY(t, m, "@4"), [2]int{5, rowY(t, m, "@4") + 2}, [2]int{5, 20})               // top-level D to the foot
	if len(*calls) != 0 {
		t.Fatalf("wrote %v", *calls)
	}
}

// A release that never came is no drop: the next press ends the drag and writes nothing.
func TestLostReleaseWritesNothing(t *testing.T) {
	m, calls := dragModel()
	m.Update(ev(tea.MouseActionPress, tea.MouseButtonLeft, 5, rowY(t, m, "@4")))
	m.Update(ev(tea.MouseActionMotion, tea.MouseButtonLeft, 5, rowY(t, m, "@1")))
	_, cmd := m.Update(ev(tea.MouseActionPress, tea.MouseButtonLeft, 60, 10)) // a new press
	if cmd != nil {
		cmd()
	}
	m.Update(ev(tea.MouseActionRelease, tea.MouseButtonLeft, 60, 10))
	if len(*calls) != 0 || m.rowDrag.tile != nil {
		t.Fatalf("calls %v, drag still armed %v", *calls, m.rowDrag.tile != nil)
	}
}

// A window whose @tw-origin chain leads under another is top-level once it says none, and
// stays so: the chain walk does not take it back. Unset (or garbage) it falls back as before.
func TestParentNoneDeclaresTopLevelDespiteTheOriginChain(t *testing.T) {
	// @2 and @3 are row windows chained to @1; @4 chains to @3.
	chain := func(p3 string) string {
		return parents(treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", "", "@1"}, treeSpec{"@3", p3, "@2"}, treeSpec{"@4", "", "@3"}))
	}
	if got := chain(""); got != "@2>@1 @3>@1 @4>@1" {
		t.Fatalf("unset: %q", got)
	}
	if got := chain("none"); got != "@2>@1 @4>@3" {
		t.Fatalf("none: %q, want @3 top-level and @4 under it (the chain stops at a window that declares a parent)", got)
	}
	if got := chain(" none "); got != "@2>@1 @4>@3" {
		t.Fatalf("padded none: %q", got)
	}
	if got := chain("None"); got != "@2>@1 @3>@1 @4>@1" {
		t.Fatalf("None (not the word): %q", got)
	}
}

// A window that declares none heads its own row for the windows chained to it, as one that
// declares a parent does; it does not nest under what its own chain would give.
func TestParentNoneHeadsItsOwnChain(t *testing.T) {
	got := parents(treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", "none", "@1"}, treeSpec{"@3", "", "@2"}))
	if got != "@3>@2" {
		t.Fatalf("tree %q, want only @3>@2", got)
	}
}

// Against a real tmux server: a drop writes @tw-parent on the dropped window, by ID, and
// the dropped window to the foot reads back as top-level although an @tw-origin chain
// would take it under its sibling; nothing else about any window changes.
func TestSidebarDropWritesTheOptionInRealTmux(t *testing.T) {
	h := newHarness(t)
	w := h.windows
	if len(w) < 3 {
		t.Skip("harness has fewer than three windows")
	}
	// w[1] and w[2] are row windows chained to w[0], as ai-kit tags them.
	h.must(t, "set-option", "-w", "-t", h.c.Session+":"+w[1], "@tw-origin", w[0])
	h.must(t, "set-option", "-w", "-t", h.c.Session+":"+w[2], "@tw-origin", w[1])
	m, now := popupModel(t, h, t.TempDir())
	m.sidebar.open = true
	syncReview(t, m, now)
	m.markAll()
	m.compose()
	if got := m.family().parentOf(m.tileByID(w[2])); got == nil || got.ID != w[0] {
		t.Fatalf("setup: %s should nest under %s through its chain, got %v", w[2], w[0], got)
	}
	before := h.geometry(t)

	// Drop w[2] on the foot: top-level, though its chain says otherwise.
	foot := 1 + len(m.sidebarRows())*2
	if lines, _ := m.sidebarShape(len(m.sidebarRows())); lines == 1 {
		foot = 1 + len(m.sidebarRows())
	}
	y := rowY(t, m, w[2])
	rowDragTo(m, 5, y, [2]int{5, y + 2}, [2]int{5, foot + 1})
	if got := strings.TrimSpace(h.must(t, "show-options", "-wqv", "-t", h.c.Session+":"+w[2], "@tw-parent")); got != "none" {
		t.Fatalf("@tw-parent on %s is %q after the drop on the foot", w[2], got)
	}
	syncReview(t, m, now)
	if p := m.family().parentOf(m.tileByID(w[2])); p != nil {
		t.Fatalf("%s reads back under %s after a reading of tmux", w[2], p.ID)
	}

	// Drop w[2] on w[1]: its child.
	m.markAll()
	m.compose()
	rowDragTo(m, 5, rowY(t, m, w[2]), [2]int{5, rowY(t, m, w[2]) - 2}, [2]int{5, rowY(t, m, w[1])})
	if got := strings.TrimSpace(h.must(t, "show-options", "-wqv", "-t", h.c.Session+":"+w[2], "@tw-parent")); got != w[1] {
		t.Fatalf("@tw-parent on %s is %q, want %s", w[2], got, w[1])
	}
	syncReview(t, m, now)
	if p := m.family().parentOf(m.tileByID(w[2])); p == nil || p.ID != w[1] {
		t.Fatalf("%s reads back under %v, want %s", w[2], p, w[1])
	}
	if got := h.geometry(t); got != before {
		t.Fatalf("a window changed:\n%s\nwant:\n%s", got, before)
	}
}

// With one-line rows (a crowded list) the neighbouring row is one cell away, under the slop
// (Bob, 2026-11-27: "always need slop"): a one-cell move onto it and a release there is a
// cancelled click and writes nothing; a drag onto it goes by a path of two cells.
func TestDragToTheNeighbouringOneLineRow(t *testing.T) {
	var rects [][4]int
	for i := 0; i < 20; i++ {
		rects = append(rects, [4]int{(i % 8) * 22, (i / 8) * 8, 20, 6})
	}
	m, _ := sideModel(rects...)
	var calls []string
	m.tmuxRun = func(args ...string) error { calls = append(calls, strings.Join(args, "|")); return nil }
	if lns, _ := m.sidebarShape(20); lns != 1 {
		t.Fatalf("setup: %d lines a row", lns)
	}
	rowDragTo(m, 5, 2, [2]int{5, 3}) // a one-cell slip onto the next row, released there
	if len(calls) != 0 || m.selected() != nil {
		t.Fatalf("a one-cell slip wrote %v (selected %v)", calls, tid(m.selected()))
	}
	rowDragTo(m, 5, 2, [2]int{5, 4}, [2]int{5, 3}) // past the slop, then back onto it
	if got := strings.Join(calls, " ; "); got != "set-option|-w|-t|:@2|@tw-parent|@3" {
		t.Fatalf("tmux calls %q", got)
	}
}

// --- review fixes (sidebar-drag-and-drop review, 2026-11-27) ---

// originRow is a row tagged only with @tw-origin: O (@1), W1 (@2), W2 (@3), W3 (@4) chained
// to it, and Z (@5), two lines a row.
func originRow() (*Model, *[]string) {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6}, [4]int{50, 0, 20, 6}, [4]int{75, 0, 20, 6}, [4]int{100, 0, 20, 6})
	m.Tiles[1].origin, m.Tiles[2].origin, m.Tiles[3].origin = "@1", "@2", "@3"
	var calls []string
	m.tmuxRun = func(args ...string) error { calls = append(calls, strings.Join(args, "|")); return nil }
	m.markAll()
	m.compose()
	return m, &calls
}

// M2: declaring a parent on a row window ends the origin chains through it, so a drop on a
// later window of that row would send the target to the top level. That drop is refused.
func TestDropOnALaterRowMateIsRefused(t *testing.T) {
	for _, c := range []struct{ src, onto string }{{"@2", "@4"}, {"@3", "@4"}, {"@2", "@3"}} {
		m, calls := originRow()
		if got := treeOf(m); got != "@2>@1 @3>@1 @4>@1" {
			t.Fatalf("setup tree %q", got)
		}
		rowDragTo(m, 5, rowY(t, m, c.src), [2]int{5, rowY(t, m, c.src) + 2}, [2]int{5, rowY(t, m, c.onto)})
		if len(*calls) != 0 || treeOf(m) != "@2>@1 @3>@1 @4>@1" {
			t.Errorf("drop of %s on %s: calls %v, tree %q", c.src, c.onto, *calls, treeOf(m))
		}
	}
	// The same window dropped on one that keeps its place is not refused.
	m, calls := originRow()
	rowDragTo(m, 5, rowY(t, m, "@2"), [2]int{5, rowY(t, m, "@2") + 2}, [2]int{5, rowY(t, m, "@5")})
	if len(*calls) != 1 {
		t.Fatalf("a drop on Z wrote %v", *calls)
	}
}

// M3: the drop lands on the row that showed the mark. When the list changes under a pointer
// held still, the release cancels.
func TestDropWhereTheMarkLastShowedOrNowhere(t *testing.T) {
	var rects [][4]int
	for i := 0; i < 40; i++ {
		rects = append(rects, [4]int{(i % 8) * 22, (i / 8) * 8, 20, 6})
	}
	m, _ := sideModel(rects...)
	var calls []string
	m.tmuxRun = func(args ...string) error { calls = append(calls, strings.Join(args, "|")); return nil }
	press(m, 5, 2)
	motion(m, 5, 4)
	motion(m, 5, 6)
	if !strings.HasPrefix(side(lines(m)[6]), "→") {
		t.Fatalf("no mark on row 6: %q", side(lines(m)[6]))
	}
	m.sidebar.scroll += 10 // the list moves under the pointer: another window is under it now
	m.markAll()
	m.compose()
	_, cmd := m.Update(ev(tea.MouseActionRelease, tea.MouseButtonLeft, 5, 6))
	if cmd != nil {
		cmd()
	}
	if len(calls) != 0 {
		t.Fatalf("the drop landed on a row that showed no mark: %v", calls)
	}
}

// markOn says a → shows in the sidebar's first column on any row of the screen the map last
// drew (m.view, not a fresh compose).
func markOn(m *Model) bool {
	for _, l := range strings.Split(ansi.Strip(m.view), "\n") {
		if strings.HasPrefix(side(l), "→") || strings.HasPrefix(side(l), "✗") || strings.Contains(side(l), "→ top level") {
			return true
		}
	}
	return false
}

// L2, L3 and the lost release: a drag that ends with no release (a key, the window losing
// focus, motion with no button, the wheel) writes nothing, its mark leaves the screen at
// once, and the release that may come later drops nothing.
func TestDragEndedWithoutAReleaseWritesNothingAndClearsItsMark(t *testing.T) {
	for name, end := range map[string]func(m *Model){
		"a key":           func(m *Model) { pressKey(m, "esc") },
		"blur":            func(m *Model) { m.Update(tea.BlurMsg{}) },
		"buttonless move": func(m *Model) { m.Update(ev(tea.MouseActionMotion, tea.MouseButtonNone, 5, 1)) },
		"the wheel":       func(m *Model) { m.Update(ev(tea.MouseActionPress, tea.MouseButtonWheelDown, 5, 1)) },
	} {
		m, calls := dragModel()
		press(m, 5, rowY(t, m, "@4"))
		motion(m, 5, rowY(t, m, "@4")-2)
		motion(m, 5, rowY(t, m, "@1"))
		m.compose()
		if !markOn(m) {
			t.Fatalf("%s: no mark while dragging", name)
		}
		end(m) // some of these draw a frame at the end of Update, some leave it to the next pulse
		m.compose() // as the pulse does: it draws only if the map was marked dirty
		if markOn(m) {
			t.Errorf("%s: the mark is still on screen: the map was not marked for a redraw", name)
		}
		release(m, 5, rowY(t, m, "@1"))
		if len(*calls) != 0 || treeOf(m) != "@2>@1 @3>@2" {
			t.Errorf("%s: wrote %v, tree %q", name, *calls, treeOf(m))
		}
	}
}

// A drag clears what a click leaves behind: a click, a drag of that row, then a click on it
// again within the double-click gap is a first click (Fill), not the second of a pair; and a
// release left over after the drag does not click the row.
func TestDragIsNotHalfOfADoubleClickNorLeavesAClick(t *testing.T) {
	m, entered := dragModel()
	m.entryDelay = -1
	now := time.Unix(1000, 0)
	m.clock = func() time.Time { return now }
	y := rowY(t, m, "@4")
	lclick(m, 5, y) // a click on D: Fill
	now = now.Add(80 * time.Millisecond)
	press(m, 5, y)
	motion(m, 5, y+2)
	motion(m, 60, 10)
	release(m, 60, 10) // dragged off the list: nothing written
	m.deselect()
	release(m, 5, y) // a stray release over D's row
	if m.selected() != nil {
		t.Fatal("a release left over from the drag clicked the row")
	}
	now = now.Add(80 * time.Millisecond)
	lclick(m, 5, y)
	if len(*entered) != 0 || m.selected() == nil || m.viewing.mode != viewFill {
		t.Fatalf("entered %v, selected %v, view %v: the click after a drag paired with the click before it", *entered, tid(m.selected()), m.viewing.mode)
	}
}

// A press on ▾ or ▸ folds on release and arms no drag: moving off it and letting go on another
// row writes nothing.
func TestPressOnTheFoldGlyphArmsNoDrag(t *testing.T) {
	m, calls := dragModel()
	press(m, 0, rowY(t, m, "@1")) // A's ▾
	if m.rowDrag.tile != nil {
		t.Fatal("a press on the fold glyph armed a drag")
	}
	press(m, 0, rowY(t, m, "@2")) // the cell left of B's ▾ (column 1) folds too
	if m.rowDrag.tile != nil {
		t.Fatal("a press on the cell left of the fold glyph armed a drag")
	}
	motion(m, 5, rowY(t, m, "@4")-1)
	motion(m, 5, rowY(t, m, "@4"))
	release(m, 5, rowY(t, m, "@4"))
	if len(*calls) != 0 || treeOf(m) != "@2>@1 @3>@2" {
		t.Fatalf("wrote %v, tree %q", *calls, treeOf(m))
	}
}

// A long move inside the one row is a drag (onto itself, refused), not a click: the slop has
// an upper side.
func TestLongSidewaysMoveInsideARowIsNotAClick(t *testing.T) {
	m, calls := dragModel()
	y := rowY(t, m, "@4")
	press(m, 3, y)
	motion(m, 4, y)
	motion(m, 12, y)
	if !m.rowDrag.moved {
		t.Fatal("nine cells sideways is not a drag")
	}
	release(m, 12, y)
	if m.selected() != nil || len(*calls) != 0 {
		t.Fatalf("selected %v, wrote %v", tid(m.selected()), *calls)
	}
}

// L1, as docs/reference.md says it: a list that fills the height, with nothing off the map and no
// layout notice, has no foot; with a window off the map its heading is the foot.
func TestAFullListHasNoFootUnlessSomethingIsOffTheMap(t *testing.T) {
	var rects [][4]int
	for i := 0; i < 40; i++ {
		rects = append(rects, [4]int{(i % 8) * 22, (i / 8) * 8, 20, 6})
	}
	m, _ := sideModel(rects...)
	m.Height = 30
	m.markAll()
	m.compose()
	for y := 1; y < m.Height; y++ {
		if d := m.dropAt(m.Tiles[0], 5, y); d.kind == dropFoot {
			t.Fatalf("row %d of a full list is a foot", y)
		}
	}
	m.Tiles[39].Layout.OffMap = true
	m.markAll()
	m.compose()
	f := m.sidebarFoot()
	if !f.heading || m.dropAt(m.Tiles[0], 5, f.y).kind != dropFoot {
		t.Fatalf("with a window off the map the heading (%+v) is not a foot", f)
	}
}
