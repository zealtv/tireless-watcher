package canvas

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// sidebar-flat (2026-11-26): a sidebar of two-line rows down the left of the map. It takes
// columns from the canvas, so everything that measures the canvas follows; a click on a
// row selects that window and Fills it, a second click Focuses it, the wheel over it
// scrolls the list.

// sideModel is keyModel (100x30, windows A, B, C… indexed 1, 2, 3…) with the sidebar open.
func sideModel(rects ...[4]int) (*Model, *[]string) {
	m, entered := keyModel(rects...)
	m.sidebar.open = true
	m.markAll()
	m.compose()
	return m, entered
}

// lines is the screen's rows, without colour.
func lines(m *Model) []string {
	m.markAll()
	m.compose()
	return strings.Split(ansi.Strip(m.view), "\n")
}

// side is the sidebar's columns of a screen row, as cells (an emoji is two), and
// divider is what stands in the column after them.
func side(line string) string {
	return strings.TrimRight(ansi.Cut(line, 0, sidebarDefaultWidth-1), " ")
}
func divider(line string) string { return ansi.Cut(line, sidebarDefaultWidth-1, sidebarDefaultWidth) }

// say gives a window a state and a headline, as a hook and the voice would, an age old.
func say(m *Model, t *Tile, kind Kind, head string, age time.Duration) {
	t.Sig = Signals{Known: true, Hook: kind, HookText: head, HookAt: m.now().Add(-age), Voice: Voice{Text: head, Role: voiceDoing}}
	t.Dirty = true
	m.Dirty = true
	m.refreshStatuses()
}

// The sidebar takes its columns off the canvas's left; closed it takes none.
func TestSidebarTakesColumnsFromTheCanvas(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 20, 6})
	if x, y, w, h := m.canvasRect(); x != 0 || y != 1 || w != 100 || h != 29 {
		t.Fatalf("closed canvas %d,%d %dx%d", x, y, w, h)
	}
	pressKey(m, "s")
	if !m.sidebar.open {
		t.Fatal("s did not open the sidebar")
	}
	if x, y, w, h := m.canvasRect(); x != sidebarDefaultWidth || y != 1 || w != 100-sidebarDefaultWidth || h != 29 {
		t.Fatalf("open canvas %d,%d %dx%d", x, y, w, h)
	}
	if sx, sy := m.fromCanvas(0, 0); sx != sidebarDefaultWidth || sy != 1 {
		t.Fatalf("canvas origin on the screen is %d,%d", sx, sy)
	}
	pressKey(m, "s")
	if m.sidebar.open || m.sidebarWidth() != 0 {
		t.Fatal("s did not close the sidebar")
	}
}

// Under about 80 columns the sidebar folds itself away; it comes back when the terminal widens.
func TestSidebarFoldsAwayWhenNarrow(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6})
	m.Update(tea.WindowSizeMsg{Width: sidebarMinTerminal - 1, Height: 30})
	if m.sidebarWidth() != 0 {
		t.Fatalf("a %d-column terminal kept a %d-column sidebar", m.Width, m.sidebarWidth())
	}
	if cw, _ := m.canvasSize(); cw != m.Width {
		t.Fatalf("canvas %d wide in a %d-column terminal", cw, m.Width)
	}
	if !m.sidebar.open {
		t.Error("folding away forgot that it was open")
	}
	m.Update(tea.WindowSizeMsg{Width: sidebarMinTerminal, Height: 30})
	if m.sidebarWidth() != sidebarDefaultWidth {
		t.Fatalf("at %d columns the sidebar is %d wide", m.Width, m.sidebarWidth())
	}
}

// s is a map key; typed into the / filter it is text.
func TestSidebarKeyIsFreeAndTypesIntoTheFilter(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 20, 6})
	pressKey(m, "/")
	pressKey(m, "s")
	if m.sidebar.open || m.filter.text != "s" {
		t.Fatalf("s in the filter: sidebar %v text %q", m.sidebar.open, m.filter.text)
	}
}

// Each window is two lines: its name, age and mark in the state's colour, then its
// headline. No index is drawn (Bob, 2026-11-27: "drop the index number"); the order is
// window index, whatever the order the cards arrived in.
func TestSidebarRowsAreTwoLinesInIndexOrder(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6}, [4]int{50, 0, 20, 6})
	m.Tiles[0].WindowIndex, m.Tiles[1].WindowIndex, m.Tiles[2].WindowIndex = 3, 1, 2
	m.Tiles[0].Name, m.Tiles[1].Name, m.Tiles[2].Name = "gamma", "alpha", "beta"
	say(m, m.Tiles[1], KindWait, "run tests?", 4*time.Minute)
	ls := lines(m)
	left := func(i int) string { return side(ls[i]) }
	if !strings.HasPrefix(strings.TrimSpace(left(1)), "alpha") || !strings.HasSuffix(left(1), "4m ⏳") {
		t.Errorf("first row %q", left(1))
	}
	if strings.TrimSpace(left(2)) != "run tests?" {
		t.Errorf("first row's second line %q", left(2))
	}
	// With no index and no marker the headline starts in the name's column, column 0.
	if !strings.HasPrefix(left(2), "run tests?") || !strings.HasPrefix(left(1), "alpha") {
		t.Errorf("the name and its second line do not start in the same column: %q, %q", left(1), left(2))
	}
	if !strings.Contains(left(3), "beta") || !strings.Contains(left(5), "gamma") {
		t.Errorf("rows out of index order: %q %q", left(3), left(5))
	}
	for i := 1; i < 7; i++ {
		if divider(ls[i]) != "│" {
			t.Errorf("row %d has no divider: %q", i, ls[i])
		}
	}
}

