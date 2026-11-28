package canvas

import (
	"crypto/sha256"
	"fmt"
	"image/color"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/muesli/termenv"
)

// Glance (glance-in-boxes): two pane options, @tw-glance-far (the badge line) and
// @tw-glance-mid (the list), drawn in a pane's own box at mid and near. The parser's
// garbage table is in interface_test.go (TestGlanceGarbageTable), where each option
// the map reads has its ignored values.

// glancePane is p with its two options read, as a reading comes in.
func glancePane(far, mid string, p Pane) Pane {
	p.GlanceFar, p.GlanceMid = far, mid
	p.readGlance()
	return p
}

// glanceFixture is a two-pane window whose right pane carries a glance.
func glanceFixture(far, mid string) *Tile {
	right := Pane{ID: "%2", X: 61, Y: 0, Width: 59, Height: 40, Command: "easyloom", Title: "easyloom title", Path: "/tmp"}
	return &Tile{ID: "@7", Name: "loom", Win: Size{120, 40}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 60, Height: 40, Active: true, Command: "zsh", Path: "/tmp"},
		glancePane(far, mid, right))}
}

// glanceRows draws tile at zoom z and returns what the screen shows.
func glanceRows(t *testing.T, tile *Tile, z float64) []string {
	t.Helper()
	m := cardModel(120, 44, tile)
	m.zoomTo(z, 0, 0)
	m.relayout()
	return m.screenText()
}

// Tour-like values, as Bob will set them by hand (the brief's captures).
const (
	tourFar = ":loom;busy:◐ 2;ok:● 1;hold:‖ 1"
	tourMid = "busy:◐ tour-polish;ok:● selection-set;hold:‖ stall-leftovers"
)

// A pane with neither option draws exactly as it did before glance: byte for byte,
// colours and all, at far, mid and near, with and without the live view and with and
// without colour. The hashes were taken on master (39d270d, the merge base) with this fixture,
// of the view below the bar (belowBar). glance-replaces-defaults (2026-11-27) re-pinned every
// hash but the two far ones (0.33), on purpose: a pane with no glance now draws its command
// under its title and its repository · branch on the box's bottom row (it drew where, then
// command), so mid, near and the live near head line moved; a far card draws neither and did
// not. The meters' solid track band (2026-11-28, TestMeterTrackIsOneBandWithNoSeams)
// re-pinned the three colour cases that draw this fixture's meters without the live view;
// the rest stand. The test's name stays: "as on master" now means "as on the last pinned master".
func TestPaneWithoutGlanceDrawsAsOnMaster(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	want := map[string]string{
		"0 false 0.33": "1ceee20d055c028a41edb0b21949d3f6ef45e435dd6ad4201ec1c5a663fc3293",
		"0 false 0.75": "ba6f21ad83f46f118fbac7fe8f59c56ed7f1141717a3ea9f1c478bf698ca0533",
		"0 false 1":    "c96efaf0cd00ee8e31b67599e4d0d223530f5aca527b4b513e5725680b43294a",
		"0 true 1":     "12690616b01de3132db949e272bf0449754508e5adb81469f6717d031a4a769c",
		"3 false 0.33": "9e2388bf89f08bd2ea8d07bb685a2307a0190a53064b4442fada9961abcca2ca",
		"3 false 0.75": "b2ee044cac8e9c4452f8cb4806ce916a76f1012ec4d0b9f9732e98b574d52d6c",
		"3 false 1":    "361f15d6eeb900433b9e8e01befadae9ed7a37fc45e26e9696cb039cc0e905c2",
		"3 true 1":     "c343507b88d5f2c5453f8675be582fb23417c4c14cad5338d3fd9a4859f20c8d",
	}
	for _, prof := range []termenv.Profile{termenv.TrueColor, termenv.Ascii} {
		colourProfile = prof
		for _, live := range []bool{false, true} {
			for _, z := range []float64{0.33, 0.75, 1.0} {
				key := fmt.Sprintf("%d %v %v", prof, live, z)
				w, ok := want[key]
				if !ok {
					continue
				}
				a, b := cardFixture()
				a.Panes[0].Meters = "5h:4:76;wk:93:80"
				a.Panes[1].Idle = "ship it"
				a.Sig = Signals{Known: true, Hook: KindWork, HookText: "running"}
				m := cardModel(130, 44, a, b)
				m.live.on = live
				m.zoomTo(z, 0, 0)
				m.relayout()
				m.markAll()
				m.compose()
				if got := fmt.Sprintf("%x", sha256.Sum256([]byte(belowBar(m.view)))); got != w {
					t.Errorf("%s: the card differs from master's (hash %s, want %s)", key, got, w)
				}
			}
		}
	}
}

