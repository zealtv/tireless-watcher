package canvas

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// The command palette (palette-replaces-menu, 2026-11-26; design note 2.6): `>` opens it,
// in place of the ≡ menu. The key was `:`, the convention of the easy apps (easyloom's, read
// 2026-11-26), until Bob chose the ❯ button on 2026-11-27: "> is good - but means we should
// change the palette shortcut to match" (he will bring the easy apps in line later). Type to
// filter, arrows to choose, Enter to run, Esc to close; the box's prompt is the button's ❯.
//
//	┌ ❯ re▏ ───────────────────────────────────── 3/12 ┐
//	│ ▸ Rename window                      ◆ tw workers  │
//	│   Remove from map                    ◆ tw workers  │
//	│   Live near view                     on            │
//	└ ↑↓ choose · Enter run · Esc close ─────────────────┘
//
// It lists what the ≡ menu's actions were, and no more ("not something that lists all of
// the available controls": navigation, zoom and entering stay on keys and the pointer).
// The rows come from the action table (actions.go), those marked `listed`, and three
// kinds the table cannot hold, which depend on what tmux has now: "Add to map: …" for each
// window off the map, "Switch to session …" for each other session. Each row says what it
// acts on: a window row, the selected window by name; a toggle, its state.
//
// Typed words each have to begin a word of a row's label or of its other words, in any
// case (not match inside one: "it" does not find "title"); a label's word outranks one of
// the other words. Like easyloom's, it selects nothing until Bob types or moves, so `>`
// then Enter does nothing at all.
//
// The palette has the keyboard while open (paletteKey): Esc closes it. (Ctrl+] opened and
// closed it until Bob dropped it, 2026-11-27: "Remove everywhere".) The mouse works: click
// a row, or anywhere outside to close; the wheel moves the choice.

const (
	// paletteRows is how many rows show at once; the box does not shrink as the list
	// filters, so it stays still under the typing.
	paletteRows = 10
	// maxQueryRunes bounds what is typed after the `>`.
	maxQueryRunes = 60
	// paletteNeedsWindow is a window row's reason when nothing is selected.
	paletteNeedsWindow = "select a window first"
)

type cmdPalette struct {
	open   bool
	edit   lineEdit
	cursor int // the chosen row among the matches, or -1 before Bob types or moves
	// chosen is the id of the chosen row. The cursor is found from it again at every key and
	// frame (paletteSync), because the list changes underneath: a session ends, a window goes
	// off the map. An index would then point at the row's neighbour, and Enter run that.
	chosen string
	scroll int  // the first match shown
	rect   rect // where it was last drawn, in terminal cells, for clicks
}

// paletteRow is one choice: an action-table row, or one of the dynamic kinds.
type paletteRow struct {
	id       string // "kill", "add:@3", "session:$2": what a click is armed on
	label    string
	words    string // other words it is found by
	right    string // what it acts on, or a toggle's state
	key      string // the bare key that also does it, if any
	disabled string // why it cannot run now, or ""
	run      func(m *Model) tea.Cmd
}

