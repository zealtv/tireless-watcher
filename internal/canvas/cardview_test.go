package canvas

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// cardModel is a map with no tmux behind it: cards at fixed places, for drawing.
func cardModel(width, height int, tiles ...*Tile) *Model {
	m := &Model{Width: width, Height: height, Selected: -1, Dirty: true, columns: 3, tileSize: Size{50, 16}}
	for i, t := range tiles {
		t.Dirty = true
		if t.Layout.Geometry.Reference == (Size{}) {
			t.Layout.Geometry.Reference = Size{50, 14}
		}
		if t.Layout.Geometry.Position == (Point{}) {
			t.Layout.Geometry.Position = Point{1 + (i%3)*54, 1 + (i/3)*19}
		}
		t.Layout.Z = uint64(i + 1)
		t.Sig = Signals{Known: true}
		m.Tiles = append(m.Tiles, t)
	}
	return m
}

// screen is what the map shows, as plain text rows.
func (m *Model) screenText() []string {
	m.markAll()
	m.compose()
	var rows []string
	for _, r := range strings.Split(ansi.Strip(m.view), "\n") {
		rows = append(rows, strings.TrimRight(r, " "))
	}
	return rows
}

func panes(specs ...Pane) []Pane { return specs }

func cardFixture() (*Tile, *Tile) {
	two := &Tile{ID: "@1", Name: "tireless-watcher", Win: Size{187, 53}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 93, Height: 53, Active: true, Command: "claude", Title: "✳ Claude Code", Path: "/work/tw", Repo: "tw", Branch: "overview-cards"},
		Pane{ID: "%2", X: 94, Y: 0, Width: 93, Height: 53, Command: "easyloom", Path: "/work/tw", Repo: "tw", Branch: "overview-cards"})}
	four := &Tile{ID: "@2", Name: "Four corners", Win: Size{101, 32}, Panes: panes(
		Pane{ID: "%3", X: 0, Y: 0, Width: 50, Height: 16, Command: "zsh", Path: "/tmp"},
		Pane{ID: "%4", X: 51, Y: 0, Width: 50, Height: 16, Command: "cat", Active: true},
		Pane{ID: "%5", X: 0, Y: 17, Width: 50, Height: 15, Command: "tail", Dead: true},
		Pane{ID: "%6", X: 51, Y: 17, Width: 50, Height: 15, Command: "vim", Repo: "x", Branch: "main"})}
	return two, four
}

// A mid card says what runs in each pane, where (repository and branch), what the
// pane's program called itself, which pane is active and which has died.
func TestMidCardShowsItsPanes(t *testing.T) {
	two, four := cardFixture()
	m := cardModel(120, 44, two, four)
	m.Selected = 0
	text := strings.Join(m.screenText(), "\n")
	for _, want := range []string{
		"@1 tireless-watcher", "@2 Four corners", // title bars
		activeMark + " ✳ Claude Code", "claude", "easyloom", // the active pane's title leads, marked; commands
		"tw · overview-cards",                   // repo and branch
		"cat", "tail exited", "vim", "x · main", // the second card's four panes
		markFor(KindDead),         // the dead pane's mark
		"/tmp",                    // a pane outside a repository shows its directory
		boxActive[5], boxPlain[5], // heavy active rule, plain others
	} {
		if !strings.Contains(text, want) {
			t.Errorf("mid view lacks %q:\n%s", want, text)
		}
	}
	// Exactly one active box per card carries the marker.
	if n := strings.Count(text, activeMark); n != 2 {
		t.Errorf("%d active markers, want 2", n)
	}
}

