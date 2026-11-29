package canvas

import (
	"image/color"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Glance (glance-in-boxes, 2026-11-27; design: the coordinator's
// glance-mini-interface-design, glance.md sections 1, 3 and 4). A program says
// what it wants shown of itself in its own pane's box, in two optional pane
// options, and the map draws them where there is room:
//
//   - @tw-glance-far, the badge line: ":loom;busy:◐ 2;ok:● 1" draws "loom ◐2 ●1" on
//     one row. It heads the box at mid and near, in place of the pane's title.
//   - @tw-glance-mid, the list: "busy:◐ tour-polish;ok:● selection-set" draws one
//     row each under the head row, where the box has rows for them.
//   - On a far card, which has no pane boxes, each glance pane gets a band instead
//     (glancefar.go, glance-on-far-cards).
//
// Both hold entries separated by ";", each "role:text", split at the first colon
// (a later colon is text). Roles are glanceRoles' names; an empty role is plain
// dim, an unknown one or an entry with no colon draws plain. The text's leading
// run of characters that are no letter, number or space, when at most two cells wide,
// is the entry's mark and takes the role's colour (leadingMark); a known role with no
// mark of its own gets its default one, so colour never stands alone. There is no
// right-hand note (Bob's pick 4, 2026-11-27): "|" is text.
//
// This is the one place that reads them: the entry parser, the roles and their
// colours. The map reads them in the one list-panes call it already makes, parses
// them when a reading comes in (readGlance, so a draw parses nothing) and keeps the
// result on the pane. A glance never sets a window's state, counts in the bar or
// speaks the headline: @tw_status alone does that (Bob, 2026-11-25: "keep the two
// separate"). A pane with neither option draws exactly as it did.

const (
	// glanceFarEntries and glanceFarCells are how many badges the map keeps and how
	// wide each may be; badges that do not fit the row drop from the end.
	glanceFarEntries = 8
	glanceFarCells   = 16
	// glanceMidRows and glanceMidCells are the list's rows kept and their width. The
	// rows beyond are counted, so the last row drawn can say "+N".
	glanceMidRows  = 16
	glanceMidCells = 60
	// glanceReadCap is how many bytes of one option the map reads; the rest is
	// ignored, so a hostile or runaway value costs a fixed amount a second.
	glanceReadCap = 8192
)

// glanceRole is what an entry says about its subject. The first two are not
// names: dim is an entry with an empty role (a label, a heading, a count in
// words), plain one whose role the map does not know or that has no colon.
type glanceRole uint8

const (
	glanceDim glanceRole = iota
	glancePlain
	glanceOK
	glanceBusy
	glanceHold
	glanceBad
	glanceOther
	glanceQuiet
	nGlanceRoles
)

// glanceRoleInfo is a role's word, its default mark (full and ASCII, for
// TW_MARKS=ascii) and its colour on the box ground (paneBodyBg), normal and for a
// card behind another. Each clears 4.5:1 on 234, so Ghostty's minimum-contrast lift
// leaves them as they are (TestGlanceRoleColoursReadOnTheBox). None is a status
// fill (palette.go): a row is not a window's state. The first four are the meter
// bands; 141 is Easyhog's external colour, 245 the map's ink floor.
var glanceRoleInfo = [nGlanceRoles]struct {
	name, mark, ascii, colour, dimColour string
}{
	glanceOK:    {"ok", "●", "*", "115", "108"},
	glanceBusy:  {"busy", "◐", ">", "110", "104"},
	glanceHold:  {"hold", "‖", "=", "179", "137"},
	glanceBad:   {"bad", "✗", "x", "210", "174"},
	glanceOther: {"other", "◇", "^", "141", "135"},
	glanceQuiet: {"quiet", "○", "-", "245", "245"},
}

// headSep ends a list row's head: the first one in a row's text splits it into a head (what
// the row is about, an identifier) and a body (what is said of it). glance-head-and-body,
// 2026-11-27. A row without one, or with nothing after it, is all text.
const headSep = " › "

// glanceEntry is one parsed entry. mark is the entry's own mark ("" when it has
// none: draw the role's default); text is what follows it, cut to the option's
// width, and textW and markW are their cells. When text holds a headSep, head and body are
// its two parts (the separator itself goes); both are empty for an entry with none.
type glanceEntry struct {
	role         glanceRole
	mark, text   string
	markW, textW int
	head, body   string
	headW        int
}

// glance is a pane's two options, parsed. far is the badge line, mid the list;
// midMore counts the list's rows beyond the glanceMidRows kept. age is a stale glance
// file's age (Pane.GlanceAge), drawn dim after the badges on the box's head row.
type glance struct {
	far, mid []glanceEntry
	midMore  int
	age      string
}

// parseGlance reads the two options. nil when neither holds an entry, so a pane
// with nothing that parses draws as one with no option.
func parseGlance(far, mid string) *glance {
	g := &glance{}
	g.far, _ = parseGlanceEntries(far, glanceFarEntries, glanceFarCells)
	g.mid, g.midMore = parseGlanceEntries(mid, glanceMidRows, glanceMidCells)
	if len(g.far) == 0 && len(g.mid) == 0 {
		return nil
	}
	return g
}

// parseGlanceEntries reads up to keep entries of width cells. more counts the
// entries beyond them.
func parseGlanceEntries(v string, keep, width int) (out []glanceEntry, more int) {
	if len(v) > glanceReadCap {
		v = strings.ToValidUTF8(v[:glanceReadCap], "")
	}
	for v != "" {
		var piece string
		piece, v, _ = strings.Cut(v, ";")
		e, ok := parseGlanceEntry(piece, width)
		switch {
		case !ok:
		case len(out) == keep:
			more++
		default:
			out = append(out, e)
		}
	}
	return out, more
}

// parseGlanceEntry reads one "role:text", false when it has no text.
func parseGlanceEntry(s string, width int) (glanceEntry, bool) {
	role, text, colon := strings.Cut(s, ":")
	e := glanceEntry{role: glancePlain}
	if colon {
		e.role = glanceRoleOf(role)
	} else {
		text = s
	}
	text = strings.Join(strings.Fields(cleanTitle(ansi.Strip(text))), " ")
	if text == "" {
		return e, false
	}
	if ansi.StringWidth(text) > width {
		text = ansi.Truncate(text, width, "…")
	}
	e.mark, e.text, e.markW = leadingMark(text)
	e.textW = ansi.StringWidth(e.text)
	if h, b, ok := strings.Cut(e.text, headSep); ok && h != "" && b != "" {
		if b == "…" {
			// The 60-cell cut landed just after the separator: nothing of the body is left, so the
			// row is its head alone, not "head › …".
			e.text, e.textW = h, ansi.StringWidth(h)
		} else {
			e.head, e.body, e.headW = h, b, ansi.StringWidth(h)
		}
	}
	return e, true
}

// leadingMark splits text into the entry's own mark, its cells, and the rest. The
// mark is the text's leading run of characters that are no letter, no number and no
// space, when that run is at most two cells wide (Bob's orchestrator, 2026-11-27, after
// the review: "busy:◐ 2", "busy:◐2" and "busy:◐10" all draw ◐ and the count; "busy:2"
// has no mark of its own and draws the role's default; "●?1" is the mark "●?" and 1).
// A longer run is text. The rest has the spaces after the mark trimmed.
func leadingMark(text string) (mark, rest string, w int) {
	end := len(text)
	for i, r := range text {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsSpace(r) {
			end = i
			break
		}
	}
	if end == 0 {
		return "", text, 0
	}
	if w = ansi.StringWidth(text[:end]); w == 0 || w > 2 {
		return "", text, 0
	}
	return text[:end], strings.TrimLeft(text[end:], " "), w
}

// glanceRoleOf is the role a word names: spaces and case ignored, empty for dim,
// plain for a word the map does not know (so a later map may add roles).
func glanceRoleOf(word string) glanceRole {
	word = strings.TrimSpace(word)
	if word == "" {
		return glanceDim
	}
	for r := glanceOK; r < nGlanceRoles; r++ {
		if strings.EqualFold(word, glanceRoleInfo[r].name) {
			return r
		}
	}
	return glancePlain
}

// markOf is the mark an entry draws and its cells: its own, else its role's default,
// else none.
func (e *glanceEntry) markOf() (string, int) {
	if e.mark != "" {
		return e.mark, e.markW
	}
	if e.role >= glanceOK {
		if asciiMarks {
			return glanceRoleInfo[e.role].ascii, 1
		}
		return glanceRoleInfo[e.role].mark, 1
	}
	return "", 0
}

// readGlance parses the pane's two raw options onto the pane. Called as a reading
// comes in, never from a draw.
func (p *Pane) readGlance() {
	p.Glance = nil
	if p.GlanceFar != "" || p.GlanceMid != "" {
		p.Glance = parseGlance(p.GlanceFar, p.GlanceMid)
	}
	if p.Glance != nil && p.GlanceFile {
		p.Glance.age = p.GlanceAge
	}
}

// paneGlance is the glance pane p shows. A dead pane's is left out, its program is
// gone, and so is one that repeats an earlier live pane's word for word: a window
// option (set without -p) reads back on every pane of the window and would draw
// once per pane (as paneMeters does).
func (t *Tile) paneGlance(p *Pane) *glance {
	if p.Dead || p.Glance == nil {
		return nil
	}
	if p.GlanceFile {
		return p.Glance // a file names one pane, so it never repeats a window's value
	}
	for i := range t.Panes {
		q := &t.Panes[i]
		if q == p || q.ID == p.ID {
			break
		}
		if !q.Dead && !q.GlanceFile && q.GlanceFar == p.GlanceFar && q.GlanceMid == p.GlanceMid {
			return nil
		}
	}
	return p.Glance
}

// glanceColours is the six role colours on the box ground, in glanceRole order from
// glanceOK (the first two roles take the box's text inks); dim is for a card behind
// another. Under NO_COLOR each is nil, as for every ink: the marks carry the meaning.
func glanceColours(dim bool) (cs [nGlanceRoles]color.Color) {
	// In a terminal of 16 colours the dimmer ones would fold together (hold and bad both
	// to red), so there they are the normal colours, as for dimMeterBands.
	if colourProfile != termenv.TrueColor && colourProfile != termenv.ANSI256 {
		dim = false
	}
	for r := glanceOK; r < nGlanceRoles; r++ {
		c := glanceRoleInfo[r].colour
		if dim {
			c = glanceRoleInfo[r].dimColour
		}
		cs[r] = colourOf(lipgloss.Color(c))
	}
	return cs
}

// withGlance prepares the lines of a box for pane p's glance g. A glance replaces the
// lines a pane shows by default (Bob, 2026-11-27: "a glance overrides the default mid and
// far views"): when anything of it is drawn, the pane's title, its where line (repository
// and branch) and its command give way, even to a badge line with no list. In full the badge
// line heads the box and, when there is a list, the pane's @tw-idle line gives way as well:
// the pane's own meters and report lines (speaking report, note, status text) stay, then
// the list. Not in full (a live box or a borderless block) only the badge line is added, as
// the head row; a list that is not drawn replaces nothing, so a pane with a list and no
// badge line keeps its default lines there, and its box has a first line. lines is a fresh
// slice from paneBody.
func withGlance(lines []paneLine, g *glance, full bool) []paneLine {
	list := full && len(g.mid) > 0
	if len(g.far) == 0 && !list {
		return lines
	}
	out := make([]paneLine, 0, len(lines)+1+len(g.mid)+1)
	if len(g.far) > 0 {
		out = append(out, paneLine{role: roleGlanceHead, g: g, text: g.age}) // a box's head row says a stale file's age
	}
	for _, ln := range lines {
		switch {
		case ln.role == roleTitle || ln.role == roleWhere || ln.role == roleCommand:
		case list && ln.role == roleIdle:
		default:
			out = append(out, ln)
		}
	}
	if list {
		for i := range g.mid {
			out = append(out, paneLine{role: roleGlanceRow, g: g, row: i})
		}
		if g.midMore > 0 {
			out = append(out, paneLine{role: roleGlanceMore, text: "+" + strconv.Itoa(g.midMore), lead: g.midMore})
		}
	}
	return out
}

// foldGlance is the list's "+N": when the collapse rule cut rows off the list's
// end, the last row shown says how many there are left, itself included, as "+N" -
// provided a list row stays above it, so one row alone is never swapped for a
// count. shown is a prefix of all.
func foldGlance(all, shown []paneLine) []paneLine {
	k := len(shown) - 1
	if k < 1 || len(shown) == len(all) || shown[k].role != roleGlanceRow || shown[k-1].role != roleGlanceRow {
		return shown
	}
	n := 0
	for _, ln := range all[k:] {
		if ln.role == roleGlanceMore {
			n += ln.lead
		} else {
			n++
		}
	}
	shown[k] = paneLine{role: roleGlanceMore, text: "+" + strconv.Itoa(n), lead: n}
	return shown
}

// glanceTextInk is the colour of an entry's text: the box's quiet ink for a dim or
// quiet entry, its brightest for a plain one and on the head row, its middle one
// for the rest. The mark alone takes the role's colour (look.roles).
func (look lineLook) glanceTextInk(role glanceRole, head bool) color.Color {
	switch {
	case role == glanceDim || role == glanceQuiet:
		return look.branch
	case head || role == glancePlain:
		return look.lead
	}
	return look.repo
}

// putGlance draws one glance line at (x, y) in width cells: prefix (the active
// marker) and then the badge line, a list row or the list's "+N". The first line is
// bold, as every first line is, and so is the badge line, which heads the box.
func (t *Tile) putGlance(x, y, width int, prefix string, ln paneLine, first bool, look lineLook, bg color.Color) {
	end := x + width
	at := putString(&t.Cache, x, y, prefix, uv.Style{Fg: look.lead, Bg: bg, Attrs: uv.AttrBold}, end)
	switch ln.role {
	case roleGlanceMore:
		st := uv.Style{Fg: look.branch, Bg: bg}
		if first {
			st.Attrs = uv.AttrBold
		}
		putString(&t.Cache, at, y, ln.text, st, end)
	case roleGlanceRow:
		if ln.bodyCol > 0 && !ln.cont { // a head and a body (headbody.go)
			t.putGlanceSplit(x, at, y, end, ln, first, look, bg)
			break
		}
		e := ln.g.mid[ln.row] // a copy: a wrapped row draws its own part of the text
		if ln.cont {          // the rest of a wrapped row: its text alone, under the first row's text
			st := uv.Style{Fg: look.glanceTextInk(e.role, false), Bg: bg}
			if first {
				st.Attrs = uv.AttrBold
			}
			putString(&t.Cache, at, y, ansi.Truncate(ln.text, max(0, end-at), "…"), st, end)
			break
		}
		if ln.text != "" {
			e.text, e.textW = ln.text, ansi.StringWidth(ln.text)
		}
		t.putGlanceEntry(at, y, end, &e, false, first, false, look, bg)
	case roleGlanceHead:
		// A stale file's age (ln.text, "12m") follows the badges, dim. Its room is kept
		// first, so badges drop to make it, unless that would leave the first badge
		// fewer than glanceAgeLeave cells: then the age goes instead.
		age, ageW := ln.text, ansi.StringWidth(ln.text)
		badgeEnd, drawn := end, at
		if age != "" && end-at-ageW-1 >= glanceAgeLeave {
			badgeEnd = end - ageW - 1
		} else {
			age = ""
		}
		for i := range ln.g.far {
			if i > 0 {
				at++ // a space between badges
			}
			if at >= badgeEnd {
				break
			}
			next := t.putGlanceEntry(at, y, badgeEnd, &ln.g.far[i], true, true, i == 0, look, bg)
			if next < 0 {
				break // this badge does not fit whole: it and the rest drop
			}
			at, drawn = next, next
		}
		if age != "" {
			putString(&t.Cache, drawn+1, y, age, uv.Style{Fg: look.branch, Bg: bg}, end)
		}
	}
}

// glanceAgeLeave is the fewest cells a box's head row keeps for its badges when it
// also draws a stale file's age.
const glanceAgeLeave = 6

// markSep is the cells between an entry's mark and its text: none when it has either
// missing, or in a badge line when the text starts with a digit ("◐2"), else one.
func (e *glanceEntry) markSep(badge bool) int {
	_, markW := e.markOf()
	if markW == 0 || e.textW == 0 {
		return 0
	}
	if r, _ := utf8.DecodeRuneInString(e.text); badge && unicode.IsDigit(r) {
		return 0
	}
	return 1
}

// putGlanceEntry draws entry e from x and returns where it ended; nothing draws at
// or past end. The mark takes the role's colour; a badge's text follows it directly
// when it starts with a digit ("◐2"), else after a space, and a list row's always
// after one. A badge too wide for what is left of the row draws only when it is the
// row's first (cut with "…", since a badge line is never cut down to nothing);
// otherwise it returns -1 and draws nothing, so badges drop from the end whole.
func (t *Tile) putGlanceEntry(x, y, end int, e *glanceEntry, badge, bold, opens bool, look lineLook, bg color.Color) int {
	mark, markW := e.markOf()
	sep := e.markSep(badge)
	if badge && !opens && markW+sep+e.textW > end-x {
		return -1
	}
	st := uv.Style{Bg: bg}
	if bold {
		st.Attrs = uv.AttrBold
	}
	if markW > 0 {
		ms := st
		if e.role >= glanceOK {
			ms.Fg = look.roles[e.role]
		} else {
			ms.Fg = look.glanceTextInk(e.role, badge) // a mark of no role takes the text's ink
		}
		x = putString(&t.Cache, x, y, mark, ms, end)
		if sep > 0 && x < end {
			x = putString(&t.Cache, x, y, " ", st, end)
		}
	}
	if e.textW > 0 && x < end {
		st.Fg = look.glanceTextInk(e.role, badge)
		text := e.text
		if x+e.textW > end {
			if badge {
				text = ansi.Truncate(text, end-x, "…") // a label, read from its start
			} else {
				text = midCut(text, end-x) // a row names a thing: keep its start and its end
			}
		}
		x = putString(&t.Cache, x, y, text, st, end)
	}
	return x
}
