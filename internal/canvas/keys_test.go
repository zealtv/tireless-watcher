package canvas

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// send presses a key by the name the keys table uses.
func pressKey(m *Model, name string) tea.Cmd {
	named := map[string]tea.KeyMsg{
		"left": {Type: tea.KeyLeft}, "right": {Type: tea.KeyRight}, "up": {Type: tea.KeyUp}, "down": {Type: tea.KeyDown},
		"shift+left": {Type: tea.KeyShiftLeft}, "shift+right": {Type: tea.KeyShiftRight},
		"shift+up": {Type: tea.KeyShiftUp}, "shift+down": {Type: tea.KeyShiftDown},
		"ctrl+shift+left": {Type: tea.KeyCtrlShiftLeft}, "ctrl+shift+right": {Type: tea.KeyCtrlShiftRight},
		"ctrl+shift+up": {Type: tea.KeyCtrlShiftUp}, "ctrl+shift+down": {Type: tea.KeyCtrlShiftDown},
		"tab": {Type: tea.KeyTab}, "shift+tab": {Type: tea.KeyShiftTab}, "enter": {Type: tea.KeyEnter},
		"esc": {Type: tea.KeyEsc}, "backspace": {Type: tea.KeyBackspace}, "space": {Type: tea.KeySpace, Runes: []rune{' '}},
		"ctrl+]": {Type: tea.KeyCtrlCloseBracket},
	}
	k, ok := named[name]
	if !ok {
		k = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)}
	}
	_, cmd := m.Update(k)
	return cmd
}

func typed(m *Model, text string) {
	for _, r := range text {
		pressKey(m, string(r))
	}
}

// keyModel is a map of cards at the given world rectangles {x, y, w, h}, named
// A, B, C… with window indexes 1, 2, 3…, in a 100x30 terminal at 100%, nothing
// selected. Entering a card records it in *entered instead of calling tmux.
func keyModel(rects ...[4]int) (m *Model, entered *[]string) {
	m = &Model{Width: 100, Height: 30, Dirty: true, Selected: -1}
	now := time.Unix(1000, 0)
	m.clock = func() time.Time { return now }
	entered = &[]string{}
	m.onEnter = func(t *Tile) { *entered = append(*entered, t.Name) }
	for i, r := range rects {
		name := string(rune('A' + i))
		m.Tiles = append(m.Tiles, &Tile{
			ID: "@" + string(rune('1'+i)), Name: name, WindowIndex: i + 1,
			Win:    Size{100, 30},
			Panes:  []Pane{{ID: "%" + string(rune('1'+i)), Width: 100, Height: 30, Active: true, Command: "zsh"}},
			Layout: TileLayout{Geometry: Geometry{Point{r[0], r[1]}, Size{r[2], r[3]}}, Z: m.raiseZ()},
		})
	}
	m.compose()
	return m, entered
}

func (m *Model) named(name string) *Tile {
	for _, t := range m.Tiles {
		if t.Name == name {
			return t
		}
	}
	return nil
}

func selName(m *Model) string {
	if t := m.selected(); t != nil {
		return t.Name
	}
	return ""
}

