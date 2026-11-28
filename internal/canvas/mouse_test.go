package canvas

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// A model with three tiles and no tmux behind it. Terminal row 0 is the top
// bar; a tile at world (x, y) has its top-left border at terminal (x, y+1),
// its title bar one row below that, and its content two rows below that.
//
//	A: world (2, 1)  content 30x8   -> border x 2..33, rows 2..12
//	B: world (20, 4) content 30x8   -> overlaps A, drawn above it
//	C: world (60, 1) content 20x6
func mouseModel() (*Model, *time.Time) {
	now := time.Unix(1000, 0)
	m := &Model{Width: 100, Height: 30, Dirty: true, Selected: -1}
	m.clock = func() time.Time { return now }
	m.entryDelay = -1 // tests enter at once; TestDoubleClickEntryWaitsForTmuxsTimer covers the wait
	for i, g := range []Geometry{
		{Point{2, 1}, Size{30, 8}},
		{Point{20, 4}, Size{30, 8}},
		{Point{60, 1}, Size{20, 6}},
	} {
		m.Tiles = append(m.Tiles, &Tile{ID: "@" + string(rune('1'+i)), Name: "t", Win: Size{100, 30}, Panes: []Pane{{ID: "%" + string(rune('1'+i)), Width: 100, Height: 30, Active: true, Command: "zsh"}}, Layout: TileLayout{Geometry: g, Z: m.raiseZ()}})
	}
	m.compose()
	return m, &now
}

func ev(action tea.MouseAction, button tea.MouseButton, x, y int) tea.MouseMsg {
	return tea.MouseMsg{X: x, Y: y, Action: action, Button: button}
}
func press(m *Model, x, y int)   { m.Update(ev(tea.MouseActionPress, tea.MouseButtonLeft, x, y)) }
func motion(m *Model, x, y int)  { m.Update(ev(tea.MouseActionMotion, tea.MouseButtonLeft, x, y)) }
func release(m *Model, x, y int) { m.Update(ev(tea.MouseActionRelease, tea.MouseButtonLeft, x, y)) }

func TestHitTestFollowsDrawingOrder(t *testing.T) {
	m, _ := mouseModel()
	a, b, c := m.Tiles[0], m.Tiles[1], m.Tiles[2]
	cases := []struct {
		x, y   int
		tile   *Tile
		region region
	}{
		{5, 3, a, onTitle},       // A's title bar, clear of B
		{5, 5, a, onContent},     // A's content (A content starts at terminal (3, 4))
		{25, 6, b, onTitle},      // B's title bar, above A's content where they overlap
		{22, 8, b, onContent},    // overlap: B is drawn later, so B gets it
		{1, 5, nil, onNothing},   // empty canvas
		{20, 8, b, onBorder},     // B's left border
		{51, 15, b, onCorner},    // B's bottom-right corner
		{50, 15, b, onCorner},    // the border cell left of it
		{51, 14, b, onCorner},    // and the one above it
		{49, 15, b, onBorder},    // two cells along: plain border
		{61, 3, c, onTitle},      // C
		{99, 29, nil, onNothing}, // far corner
	}
	_ = a
	for _, k := range cases {
		h := m.hitTest(k.x, k.y)
		if h.tile != k.tile || h.region != k.region {
			t.Errorf("hit(%d,%d) = tile %v region %d; want tile %v region %d", k.x, k.y, tid(h.tile), h.region, tid(k.tile), k.region)
		}
	}
	// Raising A puts it above B in the overlap.
	m.selectAndRaise(a)
	if h := m.hitTest(22, 8); h.tile != a {
		t.Fatalf("raised tile did not win the overlap: got %v", tid(h.tile))
	}
	if m.Selected != 0 {
		t.Fatalf("raise did not select: %d", m.Selected)
	}
	if m.Tiles[0] != a || m.Tiles[1] != b {
		t.Fatal("raising reordered Tiles, in discovery order")
	}
}
func tid(t *Tile) string {
	if t == nil {
		return "none"
	}
	return t.ID
}

func TestTitleDragMovesTileAndRaises(t *testing.T) {
	m, _ := mouseModel()
	a := m.Tiles[0]
	press(m, 5, 3) // A's title bar
	if m.Selected != 0 || a.Layout.Z <= m.Tiles[1].Layout.Z {
		t.Fatalf("press did not select and raise (selected %d)", m.Selected)
	}
	motion(m, 12, 6)
	motion(m, 25, 9)
	release(m, 25, 9)
	if got := a.Layout.Geometry.Position; got != (Point{2 + 20, 1 + 6}) {
		t.Fatalf("moved to %v", got)
	}
	if m.drag.kind != dragNone {
		t.Fatal("drag still open after release")
	}
	if a.Layout.Geometry.Reference != (Size{30, 8}) {
		t.Fatal("a move changed the size")
	}
}

