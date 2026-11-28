package canvas

import (
	"sort"
	"strconv"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// Keys on the map (map-keyboard-nav, approved by Bob on 2026-11-22: "Add hjkl and
// then keys approved").
//
// While the map is on screen no key reaches any window, so the map owns the
// keyboard. Every key here does what a mouse gesture or a bar button already does;
// the table is small on purpose ("mouse-first, minimal"). The keys are rows of the
// action table (actions.go), which this list restates; the palette has its own keys
// while it is open (paletteKey), and `>` opens it.
//
//	← ↓ ↑ → or h j k l   select the nearest card in that direction, by card centres
//	Enter                enter the selected card, as a double-click does, at once
//	Tab, Shift+Tab, n, p select the next or previous window in the sidebar's order
//	1–9                  select the card whose tmux window index it is (Enter enters)
//	/                    filter: type to dim the cards that do not match; Enter
//	                     enters the first match, Esc clears (filterKey)
//	+  -  0  f           zoom in, zoom out, 100%, Fit (as on the bar)
//	                     (the wheel climbs the same steps; Shift + scroll zooms
//	                     finely between them: wheelNav, zoom.go)
//	Shift+← ↓ ↑ → (or H J K L)   pan the view
//	s                    open or close the sidebar (sidebar.go)
//	c                    new window (beside the selected card; newwindow.go)
//	>                    the command palette (cmdpalette.go)
//	Space                frame the selected card: centre it and zoom to fit it
//	Esc                  clear the filter, else the set, else the selection; never quits
//
// A selection made by key behaves as a click does: the card rises and Bob's session
// follows (the queued select-window). It differs in how the view follows, zoom always
// unchanged. Tab, Shift+Tab, n, p and 1–9 pan so the card sits at the centre of the
// canvas (pick). The arrows and hjkl pan only by the least that shows the card whole
// (step), so a walk across neighbours keeps the view still while they are on screen:
// Bob centred them on 2026-11-23, then the same day asked for "their previous behaviour
// where they didn't centre the selected window", with Space to centre and fit.

// mapKey runs one key press while the map is on screen and no menu or help is open: the
// action table's row for the key (actions.go), and nothing for a key it does not name.
func (m *Model) mapKey(k tea.KeyMsg) tea.Cmd {
	if m.filter.open {
		return m.filterKey(k)
	}
	s := k.String()
	a := actionForKey(s)
	if a == nil || (a.needs == needsWindow && m.selected() == nil) {
		return nil
	}
	return a.run(m, s)
}

// pick selects t as a click would, then pans the view to centre it.
func (m *Model) pick(t *Tile) {
	before := m.Viewport
	m.selectAndRaise(t)
	m.centre(t)
	m.followFill(t)
	m.fitUnlessStill(before)
}

// step selects t as a click would, then pans just enough to show it (the arrows).
func (m *Model) step(t *Tile) {
	before := m.Viewport
	m.selectAndRaise(t)
	m.reveal(t)
	m.followFill(t)
	m.fitUnlessStill(before)
}

// --- spatial selection ---------------------------------------------------------

// cardCentre is the middle of a card in the world, with rows doubled: a terminal
// cell is about twice as tall as it is wide, so equal numbers then mean equal
// distances on screen.
func cardCentre(t *Tile) (x, y float64) {
	g := t.Layout.Geometry
	return float64(g.Position.X) + float64(g.Reference.Width)/2, 2 * (float64(g.Position.Y) + float64(g.Reference.Height)/2)
}

// neighbour is the card to move to from `from` in direction (dx, dy): of the cards
// whose centres lie ahead, the one with the smallest distance ahead plus twice its
// offset to the side, so a card straight ahead beats a nearer one well off the axis,
// and a near neighbour that overlaps a little still beats a far one. Nil if no
// centre lies ahead. Ties keep the earlier card, so the same keys always make the
// same moves.
func (m *Model) neighbour(from *Tile, dx, dy int) *Tile {
	fx, fy := cardCentre(from)
	var best *Tile
	bestScore := 0.0
	for _, o := range m.mappedTiles() {
		if o == from {
			continue
		}
		ox, oy := cardCentre(o)
		vx, vy := ox-fx, oy-fy
		ahead := vx*float64(dx) + vy*float64(dy)
		if ahead <= 0 {
			continue
		}
		side := vy
		if dy != 0 {
			side = vx
		}
		if score := ahead + 2*absf(side); best == nil || score < bestScore {
			best, bestScore = o, score
		}
	}
	return best
}

func absf(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

// moveSelection selects the neighbour in a direction. With nothing selected it
// selects the card nearest the middle of the view (of those on screen, if any), so
// the first press lands where Bob is looking. At the edge of the map it stays put.
func (m *Model) moveSelection(dx, dy int) {
	cur := m.selected()
	if cur == nil {
		if t := m.nearestView(); t != nil {
			m.step(t)
		}
		return
	}
	if n := m.neighbour(cur, dx, dy); n != nil {
		m.step(n)
	}
}

// nearestView is the card whose centre lies nearest the middle of the view.
func (m *Model) nearestView() *Tile {
	m.relayout()
	cw, ch := m.canvasSize()
	z, v := m.zoom(), m.Viewport.Position
	mx, my := v.X+float64(cw)/2/z, 2*(v.Y+float64(ch)/2/z)
	pickFrom := func(onlyVisible bool) (best *Tile) {
		bd := 0.0
		for _, t := range m.mappedTiles() {
			if onlyVisible && !m.visible(t) {
				continue
			}
			x, y := cardCentre(t)
			if d := (x-mx)*(x-mx) + (y-my)*(y-my); best == nil || d < bd {
				best, bd = t, d
			}
		}
		return best
	}
	if t := pickFrom(true); t != nil {
		return t
	}
	return pickFrom(false)
}

// readingOrder lists the mapped cards as a page reads: in rows from the top, each
// row left to right. A card joins the row of the first card above it unless it
// starts more than half that card's height lower, so a card nudged a few cells
// off its row stays in it.
func (m *Model) readingOrder() []*Tile {
	order := m.mappedTiles()
	sort.SliceStable(order, func(i, j int) bool {
		return order[i].Layout.Geometry.Position.Y < order[j].Layout.Geometry.Position.Y
	})
	var out []*Tile
	for i := 0; i < len(order); {
		top := order[i].Layout.Geometry
		j := i + 1
		for j < len(order) && order[j].Layout.Geometry.Position.Y-top.Position.Y <= top.Reference.Height/2 {
			j++
		}
		row := order[i:j]
		sort.SliceStable(row, func(a, b int) bool {
			return row[a].Layout.Geometry.Position.X < row[b].Layout.Geometry.Position.X
		})
		out = append(out, row...)
		i = j
	}
	return out
}

// steppingOrder is the windows n, p, Tab and Shift+Tab step through: the sidebar's order,
// the window tree depth first with siblings by window index (step-in-sidebar-order, Bob,
// 2026-11-27: "n and p short step through windows in the order they are in the side bar"),
// whether the sidebar shows or not. While it shows, a window in a family folded away has
// no row and is stepped over; the folded parent's own row is a stop. Closed, the folds are
// out of sight, so every mapped window is a stop.
func (m *Model) steppingOrder() []*Tile { return m.treeOrder(m.sidebarWidth() > 0) }

// cycleSelection moves along the stepping order, wrapping at either end. With nothing
// selected, forward starts at the first window and back at the last. A selected window
// the order leaves out (it sits in a family folded away) steps from where it would stand
// in the whole tree.
func (m *Model) cycleSelection(dir int) {
	order := m.steppingOrder()
	if len(order) == 0 {
		return
	}
	at := -1
	for i, t := range order {
		if t == m.selected() {
			at = i
		}
	}
	if at < 0 && m.selected() != nil {
		if next := m.hiddenStep(order, dir); next != nil {
			m.pick(next)
			return
		}
	}
	switch {
	case at < 0 && dir > 0:
		at = 0
	case at < 0:
		at = len(order) - 1
	default:
		at = (at + dir + len(order)) % len(order)
	}
	m.pick(order[at])
}

// hiddenStep is the stop after (or before) the selected window when it sits inside a
// folded family: the first stop that follows its place in the whole tree.
func (m *Model) hiddenStep(order []*Tile, dir int) *Tile {
	all := m.treeOrder(false)
	stop := map[*Tile]bool{}
	for _, t := range order {
		stop[t] = true
	}
	at := -1
	for i, t := range all {
		if t == m.selected() {
			at = i
		}
	}
	if at < 0 {
		return nil
	}
	for k := 1; k <= len(all); k++ {
		if t := all[((at+dir*k)%len(all)+len(all))%len(all)]; stop[t] {
			return t
		}
	}
	return nil
}

// selectWindowIndex selects the card whose window has tmux index n, as prefix 1–9
// picks a window in tmux. Selecting is all it does; Enter enters.
func (m *Model) selectWindowIndex(n int) {
	for _, t := range m.mappedTiles() {
		if t.WindowIndex == n {
			m.pick(t)
			return
		}
	}
}

// --- view ------------------------------------------------------------------------

// panKey pans the view in a direction (-1 or 1 on each axis) and means what a drag in
// the opposite direction means. A fine step (Shift+arrows, held for key repeat) moves a
// twelfth of the canvas height, and twice as many columns, since a cell is about twice
// as tall as it is wide; a coarse step (Ctrl+Shift+arrows) moves a quarter of the canvas.
func (m *Model) panKey(dx, dy int, coarse bool) {
	cw, ch := m.canvasSize()
	sx, sy := max(2, 2*max(1, ch/12)), max(1, ch/12)
	if coarse {
		sx, sy = max(1, cw/4), max(1, ch/4)
	}
	m.panBy(float64(-dx*sx), float64(-dy*sy))
}

// centre pans the view so the middle of the card's frame lies at the middle of the
// canvas (the area below the bar). Zoom never changes, and a card that already sits
// there does not move the view.
func (m *Model) centre(t *Tile) {
	m.relayout()
	cw, ch := m.canvasSize()
	f := t.frameSize()
	x, y := (cw-f.Width)/2, (ch-f.Height)/2
	if x == t.at.X && y == t.at.Y {
		return
	}
	z, p := m.zoom(), t.Layout.Geometry.Position
	m.Viewport.Position = FPoint{float64(p.X) - float64(x)/z, float64(p.Y) - float64(y)/z}
	m.navigated()
	m.relayout()
}

// reveal pans the view, by the least that does it, until the whole card shows. A
// card larger than the canvas shows its top-left corner. Zoom never changes.
func (m *Model) reveal(t *Tile) {
	m.relayout()
	cw, ch := m.canvasSize()
	f := t.frameSize()
	x, y := revealAxis(t.at.X, f.Width, cw), revealAxis(t.at.Y, f.Height, ch)
	if x == t.at.X && y == t.at.Y {
		return
	}
	// Place the card at exactly (x, y): the world point under the canvas corner
	// is its own position less the screen offset, unzoomed.
	z, p := m.zoom(), t.Layout.Geometry.Position
	m.Viewport.Position = FPoint{float64(p.X) - float64(x)/z, float64(p.Y) - float64(y)/z}
	m.navigated()
	m.relayout()
}

// revealAxis is where a stretch of `size` cells now starting at `at` should start so
// it lies within `room` cells: where it is if it already does, else the nearest
// place that does.
func revealAxis(at, size, room int) int {
	switch {
	case size > room:
		if at <= 0 && at+size >= room {
			return at // it already fills the view
		}
		return 0
	case at < 0:
		return 0
	case at+size > room:
		return room - size
	}
	return at
}

// --- filter ----------------------------------------------------------------------

// filterState is the `/` input. While open it has the keys; cards that do not match
// its text are dimmed. Closing it (Esc, or Enter on a match) leaves no filter behind.
type filterState struct {
	open bool
	text string
}

const maxFilterRunes = 40

// matches says whether a card answers the filter: every word of the text appears,
// in any case, in the window's name or index or in a pane's command, title,
// repository or branch (what the card shows, nothing hidden).
func (m *Model) matches(t *Tile) bool {
	words := strings.Fields(strings.ToLower(m.filter.text))
	if len(words) == 0 {
		return true
	}
	var b strings.Builder
	b.WriteString(strings.ToLower(t.Name))
	b.WriteString("\n" + strconv.Itoa(t.WindowIndex))
	for _, p := range t.Panes {
		b.WriteString("\n" + strings.ToLower(p.Command+"\n"+p.Title+"\n"+p.Repo+"\n"+p.Branch))
	}
	hay := b.String()
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// filtering is true while typed text is dimming cards.
func (m *Model) filtering() bool { return m.filter.open && strings.TrimSpace(m.filter.text) != "" }

// firstMatch is the card Enter would enter: the first match in reading order. Nil
// with no text, or when nothing matches.
func (m *Model) firstMatch() *Tile {
	if !m.filtering() {
		return nil
	}
	for _, t := range m.readingOrder() {
		if m.matches(t) {
			return t
		}
	}
	return nil
}

// matchCount counts the mapped cards that match, and all mapped cards.
func (m *Model) matchCount() (n, of int) {
	for _, t := range m.mappedTiles() {
		of++
		if m.matches(t) {
			n++
		}
	}
	return
}

// applyFilter redraws what the text changed and pans to show the first match.
func (m *Model) applyFilter() {
	m.markFirst()
	m.markAll()
	if first := m.firstMatch(); first != nil {
		m.reveal(first)
	}
}

// markFirst puts the ↵ mark on the first match and takes it off any other card,
// redrawing only the cards that changed. A reconcile calls it too, since a rename
// or a new window can change the answer.
func (m *Model) markFirst() {
	first := m.firstMatch()
	for _, t := range m.Tiles {
		if now := t == first; t.first != now {
			t.first, t.Dirty, m.Dirty = now, true, true
		}
	}
}

// closeFilter ends the input and every effect of it.
func (m *Model) closeFilter() {
	m.filter = filterState{}
	m.applyFilter()
}

// filterKey handles a key while the `/` input is open.
func (m *Model) filterKey(k tea.KeyMsg) tea.Cmd {
	switch k.Type {
	case tea.KeyEsc:
		m.closeFilter()
	case tea.KeyEnter:
		first := m.firstMatch()
		m.closeFilter()
		return m.enterWindow(first) // with no match, this only closes the input
	case tea.KeyBackspace:
		if r := []rune(m.filter.text); len(r) > 0 {
			m.filter.text = string(r[:len(r)-1])
			m.applyFilter()
		}
	case tea.KeySpace, tea.KeyRunes: // a space key carries its own rune
		if k.Alt {
			return nil
		}
		text := m.filter.text
		for _, r := range k.Runes {
			if unicode.IsPrint(r) && len([]rune(text)) < maxFilterRunes {
				text += string(r)
			}
		}
		if text != m.filter.text {
			m.filter.text = text
			m.applyFilter()
		}
	}
	return nil
}