// Options that hold nothing the parser keeps leave the pane's lines as they were.
func TestGlanceWithNothingKeptLeavesTheBody(t *testing.T) {
	tile := Tile{}
	plain := Pane{Command: "python3", Title: "usage", Path: "/tmp", Meters: "5h:4:76"}
	for _, v := range []string{"", " ", ";;", ":", "ok:", "busy: ;:"} {
		q := glancePane(v, v, plain)
		if q.Glance != nil {
			t.Errorf("%q parsed to %+v", v, q.Glance)
		}
		if got, want := tile.paneBody(&q), tile.paneBody(&plain); !reflect.DeepEqual(got, want) {
			t.Errorf("%q changed the box's lines: %+v, want %+v", v, got, want)
		}
	}
}

// Mid: the badge line is the head row, in place of the pane's title; the list is under
// it; the pane's own repository and command lines give way to the list.
func TestMidBoxDrawsBadgeLineAndList(t *testing.T) {
	tile := glanceFixture(tourFar, tourMid)
	rows := glanceRows(t, tile, 0.75)
	if tile.level() != LevelMid {
		t.Fatalf("level %v at 75%%", tile.level())
	}
	head := rowWith(rows, 0, "loom ◐2 ●1 ‖1")
	if head < 0 {
		t.Fatalf("no head row:\n%s", strings.Join(rows, "\n"))
	}
	for i, want := range []string{"◐ tour-polish", "● selection-set", "‖ stall-…ftovers"} {
		if !strings.Contains(rows[head+1+i], want) {
			t.Errorf("row %d under the head is %q, want %q:\n%s", i+1, rows[head+1+i], want, strings.Join(rows, "\n"))
		}
	}
	text := strings.Join(rows, "\n")
	if strings.Contains(text, "easyloom") {
		t.Errorf("the pane's title or command shows beside its glance:\n%s", text)
	}
}

// The order in a box: the head row, the pane's own meters and report, then the list.
func TestGlanceBodyOrder(t *testing.T) {
	tile := &Tile{Sig: Signals{Note: "checking"}}
	p := glancePane(tourFar, tourMid, Pane{Command: "easyloom", Title: "title", Path: "/tmp", Meters: "5h:4:76", Note: "checking", Idle: "ship it"})
	var roles []lineRole
	for _, ln := range tile.paneBody(&p) {
		roles = append(roles, ln.role)
	}
	want := []lineRole{roleGlanceHead, roleMeter, roleNote, roleGlanceRow, roleGlanceRow, roleGlanceRow}
	if !reflect.DeepEqual(roles, want) {
		t.Errorf("roles %v, want %v", roles, want)
	}
	// Only a list: it starts at the head row, and the pane's title does not.
	p = glancePane("", tourMid, p)
	roles = nil
	for _, ln := range tile.paneBody(&p) {
		roles = append(roles, ln.role)
	}
	want = []lineRole{roleMeter, roleNote, roleGlanceRow, roleGlanceRow, roleGlanceRow}
	if !reflect.DeepEqual(roles, want) {
		t.Errorf("list only: roles %v, want %v", roles, want)
	}
	p.Meters, p.Note = "", ""
	if lines := tile.paneBody(&p); lines[0].role != roleGlanceRow || len(lines) != 3 {
		t.Errorf("list only, nothing else: %+v", lines)
	}
	// Only a badge line: it replaces the title, where and command (a glance replaces the
	// default lines, even with no list); the pane's meters and report lines follow it.
	p = glancePane(tourFar, "", Pane{Command: "easyloom", Title: "title", Path: "/tmp", Meters: "5h:4:76", Note: "checking", Idle: "ship it"})
	roles = nil
	for _, ln := range tile.paneBody(&p) {
		roles = append(roles, ln.role)
	}
	want = []lineRole{roleGlanceHead, roleMeter, roleNote, roleIdle}
	if !reflect.DeepEqual(roles, want) {
		t.Errorf("badge line only: roles %v, want %v", roles, want)
	}
	// A box with no room for the live screen or a border shows the badge line, and the
	// list only where there is room for it.
	p = glancePane(tourFar, tourMid, Pane{Command: "easyloom", Path: "/tmp"})
	for _, ln := range tile.paneBodyIn(&p, false) {
		if ln.role == roleGlanceRow {
			t.Errorf("a list row in a box with no room for the list: %+v", ln)
		}
	}
}

// With a list only it starts at the head row, bold; the active marker leads it.
func TestMidBoxListOnlyStartsAtTheHeadRow(t *testing.T) {
	tile := glanceFixture("", tourMid)
	tile.Panes[1].Active, tile.Panes[0].Active = true, false
	rows := glanceRows(t, tile, 0.75)
	row := rowWith(rows, 0, "tour")
	if row < 0 || !strings.Contains(rows[row], "▸ ◐ tour") {
		t.Fatalf("list only:\n%s", strings.Join(rows, "\n"))
	}
	if st := styleOf(t, tile, "tour"); st.Attrs&uv.AttrBold == 0 {
		t.Errorf("the first list row is not bold: %+v", st)
	}
	if st := styleOf(t, tile, "selec"); st.Attrs&uv.AttrBold != 0 {
		t.Errorf("a later row is bold: %+v", st)
	}
}

