package canvas

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// window-tree (2026-11-26): the sidebar's rows are the tree, depth first, siblings by
// window index. A window with children carries ▾ or ▸, and a click on it folds or
// unfolds the family; a folded parent says how many lie below it and in what state.

// treeSide is keyModel's windows A (@1), B (@2), C (@3), D (@4) with the sidebar open:
// B under A, C under B, D top-level.
func treeSide() *Model {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6}, [4]int{50, 0, 20, 6}, [4]int{75, 0, 20, 6})
	m.Tiles[1].parent, m.Tiles[2].parent = "@1", "@2"
	m.markAll()
	m.compose()
	return m
}

// col is the screen column a text starts at on a line, or -1.
func col(line, text string) int {
	i := strings.Index(line, text)
	if i < 0 {
		return -1
	}
	return ansi.StringWidth(line[:i])
}

func rowNames(m *Model) string {
	var s []string
	for _, r := range m.sidebarRows() {
		s = append(s, r.tile.Name)
	}
	return strings.Join(s, " ")
}

// Rows nest by depth (sidebar-dense-tree): a top-level parent holds its ▾ at column 0 and its
// name at column 1, a child's name starts one cell right of its parent's name with the
// parent's glyph in the cell left of its own name, and a top-level leaf starts at column 0.
// A leaf's connector (└ here) takes the cell left of its name; a parent's glyph takes that cell.
func TestSidebarNestsRowsByDepth(t *testing.T) {
	m := treeSide()
	ls := lines(m)
	// Two lines a row: A on 1, B on 3, C on 5, D on 7.
	for _, tc := range []struct {
		y     int
		glyph string
		gcol  int // column of the glyph, or -1
		name  string
		ncol  int
	}{
		{1, "▾", 0, "A", 1},
		{3, "▾", 1, "B", 2},
		{5, "└", 2, "C", 3},
		{7, "", -1, "D", 0},
	} {
		line := side(ls[tc.y])
		if got := col(line, tc.name); got != tc.ncol {
			t.Errorf("row %q: %q at column %d, want %d", line, tc.name, got, tc.ncol)
		}
		if tc.glyph != "" && col(line, tc.glyph) != tc.gcol {
			t.Errorf("row %q: glyph %q at %d, want %d", line, tc.glyph, col(line, tc.glyph), tc.gcol)
		}
		if tc.glyph == "" && strings.ContainsAny(line, "▾▸│├└") {
			t.Errorf("a top-level leaf has a glyph or rule: %q", line)
		}
	}
	if got := rowNames(m); got != "A B C D" {
		t.Errorf("rows %q", got)
	}
}

// The tree rule: ├ on a child with siblings below it, └ on the last, │ down the cell of a
// family that goes on, on both lines of a row. X has Y and Z; Y has W. A parent's glyph takes
// its connector's cell, so Y shows ▾ and its children's trunk runs under it.
func TestSidebarRuleDrawsTheFamily(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6}, [4]int{50, 0, 20, 6}, [4]int{75, 0, 20, 6}, [4]int{100, 0, 20, 6})
	for i, n := range []string{"X", "Y", "Z", "W", "V"} {
		m.Tiles[i].Name = n
	}
	m.Tiles[1].parent, m.Tiles[2].parent, m.Tiles[3].parent = "@1", "@1", "@2"
	m.markAll()
	ls := lines(m)
	want := map[int]string{
		1: "▾X",
		3: " ▾Y",
		4: " │", // Y's second line: its trunk, for Z below it
		5: " │└W",
		6: " │ ",
		7: " └Z",
		9: "V",
	}
	for y, w := range want {
		if got := strings.TrimRight(side(ls[y]), " "); got != strings.TrimRight(w, " ") {
			t.Errorf("line %d is %q, want %q", y, got, w)
		}
	}
	// A middle child draws ├.
	m.Tiles[3].parent = "@1" // W under X now: X's children Y, Z, W
	m.markAll()
	ls = lines(m)
	if got := side(ls[3]); !strings.Contains(got, "├Y") || !strings.Contains(side(ls[5]), "├Z") || !strings.Contains(side(ls[7]), "└W") {
		t.Errorf("children Y Z W of X: %q %q %q", side(ls[3]), side(ls[5]), side(ls[7]))
	}
}

