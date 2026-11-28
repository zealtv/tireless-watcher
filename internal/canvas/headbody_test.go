package canvas

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// Head and body (glance-head-and-body, Bob's pick "B with the cap", 2026-11-27 16:06).

// headTile is a lone pane of 60 cells at 75%: a box about 33 cells of text wide, 10 rows
// high, with the glance (far, mid). boxText reads its rows.
func headTile(far, mid string) *Tile {
	return loneTile(glancePane(far, mid, Pane{Command: "easymoot", Path: "/x"}))
}

func headRows(t *testing.T, far, mid string) []string {
	t.Helper()
	return boxText(glanceRows(t, headTile(far, mid), 0.75))
}

// The first " › " ends the head; a row without one, or with nothing after it (or before it),
// has no head and draws as written.
func TestParseHeadAndBody(t *testing.T) {
	for _, c := range []struct{ in, head, body string }{
		{"ok:ai-kit › reviewing it", "ai-kit", "reviewing it"},
		{"ok:ai-kit › reviewing › twice", "ai-kit", "reviewing › twice"},
		{"ok:● ai-kit › reviewing", "ai-kit", "reviewing"},
		{"ok:two words › the body", "two words", "the body"},
		{"ok:ai-kit ›", "", ""},
		{"ok:ai-kit › ", "", ""},
		{"ok:› reviewing", "", ""},
		{"ok: › reviewing", "", ""},
		{"ok:ai-kit>reviewing", "", ""},
		{"ok:ai-kit›reviewing", "", ""},
		{"ok:ai-kit - reviewing", "", ""},
		{"ok:no separator", "", ""},
	} {
		g := parseGlance("", c.in)
		if g == nil || len(g.mid) != 1 {
			t.Fatalf("%q parsed to %+v", c.in, g)
		}
		if e := g.mid[0]; e.head != c.head || e.body != c.body || e.headW != len([]rune(c.head)) {
			t.Errorf("%q: head %q body %q (%d cells), want %q and %q", c.in, e.head, e.body, e.headW, c.head, c.body)
		}
	}
	// The row's text stays whole for every other reader (far cards, the strip).
	if e := parseGlance("", "ok:ai-kit › reviewing").mid[0]; e.text != "ai-kit › reviewing" {
		t.Errorf("text %q", e.text)
	}
}

// The column is as wide as the longest head up to a third of the text width; each body starts
// two cells after it; a longer head takes form A and the others keep the column.
func TestHeadsFormAColumnUpToACap(t *testing.T) {
	g := parseGlance("", "ok:ai-kit › one;busy:easyloom › two;quiet:easyloom-tools › three;ok:plain row")
	var lines []paneLine
	for i := range g.mid {
		lines = append(lines, paneLine{role: roleGlanceRow, g: g, row: i})
	}
	// 36 cells: the cap is 12, so the column is easyloom's 8 wide, after the mark and its space.
	layoutHeads(lines, false, func(int) (int, int, int) { return 36, 36, 0 })
	if got := []int{lines[0].bodyCol, lines[1].bodyCol}; got[0] != 2+8+2 || got[1] != 2+8+2 {
		t.Errorf("the bodies start at %v, want both 12", got)
	}
	if lines[0].text != "one" || lines[0].head != "ai-kit" {
		t.Errorf("row 0: head %q body %q", lines[0].head, lines[0].text)
	}
	// Form A: its body two cells after its head (14 cells wide), without disturbing the column.
	if lines[2].bodyCol != 2+14+2 || lines[2].head != "easyloom-tools" {
		t.Errorf("a head past the cap has bodyCol %d, head %q", lines[2].bodyCol, lines[2].head)
	}
	// With no free row a head too wide for its room is cut in the middle to leave its body room.
	g2 := parseGlance("", "ok:a-head-far-wider-than-the-room-it-has-here › body")
	cut := []paneLine{{role: roleGlanceRow, g: g2, row: 0}}
	layoutHeads(cut, false, func(int) (int, int, int) { return 36, 36, 0 })
	if cut[0].bodyCol != 2+(36-2-2-len("body"))+2 || !strings.Contains(cut[0].head, "…") {
		t.Errorf("a long head is %q, body at %d", cut[0].head, cut[0].bodyCol)
	}
	// With a free row it is left whole for the stacked form (wrapSpare).
	cut = []paneLine{{role: roleGlanceRow, g: g2, row: 0}}
	layoutHeads(cut, true, func(int) (int, int, int) { return 36, 36, 0 })
	if cut[0].bodyCol != 0 {
		t.Errorf("a head that needs cutting was laid out beside its body when the box has a free row")
	}
	if lines[3].bodyCol != 0 || lines[3].text != "" {
		t.Errorf("a row with no head was laid out: %+v", lines[3])
	}
}

