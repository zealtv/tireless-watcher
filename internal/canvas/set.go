package canvas

import "sort"

// The selection set (selection-set, Bob 2026-11-26/27). Selection stays one primary
// card, the one the keys, Focus and Bob's session follow (Model.Selected). Beside it
// there can be a set of other cards, kept by window ID, whose only use is to be moved
// together ("what map mode is all about"). Bob's four rules, in mouse.go:
//
//	Option + click    adds a card to the set (the primary stays); on a member, takes it out
//	drag a selected   the primary and every member move by the same distance, each
//	card (its title   one on its own (a parent never takes its children, decision 27);
//	bar, or with      the cards rise as one card does. An Option click is told from an
//	Option)           Option drag on the release (toggleSet)
//	plain click       on a card: single selection again (selectAndRaise empties the set)
//	click on empty    the set empties and the primary stays; with no set, selects nothing
//
// Keys that act on "the selection" (rename, kill, Space, Enter, c, the bell) take the
// primary only; Enter and a corner resize keep the set, Esc clears it first. Option is the modifier because Bob's probe (2026-11-27) showed it
// reaches the program in Ghostty inside tmux, where Shift never arrives.

// inSet says whether t is a member of the set (not the primary, never both).
func (m *Model) inSet(t *Tile) bool {
	return t != nil && m.set[t.ID] && t != m.selected() && !t.Layout.OffMap
}

// setMembers is the cards of the set, in discovery order. A member that has gone from
// the map or from tmux is not one.
func (m *Model) setMembers() []*Tile {
	var out []*Tile
	for _, t := range m.Tiles {
		if m.inSet(t) {
			out = append(out, t)
		}
	}
	return out
}

// clearSet empties the set, redrawing the cards that showed it.
func (m *Model) clearSet() {
	if len(m.set) == 0 {
		return
	}
	m.set = nil
	m.markAll()
}

// pruneSet forgets members that no longer exist (a read of tmux), and the whole set
// when the primary went: a set needs a primary.
func (m *Model) pruneSet() {
	if len(m.set) == 0 {
		return
	}
	if m.selected() == nil {
		m.clearSet()
		return
	}
	for id := range m.set {
		if t := m.tileByID(id); t == nil || t.Layout.OffMap {
			delete(m.set, id)
			m.markAll()
		}
	}
}

// toggleSet is the release of an Option click on a card (a drag with Option moves the
// selection instead): it joins the set, or leaves it when it is already a member. With
// no primary the card becomes the primary instead, as a plain click would make it. The
// primary itself stays as it is, and the click never raises a card nor tells tmux
// anything.
func (m *Model) toggleSet(t *Tile) {
	p := m.selected()
	switch {
	case p == nil:
		m.selectAndRaise(t)
	case t == p:
	case m.set[t.ID]:
		delete(m.set, t.ID)
		m.markAll()
	default:
		if m.set == nil {
			m.set = map[string]bool{}
		}
		m.set[t.ID] = true
		m.markAll()
	}
	m.lastClick = click{} // an Option click is never half of a double-click
}

// moved is one card of a group drag and where it stood when the drag began.
type moved struct {
	tile  *Tile
	start Point
}

// selectedGroup is what a drag of t moves along with it: the primary and the members,
// or nothing when t is outside them or there is no set. A set without a primary is no
// group (it cannot arise today: deselect and pruneSet end it, and tests hold both).
func (m *Model) selectedGroup(t *Tile) []moved {
	if m.selected() == nil || len(m.set) == 0 || (t != m.selected() && !m.inSet(t)) {
		return nil
	}
	var out []moved
	for _, o := range append([]*Tile{m.selected()}, m.setMembers()...) {
		out = append(out, moved{o, o.Layout.Geometry.Position})
	}
	return out
}

// raiseGroup puts the cards of a group drag above the rest, in the order they were drawn
// in, as a single drag raises its card (selectAndRaise). The selection and the set stay.
func (m *Model) raiseGroup(g []moved) {
	order := append([]moved(nil), g...)
	sort.SliceStable(order, func(i, j int) bool { return order[i].tile.Layout.Z < order[j].tile.Layout.Z })
	for _, o := range order {
		o.tile.Layout.Z = m.raiseZ()
	}
	m.markAll()
}
