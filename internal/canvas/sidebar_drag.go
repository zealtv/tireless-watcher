package canvas

import (
	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
)

// Drag and drop in the sidebar (sidebar-drag-and-drop, 2026-11-27; design note 2.4, Bob's
// decisions 22 and 27). Bob, 2026-11-26: "maybe we can draw and drop them in the sidebar".
//
//   - A row dropped on another row makes its window that row's child: @tw-parent is set to
//     the target's ID.
//   - A row dropped on the list's foot makes it top-level: @tw-parent is set to none
//     (parentNone, tree.go), because unsetting it would hand a window with an @tw-origin
//     chain back to its chain root. The foot is every cell of the sidebar below the last
//     row that is not on a row: the blank space under the list, and the foot section ("Off
//     the map", its names and the layout notice), so a full list still has a place to drop.
//   - A drop anywhere else (the canvas, the bar, the divider) cancels. Nothing is written.
//   - A drop onto itself or onto one of its own descendants is refused: nothing is
//     written, and while the pointer is over such a row it shows ✗ in place of →.
//   - Dropping a window on the parent it already has writes nothing either.
//   - A parent dragged moves alone: its children stay under it, since they name it
//     (decision 27).
//   - Rows don't reorder by drag, and the card on the map doesn't move: only the tree
//     changes. Nothing new is saved in the layout; tmux holds the one truth.
//
// A left press on a row arms it as it always did (sidebarPress); the press becomes a drag
// once the pointer has moved dragSlop cells, as a card's does (Bob, 2026-11-27: "always need
// slop", even onto the next row), and then no click follows.
// A press that doesn't move is still a click or a double-click. The list does not scroll
// by itself during a drag, and a wheel notch ends it (nothing is written, and the list
// scrolls): scroll first. The drop lands only where the mark last showed (see rowDragEvent).

// rowDrag is a press on a row that may become a drag.
type rowDrag struct {
	tile   *Tile // the window pressed; nil with no press armed
	x0, y0 int   // the cell of the press
	moved  bool  // the pointer has moved past dragSlop: this is a drag, not a click
	over   dropTarget
}

type dropKind uint8

const (
	dropNone dropKind = iota // nowhere a row can land: a release here cancels
	dropOnto                 // a row: the dragged window would become its child
	dropFoot                 // the foot: the dragged window would become top-level
)

// dropTarget is where a release would land the dragged window.
type dropTarget struct {
	kind    dropKind
	onto    *Tile // the row's window, for dropOnto
	refused bool  // onto itself or its own descendant
}

// dropAt is where dropping src on a terminal cell would land it. A row comes from rowAt,
// the one place a pointer becomes a row.
func (m *Model) dropAt(src *Tile, x, y int) dropTarget {
	if r := m.rowAt(x, y); r != nil {
		d := dropTarget{kind: dropOnto, onto: r.tile}
		if r.tile == src {
			d.refused = true
		}
		for _, c := range m.family().descendants(src) {
			if c == r.tile {
				d.refused = true
			}
		}
		if !d.refused && !m.landsUnder(src, r.tile) {
			d.refused = true
		}
		return d
	}
	if sw := m.sidebarWidth(); sw > 0 && m.inSidebar(x, y) && x < sw-1 {
		return dropTarget{kind: dropFoot}
	}
	return dropTarget{}
}

// landsUnder says that making src a child of target would leave src under target and
// target where it is. Declaring src's parent also ends the origin chains that pass through
// src, so a target whose chain led through src would lose its place (a drop of the first
// row window on a later one in a row tagged only with @tw-origin): that drop is refused. It
// reads a tree made as if the drop had happened.
func (m *Model) landsUnder(src, target *Tile) bool {
	before := m.family().parentOf(target)
	old := src.parent
	src.parent = target.ID
	trial := m.buildTree()
	src.parent = old
	return trial.parentOf(src) == target && trial.parentOf(target) == before
}

// cancelRowDrag ends a row drag with nothing written, and redraws if it had a mark showing.
func (m *Model) cancelRowDrag() {
	if m.rowDrag.moved {
		m.Dirty = true
	}
	m.rowDrag = rowDrag{}
}

// armRowDrag notes a left press on a row, so that motion can turn it into a drag.
func (m *Model) armRowDrag(x, y int) {
	m.rowDrag = rowDrag{}
	if r := m.rowAt(x, y); r != nil && m.controlAt(x, y).key == "row:"+r.tile.ID {
		m.rowDrag = rowDrag{tile: r.tile, x0: x, y0: y}
	}
}

