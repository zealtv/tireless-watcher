package canvas

import (
	"fmt"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func TestMapBarFitBeforeZoomControls(t *testing.T) {
	// Level 0 carries the ❯ palette button; the narrowest level drops it, so a 40-cell
	// terminal keeps every other control (44 cells with it, 39 without, the gap between
	// the groups included: Fill and Fit both stay). The buttons are at the left, and the
	// view and zoom controls flush right (Bob, 2026-11-27).
	lefts := []string{" ◧    ❯ ", " ◧ "}
	right := " Focus   Fill  Fit   −   100%   + "
	for _, tc := range []struct{ width, level int }{{40, 1}, {43, 1}, {44, 0}, {80, 0}, {100, 0}, {187, 0}} {
		width := tc.width
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := mouseModel()
			m.Width = width
			for level := 0; level < 2; level++ {
				l, r := m.barPieces(level)
				var lt, rt strings.Builder
				for _, p := range l {
					lt.WriteString(p.text)
				}
				for _, p := range r {
					rt.WriteString(p.text)
				}
				if lt.String() != lefts[level] || rt.String() != right {
					t.Errorf("level %d: bar %q … %q, want %q … %q", level, lt.String(), rt.String(), lefts[level], right)
				}
			}
			m.markAll()
			m.compose()
			bar := strings.SplitN(ansi.Strip(m.view), "\n", 2)[0]
			want := lefts[tc.level]
			want += strings.Repeat(" ", width-ansi.StringWidth(want)-ansi.StringWidth(right)) + right
			if bar != want {
				t.Fatalf("rendered bar at width %d: %q, want %q", width, bar, want)
			}
		})
	}
}

// The right group stays where it is while the zoom changes: the percentage has a fixed
// field, so Focus, Fill, Fit and − do not move under the pointer as Bob zooms.
func TestMapBarRightGroupDoesNotMoveWithZoom(t *testing.T) {
	m, _ := mouseModel()
	m.Width = 100
	columns := func() map[string]int {
		m.markAll()
		m.compose()
		got := map[string]int{}
		for _, z := range m.bar {
			got[z.key] = z.x0
			if z.x1 > m.Width {
				t.Errorf("zone %q reaches column %d on a %d-cell bar", z.key, z.x1, m.Width)
			}
		}
		return got
	}
	base := columns()
	for _, z := range []float64{0.1, 0.5, 1, 1.5, 8} {
		m.Viewport.Zoom = z
		got := columns()
		for _, k := range []string{"focus", "fill", "fit", "zoom-out", "zoom-reset", "zoom-in"} {
			if got[k] != base[k] {
				t.Errorf("at zoom %v the %q button starts at column %d, not %d", z, k, got[k], base[k])
			}
		}
	}
	if base["zoom-in"]+ansi.StringWidth(" + ") != m.Width {
		t.Errorf("+ ends at column %d of %d: the group is not flush right", base["zoom-in"]+3, m.Width)
	}
	if base["sidebar"] != 0 || base["palette"] >= base["fill"] {
		t.Errorf("the left buttons moved: %v", base)
	}
}

// The width the program counts for a glyph must be the width the terminal draws,
// or every cell after it in a row shifts and the bar's click zones miss. x/ansi
// counts U+2630 (the trigram ☰) as two cells where terminals draw one, which is why
// the old menu button is ≡ (found by driving the real map in Ghostty on 2026-11-21); the
// sidebar and palette buttons, ◧ and ❯, count one cell here, and Bob chose them on 2026-11-27
// from captures of the real bar (his own terminal showed him one cell each).
func TestGlyphWidthsMatchTerminals(t *testing.T) {
	for _, g := range []struct {
		s    string
		want int
	}{
		{"≡", 1}, {"◧", 1}, {"❯", 1}, {"−", 1}, {"▸", 1}, {"◆", 1}, {"●", 1}, {"⏎", 1}, {"↑", 1}, {"↓", 1}, {"│", 1}, {"─", 1}, {"◢", 1},
	} {
		if got := ansi.StringWidth(g.s); got != g.want {
			t.Errorf("%q counts %d cells, terminals draw %d", g.s, got, g.want)
		}
	}
	for k, m := range Marks {
		if ansi.StringWidth(m.Emoji) != 2 {
			t.Errorf("%v mark %q is not two cells", k, m.Emoji)
		}
	}
}