func TestSmallWanderIsNotADrag(t *testing.T) {
	m, _ := mouseModel()
	a := m.Tiles[0]
	press(m, 5, 3)
	motion(m, 6, 3) // one cell of jitter
	release(m, 6, 3)
	if a.Layout.Geometry.Position != (Point{2, 1}) {
		t.Fatalf("one cell of wobble moved the tile to %v", a.Layout.Geometry.Position)
	}
}

func TestCornerDragResizesWhenReleased(t *testing.T) {
	m, _ := mouseModel()
	c := m.Tiles[2] // content 20x6; frame 22x9 at terminal (60, 2); corner cell (81, 10)
	if h := m.hitTest(81, 10); h.tile != c || h.region != onCorner {
		t.Fatalf("corner not found: %v %d", tid(h.tile), h.region)
	}
	press(m, 81, 10)
	motion(m, 86, 12)
	if c.Preview == nil || *c.Preview != (Size{25, 8}) {
		t.Fatalf("no live frame preview: %v", c.Preview)
	}
	if c.Layout.Geometry.Reference != (Size{20, 6}) {
		t.Fatal("the card's size changed before the release")
	}
	release(m, 86, 12)
	if c.Preview != nil || c.Layout.Geometry.Reference != (Size{25, 8}) {
		t.Fatalf("resize not applied at release: preview %v size %v", c.Preview, c.Layout.Geometry.Reference)
	}
	if c.Layout.Geometry.Position != (Point{60, 1}) {
		t.Fatal("a resize moved the tile")
	}
	// Dragging far up and left stops at the minimum.
	press(m, 86, 12) // fresh corner of the grown tile (frame 27x11 at (60, 2))
	if m.drag.kind != dragResize {
		t.Fatalf("grown tile's corner missed: %v", m.drag.kind)
	}
	motion(m, 0, 4)
	release(m, 0, 4)
	if got := c.Layout.Geometry.Reference; got != (Size{minContentWidth, minContentHeight}) {
		t.Fatalf("shrunk to %v", got)
	}
}

func TestEmptyCanvasDragPans(t *testing.T) {
	m, _ := mouseModel()
	press(m, 55, 20)
	motion(m, 50, 18)
	release(m, 50, 18)
	if got := m.Viewport.Position; got != (FPoint{5, 2}) {
		t.Fatalf("dragging the canvas left/up by (5,2) should move the viewport right/down by it: %v", got)
	}
	for _, tl := range m.Tiles {
		if tl.Layout.Geometry.Position == m.Tiles[0].Layout.Geometry.Position && tl != m.Tiles[0] {
			t.Fatal("pan moved a tile")
		}
	}
}

func TestDoubleClickOnTitleBar(t *testing.T) {
	m, now := mouseModel()
	var entered []string
	m.onEnter = func(tl *Tile) { entered = append(entered, tl.ID) }
	clickTitle := func(x int) { press(m, x, 3); release(m, x, 3) }
	clickTitle(5)
	*now = now.Add(150 * time.Millisecond)
	clickTitle(6)
	if len(entered) != 1 || entered[0] != "@1" {
		t.Fatalf("two quick clicks: entered %v", entered)
	}
	// A third click right after is the first of a new pair, not another double.
	*now = now.Add(100 * time.Millisecond)
	clickTitle(5)
	if len(entered) != 1 {
		t.Fatalf("triple click entered twice: %v", entered)
	}
	// Too slow.
	entered = nil
	*now = now.Add(2 * time.Second)
	clickTitle(5)
	*now = now.Add(900 * time.Millisecond)
	clickTitle(5)
	if len(entered) != 0 {
		t.Fatalf("slow clicks counted: %v", entered)
	}
	// Two different tiles.
	*now = now.Add(2 * time.Second)
	clickTitle(5)
	*now = now.Add(100 * time.Millisecond)
	press(m, 61, 3)
	release(m, 61, 3)
	if len(entered) != 0 {
		t.Fatalf("clicks on different tiles counted: %v", entered)
	}
}

func TestDragIsNeverADoubleClick(t *testing.T) {
	m, now := mouseModel()
	n := 0
	m.onEnter = func(*Tile) { n++ }
	// Click, then a drag starting within the gap.
	press(m, 5, 3)
	release(m, 5, 3)
	*now = now.Add(100 * time.Millisecond)
	press(m, 5, 3)
	motion(m, 15, 5)
	release(m, 15, 5)
	// The drag ended on the title bar's new position; click it at once.
	*now = now.Add(100 * time.Millisecond)
	press(m, 15, 5)
	release(m, 15, 5)
	// Drag, then click twice quickly at the new place: the pair counts, once.
	if n != 0 {
		t.Fatalf("a drag read as half a double-click (%d)", n)
	}
	*now = now.Add(100 * time.Millisecond)
	press(m, 15, 5)
	release(m, 15, 5)
	if n != 1 {
		t.Fatalf("the clean pair after the drag should count once, got %d", n)
	}
}

