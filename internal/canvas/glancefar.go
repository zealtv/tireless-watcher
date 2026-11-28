package canvas

import (
	"image/color"
	"strconv"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
)

// Glance on far cards (glance-on-far-cards, 2026-11-27; design: glance.md section 4,
// "Far" and "Falling back"; cut to one line per pane by glance-legibility, the same day).
// A far card is one filled rectangle with no pane boxes, so each glance pane gets one
// line instead: its badge line, on the box ground (paneBodyBg) so the six role colours
// read as they do in a box. Bob, 2026-11-27: "the far glance should be one line per app".
// The lines are claimed from the card's body in this order (drawFar):
//
//  1. the window's headline, one row, as before, and the window's one meter row if it
//     has meters (as before);
//  2. each glance pane's badge line, in layout order;
//  3. the one row of each pane with a list and no badge line: its marks strip.
//
// Rows drop from the bottom, so the badge line outlasts the strip and the headline
// outlasts both. A list is never dealt rows of its own: a pane with a badge line shows
// that alone. A window with no glance pane draws as it did: farGlance is nil, and
// nothing below runs.

// farBand is one glance pane's share of a far card's body.
type farBand struct {
	g     *glance
	badge bool // its badge line has a row
	rows  int  // 1 for a pane with a list and no badge line, once it has its row; else 0
}

// total is the rows the pane's list has, the ones the map kept and the ones past them.
func (b *farBand) total() int { return len(b.g.mid) + b.g.midMore }

// strip says the band shows its marks side by side in the one row it was dealt: a
// list with no badge line of its own, more rows than it has room for, and a mark among
// them.
func (b *farBand) strip() bool {
	if len(b.g.far) > 0 || b.rows != 1 || b.total() <= 1 {
		return false
	}
	marked, _, _ := b.g.stripCounts()
	return marked > 0 // a list of labels has no marks: its first row, with "+N"
}

