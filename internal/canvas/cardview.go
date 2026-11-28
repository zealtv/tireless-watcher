package canvas

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// paneBox is where one pane's box lands in a card's content area, in content cells: its
// outline, the rules drawn around its text included. Neighbouring boxes share the rule
// between them, so their outlines overlap by that one row or column, and a box at the
// window's edge puts its rule on the card's own border, which lies one cell outside the
// content (x or y of -1, or an outline reaching w or h): there the card's border is the
// rule. The text lies inside, in (x+1, y+1) and w-2 by h-2.
type paneBox struct {
	p          *Pane
	x, y, w, h int
}

// bordered says the box has room for rules and text: 4 cells wide and a row inside.
// A smaller one is a block (drawPane).
func (b paneBox) bordered() bool { return b.w >= 6 && b.h >= 3 }

// paneBoxes scales the window's layout (win cells) to a content area of w x h cells.
// The rule between two panes sits where tmux's own border cell between them does, scaled,
// and both boxes take it; a pane against the window's edge takes the card's own border
// for its rule there (in a grid one cell wider on every side than the content, whose
// first and last columns and rows are the border). Boxes do not overlap, save on a
// shared rule, while the content has a cell for each pane that needs one; a card
// smaller than its panes (a 16x4 card of five stacked panes) cannot, and the later box
// draws over the earlier. Floating panes come last in the list, so they draw over the
// tiled ones, as tmux does; each keeps a rule of its own, with a cell's gap before the
// next, inside the content.
func paneBoxes(win Size, panes []Pane, w, h int) []paneBox {
	if win.Width <= 0 || win.Height <= 0 || w <= 0 || h <= 0 {
		return nil
	}
	scale := func(v, to, from int) int { return (2*v*to + from) / (2 * from) } // v*to/from, rounded
	// A rule sits on the cell of the grid that tmux's border cell v (the whole cell from v
	// to v+1) falls in: its centre, scaled, rounded down. Rounding the cell's index instead
	// puts the rules of the bottom and right panes a cell further out than the top and left
	// ones, and a small pane there loses its cells first.
	edge := func(v, to, from int) int { return (2*v + 1) * to / (2 * from) }
	gw, gh := w+2, h+2
	out := make([]paneBox, 0, len(panes))
	for i := range panes {
		p := &panes[i]
		if p.Float {
			x0, y0 := scale(p.X, w, win.Width), scale(p.Y, h, win.Height)
			x1, y1 := w, h
			if p.X+p.Width < win.Width {
				x1 = scale(p.X+p.Width+1, w, win.Width)
			}
			if p.Y+p.Height < win.Height {
				y1 = scale(p.Y+p.Height+1, h, win.Height)
			}
			bw, bh := x1-x0, y1-y0
			if x1 < w && bw > 1 {
				bw-- // the gap before the next box
			}
			if y1 < h && bh > 1 {
				bh--
			}
			if x0 >= w || y0 >= h {
				continue
			}
			out = append(out, paneBox{p, x0, y0, max(1, min(bw, w-x0)), max(1, min(bh, h-y0))})
			continue
		}
		l, r, t, b := 0, gw-1, 0, gh-1
		if p.X > 0 {
			l = edge(p.X-1, gw, win.Width)
		}
		if p.X+p.Width < win.Width {
			r = edge(p.X+p.Width, gw, win.Width)
		}
		if p.Y > 0 {
			t = edge(p.Y-1, gh, win.Height)
		}
		if p.Y+p.Height < win.Height {
			b = edge(p.Y+p.Height, gh, win.Height)
		}
		l, t = min(l, gw-2), min(t, gh-2) // a box is two cells wide at the least
		r, b = max(l+1, min(r, gw-1)), max(t+1, min(b, gh-1))
		out = append(out, paneBox{p, l - 1, t - 1, r - l + 1, b - t + 1})
	}
	return out
}

