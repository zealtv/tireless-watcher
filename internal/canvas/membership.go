package canvas

import (
	"fmt"
	"strings"
	"time"
)

func (m *Model) mappedTiles() []*Tile {
	var out []*Tile
	for _, t := range m.Tiles {
		if !t.Layout.OffMap {
			out = append(out, t)
		}
	}
	return out
}

func (m *Model) setMapped(id string, on bool) {
	t := m.tileByID(id)
	if t == nil || t.Layout.OffMap == !on {
		return
	}
	m.endDrag()
	t.Layout.OffMap = !on
	if !on && t == m.selected() {
		m.deselect()
	}
	m.markAll()
	m.relayout()
	_ = m.saveLayout()
}

// gridRowGap is the world rows left between rows of the first grid. A card's title
// bar and borders are three rows that do not scale with zoom, so the gap must be at
// least 3/zoom rows for rows not to overlap: 8 keeps them apart down to about 40%,
// which is where a card turns far (see minMidW).
const gridRowGap = 8

// cardSize is a new card's size in world cells: the grid's width, and the height
// that gives the card the shape of the map's own terminal. A window Bob enters
// fills his client, which is the size of the map's terminal, so a card of that
// shape leaves no wasted space under the pointer. Terminal cells are about twice
// as tall as wide, but card and terminal are both measured in cells, so a terminal
// of W x H cells and a card of w x h cells have the same shape when w/h = W/H. The
// height stays within the grid's row and above minMidH (the least a card can show
// at mid detail), so a very wide or tall terminal still gets a readable card.
//
// Before the map knows its terminal size (the model's Width and Height are 0), the
// card takes the shape of its window as tmux reported it (win), and the grid's own
// size when tmux reported none.
func (m *Model) cardSize(win Size) Size {
	if m.Width > 0 && m.Height > 0 {
		win = Size{m.Width, m.Height}
	}
	if win.Width <= 0 || win.Height <= 0 {
		return m.tileSize
	}
	h := roundi(float64(m.tileSize.Width) * float64(win.Height) / float64(win.Width))
	return Size{m.tileSize.Width, min(max(h, minMidH), max(m.tileSize.Height, minMidH))}
}

// place chooses a non-overlapping world-space spot. A parent is an observation
// of session activity, not a claim about process ancestry. Ambiguous births use
// the free-space lane and carry a visible "new" label until selected/moved.
func (m *Model) place(t *Tile, parent *Tile, initial bool) {
	t.Layout.Geometry.Reference = m.cardSize(t.Win)
	if initial {
		// The first arrangement is a grid whose rows are as tall as their tallest
		// card (cards follow their windows' shapes, so rows differ).
		slot := m.nextSlot
		m.nextSlot++
		col := slot % m.columns
		if col == 0 && slot > 0 {
			m.gridY += m.gridRowH + gridRowGap
			m.gridRowH = 0
		}
		m.gridRowH = max(m.gridRowH, t.Layout.Geometry.Reference.Height)
		t.Layout.Geometry.Position = Point{col*(m.tileSize.Width+4) + 1, m.gridY + 1}
	} else if parent != nil && !parent.Layout.OffMap && m.placement != "free" {
		t.Layout.Geometry.Position = besideSpot(parent, t, sideRight)
	} else {
		x := 1
		for _, o := range m.mappedTiles() {
			x = max(x, o.Layout.Geometry.Position.X+o.Layout.Geometry.Reference.Width+4)
		}
		t.Layout.Geometry.Position = Point{x, 1}
		t.NewSpot = true
	}
	m.clearOverlaps(t)
}

// placeSide is where a placed card goes from its origin's card (the names @tw-place and
// `place` use), and placeStep the way it moves on while that spot is taken.
type (
	placeSide string
	placeStep string
)

const (
	sideRight placeSide = "right-of"
	sideLeft  placeSide = "left-of"
	sideAbove placeSide = "above"
	sideBelow placeSide = "below"
	stepRight placeStep = "right"
	stepLeft  placeStep = "left"
	stepUp    placeStep = "up"
	stepDown  placeStep = "down"
)

func (s placeSide) known() bool {
	return s == sideRight || s == sideLeft || s == sideAbove || s == sideBelow
}
func (d placeStep) known() bool {
	return d == stepRight || d == stepLeft || d == stepUp || d == stepDown
}

// defaultStep: a card placed above or below steps right along the row, so workers
// line up under their orchestrator; one placed right or left steps down, as the map
// always has (Bob, 2026-11-28).
func (s placeSide) defaultStep() placeStep {
	if s == sideAbove || s == sideBelow {
		return stepRight
	}
	return stepDown
}

// besideSpot is the spot on side s of card o for t, 4 cells from it: level with o's
// top for right-of and left-of, level with its left edge for below and above. Left
// and above may land at negative world cells, which the layout keeps.
func besideSpot(o, t *Tile, s placeSide) Point {
	p, size := o.Layout.Geometry, t.Layout.Geometry.Reference
	switch s {
	case sideLeft:
		return Point{p.Position.X - size.Width - 4, p.Position.Y}
	case sideBelow:
		return Point{p.Position.X, p.Position.Y + p.Reference.Height + 4}
	case sideAbove:
		return Point{p.Position.X, p.Position.Y - size.Height - 4}
	}
	return Point{p.Position.X + p.Reference.Width + 4, p.Position.Y}
}

// placeBeside puts t on side s of o, then steps it d until it overlaps no card.
func (m *Model) placeBeside(t, o *Tile, s placeSide, d placeStep) {
	t.Layout.Geometry.Position = besideSpot(o, t, s)
	m.stepClear(t, d)
}

