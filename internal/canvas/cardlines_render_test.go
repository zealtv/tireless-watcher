package canvas

import (
	"strings"
	"testing"
)

// rowWith is the index of the first screen row at or after from containing s, or -1.
func rowWith(rows []string, from int, s string) int {
	for i := from; i < len(rows); i++ {
		if strings.Contains(rows[i], s) {
			return i
		}
	}
	return -1
}

// A pane box reads title, then command, then repository · branch (Bob, 2026-11-27: "the
// application should be closer to the header", the folder and branch "bottom-aligned"). Where
// the box has rows to spare the where line is not on the row under the command but at the
// box's bottom (TestWhereLineSitsOnTheBoxsBottomRow).
func TestMidCardOrdersTitleCommandRepo(t *testing.T) {
	two, four := cardFixture()
	m := cardModel(120, 44, two, four)
	rows := m.screenText()
	title := rowWith(rows, 0, "✳ Claude Code")
	command := rowWith(rows, title+1, "claude")
	where := rowWith(rows, command+1, "tw · overview-cards")
	if title < 0 || command != title+1 || where <= command {
		t.Fatalf("title row %d, command row %d, where row %d; want title, command under it, where below:\n%s", title, command, where, strings.Join(rows, "\n"))
	}
	// A pane whose program set no title starts with its command; the directory, outside a
	// repository, comes after it.
	dir := rowWith(rows, 0, "/tmp")
	if zsh := rowWith(rows, 0, "zsh"); dir < 0 || zsh < 0 || zsh >= dir {
		t.Errorf("a pane with no title shows its command and then its directory; zsh row %d, /tmp row %d:\n%s", zsh, dir, strings.Join(rows, "\n"))
	}
	// The command line sits above the repo line in a pane without a title too.
	where = rowWith(rows, 0, "x · main")
	if vim := rowWith(rows, 0, "vim"); where < 0 || vim < 0 || vim >= where {
		t.Errorf("vim row %d, repo line row %d; want the command above the repo line:\n%s", vim, where, strings.Join(rows, "\n"))
	}
}

// With rows to spare a pane's where line sits on the bottom row of its box, whatever is
// above it: a shell at a prompt shows its command at the top and its folder and branch at
// the foot. A box with no row to spare shows it right under the command.
func TestWhereLineSitsOnTheBoxsBottomRow(t *testing.T) {
	rows := cardRows(t, defaultsShell(), 0.75)
	lines := strings.Split(strings.TrimRight(rows, "\n"), "\n")
	where := rowWith(lines, 0, "tireless-watcher · main")
	command := rowWith(lines, 0, "zsh")
	bar := rowWith(lines, 0, "@6")
	foot := rowWith(lines, 0, "◢") // the card's own border is the box's foot
	if command < 0 || where < 0 || bar < 0 || foot < 0 {
		t.Fatalf("missing a line:\n%s", rows)
	}
	if command != bar+1 || where != foot-1 {
		t.Errorf("command on row %d under the title bar on row %d, where on row %d, card foot on row %d; want the command right under the bar and the where line on the last row:\n%s", command, bar, where, foot, rows)
	}
}

// A pane whose only line is its where line (a version the map cannot name is no command, and the
// pane has no title) keeps it on its head row, with the active marker: bottom-aligning is for a
// where line under others (the len(lines) > 1 guard in drawPane). "3.12" is not a version the
// Claude detector takes for Claude Code, so commandLine has no text for it.
func TestLoneWhereLineStaysOnTheHeadRow(t *testing.T) {
	tile := &Tile{ID: "@8", Name: "odd", Win: Size{120, 40}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 120, Height: 40, Active: true, Command: "3.12", Repo: "r", Branch: "b", Path: "/tmp/r"})}
	if lines := tile.paneBody(&tile.Panes[0]); len(lines) != 1 || lines[0].role != roleWhere {
		t.Fatalf("fixture: lines %+v, want the where line alone", lines)
	}
	lines := strings.Split(cardRows(t, tile, 0.75), "\n")
	head := rowWith(lines, 0, "@8") // the title bar: the box's own top rule is the card's
	if head < 0 || !strings.Contains(lines[head+1], "▸ r · b") {
		t.Errorf("the lone where line is not on the head row:\n%s", strings.Join(lines, "\n"))
	}
}

// The status text takes a spare row right under the command, and the where line stays on the
// box's bottom row (the status text ranks below it, so a short box drops the text first:
// TestStatusTextTakesOnlySpareRows).
func TestStatusTextSitsUnderTheCommandAndWhereStaysAtTheFoot(t *testing.T) {
	tile := defaultsShell()
	tile.Panes[0].Path = "/home/user/repos/tireless-watcher"
	tile.Panes[0].Status, tile.Panes[0].StatusText = "work", "running the tests now"
	m := cardModel(178, 54, tile)
	tile.Layout.Geometry.Reference = Size{90, 28}
	tile.Layout.Geometry.Position = Point{1, 1}
	m.zoomTo(0.75, 0, 0)
	m.relayout()
	rows := m.screenText()
	command, text := rowWith(rows, 0, "zsh"), rowWith(rows, 0, "running the tests")
	where, foot := rowWith(rows, 0, "tireless-watcher · main"), rowWith(rows, 0, "◢") // the card's border is the foot
	if command < 0 || text != command+1 || where != foot-1 {
		t.Errorf("command row %d, status text row %d, where row %d, foot row %d:\n%s", command, text, where, foot, strings.Join(rows, "\n"))
	}
}
