package canvas

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// titleSeparators end an origin's name inside a longer window name: the worker
// "workbench-dev moot-archive" starts with its origin "workbench-dev" and a space.
const titleSeparators = " -_/:"

// shortenName fits a window's name into room cells, for a card title that has
// no space for all of it. A name that fits comes back unchanged.
//
// A name that starts with its origin card's name and a separator drops that
// shared part and its separators: what is left tells sibling windows apart.
// It still ends in "…" when that does not fit either. Only a whole origin name
// counts as shared. A prefix the two merely have in common ("tw-" in "tw-dev"
// and "tw-card") does not, which keeps the rule to one comparison and a clear
// reading; such a name takes the middle cut.
//
// Otherwise the name keeps its start and its end with "…" between them (midCut).
func shortenName(name, origin string, room int) string {
	if room <= 0 {
		return ""
	}
	if ansi.StringWidth(name) <= room {
		return name
	}
	if origin != "" && strings.HasPrefix(name, origin) {
		rest := name[len(origin):]
		if trimmed := strings.TrimLeft(rest, titleSeparators); trimmed != rest && trimmed != "" {
			return midCut(trimmed, room)
		}
	}
	return midCut(name, room)
}

// midCut fits s into room cells by cutting out its middle: the start and the end stay
// with "…" between them, the end getting the extra cell when the split is odd. It is
// the one cut for an identifier (a stitch or window name, a glance list row), whose
// start says what family it is in and whose end says which one ("glance-…1-plain"
// against "glance-…e-fixes"; Bob, 2026-11-27, "'...' could be in the middle of the
// stitch title"). Never use it on prose: a sentence is read from its start, so it
// cuts at the end (ansi.Truncate). Widths count cells, so a wide character never
// straddles the cut. A string that fits comes back unchanged, and with fewer than 3
// cells there is no middle to cut: the start and "…".
func midCut(s string, room int) string {
	if room <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= room {
		return s
	}
	if room < 3 {
		return ansi.Truncate(s, room, "…")
	}
	budget := room - 1 // the cell the ellipsis takes
	head := ansi.Truncate(s, budget/2, "")
	tailRoom := budget - ansi.StringWidth(head)
	return head + "…" + endOf(s, tailRoom)
}

// endOf is the last room cells of s. TruncateLeft keeps a wide character that
// straddles its cut, which would overshoot by a cell, so that one is dropped.
func endOf(s string, room int) string {
	end := ansi.TruncateLeft(s, max(0, ansi.StringWidth(s)-room), "")
	for ansi.StringWidth(end) > room {
		cluster, _ := ansi.FirstGraphemeCluster(end, ansi.GraphemeWidth)
		end = end[len(cluster):]
	}
	return end
}

// titleText is what a card draws on its title row, within room cells: mark and
// the window's ID first, then the name, then (when there is space) " · zoomed".
// Only the name is ever shortened: the ID, the mark and the entering arrows
// are what tell a card's state, and the full name stays in tmux.
func (t *Tile) titleText(mark string, room int) string {
	lead, name, tail := t.titleParts()
	lead = cleanTitle(mark + lead)
	name, tail = cleanTitle(name), cleanTitle(tail)
	whole := lead + name + tail
	if ansi.StringWidth(whole) <= room {
		return whole
	}
	// The tail goes first, as the old end-cut dropped it first, then the name
	// shortens in what the lead leaves.
	avail := room - ansi.StringWidth(lead)
	if avail < 1 {
		return ansi.Truncate(lead, room, "…")
	}
	return lead + shortenName(name, cleanTitle(ansi.Strip(t.originName)), avail)
}
