package canvas

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// The sidebar (sidebar-flat, 2026-11-26): a column on the left of the map that lists
// the windows, two lines each. The first line is the window's name (no index: Bob,
// 2026-11-27), with its age and state mark right of it, in the state's colour; the second is
// the window's headline (the line the far card carries, and for a widget the text its program
// publishes; Tile.headline), dim, under the name. When the list outgrows the height the rows
// fold to one line each, and past that it scrolls.
//
// It is a navigator, not a second mode (Bob, 2026-11-21: "it's sort of orienting the
// camera"): the canvas to its right is the same canvas, narrower. Everything that
// measures the canvas reads canvasRect (zoom.go), which takes the sidebar's columns
// off its left, so Fit, Fill, hit tests, the wheel and drawing all follow.
//
// A press on a row that moves is a drag: dropped on another row it makes that window's
// child, on the foot top-level (sidebar_drag.go).
//
// A click on a row selects that window and Fills it (Bob, 2026-11-26: Fit is every
// card, Fill one window centred with a little padding, Focus entering it in tmux); a
// second click on the same row Focuses it, by the same wait the map's own
// double-click uses (enterSoon). The wheel over it scrolls the list.
//
// The row list is the window tree (tree.go), depth first, siblings by window index
// (window-tree, Bob's decision 20): a window's children nest under it.
//
// The columns are dense (sidebar-dense-tree, Bob, 2026-11-27: "a lot of wasted space to the
// left of the sidebar items ... parenting should be communicated in a denser format"; he
// picked form d from the captures at 17:09). There is no marker column, no reserved slot and
// no index: a row's name starts at the least column that still shows its depth. A top-level
// window with no children starts at column 0; a top-level parent holds its ▾ (open) or ▸
// (folded) at column 0 and starts its name at column 1; a child's name starts one cell right
// of its parent's name. A thin tree rule in the cell left of the name (├ └ for a leaf, │ down
// the cell of a family with more siblings below) draws the family, each parent's children in
// that parent's own colour; a parent's glyph takes the connector's cell. The headline line
// starts under the name, never further right. A click on the glyph or the cell left of it
// folds or unfolds the family; a folded parent shows how many windows lie below it and what
// state they are in ("+3 · 2 work · 1 fail"). The fold state is kept for this run of the
// map, not saved. rowAt is the one place a point becomes a row (sidebar-drag-and-drop).
// The selected row shows by its highlight alone (reversed when there is no colour).
//
// Bob's picks, 2026-11-26 (design note section 6): two-line rows folding to one when
// crowded (19); window-index order for now (20); about 28 columns, saved with the
// layout along with open or closed (21); `s` and the bar's ◧ toggle it (17).

const (
	// sidebarDefaultWidth is the sidebar's width in columns, its divider included.
	sidebarDefaultWidth = 28
	// The range a saved width may take; a value outside it means the default.
	sidebarMinWidth, sidebarMaxWidth = 16, 60
	// Under this many terminal columns the sidebar folds itself away: the canvas
	// would be too narrow to read.
	sidebarMinTerminal = 80
)

// sidebar is the sidebar's state: what the layout file saves (open, width) and what
// the list shows now.
type sidebar struct {
	open   bool
	width  int    // columns; 0 means sidebarDefaultWidth
	scroll int    // the first row shown, in rows (not lines)
	seen   string // the window ID that was selected when the list last scrolled to show it
	// rows is the list as the latest compose drew it. A click, the wheel and the next
	// draw all read this one list, so a click always lands on the row on the screen.
	rows []sidebarRow
	// folded holds the windows whose families are folded away, by window ID. Kept for
	// this run of the map.
	folded map[string]bool
	// offOpen unfolds the foot's "Off the map" section (a view setting, not saved).
	offOpen bool
}

// sidebarRow is one row of the list: a window, how deep it nests, and, for a window
// with children, how many windows lie below it and whether they are folded away.
type sidebarRow struct {
	tile   *Tile
	depth  int
	below  []*Tile // every window under it in the tree, in tree order
	folded bool
	// The columns (rowColumns): where the name and the headline start, where the fold glyph
	// sits (-1 on a window with no children), and the tree rule's cells on the name's line and
	// on the headline's.
	name  int
	glyph int
	rule  []ruleCell
	trunk []ruleCell
}