// farGlance is the card's glance panes in layout order (the panes' order, as the
// meters' is), nil when none has one. It looks at each pane before it allocates, so
// a card with no glance costs a loop over its panes and nothing else.
func (t *Tile) farGlance() []farBand {
	n := 0
	for i := range t.Panes {
		if t.Panes[i].Glance != nil {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	bs := make([]farBand, 0, n)
	for i := range t.Panes {
		if g := t.paneGlance(&t.Panes[i]); g != nil {
			bs = append(bs, farBand{g: g})
		}
	}
	if len(bs) == 0 {
		return nil // every glance pane is dead or repeated
	}
	return bs
}

// dealFarGlance gives the bands their rows out of avail and returns what is left: every
// badge line first, then the one row of each pane that has a list and no badge line (its
// marks strip). A far card shows one line per glance pane (Bob, 2026-11-27: "the far
// glance should be one line per app"), so a pane with a badge line is never dealt list
// rows.
func dealFarGlance(bs []farBand, avail int) int {
	for i := range bs {
		if len(bs[i].g.far) > 0 && avail > 0 {
			bs[i].badge = true
			avail--
		}
	}
	for i := range bs {
		if len(bs[i].g.far) == 0 && len(bs[i].g.mid) > 0 && avail > 0 {
			bs[i].rows = 1
			avail--
		}
	}
	return avail
}

// farGlanceRows is how many body rows the bands take.
func farGlanceRows(bs []farBand) int {
	n := 0
	for i := range bs {
		if bs[i].badge {
			n++
		}
		n += bs[i].rows
	}
	return n
}

// drawFarGlance draws the bands from row y in width cells from column 1, each row
// filled on the box ground. dim is a card behind another's.
func (t *Tile) drawFarGlance(bs []farBand, y, width int, dim bool) {
	look := inkFor(dim)
	look.roles = glanceColours(dim)
	bg := colourOf(paneBodyBg)
	end := 1 + width
	fill := func(y int) {
		for x := 1; x < end; x++ {
			put(&t.Cache, x, y, " ", uv.Style{Bg: bg})
		}
	}
	for i := range bs {
		b := &bs[i]
		if b.badge {
			fill(y)
			t.putGlance(1, y, width, "", paneLine{role: roleGlanceHead, g: b.g}, true, look, bg)
			y++
		}
		hidden := b.total() - b.rows
		for r := 0; r < b.rows; r++ {
			fill(y)
			switch {
			case b.strip():
				t.putStrip(1, y, width, b.g, look, bg)
			case r == b.rows-1 && hidden > 0 && width >= 6+len(strconv.Itoa(hidden)):
				// The last row shown says how many are not: " +N" at the row's right end.
				more := " +" + strconv.Itoa(hidden)
				room := width - len(more)
				t.putGlance(1, y, room, "", paneLine{role: roleGlanceRow, g: b.g, row: r}, false, look, bg)
				putString(&t.Cache, end-len(more), y, more, uv.Style{Fg: look.branch, Bg: bg}, end)
			default:
				t.putGlance(1, y, width, "", paneLine{role: roleGlanceRow, g: b.g, row: r}, false, look, bg)
			}
			y++
		}
	}
}

// stripCounts is how many of g's list entries have a mark (their own or their role's),
// those marks' cells, and how many have none (a label, a heading).
func (g *glance) stripCounts() (marked, cells, unmarked int) {
	for i := range g.mid {
		if _, w := g.mid[i].markOf(); w > 0 {
			marked++
			cells += w
		} else {
			unmarked++
		}
	}
	return
}

// stripFit is how many of g's list's marks fit side by side in width cells, with the
// " +N" that counts the rest when they do not all fit (and hidden is that N): the marks
// left out, the entries with no mark at all, and the rows past what the map kept. With
// no room for one mark and its count it is the count alone (fit 0), and with none for
// that either, the one mark, cut.
func stripFit(g *glance, width int) (fit, hidden int) {
	marked, cells, unmarked := g.stripCounts()
	rest := unmarked + g.midMore
	if cells <= width && rest == 0 {
		return marked, 0
	}
	used := 0
	for i := range g.mid {
		_, w := g.mid[i].markOf()
		if w == 0 {
			continue
		}
		left := marked - fit - 1 + rest
		suffix := 0
		if left > 0 {
			suffix = 2 + len(strconv.Itoa(left)) // " +N"
		}
		if used+w+suffix > width {
			break
		}
		used += w
		fit++
	}
	if fit == 0 && marked > 0 && width < 1+len(strconv.Itoa(marked+rest)) {
		fit = 1 // not even "+N" fits: the first mark, as far as it goes
	}
	return fit, marked - fit + rest
}

// putStrip draws g's list as marks side by side, each in its role's colour, then " +N"
// (or "+N" with no mark before it) when some do not fit.
func (t *Tile) putStrip(x, y, width int, g *glance, look lineLook, bg color.Color) {
	end := x + width
	fit, hidden := stripFit(g, width)
	start := x
	for i := range g.mid {
		if fit == 0 {
			break
		}
		e := &g.mid[i]
		mark, markW := e.markOf()
		if markW == 0 {
			continue
		}
		st := uv.Style{Bg: bg, Fg: look.glanceTextInk(e.role, false)}
		if e.role >= glanceOK {
			st.Fg = look.roles[e.role]
		}
		x = putString(&t.Cache, x, y, mark, st, end)
		fit--
	}
	more := "+" + strconv.Itoa(hidden)
	if x > start {
		more = " " + more
	}
	if hidden > 0 { // it fits whole, unless not even "+N" did: then only a clipped mark drew
		putString(&t.Cache, x, y, more, uv.Style{Fg: look.branch, Bg: bg}, end)
	}
}

// badgeText is the badge line as one plain string, the way a far card draws it with
// no width limit: "loom ◐2 ●1 ‖1". The sidebar's second line, with no headline.
func (g *glance) badgeText() string {
	var sb strings.Builder
	for i := range g.far {
		e := &g.far[i]
		if i > 0 {
			sb.WriteByte(' ')
		}
		mark, markW := e.markOf()
		if markW > 0 {
			sb.WriteString(mark)
			if e.markSep(true) > 0 {
				sb.WriteByte(' ')
			}
		}
		sb.WriteString(e.text)
	}
	return sb.String()
}

// stripText is the list's marks side by side as one plain string, "●●◇◇" and, when the
// list has entries with no mark or ran past what the map kept, " +N" counting them.
func (g *glance) stripText() string {
	var sb strings.Builder
	for i := range g.mid {
		mark, markW := g.mid[i].markOf()
		if markW > 0 {
			sb.WriteString(mark)
		}
	}
	if _, _, unmarked := g.stripCounts(); sb.Len() > 0 && unmarked+g.midMore > 0 {
		sb.WriteString(" +" + strconv.Itoa(unmarked+g.midMore))
	}
	return sb.String()
}

// glanceLine is the one line a window's glance can say of it in the sidebar, for a
// window with no headline: the first pane's badge line that has one; else, failing
// that, the first list's marks strip. "" when no pane has a glance.
func (t *Tile) glanceLine() string {
	var strip string
	for i := range t.Panes {
		g := t.Panes[i].Glance
		if g == nil {
			continue
		}
		if g = t.paneGlance(&t.Panes[i]); g == nil {
			continue
		}
		if len(g.far) > 0 {
			return g.badgeText()
		}
		if strip == "" {
			strip = g.stripText()
		}
	}
	return strip
}
