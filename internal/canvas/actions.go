package canvas

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// The action table (palette-replaces-menu, 2026-11-26; design note 2.6: "one action
// table (id, label, key, what it needs, run) that keys, bar, menus, palette and the
// key table in docs/reference.md all read"). Everything the map does on one gesture has a row here:
//
//   - the keys: mapKey finds a row by the key typed (actionForKey) and runs it;
//   - the bar: a button's key is a row's id, and barAction runs that row;
//   - the title-bar menu: its Rename and Kill labels come from the rename and kill rows
//     (which row is which, and what a click on it does, the popup keeps for itself);
//   - the palette: lists the rows marked `listed` (paletteAll), and runs the one chosen;
//   - the `?` key table and the key table in docs/reference.md: one row for each action with a
//     keyText (TestReadmeKeyTableMatchesTheActionTable holds the reference to it).
//
// "Letters look; they don't change things" (design 2.6; Bob, 2026-11-26, decision 32): a
// bare key may move the selection or the camera, mark cards, open the map's own panels
// make a window (`c`) or toggle a view of the map's own (`v`, the live near view). It may not rename, kill, remove or send. Those rows have no key
// and are reached through the palette (typed words, then Enter) or a click.
//
// Navigation, zoom and entering stay off the palette (Bob, 2026-11-25: "not something
// that lists all of the available controls"): they are rows with keys, but `listed` is
// false.

// action is one row of the table.
type action struct {
	id    string   // stable: the bar's keys, the palette's rows and the tests name it
	label string   // the palette's row and the title-bar menu's row; only for rows with one of those
	words string   // other words the palette finds it by
	keys  []string // what mapKey takes for it (tea.KeyMsg.String()); none when no key runs it
	// keyText and does are the key table's row: how the keys read, and what they do. Empty
	// keyText leaves it off the table (the row shares an earlier row's line, or has no key).
	keyText, does string
	// needs is what the row acts on: the selected window, or nothing.
	needs needs
	// listed puts the row in the palette.
	listed bool
	// state says "on" or "off" for a toggle; empty for anything else.
	state func(m *Model) string
	// run does it. key is the key that asked, or "" for a click, the bar or the palette.
	run func(m *Model, key string) tea.Cmd
}

type needs uint8

const (
	needsNothing needs = iota
	needsWindow        // the selected window: with none selected the row cannot run
)