// ruleCell is one cell of the tree rule: a column, the character and the family colour (a
// 256-colour index) it draws in.
type ruleCell struct {
	col int
	s   string
	ink string
}

// sidebarWidth is how many columns the sidebar takes now: none while it is closed,
// while the terminal is too narrow or while the map is too small to draw.
func (m *Model) sidebarWidth() int {
	if !m.sidebar.open || m.small || m.Width < sidebarMinTerminal {
		return 0
	}
	// A width saved on a wide terminal still leaves this one's canvas half the columns
	// (batch 1 review, 2026-11-28); the saved width itself is kept for a wider one.
	return min(m.sidebarSetWidth(), sidebarMaxFor(m.Width))
}

// sidebarSetWidth is the width the sidebar takes when it shows.
func (m *Model) sidebarSetWidth() int {
	w := m.sidebar.width
	if w < sidebarMinWidth || w > sidebarMaxWidth {
		return sidebarDefaultWidth
	}
	return w
}

// sidebarRows is the list the latest compose drew (sidebarSync builds it).
func (m *Model) sidebarRows() []sidebarRow { return m.sidebar.rows }

// buildSidebarRows is the list: the tree depth first, top-level windows and siblings
// in window-index order, a folded window's family left out.
func (m *Model) buildSidebarRows() []sidebarRow {
	f := m.family()
	var rows []sidebarRow
	f.walk(func(t *Tile, depth int) bool {
		r := sidebarRow{tile: t, depth: depth}
		if len(f.children(t)) > 0 {
			r.below = f.descendants(t)
			r.folded = m.sidebar.folded[t.ID]
		}
		rows = append(rows, r)
		return !r.folded
	})
	m.rowColumns(rows)
	return rows
}

// familyInks are the muted colours a family's rule draws in, one per parent in tree order
// (stable while the list scrolls or a family folds): none of them is a state's fill, so a
// rule never reads as a state.
var familyInks = []string{"67", "137", "108", "139", "109", "174"}

// sidebarMaxName is the furthest column a name starts at: rows deeper than this sit at the
// same column, so a name keeps its room in a narrow list. Those rows draw no rule of their own
// (rowColumns): sharing a column, their connectors would join the wrong rows.
const sidebarMaxName = 6

// rowColumns works out each row's columns and its tree rule from the list alone.
func (m *Model) rowColumns(rows []sidebarRow) {
	f := m.family()
	inks := map[*Tile]string{}
	for _, t := range m.treeOrder(false) {
		if len(f.children(t)) > 0 {
			inks[t] = familyInks[len(inks)%len(familyInks)]
		}
	}
	later := func(i int) bool { // does a sibling of row i follow it in the list
		for j := i + 1; j < len(rows); j++ {
			if rows[j].depth < rows[i].depth {
				return false
			}
			if rows[j].depth == rows[i].depth {
				return true
			}
		}
		return false
	}
	parent := make([]int, len(rows)) // the row of each row's parent
	byDepth := map[int]int{}         // depth -> the latest row at it
	for i := range rows {
		parent[i] = -1
		if d := rows[i].depth; d > 0 {
			parent[i] = byDepth[d-1]
		}
		byDepth[rows[i].depth] = i
	}
	for i := range rows {
		r := &rows[i]
		kids := len(r.below) > 0
		switch {
		case parent[i] >= 0:
			r.name = min(sidebarMaxName, rows[parent[i]].name+1)
		case kids:
			r.name = 1
		default:
			r.name = 0
		}
		r.glyph = -1
		if kids {
			r.glyph = max(0, r.name-1)
		}
		if parent[i] < 0 {
			continue
		}
		// Past the cap (sidebarMaxName) a row has no column of its own, so a rule drawn for it
		// would join the wrong rows: it draws none, and no trunk of its own, and its rows read as
		// sharing the capped column.
		if r.name == rows[parent[i]].name {
			continue
		}
		// The trunk of each ancestor whose family goes on below this row, in that ancestor's
		// own connector column; then this row's own connector.
		for a := parent[i]; parent[a] >= 0; a = parent[a] {
			if later(a) {
				c := ruleCell{col: rows[a].name - 1, s: "│", ink: inks[rows[parent[a]].tile]}
				r.rule, r.trunk = append(r.rule, c), append(r.trunk, c)
			}
		}
		own := ruleCell{col: r.name - 1, s: "└", ink: inks[rows[parent[i]].tile]}
		if later(i) {
			own.s = "├"
			r.trunk = append(r.trunk, ruleCell{col: own.col, s: "│", ink: own.ink})
		}
		if !kids { // a parent's glyph takes the connector's cell
			r.rule = append(r.rule, own)
		}
	}
}

