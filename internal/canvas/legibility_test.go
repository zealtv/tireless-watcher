package canvas

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Renders pinned for glance-legibility (2026-11-27): a half-width and two quarter-width panes
// at 75%, 60% and 50%, where Bob works, and the cards of the coordinator's window (@71) and
// of @0 at mid and far, drawn from fixtures that match what the apps publish. Read the files in
// testdata/legibility to see what the map draws; TW_UPDATE_GOLDEN=1 rewrites them, and
// TW_GLANCE_CAPTURE_DIR=<dir> also writes the captures for Bob's G4b look.

// legibilityWindow is one window as Bob keeps it: an agent in the half-width pane (tmux gives
// Claude Code's version as its command), and easyloom and easymoot in two quarter-width panes.
// What the apps publish is what easyloom and easymoot posted to the glance run's room
// (13:02 and 13:11 AEDT, 2026-11-27); the agent's note and the second list are made up.
func legibilityWindow() *Tile {
	return &Tile{ID: "@71", Name: "coordinator", Win: Size{120, 40}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 59, Height: 40, Active: true, Command: "2.1.332", Title: "✳ Claude Code", Repo: "coordinator", Branch: "main", Path: "/home/user/repos/coordinator",
			Note: "waiting on the legibility worker's full check, then review and land it"},
		glancePane(":loom;busy:◐3;hold:○2",
			"busy:◐ glance-phase-1-plain;busy:◐ glance-phase-2-host;busy:◐ glance-phase-3-apps;hold:○ glance-phase-4-pushes;hold:○ glance-reflection",
			Pane{ID: "%2", X: 60, Y: 0, Width: 30, Height: 40, Command: "easyloom", Path: "/home/user/repos/coordinator"}),
		glancePane(":moot;ok:●2;quiet:●?1",
			"ok:● ai-kit · run glance, step 4 landed;ok:● easyloom · waiting for the coordinator;quiet:●? tireless-watcher · 3d",
			Pane{ID: "%3", X: 91, Y: 0, Width: 29, Height: 40, Command: "easymoot", Path: "/home/user/repos/coordinator"}))}
}

// legibilityZero is @0: easymoot and easyhog side by side.
func legibilityZero() *Tile {
	return &Tile{ID: "@0", Name: "easymoot", Win: Size{178, 50}, Panes: panes(
		glancePane(":moot;ok:●2;quiet:●?1",
			"ok:● ai-kit · run glance, step 4 landed;ok:● easyloom · waiting for the coordinator;quiet:●? tireless-watcher · 3d",
			Pane{ID: "%0", X: 0, Y: 0, Width: 88, Height: 50, Active: true, Command: "easymoot", Path: "/home/user/repos/easymoot"}),
		glancePane(":hog;ok:●2;other:◇1",
			"ok:● easyhog-dev;ok:● tireless-watcher;other:◇ easyloom",
			Pane{ID: "%1", X: 89, Y: 0, Width: 89, Height: 50, Command: "easyhog", Path: "/home/user/repos/easyhog"}))}
}

// cardRows is the card tile (90 x 28 cells at 100% for mid, the 50 x 14 of cardModel for far) at zoom z on a 178 x 54 screen, as plain text, with the empty
// rows around it cut.
func cardRows(t *testing.T, tile *Tile, z float64) string {
	t.Helper()
	m := cardModel(178, 54, tile)
	if z > 0.4 {
		tile.Layout.Geometry.Reference = Size{90, 28} // a card at 100%: 90 by 28 cells
	}
	tile.Layout.Geometry.Position = Point{1, 1}
	m.zoomTo(z, 0, 0)
	m.relayout()
	rows := m.screenText()[1:] // below the bar
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	for len(rows) > 0 && rows[0] == "" {
		rows = rows[1:]
	}
	return strings.Join(rows, "\n") + "\n"
}

func TestLegibilityPinnedRenders(t *testing.T) {
	update := os.Getenv("TW_UPDATE_GOLDEN") != ""
	capture := os.Getenv("TW_GLANCE_CAPTURE_DIR")
	for _, c := range []struct {
		name string
		tile func() *Tile
		zoom float64
	}{
		{"window-75", legibilityWindow, 0.75}, {"window-60", legibilityWindow, 0.6}, {"window-50", legibilityWindow, 0.5},
		{"window-far", legibilityWindow, 0.33}, {"zero-60", legibilityZero, 0.6}, {"zero-far", legibilityZero, 0.33},
	} {
		got := cardRows(t, c.tile(), c.zoom)
		path := filepath.Join("testdata", "legibility", c.name+".txt")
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