// Each parent's children draw their rule in that parent's own colour (a muted tone, one a
// parent in tree order), and the selected row's rule takes the row's highlight, so the fill
// runs unbroken. With no colour it is plain.
func TestSidebarRuleColoursByFamily(t *testing.T) {
	saved := colourProfile
	colourProfile = termenv.TrueColor
	t.Cleanup(func() { colourProfile = saved })
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6}, [4]int{50, 0, 20, 6}, [4]int{75, 0, 20, 6}, [4]int{100, 0, 20, 6})
	m.Tiles[1].parent, m.Tiles[2].parent = "@1", "@1" // A: B, C; D: E
	m.Tiles[4].parent = "@4"
	m.markAll()
	m.compose()
	var screen uv.Buffer
	screen.Resize(m.Width, m.Height)
	m.drawSidebar(&screen)
	// rows: A 1, B 3, C 5, D 7, E 9
	if c := screen.CellAt(1, 3); c == nil || c.Content != "├" || !sameColour(c.Style.Fg, colourOf(lipgloss.Color(familyInks[0]))) {
		t.Errorf("B's connector: %+v, want ├ in %v", c, familyInks[0])
	}
	if c := screen.CellAt(1, 9); c == nil || c.Content != "└" || !sameColour(c.Style.Fg, colourOf(lipgloss.Color(familyInks[1]))) {
		t.Errorf("E's connector: %+v, want └ in %v", c, familyInks[1])
	}
	// Selected: the rule is in the row's own style, the fill unbroken.
	m.selectAndRaise(m.Tiles[1])
	m.markAll()
	m.compose()
	screen = uv.Buffer{}
	screen.Resize(m.Width, m.Height)
	m.drawSidebar(&screen)
	if c := screen.CellAt(1, 3); c == nil || c.Content != "├" || c.Style.Bg == nil {
		t.Errorf("the selected row's connector %+v, want ├ on the row's fill", c)
	}
	// No colour at all: the rule is there, unstyled.
	colourProfile = termenv.Ascii
	m.deselect()
	m.markAll()
	m.compose()
	screen = uv.Buffer{}
	screen.Resize(m.Width, m.Height)
	m.drawSidebar(&screen)
	if c := screen.CellAt(1, 3); c == nil || c.Content != "├" || c.Style.Fg != nil {
		t.Errorf("no colour: the connector %+v", c)
	}
}

// Siblings list by window index, and a family lists before the next top-level window
// whatever the indexes: a child with the highest index sits under its parent, not last.
func TestSidebarRowsAreTreeOrder(t *testing.T) {
	m := treeSide()
	m.Tiles[2].WindowIndex = 9 // C, B's child, now has the highest index
	m.Tiles[3].WindowIndex = 2 // D, top-level, now second
	m.markAll()
	m.compose()
	if got := rowNames(m); got != "A B C D" {
		t.Errorf("rows %q, want A B C D: the family of A comes whole before D", got)
	}
	m.Tiles[3].WindowIndex = 0 // D first
	m.markAll()
	m.compose()
	if got := rowNames(m); got != "D A B C" {
		t.Errorf("rows %q, want D A B C", got)
	}
}

// With no window nested, a row starts at column 0: no marker, no slot for a glyph.
func TestSidebarFlatListStartsAtColumnZero(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6})
	ls := lines(m)
	if line := side(ls[1]); col(line, "A") != 0 || strings.ContainsAny(line, "▾▸│├└›") {
		t.Errorf("flat row %q", line)
	}
}