// A far card is its name and state mark and nothing of its panes.
func TestFarCardShowsNameAndMarkOnly(t *testing.T) {
	two, four := cardFixture()
	m := cardModel(120, 44, two, four)
	four.Sig.BellFlag = true
	m.zoomTo(0.25, 0, 0)
	m.relayout()
	if !two.far || !four.far || two.level() != LevelFar {
		t.Fatalf("not far at 25%%: %v %v", two.disp, four.disp)
	}
	text := strings.Join(m.screenText(), "\n")
	for _, want := range []string{"@1", "@2", markFor(KindBell)} {
		if !strings.Contains(text, want) {
			t.Errorf("far view lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"claude", "easyloom", boxPlain[0], boxActive[0]} {
		if strings.Contains(text, not) {
			t.Errorf("far view shows pane detail %q:\n%s", not, text)
		}
	}
	m.resetZoom()
	m.relayout()
	// The fixture's 50x14 content reaches the near size (minNearW x minNearH) at
	// 100% and falls to mid below it.
	if two.far || two.level() != LevelNear {
		t.Fatalf("not near at 100%%: far=%v disp %v", two.far, two.disp)
	}
	m.zoomTo(0.75, 0, 0)
	m.relayout()
	if two.far || two.level() != LevelMid {
		t.Fatalf("not mid at 75%%: far=%v near=%v disp %v", two.far, two.near, two.disp)
	}
}

// Pane boxes stay within the content and its border (a box's rule at the window's edge
// is the card's border, a cell outside the content) and number one per pane, for real
// layouts at every size a card can be; where the content has room (at least 30x12 here,
// so five stacked panes get two rows each) the text areas inside their rules never overlap
// either, and two boxes share at most the rule between them. A smaller card than it has
// panes cannot give each its own cell, and the later box draws over the earlier.
func TestPaneBoxesStayInsideAndApart(t *testing.T) {
	layouts := []string{
		"b25f,120x40,0,0,5",
		"c0e2,120x40,0,0{60x40,0,0,0,59x40,61,0,1}",
		"95e4,120x40,0,0{60x40,0,0,0,59x40,61,0[59x20,61,0,1,59x19,61,21,2]}",
		"ffff,101x32,0,0[101x16,0,0{50x16,0,0,0,50x16,51,0,1},101x15,0,17{50x15,0,17,2,50x15,51,17,3}]",
		"ffff,187x53,0,0{30x53,0,0,0,31x53,31,0[31x10,31,0,1,31x10,31,11,2,31x10,31,22,3,31x10,31,33,4,31x9,31,44,5],62x53,63,0{62x26,63,0,6,62x26,63,27,7},61x53,126,0,8}",
	}
	for _, layout := range layouts {
		l, err := parseWindowLayout(layout)
		if err != nil {
			t.Fatal(err)
		}
		var ps []Pane
		for _, r := range l.Panes {
			ps = append(ps, Pane{ID: r.ID, X: r.X, Y: r.Y, Width: r.Width, Height: r.Height})
		}
		for w := minContentWidth; w <= 120; w += 7 {
			for h := minContentHeight; h <= 40; h += 3 {
				boxes := paneBoxes(Size{l.Width, l.Height}, ps, w, h)
				if len(boxes) != len(ps) {
					t.Fatalf("%s at %dx%d: %d boxes for %d panes", layout, w, h, len(boxes), len(ps))
				}
				roomy := w >= 30 && h >= 12
				taken := map[[2]int]string{}
				for _, b := range boxes {
					if b.x < -1 || b.y < -1 || b.w < 2 || b.h < 2 || b.x+b.w > w+1 || b.y+b.h > h+1 {
						t.Fatalf("%s at %dx%d: box %s at %d,%d %dx%d leaves the content", layout, w, h, b.p.ID, b.x, b.y, b.w, b.h)
					}
					if roomy && (b.w < 3 || b.h < 3) {
						t.Fatalf("%s at %dx%d: box %s at %d,%d %dx%d has no cell inside its rules", layout, w, h, b.p.ID, b.x, b.y, b.w, b.h)
					}
					for y := b.y + 1; y < b.y+b.h-1; y++ {
						for x := b.x + 1; x < b.x+b.w-1; x++ {
							if other, clash := taken[[2]int{x, y}]; clash && roomy {
								t.Fatalf("%s at %dx%d: boxes %s and %s overlap at %d,%d", layout, w, h, other, b.p.ID, x, y)
							}
							taken[[2]int{x, y}] = b.p.ID
						}
					}
				}
			}
		}
	}
}

// Drawing a card with no panes, an unreadable layout, or text a program chose
// (controls, wide glyphs, escape sequences) cannot panic or leak controls.
func TestCardsSurviveStrangeInput(t *testing.T) {
	odd := &Tile{ID: "@1", Name: "x\x1b[31m界", Win: Size{80, 24}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 80, Height: 24, Active: true, Command: "a\x1b]0;evil\x07b", Title: "t\x1b[2Jitle 🪡界", Path: "/a/\x1b[0m/b", Repo: "r\x1b[1m", Branch: "界\x1b"})}
	empty := &Tile{ID: "@2", Name: "none"}
	m := cardModel(100, 30, odd, empty)
	for _, z := range zoomSteps {
		m.Viewport.Zoom = z
		m.markAll()
		for _, row := range m.screenText() {
			if strings.ContainsAny(row, "\x1b\x07") {
				t.Fatalf("a control reached the screen at %v: %q", z, row)
			}
		}
	}
}

