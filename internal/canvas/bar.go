package canvas

import (
	"fmt"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// The top bar, one row. The sidebar and palette buttons stay at its left; the view and
// zoom controls sit at its right (Bob, 2026-11-27: "Fit Fill Focus - %100 + can all be right
// aligned"), and the status counts after them, flush right (Bob, 2026-11-27 about 14:00:
// "move the indicator emojis to the right of the zoom controls in the menubar"). The stall
// notice takes the counts' place at the right edge, with the group slid left of it:
//
//	◧  ❯                             Focus  Fill  Fit  −  100%  +   💀1 🔔1 ⏳1
//
// The counts have a field that grows to the widest counts seen and shrinks only when the
// terminal is resized, so a count appearing, vanishing or gaining a digit moves no button.
//
// ◧ opens and closes the sidebar (sidebar.go); under sidebarMinTerminal columns, where the
// sidebar cannot show, it opens the command palette, which took over the ≡ menu's actions
// (cmdpalette.go). The ❯ button opens the palette for the mouse; `>` opens it from the
// keyboard (Bob, 2026-11-27: "> is good - but means we should change the palette shortcut
// to match"). `+ New` left the bar on 2026-11-26 (Bob: "that will get subsumed by the
// palette"); new window is `c` and the palette's row. Every button's key is an id in the
// action table (actions.go), which barAction runs.
// Focus enters the selected window natively. Fill and Fit are the other two views
// (view.go): Fill frames the selected card, Fit shows every card, and the one that
// is on is drawn lit (reversed), so Bob can see which. The zoom controls navigate
// the map. The right group is right-aligned and its percentage has a fixed field, so a
// button never moves under his pointer while he zooms.

type barStyle uint8

const (
	barNormal barStyle = iota
	barDim             // a hint
	barOff             // an item that cannot be used now
	barButton          // a button: ◧ on its own background
	barInput           // the / filter's text
	barOn              // the view that is on (Fill or Fit), reversed
)

// barPiece is one stretch of the bar. A piece with a key is clickable.
type barPiece struct {
	text, key string
	style     barStyle
}

// barGap is the least room between the left buttons and the right group.
const barGap = 2

// zoomField is the cells the zoom percentage takes: "10%" to "800%" (the ladder's ends) fit
// in four, right-aligned against the + button.
const zoomField = 4

// barPieces is the bar in two groups: the left buttons (and the filter's input while it is
// open), and the right group of view and zoom controls. Each level is narrower than the last.
func (m *Model) barPieces(level int) (left, right []barPiece) {
	focusStyle, focusKey := barNormal, "focus"
	if m.selected() == nil {
		focusStyle, focusKey = barOff, ""
	}
	gap := barPiece{"  ", "", barNormal}
	zoom := func(text, key string) barPiece { return barPiece{text, key, barNormal} }
	view := func(text, key string, on viewMode) barPiece {
		if m.viewing.mode == on {
			return barPiece{text, key, barOn}
		}
		return barPiece{text, key, barNormal}
	}
	// " ◧ " opens and closes the sidebar (Bob, 2026-11-26), lit while it shows.
	button := barPiece{" ◧ ", "sidebar", barButton}
	if m.sidebarWidth() > 0 {
		button.style = barOn
	}
	left = []barPiece{button}
	if level == 0 {
		// The palette's button: three cells and a gap, so the narrowest level drops it.
		// With it the bar needs 44 cells (39 without), more than a 40-cell terminal has;
		// the key still opens the palette there.
		left = append(left, gap, barPiece{" ❯ ", "palette", barNormal})
	}
	if m.filter.open {
		// The / filter's input sits after the buttons (keys.go), with how many
		// cards match so an empty result reads as one.
		n, of := m.matchCount()
		left = append(left, barPiece{"   ", "", barNormal},
			barPiece{" /" + m.filter.text + "▏ ", "", barInput},
			barPiece{fmt.Sprintf("  %d of %d", n, of), "", barDim})
	}
	pct := fmt.Sprintf("%d%%", roundi(m.zoom()*100))
	if w := ansi.StringWidth(pct); w < zoomField {
		pct = strings.Repeat(" ", zoomField-w) + pct
	}
	right = []barPiece{
		{" Focus ", focusKey, focusStyle}, gap,
		view("Fill", "fill", viewFill), gap,
		view("Fit", "fit", viewFit), gap,
		zoom(" − ", "zoom-out"), gap,
		zoom(pct, "zoom-reset"), gap,
		zoom(" + ", "zoom-in"),
	}
	return left, right
}

func piecesWidth(ps []barPiece) int {
	w := 0
	for _, p := range ps {
		w += ansi.StringWidth(p.text)
	}
	return w
}

// fitFilter makes the left group fit in room cells by cutting the filter's own pieces: the
// match count first, then the start of its text (the end, where he is typing, stays), down
// to " /…▏ " or " /▏ " beside the buttons. With less room than that the filter's separator
// and input go too, and the filter reads from the cards dimming alone. The buttons are
// never cut. text is the filter's text.
func fitFilter(left []barPiece, room int, text string) []barPiece {
	const inputFloor = 4 // " /▏ "
	for over := piecesWidth(left) - room; over > 0 && len(left) > 0; over = piecesWidth(left) - room {
		last := &left[len(left)-1]
		switch last.style {
		case barDim:
			left = left[:len(left)-1]
		case barInput:
			keep := ansi.StringWidth(last.text) - over
			if keep < inputFloor {
				return left[:max(len(left)-2, 0)] // the input and the gap before it
			}
			if tw := keep - inputFloor; tw < ansi.StringWidth(text) {
				tail := ""
				if tw > 0 {
					tail = "…" + ansi.TruncateLeft(text, ansi.StringWidth(text)-(tw-1), "")
				}
				last.text = " /" + tail + "▏ "
			}
			return left
		default:
			return left
		}
	}
	return left
}

// barCounts is the right part: marks with numbers.
func (m *Model) barCounts() string {
	n := map[Kind]int{}
	for _, t := range m.mappedTiles() {
		n[t.Status.Top()]++
	}
	out := ""
	for _, k := range Priority {
		if mark := markFor(k); mark != "" && n[k] > 0 {
			if out != "" {
				out += " "
			}
			out += fmt.Sprintf("%s%d", mark, n[k])
		}
	}
	return out
}

// minNoticeRoom is the least room beside the buttons in which a cut notice still
// draws; with less, it replaces them. "tmux is not answering (2 of 5)" needs 32.
const minNoticeRoom = 32

// drawBar paints row 0 of screen and records the clickable columns. It uses the
// first level that fits, dropping the counts as the terminal
// narrows. The counts have a field after the right group, which moves the group left by
// its width; the field only grows while the width stays (the widest counts seen), so the
// group's buttons do not move while he zooms or while a count appears or changes.
func (m *Model) drawBar(screen *uv.Buffer) {
	base := uv.Style{Fg: colourOf("255"), Bg: colourOf("63"), Attrs: uv.AttrBold}
	styles := map[barStyle]uv.Style{
		barNormal: base,
		barDim:    {Fg: colourOf("189"), Bg: colourOf("63")},
		barOff:    {Fg: colourOf("104"), Bg: colourOf("63")},
		barButton: {Fg: colourOf("255"), Bg: colourOf("54"), Attrs: uv.AttrBold},
		barInput:  {Fg: colourOf("255"), Bg: colourOf("25"), Attrs: uv.AttrBold},
		// Reversed, so it shows with no colours too (NO_COLOR).
		barOn: {Fg: colourOf("255"), Bg: colourOf("63"), Attrs: uv.AttrBold | uv.AttrReverse},
	}
	for x := 0; x < m.Width; x++ {
		put(screen, x, 0, " ", base)
	}
	var left, right []barPiece
	for level := 0; level < 2; level++ {
		left, right = m.barPieces(level)
		if piecesWidth(left)+barGap+piecesWidth(right) <= m.Width {
			break
		}
	}
	// The right group is flush right, the left group flush left, and the filter's input
	// (the one stretch that grows) gives way if they would meet.
	rw := piecesWidth(right)
	left = fitFilter(left, m.Width-rw-barGap, m.filter.text)
	lw, rx := piecesWidth(left), m.Width-rw
	if m.notice != "" {
		// Something is wrong: the notice takes the counts' place, as far as it fits.
		warn := uv.Style{Fg: colourOf("16"), Bg: colourOf("215"), Attrs: uv.AttrBold}
		text := " " + m.notice + " "
		// The notice sits at the right edge, and the right group slides left of it while it
		// shows: the line then has the same shape as it had with the group at the left
		// (buttons, then the notice last), a few bytes long, because the stalled-reads PTY
		// test sits near tmux's pty buffer (glean:keep-the-stall-notice-line-short).
		switch room := m.Width - lw - rw - barGap - 1; {
		case ansi.StringWidth(text) <= room:
			putString(screen, m.Width-ansi.StringWidth(text), 0, text, warn, m.Width)
			rx = m.Width - ansi.StringWidth(text) - rw
		case room >= minNoticeRoom:
			// Too long for what the buttons leave: its start is the part that matters.
			text = ansi.Truncate(text, room, "…")
			putString(screen, m.Width-ansi.StringWidth(text), 0, text, warn, m.Width)
			rx = m.Width - ansi.StringWidth(text) - rw
		default:
			// The buttons leave no room worth drawing in (and tmux is not answering,
			// so they would do nothing): the notice takes the bar (reviewer L5).
			left, right, lw, rx = nil, nil, 0, m.Width
			text = ansi.Truncate(text, m.Width, "…")
			putString(screen, 0, 0, text, warn, m.Width)
		}
	} else {
		// The counts sit right of the zoom controls (Bob, 2026-11-27: "move the indicator
		// emojis to the right of the zoom controls"), in a field the group slides left to
		// make room for: two cells between the group and the field, the counts starting at its
		// left. The field grows to the widest counts seen and shrinks only when the terminal
		// is resized or the counts no longer fit, so a count that appears, vanishes or gains
		// a digit leaves every button where it was (review M4). Without room for the field
		// the counts are left out, as before; the notice never shares the bar with them, so
		// its line is the length it was.
		counts := m.barCounts()
		if m.Width != m.countsAt {
			m.countsW, m.countsAt = 0, m.Width
		}
		cw := ansi.StringWidth(counts)
		m.countsW = max(m.countsW, cw)
		fits := func(field int) bool { return field > 0 && lw+barGap+rw+2+field <= m.Width }
		if !fits(m.countsW) {
			m.countsW = cw // the old widest no longer fits: the field is what the counts need
		}
		if fits(m.countsW) {
			rx = m.Width - m.countsW - 2 - rw
			putString(screen, rx+rw+2, 0, counts, base, m.Width)
		} else {
			m.countsW = 0
		}
	}
	m.bar = m.bar[:0]
	paint := func(ps []barPiece, col int) {
		for _, p := range ps {
			w := ansi.StringWidth(p.text)
			if p.key != "" {
				m.bar = append(m.bar, barZone{col, col + w, p.key})
			}
			putString(screen, col, 0, p.text, styles[p.style], m.Width)
			col += w
		}
	}
	paint(left, 0)
	paint(right, rx)
}
