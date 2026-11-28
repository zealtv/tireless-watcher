package canvas

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/muesli/termenv"
)

// Glance on far cards (glance-on-far-cards, then glance-legibility item 1): bands on
// the far card's body: the headline's row, then one line per glance pane, its badge
// line. A pane with a list and no badge line gets its marks strip, one row. A far card
// never deals list rows (Bob, 2026-11-27: "the far glance should be one line per app").

// farBody draws tile's far body in width cells and rows rows with tile's own headline
// and returns the rows as text, trailing space cut.
func farBody(tile *Tile, width, rows int, dim bool) []string {
	ch := chromeFor(tile.Status, false, dim)
	tile.Cache.Resize(width+2, rows+1)
	for y := 0; y <= rows; y++ {
		for x := 0; x < width+2; x++ {
			put(&tile.Cache, x, y, " ", uv.Style{Bg: ch.Fill})
		}
	}
	tile.drawFar(ch, width, rows, dim)
	out := make([]string, 0, rows)
	for y := 1; y <= rows; y++ {
		out = append(out, strings.TrimRight(rowOf(tile, y)[1:], " "))
	}
	return out
}

// farLoom is the tour's loom window: a shell and the loom pane carrying a glance, and
// the window's own headline.
func farLoom(far, mid string) *Tile {
	tile := glanceFixture(far, mid)
	return sayStatus(tile, KindWait, "review tour-polish")
}

// sayStatus is tile.say with the status a refresh would work out from it.
func sayStatus(tile *Tile, kind Kind, text string) *Tile {
	tile.say(kind, text, "")
	tile.Status.Hook, tile.Status.Voice = kind, tile.Sig.Voice
	return tile
}

// moot and hog are two panes of one window, each with a glance (the design note's @0).
func farMootAndHog(hogFar, hogMid string) *Tile {
	return &Tile{ID: "@0", Name: "easymoot", Win: Size{120, 40}, Panes: panes(
		glancePane(":moot;ok:● 2;quiet:●? 1", "ok:● ai-kit · run glance;ok:● coordinator · waiting;quiet:● tireless-watcher · 3d", Pane{ID: "%1", X: 0, Y: 0, Width: 60, Height: 40, Active: true, Command: "easymoot"}),
		glancePane(hogFar, hogMid, Pane{ID: "%2", X: 61, Y: 0, Width: 59, Height: 40, Command: "easyhog"}))}
}

func joined(rows []string) string { return "\n" + strings.Join(rows, "\n") + "\n" }

// One glance pane at 33%: the badge line and no list row, however many rows are left.
func TestFarBandsDealtHeadlineAndBadgeLineOnly(t *testing.T) {
	tile := farLoom(tourFar, tourMid+";ok:● a;ok:● b")
	got := farBody(tile, 15, 4, false)
	want := []string{"review", "tour-polish", "loom ◐2 ●1 ‖1", ""}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("33%% body:%s\nwant:%s", joined(got), joined(want))
	}
	for rows := 1; rows <= 8; rows++ {
		for _, row := range farBody(tile, 15, rows, false) {
			if strings.Contains(row, "tour-polish") && strings.Contains(row, "◐ ") || strings.Contains(row, "+") {
				t.Errorf("%d rows: a list row on a far card: %q", rows, row)
			}
		}
	}
	// 25%: one row fewer on a card of 11 cells: the headline, then the badge line.
	got = farBody(tile, 11, 2, false)
	want = []string{"review tou…", "loom ◐2 ●1"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("25%% body:%s\nwant:%s", joined(got), joined(want))
	}
	// 20%: the headline outlasts the badge line.
	got = farBody(tile, 8, 1, false)
	if len(got) != 1 || !strings.HasPrefix(got[0], "review") {
		t.Errorf("one row: %q", got)
	}
}

