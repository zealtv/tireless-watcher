package canvas

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Free rows before cutting (glance-legibility item 2, 2026-11-27). Bob, at mid zoom: "the
// agents mid-view is cropping the high value info". A box with more rows than lines
// leaves them empty, so a line that does not fit its width wraps onto them rather than
// ending in "…". Two kinds of line wrap, each only into rows the box would leave empty:
//
//   - prose: the pane's note, status text, its speaking report and its @tw-idle line. It
//     wraps at spaces under its own text (the speaking mark stays on the
//     first row), and ends in "…" only when the box is full.
//   - a glance list row: it wraps at spaces, and only when the whole row then fits, its
//     text indented under its own text, never under its mark. A word wider than the room
//     takes the middle cut on its own (midCut), so the row keeps every other word. A row
//     the free rows cannot hold whole is cut in the middle instead, as it is when the box
//     has no free row; so is a row of one word.
//
// Lines take the free rows from the top: the report lines above the list take theirs
// first. Nothing here runs for a box with no free row or a line that fits, so a pane
// without a long line draws exactly as it did.

// wrapsFree says a line of this role wraps onto free rows when it does not fit.
func wrapsFree(r lineRole) bool {
	switch r {
	case roleSpeak, roleNote, roleStatus, roleIdle, roleGlanceRow:
		return true
	}
	return false
}

// wrapSpare returns lines with the lines that do not fit wrapped onto the free rows of a
// box rows high (rows is the box's inner height). at gives, for line i, the cells its first
// row has, the cells every later row of it has, and how many of the first row's a marker
// takes at its left (the active marker, on the first line: the rows under it start under
// the text). lines is returned as it came, unchanged and unallocated, when nothing wraps.
func wrapSpare(lines []paneLine, rows int, at func(i int) (first, rest, lead int)) []paneLine {
	spare := rows - len(lines)
	if spare <= 0 {
		return lines
	}
	var out []paneLine
	for i, ln := range lines {
		if spare > 0 && wrapsFree(ln.role) {
			if more := wrapLine(ln, i, spare, at); len(more) > 1 {
				if out == nil {
					out = append(make([]paneLine, 0, len(lines)+spare), lines[:i]...)
				}
				out = append(out, more...)
				spare -= len(more) - 1
				continue
			}
		}
		if out != nil {
			out = append(out, ln)
		}
	}
	if out == nil {
		return lines
	}
	return out
}

// minWrap is the fewest cells a line wraps in: narrower than that, a wrapped line is a
// column of fragments, and the cut says more.
const minWrap = 4

// wrapLine is ln as the rows it takes with up to spare more rows: nil when it fits or
// cannot be wrapped. The first row keeps ln's place; the rest are continuation rows
// (paneLine.cont), indented to sit under the text.
func wrapLine(ln paneLine, i, spare int, at func(i int) (first, rest, lead int)) []paneLine {
	first, rest, lead := at(i)
	if ln.role == roleGlanceRow && ln.bodyCol > 0 {
		// A row with a head: its body wraps at spaces under where it started, as prose
		// does, and ends in "…" only when the box has no more free rows. A word wider than the
		// room takes the middle cut, as in a row without a head: the body names things too.
		firstW, restW := first-ln.bodyCol, rest-ln.bodyCol
		if ansi.StringWidth(ln.text) <= firstW || firstW < minWrap || restW < minWrap {
			return nil
		}
		pieces, _ := wrapRows(ln.text, firstW, restW, 1+spare, true)
		if len(pieces) < 2 {
			return nil
		}
		return wrapped(ln, pieces, "", ln.bodyCol)
	}
	if ln.role == roleGlanceRow {
		e := &ln.g.mid[ln.row]
		_, markW := e.markOf()
		indent := lead + markW + e.markSep(false)
		if stackLongHeads && e.head != "" && ln.text == "" {
			// A head and a body the room could not set side by side: the head alone on its row,
			// the body wrapped under it onto the rows after (headbody.go).
			if first-indent < minWrap || rest-indent < minWrap {
				return nil
			}
			pieces, _ := wrapRows(e.body, rest-indent, rest-indent, spare, true)
			return wrapped(ln, append([]string{midCut(e.head, first-indent)}, pieces...), "", indent)
		}
		firstW, restW := first-indent, rest-indent
		if e.textW <= firstW || firstW < minWrap || restW < minWrap {
			return nil
		}
		// Whether the row fits is the count of rows it takes, not how it ends: a row that
		// ends in "…" of its own (or was cut at 60 cells when parsed) still wraps.
		pieces, whole := wrapRows(e.text, firstW, restW, 1+spare, true)
		if !whole || len(pieces) < 2 {
			return nil // the free rows cannot hold the row whole: it takes the middle cut
		}
		return wrapped(ln, pieces, "", indent)
	}
	lead0 := ""
	switch ln.role {
	case roleSpeak:
		lead0 = speakMark // its mark leads the first row only; the rest sit under the text
	}
	text := strings.TrimPrefix(ln.text, lead0)
	indent := lead + ansi.StringWidth(lead0)
	firstW, restW := first-indent, rest-indent
	if ansi.StringWidth(text) <= firstW || firstW < minWrap || restW < minWrap {
		return nil
	}
	pieces, _ := wrapRows(text, firstW, restW, 1+spare, false)
	if len(pieces) < 2 {
		return nil
	}
	return wrapped(ln, pieces, lead0, indent)
}