// The same moves by arrow and by hjkl, on layouts that are not grids: unequal sizes,
// a stray card, a tall one, and cards whose centres line up only roughly.
func TestSpatialSelectionOnIrregularLayouts(t *testing.T) {
	layouts := map[string]struct {
		rects [][4]int
		moves []struct{ from, key, to string }
	}{
		"grid with a wide card below": {
			// A B C on top, D wide under B.
			rects: [][4]int{{0, 0, 30, 8}, {40, 0, 30, 8}, {80, 0, 30, 8}, {30, 20, 50, 8}},
			moves: []struct{ from, key, to string }{
				{"A", "right", "B"}, {"B", "right", "C"}, {"C", "left", "B"}, {"B", "left", "A"},
				{"B", "down", "D"}, {"D", "up", "B"},
				{"A", "down", "D"}, {"C", "down", "D"}, // diagonal, but the only card below
				{"A", "left", "A"}, {"A", "up", "A"}, {"D", "down", "D"}, // edges stay put
			},
		},
		"a near card off to the side loses to a far one straight ahead": {
			// From A: B is near but well off the axis, C is far and level with A.
			rects: [][4]int{{0, 20, 20, 6}, {26, -20, 20, 6}, {120, 20, 20, 6}},
			moves: []struct{ from, key, to string }{{"A", "right", "C"}},
		},
		"nothing in the cone: the nearest card ahead still wins": {
			// B lies right of A but far above it, outside the 45° cone.
			rects: [][4]int{{0, 40, 20, 6}, {30, 0, 20, 6}},
			moves: []struct{ from, key, to string }{{"A", "right", "B"}, {"A", "up", "B"}, {"B", "down", "A"}, {"B", "left", "A"}},
		},
		"tall card beside stacked cards and a stray": {
			rects: [][4]int{{0, 0, 20, 30}, {30, 0, 20, 6}, {30, 12, 20, 6}, {30, 24, 20, 6}, {300, 5, 20, 6}},
			moves: []struct{ from, key, to string }{
				{"A", "right", "C"}, // the tall card's centre is level with the middle one
				{"C", "left", "A"}, {"B", "left", "A"}, {"D", "left", "A"},
				{"B", "down", "C"}, {"C", "down", "D"}, {"D", "up", "C"}, {"C", "up", "B"},
				{"D", "right", "E"}, {"E", "left", "B"}, // the stray is level with B, not C
			},
		},
		"cards overlapping and at negative positions": {
			rects: [][4]int{{-60, -10, 30, 8}, {-50, -4, 30, 8}, {10, 0, 30, 8}},
			moves: []struct{ from, key, to string }{
				{"A", "right", "B"}, {"B", "right", "C"}, {"C", "left", "B"}, {"B", "left", "A"}, {"B", "up", "A"}, {"A", "down", "B"},
			},
		},
	}
	hjkl := map[string]string{"left": "h", "down": "j", "up": "k", "right": "l"}
	for name, l := range layouts {
		t.Run(name, func(t *testing.T) {
			for _, mv := range l.moves {
				for _, key := range []string{mv.key, hjkl[mv.key]} {
					m, _ := keyModel(l.rects...)
					m.pick(m.named(mv.from))
					pressKey(m, key)
					if got := selName(m); got != mv.to {
						t.Errorf("%s from %s: selected %s, want %s", key, mv.from, got, mv.to)
					}
				}
			}
		})
	}
}

// With nothing selected, the first arrow lands on the card nearest the middle of
// the view, and a card on screen beats a nearer one that is off it.
func TestFirstMoveSelectsNearestTheMiddleOfTheView(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 20, 6}, [4]int{40, 10, 20, 6}, [4]int{90, 0, 20, 6})
	pressKey(m, "right")
	if got := selName(m); got != "B" {
		t.Fatalf("selected %q, want B (the middle of the view is x=50, y=14)", got)
	}
	// Panned far away from every card: the nearest is still chosen.
	m, _ = keyModel([4]int{0, 0, 20, 6}, [4]int{40, 10, 20, 6}, [4]int{90, 0, 20, 6})
	m.Viewport.Position = FPoint{1000, 0}
	pressKey(m, "j")
	if got := selName(m); got != "C" {
		t.Fatalf("selected %q, want C, the nearest to a view panned away", got)
	}
}

// assertCentred fails unless the card's frame sits at the middle of the canvas.
func assertCentred(t *testing.T, m *Model, name string) {
	t.Helper()
	c := m.named(name)
	cw, ch := m.canvasSize()
	f := c.frameSize()
	if wx, wy := (cw-f.Width)/2, (ch-f.Height)/2; c.at.X != wx || c.at.Y != wy {
		t.Fatalf("%s at %v (frame %v), want its frame centred at (%d, %d) on the %dx%d canvas", name, c.at, f, wx, wy, cw, ch)
	}
}

