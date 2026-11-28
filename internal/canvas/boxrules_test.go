package canvas

import (
	"image/color"
	"strings"
	"testing"

	"github.com/muesli/termenv"
)

// cheaper-pane-boxes (2026-11-27, Bob's pick of the open frame): neighbouring boxes share
// the one rule between them, the card's own border is the rule at the window's edge, and a
// rule takes the colour of the pane that owns it.

// splitCard is a window with one vertical and one horizontal split: an active agent pane
// waiting on the left, an idle glance pane over a working shell on the right.
func splitCard() *Tile {
	return &Tile{ID: "@72", Name: "split", Win: Size{120, 40}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 59, Height: 40, Active: true, Command: "claude", Status: "wait", StatusText: "PICK"},
		glancePane(":moot;ok:●2", "ok:● ai-kit", Pane{ID: "%2", X: 60, Y: 0, Width: 59, Height: 19, Command: "easymoot", Path: "/tmp"}),
		Pane{ID: "%3", X: 60, Y: 20, Width: 59, Height: 20, Command: "go", Status: "work", StatusText: "testing"})}
}

// cellAt finds the first cell of tile's card that holds glyph.
func cellAt(t *testing.T, tile *Tile, glyph string) (x, y int) {
	t.Helper()
	for y := 0; y < tile.Cache.Height(); y++ {
		for x := 0; x < tile.Cache.Width(); x++ {
			if c := tile.Cache.CellAt(x, y); c != nil && c.Content == glyph {
				return x, y
			}
		}
	}
	t.Fatalf("%q is not drawn on the card", glyph)
	return 0, 0
}

// Three panes across draw two rules between them, in place of six walls and two gaps, with no
// rule of their own against the card's border (the card's is the rule); the foot of the card
// takes a tee where a rule meets it.
func TestNeighbouringBoxesShareOneRule(t *testing.T) {
	rows := strings.Split(cardRows(t, legibilityWindow(), 0.6), "\n")
	first := rows[rowWith(rows, 0, "Claude Code")]
	if n := strings.Count(first, "┃") + strings.Count(first, "│"); n != 4 {
		t.Errorf("%d walls on the first row, want the card's two and the two shared rules:\n%s", n, strings.Join(rows, "\n"))
	}
	if strings.Contains(strings.Join(rows, "\n"), "┏") {
		t.Errorf("a box draws a corner of its own against the card's border:\n%s", strings.Join(rows, "\n"))
	}
	foot := rows[rowWith(rows, 0, "◢")]
	if !strings.Contains(foot, "┸") || !strings.Contains(foot, "┴") {
		t.Errorf("the card's foot has no tee under each shared rule (heavy beside the active pane, light after it): %q", foot)
	}
}

// The rules join: a horizontal rule meeting a vertical one makes a tee, heavy on the active
// pane's side.
func TestSharedRulesJoinWithTees(t *testing.T) {
	text := cardRows(t, splitCard(), 0.6)
	for _, want := range []string{"┠", "┤", "┸"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q where the rules meet:\n%s", want, text)
		}
	}
}

// A rule takes the colour of the pane that owns it: the active pane owns every rule it
// touches (heavy, in its state's colour), and a rule between two others belongs to the box
// below or to the right of it. The horizontal rule between the idle glance pane and the
// working shell is the shell's blue, not the glance pane's grey.
func TestARuleTakesTheColourOfItsOwner(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.TrueColor
	tile := splitCard()
	cardRows(t, tile, 0.6)
	x, y := cellAt(t, tile, "┠")
	if c := tile.Cache.CellAt(x, y); !sameColour(c.Style.Fg, colourOf(Looks[KindWait].Fill)) {
		t.Errorf("the junction on the active pane's rule is %v, want the active pane's %v", c.Style.Fg, colourOf(Looks[KindWait].Fill))
	}
	if c := tile.Cache.CellAt(x+1, y); !sameColour(c.Style.Fg, colourOf(Looks[KindWork].Fill)) {
		t.Errorf("the rule between the idle pane and the working one is %v, want the working pane's %v", c.Style.Fg, colourOf(Looks[KindWork].Fill))
	}
	if c := tile.Cache.CellAt(x, y-2); c.Content != "┃" || !sameColour(c.Style.Fg, colourOf(Looks[KindWait].Fill)) {
		t.Errorf("the active pane's own rule is %q in %v", c.Content, c.Style.Fg)
	}
}

