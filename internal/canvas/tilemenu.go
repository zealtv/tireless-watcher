package canvas

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// The card's title-bar menu (tile-title-menu; Bob, 2026-11-22: "i'd like a way to
// rename windows easily. the natural place it feels is a right click in the topbar of
// window. kill the window would be another thing we could put in there.").
//
// A right-click on a card's title bar selects the card and opens a small menu at the
// pointer, drawn like the palette, with two items (their words come from the action
// table, actions.go):
//
//	Rename window   the name becomes an input in the same popup: prefilled, Enter
//	                saves it with rename-window, Esc cancels
//	Kill window     asks first (the window's programs end with it), then runs
//	                kill-window; the card goes as any closed window's does
//
// Esc, or a click outside the popup, closes it. The palette's "Rename window" and "Kill
// window" open the same popup already in the rename input or the confirmation. Neither
// has a key on the map any more (Bob, 2026-11-26, decision 32): inside the popup `r` and `x`
// still choose, since the popup is open by then.
//
// Both commands name Bob's window by its exact ID, qualified by his session, and run
// off the event loop. Whatever they report, the map then reads tmux at once: a window
// that has already gone means "the card goes now", never a failure of the map.

type tmenuMode uint8

const (
	tmChoose  tmenuMode = iota // Rename, Kill window
	tmRename                   // the name, as an input
	tmConfirm                  // Kill window? Kill window / Cancel
)

const maxRenameRunes = 100

type tileMenu struct {
	open   bool
	mode   tmenuMode
	id     string // the window the menu acts on
	x, y   int    // the pointer cell (terminal coordinates) the popup hangs from
	cursor int    // choose: 0 Rename, 1 Kill window; confirm: 0 Kill window, 1 Cancel
	last   bool   // confirm: the window is the last one in Bob's session (see sessionWindows)
	rect   rect   // where it was last drawn, in terminal cells, for clicks
	// lineEdit holds the name being edited (text, pos), by the editor the palette shares.
	lineEdit
}

// titleCell is a cell on the card's title bar, in terminal coordinates: the place
// the popup hangs from when a key (not the pointer) opens it.
func (m *Model) titleCell(t *Tile) (x, y int) {
	if t.asRect() {
		return m.fromCanvas(t.at.X+1, t.at.Y) // a far card's title is its first row
	}
	return m.fromCanvas(t.at.X+2, t.at.Y+1)
}

// openTileMenu opens the popup for t, hanging from the cell (x, y), in the given mode.
func (m *Model) openTileMenu(t *Tile, mode tmenuMode, x, y int) {
	m.endDrag()
	m.control = controlTarget{}
	m.tmenu = tileMenu{open: true, mode: mode, id: t.ID, x: x, y: y}
	switch mode {
	case tmRename:
		m.tmenu.startRename(t)
	case tmConfirm:
		m.askKill()
	}
	m.Dirty = true
}

// startRename fills the input with t's name, ready to edit.
func (tm *tileMenu) startRename(t *Tile) {
	tm.limit = maxRenameRunes
	tm.set(cleanTitle(ansi.Strip(t.Name)))
}

// askKill puts the popup into its confirmation. The cursor starts on Cancel, so a
// stray Enter never kills. If the window is the last in Bob's session, killing it
// ends the session, and with it the map: the question says so (it does not forbid it).
// "Last" is as of the map's latest read of tmux, a second old at most.
func (m *Model) askKill() {
	m.tmenu.mode, m.tmenu.cursor = tmConfirm, 1
	m.tmenu.last = m.sessionWindows == 1
}

// confirmLines is the text between the question's name and its two buttons.
func (tm tileMenu) confirmLines() []string {
	if tm.last {
		return []string{"Last window: ends the session", "and closes the map.", "Its programs end with it."}
	}
	return []string{"Its programs end with it."}
}

func (m *Model) closeTileMenu() {
	m.tmenu = tileMenu{}
	m.control = controlTarget{}
	m.Dirty = true
}

