package canvas

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// BenchmarkPanEvent is what one mouse-motion event costs the model while ten agent
// cards are on the map, with the detectors off and on: Update's own work, with no
// tmux behind it (the capture command is built and dropped).
func BenchmarkPanEvent(b *testing.B) {
	working := benchWorkingScreen(b)
	for _, on := range []bool{false, true} {
		name := "off"
		if on {
			name = "on"
		}
		b.Run(name, func(b *testing.B) {
			var tiles []*Tile
			for i := 0; i < 10; i++ {
				id := "%" + string(rune('1'+i%9)) + string(rune('0'+i/9))
				tl := &Tile{ID: "@" + id, Name: "w", Win: Size{187, 53}, Panes: panes(
					Pane{ID: id, X: 0, Y: 0, Width: 93, Height: 53, Command: "2.1.330", Title: "✳ Claude Code", Path: "/work/tw", Repo: "tw", Branch: "main"},
					Pane{ID: id + "b", X: 94, Y: 0, Width: 93, Height: 53, Command: "zsh", Path: "/tmp"})}
				tl.Screens = map[string]*Screen{id: {Lines: working, At: snipT0, Activity: snipT0.Unix()}}
				tiles = append(tiles, tl)
			}
			m := cardModel(187, 110, tiles...)
			m.Context.ServerPID = "4242"
			m.snip.run = func(args ...string) (string, error) { return "", nil }
			m.clock = func() time.Time { return snipT0.Add(time.Minute) }
			if on {
				m.detectors = map[string]bool{"claude": true}
			}
			m.relayout()
			m.detectAll() // with detectors on, the cards take their agent states
			m.refreshStatuses()
			if on && tiles[0].Status.Agent != KindAgentWork {
				b.Fatalf("no agent state: %v", tiles[0].Status.Agent)
			}
			m.Update(tea.MouseMsg{X: 100, Y: 50, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Type: tea.MouseLeft})
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				x := 100 + i%20
				m.Update(tea.MouseMsg{X: x, Y: 50, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, Type: tea.MouseMotion})
				m.snip.busy = false
			}
		})
	}
}

// benchWorkingScreen is the recorded busy Claude Code screen (testdata/agents).
func benchWorkingScreen(b *testing.B) []string {
	b.Helper()
	data, err := os.ReadFile("testdata/agents/claude-working.txt")
	if err != nil {
		b.Fatal(err)
	}
	_, body, _ := strings.Cut(string(data), "\n---\n")
	return strings.Split(strings.TrimRight(body, "\n"), "\n")
}