// The age sits with the mark, like the card's title bar and the menu: "4m ⏳".
func TestSidebarRowCarriesAgeAndMark(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6})
	say(m, m.Tiles[0], KindWait, "building?", 12*time.Minute)
	if row := lines(m)[1]; !strings.Contains(side(row), "12m ⏳") {
		t.Errorf("row %q", row)
	}
}

// With more rows than the height holds two lines of, each folds to one line; past that it scrolls.
func TestSidebarFoldsToOneLineWhenCrowded(t *testing.T) {
	var rects [][4]int
	for i := 0; i < 20; i++ {
		rects = append(rects, [4]int{(i % 5) * 22, (i / 5) * 8, 20, 6})
	}
	m, _ := sideModel(rects...)
	m.Height = 30
	m.markAll()
	m.compose()
	// 20 rows in 29 lines do not fit two lines each.
	if lines, visible := m.sidebarShape(20); lines != 1 || visible != 29 {
		t.Fatalf("20 rows shape: %d line(s), %d visible", lines, visible)
	}
	ls := lines(m)
	for i := 0; i < 20; i++ {
		if want := string(rune('A' + i)); strings.TrimSpace(side(ls[1+i])) != want {
			t.Fatalf("row %d on line %d: %q", i+1, 1+i, ls[1+i])
		}
	}
	// Few enough fit again at two lines.
	m2, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6})
	if lines, _ := m2.sidebarShape(2); lines != 2 {
		t.Fatalf("2 rows fold to %d line(s)", lines)
	}
	if lines, _ := m2.sidebarShape(14); lines != 2 {
		t.Fatalf("14 rows (28 lines of 29) fold to %d line(s)", lines)
	}
	if lines, _ := m2.sidebarShape(15); lines != 1 {
		t.Fatalf("15 rows (30 lines of 29) keep %d lines", lines)
	}
}

// A click on a card still finds the card where it is drawn, right of the sidebar, and
// the hit test never reaches a card under the sidebar's columns.
func TestSidebarCanvasHitTestsAreOffsetByItsWidth(t *testing.T) {
	m, _ := sideModel([4]int{2, 1, 30, 8}, [4]int{50, 1, 20, 6})
	b := m.Tiles[1]
	sx, sy := m.fromCanvas(b.at.X, b.at.Y)
	if sx != sidebarDefaultWidth+b.at.X {
		t.Fatalf("card drawn at screen column %d for canvas column %d", sx, b.at.X)
	}
	if h := m.hitTest(sx+3, sy+1); h.tile != b || h.region != onTitle {
		t.Fatalf("title bar of B: %+v", h)
	}
	if h := m.hitTest(sx+3, sy+4); h.tile != b || h.region != onContent {
		t.Fatalf("body of B: %+v", h)
	}
	// Card A starts at canvas 2: its title lies right of the divider, never under it.
	a := m.Tiles[0]
	ax, ay := m.fromCanvas(a.at.X, a.at.Y)
	if h := m.hitTest(ax+3, ay+1); h.tile != a {
		t.Fatalf("title bar of A: %+v", h)
	}
	if h := m.hitTest(sidebarDefaultWidth-1, 5); h.tile != nil {
		t.Fatalf("the divider hit %+v", h)
	}
}

// The card's right-click menu hangs from where the title bar is drawn, whatever columns the
// sidebar took (a hand-added bar offset in titleCell that the canvas helper missed).
func TestSidebarTitleBarMenuHangsFromTheDrawnTitle(t *testing.T) {
	m, _ := sideModel([4]int{2, 1, 30, 8}, [4]int{50, 1, 20, 6})
	b := m.Tiles[1]
	x, y := m.titleCell(b)
	if h := m.hitTest(x, y); h.tile != b || h.region != onTitle {
		t.Fatalf("the title cell %d,%d hits %+v", x, y, h)
	}
	rclick(m, x, y)
	if !m.tmenu.open || m.tmenu.id != b.ID {
		t.Fatalf("right-click on the title did not open the menu: %+v", m.tmenu)
	}
	m.closeTileMenu()
	m.Selected = 1
	m.runAction("rename") // the palette's row opens it from the keyboard side
	if !m.tmenu.open || m.tmenu.x != x {
		t.Fatalf("the palette's rename hangs the menu from column %d, the title is at %d", m.tmenu.x, x)
	}
}

// Fit and Fill measure the canvas without the sidebar: every frame lies on it, and Fill centres on it.
func TestSidebarFitAndFillMeasureTheCanvasWithoutIt(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	pressKey(m, "f")
	cw, ch := m.canvasSize()
	if cw != 100-sidebarDefaultWidth {
		t.Fatalf("canvas width %d", cw)
	}
	for _, c := range m.Tiles {
		f := c.frameSize()
		if c.at.X < 0 || c.at.Y < 0 || c.at.X+f.Width > cw || c.at.Y+f.Height > ch {
			t.Errorf("Fit left %s at %v size %v outside the %dx%d canvas", c.Name, c.at, f, cw, ch)
		}
	}
	// What Fit gives the sidebar-less canvas is larger: the same cards were fitted in more room.
	open := m.zoom()
	pressKey(m, "s")
	pressKey(m, "f")
	if closed := m.zoom(); closed <= open {
		t.Errorf("Fit zoom %v with the sidebar, %v without: the sidebar did not narrow it", open, closed)
	}
	pressKey(m, "s")
	pressKey(m, "2")
	pressKey(m, "space")
	b := m.Tiles[1]
	f := b.frameSize()
	cw, ch = m.canvasSize()
	if abs(b.at.X+f.Width/2-cw/2) > 1 || abs(b.at.Y+f.Height/2-ch/2) > 1 || b.at.X < fillPadX-1 || b.at.X+f.Width > cw-fillPadX+1 {
		t.Errorf("Fill put the card at %v size %v on a %dx%d canvas", b.at, f, cw, ch)
	}
}