// The jumping keys pan the view to centre the card they select, never zoom, and
// never move a card in the world: digits, Tab, Shift+Tab, n and p.
func TestKeySelectionCentresTheCard(t *testing.T) {
	rects := [][4]int{{2, 2, 30, 8}, {250, 2, 30, 8}, {-180, 20, 30, 8}, {40, 90, 30, 8}, {50, 2, 30, 8}}
	for _, z := range []float64{0.5, 1, 2} {
		for name, steps := range map[string][]struct{ key, want string }{
			"digit":     {{"2", "B"}, {"3", "C"}, {"4", "D"}, {"1", "A"}},
			"tab":       {{"tab", "A"}, {"tab", "B"}, {"tab", "C"}, {"shift+tab", "B"}},
			"n and p":   {{"n", "A"}, {"n", "B"}, {"n", "C"}, {"p", "B"}},
			"p wraps":   {{"p", "E"}, {"p", "D"}},
			"n at last": {{"5", "E"}, {"n", "A"}},
		} {
			t.Run(name, func(t *testing.T) {
				m, _ := keyModel(rects...)
				m.Viewport.Zoom = z
				m.relayout()
				for _, st := range steps {
					pressKey(m, st.key)
					if got := selName(m); got != st.want {
						t.Fatalf("zoom %v, %q selected %q, want %q", z, st.key, got, st.want)
					}
					assertCentred(t, m, st.want)
					if m.zoom() != z {
						t.Fatalf("zoom %v, %q changed the zoom to %v", z, st.key, m.zoom())
					}
				}
				for i, r := range rects {
					if got := m.Tiles[i].Layout.Geometry.Position; got != (Point{r[0], r[1]}) {
						t.Fatalf("card %d moved in the world to %v", i, got)
					}
				}
			})
		}
	}
}

// The arrows and hjkl pan only by the least that shows the card whole: a step to a
// card already on screen leaves the view alone, a step to one off screen brings it
// just inside the edge, and zoom never changes (Bob, 2026-11-23, back from centring).
func TestArrowSelectionRevealsWithoutCentring(t *testing.T) {
	rects := [][4]int{{2, 2, 30, 8}, {40, 2, 30, 8}, {250, 2, 30, 8}}
	for _, keys := range [][2]string{{"right", "left"}, {"l", "h"}} {
		m, _ := keyModel(rects...)
		m.selectAndRaise(m.named("A")) // as a click does: no pan
		before := m.Viewport
		pressKey(m, keys[0])
		if got := selName(m); got != "B" {
			t.Fatalf("%s selected %q, want B", keys[0], got)
		}
		if m.Viewport != before {
			t.Fatalf("%s to B, already on screen, moved the view from %v to %v", keys[0], before, m.Viewport)
		}
		pressKey(m, keys[0])
		if got := selName(m); got != "C" {
			t.Fatalf("%s selected %q, want C", keys[0], got)
		}
		c := m.named("C")
		cw, _ := m.canvasSize()
		if want := cw - c.frameSize().Width; c.at.X != want {
			t.Fatalf("%s to C put it at x=%d, want x=%d (just inside the right edge)", keys[0], c.at.X, want)
		}
		pressKey(m, keys[1])
		if b := m.named("B"); selName(m) != "B" || b.at.X != 0 {
			t.Fatalf("%s back selected %q with B at x=%d, want B just inside the left edge", keys[1], selName(m), b.at.X)
		}
		if m.zoom() != 1 {
			t.Fatalf("arrows changed the zoom to %v", m.zoom())
		}
	}
}

// n and p do what Tab and Shift+Tab do, from any start, including nothing selected.
func TestNAndPCycleAsTabDoes(t *testing.T) {
	rects := [][4]int{{40, 2, 30, 8}, {0, 0, 30, 8}, {80, 3, 30, 8}, {50, 30, 30, 8}}
	for _, pair := range [][2]string{{"tab", "n"}, {"shift+tab", "p"}} {
		a, _ := keyModel(rects...)
		b, _ := keyModel(rects...)
		for i := 0; i < 6; i++ {
			pressKey(a, pair[0])
			pressKey(b, pair[1])
			if selName(a) != selName(b) || a.Viewport != b.Viewport {
				t.Fatalf("step %d: %s selected %q at %v, %s selected %q at %v", i, pair[0], selName(a), a.Viewport, pair[1], selName(b), b.Viewport)
			}
		}
	}
}

// A mouse selection still does not pan: only keys centre.
func TestMouseSelectionDoesNotPan(t *testing.T) {
	m, _ := keyModel([4]int{2, 2, 30, 8}, [4]int{250, 2, 30, 8})
	m.selectAndRaise(m.named("A"))
	if m.Viewport.Position != (FPoint{}) {
		t.Fatalf("selecting by mouse's path moved the view to %v", m.Viewport.Position)
	}
}

// A card bigger than the canvas is centred like any other (its middle at the middle
// of the view), and selecting it again leaves the view alone.
func TestCentreOfACardLargerThanTheCanvas(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 20, 6}, [4]int{300, 200, 250, 80})
	pressKey(m, "2")
	assertCentred(t, m, "B")
	before := m.Viewport
	pressKey(m, "2")
	if m.Viewport != before {
		t.Fatal("selecting it again moved the view")
	}
}

