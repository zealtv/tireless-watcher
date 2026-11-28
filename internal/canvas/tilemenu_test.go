package canvas

import (
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// menuModelWith is mouseModel (three cards, A at world (2,1)) with the tmux seam
// recording every command instead of running one.
func tmenuModel() (*Model, *[]string) {
	m, _ := mouseModel()
	m.Context.Session = "$1"
	m.Tiles[0].Name, m.Tiles[1].Name, m.Tiles[2].Name = "alpha", "beta", "gamma"
	var calls []string
	m.tmuxRun = func(args ...string) error { calls = append(calls, strings.Join(args, "|")); return nil }
	m.markAll()
	m.compose()
	return m, &calls
}

func rclick(m *Model, x, y int) tea.Cmd {
	m.Update(ev(tea.MouseActionPress, tea.MouseButtonRight, x, y))
	_, cmd := m.Update(ev(tea.MouseActionRelease, tea.MouseButtonRight, x, y))
	return cmd
}

// lclick is a full left click (press and release) through Update.
func lclick(m *Model, x, y int) tea.Cmd {
	m.Update(ev(tea.MouseActionPress, tea.MouseButtonLeft, x, y))
	_, cmd := m.Update(ev(tea.MouseActionRelease, tea.MouseButtonLeft, x, y))
	return cmd
}

// run performs a command a gesture returned and feeds its result back, as bubbletea does.
func run(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if msg := cmd(); msg != nil {
		m.Update(msg)
	}
}

// popupRow is the terminal row of the popup's row that holds text, or -1.
func popupRow(m *Model, text string) int {
	for y, line := range strings.Split(ansi.Strip(m.view), "\n") {
		r := m.tmenu.rect
		if y > r.y && y < r.y+r.h-1 && strings.Contains(line, text) {
			return y
		}
	}
	return -1
}

func openOn(t *testing.T, m *Model, name string) *Tile {
	t.Helper()
	tile := m.named(name)
	x, y := m.titleCell(tile)
	if cmd := rclick(m, x, y); cmd != nil {
		t.Fatal("opening the menu returned a command")
	}
	if !m.tmenu.open || m.tmenu.id != tile.ID {
		t.Fatalf("right-click on %s's title bar did not open its menu: %+v", name, m.tmenu)
	}
	return tile
}

// A right-click on a title bar selects the card and opens a menu hanging from the
// pointer, with the two items and their keys; nothing runs.
func TestRightClickOnTitleBarOpensTheMenuAtThePointer(t *testing.T) {
	m, calls := tmenuModel()
	tile := openOn(t, m, "beta")
	x, y := m.titleCell(tile)
	if r := m.tmenu.rect; r.x != x || r.y != y+1 {
		t.Fatalf("popup at %+v, want its top-left at the pointer's column and one row below (%d,%d)", r, x, y+1)
	}
	if m.selected() != tile {
		t.Fatal("the card was not selected")
	}
	view := ansi.Strip(m.view)
	for _, want := range []string{"Rename", "Kill window"} {
		if !strings.Contains(view, want) {
			t.Fatalf("menu lacks %q:\n%s", want, view)
		}
	}
	if m.pal.open || len(*calls) != 0 {
		t.Fatal("opening the popup opened the ≡ menu or ran tmux")
	}
	// Another right-click, on another title bar, moves the popup there.
	other := m.named("gamma")
	ox, oy := m.titleCell(other)
	rclick(m, ox, oy)
	if m.tmenu.id != other.ID || m.tmenu.rect.x != ox || m.selected() != other {
		t.Fatalf("second right-click did not move the menu: %+v", m.tmenu)
	}
}

// Right-click elsewhere does what it did before the menu: nothing at all.
func TestRightClickElsewhereStillDoesNothing(t *testing.T) {
	m, calls := tmenuModel()
	a := m.named("alpha")
	m.selectAndRaise(m.named("gamma"))
	m.selectQueued = ""
	m.compose()
	before := struct {
		sel    int
		view   string
		pos    FPoint
		zoom   float64
		z      uint64
		geo    Geometry
		dragK  dragKind
		lastCl click
	}{m.Selected, m.view, m.Viewport.Position, m.zoom(), a.Layout.Z, a.Layout.Geometry, m.drag.kind, m.lastClick}
	for name, p := range map[string][2]int{
		"a card's body":     {a.at.X + 5, a.at.Y + 5},
		"a card's border":   {a.at.X, a.at.Y + 5},
		"its resize corner": {a.at.X + a.frameSize().Width - 1, a.at.Y + a.frameSize().Height},
		"empty canvas":      {90, 25},
		"the top bar":       {1, 0},
		"the bar's blank":   {60, 0},
	} {
		rclick(m, p[0], p[1])
		if m.tmenu.open || m.pal.open || m.helpOpen {
			t.Fatalf("right-click on %s opened something", name)
		}
	}
	// Right-drag on empty canvas pans nothing either.
	m.Update(ev(tea.MouseActionPress, tea.MouseButtonRight, 90, 25))
	m.Update(ev(tea.MouseActionMotion, tea.MouseButtonRight, 80, 20))
	m.Update(ev(tea.MouseActionRelease, tea.MouseButtonRight, 80, 20))
	if m.Selected != before.sel || m.Viewport.Position != before.pos || m.zoom() != before.zoom ||
		a.Layout.Z != before.z || a.Layout.Geometry != before.geo || m.drag.kind != before.dragK || m.lastClick != before.lastCl {
		t.Fatalf("a right-click elsewhere changed the map: selected %d view %v", m.Selected, m.Viewport.Position)
	}
	if got := ansi.Strip(m.view); got != ansi.Strip(before.view) {
		t.Fatal("a right-click elsewhere changed the picture")
	}
	if len(*calls) != 0 {
		t.Fatalf("tmux ran: %v", *calls)
	}
}

// Left and middle on a title bar keep their meaning, menu or not.
func TestTitleBarLeftAndMiddleUnchanged(t *testing.T) {
	m, _ := tmenuModel()
	a := m.named("alpha")
	x, y := m.titleCell(a)
	lclick(m, x, y)
	if m.tmenu.open || m.selected() != a {
		t.Fatal("a left click on the title bar opened the menu or failed to select")
	}
	m.Update(ev(tea.MouseActionPress, tea.MouseButtonMiddle, x, y))
	m.Update(ev(tea.MouseActionMotion, tea.MouseButtonMiddle, x+6, y+2))
	m.Update(ev(tea.MouseActionRelease, tea.MouseButtonMiddle, x+6, y+2))
	if m.tmenu.open || m.Viewport.Position == (FPoint{}) {
		t.Fatalf("middle on a title bar no longer pans: %v", m.Viewport.Position)
	}
}

// Esc closes the menu; so does a click outside it, which does nothing else.
func TestMenuClosesOnEscAndOnClickOutside(t *testing.T) {
	m, calls := tmenuModel()
	openOn(t, m, "alpha")
	pressKey(m, "esc")
	if m.tmenu.open {
		t.Fatal("Esc left the menu open")
	}
	if m.selected() == nil {
		t.Fatal("the Esc that closed the menu also cleared the selection")
	}
	for name, p := range map[string][2]int{"canvas": {90, 25}, "another card's body": {70, 5}, "the bar": {1, 0}} {
		a := openOn(t, m, "alpha")
		sel, pos := m.Selected, m.Viewport.Position
		lclick(m, p[0], p[1])
		if m.tmenu.open {
			t.Fatalf("a click on %s left the menu open", name)
		}
		if m.pal.open || m.Selected != sel || m.Viewport.Position != pos || m.selected() != a {
			t.Fatalf("the click on %s that closed the menu also did its own job", name)
		}
	}
	// A right-click outside closes it too, and over a non-title does nothing more.
	openOn(t, m, "alpha")
	rclick(m, 90, 25)
	if m.tmenu.open {
		t.Fatal("a right-click outside left the menu open")
	}
	// A press inside the popup on no control closes nothing.
	openOn(t, m, "alpha")
	r := m.tmenu.rect
	lclick(m, r.x, r.y) // the border
	if !m.tmenu.open {
		t.Fatal("a click on the popup's border closed it")
	}
	if len(*calls) != 0 {
		t.Fatalf("tmux ran: %v", *calls)
	}
}

// Rename: prefilled, edited in place, Enter saves by exact ID; Esc cancels.
func TestRenameByMouse(t *testing.T) {
	m, calls := tmenuModel()
	a := openOn(t, m, "alpha")
	row := popupRow(m, "Rename")
	if row < 0 {
		t.Fatal("no Rename row")
	}
	lclick(m, m.tmenu.rect.x+3, row)
	if m.tmenu.mode != tmRename || string(m.tmenu.text) != "alpha" {
		t.Fatalf("Rename did not become an input prefilled with the name: %+v", m.tmenu)
	}
	if !strings.Contains(ansi.Strip(m.view), "alpha") || popupRow(m, "alpha") < 0 {
		t.Fatalf("the input is not on screen:\n%s", ansi.Strip(m.view))
	}
	typed(m, "-2")
	pressKey(m, "left")
	pressKey(m, "left")
	pressKey(m, "backspace") // removes the a before the cursor
	if got := string(m.tmenu.text); got != "alph-2" {
		t.Fatalf("editing gave %q", got)
	}
	typed(m, "a")
	if got := string(m.tmenu.text); got != "alpha-2" {
		t.Fatalf("inserting at the cursor gave %q", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	pressKey(m, "space")
	typed(m, "界#")
	cmd := pressKey(m, "enter")
	if m.tmenu.open || cmd == nil {
		t.Fatal("Enter did not save and close")
	}
	if len(*calls) != 0 {
		t.Fatal("tmux ran on the event loop")
	}
	run(m, cmd)
	want := "rename-window|-t|$1:" + a.ID + "|--|alpha-2 界##"
	if !reflect.DeepEqual(*calls, []string{want}) {
		t.Fatalf("tmux got %q, want [%q]", *calls, want)
	}
}

func TestRenameEscCancelsAndEmptyOrUnchangedSendNothing(t *testing.T) {
	m, calls := tmenuModel()
	openOn(t, m, "alpha")
	pressKey(m, "r")
	typed(m, "xyz")
	if cmd := pressKey(m, "esc"); cmd != nil || m.tmenu.open {
		t.Fatal("Esc did not cancel the rename")
	}
	if m.named("alpha").Name != "alpha" {
		t.Fatal("the name changed")
	}
	// Unchanged: Enter closes, sends nothing.
	openOn(t, m, "alpha")
	pressKey(m, "r")
	if cmd := pressKey(m, "enter"); cmd != nil || m.tmenu.open {
		t.Fatal("Enter on an unchanged name did not just close")
	}
	// Empty (or blank): Enter does nothing and the input stays.
	openOn(t, m, "alpha")
	pressKey(m, "r")
	for i := 0; i < 8; i++ {
		pressKey(m, "backspace")
	}
	if cmd := pressKey(m, "enter"); cmd != nil || !m.tmenu.open || m.tmenu.mode != tmRename {
		t.Fatal("Enter on an empty name sent or closed")
	}
	typed(m, "  ")
	if cmd := pressKey(m, "enter"); cmd != nil || !m.tmenu.open {
		t.Fatal("Enter on a blank name sent or closed")
	}
	if len(*calls) != 0 {
		t.Fatalf("tmux ran: %v", *calls)
	}
}

func TestRenameInputKeys(t *testing.T) {
	m, _ := tmenuModel()
	openOn(t, m, "alpha")
	pressKey(m, "r")
	press := func(k tea.KeyMsg) { m.Update(k) }
	press(tea.KeyMsg{Type: tea.KeyHome})
	press(tea.KeyMsg{Type: tea.KeyDelete})
	if string(m.tmenu.text) != "lpha" {
		t.Fatalf("Home, Delete: %q", m.tmenu.text)
	}
	press(tea.KeyMsg{Type: tea.KeyEnd})
	press(tea.KeyMsg{Type: tea.KeyCtrlU})
	if len(m.tmenu.text) != 0 || m.tmenu.pos != 0 {
		t.Fatalf("Ctrl+U left %q at %d", m.tmenu.text, m.tmenu.pos)
	}
	typed(m, "abc\x01\x1b") // control characters are not text
	if string(m.tmenu.text) != "abc" {
		t.Fatalf("controls entered the text: %q", m.tmenu.text)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d"), Alt: true})
	if string(m.tmenu.text) != "abc" {
		t.Fatal("an Alt chord typed")
	}
	long := strings.Repeat("é", 300)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(long)})
	if len(m.tmenu.text) != maxRenameRunes {
		t.Fatalf("text is %d runes, want the cap %d", len(m.tmenu.text), maxRenameRunes)
	}
	m.compose() // a name longer than the field still draws, with the cursor in view
	if popupRow(m, "é") < 0 {
		t.Fatal("long input not drawn")
	}
}

// confirmRow is the terminal row of the confirmation's Kill window button (i = 0) or
// Cancel (i = 1): after the question, the name and the warning.
func confirmRow(m *Model, i int) int {
	return m.tmenu.rect.y + 1 + 2 + len(m.tmenu.confirmLines()) + i
}

// Kill: the click asks first, in the same popup; only the confirmation runs it.
func TestKillAsksBeforeKilling(t *testing.T) {
	m, calls := tmenuModel()
	openOn(t, m, "beta")
	lclick(m, m.tmenu.rect.x+3, popupRow(m, "Kill window"))
	if m.tmenu.mode != tmConfirm || len(*calls) != 0 {
		t.Fatalf("choosing Kill window did not ask: %+v calls %v", m.tmenu, *calls)
	}
	view := ansi.Strip(m.view)
	for _, want := range []string{"Kill window?", "“beta”", "programs end"} {
		if !strings.Contains(view, want) {
			t.Fatalf("the question lacks %q:\n%s", want, view)
		}
	}
	// Enter, with the cursor where it starts (Cancel), kills nothing.
	if cmd := pressKey(m, "enter"); cmd != nil || m.tmenu.open || len(*calls) != 0 {
		t.Fatal("a stray Enter confirmed")
	}
	// Each way out: Esc, n, Cancel, a click outside, the other card's title bar.
	for name, out := range map[string]func(){
		"Esc":     func() { pressKey(m, "esc") },
		"n":       func() { pressKey(m, "n") },
		"Cancel":  func() { lclick(m, m.tmenu.rect.x+3, confirmRow(m, 1)) },
		"outside": func() { lclick(m, 90, 25) },
	} {
		openOn(t, m, "beta")
		pressKey(m, "x")
		out()
		if m.tmenu.open || len(*calls) != 0 {
			t.Fatalf("%s: open=%v calls=%v", name, m.tmenu.open, *calls)
		}
	}
	// Each way in: the Kill button by click, and Enter after moving to it with an arrow.
	for name, confirm := range map[string]func() tea.Cmd{
		"click": func() tea.Cmd { return lclick(m, m.tmenu.rect.x+3, confirmRow(m, 0)) },
		"Right": func() tea.Cmd { pressKey(m, "right"); return pressKey(m, "enter") },
		"Enter": func() tea.Cmd { pressKey(m, "up"); return pressKey(m, "enter") },
	} {
		*calls = nil
		b := openOn(t, m, "beta")
		pressKey(m, "x")
		cmd := confirm()
		if m.tmenu.open || cmd == nil || len(*calls) != 0 {
			t.Fatalf("%s: open=%v cmd=%v calls=%v", name, m.tmenu.open, cmd != nil, *calls)
		}
		run(m, cmd)
		if want := []string{"kill-window|-t|$1:" + b.ID}; !reflect.DeepEqual(*calls, want) {
			t.Fatalf("%s: tmux got %q, want %q", name, *calls, want)
		}
	}
}

// The last window of Bob's session: killing it ends the session and so the map. The
// question says so plainly and still defaults to No; it does not forbid the kill.
func TestKillOfTheLastWindowSaysSoAndDefaultsToNo(t *testing.T) {
	for _, last := range []bool{false, true} {
		m, calls := tmenuModel()
		m.sessionWindows = 3
		if last {
			m.sessionWindows = 1
		}
		b := openOn(t, m, "beta")
		pressKey(m, "x")
		view := ansi.Strip(m.view)
		if got := strings.Contains(view, "Last window: ends the session") && strings.Contains(view, "and closes the map."); got != last {
			t.Fatalf("last=%v but the warning shows=%v:\n%s", last, got, view)
		}
		if m.tmenu.cursor != 1 {
			t.Fatal("the cursor does not start on Cancel")
		}
		// No by default: Enter, Esc, n and Cancel keep the window.
		for name, out := range map[string]func(){
			"Enter":  func() { pressKey(m, "enter") },
			"Esc":    func() { pressKey(m, "esc") },
			"n":      func() { pressKey(m, "n") },
			"Cancel": func() { lclick(m, m.tmenu.rect.x+3, confirmRow(m, 1)) },
		} {
			openOn(t, m, "beta")
			pressKey(m, "x")
			out()
			if m.tmenu.open || len(*calls) != 0 {
				t.Fatalf("last=%v %s: open=%v calls=%v", last, name, m.tmenu.open, *calls)
			}
		}
		// Not blocked: the Kill button, by click and by Enter, still kills.
		for name, confirm := range map[string]func() tea.Cmd{
			"click": func() tea.Cmd { return lclick(m, m.tmenu.rect.x+3, confirmRow(m, 0)) },
			"Enter": func() tea.Cmd { pressKey(m, "left"); return pressKey(m, "enter") },
		} {
			*calls = nil
			openOn(t, m, "beta")
			pressKey(m, "x")
			run(m, confirm())
			if want := []string{"kill-window|-t|$1:" + b.ID}; !reflect.DeepEqual(*calls, want) {
				t.Fatalf("last=%v %s: tmux got %q, want %q", last, name, *calls, want)
			}
		}
	}
	// The longer question still fits the narrowest terminal.
	m, _ := tmenuModel()
	m.Width, m.Height, m.sessionWindows = 40, 12, 1
	m.relayout()
	b := m.named("beta")
	for _, p := range [][2]int{{0, 1}, {39, 11}, {20, 6}} {
		m.openTileMenu(b, tmConfirm, p[0], p[1])
		m.markAll()
		m.compose()
		r := m.tmenu.rect
		if r.w == 0 || r.x < 0 || r.y < 1 || r.x+r.w > m.Width || r.y+r.h > m.Height {
			t.Fatalf("at %v: popup %+v off a 40x12 screen", p, r)
		}
		m.closeTileMenu()
	}
}

// The popup keeps every key while it is open: j closes the question (any key but the
// arrows and Enter does) and does not move the selection under it. (The palette opens
// the same popup at the input or the question: cmdpalette_test.go.)
func TestPopupKeepsEveryKeyOverTheMap(t *testing.T) {
	m, calls := tmenuModel()
	m.pick(m.named("beta"))
	m.runAction("kill")
	if !m.tmenu.open || m.tmenu.mode != tmConfirm || m.tmenu.cursor != 1 {
		t.Fatalf("kill: %+v", m.tmenu)
	}
	pressKey(m, "j")
	if m.tmenu.open || m.selected() != m.named("beta") {
		t.Fatal("a key leaked through the popup to the map, or did not close it")
	}
	if len(*calls) != 0 {
		t.Fatalf("tmux ran: %v", *calls)
	}
}

// The popup stays on screen whatever the pointer's cell, at the narrowest terminal.
func TestPopupFitsOnScreen(t *testing.T) {
	m, _ := tmenuModel()
	m.Width, m.Height = 40, 12
	m.relayout()
	b := m.named("beta")
	for _, mode := range []tmenuMode{tmChoose, tmRename, tmConfirm} {
		for _, p := range [][2]int{{0, 1}, {39, 11}, {39, 1}, {0, 11}, {20, 6}} {
			m.openTileMenu(b, mode, p[0], p[1])
			m.markAll()
			m.compose()
			r := m.tmenu.rect
			if r.w == 0 || r.x < 0 || r.y < 1 || r.x+r.w > m.Width || r.y+r.h > m.Height {
				t.Fatalf("mode %d at %v: popup %+v off a %dx%d screen", mode, p, r, m.Width, m.Height)
			}
			m.closeTileMenu()
		}
	}
}

// A window that left while its popup was open closes the popup: nothing is fatal,
// and neither rename nor kill can reach another window.
func TestPopupClosesWhenItsWindowGoes(t *testing.T) {
	m, calls := tmenuModel()
	openOn(t, m, "gamma")
	m.Tiles = m.Tiles[:2]
	m.Selected = -1
	if m.tmenuTile() != nil {
		t.Fatal("the popup still has a card")
	}
	if cmd := pressKey(m, "x"); cmd != nil || m.tmenu.open || m.Err != nil {
		t.Fatalf("a key on a popup whose card is gone: cmd=%v open=%v err=%v", cmd != nil, m.tmenu.open, m.Err)
	}
	if len(*calls) != 0 {
		t.Fatalf("tmux ran: %v", *calls)
	}
}

// The popup is the map's: while it is open no key reaches the table, and it closes
// when Bob's client goes elsewhere.
func TestPopupOwnsTheKeys(t *testing.T) {
	m, _ := tmenuModel()
	openOn(t, m, "alpha")
	for _, k := range []string{"j", "l", "/", "f", "+", "1", "tab", "enter"} {
		pressKey(m, k)
		if m.filter.open || m.zoom() != 1 || m.selected() != m.named("alpha") {
			t.Fatalf("key %q reached the map under the popup", k)
		}
		if !m.tmenu.open {
			openOn(t, m, "alpha")
		}
	}
	m.closeTileMenu()
	openOn(t, m, "alpha")
	if pressKey(m, "ctrl+]"); !m.tmenu.open || m.pal.open {
		t.Fatal("Ctrl+] went on 2026-11-27: it should do nothing under the popup")
	}
	pressKey(m, "esc")
	if m.tmenu.open || m.pal.open {
		t.Fatal("Esc should close the popup and nothing else")
	}
	// The palette's key is text in the rename input, as `:` was.
	openOn(t, m, "alpha")
	pressKey(m, "r")
	if pressKey(m, ">"); m.pal.open || !strings.Contains(string(m.tmenu.text), ">") {
		t.Fatalf("> in the rename input: palette %v, text %q", m.pal.open, string(m.tmenu.text))
	}
}

func TestEscapeFormat(t *testing.T) {
	for in, want := range map[string]string{
		"plain":       "plain",
		"a#b":         "a##b",
		"#{pid}":      "##{pid}",
		"#(rm -rf x)": "##(rm -rf x)",
		"#":           "##",
		"##":          "####",
		"#[fg=red]z":  "#[fg=red]z",
		"##[x":        "##[x",
		"a#b#[c":      "a##b#[c",
		"###":         "######",
		"界#":          "界##",
	} {
		if got := escapeFormat(in); got != want {
			t.Errorf("escapeFormat(%q) = %q, want %q", in, got, want)
		}
	}
}