// The ◧ button is on its own background, with no key hint beside it (Bob dropped the
// (^+]) hint on 2026-11-21; the launch popup teaches Ctrl+]). Clicking it opens and
// closes the sidebar, not the menu (sidebar-flat, 2026-11-26).
func TestSidebarButtonIsOneButton(t *testing.T) {
	m, _ := mouseModel()
	m.compose()
	var x0, x1 int
	for _, z := range m.bar {
		if z.key == "sidebar" {
			if x1 == 0 {
				x0 = z.x0
			}
			x1 = z.x1
		}
	}
	if x1-x0 != ansi.StringWidth(" ◧ ") {
		t.Fatalf("the menu zones cover %d cells, the button is %d", x1-x0, ansi.StringWidth(" ◧ "))
	}
	first := strings.SplitN(ansi.Strip(m.view), "\n", 2)[0]
	if !strings.HasPrefix(first, " ◧ ") || strings.Contains(first, "^+]") {
		t.Fatalf("bar starts %q", first)
	}
	var screen uv.Buffer
	screen.Resize(m.Width, m.Height)
	m.drawBar(&screen)
	a, mid := screen.CellAt(1, 0), screen.CellAt(10, 0)
	if sameColour(a.Style.Bg, mid.Style.Bg) {
		t.Errorf("button background: ◧ %v bar %v", a.Style.Bg, mid.Style.Bg)
	}
	for _, x := range []int{0, 1, 2} {
		clickTool(m, x, 0)
		if !m.sidebar.open || m.pal.open {
			t.Errorf("clicking column %d: sidebar open %v, menu open %v", x, m.sidebar.open, m.pal.open)
		}
		clickTool(m, x, 0)
		if m.sidebar.open {
			t.Errorf("a second click on column %d did not close the sidebar", x)
		}
	}
}

// While the stall notice shows it sits at the right edge, and the right group slides left
// of it, so the bar line keeps the shape and length it had when the group sat at the left
// (the stalled-reads PTY test sits near tmux's pty buffer;
// glean:keep-the-stall-notice-line-short). Every click zone follows its button.
func TestMapBarNoticeTakesTheRightEdge(t *testing.T) {
	m, _ := mouseModel()
	m.Width = 120
	m.notice = "tmux is not answering (2 of 5) · retrying"
	m.markAll()
	m.compose()
	bar := strings.SplitN(ansi.Strip(m.view), "\n", 2)[0]
	notice := " " + m.notice + " "
	if !strings.HasSuffix(bar, notice) || ansi.StringWidth(bar) != 120 {
		t.Fatalf("the notice is not at the right edge: %q", bar)
	}
	group := strings.TrimSuffix(bar, notice)
	if !strings.HasSuffix(group, " Focus   Fill  Fit   −   100%   + ") {
		t.Fatalf("the right group does not end where the notice starts: %q", group)
	}
	end := 120 - ansi.StringWidth(notice)
	for _, z := range m.bar {
		if z.key == "zoom-in" && z.x1 != end {
			t.Errorf("+ ends at column %d, the notice starts at %d", z.x1, end)
		}
		if z.x1 > end {
			t.Errorf("zone %q runs into the notice (to column %d of %d)", z.key, z.x1, end)
		}
	}
	// With the notice gone the group is flush right again.
	m.notice = ""
	m.markAll()
	m.compose()
	if bar := strings.SplitN(ansi.Strip(m.view), "\n", 2)[0]; !strings.HasSuffix(bar, "100%   + ") {
		t.Errorf("without the notice: %q", bar)
	}
}