// wrapped is the rows of ln, wrapped into pieces: the first keeps ln's role (with lead0,
// the label before its text); the others are continuation rows, indented by indent cells,
// and drawn plain: only the box's first row is bold, however many rows its line takes.
func wrapped(ln paneLine, pieces []string, lead0 string, indent int) []paneLine {
	out := make([]paneLine, 0, len(pieces))
	first := ln
	first.text = lead0 + pieces[0]
	if ln.role == roleGlanceRow {
		first.text = pieces[0] // the row's own text, in place of its entry's whole
	}
	out = append(out, first)
	for _, p := range pieces[1:] {
		out = append(out, paneLine{text: p, role: ln.role, g: ln.g, row: ln.row, cont: true, indent: indent})
	}
	return out
}

// wrapRows breaks text at its spaces into rows: the first firstW cells wide, every later
// one restW. It returns the rows and whether they hold all of text. Past rows rows it
// stops, and the last ends in "…" (whole is false). A word wider than its row is split
// across rows for prose, or, with name, takes the middle cut (midCut) so that the row
// keeps its other words.
func wrapRows(text string, firstW, restW, rows int, name bool) (out []string, whole bool) {
	widthAt := func(k int) int {
		if k == 0 {
			return firstW
		}
		return restW
	}
	words := strings.Fields(text)
	line := ""
	for i := 0; i < len(words); i++ {
		w := words[i]
		if line != "" {
			if ansi.StringWidth(line)+1+ansi.StringWidth(w) <= widthAt(len(out)) {
				line += " " + w
				continue
			}
			out, line = append(out, line), ""
		}
		room := widthAt(len(out))
		if ansi.StringWidth(w) > room {
			if name {
				w = midCut(w, room)
			} else {
				head := ansi.Truncate(w, room, "")
				if head == "" { // one cell wider than the row: nothing fits, take it whole
					head = string([]rune(w)[:1])
				}
				out, words[i] = append(out, head), w[len(head):]
				i-- // the rest of the word starts the next row
				if len(out) > rows {
					break
				}
				continue
			}
		}
		line = w
		if len(out) >= rows { // a row past the last: enough to know it does not fit
			break
		}
	}
	if line != "" {
		out = append(out, line)
	}
	if len(out) <= rows {
		return out, true
	}
	out = out[:rows]
	last, room := out[rows-1], widthAt(rows-1)
	if ansi.StringWidth(last)+1 > room {
		last = ansi.Truncate(last, room-1, "")
	}
	out[rows-1] = strings.TrimRight(last, " ") + "…"
	return out, false
}