// unfoldAbove unfolds the families a window sits in, so its row shows.
func (m *Model) unfoldAbove(t *Tile) {
	if len(m.sidebar.folded) == 0 {
		return
	}
	for _, a := range m.family().ancestors(t) {
		delete(m.sidebar.folded, a.ID)
	}
}

// toggleFold folds or unfolds the family under a window.
func (m *Model) toggleFold(id string) {
	if m.sidebar.folded == nil {
		m.sidebar.folded = map[string]bool{}
	}
	if m.sidebar.folded[id] {
		delete(m.sidebar.folded, id)
	} else {
		m.sidebar.folded[id] = true
	}
	m.Dirty = true
}

// sidebarShape is how the list sits in the height, less the foot: the lines a row takes (two, folding
// to one when the rows would not all fit) and how many rows show at once.
func (m *Model) sidebarShape(n int) (lines, visible int) {
	room := max(1, m.Height-1-m.sidebarFoot().h)
	lines = 2
	if n*2 > room {
		lines = 1
	}
	return lines, max(1, room/lines)
}

// sidebarSync keeps the scroll valid and the selected row on screen. The list scrolls
// to a selection only when the selection changes, so a wheel scroll away from it stays.
func (m *Model) sidebarSync() {
	if m.sidebarWidth() == 0 {
		m.sidebar.rows = nil
		return
	}
	sel := ""
	if t := m.selected(); t != nil {
		sel = t.ID
	}
	changed := sel != m.sidebar.seen
	if changed {
		// A selection must show: unfold the families it sits in. Only when the selection
		// changes, so a fold Bob makes afterwards stays.
		if t := m.selected(); t != nil {
			m.unfoldAbove(t)
		}
	}
	rows := m.buildSidebarRows()
	m.sidebar.rows = rows
	_, visible := m.sidebarShape(len(rows))
	if changed {
		m.sidebar.seen = sel
		for i, r := range rows {
			if r.tile.ID == sel {
				if i < m.sidebar.scroll {
					m.sidebar.scroll = i
				} else if i >= m.sidebar.scroll+visible {
					m.sidebar.scroll = i - visible + 1
				}
			}
		}
	}
	m.sidebar.scroll = max(0, min(m.sidebar.scroll, len(rows)-visible))
}

// rowAt is the row under a terminal cell, or nil: the one place a pointer becomes a row.
func (m *Model) rowAt(x, y int) *sidebarRow {
	sw := m.sidebarWidth()
	if sw == 0 || x < 0 || x >= sw-1 || y < 1 {
		return nil
	}
	rows := m.sidebarRows()
	lines, visible := m.sidebarShape(len(rows))
	i := m.sidebar.scroll + (y-1)/lines
	if i < 0 || i >= len(rows) || i >= m.sidebar.scroll+visible {
		return nil
	}
	return &rows[i]
}

// foldAt is the row whose fold glyph, or the cell left of it, lies under a terminal cell, or
// nil: a click there folds or unfolds that window's family, and does not select it (Bob,
// 2026-11-27: "glyph+left"; a top-level parent's glyph is at column 0, so it has no cell
// left of it).
func (m *Model) foldAt(x, y int) *sidebarRow {
	r := m.rowAt(x, y)
	if r == nil || r.glyph < 0 {
		return nil
	}
	lines, _ := m.sidebarShape(len(m.sidebarRows()))
	if (y-1)%lines != 0 {
		return nil // the second line of a two-line row
	}
	if x < r.glyph-1 || x > r.glyph {
		return nil
	}
	return r
}

// inSidebar says a terminal cell lies on the sidebar, the divider included, below the bar.
func (m *Model) inSidebar(x, y int) bool {
	sw := m.sidebarWidth()
	return sw > 0 && x >= 0 && x < sw && y >= 1
}

