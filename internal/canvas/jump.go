package canvas

// The jump keys b, a and u (jump-keys, Bob, 2026-11-28: "add those keys b a and u"; design
// note section 3, "One key set"). Each only moves the selection, so each may be a bare key:
//
//	b  back to the window selected before; again, back again, so two windows flip
//	a  the next window needing attention: wait, fail, bell, then done
//	u  the selected window's parent (@tw-parent, the tree the sidebar draws)
//
// They move the view as the other selection keys that jump do (pick): the card is centred,
// and Fill follows it (followFill).

// maxRecent bounds the memory b reads. It holds window IDs, so a window that has gone costs
// a few bytes until it ages out.
const maxRecent = 16

// rememberLeaving notes that the selection is about to leave cur for next (nil for none),
// so b can come back to it. selectAndRaise and deselect are the only two places the
// selection changes, so a key, a click, the sidebar and the palette all pass here.
func (m *Model) rememberLeaving(cur, next *Tile) {
	if next != nil {
		m.dropRecent(next.ID) // what is selected now is not "before"
	}
	if cur == nil || cur == next {
		return
	}
	m.dropRecent(cur.ID)
	m.recent = append(m.recent, cur.ID)
	if len(m.recent) > maxRecent {
		m.recent = m.recent[len(m.recent)-maxRecent:]
	}
}

func (m *Model) dropRecent(id string) {
	for i, r := range m.recent {
		if r == id {
			m.recent = append(m.recent[:i:i], m.recent[i+1:]...)
			return
		}
	}
}

// jumpBack selects the window selected before this one, the most recent still on the map.
// Selecting it puts the current one in its place, so the key flips between two. With
// nothing earlier it does nothing.
func (m *Model) jumpBack() {
	cur := m.selected()
	mapped := map[string]*Tile{}
	for _, t := range m.mappedTiles() {
		mapped[t.ID] = t
	}
	for i := len(m.recent) - 1; i >= 0; i-- {
		if t := mapped[m.recent[i]]; t != nil && t != cur {
			m.pick(t)
			return
		}
	}
}

// Ranks of the states a (attention) goes to, in its order.
const (
	attnNone = -1
	attnWait = iota - 1
	attnFail
	attnBell
	attnDone
)

// attentionRank says how pressing a window's state is for a: wait (a hook's, or an agent
// at a prompt), fail, a bell, then done; attnNone for any other. The order is the one Bob
// named for the key; it differs from Priority only in putting a bell above done. A window
// whose panes died, and a done that is only "watching" its workers, need nobody yet.
func attentionRank(s Status) int {
	switch {
	case s.Dead:
		return attnNone
	case s.Hook == KindWait || s.Agent == KindAgentWait:
		return attnWait
	case s.Hook == KindFail:
		return attnFail
	case s.Bell:
		return attnBell
	case (s.Hook == KindDone || s.Agent == KindAgentDone) && !s.Watching:
		return attnDone
	}
	return attnNone
}

// attnMark is where the last a left the selection: the window and the rank it was chosen at.
// Selecting a bell window acknowledges the bell, so a moment later the window has no state
// to rank by, and a walk by repeated presses would start over. While the selection stays
// on that window and it has no state of its own, the mark ranks it.
type attnMark struct {
	id   string
	rank int
}

// jumpAttention selects the next window needing attention. Windows go by rank, then in
// reading order within a rank, as one ring; the key goes to the first after the selection's
// place in it, so a window in the same state as the selection comes after it and repeated
// presses walk every one, wait first. From a selection with no state of its own it goes to
// the first of the ring. With no window needing attention, or only the selection, it does
// nothing.
func (m *Model) jumpAttention() {
	order := m.readingOrder()
	cur := m.selected()
	key := func(rank, pos int) int { return rank*len(order) + pos }
	rankOf := func(t *Tile) int {
		rank := attentionRank(t.Status)
		if rank == attnNone && t == cur && m.attn.id == t.ID {
			rank = m.attn.rank
		}
		return rank
	}
	curKey := -1 // the selection's place in the ring; before all of it when it has none
	for pos, t := range order {
		if t == cur && rankOf(t) != attnNone {
			curKey = key(rankOf(t), pos)
		}
	}
	var best, first *Tile
	bestKey, firstKey, bestRank, firstRank := 0, 0, 0, 0
	for pos, t := range order {
		rank := rankOf(t)
		if t == cur || rank == attnNone {
			continue
		}
		k := key(rank, pos)
		if first == nil || k < firstKey {
			first, firstKey, firstRank = t, k, rank
		}
		if k > curKey && (best == nil || k < bestKey) {
			best, bestKey, bestRank = t, k, rank
		}
	}
	if best == nil {
		best, bestRank = first, firstRank
	}
	if best == nil {
		return
	}
	m.pick(best)
	m.attn = attnMark{best.ID, bestRank}
}

// jumpParent selects the selected window's parent. A top-level window has none, and nothing
// happens.
func (m *Model) jumpParent() {
	cur := m.selected()
	if cur == nil {
		return
	}
	if p := m.family().parentOf(cur); p != nil {
		m.pick(p)
	}
}