// A lone pane's box has no rules of its own: its first line sits right under the title bar
// and its last row is the card's last row.
func TestALonePaneUsesTheCardsBorderForItsRules(t *testing.T) {
	tile := &Tile{ID: "@6", Name: "lone", Win: Size{120, 40}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 120, Height: 40, Active: true, Command: "zsh", Repo: "tw", Branch: "main"})}
	rows := strings.Split(cardRows(t, tile, 0.75), "\n")
	bar := rowWith(rows, 0, "@6")
	if !strings.Contains(rows[bar+1], "▸ zsh") || strings.ContainsAny(strings.Join(rows, ""), "┏┗┃") {
		t.Errorf("a lone pane draws rules of its own:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[rowWith(rows, 0, "◢")-1], "tw · main") {
		t.Errorf("the where line is not on the card's last row:\n%s", strings.Join(rows, "\n"))
	}
}

// A box pads its text a cell from its rules when it has twelve cells of text or more, and
// sets it flush below that: the cells a shared rule saves go to the text.
func TestABoxPadsFromTwelveCellsOfText(t *testing.T) {
	for _, c := range []struct {
		width int
		pad   bool
	}{{11, false}, {12, true}} {
		tile := &Tile{ID: "@6", Name: "lone", Win: Size{60, 20}, Panes: panes(
			Pane{ID: "%1", X: 0, Y: 0, Width: 60, Height: 20, Command: "zsh"})}
		tile.Layout.Geometry.Reference = Size{c.width, 5}
		tile.Cache.Resize(c.width+2, 8)
		tile.drawPanes(false, false)
		x, y := cellAt(t, tile, "z")
		if got := x - 1; (got == 1) != c.pad { // the cache's first column is the card's border
			t.Errorf("%d cells wide: the text starts %d cells in (row %d), padded %v want %v", c.width, got, y, got == 1, c.pad)
		}
	}
}

// A floating pane keeps a rule of its own, over the tiled boxes.
func TestAFloatingPaneKeepsItsOwnRule(t *testing.T) {
	tile := &Tile{ID: "@6", Name: "float", Win: Size{100, 30}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 100, Height: 30, Active: true, Command: "zsh"},
		Pane{ID: "%2", X: 20, Y: 8, Width: 50, Height: 12, Float: true, Command: "htop"})}
	text := cardRows(t, tile, 0.75)
	if n := strings.Count(text, "╭"); n != 2 {
		t.Errorf("%d top-left corners, want the card's and the floating pane's:\n%s", n, text)
	}
	if !strings.Contains(text, "htop") {
		t.Errorf("the floating pane's command is missing:\n%s", text)
	}
}

// The character for a cell by its arms: rounded light corners, heavy where the active
// pane's outline runs, and the mixed tees between.
func TestRuleGlyphs(t *testing.T) {
	for _, c := range []struct {
		arms [4]uint8 // up, down, left, right
		want string
	}{
		{[4]uint8{0, 1, 0, 1}, "╭"}, {[4]uint8{0, 1, 1, 0}, "╮"}, {[4]uint8{1, 0, 0, 1}, "╰"}, {[4]uint8{1, 0, 1, 0}, "╯"},
		{[4]uint8{0, 2, 0, 2}, "┏"}, {[4]uint8{2, 0, 2, 0}, "┛"},
		{[4]uint8{0, 0, 1, 1}, "─"}, {[4]uint8{1, 1, 0, 0}, "│"}, {[4]uint8{2, 2, 0, 0}, "┃"},
		{[4]uint8{1, 1, 0, 1}, "├"}, {[4]uint8{2, 2, 0, 1}, "┠"}, {[4]uint8{2, 2, 1, 1}, "╂"},
		{[4]uint8{0, 1, 1, 1}, "┬"}, {[4]uint8{1, 0, 1, 1}, "┴"}, {[4]uint8{2, 0, 1, 1}, "┸"}, {[4]uint8{1, 1, 1, 1}, "┼"},
	} {
		if got := ruleGlyph(c.arms); got != c.want {
			t.Errorf("arms %v draw %q, want %q", c.arms, got, c.want)
		}
	}
}

