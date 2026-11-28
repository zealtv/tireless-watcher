package canvas

import (
	"image/color"
	"reflect"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/muesli/termenv"
)

// paneBody puts the pane's title first, then the command, then repository · branch (or
// the directory outside a repository) last: the program close under the header, where it
// is at the bottom (glance-replaces-defaults, Bob, 2026-11-27).
func TestPaneBodyOrder(t *testing.T) {
	var tile Tile
	for _, tc := range []struct {
		name string
		pane Pane
		want []paneLine
	}{
		{"all three", Pane{Command: "claude", Title: "✳ Claude Code", Repo: "tw", Branch: "main", Path: "/work/tw"},
			[]paneLine{{text: "✳ Claude Code", role: roleTitle, lead: 0}, {text: "claude", role: roleCommand, lead: 0}, {text: "tw · main", role: roleWhere, lead: 2}}},
		{"no title", Pane{Command: "zsh", Repo: "tw", Branch: "main"},
			[]paneLine{{text: "zsh", role: roleCommand, lead: 0}, {text: "tw · main", role: roleWhere, lead: 2}}},
		{"repo without a branch", Pane{Command: "zsh", Repo: "tw"},
			[]paneLine{{text: "zsh", role: roleCommand, lead: 0}, {text: "tw", role: roleWhere, lead: 2}}},
		{"outside a repository", Pane{Command: "cat", Path: "/tmp", Title: "notes"},
			[]paneLine{{text: "notes", role: roleTitle, lead: 0}, {text: "cat", role: roleCommand, lead: 0}, {text: "/tmp", role: roleWhere, lead: 4}}},
		{"nothing known", Pane{Command: "vim"}, []paneLine{{text: "vim", role: roleCommand, lead: 0}}},
		{"no command", Pane{}, []paneLine{{text: "–", role: roleCommand, lead: 0}}},
		{"dead", Pane{Dead: true, Command: "tail", Repo: "tw", Branch: "b"},
			[]paneLine{{text: "tail exited", role: roleCommand, lead: 0}, {text: "tw · b", role: roleWhere, lead: 2}}},
		{"controls stripped", Pane{Command: "a\x1b[1mb", Title: "t\x1b]0;x\x07i", Repo: "r\x1b[0m", Branch: "b\x01"},
			[]paneLine{{text: "ti", role: roleTitle, lead: 0}, {text: "ab", role: roleCommand, lead: 0}, {text: "r · b ", role: roleWhere, lead: 1}}},
	} {
		if got := tile.paneBody(&tc.pane); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: paneBody = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// shownLines is the collapse rule: a box with room shows every line; a shorter one
// drops the command, then the where, so a title outlasts them; and with a single
// row an over-long where line gives way to a command that fits.
func TestShownLinesCollapse(t *testing.T) {
	title := paneLine{text: "✳ Claude Code", role: roleTitle, lead: 0}
	where := paneLine{text: "tireless-watcher · main", role: roleWhere, lead: 16}
	command := paneLine{text: "zsh", role: roleCommand, lead: 0}
	three := []paneLine{title, where, command}
	two := []paneLine{where, command}
	for _, tc := range []struct {
		name  string
		lines []paneLine
		rows  int
		width int
		want  []paneLine
	}{
		{"room for all", three, 3, 40, three},
		{"more rows than lines", three, 9, 40, three},
		{"two rows drop the command", three, 2, 40, []paneLine{title, where}},
		{"one row keeps the title", three, 1, 40, []paneLine{title}},
		{"one row keeps a title that does not fit", three, 1, 5, []paneLine{title}},
		{"no title, two rows", two, 2, 40, two},
		{"no title, one row, where fits", two, 1, 40, []paneLine{where}},
		{"no title, one row, where too long: the command", two, 1, 10, []paneLine{command}},
		{"no title, one row, nothing fits: the where, cut later", two, 1, 2, []paneLine{where}},
		{"only a command", []paneLine{command}, 1, 1, []paneLine{command}},
		{"no rows", three, 0, 40, nil},
		{"no lines", nil, 3, 40, nil},
	} {
		if got := shownLines(tc.lines, tc.rows, tc.width); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: shownLines(rows %d, width %d) = %+v, want %+v", tc.name, tc.rows, tc.width, got, tc.want)
		}
	}
}

// styleOf is the style of the first cell of text on a card's cache. It matches
// whole cells, so border glyphs (several bytes, one cell) cannot shift the column.
func styleOf(t *testing.T, tile *Tile, text string) uv.Style {
	t.Helper()
	want := strings.Split(text, "")
	for y := 0; y < tile.Cache.Height(); y++ {
	cols:
		for x := 0; x+len(want) <= tile.Cache.Width(); x++ {
			for i, w := range want {
				if tile.Cache.CellAt(x+i, y).Content != w {
					continue cols
				}
			}
			return tile.Cache.CellAt(x, y).Style
		}
	}
	t.Fatalf("%q not drawn on the card", text)
	return uv.Style{}
}

// Weight and colour rank the lines: the first line is bold; the repository is
// brighter than the branch after it; a command that is not first is italic.
func TestPaneLinesAreRankedByLook(t *testing.T) {
	full := &Tile{ID: "@1", Name: "full", Win: Size{100, 30}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 100, Height: 30, Command: "claude", Title: "Claude Code", Repo: "acme", Branch: "feature"})}
	cardModel(60, 24, full).screenText()
	title, repo := styleOf(t, full, "Claude Code"), styleOf(t, full, "acme")
	branch, command := styleOf(t, full, "feature"), styleOf(t, full, "claude")
	if title.Attrs&uv.AttrBold == 0 {
		t.Errorf("the title is not bold: %+v", title)
	}
	if repo.Attrs&uv.AttrBold != 0 || repo.Attrs&uv.AttrItalic != 0 {
		t.Errorf("a repository after a title should be plain: %+v", repo)
	}
	if command.Attrs&uv.AttrItalic == 0 || command.Attrs&uv.AttrBold != 0 {
		t.Errorf("a command after other lines should be italic, not bold: %+v", command)
	}
	if !(luminance(title.Fg) > luminance(repo.Fg) && luminance(repo.Fg) > luminance(branch.Fg)) {
		t.Errorf("colours should fall title %v > repository %v > branch %v", title.Fg, repo.Fg, branch.Fg)
	}
	// With no title the command leads (bold) and the repository, now a line under it, is plain
	// and still brighter than its branch.
	solo := &Tile{ID: "@9", Name: "solo", Win: Size{100, 30}, Panes: panes(
		Pane{ID: "%9", X: 0, Y: 0, Width: 100, Height: 30, Command: "zsh", Repo: "acme", Branch: "feature"})}
	cardModel(60, 24, solo).screenText()
	first, lead, after := styleOf(t, solo, "zsh"), styleOf(t, solo, "acme"), styleOf(t, solo, "feature")
	if first.Attrs&uv.AttrBold == 0 {
		t.Errorf("a command that leads should be bold: %+v", first)
	}
	if lead.Attrs&uv.AttrBold != 0 || !(luminance(lead.Fg) > luminance(after.Fg)) {
		t.Errorf("a repository under the command should be plain and brighter than its branch: %+v then %+v", lead, after)
	}
}

