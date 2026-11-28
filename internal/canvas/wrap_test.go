package canvas

import (
	"reflect"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// midCut: the one cut for an identifier (glance-legibility item 4). It keeps the start and
// the end, never overshoots the room, never splits a wide character.
func TestMidCut(t *testing.T) {
	for _, c := range []struct {
		s    string
		room int
		want string
	}{
		{"glance-legibility-1-plain", 25, "glance-legibility-1-plain"},
		{"glance-legibility-1-plain", 15, "glance-…1-plain"},
		{"glance-legibility-1-plain", 14, midWant("glance-legibility-1-plain", 14)},
		{"tireless-watcher", 9, "tire…cher"},
		{"abcdef", 3, "a…f"},
		{"abcdef", 2, "a…"},
		{"abcdef", 1, "…"},
		{"abcdef", 0, ""},
		{"", 5, ""},
	} {
		if got := midCut(c.s, c.room); got != c.want {
			t.Errorf("midCut(%q, %d) = %q, want %q", c.s, c.room, got, c.want)
		}
	}
	for _, s := range []string{"日本語のウィンドウ名前がとても長い場合", "ab日本語のウィンドウ名前がとても長いcd", "emoji👍👍👍-name-👍👍👍"} {
		for room := 0; room <= 24; room++ {
			got := midCut(s, room)
			if w := ansi.StringWidth(got); w > room {
				t.Errorf("midCut(%q, %d) = %q is %d cells wide", s, room, got, w)
			}
			if strings.ContainsRune(got, '�') {
				t.Errorf("midCut(%q, %d) = %q is broken", s, room, got)
			}
			if ansi.StringWidth(s) > room && room >= 3 && !strings.Contains(got, "…") {
				t.Errorf("midCut(%q, %d) = %q has no ellipsis", s, room, got)
			}
		}
	}
}

// midWant is the middle cut worked out by hand for the table above: budget room-1, the
// start taking half and the end the rest.
func midWant(s string, room int) string {
	r := []rune(s)
	head := (room - 1) / 2
	tail := room - 1 - head
	return string(r[:head]) + "…" + string(r[len(r)-tail:])
}

// A long name in the sidebar and on a card's title bar keeps its start and its end; a folded
// family's " +N" stays whole after the name's own cut, and the names off the map take the
// same cut at the sidebar's foot.
func TestSidebarAndTitleCutNamesInTheMiddle(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6})
	m.Tiles[0].Name = "glance-legibility-1-plain-name"
	m.refreshStatuses()
	m.markAll()
	row := lines(m)[1]
	if want := midWant("glance-legibility-1-plain-name", sidebarDefaultWidth-2); !strings.Contains(row, want) {
		t.Errorf("the sidebar's name is not cut in the middle: %q", row)
	}

	// A crowded list folds to one line a row and the folded count follows the name.
	var rects [][4]int
	for i := 0; i < 20; i++ {
		rects = append(rects, [4]int{(i % 5) * 22, (i / 5) * 8, 20, 6})
	}
	m, _ = sideModel(rects...)
	m.Tiles[0].Name = "glance-legibility-1-plain-name"
	m.Tiles[1].parent, m.Tiles[2].parent = "@1", "@1"
	m.sidebar.folded = map[string]bool{"@1": true}
	m.markAll()
	m.compose()
	// The glyph takes column 0, the name column 1 to 26, less the " +2" it keeps whole.
	if line, want := side(lines(m)[1]), "▸"+midWant("glance-legibility-1-plain-name", sidebarDefaultWidth-2-1-len(" +2"))+" +2"; line != want {
		t.Errorf("a folded row's name is cut with its count, not before it: %q, want %q", line, want)
	}

	// The windows off the map: a long name keeps its end at the foot.
	m, off := footModel()
	off.Name = "scratch-window-for-the-friday-experiments"
	m.markAll()
	f := m.sidebarFoot()
	lclick(m, 3, f.y)
	if text := sideText(m); !strings.Contains(text, "scratch-win…experiments") {
		t.Errorf("a name off the map is not cut in the middle:\n%s", text)
	}
}

