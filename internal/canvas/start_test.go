package canvas

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSessionPickerScrollMouseAndCancellation(t *testing.T) {
	p := &sessionPicker{sessions: []session{{"$1", "first"}, {"$2", "second"}, {"$3", "third"}}}
	p.Init()
	p.Update(tea.WindowSizeMsg{Width: 40, Height: 7})
	for i := 0; i < 3; i++ {
		p.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	if !strings.Contains(p.View(), "+ New session") || p.top != 2 {
		t.Fatal("New session is unreachable in short picker")
	}
	p.Update(tea.MouseMsg{X: 5, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	p.Update(tea.MouseMsg{X: 5, Y: 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	if _, cmd := p.Update(tea.MouseMsg{X: 5, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease}); cmd != nil {
		t.Fatal("drag activated session")
	}
	p.Update(tea.MouseMsg{X: 5, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if _, cmd := p.Update(tea.MouseMsg{X: 5, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease}); cmd == nil || p.selected != "$3" {
		t.Fatal("mouse did not choose visible session")
	}
	p = &sessionPicker{}
	if _, cmd := p.Update(tea.KeyMsg{Type: tea.KeyEsc}); cmd == nil || !p.cancel {
		t.Fatal("Escape did not cancel")
	}
}