// The head row keeps the active marker and the state mark where they sit today.
func TestGlanceHeadRowKeepsActiveAndStateMarks(t *testing.T) {
	tile := glanceFixture(":loom;busy:◐ 2", "")
	tile.Panes[1].Active, tile.Panes[0].Active = true, false
	tile.Panes[1].Status = "work"
	tile.Sig = Signals{Known: true, Hook: KindWork}
	rows := glanceRows(t, tile, 1.0)
	head := rowWith(rows, 0, "loom ◐2")
	if head < 0 {
		t.Fatalf("no head row:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[head], "▸ loom ◐2") || !strings.Contains(rows[head], markFor(KindWork)) {
		t.Errorf("head row %q lacks the active marker or the state mark", rows[head])
	}
}

// A badge line wider than the box drops badges from the end, whole; the first one is
// cut, not dropped.
func TestBadgeLineDropsFromTheEnd(t *testing.T) {
	g := parseGlance(":loom;busy:◐ 2;ok:● 1;hold:‖ 1", "")
	for _, c := range []struct {
		width int
		want  string
	}{
		{20, "loom ◐2 ●1 ‖1"}, {13, "loom ◐2 ●1 ‖1"}, {12, "loom ◐2 ●1"}, {10, "loom ◐2 ●1"}, {9, "loom ◐2"}, {6, "loom"}, {3, "lo…"}, {1, "…"},
	} {
		tile := &Tile{}
		tile.Cache = *uv.NewBuffer(30, 3)
		tile.putGlance(0, 0, c.width, "", paneLine{role: roleGlanceHead, g: g}, true, inkFor(false), nil)
		var row strings.Builder
		for x := 0; x < 30; x++ {
			row.WriteString(tile.Cache.CellAt(x, 0).Content)
		}
		if got := strings.TrimRight(row.String(), " "); got != c.want {
			t.Errorf("width %d: %q, want %q", c.width, got, c.want)
		}
	}
}

// When the rows run out the last one reads "+N": the rows left, itself included, and
// the rows beyond the 16 kept.
func TestGlanceListEndsInPlusN(t *testing.T) {
	var mid []string
	for i := 1; i <= 20; i++ {
		mid = append(mid, fmt.Sprintf("busy:◐ r%d", i))
	}
	tile := &Tile{}
	p := glancePane("", strings.Join(mid, ";"), Pane{Command: "x"})
	all := tile.paneBody(&p)
	if len(all) != 17 || all[16].role != roleGlanceMore || all[16].text != "+4" {
		t.Fatalf("20 rows: %d lines, last %+v, want 16 rows and +4", len(all), all[len(all)-1])
	}
	for _, c := range []struct {
		rows int
		last string
		n    int
	}{{17, "+4", 17}, {16, "+5", 16}, {10, "+11", 10}, {3, "+18", 3}, {2, "+19", 2}, {1, "r1", 1}} {
		lines := make([]paneLine, len(all))
		copy(lines, all)
		got := foldGlance(lines, shownLines(lines, c.rows, 20))
		if last := got[len(got)-1]; len(got) != c.n || last.text != c.last && !(c.last == "r1" && last.role == roleGlanceRow) {
			t.Errorf("%d rows: %d lines ending %+v, want %d ending %q", c.rows, len(got), got[len(got)-1], c.n, c.last)
		}
	}
	// A list with one row beyond a head row is never turned into a bare count.
	p = glancePane(":h", "ok:a;ok:b;ok:c", Pane{})
	all = tile.paneBody(&p)
	got := foldGlance(all, shownLines(all, 2, 20))
	if len(got) != 2 || got[1].role != roleGlanceRow {
		t.Errorf("head and one row: %+v", got)
	}
	got = foldGlance(all, shownLines(all, 3, 20))
	if len(got) != 3 || got[2].role != roleGlanceMore || got[2].text != "+2" {
		t.Errorf("head and two rows: %+v", got)
	}
}

// A box's drawn rows end in "+N" on screen.
func TestMidBoxShowsPlusN(t *testing.T) {
	tile := glanceFixture(tourFar, "ok:a;ok:b;ok:c;ok:d;ok:e;ok:f;ok:g;ok:h;ok:i;ok:j;ok:k;ok:l;ok:m;ok:n")
	rows := glanceRows(t, tile, 0.75)
	if r := rowWith(rows, 0, "+6"); r < 0 || !strings.Contains(rows[r+1], "╰") {
		t.Errorf("no +6 on the box's last row:\n%s", strings.Join(rows, "\n"))
	}
}

// A borderless block (under 6 × 3) draws the badge line alone, in one ink.
func TestBorderlessBlockDrawsTheBadgeLineAlone(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.TrueColor
	tile := &Tile{ID: "@7", Name: "loom", Win: Size{120, 40}, Panes: panes(
		glancePane(":a;busy:◐ 1", tourMid, Pane{ID: "%2", X: 0, Y: 0, Width: 21, Height: 40, Command: "easyloom", Path: "/tmp"}),
		Pane{ID: "%1", X: 22, Y: 0, Width: 98, Height: 40, Active: true, Command: "zsh", Path: "/tmp"})}
	m := cardModel(120, 44, tile)
	m.zoomTo(0.5, 0, 0)
	m.relayout()
	boxes := paneBoxes(tile.Win, tile.Panes, tile.content().Width, tile.content().Height)
	if len(boxes) != 2 || boxes[0].bordered() || boxes[0].h < 2 {
		t.Fatalf("fixture's first box is %dx%d, not a block", boxes[0].w, boxes[0].h)
	}
	text := strings.Join(m.screenText(), "\n")
	if !strings.Contains(text, "a ◐1") || strings.Contains(text, "tour") || strings.Contains(text, "eas") {
		t.Errorf("a block shows more than the badge line:\n%s", text)
	}
	if mk, tx := styleOf(t, tile, "◐"), styleOf(t, tile, "a"); !sameColour(mk.Fg, tx.Fg) {
		t.Errorf("the block's mark %v and text %v are not one ink", mk.Fg, tx.Fg)
	}
}

// Near with the live view on: the badge line heads the live screen, where the pane's
// title did; a pane with only a list keeps the head line it has today.
func TestNearLiveBoxHeadedByTheBadgeLine(t *testing.T) {
	tile := glanceFixture(tourFar, tourMid)
	m := cardModel(130, 44, tile)
	m.live.on = true
	tile.Screens = map[string]*Screen{"%2": {Lines: []string{"own screen"}}}
	m.zoomTo(1.0, 0, 0)
	m.relayout()
	rows := m.screenText()
	head := rowWith(rows, 0, "loom ◐2 ●1 ‖1")
	if head < 0 || !strings.Contains(strings.Join(rows[head+1:], "\n"), "own screen") {
		t.Fatalf("near, live on:\n%s", strings.Join(rows, "\n"))
	}
	if text := strings.Join(rows, "\n"); strings.Contains(text, "tour-polish") || strings.Contains(text, "easyloom title") {
		t.Errorf("the list or the title shows over the live screen:\n%s", text)
	}
	// Only a list: nothing of it shows, and the head line is the title as before.
	tile = glanceFixture("", tourMid)
	m = cardModel(130, 44, tile)
	m.live.on = true
	tile.Screens = map[string]*Screen{"%2": {Lines: []string{"own screen"}}}
	m.zoomTo(1.0, 0, 0)
	m.relayout()
	rows = m.screenText()
	if rowWith(rows, 0, "easyloom title") < 0 || rowWith(rows, 0, "tour-polish") >= 0 {
		t.Errorf("near, live on, list only:\n%s", strings.Join(rows, "\n"))
	}
	// Near with the live view off draws the glance as mid does.
	tile = glanceFixture(tourFar, tourMid)
	m = cardModel(130, 44, tile)
	m.zoomTo(1.0, 0, 0)
	m.relayout()
	if rows = m.screenText(); rowWith(rows, 0, "◐ tour-polish") < 0 {
		t.Errorf("near, live off:\n%s", strings.Join(rows, "\n"))
	}
}

// A glance never sets a window's state: the readings of a row with the options are the
// readings of the row without them, and the far card, which does not draw them yet, is
// the same.
func TestGlanceSetsNoState(t *testing.T) {
	plain := twoPanes(nil)
	with := twoPanes(map[field]string{fGlanceFar: tourFar, fGlanceMid: "bad:✗ broken;" + tourMid})
	a, b := parseWindows(plain)[0], parseWindows(with)[0]
	if !reflect.DeepEqual(a.Signals, b.Signals) || a.Dead != b.Dead || a.Active != b.Active {
		t.Errorf("signals differ:\n%+v\n%+v", a.Signals, b.Signals)
	}
	ta, tb := &Tile{Panes: a.Panes, Win: a.Size}, &Tile{Panes: b.Panes, Win: b.Size}
	ta.Sig, tb.Sig = a.Signals, b.Signals
	for i := range a.Panes {
		if ta.paneKind(&ta.Panes[i]) != tb.paneKind(&tb.Panes[i]) {
			t.Errorf("pane %d state differs", i)
		}
	}
	if ca, cb := chromeFor(ta.Status, false, false), chromeFor(tb.Status, false, false); ca != cb {
		t.Errorf("the title bar differs: %+v / %+v", ca, cb)
	}
	// A far card draws the glance in its body (glance-on-far-cards) but its bar and title
	// row, which carry the state's mark, stay as they were.
	if got, want := strings.SplitN(drawRows(t, with)[0], "\n", 3), strings.SplitN(drawRows(t, plain)[0], "\n", 3); got[0] != want[0] || got[1] != want[1] {
		t.Errorf("a far card's title row changed:\n%s\nwant\n%s", strings.Join(got[:2], "\n"), strings.Join(want[:2], "\n"))
	}
	// Even a glance that says "bad" leaves a box's own edge to the pane's state.
	tile := glanceFixture(":x;bad:✗ 1", "bad:✗ broken")
	if k := tile.paneKind(&tile.Panes[1]); k != KindNone {
		t.Errorf("a bad glance gave the pane the state %v", k)
	}
}

// A window-wide option reads back on every pane: it draws once, on the first live
// pane. A dead pane's glance is left out.
func TestGlanceDedupAndDead(t *testing.T) {
	tile := &Tile{Panes: panes(
		glancePane(tourFar, tourMid, Pane{ID: "%1"}),
		glancePane(tourFar, tourMid, Pane{ID: "%2"}),
		glancePane(tourFar, "ok:other", Pane{ID: "%3"}),
		glancePane(":gone", "ok:gone", Pane{ID: "%4", Dead: true}))}
	for i, want := range []bool{true, false, true, false} {
		if got := tile.paneGlance(&tile.Panes[i]) != nil; got != want {
			t.Errorf("pane %d shows its glance: %v, want %v", i, got, want)
		}
	}
	tile.Panes[0].Dead = true
	if tile.paneGlance(&tile.Panes[1]) == nil {
		t.Error("with the first pane dead, the next one shows the repeated value")
	}
}

// A new reading of the options reaches the card; the parse is not what is compared.
func TestPanesEqualComparesGlanceText(t *testing.T) {
	a := []Pane{glancePane("a:b", "c:d", Pane{ID: "%1"})}
	b := []Pane{glancePane("a:b", "c:d", Pane{ID: "%1"})}
	if !panesEqual(a, b) {
		t.Error("two readings of the same text differ")
	}
	b = []Pane{glancePane("a:b", "c:e", Pane{ID: "%1"})}
	if panesEqual(a, b) {
		t.Error("a changed list does not reach the card")
	}
}

// Each role's colour clears 4.5:1 on the box ground, normal and for a card behind
// another, in 256 and true colour; they are six different colours and none is a status
// fill. With NO_COLOR (no colour profile) each is nil and the marks carry the meaning.
func TestGlanceRoleColoursReadOnTheBox(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256} {
		colourProfile = profile
		bg := colourOf(paneBodyBg)
		for _, dim := range []bool{false, true} {
			cs := glanceColours(dim)
			for r := glanceOK; r < nGlanceRoles; r++ {
				if got := contrast(cs[r], bg); got < 4.5 {
					t.Errorf("profile %v dim %v: %s has contrast %.2f on the box, want at least 4.5", profile, dim, glanceRoleInfo[r].name, got)
				}
				for k, p := range Looks {
					if sameColour(cs[r], colourOf(lipgloss.Color(p.Fill))) {
						t.Errorf("%s is %v's fill", glanceRoleInfo[r].name, k)
					}
				}
				for q := r + 1; q < nGlanceRoles; q++ {
					if sameColour(cs[r], cs[q]) && !(dim && r == glanceQuiet) {
						t.Errorf("profile %v dim %v: %s and %s share a colour", profile, dim, glanceRoleInfo[r].name, glanceRoleInfo[q].name)
					}
				}
			}
		}
	}
	colourProfile = termenv.TrueColor
	n, d := glanceColours(false), glanceColours(true)
	for r := glanceOK; r < glanceQuiet; r++ {
		if !(luminance(d[r]) < luminance(n[r])) {
			t.Errorf("dim %s is not quieter than the normal one", glanceRoleInfo[r].name)
		}
	}
	colourProfile = termenv.Ascii
	for r, c := range glanceColours(false) {
		if c != nil {
			t.Errorf("with no colour, role %d has the colour %v", r, c)
		}
	}
}