// Free rows before cutting (item 2): a note wraps onto the box's empty rows.
func TestMidBoxWrapsANoteOntoFreeRows(t *testing.T) {
	tile := glanceFixture("", "")
	tile.Panes[1].Note = "checking the race suite twice"
	rows := glanceRows(t, tile, 0.75)
	at := rowWith(rows, 0, "checking the")
	if at < 0 || !strings.Contains(rows[at+1], "race suite") || rowWith(rows, at+1, "twice") < 0 {
		t.Fatalf("the note did not wrap onto free rows:\n%s", strings.Join(rows, "\n"))
	}
	if strings.Contains(strings.Join(rows, "\n"), "…") {
		t.Errorf("a note that fits the free rows is cut:\n%s", strings.Join(rows, "\n"))
	}
	// Past the free rows it is cut, at its end, in the last row the box has.
	tile.Panes[1].Note = "checking the race suite twice before landing the stitch on master and then once more"
	rows = glanceRows(t, tile, 0.75)
	at = rowWith(rows, 0, "checking the")
	end := rowWith(rows, at, "…") // the note's last row: the lines after it (command, where) are whole
	if at < 0 || end < at+3 || strings.Contains(strings.Join(rows[at:end], "\n"), "…") || !strings.Contains(rows[end+1], "easyloom") {
		t.Errorf("a note too long for the box does not end in …:\n%s", strings.Join(rows, "\n"))
	}
}

// With no free row nothing wraps: the lines come back as they were, to be cut as before.
func TestWrapSpareNeedsAFreeRow(t *testing.T) {
	long := paneLine{text: "a note that is far too long for the cells it has", role: roleNote}
	lines := []paneLine{{text: "title", role: roleTitle}, long}
	at := func(int) (int, int, int) { return 12, 12, 0 }
	if got := wrapSpare(lines, 2, at); len(got) != 2 || got[1].text != long.text {
		t.Errorf("a full box wrapped: %+v", got)
	}
	got := wrapSpare(lines, 5, at)
	if len(got) != 5 || !got[2].cont || got[2].indent != 0 || got[4].text != "cells it has" {
		t.Errorf("three free rows: %+v", got)
	}
	more := []paneLine{{text: long.text + " and then some more words besides", role: roleNote}}
	if got := wrapSpare(more, 3, at); len(got) != 3 || !strings.HasSuffix(got[2].text, "…") {
		t.Errorf("a note past the free rows does not end in …: %+v", got)
	}
	// Too narrow a room is a column of fragments: nothing wraps in 3 cells (minWrap is 4).
	if got := wrapSpare([]paneLine{{text: long.text, role: roleNote}}, 6, func(int) (int, int, int) { return 3, 3, 0 }); len(got) != 1 {
		t.Errorf("a line wrapped in 3 cells: %+v", got)
	}
	// A title, a meter or a command is not prose: it never wraps.
	for _, r := range []lineRole{roleTitle, roleCommand, roleWhere, roleMeter} {
		if got := wrapSpare([]paneLine{{text: long.text, role: r}}, 4, at); len(got) != 1 {
			t.Errorf("role %v wrapped", r)
		}
	}
}

// A glance list row of several words wraps under its own text, not its mark; a name wider
// than the box takes the middle cut.
func TestMidBoxWrapsAListRowUnderItsText(t *testing.T) {
	tile := glanceFixture(tourFar, "busy:◐ review the glance legibility stitch;ok:● selection-set-and-the-mouse-handling-too")
	rows := glanceRows(t, tile, 0.75)
	at := rowWith(rows, 0, "◐ review the")
	if at < 0 {
		t.Fatalf("no wrapped row:\n%s", strings.Join(rows, "\n"))
	}
	col := func(row, sub string) int { return len([]rune(row[:strings.Index(row, sub)])) }
	if !strings.Contains(rows[at+1], "glance") || col(rows[at+1], "glance") != col(rows[at], "review") {
		t.Errorf("the second row is not under the row's text:\n%s", strings.Join(rows, "\n"))
	}
	if strings.Contains(rows[at+1], "◐") {
		t.Errorf("the mark repeats on the second row:\n%s", strings.Join(rows, "\n"))
	}
	if r := rowWith(rows, 0, "● selec"); r < 0 || !strings.Contains(rows[r], "…") || !strings.Contains(rows[r], "-too") {
		t.Errorf("a name too wide for the box is not cut in the middle:\n%s", strings.Join(rows, "\n"))
	}
}

// Rows the free rows cannot hold whole are cut in the middle rather than half wrapped.
func TestMidBoxListRowTooLongToWrapIsCutInTheMiddle(t *testing.T) {
	tile := glanceFixture(tourFar, "busy:◐ one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen")
	rows := glanceRows(t, tile, 0.5) // a box too small for the row's 60 cells at its width
	text := strings.Join(rows, "\n")
	if strings.Contains(text, "two three") && !strings.Contains(text, "…") {
		t.Errorf("a row the free rows cannot hold:\n%s", text)
	}
	if rowWith(rows, 0, "◐ one two") >= 0 && rowWith(rows, 0, "four five") >= 0 {
		t.Errorf("a half wrapped row:\n%s", text)
	}
}