// A click on ▾ folds the family; the row then says how many lie below and in what state.
// A click does not select the window or fill it. The target is the glyph and the cell left of
// it (Bob, 2026-11-27: "glyph+left"); a top-level parent's glyph is at column 0, so it has the
// one cell.
func TestSidebarFoldFromTheGlyph(t *testing.T) {
	m := treeSide()
	say(m, m.Tiles[1], KindWork, "building", 2*time.Minute)
	say(m, m.Tiles[2], KindFail, "broke", time.Minute)
	m.markAll()
	m.compose()
	lclick(m, 0, 1) // A's ▾
	if m.selected() != nil || m.viewing.mode == viewFill {
		t.Fatalf("a click on the glyph selected %q (view %v)", selName(m), m.viewing.mode)
	}
	if got := rowNames(m); got != "A D" {
		t.Fatalf("rows after folding A: %q, want A D", got)
	}
	ls := lines(m)
	if line := side(ls[1]); col(line, "▸") != 0 {
		t.Errorf("a folded row shows %q, want ▸", line)
	}
	if line := strings.TrimSpace(side(ls[2])); line != "+2 · 1 fail · 1 work" {
		t.Errorf("a folded row's second line %q, want the count and rolled-up state", line)
	}
	if c := col(side(ls[2]), "+2"); c != 1 { // under the name, not further in
		t.Errorf("a folded row's second line starts at column %d, want 1, the name's", c)
	}
	if r := m.rowAt(5, 3); r == nil || r.tile.Name != "D" {
		t.Errorf("the row under D's lines is %v", r)
	}
	lclick(m, 0, 1) // and again
	if got := rowNames(m); got != "A B C D" {
		t.Errorf("rows after unfolding: %q", got)
	}
	// A nested row's glyph is one cell further in: B's ▾ is at column 1, and the cell left of
	// it (column 0) folds too. A click on B's name (column 2) selects B (review L3).
	lclick(m, 2, 3)
	if m.selected() != m.named("B") || rowNames(m) != "A B C D" {
		t.Errorf("a click on B's name: selected %q, rows %q", selName(m), rowNames(m))
	}
	for _, x := range []int{1, 0} { // the glyph, then the cell left of it
		m.deselect()
		lclick(m, x, 3)
		if got := rowNames(m); got != "A B D" {
			t.Errorf("a click at column %d on B's glyph: rows %q, want A B D", x, got)
		}
		if m.selected() != nil {
			t.Errorf("the glyph click at column %d selected %q", x, selName(m))
		}
		lclick(m, x, 3) // unfold for the next
	}
}

// The glyph's cell on a row's second line, or any cell right of the glyph's own, is the row,
// not the fold; pressing on the glyph and releasing elsewhere does nothing.
func TestSidebarOnlyTheGlyphFolds(t *testing.T) {
	m := treeSide()
	lclick(m, 0, 2) // below the glyph, on A's second line
	if rowNames(m) != "A B C D" || m.selected() != m.named("A") {
		t.Errorf("the second line folded the family or did not select: rows %q, selected %q", rowNames(m), selName(m))
	}
	m = treeSide()
	lclick(m, 8, 1) // on the name
	if rowNames(m) != "A B C D" || m.selected() != m.named("A") {
		t.Errorf("a click on the name: rows %q, selected %q", rowNames(m), selName(m))
	}
	m = treeSide()
	m.Update(ev(tea.MouseActionPress, tea.MouseButtonLeft, 0, 1))
	m.Update(ev(tea.MouseActionRelease, tea.MouseButtonLeft, 0, 5)) // slide off to another row
	if rowNames(m) != "A B C D" {
		t.Errorf("a press on the glyph released elsewhere folded: %q", rowNames(m))
	}
}