// The role table is the contract's: six words, their marks in the order the design
// names them, and the colours 115 110 179 210 141 245.
func TestGlanceRoleTable(t *testing.T) {
	var names, marks, cols []string
	for r := glanceOK; r < nGlanceRoles; r++ {
		i := glanceRoleInfo[r]
		names, marks, cols = append(names, i.name), append(marks, i.mark), append(cols, i.colour)
	}
	if got := strings.Join(names, " "); got != "ok busy hold bad other quiet" {
		t.Errorf("roles %q", got)
	}
	if got := strings.Join(marks, " "); got != "● ◐ ‖ ✗ ◇ ○" {
		t.Errorf("marks %q", got)
	}
	if got := strings.Join(cols, " "); got != "115 110 179 210 141 245" {
		t.Errorf("colours %q", got)
	}
}

// Drawn: the mark takes the role's colour, the text the box's ink; with colour off
// nothing is coloured and the marks and text are all there is.
func TestGlanceMarksTakeTheRoleColour(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.TrueColor
	tile := glanceFixture(tourFar, tourMid+";bad:✗ broken;other:◇ theirs;quiet:○ idle")
	glanceRows(t, tile, 1.0)
	for mark, role := range map[string]glanceRole{"◐": glanceBusy, "●": glanceOK, "‖": glanceHold, "✗": glanceBad, "◇": glanceOther, "○": glanceQuiet} {
		if st := styleOf(t, tile, mark+" "); !sameColour(st.Fg, colourOf(lipgloss.Color(glanceRoleInfo[role].colour))) {
			t.Errorf("%s drawn in %v, want %s", mark, st.Fg, glanceRoleInfo[role].colour)
		}
	}
	if st := styleOf(t, tile, "tour-polish"); sameColour(st.Fg, colourOf("110")) {
		t.Errorf("the text takes the role's colour: %v", st.Fg)
	}
	colourProfile = termenv.Ascii
	tile = glanceFixture(tourFar, tourMid)
	rows := glanceRows(t, tile, 1.0)
	if rowWith(rows, 0, "◐ tour-polish") < 0 || rowWith(rows, 0, "loom ◐2 ●1 ‖1") < 0 {
		t.Errorf("no colour: the marks do not carry the meaning:\n%s", strings.Join(rows, "\n"))
	}
	for _, text := range []string{"◐ ", "tour-polish"} {
		if st := styleOf(t, tile, text); st.Fg != nil {
			t.Errorf("with no colour %q is drawn in %v", text, st.Fg)
		}
	}
}