// drawsColour says some cell of tile's card has want for its text or its fill.
func drawsColour(tile *Tile, want color.Color) bool {
	for y := 0; y < tile.Cache.Height(); y++ {
		for x := 0; x < tile.Cache.Width(); x++ {
			if c := tile.Cache.CellAt(x, y); c != nil && (sameColour(c.Style.Fg, want) || sameColour(c.Style.Bg, want)) {
				return true
			}
		}
	}
	return false
}

// No pane vanishes from a mid card: a pane too small for rules and an inside still draws a
// cell in its state's colour, and a bigger one its command or mark (review H1, 2026-11-27: on a 120x40 window at 50% a working pane
// of 5 rows at the bottom, 4 at the top, 5 columns at the right or 3 at the left left no trace).
func TestASmallPaneKeepsACellOfItsState(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.TrueColor
	work := colourOf(Looks[KindWork].Fill)
	for _, edge := range []struct {
		name string
		max  int
		at   func(n int) (small, big Pane)
	}{
		{"bottom", 5, func(n int) (Pane, Pane) {
			return Pane{X: 0, Y: 40 - n, Width: 120, Height: n}, Pane{X: 0, Y: 0, Width: 120, Height: 40 - n - 1}
		}},
		{"top", 4, func(n int) (Pane, Pane) {
			return Pane{X: 0, Y: 0, Width: 120, Height: n}, Pane{X: 0, Y: n + 1, Width: 120, Height: 40 - n - 1}
		}},
		{"right", 5, func(n int) (Pane, Pane) {
			return Pane{X: 120 - n, Y: 0, Width: n, Height: 40}, Pane{X: 0, Y: 0, Width: 120 - n - 1, Height: 40}
		}},
		{"left", 3, func(n int) (Pane, Pane) {
			return Pane{X: 0, Y: 0, Width: n, Height: 40}, Pane{X: n + 1, Y: 0, Width: 120 - n - 1, Height: 40}
		}},
	} {
		for _, z := range []float64{0.5, 0.6, 0.75} {
			for n := 1; n <= edge.max; n++ {
				small, big := edge.at(n)
				small.ID, small.Command, small.Status, small.StatusText = "%2", "go", "work", "testing"
				big.ID, big.Command, big.Active = "%1", "claude", true
				tile := &Tile{ID: "@9", Name: "small", Win: Size{120, 40}, Panes: panes(big, small)}
				cardRows(t, tile, z)
				// Its state shows in its colour, or in its mark or its command in a box with room
				// for them (the active pane owns the rule they share, so a box under it has no
				// rule of its own to colour).
				if text := tile.Cache.String(); !drawsColour(tile, work) && !strings.Contains(text, "🔨") && !strings.Contains(text, "go") {
					t.Errorf("a %d-cell working pane at the %s of the window leaves no trace at %v:\n%s", n, edge.name, z, tile.Cache.String())
				}
			}
		}
	}
}

// A block always has a cell, whatever is claimed or clipped: one past the content's edge
// still draws one inside it (review H1's "never empty").
func TestABlockIsNeverEmpty(t *testing.T) {
	p := &Pane{ID: "%1"}
	for _, b := range []paneBox{{p, 10, 0, 2, 2}, {p, 0, 7, 3, 2}, {p, -1, -1, 2, 2}, {p, 4, 2, 2, 2}} {
		claims := map[[2]int]int{}
		b.eachCell(10, 5, func(x, y int) { claims[[2]int{x, y}] = 2 })
		got := b.block(10, 5, claims)
		if got.w < 1 || got.h < 1 || got.x < 0 || got.y < 0 || got.x+got.w > 10 || got.y+got.h > 5 {
			t.Errorf("block of %+v in a 10x5 content is %+v", b, got)
		}
	}
}