// The filter's input and the status counts share the room the right group leaves, and give
// way in order (review L1): the match count goes first, then the start of the input's text
// (the end, where he is typing, stays), and with under 4 cells for it the input goes with its gap.
// The counts sit right of the group, flush right with two cells between (Bob, 2026-11-27:
// "move the indicator emojis to the right of the zoom controls"), and are left out when they
// would meet the left buttons or the input. No click zone overlaps another or leaves the bar.
func TestMapBarFilterAndCountsFit(t *testing.T) {
	const typed = "abcdefghijklmnop" // 16 cells
	for _, tc := range []struct {
		width  int
		text   string
		piece  string // the input as drawn; "" when it is left out
		count  string // the match count that shows, or "" for none
		counts bool   // the status counts show
	}{
		{44, typed, "", "", false},
		{46, typed, " /▏ ", "", false},
		{50, typed, " /…nop▏ ", "", false},
		{57, typed, " /…ghijklmnop▏ ", "", false},
		{62, typed, " /" + typed + "▏ ", "", false},
		{80, typed, " /" + typed + "▏ ", "0 of 3", false},
		{80, "", " /▏ ", "3 of 3", true},
		{120, typed, " /" + typed + "▏ ", "0 of 3", true},
	} {
		t.Run(fmt.Sprint(tc.width, "/", len(tc.text)), func(t *testing.T) {
			m, _ := mouseModel()
			m.Width = tc.width
			m.Tiles[0].Sig = Signals{Known: true, Output: 1000, Hook: KindWait}
			m.Tiles[0].Seen.Output = 1000
			m.Tiles[1].Sig = Signals{Known: true, BellFlag: true, Output: 1000, Hook: KindFail}
			m.Tiles[1].Seen.Output = 1000
			m.filter = filterState{open: true, text: tc.text}
			m.markAll()
			m.compose()
			bar := strings.SplitN(ansi.Strip(m.view), "\n", 2)[0]
			if ansi.StringWidth(bar) != tc.width {
				t.Fatalf("the bar is %d cells wide, want %d: %q", ansi.StringWidth(bar), tc.width, bar)
			}
			group := " Focus   Fill  Fit   −   100%   + "
			if tc.counts {
				group += "  " + "⏳1 ❌1"
			}
			if !strings.HasSuffix(bar, group) || !strings.HasPrefix(bar, " ◧ ") {
				t.Fatalf("the buttons moved or the counts are not after +: %q", bar)
			}
			if tc.piece == "" && strings.Contains(bar, "▏") {
				t.Errorf("the filter's input should be left out: %q", bar)
			}
			if tc.piece != "" && !strings.Contains(bar, tc.piece) {
				t.Errorf("the filter's input should read %q: %q", tc.piece, bar)
			}
			if tc.count == "" && strings.Contains(bar, " of 3") {
				t.Errorf("the match count should be dropped: %q", bar)
			}
			if tc.count != "" && !strings.Contains(bar, tc.count) {
				t.Errorf("the match count should read %q: %q", tc.count, bar)
			}
			counts := strings.Contains(bar, "⏳1 ❌1")
			if !tc.counts && strings.ContainsAny(bar, "⏳❌") {
				t.Errorf("part of the status counts shows where they have no room: %q", bar)
			}
			if counts != tc.counts {
				t.Errorf("the status counts show %v, want %v: %q", counts, tc.counts, bar)
			}
			var fill, prev int
			for _, z := range m.bar {
				if z.x0 < prev || z.x1 > tc.width {
					t.Errorf("zone %q at %d to %d overlaps the one before (ends %d) or leaves the bar", z.key, z.x0, z.x1, prev)
				}
				prev = z.x1
				if z.key == "fill" {
					fill = z.x0
				}
			}
			if tc.counts {
				// Flush right, two cells between: Fill starts 25 cells before the group's end.
				if want := tc.width - ansi.StringWidth("⏳1 ❌1") - 2 - 25; fill != want {
					t.Errorf("Fill is at %d, want %d with the counts after +: %q", fill, want, bar)
				}
			} else if want := tc.width - 25; fill != want {
				t.Errorf("Fill is at %d, want %d with no counts: %q", fill, want, bar)
			}
		})
	}
}

// The zoom group stays where it is when a count appears, vanishes or gains a digit: the
// counts have a field that grows to the widest seen and shrinks only on a resize, so a
// second click on + lands on + (review M4; Bob asked for the counts right of the controls).
func TestMapBarGroupDoesNotMoveWhenTheCountsChange(t *testing.T) {
	m, _ := mouseModel()
	m.Width = 120
	fillAt := func() int {
		m.markAll()
		m.compose()
		for _, z := range m.bar {
			if z.key == "fill" {
				return z.x0
			}
		}
		t.Fatal("no Fill button")
		return 0
	}
	barRow := func() string { return strings.SplitN(ansi.Strip(m.view), "\n", 2)[0] }
	say := func(a, b Kind) {
		for i, k := range []Kind{a, b} {
			m.Tiles[i].Sig = Signals{Known: true, Output: 1000, Hook: k}
			if k == KindNone {
				m.Tiles[i].Sig = Signals{Known: true, Output: 1000}
			}
			m.Tiles[i].Seen.Output = 1000
		}
	}
	say(KindNone, KindNone)
	bare := fillAt()
	say(KindWait, KindFail)
	wide := fillAt()
	if want := bare - ansi.StringWidth("⏳1 ❌1") - 2; wide != want {
		t.Fatalf("with the counts Fill is at %d, want %d: %q", wide, want, barRow())
	}
	counts := strings.Index(barRow(), "⏳1")
	say(KindWait, KindNone) // a count goes
	if got := fillAt(); got != wide {
		t.Errorf("a count went: Fill moved from %d to %d: %q", wide, got, barRow())
	}
	if got := strings.Index(barRow(), "⏳1"); got != counts {
		t.Errorf("the counts moved from %d to %d: %q", counts, got, barRow())
	}
	say(KindNone, KindNone) // all go
	if got := fillAt(); got != wide {
		t.Errorf("the counts went: Fill moved from %d to %d: %q", wide, got, barRow())
	}
	say(KindWait, KindFail) // and come back
	if got := fillAt(); got != wide {
		t.Errorf("the counts came back: Fill moved from %d to %d", wide, got)
	}
	// A resize lets the field shrink to what the counts need now.
	say(KindWait, KindNone)
	m.Width = 119
	if got, want := fillAt(), 119-ansi.StringWidth("⏳1")-2-25; got != want {
		t.Errorf("after a resize Fill is at %d, want %d: %q", got, want, barRow())
	}
	// Every click zone sits on its button while the field is wider than the counts.
	for _, z := range m.bar {
		if z.x1 > m.Width || z.x0 >= z.x1 {
			t.Errorf("zone %q at %d to %d", z.key, z.x0, z.x1)
		}
	}
}
