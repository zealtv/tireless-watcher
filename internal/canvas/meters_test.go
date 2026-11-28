package canvas

import (
	"image/color"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// @tw-meters reads "label:value[:line]" entries; one that does not parse is
// skipped and the rest still read.
func TestParseMeters(t *testing.T) {
	m := func(label string, value, line int) meter { return meter{label, value, line} }
	for _, tc := range []struct {
		in   string
		want []meter
	}{
		{"5h:4:76;wk:93:80", []meter{m("5h", 4, 76), m("wk", 93, 80)}},
		{"5h:?:76", []meter{m("5h", -1, 76)}},
		{"disk:100", []meter{m("disk", 100, -1)}},
		{" cpu : 0 : ; mem:12", []meter{m("cpu", 0, -1), m("mem", 12, -1)}},
		{"5h:4:76;;wk:101;x:-1;y:9.5;z:1:2:3;:5;w:%;ok:7:x;last:50:50", []meter{m("5h", 4, 76), m("last", 50, 50)}},
		{"a\tb  c:5", []meter{m("a b c", 5, -1)}},
		{"a very long label:5", []meter{m("a very…", 5, -1)}},
		{"\x1b[31mred\x1b[0m:5", []meter{m("red", 5, -1)}},
		{"", nil},
		{"garbage", nil},
		{"5h=4;wk", nil},
		{"a:1;b:2;c:3;d:4;e:5;f:6;g:7;h:8;i:9", []meter{m("a", 1, -1), m("b", 2, -1), m("c", 3, -1), m("d", 4, -1), m("e", 5, -1), m("f", 6, -1), m("g", 7, -1), m("h", 8, -1)}},
	} {
		if got := parseMeters(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("parseMeters(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

// A far card's few rows go to the most urgent meters: past the line, then
// unknown, then highest; equal meters keep the program's order.
func TestMeterRank(t *testing.T) {
	ms := parseMeters("low:10;unknown:?;high:90;past:85:80;edge:50:50;tie:90;nul:?:5")
	meterRank(ms)
	var got []string
	for _, m := range ms {
		got = append(got, m.label)
	}
	if want := "past edge unknown nul high tie low"; strings.Join(got, " ") != want {
		t.Errorf("rank %q, want %q", strings.Join(got, " "), want)
	}
}

// meterRow draws one meter into a fresh buffer and reads it back as text.
func meterRow(width, labelW int, m meter) string {
	var b uv.Buffer
	b.Resize(width, 1)
	drawMeter(&b, 0, 0, width, labelW, m, meterInk{})
	return ansi.Strip(b.Render())
}

// A meter row is label, bar scaled to the width, and percent; unknown is an empty
// track with "?"; a narrow row keeps label and percent; the line mark sits at
// its percent of the bar.
func TestDrawMeter(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, labelW int
		m             meter
		want          string
	}{
		{"93 of 10 cells", 18, 2, meter{"wk", 93, -1}, "wk █████████▎  93%"},
		{"unknown", 18, 2, meter{"5h", -1, -1}, "5h ░░░░░░░░░░    ?"},
		{"label column", 18, 4, meter{"5h", 50, -1}, "5h   ████░░░░  50%"},
		{"empty", 18, 2, meter{"x", 0, -1}, "x  ░░░░░░░░░░   0%"},
		{"full", 14, 2, meter{"x", 100, -1}, "x  ██████ 100%"},
		{"1 never draws empty", 14, 2, meter{"x", 1, -1}, "x  ▏░░░░░   1%"},
		{"99 never draws full", 14, 2, meter{"x", 99, -1}, "x  █████▉  99%"},
		{"line on the track", 18, 2, meter{"5h", 4, 76}, "5h ▍░░░░░░│░░   4%"},
		{"line in the fill", 18, 2, meter{"wk", 93, 80}, "wk ████████│▎  93%"},
		{"no mark on a short bar", 14, 2, meter{"wk", 93, 80}, "wk █████▋  93%"},
		{"too narrow for a bar", 9, 2, meter{"wk", 93, 80}, "wk 93%"},
		{"too narrow, unknown", 9, 2, meter{"5h", -1, -1}, "5h ?"},
		{"label shortened, never the percent", 6, 4, meter{"disk", 60, -1}, "d… 60%"},
		{"label left out", 4, 2, meter{"wk", 93, 80}, "93%"},
		{"100 kept whole", 4, 2, meter{"wk", 100, -1}, "100%"},
		{"too narrow for the percent: blank", 2, 2, meter{"wk", 93, -1}, ""},
		{"at the line", 18, 2, meter{"x", 80, 80}, "x  ████████│░  80%"},
		{"just past the line", 18, 2, meter{"x", 81, 80}, "x  ████████│░  81%"},
		{"unknown with a line", 18, 2, meter{"5h", -1, 76}, "5h ░░░░░░░│░░    ?"},
	} {
		if got := strings.TrimRight(meterRow(tc.width, tc.labelW, tc.m), " "); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The line mark is cut into the bar in reverse once the meter reaches its line,
// even when the fill ends inside the mark's own cell, so a meter at or just past
// its line reads as past. Unknown draws dim: the mark and "?" in the track's
// colour.
func TestMeterLineMarkReadsInTheFill(t *testing.T) {
	bar, bg, track := colourOf("252"), colourOf("234"), colourOf("245")
	ink := meterInk{bar: bar, bg: bg, track: track, pct: bar, label: bar}
	cell := func(m meter, x int) *uv.Cell {
		var b uv.Buffer
		b.Resize(18, 1)
		drawMeter(&b, 0, 0, 18, 2, m, ink)
		return b.CellAt(x, 0)
	}
	for _, m := range []meter{{"wk", 93, 80}, {"wk", 80, 80}, {"wk", 81, 80}, {"wk", 89, 80}} {
		if c := cell(m, 3+8); c.Content != meterLine || c.Style.Fg != bg || c.Style.Bg != bar {
			t.Errorf("%d against line %d: mark %q fg %v bg %v, want reversed", m.value, m.line, c.Content, c.Style.Fg, c.Style.Bg)
		}
	}
	if c := cell(meter{"wk", 79, 80}, 3+8); c.Content != meterLine || c.Style.Fg != bar || c.Style.Bg != bg {
		t.Errorf("below the line: mark %q fg %v bg %v, want on the track", c.Content, c.Style.Fg, c.Style.Bg)
	}
	if c := cell(meter{"5h", -1, 76}, 3+7); c.Content != meterLine || c.Style.Fg != track {
		t.Errorf("unknown: mark %q fg %v, want the track's colour", c.Content, c.Style.Fg)
	}
	if c := cell(meter{"5h", -1, -1}, 17); c.Content != "?" || c.Style.Fg != track {
		t.Errorf("unknown: %q fg %v, want ? in the track's colour", c.Content, c.Style.Fg)
	}
	if c := cell(meter{"5h", 4, -1}, 17); c.Content != "%" || c.Style.Fg != bar {
		t.Errorf("known: %q fg %v, want the percent's colour", c.Content, c.Style.Fg)
	}
}

// With a track band, the track is one solid band: the partial cell and a mark on
// the track are drawn on it, so no cell of the bar shows the row's background
// between the fill and the track (Bob, 2026-11-28: "ugly gaps at the edges of the
// meters and the limit indicators"). Known meters draw the track as spaces on the
// band; an unknown one keeps the shade glyph on it, so it still reads as unknown.
func TestMeterTrackIsOneBandWithNoSeams(t *testing.T) {
	bar, bg, track, band := colourOf("252"), colourOf("234"), colourOf("245"), colourOf("237")
	ink := meterInk{bar: bar, bg: bg, track: track, pct: bar, label: bar, trackBg: band}
	row := func(m meter) []*uv.Cell {
		var b uv.Buffer
		b.Resize(18, 1)
		drawMeter(&b, 0, 0, 18, 2, m, ink)
		cs := make([]*uv.Cell, 10)
		for i := range cs {
			cs[i] = b.CellAt(3+i, 0)
		}
		return cs
	}
	for _, m := range []meter{{"5h", 4, 76}, {"wk", 45, 80}, {"x", 79, 80}, {"x", 0, -1}, {"5h", -1, 76}} {
		for i, c := range row(m) {
			if c.Style.Bg == bg {
				t.Errorf("%v: bar cell %d (%q) on the row's background, a seam", m, i, c.Content)
			}
			if c.Content == meterTrack && m.value >= 0 {
				t.Errorf("%v: bar cell %d is the shade glyph on a band", m, i)
			}
		}
	}
	cs := row(meter{"5h", 4, 76})
	if c := cs[0]; c.Content != "▍" || c.Style.Fg != bar || c.Style.Bg != band {
		t.Errorf("partial cell %q fg %v bg %v, want the bar on the band", c.Content, c.Style.Fg, c.Style.Bg)
	}
	if c := cs[7]; c.Content != meterLine || c.Style.Fg != bar || c.Style.Bg != band {
		t.Errorf("mark %q fg %v bg %v, want the bar's colour on the band", c.Content, c.Style.Fg, c.Style.Bg)
	}
	if c := row(meter{"5h", -1, -1})[0]; c.Content != meterTrack || c.Style.Bg != band {
		t.Errorf("unknown: %q bg %v, want the shade glyph on the band", c.Content, c.Style.Bg)
	}
	// Without colour, or in 16, there is no band: the glyph track stays.
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	for _, p := range []termenv.Profile{termenv.ANSI, termenv.Ascii} {
		colourProfile = p
		if c := meterTrackBg("237"); c != nil {
			t.Errorf("profile %v: track band %v, want none", p, c)
		}
		if c := trackOnFill(colourOf("176"), colourOf("16")); c != nil {
			t.Errorf("profile %v: track on fill %v, want none", p, c)
		}
	}
}

// On a far card the track band stands off its status fill, and the bar (the card's
// text) reads on the band, on every status, dimmed or not, in 256 colours and true
// colour (review, 2026-11-28: darkening a dimmed fill left the band at 1.07:1).
func TestFarMeterTrackReadsOnEveryFill(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	for _, p := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256} {
		colourProfile = p
		for k := range Looks {
			for _, dim := range []bool{false, true} {
				// chromeFor's fill and text for kind k, dimmed as it dims them.
				ch := chrome{Fill: colourOf(Looks[k].Fill), Text: colourOf(Looks[k].Text)}
				if dim {
					ch.Fill = dimColour(ch.Fill)
					if light := colourOf("252"); contrast(ch.Text, ch.Fill) < contrast(light, ch.Fill) {
						ch.Text = light
					}
				}
				band := trackOnFill(ch.Fill, ch.Text)
				if band == nil {
					t.Fatalf("profile %v %v: no band", p, k)
				}
				if r := contrast(band, ch.Fill); r < 1.25 {
					t.Errorf("profile %v %v dim %v: band on fill %.2f:1, want 1.25 or more", p, k, dim, r)
				}
				if r := contrast(ch.Text, band); r < 2.25 { // a solid bar, not text
					t.Errorf("profile %v %v dim %v: bar on band %.2f:1, want 2.25 or more", p, k, dim, r)
				}
			}
		}
	}
}

// In a box the meters come right after the title, ahead of note, command and
// where; a dead pane's are left out, and a value with nothing that parses
// changes nothing.
func TestPaneBodyMeters(t *testing.T) {
	tile := Tile{Sig: Signals{Note: "checking"}}
	p := Pane{Command: "python3", Title: "usage", Path: "/tmp", Meters: "5h:4:76;bad;wk:93:80", Note: "checking"}
	var roles []lineRole
	var texts []string
	for _, ln := range tile.paneBody(&p) {
		roles, texts = append(roles, ln.role), append(texts, ln.text)
	}
	if want := []lineRole{roleTitle, roleMeter, roleMeter, roleNote, roleCommand, roleWhere}; !reflect.DeepEqual(roles, want) {
		t.Errorf("roles %v (%q), want %v", roles, texts, want)
	}
	lines := tile.paneBody(&p)
	if lines[1].meter != (meter{"5h", 4, 76}) || lines[2].meter != (meter{"wk", 93, 80}) || lines[1].lead != 2 {
		t.Errorf("meter lines %+v %+v", lines[1], lines[2])
	}
	plain := Pane{Command: "python3", Title: "usage", Path: "/tmp"}
	for _, bad := range []string{"", "garbage", "5h=4;wk:x;:3"} {
		q := plain
		q.Meters = bad
		if got, want := tile.paneBody(&q), tile.paneBody(&plain); !reflect.DeepEqual(got, want) {
			t.Errorf("bad value %q: %+v, want %+v", bad, got, want)
		}
	}
	dead := p
	dead.Dead = true
	for _, ln := range tile.paneBody(&dead) {
		if ln.role == roleMeter {
			t.Errorf("a dead pane shows its meters: %+v", ln)
		}
	}
}

// With one row a meter keeps its place: it narrows to fit, so it does not give way
// to the command as an over-long where line does.
func TestShownLinesKeepsAMeter(t *testing.T) {
	lines := []paneLine{{text: "weekly", role: roleMeter, lead: 6, meter: meter{"weekly", 93, 80}}, {text: "zsh", role: roleCommand}}
	if got := shownLines(lines, 1, 4); len(got) != 1 || got[0].role != roleMeter {
		t.Errorf("one row shows %+v, want the meter", got)
	}
}

// meterFixture is a two-pane window whose right pane runs a meter.
func meterFixture(value string) *Tile {
	return &Tile{ID: "@7", Name: "usage", Win: Size{120, 40}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 60, Height: 40, Active: true, Command: "zsh", Path: "/tmp"},
		Pane{ID: "%2", X: 61, Y: 0, Width: 59, Height: 40, Command: "python3", Title: "usage-watch", Path: "/tmp", Meters: value})}
}

// A mid box shows its pane's meters right under its title, with bars.
func TestMidBoxShowsMetersUnderTheTitle(t *testing.T) {
	tile := meterFixture("5h:4:76;wk:93:80")
	m := cardModel(120, 44, tile)
	m.zoomTo(0.75, 0, 0)
	m.relayout()
	if tile.level() != LevelMid {
		t.Fatalf("level %v at 75%%", tile.level())
	}
	rows := m.screenText()
	title := rowWith(rows, 0, "usage-watch")
	if title < 0 {
		t.Fatalf("no title:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[title+1], "5h") || !strings.Contains(rows[title+1], "4%") || !strings.Contains(rows[title+1], "▍") ||
		!strings.Contains(rows[title+2], "wk") || !strings.Contains(rows[title+2], "93%") || !strings.Contains(rows[title+2], meterFull) {
		t.Errorf("meters not right under the title:\n%s", strings.Join(rows, "\n"))
	}
	// The other pane draws no meter.
	if strings.Count(strings.Join(rows[1:], "\n"), "%") != 2 {
		t.Errorf("meters drawn elsewhere:\n%s", strings.Join(rows, "\n"))
	}
}

// Near with the live view off draws the meters as mid does, wider, with line
// marks; with it on, the box shows the program's screen and no meter, even as
// its head line when the program set no title.
func TestNearMetersFollowTheLiveView(t *testing.T) {
	tile := meterFixture("5h:4:76;wk:93:80")
	m := cardModel(130, 44, tile)
	// Too long for the title bar, so the status text goes into the boxes too.
	tile.say(KindWait, "a status text this long", "")
	m.relayout()
	if tile.level() != LevelNear {
		t.Fatalf("level %v at 100%%", tile.level())
	}
	text := strings.Join(m.screenText(), "\n")
	if !strings.Contains(text, "93%") || !strings.Contains(text, meterLine) || !strings.Contains(text, "a status text") {
		t.Errorf("near, live off: no meters, line marks or status text:\n%s", text)
	}
	m.live.on = true
	m.relayout()
	tile.Panes[1].Title = ""
	tile.Screens = map[string]*Screen{"%2": {Lines: []string{"own bars"}}}
	rows := m.screenText()
	text = strings.Join(rows[tile.at.Y+3:], "\n") // under the title bar, which carries the (cut) text either way
	if strings.Contains(text, "%") || strings.Contains(text, meterTrack) || strings.Contains(text, "a status text") || !strings.Contains(text, "own bars") {
		t.Errorf("near, live on: want the capture and no meters:\n%s", text)
	}
}

// farRows draws one far card at zoom z and returns its body rows below the title.
func farRows(t *testing.T, tile *Tile, z float64) []string {
	t.Helper()
	m := cardModel(120, 44, tile)
	m.zoomTo(z, 0, 0)
	m.relayout()
	if !tile.far {
		t.Fatalf("not far at %v", z)
	}
	rows := m.screenText()
	top := tile.at.Y + 1
	return rows[top+1 : top+tile.rectSize.Height]
}

// A far card shows the window's meters in its body, one a row, the most urgent
// first when it has fewer rows than meters, and the label and percent alone when
// the row is too narrow for a bar.
func TestFarCardShowsMetersInTheBody(t *testing.T) {
	tile := meterFixture("low:10;5h:4:76;wk:93:80;unk:?")
	tile.Panes[0].Meters = "disk:60"
	body := farRows(t, tile, 0.33)
	got := strings.Join(body, "\n")
	for i, want := range []string{"wk", "unk", "disk", "low"} {
		if i >= len(body) || !strings.Contains(body[i], want) {
			t.Fatalf("far body row %d lacks %q:\n%s", i, want, got)
		}
	}
	if !strings.Contains(body[0], meterFull) || !strings.Contains(body[1], meterTrack) || !strings.Contains(body[1], "?") {
		t.Errorf("far rows without bars:\n%s", got)
	}
	if strings.Contains(got, "5h") {
		t.Errorf("the least urgent meter took a row:\n%s", got)
	}
	small := farRows(t, meterFixture("5h:4:76;wk:93:80"), 0.25)
	if !strings.HasPrefix(strings.TrimSpace(small[0]), "5h 4%") || !strings.HasPrefix(strings.TrimSpace(small[1]), "wk 93%") {
		t.Errorf("narrow far body:\n%s", strings.Join(small, "\n"))
	}
}

// While every meter has a row, a far card keeps the program's order, so a reading
// that fails or crosses its line moves no row.
func TestFarMetersKeepTheirOrderWhileTheyFit(t *testing.T) {
	body := farRows(t, meterFixture("5h:4:76;wk:93:80;cost:?"), 0.33)
	for i, want := range []string{"5h", "wk", "cost"} {
		if i >= len(body) || !strings.HasPrefix(strings.TrimSpace(body[i]), want) {
			t.Fatalf("far body row %d lacks %q:\n%s", i, want, strings.Join(body, "\n"))
		}
	}
}

// A far card leaves out a dead pane's meters, and draws a value every pane
// repeats (a window option set without -p) once, not once a pane.
func TestFarMetersSkipDeadAndRepeatedPanes(t *testing.T) {
	dead := meterFixture("5h:4:76")
	dead.Panes[1].Dead = true
	if got := strings.Join(farRows(t, dead, 0.33), "\n"); strings.Contains(got, "5h") {
		t.Errorf("a dead pane's meter drew:\n%s", got)
	}
	both := meterFixture("5h:4:76")
	both.Panes[0].Meters = "5h:4:76"
	if got := strings.Join(farRows(t, both, 0.33), "\n"); strings.Count(got, "5h") != 1 {
		t.Errorf("a repeated value drew %d times:\n%s", strings.Count(got, "5h"), got)
	}
	// Two panes with different values both draw.
	two := meterFixture("5h:4:76")
	two.Panes[0].Meters = "disk:60"
	if got := strings.Join(farRows(t, two, 0.33), "\n"); !strings.Contains(got, "5h") || !strings.Contains(got, "disk") {
		t.Errorf("two panes' meters:\n%s", got)
	}
}

// A mid box draws a value repeated from an earlier pane of the window no more:
// only the first box shows it.
func TestMidMetersSkipARepeatedValue(t *testing.T) {
	tile := meterFixture("5h:4:76")
	tile.Panes[0].Meters = "5h:4:76"
	m := cardModel(120, 44, tile)
	m.zoomTo(0.75, 0, 0)
	m.relayout()
	rows := m.screenText()
	if n := strings.Count(strings.Join(rows[1:], "\n"), "4%"); n != 1 {
		t.Errorf("repeated value drawn %d times:\n%s", n, strings.Join(rows, "\n"))
	}
}

// A far body leads with the window's headline, then its meters (one-voice-per-window;
// before it, meters came first and the text took a spare row). The headline never
// takes the last meter row from a window that has meters: one stays, and when the
// meters outnumber the rows left, the most urgent come first.
func TestFarHeadlineLeadsAndKeepsAMeter(t *testing.T) {
	draw := func(value string) []string {
		tile := meterFixture(value)
		m := cardModel(120, 44, tile)
		tile.say(KindWait, "run tests?", "")
		m.zoomTo(0.33, 0, 0)
		m.relayout()
		if !tile.far {
			t.Fatal("not far")
		}
		rows := m.screenText()
		top := tile.at.Y + 1
		return rows[top+1 : top+tile.rectSize.Height]
	}
	full := draw("a:1;b:2;c:3;d:4")
	got := strings.Join(full, "\n")
	if !strings.Contains(full[0], "run tests?") || !strings.Contains(full[1], "d") || !strings.Contains(full[3], "b") || strings.Contains(got, "a ") {
		t.Errorf("four meters and a headline: want the text, then the three most urgent meters:\n%s", got)
	}
	spare := draw("a:1;b:2")
	if !strings.Contains(spare[0], "run tests?") || !strings.Contains(spare[1], "a") || !strings.Contains(spare[2], "b") {
		t.Errorf("two meters and a headline: want the text, then both meters in the program's order:\n%s", strings.Join(spare, "\n"))
	}
	none := draw("")
	if !strings.Contains(none[0], "run tests?") {
		t.Errorf("no meters: want the headline on the first body row:\n%s", strings.Join(none, "\n"))
	}
}

// The title bar carries the headline only for a hook state that sets the card's
// colour: not when, say, a dead pane wins.
func TestHeadlineFollowsTheHookState(t *testing.T) {
	s := Status{Hook: KindWait, HookText: "run tests?", Voice: voiceOf(KindWait, "run tests?", "", "")}
	if got := chromeFor(s, false, false).Head; got != "run tests?" {
		t.Errorf("hook state: %q", got)
	}
	s.Dead = true
	if got := chromeFor(s, false, false).Head; got != "" {
		t.Errorf("dead card: %q, want none", got)
	}
}

// The status text takes only rows a box would leave blank: each row master drew
// stays as it was, at every mid and near size (M1 of the review).
func TestStatusTextTakesOnlySpareRows(t *testing.T) {
	const text = "run the tests now please"
	for _, z := range []float64{0.5, 0.6, 0.75, 1} {
		draw := func(hookText string) []string {
			two, four := cardFixture()
			m := cardModel(120, 44, two, four)
			for _, tile := range m.Tiles {
				tile.say(KindWait, hookText, "")
			}
			m.zoomTo(z, 0, 0)
			m.relayout()
			return m.screenText()
		}
		without, with := draw(""), draw(text)
		shown := 0
		for r := range with {
			if r >= len(without) || with[r] == without[r] {
				continue
			}
			if strings.Contains(with[r], " ⏳") {
				continue // a title bar: it now carries the text, cut to its room (barLabel)
			}
			// The text may wrap over several spare rows (wrap.go): every cell that differs must
			// be a blank in the row as it was and a letter of the text (or its "…") now.
			now, was := []rune(with[r]), []rune(without[r])
			bad := len(now) != len(was)
			drew := false
			for k := 0; !bad && k < len(now); k++ {
				if now[k] != was[k] {
					drew = true
					bad = was[k] != ' ' || !strings.ContainsRune(text+"…", now[k])
				}
			}
			if drew {
				shown++
			}
			if bad {
				t.Errorf("zoom %v row %d changed beyond a spare row:\nwas  %q\nnow  %q", z, r, without[r], with[r])
			}
		}
		if z == 1 && shown == 0 {
			t.Errorf("zoom 1: the status text drew in no box")
		}
	}
}

// In an untitled active pane the first meter gives up cells to the active marker
// and the state mark; the meters below take the same room, so bars and percents
// line up.
func TestMeterRowsLineUpUnderTheMarker(t *testing.T) {
	tile := meterFixture("5h:4:76;wk:93:80")
	tile.Panes[0].Active, tile.Panes[1].Active, tile.Panes[1].Title = false, true, ""
	m := cardModel(120, 44, tile)
	tile.say(KindWait, "", "") // after cardModel, which resets the signals: the state mark must show
	m.zoomTo(1, 0, 0)
	m.relayout()
	rows := m.screenText()
	if !strings.Contains(strings.Join(rows, "\n"), "⏳") {
		t.Fatalf("no state mark drawn:\n%s", strings.Join(rows, "\n"))
	}
	a, b := rowWith(rows, 0, " 5h "), rowWith(rows, 0, " wk ")
	if a < 0 || b != a+1 {
		t.Fatalf("meter rows %d, %d:\n%s", a, b, strings.Join(rows, "\n"))
	}
	col := func(row, s string) int { return ansi.StringWidth(row[:strings.Index(row, s)]) } // in cells: the other box's mark is wide
	if col(rows[a], "5h") != col(rows[b], "wk") || col(rows[a], "%") != col(rows[b], "%") {
		t.Errorf("rows do not line up:\n%s\n%s", rows[a], rows[b])
	}
	if !strings.Contains(rows[a], activeMark) {
		t.Errorf("first meter row lost the active marker: %q", rows[a])
	}
}

// A value with nothing that parses leaves a card exactly as it is with none, far
// and mid.
func TestBadMetersLeaveTheCardAsToday(t *testing.T) {
	for _, z := range []float64{0.33, 0.75, 1} {
		draw := func(value string) string {
			m := cardModel(120, 44, meterFixture(value))
			m.zoomTo(z, 0, 0)
			m.relayout()
			m.markAll()
			m.compose()
			return m.view
		}
		want := draw("")
		for _, bad := range []string{"garbage", "5h=4;wk:x:y;:3;a:200", ";;;"} {
			if got := draw(bad); got != want {
				t.Errorf("zoom %v: value %q changed the card", z, bad)
			}
		}
	}
}

// The status text goes into the body when the title bar cannot show it whole:
// always on a far card with a body row, on a mid card only when the bar is narrow.
func TestStatusTextFillsTheBody(t *testing.T) {
	hooked := func() *Tile {
		tile := meterFixture("")
		return tile
	}
	withHook := func(m *Model) {
		for _, tile := range m.Tiles {
			tile.say(KindWait, "5h 4% · wk 93%", "")
		}
	}
	tile := hooked()
	m := cardModel(120, 44, tile)
	withHook(m)
	m.zoomTo(0.33, 0, 0)
	m.relayout()
	rows := m.screenText()
	if r := rowWith(rows, 0, "5h 4%"); r != tile.at.Y+2 {
		t.Errorf("far: status text at row %d, want the first body row %d:\n%s", r, tile.at.Y+2, strings.Join(rows, "\n"))
	}
	// Wide mid card: the title bar shows it whole, the boxes do not repeat it.
	wide := hooked()
	wide.Layout.Geometry.Reference = Size{80, 18}
	m = cardModel(120, 44, wide)
	withHook(m)
	m.zoomTo(0.75, 0, 0)
	m.relayout()
	rows = m.screenText()
	if n := strings.Count(strings.Join(rows, "\n"), "5h 4% · wk 93%"); n != 1 || !strings.Contains(rows[wide.at.Y+2], "5h 4% · wk 93%") {
		t.Errorf("wide mid: want the text once, on the title bar:\n%s", strings.Join(rows, "\n"))
	}
	// Narrow mid card: the bar keeps the mark, and each box shows the text.
	narrow := hooked()
	m = cardModel(120, 44, narrow)
	withHook(m)
	m.zoomTo(0.75, 0, 0)
	m.relayout()
	rows = m.screenText()
	if strings.Contains(rows[narrow.at.Y+2], "5h 4% · wk 93%") || strings.Count(strings.Join(rows, "\n"), "5h 4% · wk 93%") != 2 {
		t.Errorf("narrow mid: want the whole text in both boxes, only a cut one on the bar:\n%s", strings.Join(rows, "\n"))
	}
}

// @tw-meters rides in the one list-panes read, per pane, with terminal controls
// turned to spaces.
func TestWindowsReadsMetersFromTheSameCall(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, _ func(*Tile) int) {
		w := h.newWindow(t, "-d", "-t", h.c.Session+":", "-n", "meters")
		h.must(t, "split-window", "-d", "-t", w, "sleep 10000")
		ids := strings.Fields(h.must(t, "list-panes", "-t", w, "-F", "#{pane_id}"))
		h.must(t, "set-option", "-p", "-t", ids[1], "@tw-meters", "5h:4:76;wk\t:93\n:80")
		ws, e := h.c.windows()
		if e != nil {
			t.Fatal(e)
		}
		seen := false
		for _, x := range ws {
			for _, p := range x.Panes {
				switch {
				case p.ID == ids[1]:
					seen = true
					if p.Meters != "5h:4:76;wk :93 :80" {
						t.Errorf("meters read as %q", p.Meters)
					}
					if got := parseMeters(p.Meters); len(got) != 2 || got[1] != (meter{"wk", 93, 80}) {
						t.Errorf("parsed %+v", got)
					}
				case p.Meters != "":
					t.Errorf("%s read meters %q without the option", p.ID, p.Meters)
				}
			}
		}
		if !seen || strings.Count(windowFormat, "@tw-meters") != 1 {
			t.Fatal("meter pane not read once")
		}
		// The map's own read (reconcile) carries them onto the card, and a change
		// redraws it.
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		tile := m.tileByID(w)
		if tile == nil || len(tile.Panes) != 2 || tile.windowMeters()[0] != (meter{"5h", 4, 76}) {
			t.Fatalf("card after reconcile: %+v", tile)
		}
		tile.Dirty = false
		h.must(t, "set-option", "-p", "-t", ids[1], "@tw-meters", "5h:5:76")
		if e := m.reconcile(); e != nil {
			t.Fatal(e)
		}
		if !tile.Dirty || tile.windowMeters()[0] != (meter{"5h", 5, 76}) {
			t.Errorf("a new reading did not reach the card: dirty %v, %+v", tile.Dirty, tile.windowMeters())
		}
	})
}

// barInk is the colour of the first filled cell of the meter row labelled label in
// tile's drawing, and whether one was found.
func barInk(tile *Tile, label string) (color.Color, bool) {
	c := &tile.Cache
	for y := 0; y < c.Height(); y++ {
		var row strings.Builder
		for x := 0; x < c.Width(); x++ {
			if cell := c.CellAt(x, y); cell != nil {
				row.WriteString(cell.Content)
			}
		}
		if !strings.Contains(row.String(), label+" ") {
			continue
		}
		for x := 0; x < c.Width(); x++ {
			cell := c.CellAt(x, y)
			if cell != nil && cell.Content != "" && (cell.Content == meterFull || strings.Contains(strings.Join(meterEighths[1:], ""), cell.Content)) {
				return cell.Style.Fg, true
			}
		}
	}
	return nil, false
}

// A meter's bar takes a colour by where it stands against its line: ok well
// under it, near from three quarters of the way, past at or beyond it, one plain
// colour with no line; unknown keeps the grey track (Bob, 2026-11-25: "I'd like
// some color in there to make them easier to read").
func TestMeterBandsPickByTheLine(t *testing.T) {
	bs := meterBandsFor()
	grey := colourOf("252")
	for _, c := range []struct {
		m    meter
		want color.Color
	}{
		{meter{value: 4, line: 76}, bs.ok},
		{meter{value: 56, line: 76}, bs.ok},
		{meter{value: 57, line: 76}, bs.near},
		{meter{value: 75, line: 76}, bs.near},
		{meter{value: 76, line: 76}, bs.past},
		{meter{value: 93, line: 80}, bs.past},
		{meter{value: 16, line: -1}, bs.plain},
		{meter{value: -1, line: 80}, grey},
		{meter{value: -1, line: -1}, grey},
	} {
		if got := bs.of(c.m, grey); !sameColour(got, c.want) {
			t.Errorf("%+v: colour %v, want %v", c.m, got, c.want)
		}
	}
	for name, c := range map[string]color.Color{"ok": bs.ok, "near": bs.near, "past": bs.past, "plain": bs.plain} {
		if sameColour(c, bs.ok) && name != "ok" {
			t.Errorf("band %s shares ok's colour", name)
		}
	}
}

// Every band clears 4.5:1 on the box, in full and 256 colours, so Bob's Ghostty
// (minimum-contrast = 4.5) draws them as chosen.
func TestMeterBandsReadOnTheBox(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256} {
		colourProfile = profile
		bg := colourOf(paneBodyBg)
		for set, bs := range map[string]meterBands{"normal": meterBandsFor(), "dim": dimMeterBands()} {
			for name, c := range map[string]color.Color{"ok": bs.ok, "near": bs.near, "past": bs.past, "plain": bs.plain} {
				if got := contrast(c, bg); got < 4.5 {
					t.Errorf("profile %v: %s %s band has contrast %.2f on the box, want at least 4.5", profile, set, name, got)
				}
			}
		}
	}
	// Dim bands are quieter than the normal ones, and none is a status fill.
	colourProfile = termenv.TrueColor
	n, d := meterBandsFor(), dimMeterBands()
	for name, pair := range map[string][2]color.Color{"ok": {n.ok, d.ok}, "near": {n.near, d.near}, "past": {n.past, d.past}, "plain": {n.plain, d.plain}} {
		if !(luminance(pair[1]) < luminance(pair[0])) {
			t.Errorf("dim %s band is not quieter than the normal one", name)
		}
		for k, p := range Looks {
			for _, c := range pair {
				if sameColour(c, colourOf(lipgloss.Color(p.Fill))) {
					t.Errorf("%s band is %v's fill", name, k)
				}
			}
		}
	}
	// With 16 colours the dim bands would fold together, so they are the normal ones.
	colourProfile = termenv.ANSI
	if d, n := dimMeterBands(), meterBandsFor(); !sameColour(d.near, n.near) || sameColour(n.near, n.past) {
		t.Errorf("16 colours: dim near %v (normal %v), past %v", d.near, n.near, n.past)
	}
}

// Drawn: at mid and near the bars take their bands; far keeps the card's text
// colour on its status fill; with no colour (NO_COLOR) the bars draw as before.
func TestMeterBarsDrawInTheirBands(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.TrueColor
	bs := meterBandsFor()
	for _, z := range []float64{0.75, 1} {
		tile := meterFixture("5h:4:76;wk:93:80;mid:60:76;Fa:16")
		m := cardModel(130, 44, tile)
		m.zoomTo(z, 0, 0)
		m.relayout()
		m.screenText()
		for label, want := range map[string]color.Color{"5h": bs.ok, "wk": bs.past, "mid": bs.near, "Fa": bs.plain} {
			got, ok := barInk(tile, label)
			if !ok {
				t.Errorf("zoom %v: no bar for %s", z, label)
				continue
			}
			if !sameColour(got, want) {
				t.Errorf("zoom %v: %s bar in %v, want %v", z, label, got, want)
			}
		}
	}
	tile := meterFixture("5h:4:76;wk:93:80")
	m := cardModel(130, 44, tile)
	m.zoomTo(0.33, 0, 0)
	m.relayout()
	m.screenText()
	if tile.level() != LevelFar {
		t.Fatalf("level %v at 33%%", tile.level())
	}
	text := chromeFor(tile.Status, false, false).Text
	for _, label := range []string{"5h", "wk"} {
		if got, ok := barInk(tile, label); !ok || !sameColour(got, text) {
			t.Errorf("far: %s bar in %v, want the card's text colour %v", label, got, text)
		}
	}

	colourProfile = termenv.Ascii
	tile = meterFixture("5h:4:76;wk:93:80")
	m = cardModel(130, 44, tile)
	m.zoomTo(0.75, 0, 0)
	m.relayout()
	m.screenText()
	for _, label := range []string{"5h", "wk"} {
		if got, ok := barInk(tile, label); !ok || got != nil {
			t.Errorf("no colour: %s bar in %v (found %v), want the terminal's default", label, got, ok)
		}
	}
}

// A card behind another draws its meters in the quieter bands.
func TestDimCardsUseQuieterBands(t *testing.T) {
	saved := colourProfile
	t.Cleanup(func() { colourProfile = saved })
	colourProfile = termenv.TrueColor
	if got, want := inkFor(true).meter, dimMeterBands(); !sameColour(got.near, want.near) || !sameColour(got.ok, want.ok) {
		t.Errorf("dim ink's meter bands %+v, want %+v", got, want)
	}
	if got, want := inkFor(false).meter, meterBandsFor(); !sameColour(got.near, want.near) {
		t.Errorf("normal ink's meter bands %+v, want %+v", got, want)
	}
}