// Enter enters the selected card at once, with no wait for tmux's double-click timer
// (a key is no double-click), and does nothing with no selection.
func TestEnterEntersSelectedAtOnce(t *testing.T) {
	m, entered := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8})
	if m.entryDelay != 0 {
		t.Fatal("setup: the entry delay is not the default")
	}
	pressKey(m, "enter")
	if len(*entered) != 0 {
		t.Fatalf("Enter with nothing selected entered %v", *entered)
	}
	pressKey(m, "right")
	pressKey(m, "l")
	cmd := pressKey(m, "enter")
	if len(*entered) != 1 || (*entered)[0] != "B" || cmd != nil && m.entering != nil {
		t.Fatalf("entered %v, entering %v", *entered, m.entering != nil)
	}
}

// Tab and Shift+Tab walk the windows in the sidebar's order (here a flat list, so window
// index order), wherever the cards lie on the canvas, and wrap. The tree and the folds are
// in step_order_test.go.
func TestTabWalksSidebarOrder(t *testing.T) {
	// Row 1: B (nudged up), A, C (nudged down a little); row 2: E, D: reading order B A C E D.
	m, _ := keyModel([4]int{40, 2, 30, 8}, [4]int{0, 0, 30, 8}, [4]int{80, 3, 30, 8}, [4]int{50, 30, 30, 8}, [4]int{0, 31, 30, 8})
	want := []string{"A", "B", "C", "D", "E", "A"}
	var got []string
	for range want {
		pressKey(m, "tab")
		got = append(got, selName(m))
	}
	if strings.Join(got, "") != strings.Join(want, "") {
		t.Fatalf("Tab visited %v, want %v", got, want)
	}
	pressKey(m, "shift+tab")
	pressKey(m, "shift+tab")
	if selName(m) != "D" {
		t.Fatalf("Shift+Tab twice from A: %s, want D (A wraps back to E, then D)", selName(m))
	}
	m.deselect()
	pressKey(m, "shift+tab")
	if selName(m) != "E" {
		t.Fatalf("Shift+Tab with nothing selected: %s, want the last window, E", selName(m))
	}
}

// 1–9 select the card with that tmux window index and nothing more; Enter enters.
func TestDigitsSelectByWindowIndex(t *testing.T) {
	m, entered := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8}, [4]int{80, 0, 30, 8})
	m.Tiles[0].WindowIndex, m.Tiles[1].WindowIndex, m.Tiles[2].WindowIndex = 3, 1, 7 // base-index 1, with gaps
	pressKey(m, "1")
	if selName(m) != "B" {
		t.Fatalf("1 selected %q, want B (window index 1)", selName(m))
	}
	pressKey(m, "7")
	if selName(m) != "C" || len(*entered) != 0 {
		t.Fatalf("7 selected %q, entered %v", selName(m), *entered)
	}
	pressKey(m, "9") // no window 9
	pressKey(m, "2")
	if selName(m) != "C" {
		t.Fatalf("a missing index changed the selection to %q", selName(m))
	}
	pressKey(m, "enter")
	if len(*entered) != 1 || (*entered)[0] != "C" {
		t.Fatalf("entered %v", *entered)
	}
}