// tmenuTile is the card the open popup acts on, or nil if it has gone.
func (m *Model) tmenuTile() *Tile {
	if !m.tmenu.open {
		return nil
	}
	return m.tileByID(m.tmenu.id)
}

// rightPress handles a right press on the canvas: on a card's title bar it selects
// the card and opens its menu at the pointer. Anywhere else it does nothing, as
// before the menu existed.
func (m *Model) rightPress(ev tea.MouseEvent, h hit) {
	if h.tile == nil || h.region != onTitle {
		return
	}
	m.lastClick = click{}
	m.selectAndRaise(h.tile)
	m.openTileMenu(h.tile, tmChoose, ev.X, ev.Y)
}

// --- keys --------------------------------------------------------------------------

// tmenuKey handles a key while the popup is open. Every key is the popup's: none
// reaches the map's table, and Esc always closes it.
func (m *Model) tmenuKey(k tea.KeyMsg) tea.Cmd {
	t := m.tmenuTile()
	if t == nil {
		m.closeTileMenu()
		return nil
	}
	if k.Type == tea.KeyEsc {
		m.closeTileMenu()
		return nil
	}
	m.Dirty = true
	switch m.tmenu.mode {
	case tmChoose:
		switch k.String() {
		case "up", "k", "shift+tab":
			m.tmenu.cursor = 0
		case "down", "j", "tab":
			m.tmenu.cursor = 1
		case "r":
			return m.tmenuRun("rename")
		case "x":
			return m.tmenuRun("kill")
		case "enter":
			return m.tmenuRun([]string{"rename", "kill"}[m.tmenu.cursor])
		}
	case tmConfirm:
		// No letter confirms or moves the cursor: the map owns the keyboard, so
		// prose meant for an agent pane reaches it one key at a time, and `n`, `x`,
		// `y`, `l` typed in a row once killed a window (review H1, 2026-11-25). Only
		// the arrows move the cursor, only Enter on Kill confirms, and any other key
		// closes the question without acting. Tab is not an arrow: a shell line typed
		// at the map by mistake ends in Tab, Enter as often as in a letter (`npx⇥⏎`
		// killed a window until Bob chose "Arrows only", 2026-11-26).
		switch k.String() {
		case "up", "left", "down", "right":
			m.tmenu.cursor = 1 - m.tmenu.cursor
		case "enter":
			if m.tmenu.cursor == 0 {
				return m.killWindow(t)
			}
			m.closeTileMenu()
		default:
			m.closeTileMenu()
		}
	case tmRename:
		return m.renameKey(t, k)
	}
	return nil
}

// tmenuRun carries out a choice in the popup, by key, Enter or click.
func (m *Model) tmenuRun(what string) tea.Cmd {
	t := m.tmenuTile()
	if t == nil {
		m.closeTileMenu()
		return nil
	}
	switch what {
	case "rename":
		m.tmenu.mode = tmRename
		m.tmenu.startRename(t)
	case "kill":
		m.askKill()
	case "confirm":
		return m.killWindow(t)
	case "cancel":
		m.closeTileMenu()
	}
	m.Dirty = true
	return nil
}

// renameKey edits the name. Enter saves it, unless it is empty (then nothing
// happens: a window needs a name) or unchanged (then the popup just closes).
func (m *Model) renameKey(t *Tile, k tea.KeyMsg) tea.Cmd {
	tm := &m.tmenu
	switch k.Type {
	case tea.KeyEnter:
		name := string(tm.text)
		switch {
		case strings.TrimSpace(name) == "":
			return nil
		case name == cleanTitle(ansi.Strip(t.Name)):
			m.closeTileMenu()
			return nil
		}
		m.closeTileMenu()
		return m.renameWindow(t, name)
	default:
		tm.key(k)
	}
	return nil
}

// --- the commands --------------------------------------------------------------------

