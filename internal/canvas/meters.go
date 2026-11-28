package canvas

import (
	"image/color"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Meters a program draws on its card (meters-at-every-zoom, format settled with
// Bob on 2026-11-25). Only the live near view shows a program's own screen; below
// it the map draws what it reads from tmux, so a usage meter turned into "Python"
// and a path at mid and far (Bob: "as soon as I get to the mid or far views, the
// usage monitor disappears visually"). A program instead says what it wants shown,
// and the map draws it to fit each level, so it stays sharp at any size. The card
// still stands for a window, entered by double-click.
//
// The contract, shared with ai-kit's usage-watch --display (whose help names it too):
//
//   - The program sets the pane user option @tw-meters on its own pane ($TMUX_PANE)
//     to entries separated by ";", each "label:value[:line]". value is a whole
//     percent from 0 to 100, or "?" for unknown; line, when given, is the percent
//     where the program warns, and the map draws a mark there. It sets it again
//     when a reading changes, and unsets it on exit. Outside tmux it does nothing.
//       tmux set-option -p -t "$TMUX_PANE" @tw-meters '5h:4:76;wk:93:80'
//   - It is a pane option (-p). A window option reads back on every pane of the
//     window; the map draws a value repeated from an earlier pane once (paneMeters).
//   - An entry that does not parse is skipped, and the rest still draw; a value
//     with no entry that parses leaves the card as if it were unset. Labels are
//     cleaned like titles, squeezed and cut to meterLabelCap cells; the map draws
//     at most maxMeters entries of a pane.
//   - It is read in the one list-panes call the map already makes (context.go), so
//     it costs no tmux call and no capture.
//   - A meter never changes a card's state or colour: those stay with @tw_status
//     (Bob, 2026-11-25: "keep the two separate"). A meter at or past its line
//     shows that by its line mark, cut into the bar, and in a box by its bar's
//     colour (meterBands); nothing else.
//
// Where the meters draw: far, one body row each, the most urgent first when they
// do not all fit (meterRank);
// mid, and near with the live view off, in the pane's box right after its title
// (paneBody), where the collapse rule (shownLines) decides how many fit; near with
// the live view on, nowhere, since the box shows the program's own screen.

// meterLabelCap is the most cells of a meter's label the map shows.
const meterLabelCap = 8

// maxMeters is the most meters the map reads from one pane.
const maxMeters = 8

// meter is one parsed @tw-meters entry. value and line are percents; -1 means
// unknown (value) or none (line).
type meter struct {
	label       string
	value, line int
}

// past says the meter has reached its line.
func (m meter) past() bool { return m.line >= 0 && m.value >= 0 && m.value >= m.line }

// percent reads a whole percent from 0 to 100.
func percent(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil && n >= 0 && n <= 100
}

// parseMeters reads an @tw-meters value. Entries that do not parse are left out.
func parseMeters(v string) []meter {
	var out []meter
	for _, entry := range strings.Split(v, ";") {
		if len(out) == maxMeters {
			break
		}
		f := strings.Split(entry, ":")
		if len(f) < 2 || len(f) > 3 {
			continue
		}
		label := strings.Join(strings.Fields(cleanTitle(ansi.Strip(f[0]))), " ")
		if ansi.StringWidth(label) > meterLabelCap {
			label = strings.TrimRight(ansi.Truncate(label, meterLabelCap-1, ""), " ") + "…"
		}
		if label == "" {
			continue
		}
		m := meter{label: label, value: -1, line: -1}
		if strings.TrimSpace(f[1]) != "?" {
			n, ok := percent(f[1])
			if !ok {
				continue
			}
			m.value = n
		}
		if len(f) == 3 && strings.TrimSpace(f[2]) != "" {
			n, ok := percent(f[2])
			if !ok {
				continue
			}
			m.line = n
		}
		out = append(out, m)
	}
	return out
}

// meterRank orders meters by urgency for a far card's few rows: those at or past
// their line, then unknown ones, then the rest, each group highest first. The
// sort is stable, so equal meters keep the program's order.
func meterRank(ms []meter) {
	group := func(m meter) int {
		switch {
		case m.past():
			return 0
		case m.value < 0:
			return 1
		}
		return 2
	}
	sort.SliceStable(ms, func(i, j int) bool {
		if gi, gj := group(ms[i]), group(ms[j]); gi != gj {
			return gi < gj
		}
		return ms[i].value > ms[j].value
	})
}

// windowMeters is every live pane's meters, in layout order (paneMeters).
func (t *Tile) windowMeters() []meter {
	var out []meter
	for i := range t.Panes {
		out = append(out, t.paneMeters(&t.Panes[i])...)
	}
	return out
}

// paneMeters is the meters pane p shows. A dead pane's are left out: its program
// is gone. So is a value that repeats an earlier live pane's word for word: a
// window option (set without -p) reads back on every pane of the window, and
// would otherwise draw once per pane.
func (t *Tile) paneMeters(p *Pane) []meter {
	if p.Dead || p.Meters == "" {
		return nil
	}
	for i := range t.Panes {
		q := &t.Panes[i]
		if q == p || q.ID == p.ID {
			break
		}
		if !q.Dead && q.Meters == p.Meters {
			return nil
		}
	}
	return parseMeters(p.Meters)
}

// labelWidth is the label column for a set of meter rows, so their bars line up.
func labelWidth(ms []meter) int {
	w := 0
	for _, m := range ms {
		w = max(w, ansi.StringWidth(m.label))
	}
	return w
}

// meterBands is the colours a meter's fill takes in a box, by where it stands
// against its line (Bob, 2026-11-25: "I'd like some color in there to make them
// easier to read"): ok well under it, near from nearLine of the way there, past at
// or beyond it, and plain for a meter with no line. Only the bar's fill and its
// line mark take them; label, percent and track stay grey, and the card's state and
// colour stay with @tw_status. Under NO_COLOR, colourOf gives nil for each, as
// for every ink, so the bar draws as before. Far cards keep the card's own text
// colour on its status fill (drawFarBody): a green or red bar on the wait or fail
// fill would fight the state colour and lose contrast.
type meterBands struct {
	ok, near, past, plain color.Color
}

// nearLine is the fraction of its line where a meter turns from ok to near.
const nearLine = 0.75

// meterBandsFor is the bands on a box's own background (paneBodyBg). Each clears
// 4.5:1 against it (TestMeterBandsReadOnTheBox), so Ghostty's minimum-contrast lift
// leaves them as they are. None is a status fill (palette.go): ok is a neighbour of
// ACTIVE's green, not it, so a bar never wears a state's own colour.
func meterBandsFor() meterBands {
	return meterBands{ok: colourOf("115"), near: colourOf("179"), past: colourOf("210"), plain: colourOf("110")}
}

// dimMeterBands is the bands for a card behind another, quieter like inkFor's. In
// a terminal of 16 colours the quieter ones would fold together (near and past both
// to red), so there they are the normal bands, as dimColour leaves colours alone.
func dimMeterBands() meterBands {
	if colourProfile != termenv.TrueColor && colourProfile != termenv.ANSI256 {
		return meterBandsFor()
	}
	return meterBands{ok: colourOf("108"), near: colourOf("137"), past: colourOf("174"), plain: colourOf("104")}
}

// of is meter m's fill colour, or fallback (the box's lead ink) while it is
// unknown. With no colour (NO_COLOR) every band, like every ink, is the
// terminal's default.
func (bs meterBands) of(m meter, fallback color.Color) color.Color {
	switch {
	case m.value < 0:
		return fallback
	case m.line < 0:
		return bs.plain
	case m.past():
		return bs.past
	case float64(m.value) >= nearLine*float64(m.line):
		return bs.near
	}
	return bs.ok
}

// meterInk is the colours one meter row draws in. trackBg, when set, is the
// solid band the empty track is painted in, a step off bg: the fill, its partial
// cell and the line mark then sit on it with no seam between them. Without it (no
// colour, or 16) the track is the light-shade glyph in track, which reads with no
// colour at all.
type meterInk struct {
	label, bar, track, pct, bg, trackBg color.Color
}

// meterTrackBg is the solid track band for a row on bg, entry on a palette of 256
// colours or more, or nil where the band would not read (no colour, or 16, where
// the nearest ANSI colour may be bg itself).
func meterTrackBg(entry lipgloss.Color) color.Color {
	if colourProfile != termenv.TrueColor && colourProfile != termenv.ANSI256 {
		return nil
	}
	return colourOf(entry)
}

// trackOnFill is the track band for a row on a status fill: the fill moved a quarter
// of the way toward the card's text. The text is chosen to read on the fill (dark
// on a bright fill, light on a dimmed one), so the band stands off the fill on
// every card, dimmed or not, and the bar (the text colour) still reads on it. It
// is worked out once per profile, fill and text (fillTracks), so a far body draws
// with no more allocations than it did with the glyph.
func trackOnFill(fill, text color.Color) color.Color {
	if fill == nil || text == nil || (colourProfile != termenv.TrueColor && colourProfile != termenv.ANSI256) {
		return nil
	}
	key := [3]uint64{uint64(colourProfile), rgbKey(fill), rgbKey(text)}
	fillTracks.Lock()
	defer fillTracks.Unlock()
	c, ok := fillTracks.m[key]
	if !ok {
		c = mix(fill, text, trackMix)
		fillTracks.m[key] = c
	}
	return c
}

// trackMix is how far trackOnFill moves the fill toward the text.
const trackMix = 0.25

func rgbKey(c color.Color) uint64 {
	r, g, b, _ := c.RGBA()
	return uint64(r>>8)<<16 | uint64(g>>8)<<8 | uint64(b>>8)
}

// fillTracks holds trackOnFill's bands, by profile, fill and text.
var fillTracks = struct {
	sync.Mutex
	m map[[3]uint64]color.Color
}{m: map[[3]uint64]color.Color{}}

// Shapes of a meter row: whole cells of fill, the partial last cell in eighths,
// the empty track's glyph (light shade: the whole track without a band, an
// unknown meter's track on one, so unknown reads with no colour too) and the line
// mark.
const (
	meterFull  = "█"
	meterTrack = "░"
	meterLine  = "│"
	// minBar is the narrowest bar drawn; a narrower row shows label and percent only.
	minBar = 3
	// minLineBar is the narrowest bar that carries its line mark, which would
	// otherwise take too much of it.
	minLineBar = 8
)

var meterEighths = [8]string{"", "▏", "▎", "▍", "▌", "▋", "▊", "▉"}

// pctText is the percent a meter row shows: "93%", or "?" for unknown.
func pctText(v int) string {
	if v < 0 {
		return "?"
	}
	return strconv.Itoa(v) + "%"
}

// drawMeter draws one meter row at (x, y) in width cells: the label padded to
// labelW cells, the bar, then the percent right-aligned in four cells:
//
//	wk  █████████▎  93%
//	5h  ░░░░░░░░░░    ?
//
// The bar takes what the label and percent leave; when that is under minBar, the
// row is the label and percent alone. The percent is never cut: the label is
// shortened first, then left out, and a row too narrow for the whole percent stays
// blank. Fill is rounded to eighths of a cell, but a meter above 0 never draws
// empty and one below 100 never draws full. The line mark sits at its percent of
// the bar: on the track in the bar's colour (the track's own when unknown), or cut
// into the bar when the meter has reached its line, so its cell reads as filled.
// With a track band (ink.trackBg), the empty track is that band, and the partial
// cell and the mark are drawn on it, so nothing shows between fill and track.
func drawMeter(b *uv.Buffer, x, y, width, labelW int, m meter, ink meterInk) {
	if width <= 0 {
		return
	}
	end := x + width
	label := uv.Style{Fg: ink.label, Bg: ink.bg}
	pct := uv.Style{Fg: ink.pct, Bg: ink.bg}
	if m.value < 0 {
		pct.Fg = ink.track
	}
	p := pctText(m.value)
	if len(p) < 4 {
		p = strings.Repeat(" ", 4-len(p)) + p
	}
	bar := width - labelW - 1 - 1 - len(p)
	if bar < minBar {
		p = strings.TrimLeft(p, " ")
		pw := len(p)
		switch room := width - 1 - pw; {
		case room >= 1:
			lb := m.label
			if ansi.StringWidth(lb) > room {
				lb = ansi.Truncate(lb, room, "…")
			}
			putString(b, putString(b, x, y, lb+" ", label, end), y, p, pct, end)
		case width >= pw:
			putString(b, x, y, p, pct, end)
		}
		return
	}
	at := putString(b, x, y, m.label, label, end)
	for ; at < x+labelW+1; at++ {
		put(b, at, y, " ", label)
	}
	eighths := 0
	if m.value >= 0 {
		eighths = (m.value*bar*8 + 50) / 100
		if m.value > 0 && eighths == 0 {
			eighths = 1
		}
		if m.value < 100 && eighths == bar*8 {
			eighths--
		}
	}
	mark := -1
	if m.line >= 0 && bar >= minLineBar {
		mark = min(bar-1, m.line*bar/100) // the cell its percent falls in
	}
	fill := uv.Style{Fg: ink.bar, Bg: ink.bg}
	track := uv.Style{Fg: ink.track, Bg: ink.bg}
	empty := meterTrack // an empty track cell
	edge := fill        // fill cells and a mark on the track: on the band, if any
	if ink.trackBg != nil {
		track.Bg, edge.Bg = ink.trackBg, ink.trackBg
		if m.value >= 0 {
			empty = " "
		}
	}
	for i := 0; i < bar; i++ {
		full := (i + 1) * 8
		switch {
		case i == mark && (eighths >= full || m.past()):
			put(b, at+i, y, meterLine, uv.Style{Fg: ink.bg, Bg: ink.bar})
		case i == mark && m.value < 0:
			put(b, at+i, y, meterLine, track)
		case i == mark:
			put(b, at+i, y, meterLine, edge)
		case eighths >= full:
			put(b, at+i, y, meterFull, edge)
		case eighths > i*8:
			put(b, at+i, y, meterEighths[eighths-i*8], edge)
		default:
			put(b, at+i, y, empty, track)
		}
	}
	at += bar
	put(b, at, y, " ", pct)
	putString(b, at+1, y, p, pct, end)
}

// minLabelText is the fewest cells of the headline a title bar's label carries; with
// less room it keeps the age and the mark alone, as it always did.
const minLabelText = 8

// barLabel is the label a mid card's title bar shows right of the title, for
// content width w, and whether it carries the whole headline. It takes at most half
// the bar, and the title keeps the rest. It is the age and the headline then the
// mark ("4m · run tests? ⏳"), the headline cut with an ellipsis when it does not
// fit and at least minLabelText cells of it do; else the age and the mark; else the
// bare mark. "" when the bar is too narrow for one, or the card has neither.
func barLabel(ch chrome, w int) (label string, whole bool) {
	if w < 24 {
		return "", false
	}
	budget := w/2 - 2 // the label's cells, less the space on each side of it
	tail := ""
	if ch.Glyph != "" {
		tail = " " + ch.Glyph
	}
	if ch.Head != "" {
		lead := ""
		if ch.Age != "" {
			lead = ch.Age + " · "
		}
		if full := lead + ch.Head + tail; ansi.StringWidth(full) <= budget {
			return full, true
		}
		if room := budget - ansi.StringWidth(lead) - ansi.StringWidth(tail); room >= minLabelText {
			return lead + ansi.Truncate(ch.Head, room, "…") + tail, false
		}
	}
	if ch.Age != "" && ch.Glyph != "" {
		if l := ch.ageMark(); ansi.StringWidth(l) <= budget {
			return l, ch.Head == ""
		}
	}
	return ch.Glyph, ch.Head == ""
}

// wrapWords breaks text into at most rows lines of width cells, at spaces. A word
// wider than a line carries on over the next lines in width-cell pieces, so a stitch
// name or a path is not left looking whole with its middle gone (review L2). When the
// rows run out the last ends in "…".
func wrapWords(text string, width, rows int) []string {
	if width <= 0 || rows <= 0 {
		return nil
	}
	var words []string
	for _, w := range strings.Fields(text) {
		for ansi.StringWidth(w) > width {
			head := ansi.Truncate(w, width, "")
			if head == "" { // one cell wider than the line: nothing fits, take it whole
				head = w[:len(string([]rune(w)[:1]))]
			}
			words, w = append(words, head), w[len(head):]
		}
		if w != "" {
			words = append(words, w)
		}
	}
	var lines []string
	line := ""
	i := 0
	for ; i < len(words) && len(lines) < rows; i++ {
		switch w := words[i]; {
		case line == "":
			line = w
		case ansi.StringWidth(line)+1+ansi.StringWidth(w) <= width:
			line += " " + w
		default:
			lines, line = append(lines, line), w
		}
	}
	if line != "" && len(lines) < rows {
		lines, line = append(lines, line), ""
	} else if line != "" {
		i-- // the word on the line that did not fit the last row is left over
		line = ""
	}
	if i < len(words) && len(lines) == rows {
		last := lines[rows-1]
		if ansi.StringWidth(last)+1 > width {
			last = ansi.Truncate(last, width-1, "")
		}
		lines[rows-1] = strings.TrimRight(last, " ") + "…"
	}
	return lines
}

// headlineRows is how many rows the voice takes at most on a far card (design note,
// section 2.1: "the headline wraps over two rows at far, since 16 cells says little").
const headlineRows = 2

// voice is the window's voice as a far card says it. One place decides whether a window
// has a headline (chromeFor, which the mid title bar and the sidebar ask too): a dead
// window or a stale report has none at any level. A widget's far card is its meters alone,
// so it has none here; its sidebar row has no meters and says the text instead (headline).
func (t *Tile) voice(ch chrome) Voice {
	v := t.Status.Voice
	v.Text = ch.Head
	switch {
	case ch.Kind == KindSleep && ch.Age != "" && v.Text != "":
		// A far card has no age slot: a sleeper's one-row headline leads with its countdown
		// ("0:42 · till 15:50 · usage reset"), the time cut last.
		v.Text = ch.Age + " · " + v.Text
	case ch.Kind == KindOverdue && v.Text != "":
		// An overdue head says only "since 15:50 · …" (the mark and "+4m" say overdue on the
		// card); a far card has neither, so it says the word.
		v.Text = strings.TrimSpace(ch.Age+" overdue") + " · " + v.Text
	}
	if v.Text == "" || v.Widget {
		return Voice{}
	}
	return v
}

// headline is the one line a sidebar row carries under the name, or "". It is the voice's
// text, and a widget's too: the far card shows a widget's meters alone, but its sidebar
// row has no meters, so it says what its program publishes (@tw_status_text, for example
// "5h 23% · wk 46%"; Bob, 2026-11-27, "yes to all three").
//
// With no headline of its own, a window that has a glance says it: the first pane's
// badge line (glance-on-far-cards; glancefar.go).
func (t *Tile) headline(ch chrome) string {
	if ch.Head != "" {
		return ch.Head
	}
	return t.glanceLine()
}

// drawFarBody fills a far card's body rows, from (1, 1), width cells wide and
// rows tall, with the window's one voice and its meters (one-voice-per-window):
//
//	the headline, over up to two rows      "run tests? race / suite, 2nd pass"
//	the ready line, dim, under a doing one  "fix-flake +2 queued"
//	the meters, one a row
//
// Rows are claimed in this order: the headline's first row, one meter row (so a
// usage reading never vanishes behind a long line), the headline's second row, the
// ready line, then the rest of the meters. The meters stay in the program's order
// while they all fit (so a reading that fails or crosses its line moves no row) and
// the most urgent first when they do not. A window with no voice draws its meters
// alone, as before; with no row, nothing: the title row stays as it was.
//
// A window with a glance pane (glancefar.go) adds its bands, on the box ground under
// the meters: claimed after the headline's first row and the one meter row, before
// everything else, so with rows to spare the headline, the badge lines and then the
// list rows come first. A window with none claims and draws exactly as above.
func (t *Tile) drawFarBody(ch chrome, width, rows int) { t.drawFar(ch, width, rows, false) }

// sleepFarRows is a sleeper's two far rows: the countdown alone on the first, then the wake
// time and the note cut to one row, so a break never falls inside "till 15:50" (wrapWords
// would break it at 14 cells). Overdue, the first row is "+4m overdue" and the second "since
// 15:50 · note". nil for any other card, and for a sleeper with no countdown.
func sleepFarRows(ch chrome, width int) []string {
	switch {
	case ch.Kind == KindSleep && ch.Age != "":
		return []string{ch.Age, ansi.Truncate(ch.Head, width, "…")}
	case ch.Kind == KindOverdue && ch.Head != "":
		return []string{strings.TrimSpace(ch.Age + " overdue"), ansi.Truncate(ch.Head, width, "…")}
	}
	return nil
}

// drawFar is drawFarBody on a card that is dim when behind another's (cacheRect).
func (t *Tile) drawFar(ch chrome, width, rows int, dim bool) {
	if width <= 0 || rows <= 0 {
		return
	}
	ms := t.windowMeters()
	v := t.voice(ch)
	head := wrapWords(v.Text, width, headlineRows)
	if rows := sleepFarRows(ch, width); rows != nil {
		head = rows
	}
	avail := rows
	headRows, readyRow, meterRows := 0, 0, 0
	claim := func() bool {
		if avail <= 0 {
			return false
		}
		avail--
		return true
	}
	if len(head) > 0 && claim() {
		headRows = 1
	}
	if len(ms) > 0 && claim() {
		meterRows = 1
	}
	bands := t.farGlance()
	if bands != nil {
		avail = dealFarGlance(bands, avail)
	}
	if len(head) > 1 && claim() {
		headRows = 2
	}
	if headRows > 0 && v.Ready != "" && claim() {
		readyRow = 1
	}
	meterRows += min(avail, max(0, len(ms)-meterRows))
	if headRows == 1 && len(head) > 1 {
		// Only the one row: the whole headline on it, cut.
		head = []string{ansi.Truncate(v.Text, width, "…")}
	}
	if len(ms) > meterRows {
		meterRank(ms)
		ms = ms[:meterRows]
	}
	y := 1
	for i := 0; i < headRows; i++ {
		putString(&t.Cache, 1, y, head[i], uv.Style{Fg: ch.Text, Bg: ch.Fill, Attrs: uv.AttrBold}, 1+width)
		y++
	}
	if readyRow > 0 {
		putString(&t.Cache, 1, y, ansi.Truncate(v.Ready, width, "…"), uv.Style{Fg: ch.Text, Bg: ch.Fill, Attrs: uv.AttrFaint}, 1+width)
		y++
	}
	if len(ms) == 0 {
		if bands != nil {
			t.drawFarGlance(bands, y, width, dim)
		}
		return
	}
	ink := meterInk{label: ch.Text, bar: ch.Text, track: ch.Text, pct: ch.Text, bg: ch.Fill, trackBg: trackOnFill(ch.Fill, ch.Text)}
	lw := labelWidth(ms)
	for i, m := range ms {
		drawMeter(&t.Cache, 1, y+i, width, lw, m, ink)
	}
	if bands != nil {
		t.drawFarGlance(bands, y+len(ms), width, dim)
	}
}