// The zoom, fit, pan, frame and clear keys do what the bar and the mouse do.
func TestViewKeys(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	pressKey(m, "+")
	if m.zoom() <= 1 {
		t.Fatalf("+ left the zoom at %v", m.zoom())
	}
	pressKey(m, "0")
	if m.zoom() != 1 {
		t.Fatalf("0 left the zoom at %v", m.zoom())
	}
	pressKey(m, "=") // + without Shift
	if m.zoom() <= 1 {
		t.Fatalf("= left the zoom at %v", m.zoom())
	}
	pressKey(m, "0")
	pressKey(m, "-")
	if m.zoom() >= 1 {
		t.Fatalf("- left the zoom at %v", m.zoom())
	}
	pressKey(m, "f")
	fit := m.Viewport
	m.Viewport = Viewport{Position: FPoint{500, 500}, Zoom: 3}
	pressKey(m, "f")
	if m.Viewport != fit {
		t.Fatalf("f gave %v, the bar's Fit gave %v", m.Viewport, fit)
	}

	m.Viewport = Viewport{Zoom: 1}
	for key, want := range map[string]FPoint{
		// Fine: a twelfth of the canvas height, twice that in columns.
		"shift+right": {4, 0}, "L": {4, 0}, "shift+left": {-4, 0}, "H": {-4, 0},
		"shift+down": {0, 2}, "J": {0, 2}, "shift+up": {0, -2}, "K": {0, -2},
		// Coarse: a quarter of the canvas.
		"ctrl+shift+right": {25, 0}, "ctrl+shift+left": {-25, 0}, "ctrl+shift+down": {0, 7}, "ctrl+shift+up": {0, -7},
	} {
		m.Viewport = Viewport{Zoom: 1}
		pressKey(m, key)
		if m.Viewport.Position != want {
			t.Errorf("%s: the view went to %v, want %v", key, m.Viewport.Position, want)
		}
	}

	// Space fills the canvas with the selected card: centred, at the largest zoom
	// that fits, with no 100% cap (fill-fit-focus).
	m.Viewport = Viewport{Zoom: 0.25}
	pressKey(m, "space")
	if m.Viewport.Zoom != 0.25 {
		t.Fatal("Space with nothing selected changed the view")
	}
	m.pick(m.named("B"))
	m.Viewport = Viewport{Position: FPoint{-300, 400}, Zoom: 0.25}
	pressKey(m, "space")
	b := m.named("B")
	if m.zoom() <= 1 {
		t.Fatalf("Space left zoom %v for a small card, want past 100%%", m.zoom())
	}
	cw, ch := m.canvasSize()
	f := b.frameSize()
	if abs(b.at.X+f.Width/2-cw/2) > 1 || abs(b.at.Y+f.Height/2-ch/2) > 1 {
		t.Fatalf("Space left the card at %v (size %v) off the middle of %dx%d", b.at, f, cw, ch)
	}

	pressKey(m, "esc")
	if m.selected() != nil {
		t.Fatal("Esc left the card selected")
	}
	if m.Err != nil {
		t.Fatal("Esc stopped the map")
	}
}

// A far card (zoomed out) can be reached, and Space brings it to a readable size.
func TestFrameBringsAFarCardToMid(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{200, 100, 30, 8})
	m.Viewport.Zoom = 0.2
	m.relayout()
	if !m.named("B").far {
		t.Fatal("setup: B is not far at 20%")
	}
	pressKey(m, "2")
	pressKey(m, "space")
	if b := m.named("B"); b.far || m.zoom() < 1 {
		t.Fatalf("after Space: far %v zoom %v", b.far, m.zoom())
	}
}

// Keys redraw at once, like a gesture, rather than at the next heartbeat.
func TestKeysRedrawAtOnce(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8})
	before := m.view
	pressKey(m, "right")
	if m.view == before {
		t.Fatal("the selection by key did not reach the screen")
	}
	if !strings.Contains(ansi.Strip(m.view), "╔") {
		t.Fatal("the selected card is not drawn selected")
	}
}

// A key that moves the camera or the selection saves the layout soon after, like the
// wheel does (the layout store is absent in this model, so look at the schedule).
func TestKeysScheduleASave(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8})
	if cmd := pressKey(m, "shift+right"); cmd == nil || m.wheelSaveAt.IsZero() {
		t.Fatalf("a pan key scheduled no save (cmd %v, at %v)", cmd != nil, m.wheelSaveAt)
	}
	m.wheelSaveAt = time.Time{}
	if cmd := pressKey(m, "right"); cmd == nil || m.wheelSaveAt.IsZero() {
		t.Fatal("a selection key scheduled no save")
	}
	m.wheelSaveAt = time.Time{}
	if cmd := pressKey(m, "x"); cmd != nil || !m.wheelSaveAt.IsZero() {
		t.Fatal("a key that did nothing scheduled a save")
	}
}

