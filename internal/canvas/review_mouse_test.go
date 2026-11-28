package canvas

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// visiblePaletteRow is the screen row inside the palette's box that shows text, or -1.
func visiblePaletteRow(m *Model, text string) int {
	for y, line := range strings.Split(ansi.Strip(m.view), "\n") {
		if y > m.pal.rect.y && y < m.pal.rect.y+m.pal.rect.h-1 && strings.Contains(line, text) {
			return y
		}
	}
	return -1
}

// reviewLongPalette is a short terminal (12 rows) with many windows off the map, so the
// palette's list is longer than its box and has to scroll.
func reviewLongPalette() *Model {
	m, _ := mouseModel()
	m.Height = 12
	for i := 3; i < 20; i++ {
		m.Tiles = append(m.Tiles, &Tile{ID: fmt.Sprintf("@%d", i+1), Name: fmt.Sprintf("window-%02d", i), Layout: TileLayout{OffMap: true, Geometry: Geometry{Reference: Size{20, 6}}}})
	}
	m.openPalette()
	m.compose()
	return m
}
func clickTool(m *Model, x, y int) tea.Cmd {
	m.mouse(tea.MouseEvent{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	return m.mouse(tea.MouseEvent{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
}

// Every row stays reachable in a short terminal, by the wheel or by Down, and a click on
// the last "Add to map" row and on Quit works after scrolling.
func TestReviewPaletteReachableByMouse(t *testing.T) {
	for _, width := range []int{40, 100} {
		for _, wheel := range []bool{true, false} {
			t.Run(fmt.Sprint("width=", width, "/wheel=", wheel), func(t *testing.T) {
				m := reviewLongPalette()
				m.Width = width
				m.markAll()
				m.compose()
				view := m.Viewport
				if m.pal.rect.w == 0 || m.pal.rect.h > m.Height-1 {
					t.Fatalf("the palette does not fit: %+v", m.pal.rect)
				}
				x := m.pal.rect.x + 5
				scrollTo := func(text string) {
					for i := 0; i < 60 && visiblePaletteRow(m, text) < 0; i++ {
						if wheel {
							m.mouse(tea.MouseEvent{X: x, Y: 5, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
						} else {
							pressKey(m, "down")
						}
						m.compose()
					}
				}
				scrollTo("window-19")
				y := visiblePaletteRow(m, "window-19")
				if y < 0 || m.pal.scroll == 0 {
					t.Fatalf("last window unreachable (scroll %d)", m.pal.scroll)
				}
				if m.Viewport != view {
					t.Fatal("palette scroll changed canvas")
				}
				clickTool(m, x, y)
				if t19 := m.Tiles[19]; t19.Layout.OffMap || m.selected() != t19 || m.pal.open {
					t.Fatal("the last off-map window was not brought back by a click")
				}
				m.openPalette()
				m.compose()
				scrollTo("Quit to tmux")
				y = visiblePaletteRow(m, "Quit to tmux")
				if y < 0 {
					t.Fatal("Quit unreachable")
				}
				if cmd := clickTool(m, x, y); cmd == nil {
					t.Fatal("Quit did not activate on release")
				}
			})
		}
	}
}

func TestReviewToolControlsReleaseAndCancellation(t *testing.T) {
	for _, menu := range []bool{false, true} { // false: a bar button; true: a palette row
		for _, how := range []string{"click", "release elsewhere", "move away", "blur", "key", "buttonless motion", "new press", "right", "middle", "wrong release"} {
			t.Run(fmt.Sprintf("menu=%v/%s", menu, how), func(t *testing.T) {
				m, _ := mouseModel()
				x, y := zoneOf(t, m, "zoom-in"), 0
				if menu {
					m.openPalette()
					m.compose()
					x, y = m.pal.rect.x+5, visiblePaletteRow(m, "Quit to tmux")
					if y < 0 {
						t.Fatal("no Quit row")
					}
				}
				z := m.zoom()
				button := tea.MouseButtonLeft
				if how == "right" {
					button = tea.MouseButtonRight
				}
				if how == "middle" {
					button = tea.MouseButtonMiddle
				}
				if cmd := m.mouse(tea.MouseEvent{X: x, Y: y, Button: button, Action: tea.MouseActionPress}); cmd != nil || m.zoom() != z || menu && !m.pal.open {
					t.Fatal("control acted on press")
				}
				rx, ry, rb := x, y, button
				switch how {
				case "release elsewhere":
					rx, ry = 99, 29
				case "move away":
					m.mouse(tea.MouseEvent{X: 99, Y: 29, Button: button, Action: tea.MouseActionMotion})
				case "blur":
					m.Update(tea.BlurMsg{})
				case "key":
					m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
				case "buttonless motion":
					m.mouse(tea.MouseEvent{X: x, Y: y, Button: tea.MouseButtonNone, Action: tea.MouseActionMotion})
				case "new press":
					m.mouse(tea.MouseEvent{X: 99, Y: 29, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
				case "wrong release":
					rb = tea.MouseButtonRight
				}
				cmd := m.mouse(tea.MouseEvent{X: rx, Y: ry, Button: rb, Action: tea.MouseActionRelease})
				acted := cmd != nil
				if !menu {
					acted = m.zoom() != z
				}
				if acted != (how == "click") {
					t.Fatalf("activated=%v, want %v", acted, how == "click")
				}
			})
		}
	}
}