// Rows drop from the bottom: at every height the rows shown are a prefix of the
// tallest, headline first and the badge line after it.
func TestFarBandsDropFromTheBottom(t *testing.T) {
	tile := sayStatus(farLoom(tourFar, tourMid), KindWait, "review")
	full := farBody(tile, 15, 6, false)
	if strings.Join(full[:2], "|") != "review|loom ◐2 ●1 ‖1" || full[2] != "" {
		t.Fatalf("tall body:%s", joined(full))
	}
	for rows := 1; rows < 6; rows++ {
		got := farBody(tile, 15, rows, false)
		for i := range got {
			if got[i] != full[i] {
				t.Errorf("%d rows: row %d is %q, tall body has %q", rows, i, got[i], full[i])
			}
		}
		if rows >= 2 && !strings.HasPrefix(got[1], "loom") {
			t.Errorf("%d rows: no badge line under the headline:%s", rows, joined(got))
		}
	}
}

// Two glance panes: one line each, in layout order, the badge lines (the design
// note's @0 card, as Bob cut it on 2026-11-27: "one line per app ie moot 2 ?1 / hog o3 >2").
func TestFarBandsTwoPanesOneLineEach(t *testing.T) {
	tile := farMootAndHog(":hog;ok:● 2;other:◇ 3", "ok:● ai-kit  10:52;ok:● tireless-watch 11:05;other:◇ coordinator 11:20")
	sayStatus(tile, KindWait, "3 new in moot")
	got := farBody(tile, 15, 6, false)
	want := []string{"3 new in moot", "moot ●2 ●?1", "hog ●2 ◇3", "", "", ""}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("body:%s\nwant:%s", joined(got), joined(want))
	}
	// The deal: moot's badge, hog's badge, and no list row, however many rows are left.
	bs := tile.farGlance()
	if len(bs) != 2 {
		t.Fatalf("%d bands", len(bs))
	}
	left := dealFarGlance(bs, 5)
	if left != 3 || !bs[0].badge || !bs[1].badge || bs[0].rows != 0 || bs[1].rows != 0 {
		t.Errorf("deal %+v left %d", bs, left)
	}
	// Two: the second pane's badge line drops before the first pane's.
	got = farBody(tile, 15, 2, false)
	if got[1] != "moot ●2 ●?1" {
		t.Errorf("two rows:%s", joined(got))
	}
}

// A glance pane beside an agent: the agent's headline stays on the top row and the
// pane with no glance adds nothing.
func TestFarBandsBesideAnAgent(t *testing.T) {
	tile := farLoom(tourFar, tourMid)
	tile.Panes[0].Command = "claude"
	sayStatus(tile, KindWork, "claude working")
	got := farBody(tile, 15, 4, false)
	if got[0] != "claude working" || got[1] != "loom ◐2 ●1 ‖1" || got[2] != "" {
		t.Errorf("body:%s", joined(got))
	}
}

// With a meter, the window still keeps the one meter row first; the bands follow it.
func TestFarBandsFollowTheMeterRow(t *testing.T) {
	tile := farLoom(tourFar, tourMid)
	tile.Panes[0].Meters = "5h:4:76;wk:93:80"
	got := farBody(tile, 15, 4, false)
	if !strings.HasPrefix(got[0], "review") || !strings.Contains(got[2], "%") || !strings.HasPrefix(got[3], "loom") {
		t.Errorf("body:%s", joined(got))
	}
	three := farBody(tile, 15, 3, false)
	if !strings.Contains(three[1], "%") || !strings.HasPrefix(three[2], "loom") {
		t.Errorf("three rows want headline, one meter, badge line:%s", joined(three))
	}
}

// A pane with a list and no far option has one row: its marks side by side, and the
// rest counted. This is all the list a far card shows.
func TestFarBandsFallBackToTheMarksStrip(t *testing.T) {
	tile := farLoom("", "ok:● a;ok:● b;other:◇ c;other:◇ d;ok:● e;ok:● f")
	got := farBody(tile, 15, 2, false)
	if got[1] != "●●◇◇●●" {
		t.Errorf("one row, all six marks fit:%s", joined(got))
	}
	got = farBody(tile, 5, 2, false)
	if got[1] != "●● +4" {
		t.Errorf("one row, 5 cells:%s", joined(got))
	}
	// Rows to spare change nothing: still the one strip row, never the list's rows.
	got = farBody(tile, 15, 4, false)
	if got[2] != "●●◇◇●●" || got[3] != "" {
		t.Errorf("rows to spare:%s", joined(got))
	}
	// One row for one entry is that row, not a strip.
	one := farLoom("", "ok:● alone")
	if got := farBody(one, 15, 2, false); got[1] != "● alone" {
		t.Errorf("a one-row list:%s", joined(got))
	}
	// Past what the map keeps: those rows count in the "+N" too.
	var many []string
	for i := 0; i < 20; i++ {
		many = append(many, "ok:● x")
	}
	big := farLoom("", strings.Join(many, ";"))
	if got := farBody(big, 15, 2, false); got[1] != "●●●●●●●●●●●● +8" {
		t.Errorf("a long list as marks:%s", joined(got))
	}
}