// A mark of two cells moves its head right, and the bodies still start in one column.
func TestHeadColumnHoldsAcrossMarkWidths(t *testing.T) {
	g := parseGlance("", "ok:●? ai-kit › one;busy:easyloom › two")
	lines := []paneLine{{role: roleGlanceRow, g: g, row: 0}, {role: roleGlanceRow, g: g, row: 1}}
	layoutHeads(lines, false, func(int) (int, int, int) { return 40, 40, 0 })
	if lines[0].bodyCol != lines[1].bodyCol || lines[0].bodyCol == 0 {
		t.Errorf("bodies at %d and %d", lines[0].bodyCol, lines[1].bodyCol)
	}
}

func TestMidBoxBodiesStartInAColumn(t *testing.T) {
	rows := headRows(t, ":moot", "ok:ai-kit › reviewing it;busy:easyloom › waiting;quiet:easyhog › idle")
	a, b, c := rowWith(rows, 0, "reviewing it"), rowWith(rows, 0, "waiting"), rowWith(rows, 0, "idle")
	if a < 0 || b < 0 || c < 0 {
		t.Fatalf("a body is missing:\n%s", strings.Join(rows, "\n"))
	}
	ca, cb, cc := column(rows[a], "reviewing"), column(rows[b], "waiting"), column(rows[c], "idle")
	if ca != cb || cb != cc {
		t.Errorf("bodies start at %d, %d and %d:\n%s", ca, cb, cc, strings.Join(rows, "\n"))
	}
	// The head of the longest name ends two cells before the column.
	if want := column(rows[b], "easyloom") + len("easyloom") + 2; cb != want {
		t.Errorf("the column starts at %d, want %d:\n%s", cb, want, strings.Join(rows, "\n"))
	}
	if strings.Contains(strings.Join(rows, "\n"), "›") {
		t.Errorf("the separator is drawn:\n%s", strings.Join(rows, "\n"))
	}
}

// A body wraps under where it started, onto the box's free rows.
func TestMidBoxBodyWrapsUnderItself(t *testing.T) {
	rows := headRows(t, ":moot", "ok:ai-kit › reviewing glance-legibility with a second opinion;busy:easyhog › idle")
	at := rowWith(rows, 0, "ai-kit")
	if at < 0 {
		t.Fatalf("no row:\n%s", strings.Join(rows, "\n"))
	}
	col := column(rows[at], "reviewing")
	next := rows[at+1]
	if strings.TrimSpace(next) == "" || len(next)-len(strings.TrimLeft(next, " ")) != col {
		t.Errorf("the second row does not hang under the body (column %d):\n%s", col, strings.Join(rows, "\n"))
	}
	if strings.Contains(strings.Join(rows, "\n"), "…") {
		t.Errorf("a body that fits the free rows is cut:\n%s", strings.Join(rows, "\n"))
	}
	if i := rowWith(rows, 0, "easyhog"); i < at+2 {
		t.Errorf("the next row comes before the body ended:\n%s", strings.Join(rows, "\n"))
	}
}

// A head past the cap is form A: its body two cells after it, its wrapped rows hanging under that
// body, while the other rows keep the column.
func TestMidBoxLongHeadTakesFormA(t *testing.T) {
	rows := headRows(t, ":moot", "ok:ai-kit › one;busy:tireless-watcher › reviewing the glance stitch for a long while;quiet:easyhog › two")
	long, a, c := rowWith(rows, 0, "tireless-watcher"), rowWith(rows, 0, "one"), rowWith(rows, 0, "two")
	if long < 0 || a < 0 || c < 0 {
		t.Fatalf("a row is missing:\n%s", strings.Join(rows, "\n"))
	}
	if got, want := column(rows[long], "reviewing"), column(rows[long], "tireless-watcher")+len("tireless-watcher")+2; got != want {
		t.Errorf("the long head's body starts at %d, want %d:\n%s", got, want, strings.Join(rows, "\n"))
	}
	if column(rows[a], "one") != column(rows[c], "two") || column(rows[a], "one") >= column(rows[long], "reviewing") {
		t.Errorf("the other rows lost the column:\n%s", strings.Join(rows, "\n"))
	}
	hang := rows[long+1]
	if want := column(rows[long], "reviewing"); len(hang)-len(strings.TrimLeft(hang, " ")) != want {
		t.Errorf("the wrapped row does not hang under the body (column %d):\n%s", want, strings.Join(rows, "\n"))
	}
}