// A mark the entry did not bring is the role's default, ASCII under TW_MARKS=ascii;
// an empty or unknown role has none.
func TestGlanceDefaultMarks(t *testing.T) {
	saved := asciiMarks
	t.Cleanup(func() { asciiMarks = saved })
	for _, c := range []struct {
		ascii bool
		role  string
		want  string
	}{
		{false, "ok", "●"}, {false, "busy", "◐"}, {false, "hold", "‖"}, {false, "bad", "✗"}, {false, "other", "◇"}, {false, "quiet", "○"},
		{true, "ok", "*"}, {true, "busy", ">"}, {true, "hold", "="}, {true, "bad", "x"}, {true, "other", "^"}, {true, "quiet", "-"},
		{false, "", ""}, {false, "nonsense", ""}, {false, " OK ", "●"},
	} {
		asciiMarks = c.ascii
		e, ok := parseGlanceEntry(c.role+":text", 20)
		if mark, _ := e.markOf(); !ok || mark != c.want {
			t.Errorf("ascii %v role %q: mark %q, want %q", c.ascii, c.role, mark, c.want)
		}
	}
	asciiMarks = false
	if e, _ := parseGlanceEntry("ok:✓ done", 20); e.mark != "✓" {
		t.Errorf("an entry's own mark: %+v", e)
	}
}