// loneTile is a window of one 60×40 pane, drawn at 75% in a box about 35 cells wide and 10
// rows high, the shape the wrap tests read their rows from.
func loneTile(p Pane) *Tile {
	p.ID, p.Width, p.Height, p.Active = "%1", 60, 40, true
	return &Tile{ID: "@7", Name: "w", Win: Size{60, 40}, Panes: panes(p)}
}

// boxText is what a render shows inside the card's borders under its title bar, a row each,
// without the trailing spaces: a lone pane's box, whose rules are the card's own border.
func boxText(rows []string) []string {
	var out []string
	for _, r := range rows {
		r = strings.TrimSpace(r)
		if strings.HasPrefix(r, "│") && strings.HasSuffix(r, "│") && !strings.Contains(r, " @7 ") {
			out = append(out, strings.TrimRight(strings.TrimSuffix(strings.TrimPrefix(r, "│"), "│"), " "))
		}
	}
	return out
}

// rightBox is the text of the glance box the fixtures put at the right of the card, a row
// each, found between the left box's heavy rule and the card's border.
func rightBox(rows []string) []string {
	var out []string
	for _, r := range rows {
		if i := strings.LastIndex(r, "┃"); i >= 0 {
			r = strings.TrimSuffix(strings.TrimSpace(r[i+len("┃"):]), "│")
			out = append(out, strings.TrimRight(r, " "))
		}
	}
	return out
}

// column is the cell where sub starts in row.
func column(row, sub string) int { return len([]rune(row[:strings.Index(row, sub)])) }

// Every prose role wraps onto free rows and none ends in "…" while rows remain (item 2).
// The status text and the note wrap at the box's text column; @tw-idle is drawn as written, with
// no label, and the rows under its first sit under its first word.
func TestMidBoxWrapsEachProseRole(t *testing.T) {
	long := "reading the long review and then the whole of the fix list twice over"
	for _, c := range []struct {
		name  string
		pane  Pane
		first string // the words the first row starts with
		last  string // the words that wrap onto a later row
	}{
		{"status text", Pane{Command: "claude", Path: "/tmp", Status: "work", StatusText: long}, "reading the", "over"},
		{"@tw-idle", Pane{Command: "claude", Path: "/tmp", Idle: long}, "reading the", "over"},
		{"note", Pane{Command: "claude", Path: "/tmp", Note: long}, "reading the", "over"},
	} {
		rows := boxText(glanceRows(t, loneTile(c.pane), 0.75))
		first, last := rowWith(rows, 0, c.first), rowWith(rows, 0, c.last)
		if first < 0 || last <= first {
			t.Errorf("%s did not wrap:\n%s", c.name, strings.Join(rows, "\n"))
			continue
		}
		if strings.Contains(strings.Join(rows, ""), "…") {
			t.Errorf("%s ends in … with rows to spare:\n%s", c.name, strings.Join(rows, "\n"))
		}
		if c.name == "@tw-idle" {
			// No label: nothing says "next:", and the second row starts where the first does.
			if strings.Contains(strings.Join(rows, "\n"), "next:") {
				t.Errorf("the map added a label:\n%s", strings.Join(rows, "\n"))
			}
			if got, want := len(rows[first+1])-len(strings.TrimLeft(rows[first+1], " ")), column(rows[first], "reading"); got != want {
				t.Errorf("the second row starts at cell %d, the words at %d:\n%s", got, want, strings.Join(rows, "\n"))
			}
		}
	}
}