// Keys act only in map mode. While the palette is open it keeps its own keys, with the
// map's untouched; while help is open any key only closes it; while Bob is away they
// are dropped.
func TestKeysActOnlyInMapMode(t *testing.T) {
	t.Run("palette", func(t *testing.T) {
		m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8})
		m.pick(m.named("A"))
		pressKey(m, ">")
		if !m.pal.open {
			t.Fatal("> did not open the palette")
		}
		view := m.Viewport
		for _, k := range []string{"l", "right", "tab", "2", "/", "+", "f", "space", "H"} {
			pressKey(m, k)
		}
		if selName(m) != "A" || m.Viewport != view || m.filter.open {
			t.Fatalf("map keys leaked through the open palette: selected %q view %v filter %v", selName(m), m.Viewport, m.filter.open)
		}
		if got := m.pal.edit.String(); !strings.HasPrefix(got, "l") {
			t.Fatalf("the palette took %q, want the typed keys as text", got)
		}
		pressKey(m, "esc")
		if m.pal.open {
			t.Fatal("Esc did not close the palette")
		}
		if selName(m) != "A" {
			t.Fatal("closing the palette cleared the selection")
		}
		pressKey(m, "l")
		if selName(m) != "B" {
			t.Fatalf("after the palette closed, l selected %q", selName(m))
		}
	})
	t.Run("help", func(t *testing.T) {
		m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8})
		m.helpOpen = true
		pressKey(m, "l")
		if m.helpOpen || m.selected() != nil {
			t.Fatalf("a key with help open: help %v selected %q", m.helpOpen, selName(m))
		}
	})
	t.Run("away", func(t *testing.T) {
		m, entered := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8})
		m.Away = true
		// The look at where his client is (it runs at each key while away) finds nothing new,
		// so the map still believes him away; without this the model has no tmux to ask and
		// the keys below would end it instead of being dropped.
		m.readOnce = func() error { return nil }
		for _, k := range []string{"l", "tab", "1", "/", "enter", "+"} {
			pressKey(m, k)
		}
		if m.selected() != nil || m.filter.open || len(*entered) != 0 || m.zoom() != 1 {
			t.Fatal("a key acted while the map was not on screen")
		}
		// `>` is the one key let through, as Ctrl+] was: the palette's exits work at the first
		// key after he returns, before the map has noticed (review L2).
		if pressKey(m, ">"); !m.pal.open {
			t.Fatal("> did not open the palette while the map believed Bob away")
		}
	})
	t.Run("a pasted key is no key", func(t *testing.T) {
		m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8})
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l"), Paste: true})
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l"), Alt: true})
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlQ})
		if m.selected() != nil {
			t.Fatal("a paste or an Alt chord acted as a key")
		}
	})
}

// Held arrow keys must not queue many select-window processes: one runs, the newest
// waits, and the last card selected is the last tmux hears of.
func TestHeldArrowCoalescesSelectWindow(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8}, [4]int{80, 0, 30, 8})
	m.HostSession = "$9"
	m.Context.Session = "$0"
	if cmd := pressKey(m, "right"); cmd == nil { // the first move runs a select-window
		t.Fatal("the first selection ran nothing")
	}
	if !m.selectBusy || m.selectPending != "" {
		t.Fatalf("busy %v pending %q", m.selectBusy, m.selectPending)
	}
	pressKey(m, "right") // while it runs: wait
	pressKey(m, "right")
	if got := selName(m); got != "C" {
		t.Fatalf("selected %q", got)
	}
	if m.selectPending != "@3" {
		t.Fatalf("pending %q, want only the newest (@3)", m.selectPending)
	}
	_, cmd := m.Update(selectDone{})
	if cmd == nil || m.selectPending != "" || !m.selectBusy {
		t.Fatalf("the waiting select-window did not run when the first finished: cmd %v pending %q busy %v", cmd != nil, m.selectPending, m.selectBusy)
	}
	_, cmd = m.Update(selectDone{})
	if cmd != nil || m.selectBusy {
		t.Fatal("a select-window ran with nothing waiting")
	}
}

// --- the / filter -------------------------------------------------------------------

func filterModel() (*Model, *[]string) {
	m, entered := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8}, [4]int{80, 0, 30, 8}, [4]int{0, 20, 30, 8})
	m.Tiles[0].Name, m.Tiles[1].Name, m.Tiles[2].Name, m.Tiles[3].Name = "api-server", "web", "docs", "api-tests"
	m.Tiles[2].Panes = []Pane{{ID: "%3", Command: "claude", Repo: "notes", Branch: "main", Title: "writing"}}
	m.markAll()
	m.compose()
	return m, entered
}

// dimmed lists the cards drawn dim: those the rule dims, but never the selected one
// (chromeFor).
func dimmed(m *Model) string {
	var out []string
	for _, t := range m.Tiles {
		if m.dims(t) && t != m.selected() {
			out = append(out, t.Name)
		}
	}
	return strings.Join(out, ",")
}

