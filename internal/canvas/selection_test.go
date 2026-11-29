package canvas

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func key(m *Model, k string) {
	switch k {
	case "ctrl+]":
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
	case "esc":
		m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	case "enter":
		m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	case "up":
		m.Update(tea.KeyMsg{Type: tea.KeyUp})
	case "down":
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
	default:
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}
}

// Clicking a window selects it; clicking empty space selects nothing; nothing is
// selected to begin with.
func TestClickSelectsAndEmptyCanvasDeselects(t *testing.T) {
	m, _ := mouseModel()
	a, b := m.Tiles[0], m.Tiles[1]
	if m.selected() != nil {
		t.Fatal("something is selected at the start")
	}
	press(m, 5, 5) // A's content, clear of B
	if m.selected() != nil || m.drag.kind != dragPan {
		t.Fatalf("a press on an unselected window waits to see if it is a click or a pan: selected %v drag %v", tid(m.selected()), m.drag.kind)
	}
	release(m, 5, 5)
	if m.selected() != a {
		t.Fatalf("click on A's content selected %v", tid(m.selected()))
	}
	// Title bar, border and corner of the selected window belong to the map.
	press(m, 5, 3)
	motion(m, 9, 3)
	release(m, 9, 3)
	if m.selected() != a || a.Layout.Geometry.Position.X != 6 {
		t.Fatalf("moving the selected tile: selected %v at %v", tid(m.selected()), a.Layout.Geometry.Position)
	}
	// Another window's content: a click selects that one.
	press(m, 40, 8)
	release(m, 40, 8)
	if m.selected() != b {
		t.Fatalf("click on B's content selected %v", tid(m.selected()))
	}
	// Empty space: a click selects nothing, and a drag pans without deselecting.
	press(m, 90, 25)
	motion(m, 80, 20)
	release(m, 80, 20)
	if m.selected() != b || m.Viewport.Position.X != 10 {
		t.Fatalf("a pan drag on empty canvas: selected %v view %v", tid(m.selected()), m.Viewport.Position)
	}
	press(m, 90, 25)
	release(m, 90, 25)
	if m.selected() != nil {
		t.Fatalf("a click on empty canvas left %v selected", tid(m.selected()))
	}
	// The bar's blank part does nothing.
	press(m, 40, 8)
	release(m, 40, 8)
	press(m, 99, 0)
	if m.selected() == nil {
		t.Fatal("a click on the bar's blank part deselected")
	}
}

// An unselected window's content is canvas: a drag on it pans, it does not move
// the tile or select it.
func TestDragOverAnUnselectedWindowPans(t *testing.T) {
	m, _ := mouseModel()
	a := m.Tiles[0]
	at := a.Layout.Geometry.Position
	press(m, 10, 6)
	motion(m, 4, 4)
	release(m, 4, 4)
	if m.Viewport.Position != (FPoint{6, 2}) {
		t.Errorf("drag over an unselected window should pan the canvas by (6,2): %v", m.Viewport.Position)
	}
	if a.Layout.Geometry.Position != at || m.selected() != nil {
		t.Errorf("the pan moved or selected the window: %v %v", a.Layout.Geometry.Position, tid(m.selected()))
	}
	// The middle button pans over an unselected card too, and over the selected
	// card's body (no window has the mouse any more).
	m, _ = mouseModel()
	mid := func(a tea.MouseAction, x, y int) {
		send(m, tea.MouseEvent{X: x, Y: y, Button: tea.MouseButtonMiddle, Action: a})
	}
	mid(tea.MouseActionPress, 10, 6)
	mid(tea.MouseActionMotion, 15, 6)
	mid(tea.MouseActionRelease, 15, 6)
	if m.Viewport.Position.X != -5 {
		t.Errorf("middle-drag over an unselected window: %v", m.Viewport.Position)
	}
	press(m, 10, 6)
	release(m, 10, 6)
	start := m.Viewport.Position
	mid(tea.MouseActionPress, 10, 6)
	mid(tea.MouseActionMotion, 15, 6)
	mid(tea.MouseActionRelease, 15, 6)
	if m.Viewport.Position.X != start.X-5 {
		t.Errorf("middle-drag over the selected card's body: %v, want it panned by 5 from %v", m.Viewport.Position, start)
	}
}