// Opening the sidebar under a Fit or Fill makes that view again for the narrower canvas,
// and closing it widens it; a free camera keeps the cards where they stood on the screen.
func TestSidebarToggleKeepsTheView(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	pressKey(m, "f")
	pressKey(m, "s")
	cw, ch := m.canvasSize()
	if m.viewing.mode != viewFit {
		t.Fatalf("view %v after opening under Fit", m.viewing.mode)
	}
	for _, c := range m.Tiles {
		if f := c.frameSize(); c.at.X < 0 || c.at.X+f.Width > cw || c.at.Y+f.Height > ch {
			t.Errorf("%s at %v size %v outside %dx%d", c.Name, c.at, f, cw, ch)
		}
	}
	pressKey(m, "2")
	pressKey(m, "space")
	pressKey(m, "s")
	if m.viewing.mode != viewFill || m.viewing.tile != m.named("B") {
		t.Fatalf("view %v after closing under Fill", m.viewing.mode)
	}
	cw, ch = m.canvasSize()
	b := m.named("B")
	if f := b.frameSize(); abs(b.at.X+f.Width/2-cw/2) > 1 {
		t.Errorf("Fill not recentred on the wider canvas: card at %v size %v, canvas %d", b.at, f, cw)
	}
	// Space after a toggle in Fill goes back to a camera made for the canvas as it is now
	// (review M2): Fit is made again for the new width, and a free camera moves with the origin.
	m2, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	pressKey(m2, "f")
	m2.selectAndRaise(m2.Tiles[1]) // a click selects without moving the camera, so Fit stays lit
	pressKey(m2, "space")          // Fill, from Fit
	pressKey(m2, "s")              // the canvas narrows under it
	pressKey(m2, "space")          // back
	cw2, ch2 := m2.canvasSize()
	if m2.viewing.mode != viewFit {
		t.Fatalf("Space after the toggle left view %v, want Fit", m2.viewing.mode)
	}
	for _, c := range m2.Tiles {
		if f := c.frameSize(); c.at.X < 0 || c.at.X+f.Width > cw2 || c.at.Y+f.Height > ch2 {
			t.Errorf("Fit lit, but %s at %v size %v lies outside the %dx%d canvas", c.Name, c.at, f, cw2, ch2)
		}
	}
	m3, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	m3.Viewport = Viewport{Position: FPoint{3, 2}, Zoom: 1}
	m3.relayout()
	pressKey(m3, "1")
	m3.relayout()
	ax, ay := m3.fromCanvas(m3.Tiles[0].at.X, m3.Tiles[0].at.Y)
	pressKey(m3, "space")
	pressKey(m3, "s")
	pressKey(m3, "space")
	m3.relayout()
	if bx, by := m3.fromCanvas(m3.Tiles[0].at.X, m3.Tiles[0].at.Y); bx != ax || by != ay {
		t.Errorf("a free camera: card A was at %d,%d on the screen before Fill, %d,%d after toggling and Space", ax, ay, bx, by)
	}
	// Free: cards stay put on the screen.
	pressKey(m, "esc")
	m.viewing = viewState{}
	m.Viewport = Viewport{Position: FPoint{10, 5}, Zoom: 1}
	m.relayout()
	at := func(tl *Tile) (int, int) { return m.fromCanvas(tl.at.X, tl.at.Y) }
	x0, y0 := at(m.Tiles[0])
	pressKey(m, "s")
	m.relayout()
	if x1, y1 := at(m.Tiles[0]); x1 != x0 || y1 != y0 {
		t.Errorf("toggling moved a card on the screen from %d,%d to %d,%d", x0, y0, x1, y1)
	}
}

// A click on a row selects that window and Fills it: centred on the canvas right of the
// sidebar, uncapped, the view lit as Fill.
func TestSidebarRowClickSelectsAndFills(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8}, [4]int{20, 40, 30, 8})
	// Two lines a row: window 2 is on lines 3 and 4.
	lclick(m, 5, 3)
	if m.selected() != m.named("B") {
		t.Fatalf("selected %q", selName(m))
	}
	if m.viewing.mode != viewFill || m.viewing.tile != m.named("B") {
		t.Fatalf("view %v on %v", m.viewing.mode, m.viewing.tile)
	}
	cw, ch := m.canvasSize()
	b := m.named("B")
	f := b.frameSize()
	if abs(b.at.X+f.Width/2-cw/2) > 1 || abs(b.at.Y+f.Height/2-ch/2) > 1 {
		t.Errorf("card at %v size %v is off the middle of the %dx%d canvas", b.at, f, cw, ch)
	}
	if m.zoom() <= 1 {
		t.Errorf("Fill stopped at %v", m.zoom())
	}
	// The second line of a row is the row too.
	lclick(m, 5, 6)
	if m.selected() != m.named("C") || m.viewing.tile != m.named("C") {
		t.Fatalf("the second line of C's row selected %q", selName(m))
	}
	// Space returns to the camera from before the first row click, as in Fill.
	pressKey(m, "space")
	if m.viewing.mode != viewFree {
		t.Errorf("Space after row clicks left %v", m.viewing.mode)
	}
}