// toggleSidebar opens or closes the sidebar (`s`, the bar's ◧) and keeps the view
// sensible across the change: a Fit or Fill is made again for the new canvas, and a free
// camera keeps every card where it stood on the screen.
func (m *Model) toggleSidebar() {
	m.cancelEntry()
	x0, _, _, _ := m.canvasRect()
	m.sidebar.open = !m.sidebar.open
	m.sidebarMoved(x0)
	_ = m.saveLayout()
}

// sidebarMoved keeps the view sensible after the canvas's left edge moved from x0 (the
// sidebar opened, closed or changed width): a Fit or Fill is made again for the new
// canvas, and a free camera keeps every card where it stood on the screen.
func (m *Model) sidebarMoved(x0 int) {
	x1, _, _, _ := m.canvasRect()
	switch {
	case m.viewing.mode == viewFit:
		m.remakeView()
	case m.viewing.mode == viewFill && m.filledTile() != nil:
		m.remakeView()
		// The camera Space returns to was measured for the old canvas too: a free one
		// moves with the origin, as a free camera does; a Fit is made again on the way
		// back (toggleFill).
		if bz := m.viewing.before.Zoom; m.viewing.beforeMode != viewFit {
			if bz <= 0 {
				bz = 1
			}
			m.viewing.before.Position.X += float64(x1-x0) / bz
		}
	default:
		z := m.zoom()
		m.Viewport.Position.X += float64(x1-x0) / z
	}
	m.markAll()
	m.navigated()
}

// Dragging the divider (sidebar-resize, 2026-11-28): a left press on the divider column
// (the sidebar's last) starts a resize and nothing else: no row click or drag, no pan. Each
// motion sets the width to put the divider under the pointer, within the saved range and
// leaving the canvas at least half the terminal; the release saves it with the layout.
// The map's own canvas grows or shrinks; no tmux window is resized.

// sidebarResizing is set from a press on the divider until the release (or its recovery).
type sidebarResizing struct{ on bool }

// sidebarMaxFor is the widest the sidebar may be on a terminal w columns wide.
func sidebarMaxFor(w int) int {
	return max(sidebarMinWidth, min(sidebarMaxWidth, w-w/2))
}

// onDivider says a terminal cell lies on the sidebar's divider column, below the bar.
func (m *Model) onDivider(x, y int) bool {
	sw := m.sidebarWidth()
	return sw > 0 && x == sw-1 && y >= 1
}

// sidebarResizeTo sets the width so the divider sits at column x.
func (m *Model) sidebarResizeTo(x int) {
	w := max(sidebarMinWidth, min(x+1, sidebarMaxFor(m.Width)))
	if w == m.sidebarSetWidth() {
		return
	}
	x0, _, _, _ := m.canvasRect()
	m.sidebar.width = w
	m.sidebarMoved(x0)
}

// endSidebarResize finishes a divider drag, by release or by recovery, and saves once.
func (m *Model) endSidebarResize() {
	if !m.sbResize.on {
		return
	}
	m.sbResize = sidebarResizing{}
	m.Dirty = true
	_ = m.saveLayout()
}

// sidebarResizeEvent takes the mouse while a divider drag is open. It says whether it took
// the event; a press or a wheel means the release was lost, so the drag ends and the event
// goes on as any other.
func (m *Model) sidebarResizeEvent(ev tea.MouseEvent) bool {
	if !m.sbResize.on {
		return false
	}
	switch {
	case ev.Action == tea.MouseActionPress || ev.IsWheel():
		m.endSidebarResize()
		return false
	case ev.Action == tea.MouseActionMotion && ev.Button == tea.MouseButtonLeft:
		m.sidebarResizeTo(ev.X)
		return true
	case ev.Action == tea.MouseActionRelease:
		m.sidebarResizeTo(ev.X)
		m.endSidebarResize()
		return true
	}
	m.endSidebarResize() // motion with no button down: the release was lost
	return false
}

// sidebarPress is a press on the sidebar. A left press on a row arms it like any tool
// button: it acts when the release comes on the same row, and moving off it cancels
// (controlAt, activateControl). Anywhere else on the sidebar does nothing, so a click
// near the list never lands on the canvas.
func (m *Model) sidebarPress(ev tea.MouseEvent) tea.Cmd {
	m.cancelEntry()
	if ev.Alt && ev.Button == tea.MouseButtonLeft && m.foldAt(ev.X, ev.Y) == nil {
		// Option + click on a row is Option + click on its card: it toggles that window in
		// the selection set and selects, Fills and enters nothing (set.go).
		if r := m.rowAt(ev.X, ev.Y); r != nil {
			m.toggleSet(r.tile)
			return nil
		}
	}
	if ev.Button == tea.MouseButtonLeft && m.onDivider(ev.X, ev.Y) {
		m.sbResize = sidebarResizing{on: true}
		return nil
	}
	if ev.Button == tea.MouseButtonLeft {
		m.control = m.controlAt(ev.X, ev.Y)
		m.armRowDrag(ev.X, ev.Y)
	}
	return nil
}