// A new card has the grid's width and the window's shape: a window of W x H cells
// gets w x h cells with h = w*H/W, kept within the grid row and above the minimum.
func TestCardSizeFollowsTheWindowsShape(t *testing.T) {
	m := &Model{columns: 3, tileSize: Size{57, 21}}
	for _, tc := range []struct {
		win  Size
		want Size
	}{
		{Size{187, 53}, Size{57, 16}}, // a full terminal
		{Size{100, 32}, Size{57, 18}}, // the fixture's smaller windows
		{Size{80, 24}, Size{57, 17}},  // the classic
		{Size{57, 21}, Size{57, 21}},  // exactly the grid's shape
		{Size{60, 60}, Size{57, 21}},  // very tall: capped at the grid row
		{Size{400, 10}, Size{57, 6}},  // very wide: at least the mid-detail height
		{Size{}, Size{57, 21}},        // size unknown: the grid's own
		{Size{0, 30}, Size{57, 21}},
	} {
		if got := m.cardSize(tc.win); got != tc.want {
			t.Errorf("window %v: card %v, want %v", tc.win, got, tc.want)
		}
	}
}

// Once the map knows its terminal, a new card takes the terminal's shape whatever
// size tmux reports for its window (Bob enters a window and it fills his client).
func TestCardSizeFollowsTheMapsTerminal(t *testing.T) {
	for _, tc := range []struct {
		term, win Size
		want      Size
	}{
		{Size{187, 53}, Size{80, 24}, Size{57, 16}},  // a detached 80x24 window still gets the screen's shape
		{Size{187, 53}, Size{}, Size{57, 16}},        // window size unknown
		{Size{120, 50}, Size{187, 53}, Size{57, 24}}, // taller screen: capped at the grid row
		{Size{300, 40}, Size{80, 24}, Size{57, 8}},   // wide screen
		{Size{500, 12}, Size{80, 24}, Size{57, 6}},   // very wide: the floor
	} {
		m := &Model{Width: tc.term.Width, Height: tc.term.Height, columns: 3, tileSize: Size{57, 24}}
		got := m.cardSize(tc.win)
		if got != tc.want {
			t.Errorf("terminal %v window %v: card %v, want %v", tc.term, tc.win, got, tc.want)
		}
	}
	m := &Model{Width: 187, Height: 53, columns: 3, tileSize: Size{57, 21}}
	c := m.cardSize(Size{80, 24})
	if got, want := float64(c.Width)/float64(c.Height), 187.0/53; got < want*0.95 || got > want*1.05 {
		t.Errorf("card %v has shape %.2f, terminal %.2f", c, got, want)
	}
}

// The first arrangement is a grid whose rows are as tall as their tallest card.
func TestInitialGridRowsFollowTheirTallestCard(t *testing.T) {
	m := &Model{columns: 3, tileSize: Size{57, 21}}
	wins := []Size{{187, 53}, {100, 32}, {80, 24}, {187, 53}, {187, 53}, {187, 53}, {187, 53}}
	var cards []*Tile
	for _, w := range wins {
		c := &Tile{Win: w}
		m.place(c, nil, true)
		cards = append(cards, c)
	}
	row1 := max(cards[0].Layout.Geometry.Reference.Height, cards[1].Layout.Geometry.Reference.Height, cards[2].Layout.Geometry.Reference.Height) // 18
	if row1 != 18 {
		t.Fatalf("setup: tallest card of row 1 is %d", row1)
	}
	for i, c := range cards {
		wantX := (i%3)*(57+4) + 1
		wantY := 1
		switch {
		case i >= 6:
			wantY = 1 + (row1 + gridRowGap) + (16 + gridRowGap)
		case i >= 3:
			wantY = 1 + row1 + gridRowGap
		}
		if got := c.Layout.Geometry.Position; got != (Point{wantX, wantY}) {
			t.Errorf("card %d at %v, want %v", i, got, Point{wantX, wantY})
		}
	}
}