// Clicking blank sidebar below the rows, or its divider, does nothing: not select, deselect or pan.
func TestSidebarBlankClickDoesNothing(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	pressKey(m, "1")
	v, sel := m.Viewport, m.Selected
	lclick(m, 5, 25)
	lclick(m, sidebarDefaultWidth-1, 10)
	if m.Selected != sel || m.Viewport != v || m.viewing.mode != viewFree {
		t.Errorf("a blank click changed selection %d→%d, view %v→%v, mode %v", sel, m.Selected, v, m.Viewport, m.viewing.mode)
	}
	// And a press that starts on the sidebar and drags onto the canvas pans nothing.
	press(m, 5, 25)
	motion(m, 60, 10)
	release(m, 60, 10)
	if m.Viewport != v {
		t.Errorf("a drag from the sidebar panned the view: %v→%v", v, m.Viewport)
	}
}

// A second click on the same row inside the double-click gap Focuses it, waiting out tmux's own timer.
func TestSidebarRowDoubleClickFocuses(t *testing.T) {
	m, entered := sideModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	now := time.Unix(1000, 0)
	m.clock = func() time.Time { return now }
	m.entryDelay = 0 // the default wait
	lclick(m, 5, 3)
	now = now.Add(120 * time.Millisecond)
	cmd := lclick(m, 5, 4) // the row's second line: the same row
	if len(*entered) != 0 || cmd == nil || !m.named("B").entering {
		t.Fatalf("a double-click entered at once or left no wait: entered %v cmd %v entering %v", *entered, cmd != nil, m.named("B").entering)
	}
	m.Update(cmd())
	if len(*entered) != 1 || (*entered)[0] != "B" {
		t.Fatalf("entered %v after the wait", *entered)
	}
	// Two slow clicks, and clicks on two rows, are not a double-click.
	*entered = nil
	now = now.Add(2 * time.Second)
	lclick(m, 5, 3)
	now = now.Add(900 * time.Millisecond)
	lclick(m, 5, 3)
	now = now.Add(100 * time.Millisecond)
	lclick(m, 5, 1)
	if len(*entered) != 0 || m.entering != nil {
		t.Fatalf("clicks that were no double-click entered %v (waiting %v)", *entered, m.entering)
	}
}

// A card click then a row click is not a double-click, and nor is a row click then a card click.
func TestSidebarRowAndCardClicksDoNotPair(t *testing.T) {
	m, entered := sideModel([4]int{2, 1, 30, 8})
	m.entryDelay = -1
	now := time.Unix(1000, 0)
	m.clock = func() time.Time { return now }
	a := m.Tiles[0]
	sx, sy := m.fromCanvas(a.at.X, a.at.Y)
	lclick(m, sx+3, sy+1) // the card's title
	now = now.Add(100 * time.Millisecond)
	lclick(m, 5, 1) // its row
	now = now.Add(100 * time.Millisecond)
	lclick(m, sx+3, sy+1)
	if len(*entered) != 0 {
		t.Fatalf("mixed clicks entered %v", *entered)
	}
}

// The wheel over the sidebar scrolls the list and never zooms; over the canvas it still zooms.
func TestSidebarWheelScrollsTheListNotTheZoom(t *testing.T) {
	var rects [][4]int
	for i := 0; i < 40; i++ {
		rects = append(rects, [4]int{(i % 8) * 22, (i / 8) * 8, 20, 6})
	}
	m, _ := sideModel(rects...)
	wheel := func(x, y int, b tea.MouseButton) {
		m.Update(tea.MouseMsg{X: x, Y: y, Button: b, Action: tea.MouseActionPress})
	}
	z, v := m.zoom(), m.Viewport
	wheel(5, 5, tea.MouseButtonWheelDown)
	wheel(5, 5, tea.MouseButtonWheelDown)
	wheel(5, 5, tea.MouseButtonWheelDown)
	if m.sidebar.scroll != 3 {
		t.Fatalf("scroll %d after three notches down", m.sidebar.scroll)
	}
	if m.zoom() != z || m.Viewport != v {
		t.Fatalf("the wheel over the sidebar moved the camera: zoom %v→%v", z, m.zoom())
	}
	if first := strings.TrimSpace(side(lines(m)[1])); first != "D" {
		t.Errorf("after scrolling three the first row is %q", first)
	}
	wheel(5, 5, tea.MouseButtonWheelUp)
	if m.sidebar.scroll != 2 {
		t.Fatalf("scroll %d after one back", m.sidebar.scroll)
	}
	for i := 0; i < 80; i++ {
		wheel(5, 5, tea.MouseButtonWheelDown)
	}
	if _, visible := m.sidebarShape(40); m.sidebar.scroll != 40-visible {
		t.Fatalf("scroll %d past the end, want %d", m.sidebar.scroll, 40-visible)
	}
	// A sideways wheel does nothing over it; over the canvas the wheel zooms.
	s := m.sidebar.scroll
	wheel(5, 5, tea.MouseButtonWheelRight)
	if m.sidebar.scroll != s || m.zoom() != z {
		t.Error("a sideways wheel over the sidebar did something")
	}
	wheel(60, 10, tea.MouseButtonWheelUp)
	if m.zoom() == z {
		t.Error("the wheel over the canvas no longer zooms")
	}
}

// A click on a row of a scrolled list picks the row drawn there.
func TestSidebarScrolledRowClick(t *testing.T) {
	var rects [][4]int
	for i := 0; i < 40; i++ {
		rects = append(rects, [4]int{(i % 8) * 22, (i / 8) * 8, 20, 6})
	}
	m, _ := sideModel(rects...)
	m.sidebar.scroll = 10
	m.Dirty = true
	m.compose()
	lclick(m, 5, 3) // one-line rows now: line 3 is the third shown, window 13
	if got := m.selected(); got == nil || got.WindowIndex != 13 {
		t.Fatalf("selected %v", got)
	}
}

