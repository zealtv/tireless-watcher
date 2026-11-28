package canvas

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// paletteRowByID is the palette's row with that id, whatever the typed words are.
func paletteRowByID(t *testing.T, m *Model, id string) paletteRow {
	t.Helper()
	for _, r := range m.paletteAll() {
		if r.id == id {
			return r
		}
	}
	t.Fatalf("no palette row %q", id)
	return paletteRow{}
}

// typeInto sends text to the open palette one key at a time.
func typeInto(m *Model, text string) {
	for _, r := range text {
		if r == ' ' {
			pressKey(m, "space")
			continue
		}
		pressKey(m, string(r))
	}
}

func paletteLabels(m *Model) []string {
	var out []string
	for _, r := range m.paletteMatches() {
		out = append(out, r.label)
	}
	return out
}

func TestGreaterThanOpensThePaletteAndEscCloses(t *testing.T) {
	for _, open := range []string{">"} {
		m, _ := mouseModel()
		pressKey(m, open)
		if !m.pal.open {
			t.Fatalf("%q did not open the palette", open)
		}
		// Ctrl+] closed it until 2026-11-27; now it is no key of the palette's, so it stays.
		if pressKey(m, "ctrl+]"); !m.pal.open {
			t.Fatal("Ctrl+] closed the open palette")
		}
		m.compose()
		text := ansi.Strip(m.view)
		// The box's prompt is the bar button's glyph, not the old key's (review M1).
		for _, line := range strings.Split(text, "\n") {
			if strings.Contains(line, "┌") && (!strings.Contains(line, "┌─ ❯") || strings.Contains(line, " :")) {
				t.Errorf("the palette's top border is %q, want a ❯ prompt", line)
			}
		}
		for _, want := range []string{"Rename window", "Quit to tmux", "Quit and detach", "Live near view", "↑↓ choose · Enter run · Esc close"} {
			if !strings.Contains(text, want) {
				t.Errorf("palette lacks %q:\n%s", want, text)
			}
		}
		pressKey(m, "esc")
		m.compose()
		if m.pal.open || strings.Contains(ansi.Strip(m.view), "Quit and detach") {
			t.Error("Esc did not close the palette")
		}
	}
	// Ctrl+] opened and closed it until 2026-11-27 (Bob: "Remove everywhere"): now it does nothing.
	m, _ := mouseModel()
	key(m, "ctrl+]")
	if m.pal.open {
		t.Error("Ctrl+] opened the palette")
	}
}

// `>` then Enter does nothing at all: nothing is chosen until Bob types or moves.
func TestPaletteKeyThenEnterRunsNothing(t *testing.T) {
	m, _ := mouseModel()
	m.selectAndRaise(m.Tiles[0])
	pressKey(m, ">")
	if m.pal.cursor != -1 {
		t.Fatalf("the palette opens with row %d chosen", m.pal.cursor)
	}
	if cmd := pressKey(m, "enter"); cmd != nil || !m.pal.open || m.tmenu.open || m.DetachOnQuit {
		t.Fatal("Enter on an untouched palette did something")
	}
}