// paletteAll is every row, in the order the empty query shows them: the rows that act on the
// selected window first, then the other `listed` rows of the action table in the table's
// order, with the rows that depend on what tmux has now (windows off the map, other
// sessions) just above New session. A row is in the palette because the table marks it
// `listed`, and for no other reason.
func (m *Model) paletteAll() []paletteRow {
	sel := m.selected()
	target := ""
	if sel != nil {
		target = "◆ " + tileName(sel)
	}
	fromAction := func(a action) paletteRow {
		r := paletteRow{id: a.id, label: a.label, words: a.words, run: func(m *Model) tea.Cmd { return a.run(m, "") }}
		if len(a.keys) == 1 {
			r.key = a.keys[0]
		}
		switch {
		case a.needs == needsWindow && sel == nil:
			r.disabled = paletteNeedsWindow
		case a.needs == needsWindow:
			r.right = target
		case a.state != nil:
			r.right = a.state(m)
		}
		return r
	}
	dynamic := func() (rows []paletteRow) {
		for _, t := range m.Tiles {
			if t.Layout.OffMap {
				id := t.ID
				rows = append(rows, paletteRow{id: "add:" + id, label: addToMap + tileName(t), words: "off hidden show bring back restore",
					run: func(m *Model) tea.Cmd { m.bringBack(id); return nil }})
			}
		}
		for _, s := range m.Sessions {
			if s.ID == m.Context.Session {
				continue
			}
			s := s
			rows = append(rows, paletteRow{id: "session:" + s.ID, label: "Switch to session " + s.Name, words: "go open change",
				run: func(m *Model) tea.Cmd { m.NextSession = s.ID; return tea.Quit }})
		}
		return rows
	}
	var rows []paletteRow
	for _, onWindow := range []bool{true, false} {
		for _, a := range actions() {
			if !a.listed || (a.needs == needsWindow) != onWindow {
				continue
			}
			if a.id == "session-new" {
				rows = append(rows, dynamic()...)
			}
			rows = append(rows, fromAction(a))
		}
	}
	return rows
}

// smallTerminalRows are the only rows Enter runs while the terminal is under the minimum and
// only the "Terminal too small" notice draws: the palette is unseen then, and what Bob cannot
// see he must not change. The same ways out master's menu let through (q, b, d).
var smallTerminalRows = map[string]bool{"back": true, "quit": true, "quit-detach": true}

// tileName is the window's name as the map writes it, or its ID when it has none.
func tileName(t *Tile) string {
	if name := cleanTitle(t.shownName()); name != "" {
		return name
	}
	return t.ID
}

// bringBack puts a window that was off the map back on it and selects it, showing it by
// the least pan (the sidebar's foot and the palette both do this).
func (m *Model) bringBack(id string) {
	t := m.tileByID(id)
	if t == nil {
		return
	}
	m.setMapped(id, true)
	m.step(t)
}

// paletteMatches is the rows the typed words leave, best first; with no words, all of them
// in their own order.
func (m *Model) paletteMatches() []paletteRow {
	all := m.paletteAll()
	words := strings.Fields(strings.ToLower(m.pal.edit.String()))
	if len(words) == 0 {
		return all
	}
	type scored struct {
		row   paletteRow
		score int
	}
	var kept []scored
	for _, r := range all {
		if s, ok := paletteScore(r, words); ok {
			kept = append(kept, scored{r, s})
		}
	}
	// Stable insertion by score, so equal scores keep the table's order.
	for i := 1; i < len(kept); i++ {
		for j := i; j > 0 && kept[j].score > kept[j-1].score; j-- {
			kept[j], kept[j-1] = kept[j-1], kept[j]
		}
	}
	out := make([]paletteRow, len(kept))
	for i, k := range kept {
		out[i] = k.row
	}
	return out
}

// paletteScore says whether every word is found in the row, and how well.
func paletteScore(r paletteRow, words []string) (int, bool) {
	label, extra := strings.ToLower(r.label), strings.ToLower(r.words)
	total := 0
	for _, w := range words {
		s := max(wordScore(label, w, 100), wordScore(extra, w, 50))
		if s == 0 {
			return 0, false
		}
		total += s
	}
	return total, true
}