// The selected card and the selected row are one selection: a key selection scrolls the
// row into view and marks it; a row click shows on the card.
func TestSidebarSelectionIsOneSelection(t *testing.T) {
	var rects [][4]int
	for i := 0; i < 40; i++ {
		rects = append(rects, [4]int{(i % 8) * 22, (i / 8) * 8, 20, 6})
	}
	m, _ := sideModel(rects...)
	m.pick(m.Tiles[35]) // window 36, far below the first screen of rows
	ls := lines(m)
	// No marker: the row shows by its highlight alone, so find it by where the list put it.
	rows, shown := m.sidebarRows(), -1
	nlines, visible := m.sidebarShape(len(rows))
	for i, r := range rows {
		if r.tile == m.Tiles[35] {
			shown = i - m.sidebar.scroll
		}
	}
	if shown < 0 || shown >= visible {
		t.Fatal("the selected window's row is not on screen")
	}
	if got := strings.TrimSpace(side(ls[1+shown*nlines])); got != "d" {
		t.Errorf("the selected row is %q, want window 36's name, d", got)
	}
	// Selecting by row shows on the card: the card draws as the selected one (double frame).
	first := m.sidebarRows()[m.sidebar.scroll].tile
	lclick(m, 5, 1)
	if m.selected() != first {
		t.Fatalf("selected %q, the first row shown is %q", selName(m), first.Name)
	}
}

// With no window selected no row is marked.
func TestSidebarNothingSelectedMarksNoRow(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6})
	for i, l := range lines(m)[1:8] {
		if strings.HasPrefix(l, "›") {
			t.Errorf("line %d marked with nothing selected: %q", i+1, l)
		}
	}
}

// Windows that are off the map are not in the list (they stay in the menu until the palette lands).
func TestSidebarListsMappedWindowsOnly(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6})
	m.setMapped(m.Tiles[1].ID, false)
	m.compose()
	if rows := m.sidebarRows(); len(rows) != 1 || rows[0].tile != m.Tiles[0] {
		t.Fatalf("rows %v", rows)
	}
	if strings.Contains(strings.Join(lines(m)[1:6], "\n"), "2 B") {
		t.Error("an off-map window is listed")
	}
}

// Open or closed and the width save with the layout and come back; a file that never
// had it means closed; a bad width means the default.
func TestSidebarSavesWithTheLayout(t *testing.T) {
	m, dir := persistModel(t)
	m.Tiles = []*Tile{arranged("@1", "a", 0, 1)}
	m.sidebar = sidebar{open: true, width: 32}
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	store, _ := loadLayout(dir)
	if !store.sidebar.Open || store.sidebar.Width != 32 {
		t.Fatalf("read back %+v", store.sidebar)
	}
	// Closed again, the width stays so the next open is the same.
	m.sidebar.open = false
	_ = m.saveLayout()
	store, _ = loadLayout(dir)
	if store.sidebar.Open || store.sidebar.Width != 32 {
		t.Fatalf("closed, read back %+v", store.sidebar)
	}
	// Nothing set, nothing written: an older file and a new one read the same.
	m2, dir2 := persistModel(t)
	m2.Tiles = []*Tile{arranged("@1", "a", 0, 1)}
	_ = m2.saveLayout()
	if data := readLayoutFile(t, dir2); strings.Contains(data, "sidebar") {
		t.Errorf("an untouched sidebar was written: %s", data)
	}
	if s, _ := loadLayout(dir2); s.sidebar.Open {
		t.Error("no entry read as open")
	}
	// A width outside the range falls back to the default.
	m.sidebar = sidebar{open: true, width: 3}
	if m.sidebarSetWidth() != sidebarDefaultWidth {
		t.Errorf("width 3 gave %d", m.sidebarSetWidth())
	}
	m.sidebar.width = 0
	if m.sidebarSetWidth() != sidebarDefaultWidth {
		t.Errorf("no width gave %d", m.sidebarSetWidth())
	}
}

// Toggling the sidebar saves at once (the key and the button), not only at the next gesture.
func TestSidebarToggleSaves(t *testing.T) {
	m, dir := persistModel(t)
	m.Tiles = []*Tile{arranged("@1", "a", 0, 1)}
	m.Width, m.Height = 100, 30
	pressKey(m, "s")
	if s, _ := loadLayout(dir); !s.sidebar.Open {
		t.Fatal("opening did not save")
	}
	pressKey(m, "s")
	if s, _ := loadLayout(dir); s.sidebar.Open {
		t.Fatal("closing did not save")
	}
}

// The bar's ◧ is lit while the sidebar shows, and not when it has folded away.
func TestSidebarButtonLights(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 20, 6})
	lit := func() bool {
		left, _ := m.barPieces(0)
		for _, p := range left {
			if p.key == "sidebar" {
				return p.style == barOn
			}
		}
		t.Fatal("no sidebar button")
		return false
	}
	if lit() {
		t.Error("lit while closed")
	}
	pressKey(m, "s")
	if !lit() {
		t.Error("not lit while open")
	}
	m.Width = sidebarMinTerminal - 1
	if lit() {
		t.Error("lit while folded away")
	}
}

// `>` opens the palette while the sidebar is open, and the sidebar stays.
func TestSidebarLeavesThePaletteOnGreaterThan(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6})
	pressKey(m, ">")
	if !m.pal.open || !m.sidebar.open {
		t.Fatalf("menu %v sidebar %v", m.pal.open, m.sidebar.open)
	}
}

