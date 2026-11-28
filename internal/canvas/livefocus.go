package canvas

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Focus areas for full-screen apps in the live near view (live-crop-follows-cursor,
// reshaped by Bob on 2026-11-23: "i'd like to be able to see the loom queue in easy
// loom, the posts in easymoot, and the lists of running and not running in easyhog").
//
// A live box normally shows a captured screen from its left edge, ending at the
// newest row (liveTop). That suits an agent's scrolling output, but a full-screen
// app lays out the whole screen, so the box shows its sidebar and its bottom rows.
// The cursor gives no hint: on 2026-11-23 easyloom, easymoot and easyhog all left a
// hidden cursor at the bottom-left corner.
//
// So an app says which part of its screen matters. The contract, shared with the
// easy apps (each app's README names it too):
//
//   - The app sets the pane user option @tw-focus on its own pane ($TMUX_PANE) to
//     "x,y,w,h": a rectangle in the pane's cells, from its top-left corner (0,0),
//     or "x,y,w,h,1" for one whose newest rows are at the bottom (a transcript).
//     It sets it again when its layout changes, and unsets it (or sets it empty)
//     when nothing in particular matters. Outside tmux it does nothing.
//       tmux set-option -p -t "$TMUX_PANE" @tw-focus 38,2,82,49
//   - The map reads it only while the pane is on the alternate screen, so a value
//     left behind by an app that has exited never applies to the shell after it.
//   - A value that does not parse, or a rectangle that is empty or does not lie
//     within the pane, is ignored: the box keeps the normal crop.
//   - A box shows the rectangle from its top-left corner, cut to the box's size;
//     with the fifth field 1, its left edge and its last row that holds anything,
//     as an agent's output is shown. The app puts what matters most at that end.
//     (easymoot's posts needed the bottom, easyloom's queue the top: 2026-11-23.)

// Rect is a rectangle of screen cells. Bottom says its newest rows are at the
// bottom: a box shows its last rows that hold anything, not its first.
type Rect struct {
	X, Y, W, H int
	Bottom     bool
}

// focusFormat is the header field captureArgs adds: the @tw-focus option with all
// but digits and commas removed, or nothing off the alternate screen.
const focusFormat = "#{?alternate_on,#{s/[^0-9,]//:@tw-focus},}"

// parseFocus reads "x,y,w,h" or "x,y,w,h,a" (a is 0 for the top, 1 for the
// bottom). It reports false for anything else, an empty rectangle or a negative
// corner.
func parseFocus(v string) (Rect, bool) {
	f := strings.Split(strings.TrimSpace(v), ",")
	if len(f) != 4 && len(f) != 5 {
		return Rect{}, false
	}
	var n [5]int
	for i, s := range f {
		x, err := strconv.Atoi(s)
		if err != nil || x < 0 {
			return Rect{}, false
		}
		n[i] = x
	}
	if n[4] > 1 {
		return Rect{}, false
	}
	r := Rect{n[0], n[1], n[2], n[3], n[4] == 1}
	return r, r.W > 0 && r.H > 0
}

// focusFor is the focus of pane id for a capture of `rows` rows: the value read
// with it, when it parses and lies within the pane as the map last read the
// window's layout. A capture longer than the rows a screen keeps (maxScreenRows
// cuts from the top, which would shift the rectangle) takes no focus.
func (t *Tile) focusFor(id, value string, rows int) Rect {
	r, ok := parseFocus(value)
	if !ok || rows > maxScreenRows {
		return Rect{}
	}
	for _, p := range t.Panes {
		if p.ID == id {
			if r.X+r.W <= p.Width && r.Y+r.H <= p.Height {
				return r
			}
			return Rect{}
		}
	}
	return Rect{}
}

// focusRows cuts a captured screen (rows kept from the top; trailing blank rows
// may be missing) to the rectangle r, and says which of its rows a box h rows
// tall starts at. Colour sequences survive the cut.
func focusRows(rows []string, r Rect, h int) (out []string, top int) {
	out = make([]string, 0, r.H)
	last := -1 // the last row that holds anything
	for y := r.Y; y < r.Y+r.H && y < len(rows); y++ {
		row := ansi.Cut(rows[y], r.X, r.X+r.W)
		if strings.TrimSpace(ansi.Strip(row)) != "" {
			last = len(out)
		}
		out = append(out, row)
	}
	if r.Bottom && len(out) > 0 {
		top = liveTop(len(out), h, last)
	}
	return out, top
}