// wordScore is 0 when no word of hay starts with w; else base less how far in the match
// starts. A hit inside a word does not count (review L3: "it" found "title"), so dictated
// prose after a colon matches no more than the words it begins.
func wordScore(hay, w string, base int) int {
	best := 0
	for from := 0; from < len(hay); {
		i := strings.Index(hay[from:], w)
		if i < 0 {
			break
		}
		at := from + i
		if at == 0 || !isWordRune(rune(hay[at-1])) {
			best = max(best, base-min(at, base-10))
		}
		from = at + 1
	}
	return best
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// paletteVisible is how many rows the box shows: the table's ten, or what the terminal
// has room for under the bar, with the border above and below.
func (m *Model) paletteVisible() int {
	return max(1, min(paletteRows, m.Height-4))
}

func (m *Model) openPalette() {
	m.endDrag()
	if m.HostSession != "" {
		// Refresh at open rather than adding work to every canvas reconcile.
		if available, err := sessions(m.Context.Server); err == nil {
			m.Sessions = available
		}
	}
	m.pal = cmdPalette{open: true, cursor: -1}
	m.pal.edit.limit = maxQueryRunes
	m.Dirty = true
}

func (m *Model) closePalette() {
	m.pal = cmdPalette{}
	m.control = controlTarget{}
	m.Dirty = true
}

// paletteSync finds the chosen row again in rows (the matches now) and puts the cursor on
// it; if it has gone, nothing is chosen.
func (m *Model) paletteSync(rows []paletteRow) {
	if m.pal.chosen != "" {
		for i, r := range rows {
			if r.id == m.pal.chosen {
				m.pal.cursor = i
				return
			}
		}
	}
	m.pal.chosen, m.pal.cursor = "", -1
}

// paletteChoose chooses row i of rows, or nothing when i is out of range.
func (m *Model) paletteChoose(rows []paletteRow, i int) {
	if i < 0 || i >= len(rows) {
		m.pal.chosen, m.pal.cursor = "", -1
		return
	}
	m.pal.chosen, m.pal.cursor = rows[i].id, i
}

// paletteMove steps the choice, wrapping at the ends. The first move from nothing chosen
// lands on the first row, whichever way it went.
func (m *Model) paletteMove(d int) {
	rows := m.paletteMatches()
	m.paletteSync(rows)
	switch {
	case len(rows) == 0:
		m.paletteChoose(rows, -1)
	case m.pal.cursor < 0:
		m.paletteChoose(rows, 0)
	default:
		m.paletteChoose(rows, (m.pal.cursor+d+len(rows))%len(rows))
	}
}

// paletteRun runs the chosen row and closes the palette first, so a row that opens a
// popup (rename, kill) leaves the screen to it. A disabled row, or no choice, does nothing.
func (m *Model) paletteRun() tea.Cmd {
	rows := m.paletteMatches()
	m.paletteSync(rows)
	i := m.pal.cursor
	if i < 0 || i >= len(rows) || rows[i].disabled != "" {
		return nil
	}
	if m.small && !smallTerminalRows[rows[i].id] {
		return nil // nothing is drawn: only the ways out run unseen (review L1)
	}
	m.closePalette()
	return rows[i].run(m)
}

// paletteKey takes every key while the palette is open: the keys that are commands on the
// map are text here.
func (m *Model) paletteKey(k tea.KeyMsg) tea.Cmd {
	m.Dirty = true
	switch k.String() {
	case "esc":
		m.closePalette()
	case "enter":
		return m.paletteRun()
	case "up", "ctrl+p", "shift+tab":
		m.paletteMove(-1)
	case "down", "ctrl+n", "tab":
		m.paletteMove(1)
	case "pgup":
		rows := m.paletteMatches()
		m.paletteSync(rows)
		m.paletteChoose(rows, max(0, m.pal.cursor-m.paletteVisible()))
	case "pgdown":
		rows := m.paletteMatches()
		m.paletteSync(rows)
		m.paletteChoose(rows, min(len(rows)-1, max(0, m.pal.cursor)+m.paletteVisible()))
	default:
		before := m.pal.edit.String()
		m.pal.edit.key(k)
		if m.pal.edit.String() != before {
			// Typing chooses the best match; an empty line chooses nothing again.
			m.pal.scroll = 0
			rows := m.paletteMatches()
			if strings.TrimSpace(m.pal.edit.String()) != "" {
				m.paletteChoose(rows, 0)
			} else {
				m.paletteChoose(rows, -1)
			}
		}
	}
	return nil
}

// --- the mouse -----------------------------------------------------------------------

// paletteTarget says which control lies under a cell: a row, or (outside the box) the
// click that closes it.
func (m *Model) paletteTarget(x, y int) controlTarget {
	r := m.pal.rect
	if !r.contains(x, y) {
		return controlTarget{key: "pal-close"}
	}
	row := y - r.y - 1
	rows := m.paletteMatches()
	i := m.pal.scroll + row
	if x > r.x && x < r.x+r.w-1 && row >= 0 && row < m.paletteVisible() && i < len(rows) && rows[i].disabled == "" {
		return controlTarget{key: "pal:" + rows[i].id}
	}
	return controlTarget{}
}

// activatePalette runs the row a click was armed on. A row that moves Bob's client (back, the
// exits, a session, a new session) waits out tmux's double-click timer when the click came
// close after another press: tmux would otherwise run its DoubleClick1Pane binding in the
// window the client lands in (glean:wait-out-tmux-double-click-before-switching; review L6).
func (m *Model) activatePalette(id string) tea.Cmd {
	for _, r := range m.paletteMatches() {
		if r.id == id && r.disabled == "" {
			m.closePalette()
			if movesClient(r.id) && m.tmuxMayReadDoubleClick() {
				delay := m.entryDelay
				if delay == 0 {
					delay = defaultEntryDelay
				}
				if wait := delay - m.now().Sub(m.pressAt); delay > 0 && wait > 0 {
					run := r.run
					return tea.Tick(wait, func(time.Time) tea.Msg { return waitedRun{run} })
				}
			}
			return r.run(m)
		}
	}
	return nil
}

// waitedRun is a palette row that waited for tmux's double-click timer; the map runs it now.
type waitedRun struct{ run func(m *Model) tea.Cmd }

// movesClient says a palette row switches or detaches Bob's client.
func movesClient(id string) bool {
	switch id {
	case "back", "quit", "quit-detach", "session-new":
		return true
	}
	return strings.HasPrefix(id, "session:")
}

// paletteMouse handles the mouse while the palette is open. Only a left press arms a
// control (it runs on the matching release, as every other control does); the wheel moves
// the choice, without wrapping.
func (m *Model) paletteMouse(ev tea.MouseEvent) tea.Cmd {
	if ev.IsWheel() {
		rows := m.paletteMatches()
		m.paletteSync(rows)
		switch ev.Button {
		case tea.MouseButtonWheelUp:
			m.paletteChoose(rows, max(0, m.pal.cursor-1))
		case tea.MouseButtonWheelDown:
			m.paletteChoose(rows, min(len(rows)-1, m.pal.cursor+1))
		}
		m.Dirty = true
	} else if ev.Action == tea.MouseActionPress && ev.Button == tea.MouseButtonLeft {
		m.endDrag()
		m.control = m.controlAt(ev.X, ev.Y)
	}
	return nil
}

// --- drawing -------------------------------------------------------------------------

// drawPalette paints the box over the screen, under the bar and centred, and records where,
// for clicks.
func (m *Model) drawPalette(screen *uv.Buffer) {
	rows := m.paletteMatches()
	m.paletteSync(rows)
	vis := m.paletteVisible()
	w := min(70, m.Width-4)
	notice := m.layoutNotice()
	h := vis + 2
	if notice != "" {
		h++
	}
	if w < 30 || h > m.Height-1 {
		m.pal.rect = rect{}
		return
	}
	// Keep the choice in view.
	if m.pal.cursor >= 0 {
		if m.pal.cursor < m.pal.scroll {
			m.pal.scroll = m.pal.cursor
		}
		if m.pal.cursor >= m.pal.scroll+vis {
			m.pal.scroll = m.pal.cursor - vis + 1
		}
	}
	m.pal.scroll = max(0, min(m.pal.scroll, len(rows)-vis))
	x0, y0 := (m.Width-w)/2, 1
	m.pal.rect = rect{x0, y0, w, h}
	edge := uv.Style{Fg: colourOf("252"), Bg: colourOf("235")}
	dim := uv.Style{Fg: colourOf("245"), Bg: colourOf("235")}
	bold := uv.Style{Fg: colourOf("252"), Bg: colourOf("235"), Attrs: uv.AttrBold}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			put(screen, x0+x, y0+y, " ", edge)
		}
	}
	for x := 1; x < w-1; x++ {
		put(screen, x0+x, y0, "─", edge)
		put(screen, x0+x, y0+h-1, "─", edge)
	}
	for y := 1; y < h-1; y++ {
		put(screen, x0, y0+y, "│", edge)
		put(screen, x0+w-1, y0+y, "│", edge)
	}
	put(screen, x0, y0, "┌", edge)
	put(screen, x0+w-1, y0, "┐", edge)
	put(screen, x0, y0+h-1, "└", edge)
	put(screen, x0+w-1, y0+h-1, "┘", edge)
	limit := x0 + w - 2

	// The prompt sits in the top border, with how many rows match at its right end.
	count := fmt.Sprintf(" %d/%d ", len(rows), len(m.paletteAll()))
	putString(screen, x0+2, y0, " ❯", bold, limit)
	drawLine(screen, x0+5, y0, max(4, w-8-ansi.StringWidth(count)), &m.pal.edit, edge, uv.Style{Fg: colourOf("16"), Bg: colourOf("252")})
	putString(screen, limit-ansi.StringWidth(count)+1, y0, count, dim, limit+1)

	for i := 0; i < vis; i++ {
		y := y0 + 1 + i
		at := m.pal.scroll + i
		if at >= len(rows) {
			if i == 0 && len(rows) == 0 {
				putString(screen, x0+4, y, "nothing matches", dim, limit)
			}
			continue
		}
		r := rows[at]
		style := edge
		right := r.right
		if right == "" {
			right = r.key
		}
		if r.disabled != "" {
			style, right = dim, r.disabled
		}
		if at == m.pal.cursor {
			style = uv.Style{Fg: colourOf("16"), Bg: colourOf("252"), Attrs: uv.AttrBold}
			for x := 1; x < w-1; x++ {
				put(screen, x0+x, y, " ", style)
			}
			putString(screen, x0+2, y, "▸", style, limit)
		}
		label, right := paletteCells(r.label, right, w-8)
		putString(screen, x0+4, y, label, style, limit)
		if rw := ansi.StringWidth(right); rw > 0 {
			putString(screen, limit-rw, y, right, style, limit+1)
		}
	}
	if notice != "" {
		warn := uv.Style{Fg: colourOf("215"), Bg: colourOf("235")}
		putString(screen, x0+2, y0+h-2, ansi.Truncate("! "+notice, w-4, "…"), warn, limit)
	}
	putString(screen, x0+2, y0+h-1, " ↑↓ choose · Enter run · Esc close ", dim, limit)
}