// A window's second line is its headline, as the far card draws it. A widget's far card
// shows its meters alone, but its sidebar row has no meters, so the row says the text its
// program publishes (Bob, 2026-11-27, about 09:46: "yes to all three"; usage-watch
// --display sets @tw-widget and @tw_status_text "5h 23% · wk 46%").
func TestSidebarSecondLineIsTheFarCardsHeadline(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6})
	say(m, m.Tiles[0], KindWait, "run tests? race suite", 0)
	say(m, m.Tiles[1], KindWork, "5h 23% · wk 46%", 0)
	m.Tiles[1].Sig.Voice.Widget = true
	m.refreshStatuses()
	m.markAll()
	ls := lines(m)
	if !strings.Contains(ls[2], "run tests? race suite") {
		t.Errorf("headline line %q", ls[2])
	}
	if !strings.Contains(ls[4], "5h 23% · wk 46%") {
		t.Errorf("a widget's row says %q, not its published text", ls[4])
	}
	// The far card stays meters only: the text is not drawn there.
	if got := m.Tiles[1].voice(chromeFor(m.Tiles[1].Status, false, false)); got.Text != "" {
		t.Errorf("a widget's far card has the headline %q", got.Text)
	}
}

// A long name and headline are cut with an ellipsis before the divider.
func TestSidebarCutsLongText(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6})
	m.Tiles[0].Name = strings.Repeat("long-name-", 8)
	say(m, m.Tiles[0], KindWait, strings.Repeat("a long headline ", 10), 0)
	ls := lines(m)
	for _, i := range []int{1, 2} {
		if divider(ls[i]) != "│" {
			t.Errorf("line %d crosses the divider: %q", i, ls[i])
		}
		if !strings.Contains(side(ls[i]), "…") {
			t.Errorf("line %d is not cut with an ellipsis: %q", i, side(ls[i]))
		}
	}
}