// lineRole is what a line of a box says. It fixes the line's order and its look.
type lineRole uint8

const (
	roleTitle      lineRole = iota // what the pane's program called itself ("✳ Claude Code")
	roleMeter                      // one of the pane's @tw-meters, drawn as a bar (meters.go)
	roleSpeak                      // the speaking pane's report, marked (one-voice-per-window): its full text
	roleStatus                     // the pane's @tw_status_text, when the title bar cannot show it whole
	roleNote                       // the pane's report note, under its pane title
	roleIdle                       // the pane's @tw-idle line: what it is ready to do (voice.go)
	roleWhere                      // repository and branch, or the directory outside a repository
	roleCommand                    // the command the pane runs, or that it exited
	roleGlanceHead                 // the pane's @tw-glance-far badge line, the box's head row (glance.go)
	roleGlanceRow                  // one row of its @tw-glance-mid list
	roleGlanceMore                 // the list's last row when rows ran out: "+N"
)

// speakMark leads the speaking pane's line.
const speakMark = "◆ "

// paneLine is one line of text in a box.
type paneLine struct {
	text string
	role lineRole
	// lead is, for a roleWhere line, the bytes of text it draws brighter: the
	// repository's name, before " · branch"; for a roleMeter line, the cells of the
	// label column, so the pane's bars line up.
	lead  int
	meter meter // a roleMeter line's meter; text is its label
	// g is the glance a roleGlanceHead or roleGlanceRow line draws from, and row the
	// list row of the latter.
	g   *glance
	row int
	// cont marks a row that continues the line above it, wrapped onto a free row
	// (wrap.go): text is its part of the line and indent the cells it is set in. It draws
	// plain, even under the box's bold first line. A glance list row that wrapped has its
	// first row's part in text as well (an entry's own text is used when text is empty).
	cont   bool
	indent int
	// bodyCol, for a glance list row that has a head and a body (glance-head-and-body), is
	// the cell, counted from the box's text edge as indent is, where its body starts; head is
	// the head as drawn (cut when it is wider than the room) and text the body's part for
	// this row. Zero is a row drawn as written.
	bodyCol int
	head    string
}

// paneBody is the text a box shows, most important line first: the pane's own
// title when its program set one that tells more than the command, then the
// meters its program set (paneMeters), then its own report: the speaking pane's
// full text under a mark, the pane's note, its @tw-idle line; then the command, close
// under the header; then where it is (repository · branch, or the directory outside a
// repository), which a box draws on its bottom row when it has one to spare (Bob,
// 2026-11-27); last, in a row left spare, its own status text when the title bar does not
// carry the window's headline whole: the line a box gives up first, and drawn right under
// the command, not at the foot. A widget pane (@tw-widget) shows only what its
// program publishes. A pane with a glance (glance.go) has its badge line and list worked
// in by paneBodyIn. shownLines picks as many as a box has rows for. This is the one
// place a box's text is chosen.
func (t *Tile) paneBody(p *Pane) []paneLine { return t.paneBodyIn(p, true) }

// paneBodyIn is paneBody for a box that shows the pane's glance list too (full), or
// only its badge line (a live box and a borderless block).
func (t *Tile) paneBodyIn(p *Pane, full bool) []paneLine {
	lines := t.todayBody(p)
	if g := t.paneGlance(p); g != nil {
		lines = withGlance(lines, g, full)
	} else if len(lines) == 0 {
		// Nothing to say but a version nobody can name, on a pane with no title or directory:
		// the box still has its first line, and its active marker with it (as the live view
		// does).
		cl := commandLine(p)
		if cl.text == "" {
			cl.text = "–"
		}
		lines = append(lines, cl)
	}
	return lines
}