// A list-only pane gets its strip after every badge line has its row.
func TestFarBandsListOnlyPaneGetsAStripAfterTheBadgeLines(t *testing.T) {
	tile := farMootAndHog("", "ok:● one;other:◇ two;other:◇ three")
	sayStatus(tile, KindWait, "3 new in moot")
	got := farBody(tile, 15, 4, false)
	if got[0] != "3 new in moot" || got[1] != "moot ●2 ●?1" || got[2] != "●◇◇" || got[3] != "" {
		t.Errorf("body:%s", joined(got))
	}
	// Rows short: moot's badge line outlasts hog's strip.
	got = farBody(tile, 15, 2, false)
	if got[1] != "moot ●2 ●?1" {
		t.Errorf("two rows:%s", joined(got))
	}
}

// Bands sit on the box ground; the headline, and any row left over, keep the state's
// fill. The mark takes the role's colour, and a card behind another takes the dim ones.
func TestFarBandsDrawOnTheBoxGround(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.TrueColor
	for _, dim := range []bool{false, true} {
		tile := sayStatus(farLoom(tourFar, tourMid), KindWait, "review")
		farBody(tile, 15, 6, dim)
		ch := chromeFor(tile.Status, false, dim)
		bg := colourOf(paneBodyBg)
		if got := tile.Cache.CellAt(1, 1).Style.Bg; got != ch.Fill {
			t.Errorf("dim %v: the headline row's ground is %v, want the state's fill %v", dim, got, ch.Fill)
		}
		for _, y := range []int{2} {
			for x := 1; x < 16; x++ {
				if got := tile.Cache.CellAt(x, y).Style.Bg; got != bg {
					t.Fatalf("dim %v: cell (%d,%d) ground %v, want the box ground", dim, x, y, got)
				}
			}
		}
		if got := tile.Cache.CellAt(1, 3).Style.Bg; got != ch.Fill {
			t.Errorf("dim %v: a row left over has ground %v, want the state's fill", dim, got)
		}
		cs := glanceColours(dim)
		busy := tile.Cache.CellAt(6, 2) // "loom ◐2": the mark
		if busy.Content != "◐" || busy.Style.Fg != cs[glanceBusy] {
			t.Errorf("dim %v: busy mark %q in %v, want %v", dim, busy.Content, busy.Style.Fg, cs[glanceBusy])
		}
		if dim && cs[glanceBusy] == glanceColours(false)[glanceBusy] {
			t.Errorf("the dim colours equal the normal ones")
		}
	}
}

// Under NO_COLOR the bands are marks and text alone.
func TestFarBandsWithoutColour(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.Ascii
	tile := farLoom(tourFar, tourMid)
	got := farBody(tile, 15, 4, false)
	if got[2] != "loom ◐2 ●1 ‖1" {
		t.Errorf("body:%s", joined(got))
	}
	if c := tile.Cache.CellAt(1, 3).Style; c.Fg != nil || c.Bg != nil {
		t.Errorf("a colour under NO_COLOR: %+v", c)
	}
}

// With TW_MARKS=ascii the default marks and the strip draw their ASCII stand-ins.
func TestFarBandsInASCIIMarks(t *testing.T) {
	saved := asciiMarks
	t.Cleanup(func() { asciiMarks = saved })
	asciiMarks = true
	tile := farLoom(":loom;busy:2;ok:1", "ok:a;busy:b;bad:c")
	got := farBody(tile, 15, 4, false)
	if got[2] != "loom >2 *1" {
		t.Errorf("body:%s", joined(got))
	}
	if strip := farLoom("", "ok:a;busy:b;bad:c"); farBody(strip, 15, 2, false)[1] != "*>x" {
		t.Errorf("strip:%s", joined(farBody(strip, 15, 2, false)))
	}
}