// Typing filters by words, every word having to match, and the best match is chosen.
func TestPaletteFiltersByWords(t *testing.T) {
	m, _ := mouseModel()
	m.selectAndRaise(m.Tiles[0])
	pressKey(m, ">")
	typeInto(m, "q")
	if got := paletteLabels(m); len(got) == 0 || got[0] != "Quit to tmux" {
		t.Fatalf("q lists %v, want Quit to tmux first", got)
	}
	if m.pal.cursor != 0 {
		t.Fatal("typing did not choose the first match")
	}
	pressKey(m, "backspace")
	typeInto(m, "quit detach") // two words, in the order the label has them
	if got := paletteLabels(m); len(got) != 1 || got[0] != "Quit and detach" {
		t.Fatalf("\"quit detach\" lists %v", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	typeInto(m, "detach quit") // either order
	if got := paletteLabels(m); len(got) != 1 || got[0] != "Quit and detach" {
		t.Fatalf("\"detach quit\" lists %v", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	typeInto(m, "zzz")
	if got := paletteLabels(m); len(got) != 0 || m.pal.cursor != -1 {
		t.Fatalf("zzz lists %v with row %d chosen", got, m.pal.cursor)
	}
	m.compose()
	if !strings.Contains(ansi.Strip(m.view), "nothing matches") {
		t.Error("an empty result does not say so")
	}
	if cmd := pressKey(m, "enter"); cmd != nil || !m.pal.open {
		t.Error("Enter with nothing matching acted or closed")
	}
	// A word found in a row's other words counts, a word at a label's start ranks first.
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	typeInto(m, "leave")
	if got := paletteLabels(m); len(got) < 2 {
		t.Fatalf("\"leave\" (an alternative word) lists %v", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	typeInto(m, "tmux")
	if got := paletteLabels(m); got[0] != "Back to tmux" && got[0] != "Quit to tmux" {
		t.Fatalf("tmux lists %v", got)
	}
}

// > then q then Enter is the old Ctrl+] q (design 2.6: the muscle memory gains an Enter).
func TestQuitAndDetachByTypedWords(t *testing.T) {
	m, _ := mouseModel()
	pressKey(m, ">")
	typeInto(m, "q")
	cmd := pressKey(m, "enter")
	if cmd == nil || m.pal.open || m.DetachOnQuit {
		t.Fatalf("q Enter: cmd %v open %v detach %v", cmd != nil, m.pal.open, m.DetachOnQuit)
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q Enter did not quit")
	}
	pressKey(m, ">")
	typeInto(m, "detach")
	if cmd := pressKey(m, "enter"); cmd == nil || !m.DetachOnQuit {
		t.Fatal("detach Enter did not request detach")
	}
	// The letters are text while the palette is open, and do nothing on the map.
	m2, _ := mouseModel()
	if _, cmd := m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}); cmd != nil {
		t.Error("q on the map quit")
	}
}

func TestPaletteArrowsChooseAndWrap(t *testing.T) {
	m, _ := mouseModel()
	pressKey(m, ">")
	pressKey(m, "down")
	if m.pal.cursor != 0 {
		t.Fatalf("the first move from nothing lands on row %d, want 0", m.pal.cursor)
	}
	pressKey(m, "up")
	if n := len(m.paletteMatches()); m.pal.cursor != n-1 {
		t.Fatalf("up from the first row is %d, want the last (%d)", m.pal.cursor, n-1)
	}
	pressKey(m, "down")
	if m.pal.cursor != 0 {
		t.Fatalf("down from the last row is %d, want 0", m.pal.cursor)
	}
}

// Each row says what it acts on, and a window row cannot run with nothing selected.
func TestPaletteRowsNameTheirTargetAndNeedAWindow(t *testing.T) {
	m, _ := mouseModel()
	m.Tiles[0].Name = "tw workers"
	pressKey(m, ">")
	if r := paletteRowByID(t, m, "rename"); r.disabled == "" || r.right != "" {
		t.Fatalf("with nothing selected rename is %+v", r)
	}
	typeInto(m, "rename")
	if cmd := pressKey(m, "enter"); cmd != nil || !m.pal.open || m.tmenu.open {
		t.Fatal("a disabled row ran")
	}
	m.compose()
	if !strings.Contains(ansi.Strip(m.view), paletteNeedsWindow) {
		t.Error("the disabled row does not say why")
	}
	pressKey(m, "esc")
	m.selectAndRaise(m.Tiles[0])
	pressKey(m, ">")
	for _, id := range []string{"rename", "kill", "remove"} {
		if r := paletteRowByID(t, m, id); r.disabled != "" || r.right != "◆ tw workers" {
			t.Errorf("%s row %+v, want it to name the selected window", id, r)
		}
	}
	m.compose()
	if !strings.Contains(ansi.Strip(m.view), "◆ tw workers") {
		t.Error("the drawn palette does not name the selected window")
	}
	if r := paletteRowByID(t, m, "live-near"); r.right != "off" {
		t.Errorf("a toggle shows %q, want its state", r.right)
	}
}

// Rename and Kill open the title-bar popup, at the input and at the question.
func TestPaletteRenameAndKillOpenThePopup(t *testing.T) {
	m, calls := tmenuModel()
	m.pick(m.named("beta"))
	pressKey(m, ">")
	typeInto(m, "ren")
	pressKey(m, "enter")
	if m.pal.open || !m.tmenu.open || m.tmenu.mode != tmRename || string(m.tmenu.text) != "beta" || m.tmenu.id != m.named("beta").ID {
		t.Fatalf("rename: palette %v popup %+v", m.pal.open, m.tmenu)
	}
	if r := m.tmenu.rect; r.w != 0 && r.y <= m.named("beta").at.Y+1 {
		t.Fatalf("the popup %+v covers the title bar", r)
	}
	pressKey(m, "esc")
	pressKey(m, ">")
	typeInto(m, "kill")
	pressKey(m, "enter")
	if !m.tmenu.open || m.tmenu.mode != tmConfirm || m.tmenu.cursor != 1 {
		t.Fatalf("kill: %+v (the question starts on Cancel)", m.tmenu)
	}
	pressKey(m, "enter") // on Cancel
	if m.tmenu.open || len(*calls) != 0 {
		t.Fatalf("Cancel: open %v, tmux ran %v", m.tmenu.open, *calls)
	}
	// A card off the screen is brought into view first, as the key did.
	m.Viewport.Position = FPoint{500, 0}
	m.relayout()
	pressKey(m, ">")
	typeInto(m, "ren")
	pressKey(m, "enter")
	if !m.tmenu.open || !m.visible(m.named("beta")) {
		t.Fatal("the popup opened for a card that is off screen")
	}
}

// Letters look; they don't change things (design 2.6, decision 32): `r` and `x` act on
// nothing from the map, and the other letters stay as they were.
func TestRenameAndKillHaveNoSingleKey(t *testing.T) {
	m, calls := tmenuModel()
	m.pick(m.named("alpha"))
	for _, k := range []string{"r", "x", "q", "i", "d", "b"} {
		if cmd := pressKey(m, k); cmd != nil || m.tmenu.open || m.pal.open || m.filter.open {
			t.Fatalf("key %q did something: cmd %v popup %v palette %v", k, cmd != nil, m.tmenu.open, m.pal.open)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("tmux ran: %v", *calls)
	}
	for _, a := range actions() {
		for _, k := range a.keys {
			if k == "r" || k == "x" {
				t.Errorf("the action table gives %q to %q", k, a.id)
			}
		}
	}
}

func TestPaletteRemoveAndAddBack(t *testing.T) {
	m, _ := mouseModel()
	a := m.Tiles[0]
	m.selectAndRaise(a)
	pressKey(m, ">")
	typeInto(m, "remove")
	pressKey(m, "enter")
	if !a.Layout.OffMap || m.selected() != nil || m.pal.open {
		t.Fatal("Remove from map did not remove the selected window")
	}
	pressKey(m, ">")
	typeInto(m, "add to map")
	if got := paletteLabels(m); len(got) != 1 || got[0] != "Add to map: t" {
		t.Fatalf("the off-map window's row: %v", got)
	}
	pressKey(m, "enter")
	if a.Layout.OffMap || m.selected() != a {
		t.Fatal("the Add to map row did not bring the window back and select it")
	}
}

func TestPaletteSessionsExcludeTheCurrentOne(t *testing.T) {
	m, _ := mouseModel()
	m.Context.Session = "$1"
	m.Sessions = []session{{ID: "$1", Name: "work"}, {ID: "$2", Name: "play"}}
	pressKey(m, ">")
	got := paletteLabels(m)
	has := func(s string) bool {
		for _, l := range got {
			if l == s {
				return true
			}
		}
		return false
	}
	if !has("Switch to session play") || has("Switch to session work") || !has("New session") {
		t.Fatalf("rows %v", got)
	}
	typeInto(m, "switch play")
	cmd := pressKey(m, "enter")
	if m.NextSession != "$2" || cmd == nil {
		t.Fatalf("next session %q, cmd %v", m.NextSession, cmd != nil)
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("switching session did not end this map")
	}
}

func TestPaletteMouse(t *testing.T) {
	m, now := mouseModel()
	m.selectAndRaise(m.Tiles[1])
	key(m, ">")
	m.compose()
	r := m.pal.rect
	if r.w == 0 {
		t.Fatal("the palette was not drawn")
	}
	y := visiblePaletteRow(m, "Remove from map")
	clickTool(m, r.x+5, y)
	if m.pal.open || !m.Tiles[1].Layout.OffMap {
		t.Fatalf("clicking Remove: open %v off %v", m.pal.open, m.Tiles[1].Layout.OffMap)
	}
	// A click outside closes it and does nothing else.
	later(now, time.Second)
	key(m, ">")
	m.compose()
	before := m.selected()
	clickTool(m, 99, 28)
	if m.pal.open || m.selected() != before || m.drag.kind != dragNone {
		t.Errorf("click outside: open %v selected %v drag %v", m.pal.open, tid(m.selected()), m.drag.kind)
	}
	// A disabled row ignores clicks; the box stays.
	m.deselect()
	key(m, ">")
	m.compose()
	clickTool(m, m.pal.rect.x+5, visiblePaletteRow(m, "Rename window"))
	if !m.pal.open || m.tmenu.open {
		t.Error("a click on a disabled row acted")
	}
	// Quit by click.
	m.compose()
	if cmd := clickTool(m, m.pal.rect.x+5, visiblePaletteRow(m, "Quit to tmux")); cmd == nil {
		t.Error("clicking Quit did not quit")
	}
}

func TestBothPaletteExitsActivateOnlyOnTheirOwnRelease(t *testing.T) {
	for _, detach := range []bool{false, true} {
		for _, cross := range []bool{false, true} {
			m, _ := mouseModel()
			m.openPalette()
			m.compose()
			label, other := "Quit to tmux", "Quit and detach"
			if detach {
				label, other = other, label
			}
			x, y := m.pal.rect.x+5, visiblePaletteRow(m, label)
			if y < 0 {
				t.Fatal("exit not visible")
			}
			if cmd := m.mouse(tea.MouseEvent{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}); cmd != nil {
				t.Fatal("exit on press")
			}
			if cross {
				y = visiblePaletteRow(m, other)
			}
			cmd := m.mouse(tea.MouseEvent{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
			if cross {
				if cmd != nil {
					t.Fatal("crossing exit rows activated")
				}
			} else if cmd == nil || m.DetachOnQuit != detach {
				t.Fatalf("wrong exit: detach=%v want %v", m.DetachOnQuit, detach)
			}
		}
	}
}

// An armed row follows the row's identity, not its position, when the list changes
// between the press and the release.
func TestPaletteArmedRowFollowsItsID(t *testing.T) {
	m, _ := mouseModel()
	m.Tiles[1].Layout.OffMap = true
	id := m.Tiles[1].ID
	m.openPalette()
	armed := controlTarget{key: "pal:add:" + id}
	m.Tiles[1].Layout.OffMap = false // the row is gone by the release
	m.activateControl(armed)
	if m.selected() == m.Tiles[1] {
		t.Fatal("a vanished row ran")
	}
}

// The line editor is the rename input's: the cursor moves inside the query.
func TestPaletteQueryEditsLikeTheRenameInput(t *testing.T) {
	m, _ := mouseModel()
	pressKey(m, ">")
	typeInto(m, "quit")
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	m.Update(tea.KeyMsg{Type: tea.KeyDelete})
	if got := m.pal.edit.String(); got != "uit" {
		t.Fatalf("Home, Delete: %q", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	pressKey(m, "backspace")
	if got := m.pal.edit.String(); got != "ui" {
		t.Fatalf("End, Backspace: %q", got)
	}
	for i := 0; i < maxQueryRunes+10; i++ {
		typeInto(m, "x")
	}
	if n := len(m.pal.edit.text); n != maxQueryRunes {
		t.Fatalf("the query holds %d runes, want the cap %d", n, maxQueryRunes)
	}
}

// The layout's warning shows in the palette, where the ≡ menu used to carry it.
func TestPaletteShowsTheLayoutNotice(t *testing.T) {
	m, _ := mouseModel()
	m.layout = &layoutStore{warning: "Invalid layout entries skipped"}
	pressKey(m, ">")
	m.compose()
	if !strings.Contains(ansi.Strip(m.view), "Layout: Invalid layout entries skipped") {
		t.Errorf("the palette hides the layout notice:\n%s", ansi.Strip(m.view))
	}
}

// An unselected palette draws within the smallest terminal the map runs in.
func TestPaletteFitsTheSmallestTerminal(t *testing.T) {
	m, _ := mouseModel()
	m.Width, m.Height = 40, 12
	m.layout = &layoutStore{warning: "Layout reset: bad"}
	m.relayout()
	m.openPalette()
	m.markAll()
	m.compose()
	r := m.pal.rect
	if r.w == 0 || r.x < 0 || r.y < 1 || r.x+r.w > m.Width || r.y+r.h > m.Height {
		t.Fatalf("palette %+v off a 40x12 screen", r)
	}
}

// The keyboard's choice follows the row, not its number: a row above it appearing or going
// between the last arrow and Enter must not make Enter run the neighbour (review M1). The
// mouse's twin is TestPaletteArmedRowFollowsItsID.
func TestPaletteChoiceFollowsItsRowAcrossChurn(t *testing.T) {
	m, _ := mouseModel()
	m.Context.Session = "$1"
	m.Sessions = []session{{ID: "$1", Name: "work"}, {ID: "$2", Name: "play"}, {ID: "$3", Name: "rest"}}
	pressKey(m, ">")
	for i := 0; i < 40 && m.paletteMatches()[max(0, m.pal.cursor)].id != "quit"; i++ {
		pressKey(m, "down")
	}
	if m.paletteMatches()[m.pal.cursor].id != "quit" {
		t.Fatal("could not arrow to Quit to tmux")
	}
	m.Sessions = m.Sessions[:2] // a session ends: a row above the choice goes
	cmd := pressKey(m, "enter")
	if cmd == nil || m.DetachOnQuit {
		t.Fatalf("Enter ran another row: cmd %v, detach %v (want Quit to tmux)", cmd != nil, m.DetachOnQuit)
	}
	// Typed and chosen, then the row goes: nothing is chosen, and Enter does nothing.
	m.closePalette()
	m.Context.Session = "$1"
	m.Sessions = []session{{ID: "$1", Name: "work"}, {ID: "$2", Name: "play"}}
	pressKey(m, ">")
	typeInto(m, "switch")
	if r := m.paletteMatches(); len(r) != 1 || m.pal.chosen != "session:$2" {
		t.Fatalf("rows %v, chosen %q", paletteLabels(m), m.pal.chosen)
	}
	m.Sessions = m.Sessions[:1]
	if cmd := pressKey(m, "enter"); cmd != nil || m.NextSession != "" {
		t.Fatalf("Enter ran a row that had gone: next %q", m.NextSession)
	}
}

// A long window name takes what the label leaves, not the label's own cells: "Rename window"
// and "Remove from map" stay readable down to the narrowest terminals (review M2).
func TestPaletteLabelKeepsItsWidthBesideALongName(t *testing.T) {
	long := "tireless-watcher-palette-replaces-menu"
	for _, width := range []int{100, 79, 60, 50, 44} {
		m, _ := mouseModel()
		m.Width = width
		m.Tiles[0].Name = long
		m.selectAndRaise(m.Tiles[0])
		m.relayout()
		pressKey(m, ">")
		m.compose()
		for _, label := range []string{"Rename window", "Remove from map", "Kill window"} {
			if y := visiblePaletteRow(m, label); y < 0 {
				t.Errorf("width %d: %q is cut off its row:\n%s", width, label, ansi.Strip(m.view))
			}
		}
		if y := visiblePaletteRow(m, "◆ tire"); y < 0 {
			t.Errorf("width %d: the target lost its start", width)
		}
	}
	if l, r := paletteCells("Rename window", "◆ "+long, 20); ansi.StringWidth(l)+2+ansi.StringWidth(r) > 20 || ansi.StringWidth(r) < minTargetCells {
		t.Errorf("room 20: %q %q", l, r)
	}
}

// Under the "Terminal too small" notice the palette is unseen: only the ways out run there
// (review L1; master's menu let q, b, d and Esc through).
func TestSmallTerminalPaletteRunsOnlyTheExits(t *testing.T) {
	m, _ := tmenuModel()
	m.Update(tea.WindowSizeMsg{Width: 39, Height: 20})
	if !m.small {
		t.Fatal("not small")
	}
	m.selectAndRaise(m.Tiles[0])
	for _, typed := range []string{"remove", "detectors", "live near", "new window", "rename", "new session"} {
		pressKey(m, ">")
		for _, r := range typed {
			pressKey(m, map[bool]string{true: "space", false: string(r)}[r == ' '])
		}
		if cmd := pressKey(m, "enter"); cmd != nil || !m.pal.open {
			t.Fatalf("%q ran unseen", typed)
		}
		pressKey(m, "esc")
	}
	if m.Tiles[0].Layout.OffMap || len(m.detectorsOn()) != 0 || m.live.on || m.tmenu.open {
		t.Fatal("an unseen palette changed something")
	}
	for typed, detach := range map[string]bool{"back": false, "quit": false, "detach": true} {
		pressKey(m, ">")
		typeInto(m, typed)
		if cmd := pressKey(m, "enter"); cmd == nil {
			t.Fatalf("%q did not run", typed)
		}
		if typed != "back" && m.DetachOnQuit != detach {
			t.Fatalf("%q: detach %v", typed, m.DetachOnQuit)
		}
		m.pal = cmdPalette{}
		m.Away = false
	}
}

// A typed word must begin a word of the row, not sit inside one: `fix: rename it` once opened
// the rename input because "it" is in "title" (review L3).
func TestPaletteWordsMatchByPrefix(t *testing.T) {
	rename := paletteRow{label: "Rename window", words: "name title"}
	for word, want := range map[string]bool{"ren": true, "win": true, "name": true, "tit": true, "it": false, "ame": false, "dow": false, "o": false} {
		if _, ok := paletteScore(rename, []string{word}); ok != want {
			t.Errorf("%q matches Rename window: %v, want %v", word, ok, want)
		}
	}
	m, _ := mouseModel()
	m.selectAndRaise(m.Tiles[0])
	pressKey(m, ">")
	typeInto(m, "it")
	if got := paletteLabels(m); len(got) != 0 {
		t.Fatalf("\"it\" lists %v", got)
	}
	if cmd := pressKey(m, "enter"); cmd != nil || m.tmenu.open {
		t.Fatal("\"it\" Enter ran a row")
	}
	// The better of the label's and the other words' score counts: `c` finds Agent detectors by
	// its word "claude" at 50, not by the c inside "detectors".
	if s, ok := paletteScore(paletteRow{label: "Agent detectors", words: "claude codex agents"}, []string{"cl"}); !ok || s < 40 {
		t.Errorf("cl scores %d, %v on Agent detectors", s, ok)
	}
}

// A row that moves Bob's client waits out tmux's double-click timer when the click came close
// after another press (the ❯ button then the row, say); otherwise it runs at once (review L6,
// glean:wait-out-tmux-double-click-before-switching).
func TestPaletteRowsThatMoveTheClientWaitOutTheDoubleClickTimer(t *testing.T) {
	for _, tc := range []struct {
		name  string
		gap   time.Duration // between the button's press and the row's
		label string
		wait  bool
	}{
		{"Quit and detach right after the button", 100 * time.Millisecond, "Quit and detach", true},
		{"Back right after the button", 100 * time.Millisecond, "Back to tmux", true},
		{"Quit a second after the button", time.Second, "Quit to tmux", false},
		{"Live near view right after the button", 100 * time.Millisecond, "Live near view", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, now := mouseModel()
			m.entryDelay = 0 // the real delay: mouseModel runs rows at once
			m.Width = 100
			m.compose()
			clickTool(m, zoneOf(t, m, "palette"), 0)
			m.compose()
			y := visiblePaletteRow(m, tc.label)
			if y < 0 {
				t.Fatalf("no %q row", tc.label)
			}
			later(now, tc.gap)
			cmd := clickTool(m, m.pal.rect.x+5, y)
			detached := m.DetachOnQuit
			if tc.wait {
				if cmd == nil || detached {
					t.Fatalf("the row did not wait: cmd %v, detached %v", cmd != nil, detached)
				}
				later(now, defaultEntryDelay)
				msg := cmd()
				w, ok := msg.(waitedRun)
				if !ok {
					t.Fatalf("after the wait the command gave %T", msg)
				}
				if m.pal.open {
					t.Error("the palette stayed open through the wait")
				}
				w.run(m)
				if tc.label == "Quit and detach" && !m.DetachOnQuit {
					t.Error("the waited row did not run")
				}
			} else if tc.label == "Live near view" && !m.live.on {
				t.Error("a row that does not move the client was delayed")
			} else if tc.label == "Quit to tmux" && cmd == nil {
				t.Error("Quit a second after the button did not run at once")
			}
		})
	}
}

// The palette opens on `>` (Bob, 2026-11-27, with the ❯ button); the old `:` does nothing
// at the map, and a click on the ❯ button opens it.
func TestColonNoLongerOpensThePalette(t *testing.T) {
	m, _ := mouseModel()
	pressKey(m, ":")
	if m.pal.open {
		t.Fatal(": opened the palette")
	}
	if pressKey(m, ">"); !m.pal.open {
		t.Fatal("> did not open the palette")
	}
}

// A window's name in the palette keeps its start and its end, in the target of a row and in
// the "Add to map: <name>" label (glance-legibility item 4, review L4); other labels still
// end in "…".
func TestPaletteCutsWindowNamesInTheMiddle(t *testing.T) {
	name := "glance-legibility-1-plain"
	l, r := paletteCells("Rename window", "◆ "+name, 28)
	if want := midCut("◆ "+name, 28-2-ansi.StringWidth(l)); r != want || !strings.HasSuffix(r, "-plain") {
		t.Errorf("target %q (label %q), want %q", r, l, want)
	}
	l, r = paletteCells(addToMap+name, "", 24)
	if want := addToMap + midCut(name, 24-len(addToMap)); l != want || r != "" || !strings.HasSuffix(l, "plain") {
		t.Errorf("label %q, want %q", l, want)
	}
	if l, _ = paletteCells("Remove from map for good and all", "", 20); !strings.HasSuffix(l, "…") || ansi.StringWidth(l) != 20 {
		t.Errorf("another label %q is cut other than at its end", l)
	}
}