// actions is the table, in the order the key table in docs/reference.md reads, then the rows only the
// palette reaches. It is built when asked for, so a row's closure can name a method.
func actions() []action {
	return []action{
		{id: "select", keys: []string{"left", "h", "right", "l", "up", "k", "down", "j"},
			keyText: "← ↓ ↑ → / h j k l", does: "select the nearest card that way",
			run: func(m *Model, key string) tea.Cmd {
				switch key {
				case "left", "h":
					m.moveSelection(-1, 0)
				case "right", "l":
					m.moveSelection(1, 0)
				case "up", "k":
					m.moveSelection(0, -1)
				case "down", "j":
					m.moveSelection(0, 1)
				}
				return nil
			}},
		{id: "focus", keys: []string{"enter"}, keyText: "Enter", does: "Focus: enter the window in tmux", needs: needsWindow,
			run: func(m *Model, key string) tea.Cmd {
				if key == "" {
					return m.enterAfterClick(m.selected()) // the bar's button
				}
				return m.enterWindow(m.selected())
			}},
		{id: "cycle", keys: []string{"tab", "n", "shift+tab", "p"}, keyText: "n p, Tab, ⇧Tab", does: "next, previous window, in the sidebar's order",
			run: func(m *Model, key string) tea.Cmd {
				if key == "shift+tab" || key == "p" {
					m.cycleSelection(-1)
				} else {
					m.cycleSelection(1)
				}
				return nil
			}},
		{id: "index", keys: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}, keyText: "1–9", does: "select the window with that index",
			run: func(m *Model, key string) tea.Cmd { m.selectWindowIndex(int(key[0] - '0')); return nil }},
		{id: "last", keys: []string{"b"}, keyText: "b", does: "back to the window selected before; again to flip between two",
			run: func(m *Model, _ string) tea.Cmd { m.jumpBack(); return nil }},
		{id: "attention", keys: []string{"a"}, keyText: "a", does: "the next window needing attention: wait, fail, bell, then done",
			run: func(m *Model, _ string) tea.Cmd { m.jumpAttention(); return nil }},
		{id: "parent", keys: []string{"u"}, keyText: "u", does: "select the selected window's parent", needs: needsWindow,
			run: func(m *Model, _ string) tea.Cmd { m.jumpParent(); return nil }},
		{id: "fill", keys: []string{" "}, keyText: "Space", does: "Fill: the selected card, large and live; again to go back",
			run: func(m *Model, _ string) tea.Cmd { m.toggleFill(); return nil }},
		{id: "fit", keys: []string{"f"}, keyText: "f", does: "Fit: every card",
			run: func(m *Model, _ string) tea.Cmd { m.fitAll(); return nil }},
		{id: "zoom-in", keys: []string{"+", "="}, keyText: "+ - 0", does: "zoom in, out, 100%",
			run: func(m *Model, _ string) tea.Cmd { m.zoomCentre(1); return nil }},
		{id: "zoom-out", keys: []string{"-"},
			run: func(m *Model, _ string) tea.Cmd { m.zoomCentre(-1); return nil }},
		{id: "zoom-reset", keys: []string{"0"},
			run: func(m *Model, _ string) tea.Cmd { m.resetZoom(); return nil }},
		{id: "pan", keys: []string{"shift+left", "H", "shift+right", "L", "shift+up", "K", "shift+down", "J"},
			keyText: "⇧← ⇧↓ ⇧↑ ⇧→ / H J K L", does: "pan (hold for a smooth pan)",
			run: func(m *Model, key string) tea.Cmd {
				switch key {
				case "shift+left", "H":
					m.panKey(-1, 0, false)
				case "shift+right", "L":
					m.panKey(1, 0, false)
				case "shift+up", "K":
					m.panKey(0, -1, false)
				case "shift+down", "J":
					m.panKey(0, 1, false)
				}
				return nil
			}},
		{id: "pan-far", keys: []string{"ctrl+shift+left", "ctrl+shift+right", "ctrl+shift+up", "ctrl+shift+down"},
			keyText: "Ctrl+⇧← ⇧↓ ⇧↑ ⇧→", does: "pan a quarter screen",
			run: func(m *Model, key string) tea.Cmd {
				switch key {
				case "ctrl+shift+left":
					m.panKey(-1, 0, true)
				case "ctrl+shift+right":
					m.panKey(1, 0, true)
				case "ctrl+shift+up":
					m.panKey(0, -1, true)
				case "ctrl+shift+down":
					m.panKey(0, 1, true)
				}
				return nil
			}},
		{id: "filter", keys: []string{"/"}, keyText: "/", does: "filter the cards",
			run: func(m *Model, _ string) tea.Cmd {
				m.filter = filterState{open: true}
				m.markAll()
				return nil
			}},
		{id: "sidebar", keys: []string{"s"}, keyText: "s", does: "open or close the sidebar",
			run: func(m *Model, _ string) tea.Cmd { m.toggleSidebar(); return nil }},
		{id: "new-window", label: "New window", words: "create add", keys: []string{"c"}, keyText: "c", does: "new top-level window", listed: true,
			run: func(m *Model, _ string) tea.Cmd { return m.newWindow() }},
		{id: "new-child", keys: []string{"C"}, keyText: "C", does: "new child of the selected window",
			run: func(m *Model, _ string) tea.Cmd { return m.newChildWindow() }},
		{id: "palette", keys: []string{">"}, keyText: ">", does: "the command palette",
			run: func(m *Model, _ string) tea.Cmd { m.openPalette(); return nil }},
		{id: "keys", keys: []string{"?"}, keyText: "?", does: "this table",
			run: func(m *Model, _ string) tea.Cmd { m.openKeyTable(); return nil }},
		{id: "clear", keys: []string{"esc"}, keyText: "Esc", does: "clear the filter, then the set, then the selection",
			run: func(m *Model, _ string) tea.Cmd {
				if len(m.set) > 0 {
					m.clearSet() // one Esc ends the set; a second ends the selection (design note 2.5)
				} else {
					m.deselect()
				}
				return nil
			}},
		// The selection set is the mouse's (set.go); its row is here so `?` and the reference
		// teach it. No key runs it, and nothing lists it in the palette.
		{id: "set", keyText: "Option+click", does: "add a card to the selection set, or take it out; drag any selected card (its title bar, or Option + drag) to move them all",
			run: func(*Model, string) tea.Cmd { return nil }},

		// Rows with no key: the palette, the title-bar menu and the sidebar's foot reach these.
		{id: "rename", label: "Rename window", words: "name title", needs: needsWindow, listed: true,
			run: func(m *Model, _ string) tea.Cmd { return m.openTileMenuFor(m.selected(), tmRename) }},
		{id: "kill", label: "Kill window", words: "close delete end", needs: needsWindow, listed: true,
			run: func(m *Model, _ string) tea.Cmd { return m.openTileMenuFor(m.selected(), tmConfirm) }},
		{id: "remove", label: "Remove from map", words: "hide off", needs: needsWindow, listed: true,
			run: func(m *Model, _ string) tea.Cmd {
				if t := m.selected(); t != nil {
					m.setMapped(t.ID, false)
				}
				return nil
			}},
		{id: "session-new", label: "New session", words: "create add", listed: true, run: func(m *Model, _ string) tea.Cmd { return m.newSessionAndQuit() }},
		{id: "detectors", label: "Agent detectors", words: "claude codex agents", listed: true,
			state: func(m *Model) string { return m.detectorsState() },
			run:   func(m *Model, _ string) tea.Cmd { m.toggleDetectors(); return nil }},
		{id: "live-near", label: "Live near view", words: "live screens near", keys: []string{"v"}, keyText: "v",
			does: "toggle the live near view (real screens in near boxes)", listed: true,
			state: func(m *Model) string {
				if m.live.on {
					return "on"
				}
				return "off"
			},
			run: func(m *Model, _ string) tea.Cmd { m.setLiveNear(!m.live.on); return nil }},
		{id: "back", label: "Back to tmux", words: "return leave keep", listed: true,
			run: func(m *Model, _ string) tea.Cmd { return m.backToTmux() }},
		{id: "quit", label: "Quit to tmux", words: "exit close stop", listed: true,
			run: func(m *Model, _ string) tea.Cmd { m.DetachOnQuit = false; return tea.Quit }},
		{id: "quit-detach", label: "Quit and detach", words: "exit close stop leave", listed: true,
			run: func(m *Model, _ string) tea.Cmd { m.DetachOnQuit = true; return tea.Quit }},
	}
}