// Drawing a list costs no allocation per row beyond what the box's lines cost
// (cost gate): parse at reading time, not at draw time.
func TestGlanceDrawAllocatesNothingPerRow(t *testing.T) {
	var mid []string
	for i := 0; i < 16; i++ {
		mid = append(mid, fmt.Sprintf("busy:◐ stitch-%d", i))
	}
	draw := func(far, list string) float64 {
		tile := glanceFixture(far, list)
		m := cardModel(120, 44, tile)
		m.zoomTo(1.0, 0, 0)
		m.relayout()
		m.markAll()
		m.compose()
		return testing.AllocsPerRun(50, func() { tile.drawPanes(false, false) })
	}
	one := draw(tourFar, "busy:◐ stitch-0")
	sixteen := draw(tourFar, strings.Join(mid, ";"))
	// The collapse of the lines slice costs a handful; per row it costs nothing.
	if sixteen-one > 4 {
		t.Errorf("15 more list rows cost %.0f more allocations a draw (1 row: %.0f, 16: %.0f)", sixteen-one, one, sixteen)
	}
}

var _ color.Color

// badgeText is the badge line g draws in width cells, as text.
func badgeText(g *glance, width int) string {
	tile := &Tile{}
	tile.Cache = *uv.NewBuffer(80, 3)
	tile.putGlance(0, 0, width, "", paneLine{role: roleGlanceHead, g: g}, true, inkFor(false), nil)
	var row strings.Builder
	for x := 0; x < 80; x++ {
		row.WriteString(tile.Cache.CellAt(x, 0).Content)
	}
	return strings.TrimRight(row.String(), " ")
}

// The mark rule (the orchestrator's decision, 2026-11-27): a mark written beside its
// count, spaced or not, and any count size, draw the same; a count with no mark gets
// the role's default; a word is text, so "go" is no mark; a mark joins a count and
// stands apart from a word.
func TestBadgeLineDrawsMarkAndCountAlike(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{":loom;busy:◐ 2;busy:◐2;busy:◐10;busy:2;busy:10;ok:● ready;quiet:●?1", "loom ◐2 ◐2 ◐10 ◐2 ◐10 ● ready ●?1"},
		{"ok:go;hold:ready;ok:●ready", "● go ‖ ready ● ready"},
	} {
		if got := badgeText(parseGlance(c.in, ""), 80); got != c.want {
			t.Errorf("badge line %q, want %q", got, c.want)
		}
	}
	// A list row has a space after its mark whatever follows.
	tile := glanceFixture("", "busy:◐2;busy:10")
	rows := glanceRows(t, tile, 1.0)
	if rowWith(rows, 0, "◐ 2") < 0 || rowWith(rows, 0, "◐ 10") < 0 {
		t.Errorf("list rows:\n%s", strings.Join(rows, "\n"))
	}
}