// todayBody is paneBody before the pane's glance is drawn into it: the lines a pane with
// no glance shows, in the order the collapse rule drops them from the end.
func (t *Tile) todayBody(p *Pane) []paneLine {
	var lines []paneLine
	if title := strings.TrimSpace(cleanTitle(ansi.Strip(p.Title))); title != "" {
		lines = append(lines, paneLine{text: title, role: roleTitle})
	}
	ms := t.paneMeters(p)
	lw := labelWidth(ms)
	for _, m := range ms {
		lines = append(lines, paneLine{text: m.label, role: roleMeter, lead: lw, meter: m})
	}
	rep := p.report()
	ownText, note := "", rep.note
	if !p.Dead && rep.kind != KindNone {
		ownText = rep.text
	}
	// The speaking pane, picked out from panes that say something else, carries a
	// mark and its full text just under its title and meters, where the collapse rule
	// drops it last of the report lines (design note 2.1: "the speaking pane's box
	// carries a mark and its full text"). Its note, when that is the text, is not
	// said twice.
	if v := t.Status.Voice; v.Marked && v.Speaker == p.ID && !p.Dead {
		switch {
		case ownText != "":
			lines = append(lines, paneLine{text: speakMark + ownText, role: roleSpeak, lead: len(speakMark)})
		case note != "":
			lines = append(lines, paneLine{text: speakMark + note, role: roleSpeak, lead: len(speakMark)})
			note = ""
		}
		ownText = ""
	}
	// A widget (@tw-widget: a program that draws its own card in the box) shows only
	// what it publishes: its title, meters, status text, note and next line. Where it
	// runs and what it runs drop. With nothing published it shows its command, so a box
	// is never left blank.
	widget := p.Widget && !p.Dead
	if widget && ownText != "" {
		lines = append(lines, paneLine{text: ownText, role: roleStatus})
		ownText = ""
	}
	if note != "" {
		lines = append(lines, paneLine{text: note, role: roleNote})
	}
	if next := t.paneIdle(p); next != "" {
		lines = append(lines, paneLine{text: next, role: roleIdle})
	}
	if widget && len(lines) > 0 {
		return lines
	}
	if cl := commandLine(p); cl.text != "" {
		lines = append(lines, cl)
	}
	// Where the pane is comes after the command: the window's own title tends to say it
	// already (Bob, 2026-11-27), so only the status text ranks below it, and a box with room
	// left over draws it on its bottom row (drawPane).
	switch {
	case p.Repo != "":
		repo := cleanTitle(ansi.Strip(p.Repo))
		where := repo
		if branch := cleanTitle(ansi.Strip(p.Branch)); branch != "" {
			where += " · " + branch
		}
		lines = append(lines, paneLine{text: where, role: roleWhere, lead: len(repo)})
	case p.Path != "":
		dir := shortPath(p.Path)
		lines = append(lines, paneLine{text: dir, role: roleWhere, lead: len(dir)})
	}
	// The pane's status text takes only a row the box would otherwise leave blank: it
	// comes last, so the collapse rule drops it first. Where the title
	// bar carries the window's headline whole and this pane says the same, the box
	// does not repeat it.
	ch := chromeFor(t.Status, false, false)
	_, whole := barLabel(ch, t.content().Width)
	if ownText != "" && !(whole && ownText == ch.Head) && !t.Status.Dead {
		lines = append(lines, paneLine{text: ownText, role: roleStatus})
	}
	return lines
}