// A dead pane's glance, and one repeated word for word by a window option, draw once.
func TestFarBandsSkipDeadAndRepeatedPanes(t *testing.T) {
	tile := farLoom(tourFar, tourMid)
	tile.Panes[0] = glancePane(tourFar, tourMid, tile.Panes[0]) // the window option reads on both panes
	if bs := tile.farGlance(); len(bs) != 1 {
		t.Errorf("a repeated glance has %d bands", len(bs))
	}
	tile.Panes[0].Dead, tile.Panes[1].Dead = true, true
	if bs := tile.farGlance(); bs != nil {
		t.Errorf("dead panes have bands: %v", bs)
	}
}

// A glance sets no state: the far card's fill, mark and headline are the window's own.
func TestFarGlanceSetsNoState(t *testing.T) {
	plain := farLoom("", "")
	with := farLoom(":loom;bad:✗ 3", "bad:✗ broken")
	if a, b := chromeFor(plain.Status, false, false), chromeFor(with.Status, false, false); a != b {
		t.Errorf("a glance changed the card's chrome:\n%+v\n%+v", a, b)
	}
}

// A window with no glance pane draws as it did, and costs nothing new: no band is
// worked out, and nothing is allocated for it.
func TestFarCardWithoutGlanceCostsNothingNew(t *testing.T) {
	tile, _ := cardFixture()
	sayStatus(tile, KindWait, "review")
	if bs := tile.farGlance(); bs != nil {
		t.Fatalf("bands %v", bs)
	}
	if n := testing.AllocsPerRun(50, func() { _ = tile.farGlance() }); n != 0 {
		t.Errorf("farGlance allocates %v times on a card with no glance", n)
	}
	if got := tile.glanceLine(); got != "" {
		t.Errorf("glanceLine %q", got)
	}
	if n := testing.AllocsPerRun(50, func() { _ = tile.glanceLine() }); n != 0 {
		t.Errorf("glanceLine allocates %v times on a card with no glance", n)
	}
	// The far body draws with the allocations it had on 35802aa, before this stitch: 21
	// for this card (a meter, a headline, a ready line), 22 under -race, counted there.
	tile.Panes[0].Meters = "5h:4:76;wk:93:80"
	tile.Sig.Idle = "fix-flake +2 queued"
	sayStatus(tile, KindWait, "review")
	ch := chromeFor(tile.Status, false, false)
	tile.Cache.Resize(17, 6)
	limit := 21.0
	if raceBuild {
		limit = 22 // the same draw on 35802aa counts 22 under -race
	}
	if n := testing.AllocsPerRun(100, func() { tile.drawFar(ch, 15, 5, false) }); n > limit {
		t.Errorf("the far body allocates %v times on a card with no glance, %v on master", n, limit)
	}
}

// The sidebar's second line stays the headline; with none, it is the first glance
// pane's badge line; a widget keeps the text its program published.
func TestSidebarSecondLineFallsBackToTheBadgeLine(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6}, [4]int{50, 0, 20, 6}, [4]int{75, 0, 20, 6})
	for i := range m.Tiles {
		m.Tiles[i].Win = Size{120, 40}
	}
	say(m, m.Tiles[0], KindWait, "run tests? race suite", 0)
	m.Tiles[0].Panes = panes(glancePane(tourFar, tourMid, Pane{ID: "%1", X: 0, Y: 0, Width: 120, Height: 40}))
	m.Tiles[1].Panes = panes(glancePane(tourFar, tourMid, Pane{ID: "%2", X: 0, Y: 0, Width: 120, Height: 40}))
	say(m, m.Tiles[2], KindWork, "5h 23% · wk 46%", 0)
	m.Tiles[2].Sig.Voice.Widget = true
	m.Tiles[2].Panes = panes(glancePane(tourFar, tourMid, Pane{ID: "%3", X: 0, Y: 0, Width: 120, Height: 40}))
	m.Tiles[3].Panes = panes(glancePane("", "ok:● a;other:◇ b;ok:● c", Pane{ID: "%4", X: 0, Y: 0, Width: 120, Height: 40}))
	m.refreshStatuses()
	m.markAll()
	ls := lines(m)
	if !strings.Contains(ls[2], "run tests? race suite") || strings.Contains(ls[2], "loom") {
		t.Errorf("a headline stays the second line: %q", ls[2])
	}
	if !strings.Contains(ls[4], "loom ◐2 ●1 ‖1") {
		t.Errorf("no headline: want the badge line, got %q", ls[4])
	}
	if !strings.Contains(ls[6], "5h 23% · wk 46%") || strings.Contains(ls[6], "loom") {
		t.Errorf("a widget keeps its published text: %q", ls[6])
	}
	if !strings.Contains(ls[8], "●◇●") {
		t.Errorf("a list with no badge line says its marks: %q", ls[8])
	}
	// Tile.headline is the one place that decides it.
	if got := m.Tiles[0].headline(chromeFor(m.Tiles[0].Status, false, false)); got != "run tests? race suite" {
		t.Errorf("headline %q", got)
	}
}