// Bob's Ghostty has minimum-contrast = 4.5, which lifts text dimmer than that
// against the box background to white and so reorders the lines' ranking. Every
// normal ink keeps 4.5:1 against the box background, in full and 256 colours.
func TestInkKeepsItsContrast(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256} {
		colourProfile = profile
		bg := colourOf(paneBodyBg)
		ink := inkFor(false)
		for name, c := range map[string]color.Color{"lead": ink.lead, "repo": ink.repo, "branch": ink.branch, "command": ink.command} {
			if got := contrast(c, bg); got < 4.5 {
				t.Errorf("profile %v: %s ink has contrast %.2f against the box, want at least 4.5", profile, name, got)
			}
		}
	}
}

// Boxes of different heights show as many lines as they have rows, quietest
// dropped first: a box with one inner row shows only its title, one with two shows
// command and where (no title), one with room shows title, command, and where at its foot.
func TestShortBoxesCollapse(t *testing.T) {
	tile := &Tile{ID: "@7", Name: "short", Win: Size{50, 16}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 50, Height: 2, Command: "cmd-a", Title: "title-a", Repo: "tw", Branch: "a"},
		Pane{ID: "%2", X: 0, Y: 3, Width: 50, Height: 1, Command: "cmd-b", Repo: "tw", Branch: "b"},
		Pane{ID: "%3", X: 0, Y: 5, Width: 50, Height: 11, Command: "cmd-c", Title: "title-c", Repo: "tw", Branch: "c"})}
	m := cardModel(60, 24, tile)
	tile.Layout.Geometry.Reference = Size{50, 16}
	rows := m.screenText()
	text := strings.Join(rows, "\n")
	for _, absent := range []string{"cmd-a", "tw · a"} {
		if strings.Contains(text, absent) {
			t.Errorf("a one-row box shows %q:\n%s", absent, text)
		}
	}
	b := rowWith(rows, 0, "cmd-b")
	if b < 0 || rowWith(rows, b+1, "tw · b") != b+1 {
		t.Errorf("the two-row box lacks command then where:\n%s", text)
	}
	c := rowWith(rows, 0, "title-c")
	if c < 0 || rowWith(rows, c+1, "cmd-c") != c+1 || rowWith(rows, c+2, "tw · c") <= c+2 {
		t.Errorf("the roomy box lacks title, command, then where below them:\n%s", text)
	}
	if rowWith(rows, 0, "title-a") < 0 {
		t.Errorf("the one-row box lost its title:\n%s", text)
	}
}
