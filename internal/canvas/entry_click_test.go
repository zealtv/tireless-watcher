package canvas

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// tmux reads any two presses within its double-click time as a double-click and, a
// moment later, runs its own DoubleClick1Pane in whichever window is current. An
// entry by the Focus button therefore waits that timer out when it
// follows another click closely, and enters at once otherwise.
func TestEntryByClickWaitsOutTmuxsDoubleClickTimer(t *testing.T) {
	for _, tc := range []struct {
		name  string
		gap   time.Duration // between the two presses; zero: only one press
		after time.Duration // from the second press to the entry
		enter func(m *Model)
		now   bool // enters at once
	}{
		{"direct entry right after a click", 100 * time.Millisecond, 10 * time.Millisecond, func(m *Model) { m.enterAfterClick(m.Tiles[1]) }, false},
		{"Focus right after a click", 100 * time.Millisecond, 10 * time.Millisecond, func(m *Model) { m.barAction("focus") }, false},
		{"direct entry a second after a click", time.Second, 10 * time.Millisecond, func(m *Model) { m.enterAfterClick(m.Tiles[1]) }, true},
		{"Focus a second after a click", time.Second, 10 * time.Millisecond, func(m *Model) { m.barAction("focus") }, true},
		{"a single click", 0, 10 * time.Millisecond, func(m *Model) { m.enterAfterClick(m.Tiles[1]) }, true},
		{"a key, with no click for a while", time.Second, 2 * time.Second, func(m *Model) { m.enterAfterClick(m.Tiles[1]) }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, now := mouseModel()
			m.entryDelay = 0 // the real delay: mouseModel enters at once
			var entered []string
			m.onEnter = func(tl *Tile) { entered = append(entered, tl.ID) }
			m.Selected = 1
			if tc.gap > 0 {
				m.mouse(tea.MouseEvent(ev(tea.MouseActionPress, tea.MouseButtonLeft, 3, 5))) // a first press somewhere
				*now = now.Add(tc.gap)
			}
			m.mouse(tea.MouseEvent(ev(tea.MouseActionPress, tea.MouseButtonLeft, 70, 3)))
			*now = now.Add(tc.after)
			tc.enter(m)
			if tc.now != (len(entered) == 1) {
				t.Fatalf("entered at once = %v, want %v", len(entered) == 1, tc.now)
			}
			if !tc.now {
				if m.entering == nil {
					t.Fatal("the entry is not waiting")
				}
				*now = now.Add(defaultEntryDelay)
				m.Update(enterMsg{m.enterGen})
				if len(entered) != 1 {
					t.Errorf("after the timer the window was not entered: %v", entered)
				}
			}
		})
	}
}