// tileOpDone reports a rename or kill the popup started, or the @tw-parent write of a
// sidebar drop (sidebar_drag.go).
type tileOpDone struct{ err error }

// escapeFormat makes a name safe for tmux's rename-window, which expands formats in
// its argument (a name with #{pid} or #(command) would otherwise be evaluated, and
// the shell command run). A # doubles. The exception, which tmux 3.7b makes (probed
// on a private socket, 2026-11-22): a run of # directly before a [ is kept as it
// stands, because #[ opens a style, so that run is sent undoubled.
func escapeFormat(name string) string {
	var b strings.Builder
	rs := []rune(name)
	for i := 0; i < len(rs); {
		if rs[i] != '#' {
			b.WriteRune(rs[i])
			i++
			continue
		}
		j := i
		for j < len(rs) && rs[j] == '#' {
			j++
		}
		n := 2 * (j - i)
		if j < len(rs) && rs[j] == '[' {
			n = j - i
		}
		b.WriteString(strings.Repeat("#", n))
		i = j
	}
	return b.String()
}

// runTmux runs one tmux command on the map's server, by the seam tests may replace.
func (m *Model) runTmux(args ...string) error {
	if m.tmuxRun != nil {
		return m.tmuxRun(args...)
	}
	_, e := m.Context.Server.Run(args...)
	return e
}

// renameWindow renames Bob's window, by exact ID and not by name or position, off
// the event loop.
func (m *Model) renameWindow(t *Tile, name string) tea.Cmd {
	target := m.Context.Session + ":" + t.ID
	args := []string{"rename-window", "-t", target, "--", escapeFormat(name)}
	return func() tea.Msg { return tileOpDone{m.runTmux(args...)} }
}

// killWindow ends Bob's window, by exact ID, once he has confirmed, off the event
// loop. Its programs end with it.
func (m *Model) killWindow(t *Tile) tea.Cmd {
	m.closeTileMenu()
	target := m.Context.Session + ":" + t.ID
	return func() tea.Msg { return tileOpDone{m.runTmux("kill-window", "-t", target)} }
}

// --- the mouse -----------------------------------------------------------------------

// tmenuTarget says which control of the popup lies under a cell. A cell outside it
// is the "click outside" that closes it.
func (m *Model) tmenuTarget(x, y int) controlTarget {
	r := m.tmenu.rect
	if !r.contains(x, y) {
		return controlTarget{key: "tmenu-close"}
	}
	if x <= r.x || x >= r.x+r.w-1 {
		return controlTarget{}
	}
	switch row := y - r.y - 1; m.tmenu.mode {
	case tmChoose:
		switch row {
		case 0:
			return controlTarget{key: "tmenu:rename"}
		case 1:
			return controlTarget{key: "tmenu:kill"}
		}
	case tmConfirm:
		switch row - 2 - len(m.tmenu.confirmLines()) { // after the question, the name and the warning
		case 0:
			return controlTarget{key: "tmenu:confirm"}
		case 1:
			return controlTarget{key: "tmenu:cancel"}
		}
	}
	return controlTarget{}
}

// tmenuMouse handles the mouse while the popup is open. Only a left press arms a
// control (it runs on the matching release, as the palette's do). A right or middle
// press outside the popup closes it, and a right press on a title bar opens that
// card's menu instead. The wheel and motion do nothing.
func (m *Model) tmenuMouse(ev tea.MouseEvent) tea.Cmd {
	if ev.IsWheel() || ev.Action != tea.MouseActionPress {
		return nil
	}
	switch ev.Button {
	case tea.MouseButtonLeft:
		m.endDrag()
		m.control = m.controlAt(ev.X, ev.Y)
	case tea.MouseButtonRight, tea.MouseButtonMiddle:
		if m.tmenu.rect.contains(ev.X, ev.Y) {
			return nil
		}
		m.closeTileMenu()
		if ev.Button == tea.MouseButtonRight {
			return m.press(ev)
		}
	}
	return nil
}

