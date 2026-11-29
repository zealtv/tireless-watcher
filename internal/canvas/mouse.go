package canvas

import (
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Mouse gestures on the canvas.
//
// Cards are drawings, so every event is the map's own. Terminal row 0 is the top
// bar; the canvas starts at row 1, right of the sidebar when it shows (canvasRect,
// zoom.go). A press is routed by what it lands on, topmost card first (the order cards
// were drawn in):
//
//	sidebar divider       a drag sets the sidebar's width, saved on release (sidebar.go);
//	sidebar row           selects that window and Fills it; a second click Focuses it;
//	                      a press that moves drags it onto a row or the foot (sidebar_drag.go);
//	                      Option + click toggles it in the selection set instead (set.go)
//	top bar item          arms on left press, runs on matching left release
//	title bar             drag to move (a selected card moves the whole selection set); a click
//	                      selects; a quick second click enters tmux
//	card body             a click selects (a quick second click enters tmux); a drag pans
//	corner handle         drag to resize the card (the window is never touched); on a selected
//	                      card it leaves the primary and the set alone
//	border                selects and raises
//	empty canvas          drag to pan; a click selects nothing (with a set: empties it, the
//	                      primary stays)
//	Option + click        on a card: toggles it in the selection set, on release. Option + drag
//	                      on the primary or a member moves the whole selection; elsewhere it
//	                      pans. Option + right is tmux's own menu (set.go)
//	wheel                 zooms about the pointer, anywhere but the sidebar, a step a
//	                      notch; Shift + scroll zooms finely; a horizontal wheel pans
//	                      (not with Shift). Over the sidebar it scrolls the list.
//
// The middle button pans over empty canvas and cards.

type dragKind uint8

const (
	dragNone   dragKind = iota
	dragMove            // title bar
	dragResize          // corner handle
	dragPan             // empty canvas, or a card's body
)

const (
	// dragSlop is how far, in cells, the pointer may wander from the press before
	// a gesture counts as a drag. A double-click's jitter then moves nothing.
	dragSlop = 2
	// doubleClickGap is the longest pause between the two clicks of a double-click.
	doubleClickGap = 400 * time.Millisecond
	// A card's content never shrinks below this.
	minContentWidth, minContentHeight = 16, 4
)

type drag struct {
	kind         dragKind
	tile         *Tile
	x0, y0       int // terminal cell of the press
	lastX, lastY int // terminal cell of the latest event
	moved        bool
	button       tea.MouseButton
	startPos     Point
	startSize    Size // the card as drawn (capped at 400x160 cells), for the preview
	startRef     Size // the card's own size in world cells, which a resize grows from
	resizeDX     int  // the latest previewed drag distance, in screen cells
	resizeDY     int
	startView    FPoint
	alt          bool    // the press carried Option (Alt)
	altTile      *Tile   // a card pressed with Option: a click that moves nothing toggles it in the set (set.go)
	group        []moved // a title-bar drag of a selected card moves these together (set.go)
	// pending is a card pressed on its body: it pans if the pointer moves, and a
	// click that moves nothing selects it (and a second one enters tmux).
	pending *Tile
}

type click struct {
	tile *Tile
	x, y int
	at   time.Time
	row  bool // a click on a sidebar row (sidebar.go): it pairs only with another
}

// barZone is a clickable stretch of the top bar and the key it stands for.
type barZone struct {
	x0, x1 int // columns [x0, x1)
	key    string
}

type region uint8

const (
	onNothing region = iota
	onTitle
	onBorder
	onCorner
	onContent
)

type hit struct {
	tile   *Tile
	region region
}

func (m *Model) now() time.Time {
	if m.clock != nil {
		return m.clock()
	}
	return time.Now()
}

func (m *Model) raiseZ() uint64 { m.nextZ++; return m.nextZ }

// drawOrder is bottom to top.
func (m *Model) drawOrder() []*Tile {
	order := m.mappedTiles()
	sort.SliceStable(order, func(i, j int) bool { return order[i].Layout.Z < order[j].Layout.Z })
	return order
}

func (m *Model) index(t *Tile) int {
	for i, o := range m.Tiles {
		if o == t {
			return i
		}
	}
	return -1
}

// selectAndRaise makes t the selected tile and puts it on top. The same window
// becomes current in Bob's session, but that is queued: the card is selected and
// drawn first, and tmux hears of it in a command after the redraw (selectCmd), so a
// click never waits on tmux. A window that has gone meanwhile is no error: the map
// reads tmux again and the card goes.
func (m *Model) selectAndRaise(t *Tile) {
	m.rememberLeaving(m.selected(), t)
	if m.HostSession != "" {
		m.selectQueued = t.ID
	}
	if i := m.index(t); i >= 0 {
		m.Selected = i
	}
	t.NewSpot = false
	t.Layout.Z = m.raiseZ()
	m.set = nil      // a plain selection is a single one again (set.go)
	m.unfoldAbove(t) // picking a window, even the selected one again, shows its row
	m.markAll()
}

// deselect leaves no window selected: keys go nowhere and the whole canvas is free.
func (m *Model) deselect() {
	m.set = nil
	m.rememberLeaving(m.selected(), nil)
	if m.Selected >= 0 {
		m.Selected = -1
		m.viewing = viewState{} // a view with nothing selected has no card to stay on
		m.markAll()
	}
}

// hitTest finds what lies under a terminal cell, topmost tile first.
func (m *Model) hitTest(x, y int) hit {
	cx, cy := m.toCanvas(x, y)
	if cx < 0 || cy < 0 {
		return hit{}
	}
	order := m.drawOrder()
	for i := len(order) - 1; i >= 0; i-- {
		t := order[i]
		if !m.visible(t) {
			continue
		}
		f := t.frameSize()
		rx, ry := cx-t.at.X, cy-t.at.Y
		if rx < 0 || ry < 0 || rx >= f.Width || ry >= f.Height {
			continue
		}
		h := hit{tile: t, region: onBorder}
		switch {
		case t.asRect():
			// A status rectangle has no chrome to aim at: all of it grabs like a
			// title bar (drag to move, double-click to enter it).
			h.region = onTitle
		case rx == f.Width-1 && ry == f.Height-1, rx == f.Width-2 && ry == f.Height-1, rx == f.Width-1 && ry == f.Height-2:
			// The corner cell and the two border cells beside it, so the handle
			// is not a single-cell target.
			h.region = onCorner
		case ry == 1 && rx >= 1 && rx <= f.Width-2:
			h.region = onTitle
		case rx >= 1 && rx <= f.Width-2 && ry >= 2 && ry <= f.Height-2:
			h.region = onContent
		}
		return h
	}
	return hit{}
}

// controlTarget identifies an ordinary tool button independently of pane drags.
// Window identity stays stable if menu membership changes between press/release.
type controlTarget struct {
	key string
}

func (m *Model) controlAt(x, y int) controlTarget {
	if m.tmenu.open {
		return m.tmenuTarget(x, y)
	}
	if m.pal.open {
		return m.paletteTarget(x, y)
	}
	if r := m.foldAt(x, y); r != nil {
		return controlTarget{key: "fold:" + r.tile.ID}
	}
	if r := m.rowAt(x, y); r != nil {
		return controlTarget{key: "row:" + r.tile.ID}
	}
	if t := m.footTarget(x, y); t != "" {
		return controlTarget{key: "foot:" + t}
	}
	if y == 0 {
		for _, z := range m.bar {
			if x >= z.x0 && x < z.x1 {
				return controlTarget{key: "bar:" + z.key}
			}
		}
	}
	return controlTarget{}
}

func (m *Model) activateControl(c controlTarget) tea.Cmd {
	switch c.key {
	case "pal-close":
		m.closePalette()
	case "tmenu-close":
		m.closeTileMenu()
	case "tmenu:rename":
		return m.tmenuRun("rename")
	case "tmenu:kill":
		return m.tmenuRun("kill")
	case "tmenu:confirm":
		return m.tmenuRun("confirm")
	case "tmenu:cancel":
		return m.tmenuRun("cancel")
	default:
		if strings.HasPrefix(c.key, "foot:") {
			return m.activateFoot(strings.TrimPrefix(c.key, "foot:"))
		}
		if strings.HasPrefix(c.key, "pal:") {
			return m.activatePalette(strings.TrimPrefix(c.key, "pal:"))
		}
		if strings.HasPrefix(c.key, "fold:") {
			m.toggleFold(strings.TrimPrefix(c.key, "fold:"))
			return nil
		}
		if strings.HasPrefix(c.key, "row:") {
			if t := m.tileByID(strings.TrimPrefix(c.key, "row:")); t != nil {
				return m.rowClick(t)
			}
			return nil
		}
		if strings.HasPrefix(c.key, "bar:") {
			return m.barAction(strings.TrimPrefix(c.key, "bar:"))
		}
	}
	return nil
}

func (m *Model) mouse(ev tea.MouseEvent) tea.Cmd {
	if m.Away || m.Width == 0 {
		return nil // the map is not on screen
	}
	if ev.Action == tea.MouseActionPress && !ev.IsWheel() {
		// Every press counts, whatever it hits (a palette row, the help): tmux reads any
		// two within its double-click time as a double-click (enterAfterClick).
		m.prevPressAt, m.pressAt = m.pressAt, m.now()
	}
	if m.helpOpen {
		if ev.Action == tea.MouseActionPress && !ev.IsWheel() {
			m.endDrag()
			m.helpOpen, m.helpKeys, m.helpDismiss = false, false, true
			m.markAll()
		}
		return nil
	}
	if m.helpDismiss {
		switch ev.Action {
		case tea.MouseActionRelease:
			m.helpDismiss = false
			return nil
		case tea.MouseActionMotion:
			if ev.Button == tea.MouseButtonNone {
				m.helpDismiss = false
			}
			return nil
		case tea.MouseActionPress:
			if ev.IsWheel() {
				return nil
			}
			m.helpDismiss = false // a new click recovers a lost dismissing release
		}
	}
	if m.sidebarResizeEvent(ev) {
		return nil
	}
	if cmd, took := m.rowDragEvent(ev); took {
		return cmd
	}
	// New input or a wheel implies any previous control release was lost.
	if ev.Action == tea.MouseActionPress || ev.IsWheel() {
		m.control = controlTarget{}
	}
	if c := m.control; c.key != "" {
		switch ev.Action {
		case tea.MouseActionMotion:
			if ev.Button != tea.MouseButtonLeft || m.controlAt(ev.X, ev.Y) != c {
				m.control = controlTarget{}
			}
		case tea.MouseActionRelease:
			m.control = controlTarget{}
			if ev.Button == tea.MouseButtonLeft && m.controlAt(ev.X, ev.Y) == c {
				return m.activateControl(c)
			}
		}
		return nil
	}
	if m.tmenu.open {
		return m.tmenuMouse(ev)
	}
	if m.pal.open {
		return m.paletteMouse(ev)
	}
	if ev.IsWheel() {
		m.wheel(ev)
		return nil
	}
	switch ev.Action {
	case tea.MouseActionPress:
		// A new press while a drag is open means that drag's release was lost.
		m.endDrag()
		return m.press(ev)
	case tea.MouseActionMotion:
		m.motion(ev)
	case tea.MouseActionRelease:
		return m.release(ev)
	}
	return nil
}

// wheel navigates the canvas (wheelNav, zoom.go) wherever the pointer is, unless
// a drag is open or the pointer is on the bar.
func (m *Model) wheel(ev tea.MouseEvent) {
	if m.drag.kind != dragNone || ev.Y == 0 {
		return
	}
	if m.inSidebar(ev.X, ev.Y) {
		m.sidebarWheel(ev) // over the list the wheel scrolls it and never zooms
		return
	}
	m.wheelNav(ev)
}

func (m *Model) press(ev tea.MouseEvent) tea.Cmd {
	m.cancelEntry() // any new press ends a pending entry
	if ev.Y == 0 {
		return m.pressBar(ev)
	}
	if m.inSidebar(ev.X, ev.Y) {
		return m.sidebarPress(ev)
	}
	d := drag{x0: ev.X, y0: ev.Y, lastX: ev.X, lastY: ev.Y, button: ev.Button, alt: ev.Alt}
	h := m.hitTest(ev.X, ev.Y)
	t := h.tile
	pan := func() {
		d.kind, d.startView = dragPan, m.Viewport.Position
		m.drag = d
	}
	switch {
	case t != nil && ev.Alt && ev.Button == tea.MouseButtonLeft:
		// Option + click on any part of a card adds it to the selection set, or takes
		// it out (set.go), decided on the release so that a drag is not a click: an
		// Option drag on a selected card moves the whole selection, and anywhere else
		// it pans. Only the left button is ours: Option + right opens tmux's menu.
		d.altTile = t
		if g := m.selectedGroup(t); len(g) > 0 {
			d.kind, d.tile, d.group = dragMove, t, g
			d.startPos, d.startSize, d.startRef = t.Layout.Geometry.Position, t.content(), t.Layout.Geometry.Reference
			m.drag = d
		} else {
			pan()
		}
	case t == nil:
		// Empty canvas pans with the left or middle button; a left click that moves
		// nothing selects nothing (finishDrag).
		if ev.Button == tea.MouseButtonLeft || ev.Button == tea.MouseButtonMiddle {
			pan()
		}
	case ev.Button == tea.MouseButtonMiddle:
		pan()
	case ev.Button == tea.MouseButtonRight:
		// Only a card's title bar answers (tilemenu.go); elsewhere a right press
		// does nothing, as it always did.
		m.rightPress(ev, h)
	case h.region == onContent:
		// A card's body is canvas until the click completes: a drag pans, and a
		// click selects the card.
		if ev.Button == tea.MouseButtonLeft {
			d.pending = t
			pan()
		}
	case ev.Button == tea.MouseButtonLeft && h.region == onTitle && len(m.selectedGroup(t)) > 0:
		// A title bar of the primary or a member of the set: the press holds the
		// selection as it is, so a drag moves every selected card; a click that moves
		// nothing makes this card the single selection (finishDrag).
		d.kind, d.tile, d.group = dragMove, t, m.selectedGroup(t)
		d.startPos, d.startSize, d.startRef = t.Layout.Geometry.Position, t.content(), t.Layout.Geometry.Reference
		m.drag = d
	case ev.Button == tea.MouseButtonLeft:
		// Chrome selects the source window too, including far cards. The exception
		// is a corner of a selected card: it resizes that one card, raises it, and
		// leaves the primary and the set as they are (set.go).
		if h.region == onCorner && len(m.selectedGroup(t)) > 0 {
			t.Layout.Z = m.raiseZ()
			m.markAll()
		} else {
			m.selectAndRaise(t)
		}
		if m.Err != nil {
			return tea.Quit
		}
		d.tile, d.startPos, d.startSize, d.startRef = t, t.Layout.Geometry.Position, t.content(), t.Layout.Geometry.Reference
		switch h.region {
		case onTitle:
			d.kind = dragMove
			m.drag = d
		case onCorner:
			d.kind = dragResize
			m.drag = d
		}
	}
	return nil
}

func (m *Model) pressBar(ev tea.MouseEvent) tea.Cmd {
	if ev.Button != tea.MouseButtonLeft {
		return nil
	}
	m.control = m.controlAt(ev.X, ev.Y)
	return nil
}

// barAction runs a top-bar item: the action table's row for its key (actions.go).
func (m *Model) barAction(key string) tea.Cmd {
	if key == "sidebar" && m.Width < sidebarMinTerminal {
		// Too narrow for a sidebar to show: the button opens the palette, which holds what
		// the ≡ menu did, so it never looks dead (sidebar-flat review L3; the menu went
		// with palette-replaces-menu, and this is a reading for Bob).
		m.openPalette()
		return nil
	}
	return m.runAction(key)
}

func (m *Model) motion(ev tea.MouseEvent) {
	d := &m.drag
	if d.kind == dragNone {
		return
	}
	if ev.X == d.lastX && ev.Y == d.lastY {
		return
	}
	d.lastX, d.lastY = ev.X, ev.Y
	dx, dy := ev.X-d.x0, ev.Y-d.y0
	if !d.moved && max(abs(dx), abs(dy)) < dragSlop {
		return
	}
	first := !d.moved
	d.moved = true
	switch d.kind {
	case dragMove:
		z := m.zoom()
		if len(d.group) > 0 {
			// Every selected card by the same distance, each on its own: a parent
			// never takes its children along (decision 27). They rise as a single
			// dragged card does, when the drag begins.
			if first {
				m.raiseGroup(d.group)
			}
			for _, g := range d.group {
				g.tile.NewSpot = false
				g.tile.Layout.Geometry.Position = Point{g.start.X + roundi(float64(dx)/z), g.start.Y + roundi(float64(dy)/z)}
			}
			m.navigated()
			return
		}
		d.tile.NewSpot = false
		d.tile.Layout.Geometry.Position = Point{d.startPos.X + roundi(float64(dx)/z), d.startPos.Y + roundi(float64(dy)/z)}
		m.navigated()
	case dragResize:
		s := Size{max(minContentWidth, d.startSize.Width+dx), max(minContentHeight, d.startSize.Height+dy)}
		if s == d.tile.content() {
			return
		}
		d.tile.Preview = &s
		d.resizeDX, d.resizeDY = dx, dy
		d.tile.Dirty = true
		m.Dirty = true
	case dragPan:
		m.handMoved()
		z := m.zoom()
		m.Viewport.Position = FPoint{d.startView.X - float64(dx)/z, d.startView.Y - float64(dy)/z}
		m.navigated()
	}
}

func (m *Model) release(ev tea.MouseEvent) tea.Cmd {
	if m.drag.kind == dragNone {
		return nil
	}
	m.drag.lastX, m.drag.lastY = ev.X, ev.Y
	return m.finishDrag(ev, false)
}

// endDrag closes a drag whose release never arrived (a new press, a key, window
// blur, buttonless motion), at the last place the pointer was seen. Not a click.
func (m *Model) endDrag() {
	m.control = controlTarget{}
	m.cancelRowDrag() // a row drag whose release was lost writes nothing
	m.endSidebarResize()
	m.helpDismiss = false
	if m.drag.kind == dragNone {
		return
	}
	m.finishDrag(tea.MouseEvent{X: m.drag.lastX, Y: m.drag.lastY, Button: m.drag.button, Action: tea.MouseActionRelease}, true)
}

// finishDrag is the one place a gesture completes, by release or by recovery.
// Saving positions and sizes (map-membership-persistence) belongs here, not in
// the per-cell motion handler.
func (m *Model) finishDrag(ev tea.MouseEvent, lost bool) tea.Cmd {
	defer func() { _ = m.saveLayout() }()
	d := m.drag
	m.drag = drag{}
	t := d.tile
	switch d.kind {
	case dragMove:
		if d.moved {
			m.lastClick = click{}
		} else if d.altTile != nil {
			m.lastClick = click{}
			if !lost {
				m.toggleSet(d.altTile) // an Option click, not an Option drag
			}
		} else if !lost {
			if len(d.group) > 0 {
				// A plain click on a selected card: back to a single selection.
				m.selectAndRaise(t)
				if m.Err != nil {
					return tea.Quit
				}
			}
			return m.tileClick(t, d.x0, d.y0)
		}
	case dragResize:
		m.lastClick = click{}
		if t.Preview != nil {
			t.Preview = nil
			m.resize(t, d.startRef, d.resizeDX, d.resizeDY)
		}
	case dragPan:
		switch {
		case d.moved || lost:
			m.lastClick = click{}
		case d.altTile != nil:
			m.toggleSet(d.altTile) // an Option click on a card that was no part of the selection
		case d.pending != nil:
			// A click on a card's body selects it; a quick second one enters it.
			p := d.pending
			m.selectAndRaise(p)
			if m.Err != nil {
				return tea.Quit
			}
			return m.tileClick(p, d.x0, d.y0)
		case d.button == tea.MouseButtonLeft && d.alt:
			// An Option click that missed every card changes nothing: a slip must not
			// lose the set.
			m.lastClick = click{}
		case d.button == tea.MouseButtonLeft && len(m.set) > 0:
			// Clicking away from a set returns to the primary alone (set.go).
			m.clearSet()
			m.canvasClick(d.x0, d.y0)
		case d.button == tea.MouseButtonLeft:
			// A click on empty canvas selects nothing; two quick ones fit everything.
			m.deselect()
			m.canvasClick(d.x0, d.y0)
		default:
			m.lastClick = click{}
		}
	}
	return nil
}

// canvasClick records a click on empty canvas that panned nothing; the second of
// two quick ones fits every tile in view.
func (m *Model) canvasClick(x, y int) {
	now := m.now()
	if c := m.lastClick; c.tile == nil && !c.at.IsZero() && c.y == y && abs(c.x-x) <= dragSlop && now.Sub(c.at) <= doubleClickGap {
		m.lastClick = click{}
		m.fitAll()
		return
	}
	m.lastClick = click{x: x, y: y, at: now}
}

// tileClick records a title or body click that moved nothing and recognises the
// second click of a double-click. Anything that dragged cleared lastClick, so a
// drag can never be the first or second half of one.
func (m *Model) doubleClick(t *Tile, x, y int) bool {
	c := m.lastClick
	return c.tile == t && !c.at.IsZero() && c.y == y && abs(c.x-x) <= dragSlop && m.now().Sub(c.at) <= doubleClickGap
}

func (m *Model) tileClick(t *Tile, x, y int) tea.Cmd {
	if m.doubleClick(t, x, y) {
		m.lastClick = click{}
		return m.enterSoon(t)
	}
	m.lastClick = click{tile: t, x: x, y: y, at: m.now()}
	return nil
}

// resize applies a finished resize: the card's own size, and nothing else. The
// window keeps the size tmux gave it.
func (m *Model) resize(t *Tile, from Size, dx, dy int) {
	// A drag of dx, dy screen cells grows the card's own size (world cells) by that
	// distance over the zoom. It starts from the world size, not the drawn size: a
	// card is drawn at most 400x160 cells, so at 800 % the drawn size is smaller than
	// the world size times eight, and an outward drag used to shrink the card
	// (review L6).
	z := m.zoom()
	t.Layout.Geometry.Reference = Size{max(minContentWidth, from.Width+roundi(float64(dx)/z)), max(minContentHeight, from.Height+roundi(float64(dy)/z))}
	t.Dirty = true
	m.navigated()
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