// isVersion says a pane's command looks like a version number, digits and dots only
// ("2.1.332"). tmux reports Claude Code's version as its pane's command, and a version
// is no command: Bob, 2026-11-27, "i don't know what 2.1.332 is or why i'm seeing it".
func isVersion(command string) bool {
	command = strings.TrimSpace(command)
	if !strings.Contains(command, ".") || command[0] == '.' || command[len(command)-1] == '.' {
		return false
	}
	for _, r := range command {
		if r != '.' && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// programName is what a pane's program is called where the map shows it: its command,
// but never a bare version. A version the map knows the program of shows that program's
// real name (the agent detector knows Claude Code: it takes a version for the command,
// so the map says "claude"); a version it does not know is "", and the box shows no
// command for it.
func programName(p *Pane) string {
	command := ansi.Strip(p.Command)
	if !isVersion(command) {
		return command
	}
	if claudeDetector.Candidate(command, p.Title) {
		return "claude"
	}
	return ""
}

// commandLine is the line that says what a pane runs, or that it exited. Its text is
// empty for a live pane whose command is a version of a program the map does not know:
// there is no command to say, and a box shows no line for it (todayBody).
func commandLine(p *Pane) paneLine {
	command := programName(p)
	switch {
	case p.Dead:
		command = "exited"
		if name := programName(p); name != "" {
			command = name + " exited"
		}
	case command == "" && !isVersion(ansi.Strip(p.Command)):
		command = "–"
	}
	return paneLine{text: cleanTitle(command), role: roleCommand}
}

// shownLines is the collapse rule: of a pane's lines, the ones a box of rows rows
// shows. A box with room shows them all. A shorter box drops from the bottom, the
// quietest line first (status text, then where, then command), so a title outlasts
// everything.
// Exactly one row shows the first line, with one exception: a first line that is
// not a title or a meter and would not fit its width whole gives way to a command
// that does, because "tireless-w…" says less than "zsh" when there is no room for
// more. (A meter fits any width: it narrows its bar.)
// width is the cells the first line has, after the active marker and state mark.
func shownLines(lines []paneLine, rows, width int) []paneLine {
	if rows <= 0 || len(lines) == 0 {
		return nil
	}
	if rows >= len(lines) {
		return lines
	}
	if rows == 1 && lines[0].role != roleTitle && lines[0].role != roleMeter && ansi.StringWidth(lines[0].text) > width {
		for _, ln := range lines {
			if ln.role == roleCommand && ansi.StringWidth(ln.text) <= width {
				return []paneLine{ln}
			}
		}
	}
	return lines[:rows]
}

// shortPath is a pane's directory in as few cells as read well: "~" and "~/x/y"
// under the home directory, otherwise its last two directories, with "…/" before
// them when more were cut.
func shortPath(p string) string {
	p = filepath.Clean(p)
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		if p == home {
			return "~"
		}
		if rest, ok := strings.CutPrefix(p, home+"/"); ok {
			p = "~/" + rest
		}
	}
	parts := strings.Split(strings.Trim(p, "/"), "/")
	out := strings.Join(parts, "/")
	if len(parts) > 2 {
		out = "…/" + strings.Join(parts[len(parts)-2:], "/")
	} else if strings.HasPrefix(p, "/") {
		out = "/" + out
	}
	return cleanTitle(ansi.Strip(out))
}

// Box frames: a pane is drawn rounded, the active pane heavy, so the active pane
// reads in a terminal with no colour too. (The card's own frame uses the same
// idea for the selected card: see frames in palette.go.)
var (
	boxPlain  = [6]string{"╭", "╮", "╰", "╯", "─", "│"}
	boxActive = [6]string{"┏", "┓", "┗", "┛", "━", "┃"}
)

const (
	boxPadFrom   = 12    // text width from which a box pads its text a cell each side
	paneBodyBg   = "234" // the card's own background behind its boxes
	paneIdleEdge = "240" // a pane with no state
	paneIdleFill = "238" // the same, for a box too small for a border
	activeMark   = "▸"
)

// drawPanes draws a mid card's content: the panes as boxes. selected and dim come
// from the frame's caller; they shade the boxes the way they shade the frame.
func (t *Tile) drawPanes(selected, dim bool) {
	cw, ch := t.content().Width, t.content().Height
	bg := uv.Style{Bg: colourOf(paneBodyBg)}
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			put(&t.Cache, x+1, y+2, " ", bg)
		}
	}
	boxes := paneBoxes(t.Win, t.Panes, cw, ch)
	t.drawRules(boxes, selected, dim)
	// A tiled box too small for rules is a block in its state's colour, drawn over the
	// rules, so that every pane keeps a cell that says its state: on the cells of its outline
	// inside the content (a block covers the rule it would share with a neighbour, and two
	// blocks leave their shared cell as a gap, as master's boxes kept one).
	var claims map[[2]int]int // made when there is a block
	for _, b := range boxes {
		if !b.p.Float && !b.bordered() {
			if claims == nil {
				claims = map[[2]int]int{}
			}
			b.eachCell(cw, ch, func(x, y int) { claims[[2]int{x, y}]++ })
		}
	}
	for _, b := range boxes {
		if !b.p.Float && !b.bordered() {
			t.drawPane(b.block(cw, ch, claims), selected, dim)
		}
	}
	for _, b := range boxes {
		if b.p.Float || b.bordered() {
			t.drawPane(b, selected, dim)
		}
	}
}