func TestBadgeAndStripText(t *testing.T) {
	for _, c := range []struct{ far, mid, badge, strip string }{
		{tourFar, tourMid, "loom ◐2 ●1 ‖1", "◐●‖"},
		{":loom;ok:ready;bad:3x", "ok:● a;:heading;bad:✗ b", "loom ● ready ✗3x", "●✗ +1"},
		{"", "ok:● a;other:◇ b", "", "●◇"},
	} {
		g := parseGlance(c.far, c.mid)
		if got := g.badgeText(); got != c.badge {
			t.Errorf("%q: badge text %q, want %q", c.far, got, c.badge)
		}
		if got := g.stripText(); got != c.strip {
			t.Errorf("%q: strip text %q, want %q", c.mid, got, c.strip)
		}
	}
}

// stripFit counts the marks that fit beside their "+N".
func TestStripFit(t *testing.T) {
	g := parseGlance("", "ok:a;ok:b;ok:c;ok:d;ok:e;ok:f")
	for _, c := range []struct{ width, fit, hidden int }{
		{15, 6, 0}, {6, 6, 0}, {5, 2, 4}, {4, 1, 5}, {3, 0, 6}, {2, 0, 6}, {1, 1, 5},
	} {
		if fit, hidden := stripFit(g, c.width); fit != c.fit || hidden != c.hidden {
			t.Errorf("width %d: fit %d hidden %d, want %d %d", c.width, fit, hidden, c.fit, c.hidden)
		}
	}
	// Past what the map keeps, the rows count.
	var many []string
	for i := 0; i < 20; i++ {
		many = append(many, "ok:x")
	}
	g = parseGlance("", strings.Join(many, ";"))
	if fit, hidden := stripFit(g, 40); fit != 16 || hidden != 4 {
		t.Errorf("a list past the kept rows: fit %d hidden %d", fit, hidden)
	}
}

// The real far card, from the model: the zoom rungs 33, 25 and 20 per cent.
func TestFarBandsOnTheModel(t *testing.T) {
	for _, z := range []float64{0.33, 0.25, 0.2} {
		tile := farLoom(tourFar, tourMid)
		m := cardModel(120, 44, tile) // which resets the card's signals
		tile.say(KindWait, "review tour-polish", "")
		m.zoomTo(z, 0, 0)
		m.relayout()
		if !tile.far {
			t.Fatalf("not far at %v", z)
		}
		rows := strings.Join(m.screenText(), "\n")
		if has := strings.Contains(rows, "loom ◐"); has != (z != 0.2) {
			t.Errorf("%v: badge line shown %v:\n%s", z, has, rows)
		}
		if !strings.Contains(rows, "review") {
			t.Errorf("%v: no headline:\n%s", z, rows)
		}
	}
}

