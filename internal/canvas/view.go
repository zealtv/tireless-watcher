package canvas

// The three views (fill-fit-focus, built 2026-11-26, Bob's names):
//
//   - Fill (Space): the selected card centred, as large as fits with a cell or two
//     of padding and no 100% cap. The filled card draws live, its real screen as
//     the live near view does, even with that toggle off: at 300% a 54x16 card
//     shows about 162x48 cells and the unlit near view would leave them empty
//     (Bob, 2026-11-26, decision 15).
//   - Fit (f, the bar's Fit): every mapped card, as large as shows them all.
//   - Focus (Enter, double-click, the bar's Focus): the window itself, natively in
//     tmux. It leaves the map, so it has no state here.
//
// Views stick until Bob moves by hand (decision 16). In Fill, choosing another
// window by key fills that one; any manual pan or zoom drops back to the free map
// (handMoved); Space again puts the camera back where it was before Fill, so Space
// works as a peek. The camera's place is never kept: it is the Viewport, and every
// view is only a way of setting it.

type viewMode uint8

const (
	viewFree viewMode = iota // the camera is wherever Bob left it
	viewFit                  // every card fits (the bar lights Fit)
	viewFill                 // one card fills the canvas (the bar lights Fill)
)

// viewState is which view is on and, for Fill, what it came from.
type viewState struct {
	mode viewMode
	tile *Tile // the filled card (viewFill)
	// before is the camera, and beforeMode the view, that Space returns to.
	before     Viewport
	beforeMode viewMode
}

// filledTile is the card Fill is showing, or nil when Fill is off or its card has
// gone from the map.
func (m *Model) filledTile() *Tile {
	if m.viewing.mode != viewFill {
		return nil
	}
	if m.viewing.tile == nil || m.index(m.viewing.tile) < 0 || m.viewing.tile.Layout.OffMap {
		return nil
	}
	return m.viewing.tile
}

// dropGoneFill ends Fill when its card has left the map (relayout runs it).
func (m *Model) dropGoneFill() {
	if m.viewing.mode == viewFill && m.filledTile() == nil {
		m.viewing = viewState{}
	}
}

// handMoved records a manual pan or zoom: Fit and Fill end and the free map stays
// as it is. The fits themselves set the camera directly and never call it.
func (m *Model) handMoved() {
	if m.viewing.mode == viewFree {
		return
	}
	m.viewing = viewState{}
	m.markAll()
}

// fill frames t: centred, as large as fits, with fillPadX and fillPadY to spare.
// The view Space returns to is the one before Fill began; a card filled in turn
// by the keys keeps it.
func (m *Model) fill(t *Tile) {
	if m.viewing.mode != viewFill {
		m.viewing = viewState{before: m.Viewport, beforeMode: m.viewing.mode}
	}
	m.viewing.mode, m.viewing.tile = viewFill, t
	m.fitTiles([]*Tile{t}, fillPadX, fillPadY)
}

// toggleFill is Space: fill the selected card, or, in Fill, go back to the camera
// from before it. With nothing selected it does nothing.
func (m *Model) toggleFill() {
	if m.viewing.mode == viewFill {
		if m.viewing.beforeMode == viewFit {
			// Every card, fitted again: the canvas may have changed width since Fill began
			// (the sidebar), and a camera fitted for the old one would show Fit lit over
			// cards that no longer fit.
			m.fitAll()
			return
		}
		m.Viewport = m.viewing.before
		m.viewing = viewState{mode: m.viewing.beforeMode}
		m.markAll()
		m.navigated()
		return
	}
	if t := m.selected(); t != nil {
		m.fill(t)
	}
}

// remakeView makes a lit Fit or Fill again, for a canvas that has changed size (a
// resize; the sidebar's toggle does the same by its own route). A free camera stays.
func (m *Model) remakeView() {
	switch {
	case m.viewing.mode == viewFit:
		m.fitAll()
	case m.viewing.mode == viewFill && m.filledTile() != nil:
		m.fill(m.viewing.tile)
	}
}

// fitUnlessStill ends Fit when a key selection moved the camera (Fit's cards are no
// longer all on screen as it fitted them). Fill follows the selection instead.
func (m *Model) fitUnlessStill(before Viewport) {
	if m.viewing.mode == viewFit && m.Viewport != before {
		m.viewing = viewState{}
		m.markAll()
	}
}

// followFill keeps Fill on the selection: after a key chose another window, fill it.
func (m *Model) followFill(t *Tile) {
	if m.viewing.mode == viewFill && t != m.viewing.tile {
		m.fill(t)
	}
}