// actionByID is the row with that id, or nil.
func actionByID(id string) *action {
	for _, a := range actions() {
		if a.id == id {
			return &a
		}
	}
	return nil
}

// actionForKey is the row a key press runs, or nil: the table's keys, nothing else.
func actionForKey(key string) *action {
	for _, a := range actions() {
		for _, k := range a.keys {
			if k == key {
				return &a
			}
		}
	}
	return nil
}

// runAction runs the row with that id from the bar, a menu or the palette (no key).
func (m *Model) runAction(id string) tea.Cmd {
	a := actionByID(id)
	if a == nil || (a.needs == needsWindow && m.selected() == nil) {
		return nil
	}
	return a.run(m, "")
}

// keyTableRows is the key table's rows (the `?` popup and docs/reference.md): what the table's
// keyTexts say, in table order.
func keyTableRows() [][2]string {
	var rows [][2]string
	for _, a := range actions() {
		if a.keyText != "" {
			rows = append(rows, [2]string{a.keyText, a.does})
		}
	}
	return rows
}

// detectorsState is "off", "on" (every detector) or the names of those on.
func (m *Model) detectorsState() string {
	on := m.detectorsOn()
	if len(on) == 0 {
		return "off"
	}
	if len(on) == len(Detectors) {
		return "on"
	}
	names := make([]string, len(on))
	for i, d := range on {
		names[i] = d.Name()
	}
	return strings.Join(names, " ")
}

// openTileMenuFor opens the title-bar popup on t in the given mode, from the keyboard or
// the palette: the card's title bar scrolls into view first, because the popup hangs from it.
func (m *Model) openTileMenuFor(t *Tile, mode tmenuMode) tea.Cmd {
	if t == nil {
		return nil
	}
	m.reveal(t)
	x, y := m.titleCell(t)
	m.openTileMenu(t, mode, x, y)
	return nil
}

// newSessionAndQuit makes a session and has the map end, so the launcher opens it.
func (m *Model) newSessionAndQuit() tea.Cmd {
	sid, err := newSession(m.Context.Server)
	if err != nil {
		m.Err = err
		return tea.Quit
	}
	m.NextSession = sid
	return tea.Quit
}