// rowClick is a completed click on a row. It selects the window and Fills it; a second
// click on the same row within the double-click gap Focuses it, after tmux's own timer
// has run (enterSoon).
func (m *Model) rowClick(t *Tile) tea.Cmd {
	if c := m.lastClick; c.row && c.tile == t && !c.at.IsZero() && m.now().Sub(c.at) <= doubleClickGap {
		m.lastClick = click{}
		return m.enterSoon(t)
	}
	m.lastClick = click{tile: t, row: true, at: m.now()}
	m.selectAndRaise(t)
	m.fill(t)
	return nil
}

// sidebarWheel scrolls the list a row a notch. It never zooms; a sideways wheel does
// nothing here.
func (m *Model) sidebarWheel(ev tea.MouseEvent) {
	d := 0
	switch ev.Button {
	case tea.MouseButtonWheelUp:
		d = -1
	case tea.MouseButtonWheelDown:
		d = 1
	}
	if d == 0 {
		return
	}
	rows := m.sidebarRows()
	_, visible := m.sidebarShape(len(rows))
	if next := max(0, min(m.sidebar.scroll+d, len(rows)-visible)); next != m.sidebar.scroll {
		m.sidebar.scroll = next
		m.Dirty = true
	}
}

// drawSidebar paints the list down the left of the screen, below the bar.
func (m *Model) drawSidebar(screen *uv.Buffer) {
	sw := m.sidebarWidth()
	if sw == 0 {
		return
	}
	rows := m.sidebarRows()
	lines, visible := m.sidebarShape(len(rows))
	div := uv.Style{Fg: colourOf("240")}
	for y := 1; y < m.Height; y++ {
		for x := 0; x < sw-1; x++ {
			put(screen, x, y, " ", uv.Style{})
		}
		put(screen, sw-1, y, "│", div)
	}
	limit := sw - 1 // the divider's column
	m.drawSidebarFoot(screen, limit)
	if len(rows) == 0 {
		putString(screen, 1, 1, "no windows", uv.Style{Fg: colourOf("245"), Attrs: uv.AttrFaint}, sw-1)
		return
	}
	for i := 0; i < visible && m.sidebar.scroll+i < len(rows); i++ {
		r := rows[m.sidebar.scroll+i]
		y := 1 + i*lines
		m.drawSidebarRow(screen, r, y, lines, limit)
	}
	m.drawDropMark(screen, rows, lines, visible, limit)
}