// minTargetCells is the least of a row's target (a window's name, a state) kept when the
// row is narrow; the label gives way below it.
const minTargetCells = 8

// paletteCells fits a row's label and its right-hand text in room cells. The label takes
// its whole width first and the target gets what is left (never under minTargetCells while
// it has that much to show), cut with an ellipsis; only when both cannot fit does the label
// give way. A long window name then never pushes "Rename window" off its own row (review M2).
// A window's name keeps its start and its end (midCut), in the target and in the label
// "Add to map: <name>".
func paletteCells(label, right string, room int) (string, string) {
	lw, rw := ansi.StringWidth(label), ansi.StringWidth(right)
	if rw == 0 {
		return cutLabel(label, max(1, room)), ""
	}
	const gap = 2
	keep := min(rw, minTargetCells)
	if lw+gap+keep > room {
		lw = max(1, room-gap-keep)
	}
	if left := room - lw - gap; rw > left {
		right = midCut(right, max(1, left))
	}
	return cutLabel(label, lw), right
}

// addToMap starts the label of a window's row among the windows off the map.
const addToMap = "Add to map: "

// cutLabel fits a row's label in room cells: at its end, except for a window's name after
// "Add to map: ", which keeps its start and its end.
func cutLabel(label string, room int) string {
	if name, ok := strings.CutPrefix(label, addToMap); ok && room > len(addToMap) {
		return addToMap + midCut(name, room-len(addToMap))
	}
	return ansi.Truncate(label, room, "…")
}