// The wheel zooms the map wherever the pointer is, over the selected card too:
// no window has the wheel, because cards are drawings.
func TestWheelZoomsAnywhere(t *testing.T) {
	m, now := mouseModel()
	press(m, 10, 6)
	release(m, 10, 6)
	if m.selected() == nil {
		t.Fatal("setup: click did not select")
	}
	later(now, time.Second)
	wheel(m, tea.MouseButtonWheelUp, 10, 6, false, false)
	if m.zoom() != 1.25 {
		t.Fatalf("wheel over the selected card: %v", m.zoom())
	}
	later(now, time.Second)
	wheel(m, tea.MouseButtonWheelUp, 99, 28, false, false) // empty canvas
	if m.zoom() != 1.5 {
		t.Fatalf("wheel over empty canvas: %v", m.zoom())
	}
	later(now, time.Second)
	wheel(m, tea.MouseButtonWheelUp, 40, 12, false, false) // B's body, unselected
	if m.zoom() != 2 {
		t.Fatalf("wheel over an unselected card: %v", m.zoom())
	}
	// Sideways: a horizontal wheel pans, never zooms (as its own burst, past
	// wheelBurstGap: inside a vertical burst it is a stray, and dropped).
	later(now, time.Second)
	before := m.Viewport.Position
	wheel(m, tea.MouseButtonWheelRight, 99, 28, false, false)
	if m.Viewport.Position.X <= before.X || m.Viewport.Position.Y != before.Y || m.zoom() != 2 {
		t.Errorf("sideways scroll: view %v -> %v, zoom %v", before, m.Viewport.Position, m.zoom())
	}
}

func TestSelectedWindowLooksDifferent(t *testing.T) {
	m, _ := mouseModel()
	a, b := m.Tiles[0], m.Tiles[1]
	m.Tiles[0].Status = Status{Active: true}
	m.Tiles[1].Status = Status{Active: true}
	m.markAll()
	m.compose()
	same := a.Cache.CellAt(0, 1).Style.Fg
	if !sameColour(same, b.Cache.CellAt(0, 1).Style.Fg) || a.Cache.CellAt(0, 0).Content != framePlain.tl {
		t.Fatal("with nothing selected every tile looks the same and plain")
	}
	press(m, 5, 5)
	release(m, 5, 5)
	m.compose()
	selFrame, otherFrame := a.Cache.CellAt(0, 0).Content, b.Cache.CellAt(0, 0).Content
	if selFrame != frameSelected.tl || otherFrame != framePlain.tl {
		t.Errorf("border shapes: selected %q, other %q", selFrame, otherFrame)
	}
	if sameColour(a.Cache.CellAt(0, 1).Style.Fg, b.Cache.CellAt(0, 1).Style.Fg) {
		t.Error("the selected tile and the others share a border colour")
	}
	if !strings.Contains(rowOf(a, 1), markSelected) || strings.Contains(rowOf(b, 1), markSelected) {
		t.Errorf("selected marker: %q / %q", rowOf(a, 1), rowOf(b, 1))
	}
	// Selection ends: they look the same again.
	press(m, 90, 25)
	release(m, 90, 25)
	m.compose()
	if !sameColour(a.Cache.CellAt(0, 1).Style.Fg, same) || a.Cache.CellAt(0, 0).Content != framePlain.tl {
		t.Error("deselecting did not restore the look")
	}
}

func TestSelectedCardSurvivesGoingFar(t *testing.T) {
	m, now := mouseModel()
	press(m, 61, 4) // C's content
	release(m, 61, 4)
	if m.selected() != m.Tiles[2] {
		t.Fatal("setup: the click did not select C")
	}
	m.zoomTo(0.25, 0, 0)
	later(now, time.Second)
	m.relayout()
	if !m.Tiles[2].far {
		t.Fatal("setup: C should be far at 25%")
	}
	if m.selected() != m.Tiles[2] {
		t.Error("zooming out lost the selected card for native entry")
	}
	// A far card can still select its window by its title.
	press(m, m.Tiles[1].at.X+1, 1+m.Tiles[1].at.Y+1)
	release(m, m.Tiles[1].at.X+1, 1+m.Tiles[1].at.Y+1)
	m.relayout()
	if m.selected() != m.Tiles[1] {
		t.Error("a click did not select the far card")
	}
}