// A leaf's glyph cell is just its row: a click there selects.
func TestSidebarLeafHasNoFold(t *testing.T) {
	m := treeSide()
	lclick(m, 2, 5) // C's ▾ would be here if it had children
	if m.selected() != m.named("C") {
		t.Errorf("selected %q", selName(m))
	}
	m = treeSide()
	lclick(m, 1, 5) // the cell left of it
	if m.selected() != m.named("C") || rowNames(m) != "A B C D" {
		t.Errorf("selected %q, rows %q", selName(m), rowNames(m))
	}
}

// A selection always shows: selecting a window unfolds the families it sits in. A fold
// made after stays.
func TestSidebarSelectionUnfoldsItsAncestors(t *testing.T) {
	m := treeSide()
	lclick(m, 0, 1) // fold A
	if got := rowNames(m); got != "A D" {
		t.Fatalf("rows %q", got)
	}
	pressKey(m, "3") // window 3: C, two levels down
	m.compose()
	if got := rowNames(m); got != "A B C D" {
		t.Errorf("rows %q after selecting C by key, want A's family open", got)
	}
	if m.selected() != m.named("C") {
		t.Fatalf("selected %q", selName(m))
	}
	lclick(m, 0, 1) // fold A again, with C still selected
	if got := rowNames(m); got != "A D" {
		t.Errorf("rows %q: a fold made after the selection stays", got)
	}
}

// A folded family rolls up everything below it, however deep; a state with no word
// counts only in the total.
func TestSidebarFoldedRowRollsUpEveryLevel(t *testing.T) {
	m := treeSide()
	say(m, m.Tiles[1], KindWait, "ok?", time.Minute)
	say(m, m.Tiles[2], KindWork, "busy", time.Minute)
	got := rolledUp([]*Tile{m.Tiles[1], m.Tiles[2], m.Tiles[3]})
	if got != "+3 · 1 wait · 1 work" {
		t.Errorf("rolled up %q", got)
	}
	if got := rolledUp([]*Tile{m.Tiles[3]}); got != "+1" {
		t.Errorf("a window with no state: %q, want just the count", got)
	}
}

// A crowded list folds to one line a row; a folded parent then carries its count after
// its name, the only room it has.
func TestSidebarFoldedRowCountsInOneLineMode(t *testing.T) {
	var rects [][4]int
	for i := 0; i < 20; i++ {
		rects = append(rects, [4]int{(i % 5) * 22, (i / 5) * 8, 20, 6})
	}
	m, _ := sideModel(rects...)
	m.Tiles[1].parent, m.Tiles[2].parent = "@1", "@1"
	m.sidebar.folded = map[string]bool{"@1": true}
	m.markAll()
	m.compose()
	if lines, _ := m.sidebarShape(len(m.sidebarRows())); lines != 1 {
		t.Fatalf("setup: %d lines a row", lines)
	}
	if line := side(lines(m)[1]); !strings.Contains(line, "A +2") {
		t.Errorf("folded row %q, want its count after the name", line)
	}
}

// Picking the selected window again (its number, its card) shows it: a selection folded
// away unfolds its families, though the selection did not change (review L1).
func TestSidebarRePickingAFoldedAwaySelectionUnfolds(t *testing.T) {
	for name, pick := range map[string]func(m *Model){
		"its number": func(m *Model) { pressKey(m, "3") },
		"its card":   func(m *Model) { m.selectAndRaise(m.named("C")) },
	} {
		t.Run(name, func(t *testing.T) {
			m := treeSide()
			pressKey(m, "3") // select C, two levels down
			m.compose()
			lclick(m, 0, 1) // fold A: the selection is folded away
			if got := rowNames(m); got != "A D" {
				t.Fatalf("rows %q", got)
			}
			pick(m)
			m.compose()
			if got := rowNames(m); got != "A B C D" {
				t.Errorf("rows %q after picking the selection again, want its families open", got)
			}
		})
	}
}