// clearOverlaps moves t down until it overlaps no other mapped card.
func (m *Model) clearOverlaps(t *Tile) { m.stepClear(t, stepDown) }

// stepClear moves t by its own size plus the gap, way d, until it overlaps no other
// mapped card.
func (m *Model) stepClear(t *Tile, d placeStep) {
	g := &t.Layout.Geometry
	for m.overlaps(t) {
		switch d {
		case stepRight:
			g.Position.X += g.Reference.Width + 4
		case stepLeft:
			g.Position.X -= g.Reference.Width + 4
		case stepUp:
			g.Position.Y -= g.Reference.Height + 4
		default:
			g.Position.Y += g.Reference.Height + 4
		}
	}
}
func (m *Model) overlaps(t *Tile) bool {
	a := t.Layout.Geometry
	for _, o := range m.mappedTiles() {
		if o == t {
			continue
		}
		b := o.Layout.Geometry
		if a.Position.X < b.Position.X+b.Reference.Width+4 && b.Position.X < a.Position.X+a.Reference.Width+4 && a.Position.Y < b.Position.Y+b.Reference.Height+4 && b.Position.Y < a.Position.Y+a.Reference.Height+4 {
			return true
		}
	}
	return false
}

// mappedTile is the card for window id when it exists and sits on the map.
func (m *Model) mappedTile(id string) *Tile {
	if t := m.tileByID(id); t != nil && !t.Layout.OffMap {
		return t
	}
	return nil
}

// originTile is the mapped card that w's @tw-origin option names, or nil when it
// names none (no tag, not a window ID, w itself, a window off the map).
func (m *Model) originTile(w window) *Tile {
	return m.originOf(w.ID, w.Origin)
}

// originOf is originTile for a window ID and the @tw-origin value it carries.
func (m *Model) originOf(self, origin string) *Tile {
	if o := strings.TrimSpace(origin); o != self && id(o, '@') {
		return m.mappedTile(o)
	}
	return nil
}

// parentFor names the card a new window w appears beside, or nil for the free
// lane. It reads four observations, strongest first:
//
//  1. The window's @tw-origin option names a window ID: whoever made the window
//     said where it came from. This holds however many windows appeared at once.
//  2. The window sits mid-list: `new-window -a -t X` inserts right after X, so the
//     window just before it by index is where it came from. A plain new-window
//     appends, so the last window by index never reads as inserted.
//  3. tmux's last flag: for a newly selected window it names the former active
//     window (prefix-c, or new-window without -d).
//  4. The session's active window as of the previous reading, which the map keeps
//     in step with Bob's selection.
//
// Rules 2 to 4 are guesses from session activity, not claims about process
// ancestry, and give up when several windows appeared in one reading (births != 1).
func (m *Model) parentFor(w window, windows []window, births int) *Tile {
	if t := m.originTile(w); t != nil {
		return t
	}
	if births != 1 {
		return nil
	}
	before, last := "", true // the window just before w by index; whether w ends the list
	prev := -1 << 31
	for _, o := range windows {
		if o.ID == w.ID {
			continue
		}
		if o.Index > w.Index {
			last = false
		} else if o.Index > prev {
			prev, before = o.Index, o.ID
		}
	}
	if !last && before != "" {
		if t := m.mappedTile(before); t != nil {
			return t
		}
	}
	for _, o := range windows {
		if o.ID != w.ID && (w.Active && o.Last || !w.Active && o.Active) {
			if t := m.mappedTile(o.ID); t != nil {
				return t
			}
		}
	}
	if m.activeWindow != "" {
		return m.mappedTile(m.activeWindow)
	}
	return nil
}

// lateTagWindow is how long after its first reading a card still takes a
// @tw-origin that its window gains later. A script that creates a window and then
// tags it in a second command can lose to a reading in between; the map reads once
// a second, so three seconds covers a few readings.
const lateTagWindow = 3 * time.Second

// replaceLate moves a card that the map placed itself, or restored from its saved
// layout, less than lateTagWindow ago, to the right of the window its @tw-origin
// names, when the window gained that tag (or changed it) after the card was placed,
// and Bob has not moved or resized the card since: its geometry still equals what
// placement gave it. It
// happens at most once per card, and reports whether the card moved.
func (m *Model) replaceLate(t *Tile, w window, now time.Time) bool {
	if t.born.IsZero() {
		return false
	}
	if now.Sub(t.born) >= lateTagWindow || t.Layout.Geometry != t.placed {
		t.born = time.Time{} // too old, or Bob took it over: the card keeps its place
		return false
	}
	o := strings.TrimSpace(w.Origin)
	if o == t.tagged || o == t.ID || !id(o, '@') {
		return false
	}
	parent := m.mappedTile(o)
	if parent == nil || m.placement == "free" {
		return false
	}
	t.NewSpot = false
	m.place(t, parent, false)
	t.born = time.Time{}
	t.Dirty = true
	m.Dirty = true
	return true
}

func (m *Model) layoutNotice() string {
	if m.layout == nil {
		return ""
	}
	if m.layout.saveWarning != "" {
		return m.layout.saveWarning
	}
	if m.layout.warning != "" {
		return fmt.Sprintf("Layout: %s", m.layout.warning)
	}
	return ""
}

func (m *Model) tileByID(id string) *Tile {
	for _, t := range m.Tiles {
		if t.ID == id {
			return t
		}
	}
	return nil
}