// Far cards of windows with no glance, pinned from master before this branch (39d270d): a
// headline over two rows, a ready line, meters, a widget and a plain card, at 33, 25 and
// 20 per cent, in colour and without, one card selected and the rest behind it. The hash
// covers the view below the bar (belowBar), which has its own work.
func TestFarCardWithoutGlanceDrawsAsOnMaster(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	want := map[string]string{
		// In colour, 33% and 25% re-pinned 2026-11-28 for the meters' solid track band
		// (TestMeterTrackIsOneBandWithNoSeams, TestFarMeterTrackReadsOnEveryFill); without colour they are master's still.
		"0 0.33": "39b6842d0f646dcbcc98fc0c5f66a8637d15e68db9f721e933af74f554ce2d0e",
		"0 0.25": "16fc186848effead1f07850acb858614e659ced972ce04ce2226d047b790f512",
		"0 0.2":  "92fcea949bf58867840f63cabadbdce1908b9f3a8b7b64dc8572b53e4015365c",
		"3 0.33": "0d13dc591711e1817b57b202e06a9e7aa0cd14fce14855f41a341b25a0ee7606",
		"3 0.25": "003df7ef4ea9056e04d303f3f8d7997b4fd60cd0c0155613acae2fc558282c61",
		"3 0.2":  "b56efa46e6c4a16b8204d372bc4720e332306cf9de1494c6dc3e8b3b6d841292",
	}
	got := map[string]string{}
	for _, prof := range []termenv.Profile{termenv.TrueColor, termenv.Ascii} {
		colourProfile = prof
		for _, z := range []float64{0.33, 0.25, 0.2} {
			a, b := cardFixture()
			c := meterFixture("5h:4:76;wk:93:80")
			d := meterFixture("")
			m := cardModel(150, 50, a, b, c, d)
			a.Sig.Idle = "fix-flake +2 queued"
			a.say(KindWork, "CHECK SLOT before the race suite runs again, second pass", "")
			b.say(KindDone, "all done", "")
			c.say(KindWork, "5h 23% · wk 46%", "")
			c.Sig.Voice.Widget = true
			d.Panes[1].Meters = "x:1:2;y:3:4;z:5:6"
			m.Selected = 1
			m.zoomTo(z, 0, 0)
			m.relayout()
			m.markAll()
			m.compose()
			got[fmt.Sprintf("%d %v", prof, z)] = fmt.Sprintf("%x", sha256.Sum256([]byte(belowBar(m.view))))
		}
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: the far card differs from master's (hash %s, want %s)", k, got[k], w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d cards drawn, %d pinned", len(got), len(want))
	}
}

// The headline's first row comes first and the bands next: its second row, and the
// ready line, take what the bands leave (the design's claim order), so a long headline
// never pushes the badge line off a short card.
func TestFarBandsOutrankTheHeadlinesSecondRow(t *testing.T) {
	tile := farLoom(tourFar, tourMid)
	sayStatus(tile, KindWait, "CHECK SLOT before the race suite runs again, second pass")
	tile.Sig.Idle = "fix-flake +2 queued"
	three := farBody(tile, 15, 3, false)
	if !strings.HasPrefix(three[0], "CHECK SLOT") || !strings.HasPrefix(three[1], "before the") || three[2] != "loom ◐2 ●1 ‖1" {
		t.Errorf("three rows want the headline over two rows, then the badge line:%s", joined(three))
	}
	if two := farBody(tile, 15, 2, false); !strings.HasPrefix(two[0], "CHECK SLOT") || two[1] != "loom ◐2 ●1 ‖1" {
		t.Errorf("two rows want the headline cut to one row, then the badge line:%s", joined(two))
	}
	// With a badge line and no list, the rows left are the headline's second row.
	badge := sayStatus(farLoom(tourFar, ""), KindWait, "CHECK SLOT before the race suite runs again, second pass")
	if got := farBody(badge, 15, 3, false); !strings.HasPrefix(got[1], "before the") || got[2] != "loom ◐2 ●1 ‖1" {
		t.Errorf("badge only:%s", joined(got))
	}
}

// The card draws the glance through cacheRect, and a card behind another takes the dim
// role colours there.
func TestFarBandsDimOnACardBehindAnother(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.TrueColor
	front, back := farLoom(tourFar, tourMid), farLoom(tourFar, tourMid)
	m := cardModel(150, 50, front, back)
	front.say(KindWait, "review", "")
	back.say(KindWait, "review", "")
	m.Selected = 0
	m.zoomTo(0.33, 0, 0)
	m.relayout()
	m.screenText()
	for i, c := range []struct {
		tile *Tile
		dim  bool
	}{{front, false}, {back, true}} {
		var fg any
		for y := 0; y < c.tile.Cache.Height() && fg == nil; y++ {
			for x := 0; x < c.tile.Cache.Width(); x++ {
				if cell := c.tile.Cache.CellAt(x, y); cell != nil && cell.Content == "◐" {
					fg = cell.Style.Fg
					break
				}
			}
		}
		if want := glanceColours(c.dim)[glanceBusy]; fg != any(want) {
			t.Errorf("card %d: the busy mark is %v, want %v", i, fg, want)
		}
	}
}