// The selected row has no marker (Bob, 2026-11-27: the highlight alone shows it), so a
// selected, folded parent reads "▸A" with one glyph (review L2, then dense-tree).
func TestSidebarSelectedRowHasNoMarker(t *testing.T) {
	m := treeSide()
	pressKey(m, "1") // select A
	lclick(m, 0, 1)  // fold A
	m.compose()
	line := side(lines(m)[1])
	if strings.Count(line, "▸") != 1 || strings.Contains(line, "›") || col(line, "A") != 1 {
		t.Errorf("a selected, folded row draws %q, want ▸A and no marker", line)
	}
}

// Nesting stops moving a name right at column 6, so a name in a deep family keeps its room
// (review L5, now one cell a level).
func TestSidebarIndentIsCapped(t *testing.T) {
	var rects [][4]int
	for i := 0; i < 9; i++ {
		rects = append(rects, [4]int{(i % 5) * 22, (i / 5) * 8, 20, 6})
	}
	m, _ := sideModel(rects...)
	for i := 1; i < 9; i++ { // a chain: each window under the one before
		m.Tiles[i].parent = m.Tiles[i-1].ID
	}
	m.sidebar.folded = nil
	m.markAll()
	m.compose()
	ls := lines(m)
	var cols []int
	for _, r := range []struct {
		y    int
		name string
	}{{1, "A"}, {9, "E"}, {11, "F"}, {17, "I"}} {
		cols = append(cols, col(side(ls[r.y]), r.name))
	}
	// Depths 0, 4, 5 and 8: A's name is at 1 (it holds a glyph at 0), then a cell a level.
	if want := []int{1, 5, sidebarMaxName, sidebarMaxName}; cols[0] != want[0] || cols[1] != want[1] || cols[2] != want[2] || cols[3] != want[3] {
		t.Errorf("name columns %v, want %v", cols, want)
	}
}

// bobsFamilies is Bob's real shape: a coordinator, two orchestrators each with a workers
// window and a probe, and a top-level window after them (review M1, 2026-11-27).
func bobsFamilies() *Model {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6}, [4]int{50, 0, 20, 6}, [4]int{75, 0, 20, 6},
		[4]int{100, 0, 20, 6}, [4]int{125, 0, 20, 6}, [4]int{150, 0, 20, 6}, [4]int{175, 0, 20, 6})
	for i, n := range []string{"coord", "orch-a", "a-workers", "a-probe", "orch-b", "b-workers", "b-probe", "scout"} {
		m.Tiles[i].Name = n
	}
	for i, p := range map[int]string{1: "@1", 2: "@2", 3: "@2", 4: "@1", 5: "@5", 6: "@5"} {
		m.Tiles[i].parent = p
	}
	m.markAll()
	return m
}

// Two families at the same depth: the last child of one family ends its trunk, so the next
// family's rows draw no stray │ and no ├ on a cousin (review M1). The rows' two lines each, as
// drawn: the headline lines carry the trunks.
func TestSidebarRuleEndsWhereAFamilyEnds(t *testing.T) {
	m := bobsFamilies()
	ls := lines(m)
	want := []string{
		"▾coord",
		"",
		" ▾orch-a",
		" │",
		" │├a-workers",
		" ││",
		" │└a-probe",
		" │",
		" ▾orch-b",
		"",
		"  ├b-workers",
		"  │",
		"  └b-probe",
		"",
		"scout",
	}
	for i, w := range want {
		if got := side(ls[1+i]); got != w {
			t.Errorf("line %d is %q, want %q", 1+i, got, w)
		}
	}
}

