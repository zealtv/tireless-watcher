package canvas

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestHelpAtLaunchAndInMenu(t *testing.T) {
	for _, width := range []int{40, 100, 187} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := mouseModel()
			m.Width = width
			m.Height = 12
			m.helpOpen = true
			m.markAll()
			m.compose()
			text := ansi.Strip(m.view)
			for _, line := range helpLines(min(62, width-2) - 4) {
				if !strings.Contains(text, line) {
					t.Errorf("popup lacks %q", line)
				}
			}
			if !strings.Contains(text, "Map controls") || !strings.Contains(text, "Click or press any key to close") {
				t.Fatal("popup missing title/dismissal")
			}
			if !strings.Contains(text, "> the palette") || strings.Contains(text, "Ctrl+]") {
				t.Error("launch popup does not teach >, or still teaches Ctrl+]")
			}
			key(m, ">")
			m.compose()
			if m.helpOpen || m.pal.open {
				t.Fatal("dismissing key opened the palette")
			}
			key(m, ">")
			m.compose()
			text = ansi.Strip(m.view)
			if strings.Contains(text, "receives input") {
				t.Error("the palette still shows the help text (Bob dropped it on 2026-11-21)")
			}
			if m.pal.rect.w == 0 || m.pal.rect.h > m.Height-1 {
				t.Fatalf("the palette does not fit at minimum height: %+v", m.pal.rect)
			}
		})
	}
}

func TestHelpDismissalConsumesClickAndKey(t *testing.T) {
	for _, input := range []string{"click", "key", "menu button", "right click"} {
		t.Run(input, func(t *testing.T) {
			m, _ := mouseModel()
			m.Selected = 0
			m.helpOpen = true
			switch input {
			case "key":
				key(m, "q")
			case "click":
				clickTool(m, 5, 5)
			case "menu button":
				clickTool(m, zoneOf(t, m, "sidebar"), 0)
			case "right click":
				m.mouse(tea.MouseEvent{X: 5, Y: 5, Button: tea.MouseButtonRight, Action: tea.MouseActionPress})
				m.mouse(tea.MouseEvent{X: 5, Y: 5, Button: tea.MouseButtonRight, Action: tea.MouseActionRelease})
			}
			if m.helpOpen || m.pal.open || m.sidebar.open || m.drag.kind != dragNone {
				t.Fatal("dismissal affected underlying map/pane")
			}
		})
	}
	m, _ := mouseModel()
	m.helpOpen = true
	view := m.Viewport
	wheel(m, tea.MouseButtonWheelDown, 99, 28, false, false)
	if !m.helpOpen || m.Viewport != view {
		t.Fatal("wheel acted behind launch help")
	}
}

func TestZoomButtonsHavePaddedSeparatedZones(t *testing.T) {
	for _, width := range []int{40, 100, 187} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := mouseModel()
			m.Width = width
			m.markAll()
			m.compose()
			zones := map[string]barZone{}
			for _, z := range m.bar {
				zones[z.key] = z
				if z.x1 > width {
					t.Fatalf("zone outside bar: %+v", z)
				}
			}
			fit, minus, reset, plus := zones["fit"], zones["zoom-out"], zones["zoom-reset"], zones["zoom-in"]
			if fit.x1-fit.x0 != 3 || minus.x0-fit.x1 < 2 {
				t.Fatal("Fit must precede the zoom controls with clear spacing")
			}
			if minus.x1-minus.x0 < 3 || plus.x1-plus.x0 < 3 {
				t.Fatal("zoom targets lack padding")
			}
			if reset.x0-minus.x1 < 2 || plus.x0-reset.x1 < 2 {
				t.Fatal("reset lacks clear spacing")
			}
			for _, zone := range []barZone{fit, minus, reset, plus} {
				for x := zone.x0; x < zone.x1; x++ {
					m.Viewport.Zoom = 1.5
					m.Viewport.Position = FPoint{1000, 1000}
					m.markAll()
					m.compose()
					clickTool(m, x, 0)
					want := 2.0
					if zone.key == "zoom-out" {
						want = 1.25
					}
					if zone.key == "zoom-reset" {
						want = 1
					}
					if zone.key == "fit" {
						if m.Viewport.Position == (FPoint{1000, 1000}) || m.zoom() == 1.5 {
							t.Errorf("Fit cell %d did not bring the tiles back: %+v", x, m.Viewport)
						}
						continue
					}
					if m.zoom() != want {
						t.Errorf("padded %s cell %d: zoom %v, want %v", zone.key, x, m.zoom(), want)
					}
				}
			}
		})
	}
}

func TestLaunchShowsHelpAndConsumesFirstInput(t *testing.T) {
	for _, click := range []bool{false, true} {
		t.Run(fmt.Sprint("click=", click), func(t *testing.T) {
			h := newHarness(t)
			if e := Launch(h.c, h.state, h.helper); e != nil {
				t.Fatal(e)
			}
			s := h.newScreen()
			eventually(t, "launch help", func() bool { _, _, ok := s.find("Map controls"); return ok })
			if click {
				h.click(10, 6)
			} else {
				h.terminal.Write([]byte(">"))
			}
			eventually(t, "help dismissed", func() bool { _, _, ok := s.find("Map controls"); return !ok })
			if _, _, ok := s.find("Enter run"); ok {
				t.Fatal("dismissing > opened the palette")
			}
			_, glyph, _, ok := s.looks(h.windows[0])
			if !ok || glyph != framePlain.v {
				t.Fatal("dismissing click selected pane")
			}
			h.clickContent(t, s, h.windows[0])
			h.quit()
			eventually(t, "help test cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
		})
	}
}