// eachCell calls fn for the cells of b's outline that lie in the content.
func (b paneBox) eachCell(cw, ch int, fn func(x, y int)) {
	for y := max(b.y, 0); y < min(b.y+b.h, ch); y++ {
		for x := max(b.x, 0); x < min(b.x+b.w, cw); x++ {
			fn(x, y)
		}
	}
}

// block is the cells of a box too small for rules that it draws: its outline within the
// content, less each side's cell that another block has a claim on too (the gap between
// two blocks). Never empty: a pane keeps at least the one cell its state shows in.
func (b paneBox) block(cw, ch int, claims map[[2]int]int) paneBox {
	x0, y0, x1, y1 := max(b.x, 0), max(b.y, 0), min(b.x+b.w, cw), min(b.y+b.h, ch) // x1, y1 exclusive
	if x1 <= x0 || y1 <= y0 {
		x0, y0 = min(max(b.x, 0), cw-1), min(max(b.y, 0), ch-1)
		return paneBox{b.p, x0, y0, 1, 1}
	}
	ox0, oy0 := x0, y0
	mx, my := (x0+x1-1)/2, (y0+y1-1)/2
	shared := func(x, y int) bool { return claims[[2]int{x, y}] > 1 }
	if x0 == b.x && x1-x0 > 1 && shared(x0, my) {
		x0++
	}
	if x1 == b.x+b.w && x1-x0 > 1 && shared(x1-1, my) {
		x1--
	}
	if y0 == b.y && y1-y0 > 1 && shared(mx, y0) {
		y0++
	}
	if y1 == b.y+b.h && y1-y0 > 1 && shared(mx, y1-1) {
		y1--
	}
	if x1 <= x0 || y1 <= y0 {
		return paneBox{b.p, ox0, oy0, 1, 1}
	}
	return paneBox{b.p, x0, y0, x1 - x0, y1 - y0}
}

// paneEdge is the colour of a pane's rules: its state's, a grey for a pane with none,
// dimmed on a card behind another.
func paneEdge(kind Kind, active, selected, dim bool) color.Color {
	edge := colourOf(Looks[kind].Fill)
	if kind == KindNone {
		edge = colourOf(lipgloss.Color(paneIdleEdge))
		if active {
			edge = colourOf("250")
		}
	}
	if dim && !selected {
		edge = dimColour(edge)
	}
	return edge
}

// lineLook is the colours a box's text takes, one per kind of line. Weight and
// colour rank the lines: the first line reads first (bold), the repository after
// it quieter, the branch quieter again, and the command, when it is not the first
// line, the quietest and in italics.
type lineLook struct {
	lead, repo, branch, command color.Color
	meter                       meterBands  // a meter bar's fill (meters-colour)
	track                       color.Color // a meter's track band (meterTrackBg), nil for the glyph
	// roles is the glance's role colours (glance.go), set by drawPane for a pane that
	// has one.
	roles [nGlanceRoles]color.Color
}

