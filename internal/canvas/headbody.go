package canvas

import (
	"image/color"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// Head and body (glance-head-and-body, 2026-11-27, item 15 of easy-apps-glance's Phase 3b).
// Bob, looking at easymoot's list: the program's name ("easy-apps-glance:") "takes up alot of
// room for not much value", and the status could start on the same line and resume below,
// aligned. His pick, "B with the cap" (16:06): a list row whose text holds a " › " has a head
// before it and a body after it, and in a box
//
//   - the heads form a column as wide as the longest head, up to a third of the box's text
//     width, and every body starts two cells after the column's widest head;
//   - a head longer than the cap takes form A on its own row, its body two cells after it,
//     and the other rows keep the column;
//   - a body wraps at spaces onto the box's free rows under where it started (wrap.go), and
//     ends in "…" when the box runs out of them; a head too wide for its row is cut in the
//     middle (midCut), as an identifier is.
//
// Where the room cannot hold a head, two cells and the body's first word side by side (in
// practice a quarter-width box), a head that would need cutting stands alone on its row and the body wraps under it on the rows the box leaves empty
// (stacked); with no free row it is cut instead, in the middle. A row with no head and body
// draws as it always did, "head › body" as written, and so does every list row outside a box
// (far cards). This is also what an older map draws, which is the tolerance rule.

// stackLongHeads is the stacked form (review M2, awaiting Bob's answer): a head that would
// need cutting stands alone on its row and its body wraps under it onto free rows. False
// cuts the head and keeps the body beside it on the one row.
const stackLongHeads = true

const (
	// headGap is the cells between a head and its body.
	headGap = 2
	// bodyMin caps the cells a body must keep beside its head (see bodyNeed). A row the room
	// would leave less than that is not split.
	bodyMin = 10
	// headMin is the fewest cells a head is cut down to.
	headMin = 3
)

// layoutHeads gives the list rows of lines that have a head and a body their layout: the
// head as drawn, the cell their body starts at (paneLine.bodyCol) and the body's text.
// at is the line's room, as for wrapSpare; free says the box has an empty row, so a head that
// would need cutting is left for wrapSpare to stack. Rows are changed in place.
func layoutHeads(lines []paneLine, free bool, at func(i int) (first, rest, lead int)) {
	indentOf := func(i int, e *glanceEntry) int {
		_, _, lead := at(i)
		_, markW := e.markOf()
		return lead + markW + e.markSep(false)
	}
	// What the column is: the room, the deepest start of a head, and so the cap.
	rest, deepest, any := 0, 0, false
	for i := range lines {
		ln := &lines[i]
		if ln.role != roleGlanceRow || ln.cont {
			continue
		}
		e := &ln.g.mid[ln.row]
		if e.head == "" {
			continue
		}
		any = true
		_, rest, _ = at(i)
		deepest = max(deepest, indentOf(i, e))
	}
	if !any {
		return
	}
	limit := min(rest/3, rest-deepest-headGap-bodyMin) // the cap: about a third of the text width
	colEnd := 0                                        // where the widest head in the column ends
	for i := range lines {
		ln := &lines[i]
		if ln.role != roleGlanceRow || ln.cont || ln.g.mid[ln.row].head == "" {
			continue
		}
		e := &ln.g.mid[ln.row]
		if e.headW <= limit {
			colEnd = max(colEnd, indentOf(i, e)+e.headW)
		}
	}
	for i := range lines {
		ln := &lines[i]
		if ln.role != roleGlanceRow || ln.cont {
			continue
		}
		e := &ln.g.mid[ln.row]
		if e.head == "" {
			continue
		}
		first, rest, _ := at(i)
		room := min(first, rest)
		indent := indentOf(i, e)
		need := bodyNeed(e)
		head, col := e.head, 0
		if e.headW <= limit {
			col = colEnd + headGap // the column
		} else {
			var ok bool
			if head, col, ok = formA(e, indent, room); !ok || (free && stackLongHeads && head != e.head) {
				continue // too narrow, or left whole for wrapSpare to stack
			}
		}
		if room-col < need {
			continue
		}
		ln.head, ln.bodyCol, ln.text = head, col, e.body
	}
}

// bodyNeed is the cells a body must keep beside its head: its first word, as much as bodyMin of
// it (a longer word takes the middle cut). A name, two cells and that word are what must fit
// side by side before a long head is cut or stacked (the coordinator, 2026-11-27 20:29, on
// Bob's pick): wherever they fit, a head past the cap takes form A whole.
func bodyNeed(e *glanceEntry) int {
	first, _, _ := strings.Cut(e.body, " ")
	return min(bodyMin, ansi.StringWidth(first))
}

// formA is a head past the cap as drawn, and the cell its body starts at: the body two cells
// after the head, which gives up cells (a middle cut) when the room is short. ok is false when
// the head would be cut to less than headMin. A body keeps bodyMin cells, or all of its own
// when it is shorter, so a row that fits whole draws on one row.
func formA(e *glanceEntry, indent, room int) (head string, col int, ok bool) {
	headW := min(e.headW, room-indent-headGap-bodyNeed(e))
	if headW < headMin {
		return "", 0, false
	}
	head = e.head
	if headW < e.headW {
		head = midCut(head, headW)
	}
	return head, indent + headW + headGap, true
}

// cutHeads lays out what layoutHeads and wrapSpare left: the rows with a head that no
// free row stacked. Each takes form A with its head cut in the middle and its body cut at its
// end on the one row (the brief's rule for a box that has run out of rows), where it had
// been drawn as written, one cut across head, separator and body.
func cutHeads(lines []paneLine, at func(i int) (first, rest, lead int)) {
	for i := range lines {
		ln := &lines[i]
		if ln.role != roleGlanceRow || ln.cont || ln.bodyCol > 0 || ln.text != "" {
			continue
		}
		e := &ln.g.mid[ln.row]
		if e.head == "" {
			continue
		}
		first, rest, lead := at(i)
		room := min(first, rest)
		_, markW := e.markOf()
		indent := lead + markW + e.markSep(false)
		if head, col, ok := formA(e, indent, room); ok && room-col >= bodyNeed(e) {
			ln.head, ln.bodyCol, ln.text = head, col, e.body
			continue
		}
		// Not even the head cut to headMin leaves the body's first word room: the head keeps what
		// it can and the body keeps at least a cell and its "…" (a head cut in the middle, a body cut
		// at its end, as a full box draws them), or, with less than that, the head stands alone.
		avail := room - indent - headGap
		headW := min(e.headW, max(headMin, avail-bodyNeed(e)))
		if avail-headW >= 2 {
			ln.head, ln.bodyCol, ln.text = midCut(e.head, headW), indent+headW+headGap, e.body
		} else {
			ln.text = midCut(e.head, max(1, room-indent)) // the head alone, as when the body is only "…"
		}
	}
}

// putGlanceSplit draws a list row that has a head and a body from x: the mark, the head, and
// the body from the cell the layout gave it, cut at its end in the room that is left.
func (t *Tile) putGlanceSplit(x, at, y, end int, ln paneLine, first bool, look lineLook, bg color.Color) {
	e := ln.g.mid[ln.row] // a copy: the head as drawn stands in for the entry's text
	e.text, e.textW = ln.head, ansi.StringWidth(ln.head)
	t.putGlanceEntry(at, y, end, &e, false, first, false, look, bg)
	if bx := x + ln.bodyCol; bx < end {
		st := uv.Style{Fg: look.glanceTextInk(e.role, false), Bg: bg}
		if first {
			st.Attrs = uv.AttrBold
		}
		putString(&t.Cache, bx, y, ansi.Truncate(ln.text, end-bx, "…"), st, end) // prose: cut at its end
	}
}