// Past the column cap rows share a column, so a rule drawn for them would join the wrong rows
// (review L2): they draw none, and the rows above the cap keep theirs. A chain A to G with H
// under G and X, G's sibling, under F: F is the last row with a column of its own (6), and G, H and X
// share it.
func TestSidebarRuleStopsAtTheColumnCap(t *testing.T) {
	var rects [][4]int
	for i := 0; i < 9; i++ {
		rects = append(rects, [4]int{(i % 5) * 22, (i / 5) * 8, 20, 6})
	}
	m, _ := sideModel(rects...)
	for i, n := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "X"} {
		m.Tiles[i].Name = n
	}
	for i := 1; i <= 6; i++ { // a chain A > B > … > G
		m.Tiles[i].parent = m.Tiles[i-1].ID
	}
	m.Tiles[7].parent = "@7" // H under G
	m.Tiles[8].parent = "@6" // X under F, beside G
	m.markAll()
	ls := lines(m)
	if got := rowNames(m); got != "A B C D E F G H X" {
		t.Fatalf("rows %q", got)
	}
	// Rows A to F, each a parent, keep a column of their own: names at 1 to 6.
	for i, n := range []string{"A", "B", "C", "D", "E", "F"} {
		if got := col(side(ls[1+2*i]), n); got != i+1 {
			t.Errorf("row %s starts at column %d, want %d", n, got, i+1)
		}
	}
	// G, H and X share column 6 and draw no connector or trunk on either of their lines.
	for i, n := range []string{"G", "H", "X"} {
		y := 13 + 2*i
		if got := col(side(ls[y]), n); got != sidebarMaxName {
			t.Errorf("row %s starts at column %d, want the cap, %d", n, got, sidebarMaxName)
		}
		for _, l := range []string{side(ls[y]), side(ls[y+1])} {
			if strings.ContainsAny(l, "│├└") {
				t.Errorf("row %s draws a rule past the cap: %q", n, l)
			}
		}
	}
}

// The family tones are no state's fill (a rule must never read as a state), and no two are alike.
func TestFamilyInksAreNoStateFill(t *testing.T) {
	for i, ink := range familyInks {
		for j, other := range familyInks[:i] {
			if ink == other {
				t.Errorf("family tones %d and %d are both %s", j, i, ink)
			}
		}
		for k, look := range Looks {
			if string(look.Fill) == ink {
				t.Errorf("family tone %s is the fill of state %v", ink, k)
			}
		}
	}
}

// ruleInk is the colour of a row's connector (the cell left of its name), by window name.
func ruleInk(t *testing.T, m *Model, name string) string {
	t.Helper()
	for _, r := range m.sidebarRows() {
		if r.tile.Name != name {
			continue
		}
		for _, c := range r.rule {
			if c.col == r.name-1 {
				return c.ink
			}
		}
	}
	t.Fatalf("no connector for %s", name)
	return ""
}

// A family's tone holds when another family folds or the list changes: tones go by parent in
// the whole tree's order, not by the rows shown (review L4). T1 > M > N > leaf, then T2 > leaf2:
// folding M hides N, a parent, and T2's tone must not move up.
func TestSidebarFamilyInksHoldWhenAFamilyFolds(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6}, [4]int{50, 0, 20, 6}, [4]int{75, 0, 20, 6}, [4]int{100, 0, 20, 6}, [4]int{125, 0, 20, 6})
	for i, n := range []string{"T1", "M", "N", "leaf", "T2", "leaf2"} {
		m.Tiles[i].Name = n
	}
	for i, p := range map[int]string{1: "@1", 2: "@2", 3: "@3", 5: "@5"} {
		m.Tiles[i].parent = p
	}
	m.markAll()
	m.compose()
	before := ruleInk(t, m, "leaf2")
	if want := familyInks[3]; before != want { // parents in tree order: T1, M, N, T2
		t.Errorf("T2's tone is %s, want the fourth, %s", before, want)
	}
	m.sidebar.folded = map[string]bool{"@2": true} // fold M: N leaves the rows
	m.markAll()
	m.compose()
	if got := rowNames(m); got != "T1 M T2 leaf2" {
		t.Fatalf("rows %q", got)
	}
	if after := ruleInk(t, m, "leaf2"); after != before {
		t.Errorf("folding M moved T2's tone from %s to %s", before, after)
	}
}