// --- drawing -------------------------------------------------------------------------

type tmenuRow struct {
	text, hint string
	style      uv.Style
	selectable bool
	chosen     bool
}

// drawTileMenu paints the popup over the screen and records where, for clicks.
func (m *Model) drawTileMenu(screen *uv.Buffer) {
	t := m.tmenuTile()
	if t == nil {
		return
	}
	tm := &m.tmenu
	edge := uv.Style{Fg: colourOf("252"), Bg: colourOf("235")}
	dim := uv.Style{Fg: colourOf("245"), Bg: colourOf("235")}
	head := uv.Style{Fg: colourOf("252"), Bg: colourOf("235"), Attrs: uv.AttrBold}
	name := cleanTitle(ansi.Strip(t.Name))
	if name == "" {
		name = t.ID
	}
	var rows []tmenuRow
	w := 24
	switch tm.mode {
	case tmChoose:
		rows = []tmenuRow{
			{text: actionByID("rename").label, style: edge, selectable: true, chosen: tm.cursor == 0},
			{text: actionByID("kill").label, style: edge, selectable: true, chosen: tm.cursor == 1},
		}
	case tmConfirm:
		w = 32
		warn := uv.Style{Fg: colourOf("215"), Bg: colourOf("235"), Attrs: uv.AttrBold}
		rows = []tmenuRow{{text: "Kill window?", style: head}, {text: "“" + name + "”", style: edge}}
		if tm.last {
			w = 34
			rows = append(rows, tmenuRow{text: tm.confirmLines()[0], style: warn}, tmenuRow{text: tm.confirmLines()[1], style: warn}, tmenuRow{text: tm.confirmLines()[2], style: dim})
		} else {
			rows = append(rows, tmenuRow{text: tm.confirmLines()[0], style: dim})
		}
		rows = append(rows,
			tmenuRow{text: "Kill window", style: edge, selectable: true, chosen: tm.cursor == 0},
			tmenuRow{text: "Cancel", hint: "Esc", style: edge, selectable: true, chosen: tm.cursor == 1})
	case tmRename:
		w = min(40, m.Width-2)
		rows = []tmenuRow{{text: "Rename window", style: head}, {}}
	}
	h := len(rows) + 2
	if w > m.Width-1 || h > m.Height-1 {
		tm.rect = rect{}
		return
	}
	// Hang from the pointer: one row below it so the title bar stays in view, or above
	// it if there is no room below; shifted left if it would run off the right edge.
	x0, y0 := tm.x, tm.y+1
	if y0+h > m.Height {
		y0 = max(1, tm.y-h)
	}
	x0 = max(0, min(x0, m.Width-w))
	tm.rect = rect{x0, y0, w, h}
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
	for i, r := range rows {
		y := y0 + 1 + i
		style := r.style
		if r.chosen {
			style = uv.Style{Fg: colourOf("16"), Bg: colourOf("252"), Attrs: uv.AttrBold}
			for x := 1; x < w-1; x++ {
				put(screen, x0+x, y, " ", style)
			}
		}
		text := r.text
		if tm.mode == tmConfirm && i == 1 {
			text = ansi.Truncate(text, w-4, "…”")
		}
		putString(screen, x0+2, y, text, style, limit)
		if r.hint != "" {
			putString(screen, limit-ansi.StringWidth(r.hint), y, r.hint, style, limit+1)
		}
	}
	if tm.mode == tmRename {
		m.drawRenameInput(screen, x0+2, y0+2, w-4)
	}
}

// drawRenameInput paints the name being edited on one row, in a field a shade
// lighter than the popup.
func (m *Model) drawRenameInput(screen *uv.Buffer, x, y, width int) {
	drawLine(screen, x, y, width, &m.tmenu.lineEdit, uv.Style{Fg: colourOf("252"), Bg: colourOf("238")}, uv.Style{Fg: colourOf("16"), Bg: colourOf("252")})
}
