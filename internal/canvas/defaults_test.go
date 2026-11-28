package canvas

import (
	"os"
	"path/filepath"
	"testing"
)

// Renders pinned for glance-replaces-defaults (2026-11-27): a plain shell in a git
// repository, an agent pane and a glance pane side by side at 75%, 60% and 50%, the far
// cards of the same windows, and the two captures Bob asked for (easyloom with an empty
// queue, a plain shell in a git repository) at mid and far. The files are in
// testdata/defaults; TW_UPDATE_GOLDEN=1 rewrites them, and TW_GLANCE_CAPTURE_DIR=<dir> also
// writes each render there.

// defaultsMixed is three quarter-width panes: a shell at a prompt, an agent with a note, and
// easyloom with an empty queue (a badge line, no list), as ai-kit's window shows it.
func defaultsMixed() *Tile {
	return &Tile{ID: "@5", Name: "ai-kit", Win: Size{120, 40}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 39, Height: 40, Active: true, Command: "zsh", Repo: "tireless-watcher", Branch: "main", Path: "/home/user/repos/tireless-watcher"},
		Pane{ID: "%2", X: 40, Y: 0, Width: 39, Height: 40, Command: "2.1.332", Title: "✳ Claude Code", Repo: "ai-kit", Branch: "main", Path: "/home/user/repos/ai-kit",
			Note: "reviewing the legibility diff"},
		glancePane(":loom", "", Pane{ID: "%3", X: 80, Y: 0, Width: 40, Height: 40, Command: "easyloom", Repo: "ai-kit", Branch: "main", Path: "/home/user/repos/ai-kit"}))}
}

// defaultsShell is one pane of a shell at a prompt in a git repository.
func defaultsShell() *Tile {
	return &Tile{ID: "@6", Name: "tireless-watcher", Win: Size{120, 40}, Panes: panes(
		Pane{ID: "%4", X: 0, Y: 0, Width: 120, Height: 40, Active: true, Command: "zsh", Repo: "tireless-watcher", Branch: "main", Path: "/home/user/repos/tireless-watcher"})}
}

// defaultsEasyloom is Bob's example: ai-kit's easyloom with an empty queue publishes the
// badge line ":loom" and no list.
func defaultsEasyloom() *Tile {
	return &Tile{ID: "@7", Name: "ai-kit", Win: Size{120, 40}, Panes: panes(
		glancePane(":loom", "", Pane{ID: "%5", X: 0, Y: 0, Width: 120, Height: 40, Active: true, Command: "easyloom", Repo: "ai-kit", Branch: "main", Path: "/home/user/repos/ai-kit"}))}
}

func TestDefaultsPinnedRenders(t *testing.T) {
	update := os.Getenv("TW_UPDATE_GOLDEN") != ""
	capture := os.Getenv("TW_GLANCE_CAPTURE_DIR")
	for _, c := range []struct {
		name string
		tile func() *Tile
		zoom float64
	}{
		{"mixed-75", defaultsMixed, 0.75}, {"mixed-60", defaultsMixed, 0.6}, {"mixed-50", defaultsMixed, 0.5},
		{"mixed-far", defaultsMixed, 0.33},
		{"shell-mid", defaultsShell, 0.75}, {"shell-far", defaultsShell, 0.33},
		{"easyloom-mid", defaultsEasyloom, 0.75}, {"easyloom-far", defaultsEasyloom, 0.33},
	} {
		got := cardRows(t, c.tile(), c.zoom)
		path := filepath.Join("testdata", "defaults", c.name+".txt")
		if update {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if capture != "" {
			if err := os.WriteFile(filepath.Join(capture, c.name+".txt"), []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s differs from %s:\n%s\nwant:\n%s", c.name, path, got, want)
		}
	}
}