// Where a head and its body do not fit side by side, the head stands alone and the body wraps
// under it onto free rows; a box with none cuts the head in the middle and the body at its end.
func TestMidBoxNarrowHeadStacksOrIsCut(t *testing.T) {
	mid := "ok:tireless-watcher-of-the-moot › reviewing it"
	rows := headRows(t, ":moot", mid)
	at := rowWith(rows, 0, "tireless")
	if at < 0 || !strings.Contains(rows[at+1], "reviewing it") || strings.Contains(rows[at], "reviewing") {
		t.Errorf("the head is not alone over its body:\n%s", strings.Join(rows, "\n"))
	}
	if strings.Contains(strings.Join(rows, "\n"), "›") {
		t.Errorf("the separator is drawn:\n%s", strings.Join(rows, "\n"))
	}
	// No free row: a list as long as the box cuts the head in the middle and the body at its end.
	fill := strings.Repeat(";ok:x › y", 8)
	full := headRows(t, ":moot", mid+" and then a good deal more to say about it"+fill)
	i := rowWith(full, 0, "…")
	if i < 0 || !strings.Contains(full[i], "reviewin") || !strings.HasSuffix(full[i], "…") || strings.Contains(full[i], "tireless-watcher-of-the-moot") || !strings.Contains(strings.Split(full[i], "reviewin")[0], "…") {
		t.Errorf("a full box does not cut the head in the middle and the body at its end:\n%s", strings.Join(full, "\n"))
	}
}

// A body takes the box's rows the way a list row does: the top rows first, then "…".
func TestMidBodyEndsInAnEllipsisWhenTheBoxIsFull(t *testing.T) {
	rows := headRows(t, ":moot", "ok:ai-kit › "+strings.Repeat("a long winded status ", 8))
	text := strings.Join(rows, "\n")
	if n := strings.Count(text, "…"); n != 1 {
		t.Errorf("%d ellipses, want one at the end:\n%s", n, text)
	}
}

// A row with no separator, or nothing on one side of it, draws exactly as it did: as written.
func TestRowsWithoutAHeadDrawAsBefore(t *testing.T) {
	rows := headRows(t, ":moot", "ok:ai-kit ›;busy:easyloom ›x;quiet:easyhog - idle")
	for _, want := range []string{"● ai-kit ›", "◐ easyloom ›x", "○ easyhog - idle"} {
		if rowWith(rows, 0, want) < 0 {
			t.Errorf("%q is not drawn as written:\n%s", want, strings.Join(rows, "\n"))
		}
	}
}

// A list row outside a box (a far card's, the strip) has no layout: it draws its whole text.
func TestRowWithoutALayoutKeepsTheWholeText(t *testing.T) {
	g := parseGlance("", "ok:ai-kit › reviewing")
	if g.mid[0].text != "ai-kit › reviewing" {
		t.Errorf("text %q", g.mid[0].text)
	}
	tile := &Tile{}
	tile.Cache = *uv.NewBuffer(40, 1)
	tile.putGlance(0, 0, 40, "", paneLine{role: roleGlanceRow, g: g, row: 0}, false, inkFor(false), nil)
	var row strings.Builder
	for x := 0; x < 40; x++ {
		row.WriteString(tile.Cache.CellAt(x, 0).Content)
	}
	if got := strings.TrimRight(row.String(), " "); got != "● ai-kit › reviewing" {
		t.Errorf("a row without a layout draws %q", got)
	}
}

// Renders pinned for glance-head-and-body: easymoot's listener list (the brief's entries, and one
// long name over the cap) in a quarter-width and a half-width pane, at 75% and 60%. Read the files
// in testdata/headbody; TW_UPDATE_GOLDEN=1 rewrites them, and TW_GLANCE_CAPTURE_DIR=<dir> also
// writes the captures. The list's text is the brief's example; the window around it is made up.
const listeners = "ok:tireless-watcher › reviewing glance-legibility (Opus);busy:ai-kit › working orchestrate status lines;" +
	"quiet:coordinator › waiting on G5 (Bob);hold:glance-head-and-body-worker › paused for the check slot"

