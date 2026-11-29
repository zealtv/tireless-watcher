package canvas

import (
	"math"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Zoom, pan and a card's own size are three separate things:
//
//   - a card's size is Geometry.Reference, in world cells, changed only by
//     resizing the card;
//   - zoom is Viewport.Zoom, a factor (1 = 100%) applied to every card's position
//     and Reference to get what is drawn. It is never applied to the previous
//     zoomed size, so zooming in and out cannot drift;
//   - pan is Viewport.Position, the world point at the canvas's top-left corner.
//
// None of them reaches a window: a card is only a drawing, so zooming and panning
// cost a redraw and nothing else (the live-tile build reflowed every window to
// its tile's size here, and Bob replaced it on 2026-11-22).
//
// Choices made 2026-11-22 (overview-cards), all in this file so they change in one place.
const (
	// A card whose displayed content falls below this, while zoomed out, is drawn
	// far: its name and status mark on a status rectangle. Mid needs room for the
	// pane boxes to carry a label: 20x6 fits two or three side-by-side panes at a
	// cell or two of text each, which is about the least a box can say; below it
	// the labels are unreadable. It applies only below 100%, so a small card at
	// 100% or more always shows its panes.
	minMidW, minMidH = 20, 6
	// A card whose displayed content reaches this is near. With the live near view
	// off it draws as mid (near-off-shows-mid, 2026-11-23); with it on, each pane box
	// shows its screen under one head line (live.go): a box needs 5 rows for that
	// (two border rows, a head line and two screen rows), and a window of two stacked
	// panes twice that, so 14 rows gives each of two stacked boxes room for it. 44
	// columns leave a box beside another about 20 cells for text. This is the one
	// cost gate: only live near cards are captured for drawing (snippet.go).
	// Unlike the mid cutoff it applies at every zoom, so a card drawn this large at
	// 100% or more is near.
	minNearW, minNearH = 44, 14
	// A displayed card never exceeds this, whatever the zoom: it bounds the cells
	// one card can cost to draw.
	maxDispW, maxDispH = 400, 160
	// Padding left around Fit (every card), in cells.
	padX, padY = 1, 0
	// Padding left around Fill (one card), in cells: "a cell or two" each side
	// (Bob, 2026-11-26), where the card's own border and title row already take
	// some of the room.
	fillPadX, fillPadY = 2, 1
	// Wheel damping: after a zoom step, further wheel events within this time are
	// dropped (a trackpad flick sends dozens).
	wheelCooldown = 80 * time.Millisecond
	// Axis lock: a wheel burst ends after this long with no wheel event, and the next
	// event starts a new one on its own axis. Bob's trackpad (probe, 2026-11-25) sends
	// an event every 15–35 ms within a gesture, with tail gaps up to about 130 ms;
	// gestures on different axes sat seconds apart. 200 ms clears the tails by half again.
	wheelBurstGap = 200 * time.Millisecond
	// Panning sideways by a horizontal wheel: cells per wheel event.
	wheelPanX = 4
	// Fine zoom (Shift + scroll): the zoom's factor per wheel event, in or out. A
	// trackpad sends a dozen events or so a gesture (Bob's, probed on 2026-11-25:
	// one every 15–35 ms), so a gesture moves about as far as a rung or two.
	fineZoomStep = 1.03
)

// zoomSteps is the ladder one wheel notch or +/- press climbs. Ratios run about
// 1.25 to 1.5, so a step is clearly visible.
var zoomSteps = []float64{0.10, 0.15, 0.20, 0.25, 0.33, 0.40, 0.50, 0.60, 0.75, 1, 1.25, 1.5, 2, 2.5, 3, 4, 6, 8}

var minZoom, maxZoom = zoomSteps[0], zoomSteps[len(zoomSteps)-1]

func (m *Model) zoom() float64 {
	if m.Viewport.Zoom <= 0 {
		return 1
	}
	return m.Viewport.Zoom
}

func roundi(f float64) int { return int(math.Floor(f + 0.5)) }

// scaled is a size in world cells shown at zoom z, never below one cell.
func scaled(n int, z float64) int { return max(1, int(math.Floor(float64(n)*z+1e-6))) }

// canvasRect is the part of the screen the cards are drawn on: its top-left cell on
// the screen and its size. It is the one place that measures the canvas: every
// zoom, fit, fill, reveal, visibility test, hit test and draw reads it (canvasSize,
// toCanvas, fromCanvas), so a sidebar can take columns from it here and nothing
// else changes (fill-fit-focus, 2026-11-26). The bar takes row 0, the sidebar (when
// it shows, sidebar.go) the columns on the left, and the canvas the rest.
func (m *Model) canvasRect() (x, y, w, h int) {
	sw := m.sidebarWidth()
	return sw, 1, max(1, m.Width-sw), max(1, m.Height-1)
}

// canvasSize is the canvas's width and height.
func (m *Model) canvasSize() (int, int) {
	_, _, w, h := m.canvasRect()
	return w, h
}

// toCanvas turns a screen cell into a canvas cell.
func (m *Model) toCanvas(x, y int) (int, int) {
	x0, y0, _, _ := m.canvasRect()
	return x - x0, y - y0
}

// fromCanvas turns a canvas cell into a screen cell.
func (m *Model) fromCanvas(x, y int) (int, int) {
	x0, y0, _, _ := m.canvasRect()
	return x + x0, y + y0
}

// relayout derives every tile's place on screen from the three separate things.
// It is cheap and runs after every event.
func (m *Model) relayout() {
	z, v := m.zoom(), m.Viewport.Position
	m.dropGoneFill()
	filled := m.filledTile()
	for _, t := range m.Tiles {
		ref, p := t.Layout.Geometry.Reference, t.Layout.Geometry.Position
		t.at = Point{roundi((float64(p.X) - v.X) * z), roundi((float64(p.Y) - v.Y) * z)}
		disp, far, rect := tileLayout(ref, z)
		near := !far && disp.Width >= minNearW && disp.Height >= minNearH
		// The filled card draws live whatever the toggle says (fill-fit-focus).
		liveOn := near && (m.live.on || t == filled)
		if far != t.far || near != t.near || liveOn != t.liveOn || disp != t.disp || rect != t.rectSize {
			t.far, t.near, t.liveOn, t.disp, t.rectSize = far, near, liveOn, disp, rect
			t.Dirty = true
		}
	}
}

// tileLayout supplies the actual fixed-chrome/rectangle bounds to both Fit
// and rendering, including the discontinuity where a card turns far.
func tileLayout(ref Size, z float64) (disp Size, far bool, rect Size) {
	disp = Size{min(maxDispW, scaled(ref.Width, z)), min(maxDispH, scaled(ref.Height, z))}
	far = z < 1 && (disp.Width < minMidW || disp.Height < minMidH)
	rect = Size{max(3, roundi(float64(ref.Width+2)*z)), max(2, roundi(float64(ref.Height+3)*z))}
	return
}

// navigated records that the view (or a card's place) changed, so the screen is
// composed again.
func (m *Model) navigated() { m.Dirty = true }

// stepZoom is the next ladder rung above (dir > 0) or below (dir < 0) z. From a
// zoom between rungs (after Fit) it goes to the nearest rung in that direction.
func stepZoom(z float64, dir int) float64 {
	if dir > 0 {
		for _, s := range zoomSteps {
			if s > z*1.001 {
				return s
			}
		}
		return maxZoom
	}
	for i := len(zoomSteps) - 1; i >= 0; i-- {
		if zoomSteps[i] < z/1.001 {
			return zoomSteps[i]
		}
	}
	return minZoom
}

// snapZoom puts z on a rung when it lies within stepZoom's tolerance of one, so a
// fine zoom never stops a hair under 100 %, where the readout says 100 % and +/-
// treat it as the rung but small cards still draw far (tileLayout's z < 1).
func snapZoom(z float64) float64 {
	for _, s := range zoomSteps {
		if z > s/1.001 && z < s*1.001 {
			return s
		}
	}
	return z
}

// zoomTo sets the zoom so the world point under canvas cell (px, py) stays there.
func (m *Model) zoomTo(nz float64, px, py float64) {
	m.handMoved()
	nz = math.Min(maxZoom, math.Max(minZoom, nz))
	z, v := m.zoom(), m.Viewport.Position
	if nz == z {
		return
	}
	wx, wy := v.X+px/z, v.Y+py/z
	m.Viewport.Zoom = nz
	m.Viewport.Position = FPoint{wx - px/nz, wy - py/nz}
	m.markAll()
	m.navigated()
}

// zoomStep climbs one rung about canvas cell (px, py).
func (m *Model) zoomStep(dir int, px, py float64) { m.zoomTo(stepZoom(m.zoom(), dir), px, py) }

// zoomCentre climbs one rung about the middle of the canvas (keys and buttons).
func (m *Model) zoomCentre(dir int) {
	w, h := m.canvasSize()
	m.zoomStep(dir, float64(w)/2, float64(h)/2)
}

// panBy moves the view by a drag or scroll of (dx, dy) screen cells.
func (m *Model) panBy(dx, dy float64) {
	m.handMoved()
	z := m.zoom()
	m.Viewport.Position = FPoint{m.Viewport.Position.X - dx/z, m.Viewport.Position.Y - dy/z}
	m.navigated()
}

// resetZoom returns to 100%, about the middle of the canvas.
func (m *Model) resetZoom() {
	w, h := m.canvasSize()
	m.zoomTo(1, float64(w)/2, float64(h)/2)
}

// fitAll shows every mapped card at the largest zoom that shows them all (Fit).
func (m *Model) fitAll() {
	m.fitTiles(m.mappedTiles(), padX, padY)
	m.viewing = viewState{mode: viewFit}
}

// fitTiles centres the view on tiles at the largest zoom that shows them all with
// padX columns and padY rows to spare each side. The zoom has no 100% cap, only the
// ladder's top (maxZoom) and the limit on a card's drawn size (maxDispW, maxDispH):
// Bob, 2026-11-26, "fit fits all windows to the screen", "fill centres one window
// with padding"; Space used to stop at 100% and look zoomed out.
func (m *Model) fitTiles(tiles []*Tile, padX, padY int) {
	if len(tiles) == 0 {
		return
	}
	x0, y0 := math.MaxInt, math.MaxInt
	for _, t := range tiles {
		x0, y0 = min(x0, t.Layout.Geometry.Position.X), min(y0, t.Layout.Geometry.Position.Y)
	}
	// Measure the frames at each candidate zoom instead of scaling chrome.
	// Rounded offsets and rectangle minimums must match relayout exactly.
	bounds := func(z float64) (w, h int) {
		for _, t := range tiles {
			disp, far, rect := tileLayout(t.Layout.Geometry.Reference, z)
			f := Size{disp.Width + 2, disp.Height + 3}
			if far {
				f = rect
			}
			p := t.Layout.Geometry.Position
			w = max(w, roundi(float64(p.X-x0)*z)+f.Width)
			h = max(h, roundi(float64(p.Y-y0)*z)+f.Height)
		}
		return
	}
	cw, ch := m.canvasSize()
	fits := func(z float64) bool { w, h := bounds(z); return w <= cw-2*padX && h <= ch-2*padY }
	z := maxZoom
	if !fits(z) {
		lo, hi := minZoom, maxZoom
		for i := 0; i < 60; i++ {
			mid := (lo + hi) / 2
			if fits(mid) {
				lo = mid
			} else {
				hi = mid
			}
		}
		z = lo
	}
	w, h := bounds(z)
	// Integer screen offsets keep centring from introducing another rounding cell.
	sx, sy := (cw-w)/2, (ch-h)/2
	m.Viewport.Zoom = z
	m.Viewport.Position = FPoint{float64(x0) - float64(sx)/z, float64(y0) - float64(sy)/z}
	m.markAll()
	m.navigated()
}

// wheelNav handles one wheel event, wherever the pointer is: no window has the
// wheel any more. Scrolling zooms at the pointer, one ladder rung a notch; Shift +
// scroll zooms at the pointer finely, fineZoomStep an event, between and across the
// rungs; a horizontal wheel pans sideways.
//
// Rung zoom is damped: further events within wheelCooldown of a step are dropped, so
// a trackpad flick does not race through the whole ladder. Fine zoom is not: each
// event is one small step, so a gesture's burst is what moves it. With Shift held a
// horizontal wheel does nothing: Bob's trackpad mixes sideways events, flagged Shift,
// into a Shift scroll (probe, 2026-11-25), and panning on them would jitter the zoom.
// Plain scroll and +/- climb the ladder from wherever a fine zoom left it (stepZoom).
//
// Each burst is locked to the axis of its first event (wheelAxisLock): Bob's trackpad
// mixes sideways strays into a vertical scroll and vertical strays into a sideways
// swipe (probe, 2026-11-25), which would drift a zoom sideways and jump a pan's zoom.
func (m *Model) wheelNav(ev tea.MouseEvent) {
	up := ev.Button == tea.MouseButtonWheelUp
	cx, cy := m.toCanvas(ev.X, ev.Y)
	px, py := float64(cx), float64(cy)
	sideways := ev.Button == tea.MouseButtonWheelLeft || ev.Button == tea.MouseButtonWheelRight
	if !m.wheelAxisLock(sideways) {
		return
	}
	switch {
	case sideways && ev.Shift:
	case sideways:
		d := wheelPanX
		if ev.Button == tea.MouseButtonWheelLeft {
			d = -d
		}
		m.panBy(float64(-d), 0)
	case ev.Shift:
		f := fineZoomStep
		if !up {
			f = 1 / f
		}
		m.zoomTo(snapZoom(m.zoom()*f), px, py)
	default:
		now := m.now()
		if now.Sub(m.stepAt) < wheelCooldown {
			return
		}
		m.stepAt = now
		dir := -1
		if up {
			dir = 1
		}
		m.zoomStep(dir, px, py)
	}
}

// wheelAxisLock reports whether a wheel event on the given axis belongs to the
// current burst's axis. An event more than wheelBurstGap after the previous wheel
// event starts a new burst on its own axis. Every event, kept or dropped, extends the
// burst, so strays inside a gesture never start one.
func (m *Model) wheelAxisLock(sideways bool) bool {
	now := m.now()
	if m.wheelAt.IsZero() || now.Sub(m.wheelAt) > wheelBurstGap {
		m.wheelSideways = sideways
	}
	m.wheelAt = now
	return sideways == m.wheelSideways
}