// The speaking pane's report wraps with its mark on the first row only, and the rows under
// it start under the words.
func TestMidBoxWrapsTheSpeakingReportUnderItsText(t *testing.T) {
	report := "CHECK SLOT before the race suite runs again"
	rows := strings.Join([]string{
		paneRow(map[field]string{fPaneID: "%1", fCommand: "claude", fStatus: "wait", fStatusText: report, fStatusAt: "1700000100"}),
		paneRow(map[field]string{fPaneID: "%2", fCommand: "easyloom", fStatus: "done", fStatusText: "queue read", fStatusAt: "1700000050"}),
	}, "\n")
	w := parseWindowsAt(rows, time.Unix(1700000200, 0))[0]
	w.Panes[0].X, w.Panes[0].Y, w.Panes[0].Width, w.Panes[0].Height = 0, 0, 60, 40
	w.Panes[1].X, w.Panes[1].Y, w.Panes[1].Width, w.Panes[1].Height = 61, 0, 60, 40
	tile := &Tile{ID: "@7", Name: "w", Win: Size{121, 40}, Panes: w.Panes}
	m := cardModel(120, 44, tile)
	tile.Sig = w.Signals
	tile.observe(w.Signals, t0)
	m.clock = func() time.Time { return t0 }
	m.zoomTo(0.75, 0, 0)
	m.relayout()
	text := strings.Join(m.screenText(), "\n")
	if n := strings.Count(text, speakMark); n != 1 {
		t.Fatalf("%d rows carry the speaking mark:\n%s", n, text)
	}
	rs := strings.Split(text, "\n")
	first, end := rowWith(rs, 0, speakMark), rowWith(rs, 0, "again")
	if first < 0 || end <= first || strings.Contains(strings.Join(rs[first:end+1], "\n"), "…") {
		t.Fatalf("the report did not wrap whole:\n%s", text)
	}
	if got, want := column(rs[first+1], "before"), column(rs[first], "CHECK"); got != want {
		t.Errorf("the second row of the report starts at cell %d, its words at %d:\n%s", got, want, text)
	}
}

// wrapRows: the rows hold all the text exactly when they do, a long word splits for prose and
// takes the middle cut for a name, and the last row ends in "…" only past the rows given.
func TestWrapRows(t *testing.T) {
	for _, c := range []struct {
		text        string
		first, rest int
		rows        int
		name        bool
		want        []string
		whole       bool
	}{
		{"aa bb cc dd", 5, 5, 2, false, []string{"aa bb", "cc dd"}, true},
		{"aa bb cc dd", 5, 5, 1, false, []string{"aa b…"}, false},
		{"aa bb cc dd", 5, 5, 3, false, []string{"aa bb", "cc dd"}, true},
		// The first row has fewer cells than the rest.
		{"aa bb cc dd ee", 5, 8, 3, false, []string{"aa bb", "cc dd ee"}, true},
		{"aa bb cc dd ee", 2, 8, 3, false, []string{"aa", "bb cc dd", "ee"}, true},
		// A prose word wider than the room splits; a name word takes the middle cut.
		{"x abcdefghij y", 6, 6, 4, false, []string{"x", "abcdef", "ghij y"}, true},
		{"x abcdefghij y", 6, 6, 4, true, []string{"x", "ab…hij", "y"}, true},
		// Text that ends in "…" of its own fits like any other.
		{"waiting for the check…", 12, 12, 2, true, []string{"waiting for", "the check…"}, true},
	} {
		got, whole := wrapRows(c.text, c.first, c.rest, c.rows, c.name)
		if !reflect.DeepEqual(got, c.want) || whole != c.whole {
			t.Errorf("wrapRows(%q, %d, %d, %d, %v) = %q, %v; want %q, %v", c.text, c.first, c.rest, c.rows, c.name, got, whole, c.want, c.whole)
		}
	}
}

// A list row wraps whenever the free rows hold all of it, however it ends: one of more than
// 60 cells (cut to 60 and "…" when parsed) and one whose own text ends in "…" draw their
// rows with one ellipsis at the end, not a second from a cut in the middle (review M1).
func TestMidBoxListRowThatEndsInAnEllipsisWraps(t *testing.T) {
	long := "alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu nu xi omicron pi rho"
	if len(long) <= 60 {
		t.Fatalf("the row is %d cells, want more than 60", len(long))
	}
	for _, mid := range []string{"busy:◐ " + long, "busy:◐ waiting for the check to finish and the review to land again…"} {
		rows := rightBox(glanceRows(t, glanceFixture(tourFar, mid), 0.75))
		text := strings.Join(rows, "\n")
		first := rowWith(rows, 0, "◐")
		if first < 0 || first+2 >= len(rows) || strings.TrimSpace(rows[first+1]) == "" || strings.TrimSpace(rows[first+2]) == "" {
			t.Fatalf("%q does not wrap over free rows:\n%s", mid, text)
		}
		if n := strings.Count(text, "…"); n != 1 || !strings.Contains(rows[rowWith(rows, 0, "…")], "…") || strings.Contains(strings.Join(rows[:rowWith(rows, 0, "…")], ""), "…") {
			t.Errorf("%q draws %d ellipses, want 1, at the end:\n%s", mid, n, text)
		}
	}
}