// drawSidebarRow paints one row from y: the tree rule and fold glyph, the window's name with
// its age and mark, then (with a second line) its headline. The selected row is drawn as a
// card's title bar is, in the state's fill with its dark text (reversed when there is no
// colour), with no marker: the highlight is the selection.
func (m *Model) drawSidebarRow(screen *uv.Buffer, r sidebarRow, y, lines, limit int) {
	t := r.tile
	primary := t == m.selected()
	member := m.inSet(t)
	selected := primary || member // the set's rows take the highlight too (set.go)
	ch := chromeFor(t.Status, selected, false)
	if member {
		// A member's highlight is the primary's in a darker fill, without its bold.
		ch.Fill = darken(ch.Fill, 0.7)
		if light := colourOf("252"); ch.Fill != nil && contrast(ch.Text, ch.Fill) < contrast(light, ch.Fill) {
			ch.Text = light
		}
	}
	ink := ch.Fill
	if ch.Kind == KindNone && !selected {
		ink = colourOf("252") // a plain window's grey would vanish on a dark screen
	}
	head, dimInk := uv.Style{Fg: ink}, uv.Style{Fg: colourOf("245"), Attrs: uv.AttrFaint}
	if selected {
		head = uv.Style{Fg: ch.Text, Bg: ch.Fill, Attrs: uv.AttrBold}
		if member {
			head.Attrs = 0
		}
		dimInk = uv.Style{Fg: ch.Text, Bg: ch.Fill}
		if ch.Fill == nil {
			head.Attrs |= uv.AttrReverse
			dimInk.Attrs |= uv.AttrReverse
		}
		for l := 0; l < lines; l++ {
			for x := 0; x < limit; x++ {
				put(screen, x, y+l, " ", head)
			}
		}
	}
	ruleStyle := func(c ruleCell) uv.Style {
		if selected {
			return head // the highlight runs unbroken across the row
		}
		return uv.Style{Fg: colourOf(lipgloss.Color(c.ink))}
	}
	for _, c := range r.rule {
		putString(screen, c.col, y, c.s, ruleStyle(c), limit)
	}
	if lines > 1 {
		for _, c := range r.trunk {
			putString(screen, c.col, y+1, c.s, ruleStyle(c), limit)
		}
	}
	if r.glyph >= 0 {
		glyph := "▾"
		if r.folded {
			glyph = "▸"
		}
		putString(screen, r.glyph, y, glyph, head, limit)
	}
	x0 := r.name
	name := cleanTitle(t.shownName())
	if name == "" {
		name = t.ID
	}
	more := ""
	if r.folded && lines == 1 {
		more = " +" + strconv.Itoa(len(r.below)) // no second line to say what lies below
	}
	right := ch.ageMark()
	rw := ansi.StringWidth(right)
	nameEnd := limit - 1
	if rw > 0 {
		nameEnd = limit - 1 - rw - 1
	}
	// A name too long for its row keeps its start and its end (midCut), and the count of
	// the windows folded below stays whole after it.
	name = midCut(name, max(0, nameEnd-x0-len(more))) + more
	putString(screen, x0, y, ansi.Truncate(name, max(0, nameEnd-x0), "…"), head, nameEnd)
	if rw > 0 {
		putString(screen, limit-1-rw, y, right, head, limit)
	}
	if lines > 1 && r.folded {
		putString(screen, x0, y+1, ansi.Truncate(rolledUp(r.below), max(0, limit-1-x0), "…"), dimInk, limit)
	} else if lines > 1 {
		if h := t.headline(ch); h != "" {
			putString(screen, x0, y+1, ansi.Truncate(h, max(0, limit-1-x0), "…"), dimInk, limit)
		}
	}
}

// rolledUp is what a folded row says of the windows below it: how many, then how many
// are in each state that reads as a word, the most pressing first ("+4 · 2 work · 1
// fail"). Windows in no such state count only in the total.
func rolledUp(below []*Tile) string {
	count := map[string]int{}
	for _, t := range below {
		if w := rollWord(t.Status.Top()); w != "" {
			count[w]++
		}
	}
	parts := []string{"+" + strconv.Itoa(len(below))}
	for _, w := range rollWords {
		if n := count[w]; n > 0 {
			parts = append(parts, strconv.Itoa(n)+" "+w)
		}
	}
	return strings.Join(parts, " · ")
}

// rollWords are the words a rolled-up count uses, most pressing first, the order of
// Priority.
var rollWords = []string{"died", "wait", "fail", "work", "overdue", "asleep", "watching", "done"}

// rollWord is the word for a state in a rolled-up count, or "" for one that has none
// (bell, quiet, active, idle and the rest stay in the total).
func rollWord(k Kind) string {
	switch k {
	case KindDead:
		return "died"
	case KindWait, KindAgentWait:
		return "wait"
	case KindFail:
		return "fail"
	case KindWork, KindAgentWork, KindStaleWork:
		return "work"
	case KindOverdue:
		return "overdue"
	case KindSleep:
		return "asleep"
	case KindWatching:
		return "watching"
	case KindDone, KindAgentDone:
		return "done"
	}
	return ""
}

// --- the foot ------------------------------------------------------------------------

// The foot sits under the list (palette-replaces-menu, design 2.6): the ≡ menu's "Off the
// map" section, folded to one line until it is clicked, and the layout's warning, which the
// menu used to carry. Clicking an off-map name brings that window back onto the map.
//
//	▸ Off the map (2)         folded; click to unfold
//	▾ Off the map (2)         unfolded: a line a name, click one to bring it back
//	  scratch
//	  build
//	Layout not saved: …       the layout notice, wrapped to three lines at most