func TestLostReleaseNeverLeavesADragStuck(t *testing.T) {
	ends := map[string]func(m *Model){
		"new press":      func(m *Model) { press(m, 99, 0) },
		"key":            func(m *Model) { m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")}) },
		"blur":           func(m *Model) { m.Update(tea.BlurMsg{}) },
		"release in bar": func(m *Model) { release(m, 3, 0) },
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			m, _ := mouseModel()
			a := m.Tiles[0]
			press(m, 5, 3)
			motion(m, 15, 7)
			if m.drag.kind != dragMove {
				t.Fatal("no drag to lose")
			}
			end(m)
			if m.drag.kind != dragNone {
				t.Fatal("drag stuck")
			}
			at := a.Layout.Geometry.Position
			motion(m, 30, 12) // stray motion with a button: must not drag the tile any further
			if a.Layout.Geometry.Position != at {
				t.Fatalf("tile kept following the pointer: %v -> %v", at, a.Layout.Geometry.Position)
			}
			if m.Away {
				t.Fatal("lost release entered tmux")
			}
		})
	}
	t.Run("resize released late still lands once", func(t *testing.T) {
		m, _ := mouseModel()
		c := m.Tiles[2]
		press(m, 81, 10)
		motion(m, 86, 12)
		m.Update(tea.BlurMsg{})
		if c.Preview != nil || c.Layout.Geometry.Reference != (Size{25, 8}) || m.drag.kind != dragNone {
			t.Fatalf("lost resize release: preview %v size %v drag %v", c.Preview, c.Layout.Geometry.Reference, m.drag.kind)
		}
	})
}

func TestDragAcrossTopBarActivatesNothing(t *testing.T) {
	m, _ := mouseModel()
	// The ◧ item toggles the sidebar; releasing a drag over it must not press it.
	menuX := -1
	for _, z := range m.bar {
		if z.key == "sidebar" {
			menuX = z.x0
		}
	}
	if menuX < 0 {
		t.Fatal("no menu item in the bar")
	}
	press(m, 5, 3)
	motion(m, menuX, 0)
	release(m, menuX, 0)
	if m.pal.open || m.sidebar.open || m.Err != nil {
		t.Fatal("a drag released over the bar acted on it")
	}
	// Same for a pan drag that starts on the canvas.
	press(m, 55, 20)
	motion(m, menuX, 0)
	release(m, menuX, 0)
	if m.pal.open || m.sidebar.open || m.Err != nil {
		t.Fatal("a pan released over the bar acted on it")
	}
}

func TestMapIgnoresMouseWhenAway(t *testing.T) {
	m, _ := mouseModel()
	m.Away = true
	press(m, 5, 3)
	if m.drag.kind != dragNone || m.Selected != -1 {
		t.Fatal("mouse acted while the map was not on screen")
	}
}

// Entry waits out tmux's own double-click timer, counted from the second press, so
// the DoubleClick1Pane tmux then runs lands on the map and not in Bob's window.
func TestDoubleClickEntryWaitsForTmuxsTimer(t *testing.T) {
	m, now := mouseModel()
	m.entryDelay = 0 // the default
	var entered []string
	m.onEnter = func(tl *Tile) { entered = append(entered, tl.ID) }
	click := func() tea.Cmd {
		m.Update(ev(tea.MouseActionPress, tea.MouseButtonLeft, 5, 3))
		_, cmd := m.Update(ev(tea.MouseActionRelease, tea.MouseButtonLeft, 5, 3))
		return cmd
	}
	click()
	*now = now.Add(100 * time.Millisecond)
	cmd := click()
	if len(entered) != 0 || cmd == nil || !m.Tiles[0].entering {
		t.Fatalf("a double-click entered at once or left no wait: entered %v cmd %v entering %v", entered, cmd != nil, m.Tiles[0].entering)
	}
	if !strings.Contains(m.Tiles[0].displayName(), "→") {
		t.Errorf("the waiting card is not marked: %q", m.Tiles[0].displayName())
	}
	start := time.Now()
	msg := cmd()
	if waited := time.Since(start); waited < defaultEntryDelay-60*time.Millisecond {
		t.Fatalf("entry came after %v, before tmux's timer could have run", waited)
	}
	m.Update(msg)
	if len(entered) != 1 || entered[0] != "@1" || m.Tiles[0].entering {
		t.Fatalf("entry did not follow the wait: %v entering %v", entered, m.Tiles[0].entering)
	}
	// A new press during the wait cancels it.
	entered = nil
	*now = now.Add(2 * time.Second)
	click()
	*now = now.Add(100 * time.Millisecond)
	cmd = click()
	m.Update(ev(tea.MouseActionPress, tea.MouseButtonLeft, 90, 25)) // empty canvas
	m.Update(ev(tea.MouseActionRelease, tea.MouseButtonLeft, 90, 25))
	m.Update(cmd())
	if len(entered) != 0 || m.Tiles[0].entering {
		t.Fatalf("a cancelled entry still happened: %v", entered)
	}
}