func readLayoutFile(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "layout.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A rename or an index change shows in the sidebar even when the window's card lies off
// the canvas, and a click lands on the row that is drawn (review M1): before, reconcile
// dirtied only the card, and compose redraws a card only when it is on the canvas.
func TestSidebarFollowsARenameAndAnIndexChange(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	m.sidebar.open = true
	m.Update(tea.WindowSizeMsg{Width: 187, Height: 53})
	syncReview(t, m, now)
	m.compose()
	if len(m.Tiles) < 5 {
		t.Fatalf("%d cards", len(m.Tiles))
	}
	// Fill the first window: the others lie off the canvas.
	lclick(m, 4, 1)
	m.compose()
	if m.viewing.mode != viewFill {
		t.Fatalf("view %v", m.viewing.mode)
	}
	other := m.Tiles[3]
	if m.visible(other) {
		t.Fatal("the test needs a card off the canvas")
	}
	h.must(t, "rename-window", "-t", h.c.Session+":"+other.ID, "renamed-now")
	syncReview(t, m, now)
	drawn := func() []string { m.compose(); return strings.Split(ansi.Strip(m.view), "\n") }
	if ls := drawn(); !strings.Contains(strings.Join(ls, "\n"), "renamed-now") {
		t.Errorf("a rename of an off-canvas window did not reach its row:\n%s", strings.Join(ls[:12], "\n"))
	}
	// Move window 3 out to index 9: rows 4 and 5 move up, and a click on a drawn row
	// must hit that row's window.
	moved := m.Tiles[2]
	h.must(t, "move-window", "-d", "-s", h.c.Session+":"+moved.ID, "-t", h.c.Session+":9")
	syncReview(t, m, now)
	ls := drawn()
	for y := 1; y < 12; y += 2 {
		row := strings.Fields(side(ls[y]))
		if len(row) < 1 {
			continue
		}
		if r := m.rowAt(5, y); r == nil || r.tile.Name != strings.TrimPrefix(row[0], "›") {
			t.Errorf("line %d draws %q but rowAt gives %v", y, side(ls[y]), r)
		}
	}
	// The rows follow the new index order, though no index is drawn.
	rows := m.sidebarRows()
	for i := 1; i < len(rows); i++ {
		if rows[i-1].tile.WindowIndex > rows[i].tile.WindowIndex {
			t.Errorf("rows %d and %d are out of index order: %d then %d", i-1, i, rows[i-1].tile.WindowIndex, rows[i].tile.WindowIndex)
		}
	}
	if rows[len(rows)-1].tile != moved {
		t.Errorf("the window moved to index 9 is not the last row:\n%s", strings.Join(ls[:12], "\n"))
	}
}

func itoa(n int) string { return fmt.Sprint(n) }

// The wheel zooms about the pointer, measured on the canvas right of the sidebar: the
// world point under the pointer stays under it (review T1; the brief's first-named
// conversion, which a hand subtraction of the bar's row alone would leave out).
func TestSidebarWheelKeepsThePointOnTheSameWorldPoint(t *testing.T) {
	m, _ := sideModel([4]int{10, 4, 40, 12})
	px, py := sidebarDefaultWidth+25, 9 // on the card, right of the sidebar
	worldAt := func() (float64, float64) {
		cx, cy := m.toCanvas(px, py)
		z, v := m.zoom(), m.Viewport.Position
		return v.X + float64(cx)/z, v.Y + float64(cy)/z
	}
	wx, wy := worldAt()
	m.Update(tea.MouseMsg{X: px, Y: py, Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	if m.zoom() <= 1 {
		t.Fatalf("zoom %v: the wheel did not zoom in", m.zoom())
	}
	if nx, ny := worldAt(); absf(nx-wx) > 0.01 || absf(ny-wy) > 0.01 {
		t.Errorf("the world point under the pointer moved from %.2f,%.2f to %.2f,%.2f", wx, wy, nx, ny)
	}
}

// The layout's sidebar comes back when the map starts (review T2): applyLayout is what
// Launch calls on the layout it read.
func TestSidebarIsRestoredAtLaunch(t *testing.T) {
	m, dir := persistModel(t)
	m.Tiles = []*Tile{arranged("@1", "a", 0, 1)}
	m.sidebar = sidebar{open: true, width: 34}
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	fresh := &Model{Selected: -1, Width: 120, Height: 30}
	fresh.layout, fresh.Viewport = loadLayout(dir)
	fresh.applyLayout()
	if !fresh.sidebar.open || fresh.sidebarWidth() != 34 {
		t.Fatalf("restored sidebar %+v, width %d", fresh.sidebar, fresh.sidebarWidth())
	}
	if x, _, w, _ := fresh.canvasRect(); x != 34 || w != 86 {
		t.Errorf("the canvas starts at %d, %d wide", x, w)
	}
	// And a layout without one starts closed.
	m2, dir2 := persistModel(t)
	m2.Tiles = []*Tile{arranged("@1", "a", 0, 1)}
	_ = m2.saveLayout()
	again := &Model{Selected: -1, Width: 120, Height: 30}
	again.layout, again.Viewport = loadLayout(dir2)
	again.applyLayout()
	if again.sidebar.open {
		t.Error("a layout with no sidebar started open")
	}
}

// An open palette is drawn over the sidebar's columns and takes the click first: a click on
// a palette row that lies over a sidebar row chooses the palette's row, and fills nothing
// (review T3; controlAt asks the palette before the rows).
func TestSidebarOpenPaletteTakesThePressBeforeTheRows(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	m.Width = 80 // the palette (70 columns here) then starts inside the sidebar's 28
	m.selectAndRaise(m.named("B"))
	m.compose()
	pressKey(m, ">")
	if !m.pal.open {
		t.Fatal("the palette did not open")
	}
	m.compose()
	r := m.pal.rect
	y := visiblePaletteRow(m, "Rename window")
	if r.w == 0 || r.x >= sidebarDefaultWidth-4 || y < 0 {
		t.Fatalf("palette rect %+v, Rename window row at %d: it does not lie over the sidebar", r, y)
	}
	if m.rowAt(r.x+3, y) == nil {
		t.Fatalf("no sidebar row under the palette row at (%d, %d): the test would prove nothing", r.x+3, y)
	}
	lclick(m, r.x+3, y)
	if m.pal.open || !m.tmenu.open || m.tmenu.mode != tmRename {
		t.Fatalf("the click did not run the palette's Rename window row (palette %v, popup %+v)", m.pal.open, m.tmenu)
	}
	if m.viewing.mode == viewFill {
		t.Error("the click also Filled a window through the row under the palette")
	}
}

// A row is drawn in its state's colour, and the selected row in its state's fill with
// dark text and bold, with no marker (the other row tests strip the colour, review T4).
func TestSidebarRowColours(t *testing.T) {
	saved := colourProfile
	colourProfile = termenv.TrueColor
	t.Cleanup(func() { colourProfile = saved })
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6}, [4]int{50, 0, 20, 6})
	say(m, m.Tiles[0], KindWait, "run tests?", time.Minute)
	say(m, m.Tiles[1], KindFail, "broke", time.Minute)
	m.selectAndRaise(m.Tiles[1])
	m.markAll()
	m.compose()
	var screen uv.Buffer
	screen.Resize(m.Width, m.Height)
	m.drawSidebar(&screen)
	cell := func(x, y int) *uv.Cell {
		c := screen.CellAt(x, y)
		if c == nil {
			t.Fatalf("no cell at %d,%d", x, y)
		}
		return c
	}
	// Window 1 waits, unselected: its name is in the wait colour on the plain background.
	if c := cell(0, 1); !sameColour(c.Style.Fg, colourOf(Looks[KindWait].Fill)) || c.Style.Bg != nil {
		t.Errorf("the waiting row's name: fg %v bg %v, want fg %v and no background", c.Style.Fg, c.Style.Bg, colourOf(Looks[KindWait].Fill))
	}
	// Window 2 failed and is selected: the fail fill behind dark text, bold.
	if c := cell(0, 3); !sameColour(c.Style.Bg, colourOf(Looks[KindFail].Fill)) || !sameColour(c.Style.Fg, colourOf(Looks[KindFail].Text)) || c.Style.Attrs&uv.AttrBold == 0 {
		t.Errorf("the selected row's name: fg %v bg %v attrs %v", c.Style.Fg, c.Style.Bg, c.Style.Attrs)
	}
	for y := 3; y <= 4; y++ { // no marker column: nothing on the row draws a ›
		for x := 0; x < sidebarDefaultWidth-1; x++ {
			if c := cell(x, y); c.Content == "›" {
				t.Errorf("a marker at %d,%d", x, y)
			}
		}
	}
	// The whole width of both its lines carries the fill, not just the text.
	for _, y := range []int{3, 4} {
		if c := cell(14, y); !sameColour(c.Style.Bg, colourOf(Looks[KindFail].Fill)) {
			t.Errorf("line %d of the selected row has bg %v mid-row", y, c.Style.Bg)
		}
	}
	// A window with no state is plain 252, not the card's dark grey.
	if c := cell(0, 5); !sameColour(c.Style.Fg, colourOf("252")) {
		t.Errorf("a plain row's name is %v", c.Style.Fg)
	}
	// With no colour at all the selected row still reads: bold and reversed.
	colourProfile = termenv.Ascii
	screen = uv.Buffer{}
	screen.Resize(m.Width, m.Height)
	m.drawSidebar(&screen)
	for _, y := range []int{3, 4} {
		if c := cell(0, y); c.Style.Attrs&uv.AttrReverse == 0 || (y == 3 && c.Style.Attrs&uv.AttrBold == 0) {
			t.Errorf("no colour: the selected row's line %d has attrs %v, want it reversed (and its name bold)", y, c.Style.Attrs)
		}
	}
	if c := cell(0, 1); c.Style.Attrs&uv.AttrReverse != 0 {
		t.Errorf("no colour: an unselected row is reversed")
	}
}

// Pressing on a row and letting go off the list does nothing: a row clicks on release over
// the row it was pressed on, as the bar's buttons do (review T4). Letting go on another row
// used to do nothing too; since sidebar-drag-and-drop it drops the first on the second
// (sidebar_drag_test.go).
func TestSidebarPressOnOneRowReleaseOnAnotherCancels(t *testing.T) {
	m, entered := sideModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8}, [4]int{20, 40, 30, 8})
	m.Tiles[1].parent = "@1" // B under A: a drop of B on the foot or a row would change its parent
	m.markAll()
	m.compose()
	press(m, 5, 3)
	motion(m, 5, 5)
	motion(m, 60, 10)
	release(m, 60, 10)
	if m.selected() != nil || m.viewing.mode != viewFree || len(*entered) != 0 || m.Tiles[1].parent != "@1" {
		t.Fatalf("selected %q, view %v, entered %v", selName(m), m.viewing.mode, *entered)
	}
	// A press and release on the same row, with motion between the two lines of it, still counts.
	press(m, 5, 1)
	motion(m, 5, 2)
	release(m, 5, 2)
	if m.selected() != m.named("A") || m.viewing.mode != viewFill {
		t.Fatalf("a click that wandered within its row: selected %q, view %v", selName(m), m.viewing.mode)
	}
}