func TestFilterDimsNonMatchesAndEnterEntersTheFirst(t *testing.T) {
	m, entered := filterModel()
	m.pick(m.named("web"))
	pressKey(m, "/")
	if !m.filter.open {
		t.Fatal("/ did not open the filter")
	}
	if got := ansi.Strip(m.view); !strings.Contains(got, "/▏") {
		t.Fatalf("no input in the bar:\n%s", strings.SplitN(got, "\n", 2)[0])
	}
	typed(m, "api")
	if got := dimmed(m); got != "docs" { // web is selected, and a selected card is never drawn dim
		t.Fatalf("dimmed %q, want docs", got)
	}
	if !m.named("api-server").first || m.named("api-tests").first {
		t.Fatal("the first match is not marked")
	}
	bar := strings.SplitN(ansi.Strip(m.view), "\n", 2)[0]
	if !strings.Contains(bar, "/api▏") || !strings.Contains(bar, "2 of 4") {
		t.Fatalf("bar %q lacks the input or the count", bar)
	}
	if !strings.Contains(ansi.Strip(m.view), "↵ @1") {
		t.Fatal("the first match's title lacks the ↵ mark")
	}
	// Digits and letters go to the input, not to the keys table.
	typed(m, "-s")
	if m.filter.text != "api-s" || selName(m) != "web" {
		t.Fatalf("text %q selected %q", m.filter.text, selName(m))
	}
	if got := dimmed(m); got != "docs,api-tests" {
		t.Fatalf("dimmed %q", got)
	}
	pressKey(m, "backspace")
	pressKey(m, "backspace")
	if m.filter.text != "api" || dimmed(m) != "docs" {
		t.Fatalf("after backspace: %q, dimmed %q", m.filter.text, dimmed(m))
	}
	pressKey(m, "enter")
	if len(*entered) != 1 || (*entered)[0] != "api-server" {
		t.Fatalf("entered %v, want the first match, api-server", *entered)
	}
	if m.filter.open || m.filter.text != "" {
		t.Fatal("entering left the filter behind")
	}
	for _, t2 := range m.Tiles {
		if t2.first {
			t.Fatalf("%s still marked", t2.Name)
		}
	}
}

// The filter reads what a card shows: window name, index, and each pane's command,
// title, repository and branch; all words must match, in any case.
func TestFilterMatchesWhatTheCardShows(t *testing.T) {
	cases := map[string]string{
		"WEB":          "api-server,docs,api-tests",     // by name, any case
		"claude":       "api-server,web,api-tests",      // a pane's command
		"notes main":   "api-server,web,api-tests",      // repository and branch, both words
		"notes dev":    "api-server,web,docs,api-tests", // one word missing
		"writing":      "api-server,web,api-tests",      // the pane's title
		"zsh api":      "web,docs",                      // command and name
		"2":            "api-server,docs,api-tests",     // window index 2 is web
		"nothing here": "api-server,web,docs,api-tests",
		"   ":          "", // blank text matches everything
	}
	for text, want := range cases {
		m, _ := filterModel()
		pressKey(m, "/")
		for i, word := range strings.Split(text, " ") {
			if i > 0 {
				pressKey(m, "space")
			}
			typed(m, word)
		}
		if got := dimmed(m); got != want {
			t.Errorf("%q dims %q, want %q", text, got, want)
		}
	}
}

func TestFilterEscClearsEverythingAndKeepsTheSelection(t *testing.T) {
	m, entered := filterModel()
	m.pick(m.named("web"))
	pressKey(m, "/")
	typed(m, "api")
	pressKey(m, "esc")
	// With the filter gone, the old rule returns: the selected card stands out.
	if m.filter.open || m.filter.text != "" || dimmed(m) != "api-server,docs,api-tests" {
		t.Fatalf("Esc left the filter: open %v text %q dimmed %q", m.filter.open, m.filter.text, dimmed(m))
	}
	if selName(m) != "web" || len(*entered) != 0 {
		t.Fatalf("Esc changed the selection to %q or entered %v", selName(m), *entered)
	}
	for _, c := range m.Tiles {
		if c.first {
			t.Fatalf("%s still marked first", c.Name)
		}
	}
	// A second Esc, with the filter closed, clears the selection.
	pressKey(m, "esc")
	if m.selected() != nil {
		t.Fatal("a second Esc left the selection")
	}
}