// inkFor is the text colours of a box: dimmed for a card behind another. They are
// read when drawing, not at start-up, because colourOf follows colourProfile.
//
// None of the normal colours is dimmer than 245. Bob's Ghostty sets
// minimum-contrast = 4.5, which lifts anything below 4.5:1 against the box's
// background (234) to white: the first try at 244 and 242 drew the branch and the
// command brighter than the repository (2026-11-22). Below that floor italics, not
// a darker grey, carry the command's rank. TestInkKeepsItsContrast pins the floor.
func inkFor(dim bool) lineLook {
	if dim {
		return lineLook{lead: colourOf("246"), repo: colourOf("244"), branch: colourOf("241"), command: colourOf("241"), meter: dimMeterBands(), track: meterTrackBg("236")}
	}
	return lineLook{lead: colourOf("252"), repo: colourOf("250"), branch: colourOf("245"), command: colourOf("245"), meter: meterBandsFor(), track: meterTrackBg("237")}
}

// putLine draws one line of a box at (x, y) in width cells: prefix (the active
// marker) and then the line, cut with "…". The first line is bold; a roleWhere
// line has its repository drawn brighter than its branch; a roleMeter line is its
// bar (drawMeter).
func (t *Tile) putLine(x, y, width int, prefix string, ln paneLine, first bool, look lineLook, bg color.Color) {
	if width <= 0 {
		return
	}
	switch ln.role {
	case roleGlanceHead, roleGlanceRow, roleGlanceMore:
		t.putGlance(x, y, width, prefix, ln, first, look, bg)
		return
	}
	if ln.role == roleMeter {
		at := putString(&t.Cache, x, y, prefix, uv.Style{Fg: look.lead, Bg: bg, Attrs: uv.AttrBold}, x+width)
		ink := meterInk{label: look.repo, bar: look.meter.of(ln.meter, look.lead), track: look.command, pct: look.lead, bg: bg, trackBg: look.track}
		drawMeter(&t.Cache, at, y, x+width-at, ln.lead, ln.meter, ink)
		return
	}
	text := prefix + ln.text
	shown := ansi.Truncate(text, width, "…")
	style := uv.Style{Fg: look.lead, Bg: bg}
	rest := style
	cut := len(shown)
	switch {
	case ln.role == roleWhere && !first:
		style.Fg, rest.Fg = look.repo, look.branch
	case ln.role == roleWhere:
		rest.Fg = look.branch
	case ln.role == roleSpeak:
		style.Attrs, rest.Attrs = style.Attrs|uv.AttrBold, rest.Attrs|uv.AttrBold
	case ln.role == roleIdle && !first:
		style.Fg, rest.Fg = look.command, look.command
		style.Attrs, rest.Attrs = uv.AttrItalic, uv.AttrItalic
	case ln.role == roleCommand && !first:
		style.Fg, rest.Fg = look.command, look.command
		style.Attrs, rest.Attrs = uv.AttrItalic, uv.AttrItalic
	}
	if first {
		style.Attrs |= uv.AttrBold
	}
	if ln.role == roleWhere {
		if lead := len(prefix) + ln.lead; strings.HasPrefix(shown, text[:lead]) {
			cut = lead
		} else {
			rest = style // the cut fell inside the repository's name
		}
	}
	end := putString(&t.Cache, x, y, shown[:cut], style, x+width)
	putString(&t.Cache, end, y, shown[cut:], rest, x+width)
}