func headBodyWindow(mootWidth int) *Tile {
	moot := glancePane(":moot;ok:●2;busy:◐1;quiet:●?1", listeners,
		Pane{ID: "%2", X: 60, Y: 0, Width: mootWidth, Height: 40, Command: "easymoot", Path: "/home/user/repos/coordinator"})
	agent := Pane{ID: "%1", X: 0, Y: 0, Width: 59, Height: 40, Active: true, Command: "2.1.332", Title: "✳ Claude Code", Repo: "coordinator", Branch: "main", Path: "/home/user/repos/coordinator"}
	if mootWidth > 40 {
		agent.Width, moot.X = 29, 30
	}
	return &Tile{ID: "@71", Name: "coordinator", Win: Size{120, 40}, Panes: panes(agent, moot)}
}

func TestHeadBodyPinnedRenders(t *testing.T) {
	update, capture := os.Getenv("TW_UPDATE_GOLDEN") != "", os.Getenv("TW_GLANCE_CAPTURE_DIR")
	for _, c := range []struct {
		name  string
		width int
		zoom  float64
	}{{"quarter-75", 30, 0.75}, {"quarter-60", 30, 0.6}, {"half-75", 59, 0.75}, {"half-60", 59, 0.6}} {
		got := cardRows(t, headBodyWindow(c.width), c.zoom)
		path := filepath.Join("testdata", "headbody", c.name+".txt")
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

// Review fixes (2026-11-27, Opus review of 24f6e37).

// H1: rows above that use the free rows leave none to stack a long head on; it takes the middle
// cut and its body the end cut on one row, not one cut across head, separator and body.
func TestMidBoxHeadOverTheCapWithNoFreeRowLeftIsCutBesideItsBody(t *testing.T) {
	rows := headRows(t, ":moot", "ok:ai-kit › reviewing glance-legibility with a second opinion;"+
		"busy:easyhog › waiting on the coordinator for the review of the whole thing;"+
		"quiet:easyloom › something something something something something;"+
		"hold:tireless-watcher-of-the-long-name › paused;ok:x › y")
	i := rowWith(rows, 0, "paused")
	if i < 0 {
		t.Fatalf("no row for the long head:\n%s", strings.Join(rows, "\n"))
	}
	if r := rows[i]; !strings.Contains(r, "tireless-wa") || !strings.Contains(r, "…") || strings.Contains(r, "›") || !strings.HasSuffix(r, "  paused") {
		t.Errorf("the long head is not cut in the middle beside its body:\n%s", strings.Join(rows, "\n"))
	}
}

// H1 at the unit: cutHeads takes what wrapSpare left, and leaves a laid-out or stacked row alone.
func TestCutHeadsLaysOutWhatIsLeft(t *testing.T) {
	g := parseGlance("", "ok:a-head-far-wider-than-the-room-it-has-here › body;ok:ai-kit › one")
	lines := []paneLine{{role: roleGlanceRow, g: g, row: 0}, {role: roleGlanceRow, g: g, row: 1}}
	lines[1].text = "ai-kit" // stacked by wrapSpare: its first row is the head alone
	cutHeads(lines, func(int) (int, int, int) { return 36, 36, 0 })
	if lines[0].bodyCol == 0 || !strings.Contains(lines[0].head, "…") || lines[0].text != "body" {
		t.Errorf("the row left over was not laid out: %+v", lines[0])
	}
	if lines[1].bodyCol != 0 || lines[1].text != "ai-kit" {
		t.Errorf("a stacked row was laid out: %+v", lines[1])
	}
}

// M1: a body shorter than bodyMin keeps only its own width, so a row that fits whole stays on one row.
func TestShortBodyBesideALongHeadKeepsTheHeadWhole(t *testing.T) {
	g := parseGlance("", "ok:glance-head-and-body › idle")
	for _, free := range []bool{false, true} {
		lines := []paneLine{{role: roleGlanceRow, g: g, row: 0}}
		layoutHeads(lines, free, func(int) (int, int, int) { return 33, 33, 0 })
		if lines[0].head != "glance-head-and-body" || lines[0].bodyCol != 2+20+2 {
			t.Errorf("free=%v: head %q, body at %d", free, lines[0].head, lines[0].bodyCol)
		}
	}
	rows := headRows(t, ":moot", "ok:glance-head-and-body › idle")
	if rowWith(rows, 0, "glance-head-and-body  idle") < 0 {
		t.Errorf("a row that fits whole is not on one row:\n%s", strings.Join(rows, "\n"))
	}
}

// L2: a 60-cell cut that leaves only "…" of the body leaves the row its head alone.
func TestBodyCutToAnEllipsisIsTheHeadAlone(t *testing.T) {
	g := parseGlance("", "ok:"+strings.Repeat("h", 56)+" › body text here")
	e := g.mid[0]
	if e.head != "" || e.body != "" || strings.Contains(e.text, "›") || strings.Contains(e.text, "…") || e.text != strings.Repeat("h", 56) {
		t.Errorf("head %q body %q text %q", e.head, e.body, e.text)
	}
	rows := headRows(t, ":moot", "ok:"+strings.Repeat("h", 56)+" › body text here")
	if strings.Contains(strings.Join(rows, "\n"), "›") {
		t.Errorf("the separator is drawn:\n%s", strings.Join(rows, "\n"))
	}
}

// L1 (g): a body takes every free row the box has: head row plus the spare rows.
func TestBodyTakesEveryFreeRow(t *testing.T) {
	g := parseGlance("", "ok:ai-kit › "+strings.Repeat("word ", 12))
	lines := []paneLine{{role: roleGlanceRow, g: g, row: 0, bodyCol: 10, text: g.mid[0].body, head: "ai-kit"}}
	got := wrapSpare(lines, 4, func(int) (int, int, int) { return 22, 22, 0 })
	if len(got) != 4 || !strings.HasSuffix(got[3].text, "…") {
		t.Errorf("%d rows, want 4 with the last cut: %+v", len(got), got)
	}
}

// L1 (h): the column counts the widest head's own mark, so a two-cell mark on it moves the bodies.
func TestColumnCountsTheWidestHeadsMark(t *testing.T) {
	g := parseGlance("", "ok:●? easyloom › two;busy:ai-kit › one")
	lines := []paneLine{{role: roleGlanceRow, g: g, row: 0}, {role: roleGlanceRow, g: g, row: 1}}
	layoutHeads(lines, false, func(int) (int, int, int) { return 40, 40, 0 })
	if want := 2 + 1 + 8 + 2; lines[0].bodyCol != want || lines[1].bodyCol != want {
		t.Errorf("bodies at %d and %d, want %d", lines[0].bodyCol, lines[1].bodyCol, want)
	}
}

// L1 (a, i): a glance row on line 0 has the narrower first-row room (the state mark takes cells),
// and a body that would keep less than it needs there leaves the row unsplit.
func TestFirstLineRoomLimitsItsBody(t *testing.T) {
	g := parseGlance("", "ok:abcdef › abcdefghij more words")
	lines := []paneLine{{role: roleGlanceRow, g: g, row: 0}}
	layoutHeads(lines, false, func(int) (int, int, int) { return 30, 30, 0 })
	if lines[0].bodyCol != 2+6+2 {
		t.Fatalf("with room, body at %d", lines[0].bodyCol)
	}
	lines = []paneLine{{role: roleGlanceRow, g: g, row: 0}}
	layoutHeads(lines, false, func(int) (int, int, int) { return 18, 30, 0 })
	if lines[0].bodyCol != 0 {
		t.Errorf("a first row of 18 cells holds its body at %d, 8 cells wide", lines[0].bodyCol)
	}
}

// L1 (o): a head is never cut to fewer than headMin cells.
func TestHeadIsNotCutBelowItsMinimum(t *testing.T) {
	g := parseGlance("", "ok:a-long-head-name › abcdefghij more words")
	lines := []paneLine{{role: roleGlanceRow, g: g, row: 0}}
	layoutHeads(lines, false, func(int) (int, int, int) { return 16, 16, 0 }) // 16-2-2-10 = 2 cells left for the head
	if lines[0].bodyCol != 0 {
		t.Errorf("a head cut to 2 cells was laid out: %+v", lines[0])
	}
	layoutHeads(lines, false, func(int) (int, int, int) { return 17, 17, 0 }) // 3 cells
	if lines[0].bodyCol != 2+3+2 {
		t.Errorf("a head cut to 3 cells: body at %d", lines[0].bodyCol)
	}
}

// M2, settled by the coordinator (2026-11-27 20:29, within Bob's pick): stack only where the name, two
// cells and the status's first word cannot stand side by side, in practice a quarter-width box.
// Elsewhere a name past the cap takes form A, whole.
func TestStackOnlyWhereNameAndFirstWordDoNotFitSideBySide(t *testing.T) {
	// A half-width box (33 cells): 20 + 2 + 9 fit in the 31 after the mark, so the long name takes form A.
	rows := headRows(t, ":moot", "ok:ai-kit › one;busy:tireless-watcher-xyz › reviewing glance-legibility today")
	long := rowWith(rows, 0, "tireless-watcher-xyz")
	if long < 0 || !strings.Contains(rows[long], "tireless-watcher-xyz  reviewing") {
		t.Fatalf("a long name that fits beside its first word is not in form A:\n%s", strings.Join(rows, "\n"))
	}
	if hang := rows[long+1]; len(hang)-len(strings.TrimLeft(hang, " ")) != column(rows[long], "reviewing") {
		t.Errorf("the wrapped row does not hang under the body:\n%s", strings.Join(rows, "\n"))
	}
	// A name too long for that stacks: its own row, the body under it.
	rows = headRows(t, ":moot", "ok:ai-kit › one;busy:tireless-watcher-of-the-moot › reviewing glance-legibility today")
	long = rowWith(rows, 0, "tireless-watcher-of")
	if long < 0 || strings.Contains(rows[long], "reviewing") || !strings.Contains(rows[long+1], "reviewing") {
		t.Errorf("a name too long to sit beside its first word does not stack:\n%s", strings.Join(rows, "\n"))
	}
	// A quarter-width box (12 cells of text at 75%: a pane 25 window cells wide, now that a shared
	// rule gives the boxes beside it a cell more than master's border and gap did) stacks every long
	// name, and keeps the column for the short.
	box := rightBox(strings.Split(cardRows(t, headBodyWindow(25), 0.75), "\n"))
	for _, head := range []string{"tire…tcher", "coor…nator"} {
		i := rowWith(box, 0, head)
		if i < 0 || strings.Contains(box[i], "reviewing") || strings.Contains(box[i], "waiting") || strings.TrimSpace(box[i+1]) == "" {
			t.Errorf("%s does not stand alone over its body:\n%s", head, strings.Join(box, "\n"))
		}
	}
}

// H1 again (the orchestrator, 21:10): the quarter-width box at 60% has 9 cells of text, and its last
// row, with no free row left to stack on, was one middle cut across head, separator and body
// (`‖ gla…lot`). It is a head cut in the middle and a body cut at its end.
func TestQuarterWidthLastRowIsACutHeadAndACutBody(t *testing.T) {
	// 9 cells of text; two more entries before the last, because the box is two rows taller now
	// that the card's border is its rule, and the last row must have no free row to stack on.
	tile := headBodyWindow(20)
	tile.Panes[1] = glancePane(":moot;ok:●2;busy:◐1;quiet:●?1", strings.Replace(listeners, "hold:", "ok:easyloom › one two three four;ok:ai-kit › one two three four;hold:", 1), tile.Panes[1])
	box := rightBox(strings.Split(cardRows(t, tile, 0.6), "\n"))
	i := rowWith(box, 0, "‖")
	if i < 0 {
		t.Fatalf("no last row:\n%s", strings.Join(box, "\n"))
	}
	if got := strings.TrimSpace(strings.TrimRight(box[i], " │┃╮╯")); got != "‖ g…r  p…" {
		t.Errorf("the last row draws %q, want a cut head and a cut body (‖ g…r  p…):\n%s", got, strings.Join(box, "\n"))
	}
}

// With less than that (a cell and its "…" for the body) the head stands alone, cut in the middle.
func TestCutHeadsLeavesTheHeadAloneWhenTheBodyHasNoRoom(t *testing.T) {
	g := parseGlance("", "ok:glance-head-and-body-worker › paused for the check slot")
	lines := []paneLine{{role: roleGlanceRow, g: g, row: 0}}
	cutHeads(lines, func(int) (int, int, int) { return 6, 6, 0 })
	if lines[0].bodyCol != 0 || !strings.Contains(lines[0].text, "…") || strings.Contains(lines[0].text, "paused") || !strings.HasPrefix(lines[0].text, "g") || !strings.HasSuffix(lines[0].text, "r") {
		t.Errorf("the head is not alone, cut in the middle: %+v", lines[0])
	}
	if got := ansi.StringWidth(lines[0].text); got > 4 {
		t.Errorf("the head is %d cells, the row has 4", got)
	}
}