// rowDragEvent handles the mouse while a press on a row is armed or dragging. It says
// whether it took the event, and the command a drop returns; if not, the event goes on as any other (a release that
// moved nothing is the row's click).
func (m *Model) rowDragEvent(ev tea.MouseEvent) (cmd tea.Cmd, took bool) {
	d := &m.rowDrag
	if d.tile == nil {
		return nil, false
	}
	if ev.Action == tea.MouseActionPress || ev.IsWheel() || (ev.Action == tea.MouseActionMotion && ev.Button != tea.MouseButtonLeft) {
		m.cancelRowDrag() // new input, or motion with no button down: the release was lost
		return nil, false
	}
	switch ev.Action {
	case tea.MouseActionMotion:
		dx, dy := ev.X-d.x0, ev.Y-d.y0
		if !d.moved {
			// A press becomes a drag once it has moved dragSlop cells, whichever row it is on
			// (Bob, 2026-11-27: "always need slop"): a one-cell slip across a row's edge stays
			// a click that cancels, as it did before drags. In a one-line list the next row
			// down is then two cells of travel away.
			if max(abs(dx), abs(dy)) < dragSlop {
				return nil, true // still the click's own jitter; the row stays armed
			}
			d.moved = true
			m.control = controlTarget{} // a drag is not a click
			m.lastClick = click{}
			m.Dirty = true
		}
		if over := m.dropAt(d.tile, ev.X, ev.Y); over != d.over {
			d.over = over
			m.Dirty = true
		}
		return nil, true
	case tea.MouseActionRelease:
		src, moved, shown := d.tile, d.moved, d.over
		*d = rowDrag{}
		if !moved {
			return nil, false
		}
		m.Dirty = true
		// The drop lands where the mark last showed. A list that changed under a pointer held
		// still (a window made or gone, a scroll, a resize) would otherwise drop on a row that
		// never showed one; then nothing is written.
		if now := m.dropAt(src, ev.X, ev.Y); now != shown {
			return nil, true
		}
		return m.dropRow(src, shown), true
	}
	return nil, false
}

// dropRow carries out a drop: it sets the window's @tw-parent in tmux (off the event
// loop, by exact ID) and, at once, in the map's own reading, so the sidebar shows the
// new tree before tmux answers. tmux is read again when the write is done
// (tileOpDone), which corrects the map if the write failed.
func (m *Model) dropRow(src *Tile, d dropTarget) tea.Cmd {
	var value string
	switch {
	case d.kind == dropOnto && !d.refused:
		if m.family().parentOf(src) == d.onto {
			return nil // already its parent
		}
		value = d.onto.ID
	case d.kind == dropFoot:
		if m.family().parentOf(src) == nil {
			return nil // already top-level
		}
		value = parentNone
	default:
		return nil // cancelled or refused: nothing written
	}
	args := setParentArgs(m.Context.Session+":"+src.ID, value)
	src.parent = value
	m.refreshStatuses()
	m.unfoldAbove(src) // the new parent's family opens, so the window shows where it went
	m.Dirty = true
	return func() tea.Msg { return tileOpDone{m.runTmux(args...)} }
}

// drawDropMark paints where a drag in progress would land: → on the target row (✗ when
// the drop would be refused) and, over the foot, a line saying so.
func (m *Model) drawDropMark(screen *uv.Buffer, rows []sidebarRow, lines, visible, limit int) {
	d := m.rowDrag
	if d.tile == nil || !d.moved {
		return
	}
	ok := uv.Style{Fg: colourOf("220"), Attrs: uv.AttrBold}
	no := uv.Style{Fg: colourOf("203"), Attrs: uv.AttrBold}
	switch d.over.kind {
	case dropOnto:
		for i := 0; i < visible && m.sidebar.scroll+i < len(rows); i++ {
			if rows[m.sidebar.scroll+i].tile != d.over.onto {
				continue
			}
			if y := 1 + i*lines; d.over.refused {
				putString(screen, 0, y, "✗", no, limit)
			} else {
				putString(screen, 0, y, "→", ok, limit)
			}
		}
	case dropFoot:
		y := 1 + min(len(rows)-m.sidebar.scroll, visible)*lines
		if y >= m.Height {
			return
		}
		for x := 0; x < limit; x++ {
			put(screen, x, y, " ", uv.Style{})
		}
		putString(screen, 0, y, "→ top level", ok, limit)
	}
}