// The mark of an entry with no role takes the text's ink (the quiet one for an empty
// role), on a card and on one behind another, not the terminal's own foreground.
func TestMarkOfNoRoleTakesTheTextInk(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.TrueColor
	tile := glanceFixture("", ":+7 more;+3 plain more")
	glanceRows(t, tile, 1.0)
	for _, dim := range []bool{false, true} {
		tile.drawPanes(false, dim)
		ink := inkFor(dim)
		if st := styleOf(t, tile, "+ 7"); !sameColour(st.Fg, ink.branch) || st.Fg == nil {
			t.Errorf("dim %v: the mark of an empty role is %v, want the quiet ink %v", dim, st.Fg, ink.branch)
		}
		if st := styleOf(t, tile, "more"); !sameColour(st.Fg, ink.branch) {
			t.Errorf("dim %v: the text of an empty role is %v, want %v", dim, st.Fg, ink.branch)
		}
		if st := styleOf(t, tile, "+ 3"); !sameColour(st.Fg, ink.lead) || st.Fg == nil {
			t.Errorf("dim %v: the mark of an entry with no colon is %v, want the bright ink %v", dim, st.Fg, ink.lead)
		}
	}
}

// A card behind another draws the role colours dimmed; the head row is bold; quiet and
// empty-role text take the quiet ink, the other rows the middle one.
func TestGlanceInksOnCardsAndBehind(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.TrueColor
	tile := glanceFixture(":headlabel;busy:◐ 2", "busy:◐ working;quiet:○ resting;:heading")
	glanceRows(t, tile, 1.0)
	if st := styleOf(t, tile, "headlabel"); st.Attrs&uv.AttrBold == 0 {
		t.Errorf("the head row is not bold: %+v", st)
	}
	for _, dim := range []bool{false, true} {
		tile.drawPanes(false, dim)
		ink, roles := inkFor(dim), glanceColours(dim)
		if st := styleOf(t, tile, "◐ working"); !sameColour(st.Fg, roles[glanceBusy]) {
			t.Errorf("dim %v: a busy mark is %v, want %v", dim, st.Fg, roles[glanceBusy])
		}
		if st := styleOf(t, tile, "working"); !sameColour(st.Fg, ink.repo) {
			t.Errorf("dim %v: a busy row's text is %v, want the middle ink %v", dim, st.Fg, ink.repo)
		}
		for _, w := range []string{"resting", "heading"} {
			if st := styleOf(t, tile, w); !sameColour(st.Fg, ink.branch) {
				t.Errorf("dim %v: %q is %v, want the quiet ink %v", dim, w, st.Fg, ink.branch)
			}
		}
	}
	if n, d := glanceColours(false), glanceColours(true); sameColour(n[glanceBusy], d[glanceBusy]) {
		t.Error("the dimmed role colours are the normal ones")
	}
}

// In a terminal of 16 colours the dimmed role colours would fold together, so there
// they are the normal ones, and the normal ones keep apart.
func TestGlanceColoursIn16Colours(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.ANSI
	n, d := glanceColours(false), glanceColours(true)
	for r := glanceOK; r < nGlanceRoles; r++ {
		if !sameColour(n[r], d[r]) {
			t.Errorf("16 colours: dim %s is %v, want the normal %v", glanceRoleInfo[r].name, d[r], n[r])
		}
	}
	for r := glanceOK; r < nGlanceRoles; r++ {
		for q := r + 1; q < nGlanceRoles; q++ {
			if sameColour(n[r], n[q]) {
				t.Logf("16 colours: %s and %s fold to one colour (%v); their marks differ", glanceRoleInfo[r].name, glanceRoleInfo[q].name, n[r])
			}
		}
	}
}

// A borderless block of a pane with only a list draws as it does without a glance.
func TestBorderlessBlockWithOnlyAListDrawsAsWithout(t *testing.T) {
	draw := func(mid string) string {
		tile := &Tile{ID: "@7", Name: "loom", Win: Size{120, 40}, Panes: panes(
			glancePane("", mid, Pane{ID: "%2", X: 0, Y: 0, Width: 21, Height: 40, Command: "easyloom", Title: "tt", Path: "/tmp"}),
			Pane{ID: "%1", X: 22, Y: 0, Width: 98, Height: 40, Active: true, Command: "zsh", Path: "/tmp"})}
		m := cardModel(120, 44, tile)
		m.zoomTo(0.5, 0, 0)
		m.relayout()
		if bs := paneBoxes(tile.Win, tile.Panes, tile.content().Width, tile.content().Height); bs[0].bordered() {
			t.Fatalf("not a block: %dx%d", bs[0].w, bs[0].h)
		}
		return strings.Join(m.screenText(), "\n")
	}
	if got, want := draw(tourMid), draw(""); got != want {
		t.Errorf("a list-only block differs from one with no glance:\n%s\nwant\n%s", got, want)
	}
}

