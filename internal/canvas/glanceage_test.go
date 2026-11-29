package canvas

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

// glance-age (2026-11-28, the Fable review's item 2.1): a file glance says nothing of when
// it was written, so a stale one looked live. Once its file is glanceStale old, a box's
// head row draws the age, dim, after the badges.

func TestGlanceAgeText(t *testing.T) {
	for _, c := range []struct {
		d    time.Duration
		want string
	}{
		{-time.Hour, ""}, {0, ""}, {4*time.Minute + 59*time.Second, ""},
		{5 * time.Minute, "5m"}, {12*time.Minute + 59*time.Second, "12m"}, {59 * time.Minute, "59m"},
		{time.Hour, "1h"}, {4*time.Hour + 40*time.Minute, "4h"}, {23 * time.Hour, "23h"},
		{24 * time.Hour, "1d"}, {75 * time.Hour, "3d"},
	} {
		if got := glanceAge(c.d); got != c.want {
			t.Errorf("glanceAge(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

// A reading takes the age from the clock it is given against the file's time, and the
// age is text on the pane, so a second reading within the same minute leaves the pane as
// it was (no redraw) and the next minute changes it.
func TestGlanceFileAgeComesFromTheReadingsClock(t *testing.T) {
	dir := glanceFileDir(t.TempDir(), "4321")
	writeGlanceFile(t, dir, "%1", ":htop;busy:◐ 3\n")
	written := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(filepath.Join(dir, "%1"), written, written); err != nil {
		t.Fatal(err)
	}
	g := glanceFiles{dir: dir}
	read := func(at time.Duration) Pane {
		ws := glanceFileWindows(Pane{ID: "%1"})
		g.apply(ws, written.Add(at))
		return ws[0].Panes[0]
	}
	if p := read(4 * time.Minute); p.GlanceAge != "" || p.Glance == nil || p.Glance.age != "" {
		t.Errorf("a 4-minute-old file has an age: %q", p.GlanceAge)
	}
	a, b, c := read(12*time.Minute), read(12*time.Minute+50*time.Second), read(13*time.Minute)
	if a.GlanceAge != "12m" || a.Glance.age != "12m" {
		t.Errorf("12 minutes on: %q, glance %q", a.GlanceAge, a.Glance.age)
	}
	if !panesEqual([]Pane{a}, []Pane{b}) {
		t.Error("the same minute's second reading would redraw the card")
	}
	if panesEqual([]Pane{b}, []Pane{c}) || c.GlanceAge != "13m" {
		t.Errorf("the next minute did not change the pane: %q", c.GlanceAge)
	}
	// An option's glance never has an age: the options carry no time.
	opt := glancePane(":opt", "", Pane{ID: "%2", GlanceAge: "9m"})
	if opt.Glance.age != "" {
		t.Errorf("an option's glance took an age: %q", opt.Glance.age)
	}
}

// headRow draws g's badge line with age in width cells and returns its text and the
// cells, for their styles.
func headRow(g *glance, age string, width int) (string, *Tile) {
	tile := &Tile{}
	tile.Cache = *uv.NewBuffer(40, 3)
	tile.putGlance(0, 0, width, "", paneLine{role: roleGlanceHead, g: g, text: age}, true, inkFor(false), nil)
	var row strings.Builder
	for x := 0; x < 40; x++ {
		row.WriteString(tile.Cache.CellAt(x, 0).Content)
	}
	return strings.TrimRight(row.String(), " "), tile
}

// The age follows the badges after a space; badges drop from the end to make its room,
// and the age goes instead once the first badge would keep fewer than glanceAgeLeave
// cells. It draws in the box's quiet ink, not bold, where the badges are bold.
func TestBoxHeadRowDrawsAStaleFilesAge(t *testing.T) {
	g := parseGlance(":loom;busy:◐ 2;ok:● 1;hold:‖ 1", "")
	for _, c := range []struct {
		width int
		want  string
	}{
		{30, "loom ◐2 ●1 ‖1 12m"}, {17, "loom ◐2 ●1 ‖1 12m"}, {16, "loom ◐2 ●1 12m"}, {11, "loom ◐2 12m"},
		{10, "loom 12m"}, {9, "loom ◐2"}, {4, "loom"},
	} {
		if got, _ := headRow(g, "12m", c.width); got != c.want {
			t.Errorf("width %d: %q, want %q", c.width, got, c.want)
		}
	}
	long := parseGlance(":a-very-long-stitch-label", "")
	if got, _ := headRow(long, "2h", 14); got != "a-very-lon… 2h" {
		t.Errorf("a long first badge: %q", got)
	}
	got, tile := headRow(g, "12m", 30)
	at := strings.Index(got, "12m")
	at = len([]rune(got[:at])) // cells: every rune here is one cell wide
	look := inkFor(false)
	for x := at; x < at+3; x++ {
		c := tile.Cache.CellAt(x, 0)
		if !sameColour(c.Style.Fg, look.branch) || c.Style.Attrs&uv.AttrBold != 0 {
			t.Errorf("age cell %d: fg %v attrs %v, want the quiet ink %v, not bold", x, c.Style.Fg, c.Style.Attrs, look.branch)
		}
	}
	if c := tile.Cache.CellAt(0, 0); c.Style.Attrs&uv.AttrBold == 0 {
		t.Error("the badges lost their bold")
	}
	if same, _ := headRow(g, "", 30); same != "loom ◐2 ●1 ‖1" {
		t.Errorf("a fresh glance's head row changed: %q", same)
	}
}

// On the map: a mid box heads with the badges and the age, and a far card's line for the
// pane keeps the badge line alone (the age is the box's, as the stitch asks).
func TestMidBoxShowsAStaleFilesAge(t *testing.T) {
	right := Pane{ID: "%2", X: 61, Y: 0, Width: 59, Height: 40, Command: "easyloom", Path: "/tmp", GlanceFile: true, GlanceAge: "2h"}
	tile := &Tile{ID: "@7", Name: "loom", Win: Size{120, 40}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 60, Height: 40, Active: true, Command: "zsh", Path: "/tmp"},
		glancePane(tourFar, tourMid, right))}
	rows := glanceRows(t, tile, 0.75)
	if rowWith(rows, 0, "loom ◐2 ●1 ‖1 2h") < 0 {
		t.Errorf("no age on the head row:\n%s", strings.Join(rows, "\n"))
	}
}