// The sidebar's line leaves out a dead pane's glance, as the far card does.
func TestSidebarGlanceLineSkipsADeadPane(t *testing.T) {
	tile := &Tile{ID: "@3", Win: Size{120, 40}, Panes: panes(
		glancePane(":gone;bad:✗ 9", "", Pane{ID: "%1", X: 0, Y: 0, Width: 60, Height: 40, Dead: true}),
		glancePane(":live;ok:● 1", "", Pane{ID: "%2", X: 61, Y: 0, Width: 59, Height: 40}))}
	if got := tile.glanceLine(); got != "live ●1" {
		t.Errorf("glanceLine %q, want the live pane's badge line", got)
	}
	tile.Panes[1].Dead = true
	if got := tile.glanceLine(); got != "" {
		t.Errorf("glanceLine %q with every pane dead", got)
	}
}

// A list-only pane first does not hide a later pane's badge line from the sidebar.
func TestSidebarGlanceLinePrefersABadgeLineToAnEarlierStrip(t *testing.T) {
	tile := &Tile{ID: "@3", Win: Size{120, 40}, Panes: panes(
		glancePane("", "ok:● a;other:◇ b", Pane{ID: "%1", X: 0, Y: 0, Width: 60, Height: 40}),
		glancePane(":later;ok:● 1", "", Pane{ID: "%2", X: 61, Y: 0, Width: 59, Height: 40}))}
	if got := tile.glanceLine(); got != "later ●1" {
		t.Errorf("glanceLine %q, want the later pane's badge line", got)
	}
	tile.Panes[1].Glance = nil
	if got := tile.glanceLine(); got != "●◇" {
		t.Errorf("glanceLine %q, want the list's marks when no pane has a badge line", got)
	}
}

// The strip counts the entries that have no mark in its "+N", and a list of labels
// alone is no strip: it draws its first row, with the rest counted.
func TestFarStripCountsUnmarkedEntries(t *testing.T) {
	g := parseGlance("", ":heading;ok:● a;:other")
	if fit, hidden := stripFit(g, 15); fit != 1 || hidden != 2 {
		t.Errorf("fit %d hidden %d, want 1 and 2", fit, hidden)
	}
	if got := g.stripText(); got != "● +2" {
		t.Errorf("strip text %q", got)
	}
	tile := farLoom("", ":heading;ok:● a;:other")
	if got := farBody(tile, 15, 2, false); got[1] != "● +2" {
		t.Errorf("the strip:%s", joined(got))
	}
	labels := farLoom("", ":heading;:other;:more")
	got := farBody(labels, 15, 2, false)
	if got[1] != "heading      +2" {
		t.Errorf("a list of labels, one row:%s", joined(got))
	}
	if g := parseGlance("", ":heading;:other"); g.stripText() != "" {
		t.Errorf("strip text of labels %q", g.stripText())
	}
}

// With no room for a mark and its count, the count alone; with none for that, the mark.
func TestFarStripShortOfRoomShowsTheCount(t *testing.T) {
	g := parseGlance("", "quiet:●? a;quiet:●? b;ok:● c")
	for _, c := range []struct {
		width, fit, hidden int
	}{{12, 3, 0}, {6, 3, 0}, {5, 3, 0}, {4, 0, 3}, {3, 0, 3}, {2, 0, 3}, {1, 1, 2}} {
		if fit, hidden := stripFit(g, c.width); fit != c.fit || hidden != c.hidden {
			t.Errorf("width %d: fit %d hidden %d, want %d and %d", c.width, fit, hidden, c.fit, c.hidden)
		}
	}
	tile := farLoom("", "quiet:●? a;quiet:●? b;ok:● c")
	for width, want := range map[int]string{6: "●?●?●", 4: "+3", 2: "+3", 1: "●"} {
		if got := farBody(tile, width, 2, false); got[1] != want {
			t.Errorf("width %d: %q, want %q", width, got[1], want)
		}
	}
}