// docs/interface.md's role table is the code's: the words, colours, marks and ASCII
// marks, in order.
func TestInterfaceDocRoleTableMatchesTheCode(t *testing.T) {
	doc, err := os.ReadFile("../../docs/interface.md")
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile("(?m)^\\| `(ok|busy|hold|bad|other|quiet)` \\|[^|]*\\| (\\d+) [a-z]+ \\| `([^`]+)` \\| `([^`]+)` \\|$")
	rows := row.FindAllStringSubmatch(string(doc), -1)
	if len(rows) != int(nGlanceRoles-glanceOK) {
		t.Fatalf("the doc has %d role rows, want %d", len(rows), nGlanceRoles-glanceOK)
	}
	for i, m := range rows {
		info := glanceRoleInfo[glanceOK+glanceRole(i)]
		if m[1] != info.name || m[2] != info.colour || m[3] != info.mark || m[4] != info.ascii {
			t.Errorf("doc row %v differs from the code's %+v", m[1:], info)
		}
	}
	for _, c := range []string{"8 entries", "16 cells", "16 rows", "60 cells", "8 KiB"} {
		if !strings.Contains(string(doc), c) {
			t.Errorf("the doc does not state the limit %q", c)
		}
	}
}

// belowBar is a view without its top bar row. The no-glance hash tests pin what a card
// draws, taken from master (39d270d), and the bar changes with its own work (the state
// counts moved right of the zoom controls, glance-legibility item 5), so they hash what
// lies under it.
func belowBar(view string) string {
	_, rest, _ := strings.Cut(view, "\n")
	return rest
}

// A glance replaces the default lines (glance-replaces-defaults, Bob, 2026-11-27): a pane with
// only a badge line (ai-kit's easyloom with an empty queue) shows the badge line and none of
// its title, repository and branch, or command. What says its state stays.
func TestBadgeLineAloneReplacesTheDefaultLines(t *testing.T) {
	tile := glanceFixture(":loom", "")
	tile.Panes[1].Repo, tile.Panes[1].Branch = "ai-kit", "main"
	rows := glanceRows(t, tile, 0.75)
	text := strings.Join(rows, "\n")
	if rowWith(rows, 0, "loom") < 0 {
		t.Fatalf("no badge line:\n%s", text)
	}
	for _, gone := range []string{"easyloom", "ai-kit", "main", "/tmp"} {
		// the left pane's own "/tmp" is a default line of a pane with no glance: count only the right
		// half of each row, after the left box's heavy rule
		for _, r := range rows {
			if i := strings.LastIndex(r, "┃"); i >= 0 && strings.Contains(r[i:], gone) {
				t.Errorf("%q shows beside the glance:\n%s", gone, text)
			}
		}
	}
	// What says the pane's state stays: meters, note and status text come after the head row.
	p := glancePane(":loom", "", Pane{Command: "easyloom", Title: "t", Repo: "ai-kit", Branch: "main", Meters: "5h:4:76", Note: "checking"})
	var roles []lineRole
	for _, ln := range (&Tile{}).paneBody(&p) { // a tile of its own: the fixture's pane has the same badge line
		roles = append(roles, ln.role)
	}
	if want := []lineRole{roleGlanceHead, roleMeter, roleNote}; !reflect.DeepEqual(roles, want) {
		t.Errorf("roles %v, want %v", roles, want)
	}
}

// A list alone replaces the defaults where it draws; where it does not (a live box, a borderless
// block) it replaces nothing, and the pane's box keeps its first line.
func TestListAloneKeepsTheDefaultsWhereItIsNotDrawn(t *testing.T) {
	tile := &Tile{}
	p := glancePane("", tourMid, Pane{Command: "easyloom", Title: "title", Path: "/tmp"})
	if lines := tile.paneBodyIn(&p, false); len(lines) == 0 || lines[0].role != roleTitle {
		t.Errorf("a list that is not drawn replaced the pane's lines: %+v", lines)
	}
	if lines := tile.paneBodyIn(&p, true); lines[0].role != roleGlanceRow {
		t.Errorf("a list that is drawn left the default lines first: %+v", lines)
	}
}

// A pane with a glance has no where line, so nothing draws on its bottom row; the pane beside it
// with none has its where line on the bottom.
func TestGlancePaneHasNoWhereLineAtItsFoot(t *testing.T) {
	tile := glanceFixture(":loom", "")
	tile.Panes[0].Repo, tile.Panes[0].Branch = "tw", "main"
	tile.Panes[1].Repo, tile.Panes[1].Branch = "ai-kit", "main"
	rows := glanceRows(t, tile, 0.75)
	foot := rowWith(rows, 0, "◢") // the card's own border is the boxes' foot
	if foot < 0 || !strings.Contains(rows[foot-1], "tw · main") || strings.Contains(rows[foot-1], "ai-kit") {
		t.Errorf("row above the boxes' foot is %q; want the shell's where line only", rows[foot-1])
	}
}