func (t *Tile) drawPane(b paneBox, selected, dim bool) {
	p := b.p
	kind := t.paneKind(p)
	look := Looks[kind]
	text := colourOf("252")
	ink := inkFor(dim && !selected)
	if dim && !selected {
		text = colourOf("246")
	}
	// A cell offset: content (0,0) sits at (1,2) in the cache (border, title bar).
	at := func(x, y int) (int, int) { return b.x + x + 1, b.y + y + 2 }
	bordered := b.bordered()
	// A live box and a borderless block have room for the glance's badge line alone.
	lines := t.paneBodyIn(p, bordered && !(t.liveOn && boxShowsLive(b)))
	if t.paneGlance(p) != nil {
		ink.roles = glanceColours(dim && !selected)
	}
	mark := markFor(kind)
	if p.Dead {
		mark = markFor(KindDead)
	}

	if bordered {
		if p.Float {
			// A floating pane draws a rule of its own, as a tiled box's are drawn by drawRules.
			frame := boxPlain
			if p.Active {
				frame = boxActive
			}
			st := uv.Style{Fg: paneEdge(kind, p.Active, selected, dim), Bg: colourOf(paneBodyBg)}
			for x := 1; x < b.w-1; x++ {
				ax, ay := at(x, 0)
				put(&t.Cache, ax, ay, frame[4], st)
				ax, ay = at(x, b.h-1)
				put(&t.Cache, ax, ay, frame[4], st)
			}
			for y := 1; y < b.h-1; y++ {
				ax, ay := at(0, y)
				put(&t.Cache, ax, ay, frame[5], st)
				ax, ay = at(b.w-1, y)
				put(&t.Cache, ax, ay, frame[5], st)
			}
			for _, c := range []struct {
				x, y int
				s    string
			}{{0, 0, frame[0]}, {b.w - 1, 0, frame[1]}, {0, b.h - 1, frame[2]}, {b.w - 1, b.h - 1, frame[3]}} {
				ax, ay := at(c.x, c.y)
				put(&t.Cache, ax, ay, c.s, st)
			}
		}
		// The text sits one cell in from its rules, and two when the box has room for
		// the padding: a text width of boxPadFrom cells or more (the cells a shared rule
		// saves are for text, not padding, so the threshold is above master's ten).
		pad := 1
		if b.w-2 >= boxPadFrom {
			pad = 2
		}
		room := b.w - 2*pad
		// The first line gives up cells to the active marker and, at the right end,
		// the state mark when it fits.
		prefix, firstRoom, markW := "", room, ansi.StringWidth(mark)
		if p.Active {
			prefix, firstRoom = activeMark+" ", firstRoom-2
		}
		showMark := mark != "" && room >= markW+4
		if showMark {
			firstRoom -= markW + 1
		}
		// The live near view (live.go): one head line, then the captured screen in
		// colour. The meters and status text are on that screen already: the capture
		// draws where they would.
		liveRows := 0
		if t.liveOn && boxShowsLive(b) {
			kept := slices.DeleteFunc(lines, func(l paneLine) bool { return l.role == roleMeter || l.role == roleStatus })
			if len(kept) == 0 {
				// An untitled widget shows only meters and text, which the screen has: its
				// head line is then the command, as for an ordinary pane (review L5).
				kept = []paneLine{commandLine(p)}
				if kept[0].text == "" {
					kept[0].text = "–"
				}
			}
			lines = kept[:1]
			liveRows = b.h - 3
		}
		all := lines
		lines = foldGlance(all, shownLines(lines, b.h-2-liveRows, firstRoom))
		firstW := room
		if showMark {
			firstW = room - markW - 1
		}
		lineAt := func(i int) (int, int, int) {
			if i == 0 {
				return firstW, room, ansi.StringWidth(prefix)
			}
			return room, room, 0
		}
		layoutHeads(lines, liveRows == 0 && len(lines) == len(all) && b.h-2 > len(lines), lineAt) // list rows with a head: names in a column, bodies after it
		if liveRows == 0 && len(lines) == len(all) {
			// Rows the box leaves empty take the lines that do not fit their width (wrap.go).
			lines = wrapSpare(lines, b.h-2, lineAt)
		}
		cutHeads(lines, lineAt) // heads no free row stacked: cut in the middle, body beside
		// A pane's own where line sits on the box's bottom row when there is a row to spare:
		// the other lines (the status text, which ranks below it, included) take the rows
		// from the top, and a box with none spare shows it right under them. Not in a live
		// box (its screen takes the rows below the head line), and never as the first line
		// (a lone where line keeps the head row, with the active marker).
		whereAt := -1
		if liveRows == 0 {
			for i, ln := range lines {
				if ln.role == roleWhere && i > 0 {
					whereAt = i
				}
			}
		}
		row := 0
		for i, ln := range lines {
			r := row
			if i == whereAt {
				r = max(row, b.h-3)
			} else {
				row++
			}
			lx, ly := at(pad, 1+r)
			if i > 0 && alignsWithFirst(lines, ln) {
				t.putLine(lx, ly, firstW, blankLike(prefix), ln, false, ink, colourOf(paneBodyBg))
				continue
			}
			if i > 0 && ln.cont {
				t.putLine(lx, ly, room, strings.Repeat(" ", ln.indent), ln, false, ink, colourOf(paneBodyBg))
				continue
			}
			if i > 0 {
				t.putLine(lx, ly, room, "", ln, false, ink, colourOf(paneBodyBg))
				continue
			}
			if showMark {
				mx, _ := at(b.w-pad-markW, 1)
				putString(&t.Cache, mx, ly, mark, uv.Style{Fg: ink.lead, Bg: colourOf(paneBodyBg), Attrs: uv.AttrBold}, mx+markW)
				t.putLine(lx, ly, room-markW-1, prefix, ln, true, ink, colourOf(paneBodyBg))
			} else {
				t.putLine(lx, ly, room, prefix, ln, true, ink, colourOf(paneBodyBg))
			}
		}
		if liveRows > 0 {
			rx, ry := at(pad, 2)
			t.drawLiveRows(rx, ry, room, liveRows, t.Screens[p.ID])
		}
		return
	}

	// Too small for a border: a block in the state's colour with the lines on it.
	fill := colourOf(lipgloss.Color(paneIdleFill))
	fg := text
	if kind != KindNone {
		fill, fg = colourOf(look.Fill), colourOf(look.Text)
		if dim && !selected {
			fill = dimColour(fill)
			if light := colourOf("252"); contrast(fg, fill) < contrast(light, fill) {
				fg = light
			}
		}
	}
	st := uv.Style{Fg: fg, Bg: fill}
	for y := 0; y < b.h; y++ {
		for x := 0; x < b.w; x++ {
			ax, ay := at(x, y)
			put(&t.Cache, ax, ay, " ", st)
		}
	}
	// One colour on the block's fill, so the lines differ by weight only: the first
	// bold, the command after it in italics.
	flat := lineLook{lead: fg, repo: fg, branch: fg, command: fg, meter: meterBands{fg, fg, fg, fg}} // meters too: no band colours on a status fill
	for r := range flat.roles {
		flat.roles[r] = fg // and the glance's marks: one ink on a status fill
	}
	prefix, firstRoom := "", b.w
	if p.Active {
		prefix, firstRoom = activeMark, b.w-1
	}
	if len(lines) > 0 && lines[0].role == roleGlanceHead {
		lines = lines[:1] // the badge line alone
	}
	shown := shownLines(lines, b.h, firstRoom)
	for i, ln := range shown {
		lx, ly := at(0, i)
		pre := ""
		switch {
		case i == 0:
			pre = prefix
		case alignsWithFirst(shown, ln):
			pre = blankLike(prefix)
		}
		t.putLine(lx, ly, b.w, pre, ln, i == 0, flat, fill)
	}
}

// alignsWithFirst says line ln, below the first of lines, is a meter under a
// first line that is a meter too. The first gives up cells to the active marker
// and the state mark, so the meters below take the same room and their bars and
// percents line up.
func alignsWithFirst(lines []paneLine, ln paneLine) bool {
	return len(lines) > 0 && lines[0].role == roleMeter && ln.role == roleMeter
}

// blankLike is as many spaces as prefix is cells wide.
func blankLike(prefix string) string { return strings.Repeat(" ", ansi.StringWidth(prefix)) }