// The one row of a list of labels (no marks, so no strip) ends in a "+N" that takes a
// width of 6 cells and its digits, counts the rows past the 16 kept, and is drawn in the
// quiet ink.
func TestFarRowCountNeedsRoomAndCountsEveryRow(t *testing.T) {
	tile := farLoom("", ":tour-polish;:b;:c")
	for width, want := range map[int]string{6: "to…ish", 7: "t…sh +2", 15: "tour-polish  +2"} {
		if got := farBody(tile, width, 3, false); got[2] != want {
			t.Errorf("width %d: %q, want %q", width, got[2], want)
		}
	}
	var many []string
	for i := 0; i < 20; i++ {
		many = append(many, "ok:● x")
	}
	big := farLoom(tourFar, strings.Join(many, ";"))
	if got := farBody(big, 15, 4, false); got[3] != "" {
		t.Errorf("a list of 20 rows under a badge line:%s", joined(got))
	}
	bs := big.farGlance()
	if dealFarGlance(bs, 40); bs[0].rows != 0 {
		t.Errorf("%d rows dealt to a pane with a badge line", bs[0].rows)
	}
	labels := make([]string, 20)
	for i := range labels {
		labels[i] = ":x"
	}
	if got := farBody(farLoom("", strings.Join(labels, ";")), 15, 3, false); got[2] != "x           +19" {
		t.Errorf("a list of 20 labels given one row:%s", joined(got))
	}
	bs = farLoom("", strings.Join(many, ";")).farGlance()
	if dealFarGlance(bs, 40); bs[0].rows != 1 {
		t.Errorf("%d rows dealt to a list-only pane", bs[0].rows)
	}
	// The strip's text and its fit count them too.
	g := parseGlance("", strings.Join(many, ";"))
	if got := g.stripText(); !strings.HasSuffix(got, " +4") {
		t.Errorf("strip text %q", got)
	}
	for _, c := range []struct{ width, fit, hidden int }{{16, 13, 7}, {18, 15, 5}, {19, 16, 4}} {
		if fit, hidden := stripFit(g, c.width); fit != c.fit || hidden != c.hidden {
			t.Errorf("width %d: fit %d hidden %d, want %d and %d", c.width, fit, hidden, c.fit, c.hidden)
		}
	}
}

// Inks and weight on the band: the badge line bold, a list row not; each strip mark in
// its role's colour; the "+N" in the quiet ink; a card behind another in the dim inks.
func TestFarBandsInksAndWeight(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.TrueColor
	for _, dim := range []bool{false, true} {
		tile := sayStatus(farLoom(tourFar, tourMid), KindWait, "review")
		farBody(tile, 15, 4, dim) // headline, badge
		look := inkFor(dim)
		cs := glanceColours(dim)
		if c := tile.Cache.CellAt(1, 2); c.Content != "l" || c.Style.Attrs&uv.AttrBold == 0 {
			t.Errorf("dim %v: the badge line is not bold: %+v", dim, c)
		}
		labels := sayStatus(farLoom("", ":tour-polish;:b;:c"), KindWait, "review")
		farBody(labels, 15, 3, dim) // headline, the one row of labels with its "+2"
		var plus *uv.Cell
		for x := 1; x < 16; x++ {
			if c := labels.Cache.CellAt(x, 2); c.Content == "+" {
				plus = c
			}
		}
		if plus == nil || plus.Style.Fg != look.branch {
			t.Errorf("dim %v: the +N is not in the quiet ink %v: %+v", dim, look.branch, plus)
		}
		strip := farLoom("", "ok:● a;other:◇ b;busy:◐ c")
		farBody(strip, 15, 2, dim)
		for x, want := range map[int]any{1: cs[glanceOK], 2: cs[glanceOther], 3: cs[glanceBusy]} {
			if c := strip.Cache.CellAt(x, 2); c.Style.Fg != want {
				t.Errorf("dim %v: strip mark %d %q in %v, want %v", dim, x, c.Content, c.Style.Fg, want)
			}
		}
	}
}