// A word wider than the box takes the middle cut on its own, and the row keeps its other
// words (review M2); a row of that one word is a middle-cut identifier on one row.
func TestMidBoxListRowKeepsItsWordsAroundACutWord(t *testing.T) {
	tile := glanceFixture(tourFar, "ok:● easyloom waiting for the coordinator-of-the-whole-run;busy:◐ glance-legibility-1-plain-name-of-the-stitch")
	rows := rightBox(glanceRows(t, tile, 0.75))
	text := strings.Join(rows, "\n")
	for _, want := range []string{"waiting for", "the", "coordi…ole-run", "◐ glance…-stitch"} {
		if !strings.Contains(text, want) {
			t.Errorf("the render lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "● easy…") {
		t.Errorf("the row was cut whole:\n%s", text)
	}
	if one := rowWith(rows, 0, "◐ glance…"); one < 0 || one+1 >= len(rows) || strings.TrimSpace(rows[one+1]) != "" {
		t.Errorf("a one-word row wrapped:\n%s", text)
	}
}

// An untitled, active, working pane whose note is the box's first line: the first row ends
// before the state mark, the rows under it start under the words and have the whole room
// (the first row has less, for the marker and the mark), and only the first row is bold
// (review L2, M5).
func TestMidBoxWrapsAFirstLineUnderItsMarkers(t *testing.T) {
	p := Pane{Command: "claude", Path: "/tmp", Status: "work", Note: "reading the long review and then the whole of the fix list twice over again"}
	tile := loneTile(p)
	rows := boxText(glanceRows(t, tile, 0.75))
	if len(rows) < 3 || !strings.HasPrefix(strings.TrimSpace(rows[0]), activeMark+" reading the") || !strings.HasSuffix(rows[0], markFor(KindWork)) {
		t.Fatalf("the first row does not run from the marker to the state mark:\n%s", strings.Join(rows, "\n"))
	}
	if got, want := column(rows[1], "then"), column(rows[0], "reading"); got != want {
		t.Errorf("the second row starts at cell %d, the words at %d:\n%s", got, want, strings.Join(rows, "\n"))
	}
	// The rows under the first have the cells the marker and the mark took from it: "then
	// the whole of the fix list" does not fit the first row's width, and fills this one.
	if !strings.Contains(rows[1], "fix list") {
		t.Errorf("the second row is wrapped at the first row's width:\n%s", strings.Join(rows, "\n"))
	}
	if first, under := styleOf(t, tile, "reading"), styleOf(t, tile, "then"); first.Attrs&uv.AttrBold == 0 || under.Attrs&uv.AttrBold != 0 {
		t.Errorf("only the first row is bold: first %+v, under %+v", first, under)
	}
}

// A list row's continuation rows are plain too, under a bold first row on the box's head row.
func TestMidBoxWrappedListRowIsPlainUnderItsFirstRow(t *testing.T) {
	tile := glanceFixture("", "busy:◐ one two three four five six seven")
	rows := rightBox(glanceRows(t, tile, 0.75))
	if rowWith(rows, 0, "one two") < 0 || rowWith(rows, 0, "seven") < 0 {
		t.Fatalf("the row did not wrap:\n%s", strings.Join(rows, "\n"))
	}
	if first, under := styleOf(t, tile, "one"), styleOf(t, tile, "seven"); first.Attrs&uv.AttrBold == 0 || under.Attrs&uv.AttrBold != 0 {
		t.Errorf("the list's own first row is bold and its continuation is not: first %+v, under %+v", first, under)
	}
}

// A list row that fits the free rows exactly wraps; one word more and it does not (review M1).
func TestWrapSpareListRowThatFitsTheFreeRowsExactly(t *testing.T) {
	at := func(int) (int, int, int) { return 10, 10, 0 }
	for _, c := range []struct {
		row   string
		rows  int
		lines int
	}{
		{"ok:● aa bb cc dd ee ff", 2, 2},    // two rows of 8: "aa bb cc", "dd ee ff"
		{"ok:● aa bb cc dd ee ff gg", 2, 1}, // a third row would be needed: it stays one, to be cut
		{"ok:● aa bb cc dd ee ff gg", 3, 3},
	} {
		q := glancePane("", c.row, Pane{})
		in := []paneLine{{role: roleGlanceRow, g: q.Glance, row: 0}}
		if got := wrapSpare(in, c.rows, at); len(got) != c.lines {
			t.Errorf("%q in %d rows: %d lines, want %d: %+v", c.row, c.rows, len(got), c.lines, got)
		}
	}
}