// footNoticeLines is the most lines the layout notice takes.
const footNoticeLines = 3

type sidebarFootShape struct {
	h       int      // lines the foot takes; 0 when there is nothing to show
	y       int      // the screen row of its first line
	count   int      // windows off the map
	names   []*Tile  // the off-map windows shown (unfolded), in window-index order
	more    int      // off-map windows the unfolded list leaves out; the palette reaches them
	notice  []string // the layout notice, wrapped
	heading bool     // the "Off the map" line shows
}

// sidebarFoot works out the foot from the windows and the height, so the list, the drawing
// and a click all read one answer.
func (m *Model) sidebarFoot() sidebarFootShape {
	var f sidebarFootShape
	sw := m.sidebarWidth()
	if sw == 0 {
		return f
	}
	var off []*Tile
	for _, t := range m.Tiles {
		if t.Layout.OffMap {
			off = append(off, t)
		}
	}
	sort.SliceStable(off, func(i, j int) bool { return off[i].WindowIndex < off[j].WindowIndex })
	f.count = len(off)
	if n := m.layoutNotice(); n != "" {
		lines := strings.Split(ansi.Wordwrap(n, sw-3, ""), "\n")
		if len(lines) > footNoticeLines {
			lines = lines[:footNoticeLines]
			lines[footNoticeLines-1] = ansi.Truncate(lines[footNoticeLines-1]+"…", sw-3, "…")
		}
		f.notice = lines
	}
	// The list keeps at least two lines; what the foot may take is the rest.
	room := max(0, m.Height-1-2)
	h := len(f.notice)
	if h > room {
		f.notice, h = f.notice[:room], room
	}
	if f.count > 0 && h < room {
		f.heading = true
		h++
		if m.sidebar.offOpen {
			shown := min(f.count, room-h)
			f.names = off[:shown]
			h += shown
			if f.more = f.count - shown; f.more > 0 && h < room {
				h++
			} else if f.more > 0 {
				// No line for the "more": the last name makes way for it.
				f.names = f.names[:max(0, len(f.names)-1)]
				f.more++
			}
		}
	}
	f.h = h
	f.y = m.Height - h
	return f
}

// footTarget is what a terminal cell on the foot would do: "fold" for the heading, "add:"
// and a window ID for an off-map name, or "" for anything else.
func (m *Model) footTarget(x, y int) string {
	f := m.sidebarFoot()
	if f.h == 0 || x < 0 || x >= m.sidebarWidth()-1 || y < f.y {
		return ""
	}
	line := y - f.y
	if !f.heading {
		return ""
	}
	if line == 0 {
		return "fold"
	}
	if line-1 < len(f.names) {
		return "add:" + f.names[line-1].ID
	}
	return ""
}

// activateFoot runs a click on the foot.
func (m *Model) activateFoot(target string) tea.Cmd {
	switch {
	case target == "fold":
		m.sidebar.offOpen = !m.sidebar.offOpen
		m.markAll()
	case strings.HasPrefix(target, "add:"):
		m.bringBack(strings.TrimPrefix(target, "add:"))
	}
	return nil
}

// drawSidebarFoot paints the foot from its first row.
func (m *Model) drawSidebarFoot(screen *uv.Buffer, limit int) {
	f := m.sidebarFoot()
	if f.h == 0 {
		return
	}
	y := f.y
	dim := uv.Style{Fg: colourOf("245")}
	if f.heading {
		mark := "▸"
		if m.sidebar.offOpen {
			mark = "▾"
		}
		putString(screen, 1, y, ansi.Truncate(fmt.Sprintf("%s Off the map (%d)", mark, f.count), limit-1, "…"), uv.Style{Fg: colourOf("252")}, limit)
		y++
		for _, t := range f.names {
			putString(screen, 3, y, midCut(tileName(t), max(1, limit-4)), dim, limit)
			y++
		}
		if f.more > 0 {
			putString(screen, 3, y, ansi.Truncate(fmt.Sprintf("+%d more: palette", f.more), max(1, limit-4), "…"), uv.Style{Fg: colourOf("245"), Attrs: uv.AttrFaint}, limit)
			y++
		}
	}
	for _, line := range f.notice {
		putString(screen, 1, y, line, uv.Style{Fg: colourOf("215")}, limit)
		y++
	}
}