func TestFilterWithNoMatchOrNoTextDoesNotEnter(t *testing.T) {
	m, entered := filterModel()
	pressKey(m, "/")
	pressKey(m, "enter") // no text
	if len(*entered) != 0 || m.filter.open {
		t.Fatalf("Enter on an empty input: entered %v open %v", *entered, m.filter.open)
	}
	pressKey(m, "/")
	typed(m, "zzz")
	if got := dimmed(m); got != "api-server,web,docs,api-tests" {
		t.Fatalf("no match should dim all: %q", got)
	}
	pressKey(m, "enter")
	if len(*entered) != 0 || m.filter.open {
		t.Fatalf("Enter with no match: entered %v open %v", *entered, m.filter.open)
	}
}

// The first match is the first in reading order, whatever order tmux numbers the windows.
func TestFilterFirstMatchFollowsReadingOrder(t *testing.T) {
	m, entered := filterModel()
	m.Tiles[3].WindowIndex, m.Tiles[0].WindowIndex = 1, 9
	pressKey(m, "/")
	typed(m, "api")
	pressKey(m, "enter")
	if len(*entered) != 1 || (*entered)[0] != "api-server" {
		t.Fatalf("entered %v, want api-server (top row, left)", *entered)
	}
}

// The filter pans to show the first match, and a card that changes under it
// (a rename seen by the next read of tmux) joins or leaves the matches.
func TestFilterFollowsTheFirstMatchAndFreshReads(t *testing.T) {
	m, _ := filterModel()
	far := m.named("api-tests")
	far.Layout.Geometry.Position = Point{500, 90}
	m.relayout()
	pressKey(m, "/")
	typed(m, "tests")
	if !m.visible(far) {
		t.Fatalf("the first match is off screen at %v", far.at)
	}
	web := m.named("web")
	web.Name = "tests-web"
	m.markFirst()
	// tests-web (top row) now precedes api-tests in reading order.
	if !web.first || far.first {
		t.Fatalf("after a rename the mark is on web %v, api-tests %v", web.first, far.first)
	}
}

// The palette does not open from inside the filter: `>` is text there (Bob, decision 34: `/`
// stays a separate filter from the palette; the key was `:` until 2026-11-27, and a colon is
// text still), and Ctrl+], which opened it from the filter, went on 2026-11-27 ("Remove
// everywhere"). Esc clears the filter, and then `>` opens the palette.
func TestFilterAndPaletteCoexist(t *testing.T) {
	m, _ := filterModel()
	pressKey(m, "/")
	typed(m, ">")
	typed(m, ":")
	if m.pal.open || m.filter.text != ">:" {
		t.Fatalf("a > or : in the filter opened the palette %v, text %q", m.pal.open, m.filter.text)
	}
	pressKey(m, "backspace")
	pressKey(m, "backspace")
	typed(m, "api")
	pressKey(m, "ctrl+]")
	if m.pal.open || m.filter.text != "api" {
		t.Fatalf("Ctrl+] in the filter: palette %v text %q", m.pal.open, m.filter.text)
	}
	typed(m, "-")
	if m.filter.text != "api-" {
		t.Fatalf("typing after Ctrl+]: %q", m.filter.text)
	}
	pressKey(m, "esc")
	if m.filter.open {
		t.Fatal("Esc did not clear the filter")
	}
	if pressKey(m, ">"); !m.pal.open {
		t.Fatal("> did not open the palette once the filter was cleared")
	}
}

// Text from a paste goes into the input (control characters dropped), is capped, and
// a key chord (Alt) does not type.
func TestFilterInputIsSanitised(t *testing.T) {
	m, _ := filterModel()
	pressKey(m, "/")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a\x1b[31mp\ti\n"), Paste: true})
	if m.filter.text != "a[31mpi" {
		t.Fatalf("pasted text became %q", m.filter.text)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("z"), Alt: true})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Repeat("y", 100))})
	if n := len([]rune(m.filter.text)); n != maxFilterRunes {
		t.Fatalf("input holds %d runes, want the cap %d", n, maxFilterRunes)
	}
	if strings.Contains(m.filter.text, "z") {
		t.Fatal("an Alt chord typed")
	}
}

// A space types into the input, and a leading one does not hide the matches.
func TestFilterSpace(t *testing.T) {
	m, _ := filterModel()
	pressKey(m, "/")
	typed(m, "api")
	pressKey(m, "space")
	typed(m, "tests")
	if m.filter.text != "api tests" || dimmed(m) != "api-server,web,docs" {
		t.Fatalf("text %q dimmed %q", m.filter.text, dimmed(m))
	}
}