// A resize remakes a lit Fit or Fill for the new canvas (review L1): across 80 columns
// the sidebar changes the canvas by 28 columns at once.
func TestResizeRemakesFitAndFill(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	m.readOnce = func() error { return nil } // no tmux behind the model
	m.sidebar.open = true
	m.Update(tea.WindowSizeMsg{Width: sidebarMinTerminal - 1, Height: 30})
	pressKey(m, "f")
	m.Update(tea.WindowSizeMsg{Width: sidebarMinTerminal, Height: 30})
	cw, ch := m.canvasSize()
	if cw != sidebarMinTerminal-sidebarDefaultWidth || m.viewing.mode != viewFit {
		t.Fatalf("canvas %d wide, view %v", cw, m.viewing.mode)
	}
	for _, c := range m.Tiles {
		if f := c.frameSize(); c.at.X < 0 || c.at.X+f.Width > cw || c.at.Y+f.Height > ch {
			t.Errorf("Fit lit, but %s at %v size %v lies outside the %dx%d canvas", c.Name, c.at, f, cw, ch)
		}
	}
	m.selectAndRaise(m.Tiles[1])
	pressKey(m, "space")
	m.Update(tea.WindowSizeMsg{Width: sidebarMinTerminal - 1, Height: 30})
	cw, ch = m.canvasSize()
	b := m.Tiles[1]
	if f := b.frameSize(); m.viewing.mode != viewFill || abs(b.at.X+f.Width/2-cw/2) > 1 || b.at.X+f.Width > cw {
		t.Errorf("Fill after widening: card at %v size %v on a %dx%d canvas", b.at, f, cw, ch)
	}
	// A free camera is left where it is.
	pressKey(m, "+")
	v := m.Viewport
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if m.Viewport != v || m.viewing.mode != viewFree {
		t.Errorf("a free camera moved on a resize: %v → %v, view %v", v, m.Viewport, m.viewing.mode)
	}
}

// Under 80 columns, where no sidebar can show, the ◧ button opens the palette, which holds
// what the menu did, so it never looks dead; `s` only flips the setting (review L3, a reading for Bob).
func TestSidebarButtonOpensThePaletteWhereNoSidebarFits(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 20, 6})
	m.readOnce = func() error { return nil } // no tmux behind the model
	m.Update(tea.WindowSizeMsg{Width: sidebarMinTerminal - 1, Height: 30})
	m.Dirty = true
	m.compose()
	clickTool(m, zoneOf(t, m, "sidebar"), 0)
	if !m.pal.open || m.sidebar.open {
		t.Fatalf("on %d columns the button left menu open %v, sidebar open %v", m.Width, m.pal.open, m.sidebar.open)
	}
	m.closePalette()
	pressKey(m, "s")
	if m.pal.open || !m.sidebar.open {
		t.Errorf("s: menu open %v, setting %v", m.pal.open, m.sidebar.open)
	}
	// Wide enough, the button is the sidebar's again.
	m.Update(tea.WindowSizeMsg{Width: sidebarMinTerminal, Height: 30})
	m.sidebar.open = false
	m.Dirty = true
	m.compose()
	clickTool(m, zoneOf(t, m, "sidebar"), 0)
	if m.pal.open || !m.sidebar.open {
		t.Errorf("on %d columns the button left menu open %v, sidebar open %v", m.Width, m.pal.open, m.sidebar.open)
	}
}

// The launch popup stays within the 12 rows of the smallest terminal the map runs in: at
// 40 columns its text wraps to the popup's inner width, and the popup is the lines plus
// five rows of border, title and prompt (review L5; it had grown to 14, master's was 13).
func TestLaunchHelpFitsTheSmallestTerminal(t *testing.T) {
	inner := min(62, minWidth-2) - 4
	if rows := len(helpLines(inner)) + 5; rows > minHeight {
		t.Errorf("the launch popup takes %d rows at %d columns; the smallest terminal has %d", rows, minWidth, minHeight)
	}
	for _, key := range []string{"> the palette", "◧", "sidebar"} {
		if !strings.Contains(helpText, key) {
			t.Errorf("the launch popup no longer teaches %q", key)
		}
	}
}
