package canvas

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// mouseModel (mouse_test.go) has a 100x30 terminal, so the canvas is 100x29.

func send(m *Model, e tea.MouseEvent) { m.Update(tea.MouseMsg(e)) }

func wheel(m *Model, b tea.MouseButton, x, y int, alt, shift bool) {
	send(m, tea.MouseEvent{X: x, Y: y, Button: b, Action: tea.MouseActionPress, Alt: alt, Shift: shift})
}

// A flick needs time between notches, so advance the test clock past the damping.
func later(now *time.Time, d time.Duration) { *now = now.Add(d) }

func TestZoomNeverCompounds(t *testing.T) {
	m, _ := mouseModel()
	before := make([]Size, len(m.Tiles))
	for i, tl := range m.Tiles {
		before[i] = tl.frameSize()
	}
	refs := []Size{m.Tiles[0].Layout.Geometry.Reference, m.Tiles[1].Layout.Geometry.Reference, m.Tiles[2].Layout.Geometry.Reference}
	for i := 0; i < 6; i++ {
		m.zoomCentre(1)
	}
	if m.zoom() <= 1 {
		t.Fatalf("zoom in did nothing: %v", m.zoom())
	}
	for i := 0; i < 6; i++ {
		m.zoomCentre(-1)
	}
	m.relayout()
	if m.zoom() != 1 {
		t.Fatalf("six steps in and six out left zoom at %v", m.zoom())
	}
	for i, tl := range m.Tiles {
		if tl.frameSize() != before[i] || tl.Layout.Geometry.Reference != refs[i] {
			t.Errorf("tile %d drifted: frame %v ref %v, was %v / %v", i, tl.frameSize(), tl.Layout.Geometry.Reference, before[i], refs[i])
		}
	}
	// 100 round trips through every rung still land on 100% and on the same sizes.
	for i := 0; i < 100; i++ {
		m.zoomCentre(-1)
		m.zoomCentre(-1)
		m.zoomCentre(1)
		m.zoomCentre(1)
	}
	m.relayout()
	if m.zoom() != 1 || m.Tiles[0].Layout.Geometry.Reference != refs[0] || m.Tiles[0].disp != refs[0] {
		t.Fatalf("repeated zooming drifted: zoom %v ref %v disp %v", m.zoom(), m.Tiles[0].Layout.Geometry.Reference, m.Tiles[0].disp)
	}
}

func TestZoomKeepsThePointUnderThePointer(t *testing.T) {
	m, _ := mouseModel()
	for _, p := range [][2]float64{{10, 5}, {50, 20}, {90, 3}} {
		z0 := m.zoom()
		wx, wy := m.Viewport.Position.X+p[0]/z0, m.Viewport.Position.Y+p[1]/z0
		m.zoomStep(1, p[0], p[1])
		z1 := m.zoom()
		if gx, gy := m.Viewport.Position.X+p[0]/z1, m.Viewport.Position.Y+p[1]/z1; math.Abs(gx-wx) > 1e-9 || math.Abs(gy-wy) > 1e-9 {
			t.Errorf("zoom %v->%v about %v moved the world point (%v,%v) to (%v,%v)", z0, z1, p, wx, wy, gx, gy)
		}
	}
	// and the pointer itself: a wheel notch at a cell keeps that cell's content there
	m, now := mouseModel()
	later(now, time.Second)
	before := m.hitTest(25, 6)
	wheel(m, tea.MouseButtonWheelUp, 25, 6, false, false)
	if m.zoom() <= 1 {
		t.Fatalf("plain scroll up did not zoom in: %v", m.zoom())
	}
	if after := m.hitTest(25, 6); after.tile != before.tile {
		t.Errorf("the tile under the pointer changed from %v to %v", tid(before.tile), tid(after.tile))
	}
}

func TestPlainScrollZoomsAndIsDamped(t *testing.T) {
	m, now := mouseModel()
	wheel(m, tea.MouseButtonWheelUp, 40, 10, false, false)
	z1 := m.zoom()
	if z1 != 1.25 {
		t.Fatalf("one notch from 100%% should reach 125%%, got %v", z1)
	}
	// A flick: 30 events within the cooldown count once.
	for i := 0; i < 30; i++ {
		later(now, time.Millisecond)
		wheel(m, tea.MouseButtonWheelUp, 40, 10, false, false)
	}
	if m.zoom() != z1 {
		t.Fatalf("events inside the cooldown zoomed again: %v", m.zoom())
	}
	later(now, wheelCooldown)
	wheel(m, tea.MouseButtonWheelUp, 40, 10, false, false)
	if m.zoom() != 1.5 {
		t.Fatalf("next notch after the cooldown: %v", m.zoom())
	}
	later(now, time.Second)
	wheel(m, tea.MouseButtonWheelDown, 40, 10, false, false)
	if m.zoom() != 1.25 {
		t.Fatalf("scroll down should step back: %v", m.zoom())
	}
}

func zoneOf(t *testing.T, m *Model, key string) int {
	t.Helper()
	for _, z := range m.bar {
		if z.key == key {
			return z.x0
		}
	}
	t.Fatalf("no bar item for %q (have %v)", key, m.bar)
	return 0
}

func TestPanFollowsHandAtAnyZoom(t *testing.T) {
	m, _ := mouseModel()
	m.zoomTo(2, 0, 0)
	m.Viewport.Position = FPoint{}
	press(m, 99, 28)
	motion(m, 89, 28)
	release(m, 89, 28)
	if m.Viewport.Position.X != 5 {
		t.Errorf("a 10-cell drag at 200%% should move the view 5 world cells: %v", m.Viewport.Position)
	}
}

func TestDoubleClickOnEmptyCanvasFitsAll(t *testing.T) {
	m, now := mouseModel()
	m.zoomTo(2, 0, 0)
	// Double-click on empty canvas fits all (past 100% where the cards are few).
	later(now, time.Second)
	m.relayout()
	if h := m.hitTest(0, 28); h.tile != nil {
		t.Fatalf("setup: (0,28) is not empty: %v", tid(h.tile))
	}
	press(m, 0, 28)
	release(m, 0, 28)
	later(now, 100*time.Millisecond)
	press(m, 0, 28)
	release(m, 0, 28)
	if m.zoom() == 2 {
		t.Fatalf("fit all left the zoom at 200%%")
	}
	m.relayout()
	for _, tl := range m.Tiles {
		if !m.visible(tl) {
			t.Errorf("fit all left %s off-screen at %v", tl.ID, tl.at)
		}
	}
	// A slow second click is not a double-click.
	m, now = mouseModel()
	m.zoomTo(2, 0, 0)
	press(m, 0, 28)
	release(m, 0, 28)
	later(now, time.Second)
	press(m, 0, 28)
	release(m, 0, 28)
	if m.zoom() != 2 {
		t.Errorf("two slow clicks fitted: %v", m.zoom())
	}
}

func TestZoomIsClampedToTheLadder(t *testing.T) {
	m, _ := mouseModel()
	for i := 0; i < 40; i++ {
		m.zoomCentre(1)
	}
	if m.zoom() != maxZoom {
		t.Errorf("max: %v", m.zoom())
	}
	for i := 0; i < 40; i++ {
		m.zoomCentre(-1)
	}
	if m.zoom() != minZoom {
		t.Errorf("min: %v", m.zoom())
	}
	// From a zoom between rungs, a step goes to the next rung in that direction.
	if stepZoom(1.7, 1) != 2 || stepZoom(1.7, -1) != 1.5 {
		t.Errorf("between rungs: up %v down %v", stepZoom(1.7, 1), stepZoom(1.7, -1))
	}
}

func TestTilesBelowTheMinimumBecomeStatusRectangles(t *testing.T) {
	m, _ := mouseModel()
	a := m.Tiles[0] // 30x8
	m.Tiles[0].Status = Status{Bell: true}
	m.zoomTo(0.75, 0, 0)
	m.relayout()
	if a.far {
		t.Fatalf("A (30x8) at 75%% shows %v (>= %dx%d) and should stay mid", a.disp, minMidW, minMidH)
	}
	if !m.Tiles[2].far {
		t.Fatalf("C (20x6) at 75%% shows %v and should be a rectangle", m.Tiles[2].disp)
	}
	m.zoomTo(0.25, 0, 0)
	m.relayout()
	for _, tl := range m.Tiles {
		if !tl.far {
			t.Fatalf("%s at 25%% (%v) should be a rectangle", tl.ID, tl.disp)
		}
	}
	m.compose()
	// The rectangle carries the label and the status colour.
	text := ansi.Strip(m.view)
	if !strings.Contains(text, "@1") {
		t.Errorf("rectangle lacks its window ID:\n%s", text)
	}
	if got := chromeFor(a.Status, false, false); got.Fill == nil {
		t.Skip("no colour in this profile")
	}
	cell := a.Cache.CellAt(1, 1)
	if cell == nil || cell.Style.Bg == nil {
		t.Fatalf("rectangle body has no status colour: %v", cell)
	}
	if want := chromeFor(a.Status, false, false).Fill; !sameColour(cell.Style.Bg, want) {
		t.Errorf("rectangle colour %v, status colour %v", cell.Style.Bg, want)
	}
	// Back at 100% the card shows its panes again at its reference size.
	m.resetZoom()
	m.relayout()
	if a.far || a.disp != a.Layout.Geometry.Reference {
		t.Errorf("at 100%%: far %v disp %v ref %v", a.far, a.disp, a.Layout.Geometry.Reference)
	}
	// A small tile at 100% or more is never far by the minimum.
	m.Tiles[2].Layout.Geometry.Reference = Size{minContentWidth, minContentHeight}
	m.relayout()
	if m.Tiles[2].far {
		t.Error("a 16x4 tile far at 100%")
	}
}

func TestDoubleClickOnARectangleEntersIt(t *testing.T) {
	m, now := mouseModel()
	m.zoomTo(0.25, 0, 0)
	m.Viewport.Position = FPoint{}
	m.relayout()
	b := m.Tiles[1]
	var entered *Tile
	m.onEnter = func(t *Tile) { entered = t }
	before := m.Viewport
	x, y := b.at.X+1, 1+b.at.Y+1
	if h := m.hitTest(x, y); h.tile != b || h.region != onTitle {
		t.Fatalf("rectangle hit: %v %v", tid(h.tile), h.region)
	}
	press(m, x, y)
	release(m, x, y)
	later(now, 100*time.Millisecond)
	press(m, x, y)
	release(m, x, y)
	if entered != b || m.Viewport != before {
		t.Errorf("double-click did not enter rectangle with camera intact: entered %v view %v", tid(entered), m.Viewport)
	}
}

func TestMoveAndResizeUndoTheZoom(t *testing.T) {
	m, _ := mouseModel()
	m.zoomTo(2, 0, 0)
	m.Viewport.Position = FPoint{}
	m.relayout()
	a := m.Tiles[0] // world (2,1), 30x8 -> at (4,2), content 60x16
	if a.at != (Point{4, 2}) || a.disp != (Size{60, 16}) {
		t.Fatalf("layout at 200%%: at %v disp %v", a.at, a.disp)
	}
	tx, ty := a.at.X+3, 1+a.at.Y+1 // title bar
	press(m, tx, ty)
	motion(m, tx+10, ty+4)
	release(m, tx+10, ty+4)
	if a.Layout.Geometry.Position != (Point{2 + 5, 1 + 2}) {
		t.Errorf("a 10x4 cell drag at 200%% should move the tile 5x2 world cells: %v", a.Layout.Geometry.Position)
	}
	m.relayout()
	f := a.frameSize()
	cx, cy := a.at.X+f.Width-1, 1+a.at.Y+f.Height-1
	press(m, cx, cy)
	motion(m, cx+10, cy+4)
	release(m, cx+10, cy+4)
	if a.Layout.Geometry.Reference != (Size{35, 10}) {
		t.Errorf("a 10x4 drag at 200%% should grow the reference size by 5x2: %v", a.Layout.Geometry.Reference)
	}
	if m.zoom() != 2 {
		t.Errorf("resizing a tile changed the zoom: %v", m.zoom())
	}
}

// The marks are single code points drawn two cells wide; a title bar must never
// leave half of one at its right edge, or an orphan continuation cell.
func TestTitleMarksClipCleanly(t *testing.T) {
	for _, asciiOn := range []bool{false, true} {
		asciiMarks = asciiOn
		for _, st := range []Status{{Dead: true}, {Bell: true}, {Hook: KindWait, HookText: "run tests?", AgeMinutes: 4}, {Hook: KindWork}, {Hook: KindDone}, {Hook: KindFail, HookText: "界界界界界界"}} {
			for w := 1; w <= 60; w++ {
				tile := &Tile{ID: "@9", Name: "界 name 🪡", Status: st, Layout: TileLayout{Geometry: Geometry{Reference: Size{w, 4}}}}
				tile.cache(false, false)
				if tile.Cache.Width() != w+2 {
					t.Fatalf("width %d: cache is %d wide", w, tile.Cache.Width())
				}
				for x := 0; x < tile.Cache.Width(); x++ {
					c := tile.Cache.CellAt(x, 1)
					if c == nil {
						continue
					}
					switch {
					case c.Width == 2 && (x+1 >= tile.Cache.Width()-1 || tile.Cache.CellAt(x+1, 1).Width != 0):
						t.Fatalf("ascii %v width %d status %+v: wide glyph %q at %d straddles the edge", asciiOn, w, st, c.Content, x)
					case c.Width == 0 && x > 0 && tile.Cache.CellAt(x-1, 1).Width != 2:
						t.Fatalf("ascii %v width %d status %+v: orphan continuation at %d", asciiOn, w, st, x)
					}
				}
				if ansi.StringWidth(rowOf(tile, 1)) > w+2 {
					t.Fatalf("width %d: title row is %d cells", w, ansi.StringWidth(rowOf(tile, 1)))
				}
			}
		}
	}
	asciiMarks = false
	// Every mark is one code point with default emoji presentation, two cells wide.
	for k, m := range Marks {
		if r := []rune(m.Emoji); len(r) != 1 || ansi.StringWidth(m.Emoji) != 2 {
			t.Errorf("%v: %q is %d code points, %d cells", k, m.Emoji, len(r), ansi.StringWidth(m.Emoji))
		}
		if len([]rune(m.ASCII)) != 1 || ansi.StringWidth(m.ASCII) != 1 || m.ASCII == m.Emoji {
			t.Errorf("%v: bad ASCII stand-in %q", k, m.ASCII)
		}
	}
	for _, k := range []Kind{KindActive, KindSilent, KindNone} {
		if markFor(k) != "" {
			t.Errorf("%v must have no mark", k)
		}
	}
}

func TestStatusRectangleLayout(t *testing.T) {
	row := func(tile *Tile, y int) string {
		var b strings.Builder
		for x := 0; x < tile.Cache.Width(); x++ {
			if c := tile.Cache.CellAt(x, y); c != nil {
				b.WriteString(c.Content)
			}
		}
		return b.String()
	}
	for _, name := range []string{"short", "a very long window name that cannot possibly fit in the rectangle"} {
		for _, w := range []int{6, 10, 14, 18, 24, 40} {
			tile := &Tile{ID: "@7", Name: name, Status: Status{Bell: true}, far: true, rectSize: Size{w, 5}}
			tile.cacheRect(false)
			top := row(tile, 0)
			if ansi.StringWidth(top) > w {
				t.Errorf("w %d: top row is %d cells wide: %q", w, ansi.StringWidth(top), top)
			}
			for y := 1; y < 5; y++ {
				if strings.ContainsAny(row(tile, y), "@🔔") || strings.Contains(row(tile, y), "…") {
					t.Errorf("w %d: text wrapped onto row %d: %q", w, y, row(tile, y))
				}
			}
			if w >= 14 {
				if !strings.Contains(top, "@7") || !strings.Contains(strings.TrimRight(top, " "), "🔔") {
					t.Errorf("w %d: title or mark missing: %q", w, top)
				}
				if trimmed := strings.TrimRight(top, " "); !strings.HasSuffix(trimmed, "🔔") && !strings.HasSuffix(trimmed, "🔔 ") {
					t.Errorf("w %d: the mark is not at the right end of the row: %q", w, top)
				}
			}
			if len(name) > 30 && w <= 24 && w >= 14 && !strings.Contains(top, "…") {
				t.Errorf("w %d: a long name was not truncated with an ellipsis: %q", w, top)
			}
			// The last column and last row are empty, the title row is a darker shade.
			if c := tile.Cache.CellAt(w-1, 2); c == nil || c.Style.Bg != nil {
				t.Errorf("w %d: no gap column: %+v", w, c)
			}
			if c := tile.Cache.CellAt(1, 4); c == nil || c.Style.Bg != nil {
				t.Errorf("w %d: no gap row: %+v", w, c)
			}
			if sameColour(tile.Cache.CellAt(1, 0).Style.Bg, tile.Cache.CellAt(1, 2).Style.Bg) {
				t.Errorf("w %d: the title row is not a darker shade", w)
			}
		}
	}
	// Two neighbours of the same colour, side by side, are not one block.
	a := &Tile{ID: "@1", Name: "one", far: true, rectSize: Size{12, 4}}
	b := &Tile{ID: "@2", Name: "two", far: true, rectSize: Size{12, 4}}
	a.cacheRect(false)
	b.cacheRect(false)
	var screen uv.Buffer
	screen.Resize(24, 4)
	blit(&screen, &a.Cache, 0, 0, 0, 0, 24, 4)
	blit(&screen, &b.Cache, 12, 0, 0, 0, 24, 4)
	if c := screen.CellAt(11, 2); c == nil || c.Style.Bg != nil {
		t.Error("neighbouring rectangles of one colour run together")
	}
}

// Shift + scroll zooms finely at the pointer, a few percent an event and undamped,
// between the rungs; a sideways wheel with Shift held does nothing; plain scroll and
// the keys then climb the ladder from wherever the fine zoom left it (Bob,
// 2026-11-25: "It would be better if holding shift and scrolling was a fine zoom").
func TestShiftScrollZoomsFinely(t *testing.T) {
	m, now := mouseModel()
	px, py := 30, 10
	m.relayout()
	wx := m.Viewport.Position.X + float64(px)/m.zoom()
	wy := m.Viewport.Position.Y + float64(py-1)/m.zoom()

	// A burst, as Bob's trackpad sends it: every event counts, with no damping.
	for i := 0; i < 5; i++ {
		later(now, 20*time.Millisecond)
		wheel(m, tea.MouseButtonWheelUp, px, py, false, true)
	}
	want := math.Pow(fineZoomStep, 5)
	if math.Abs(m.zoom()-want) > 1e-9 {
		t.Fatalf("five Shift scrolls up: zoom %v, want %v", m.zoom(), want)
	}
	if m.zoom() >= stepZoom(1, 1) {
		t.Fatalf("fine zoom reached the next rung: %v", m.zoom())
	}
	// The world point under the pointer stays under it.
	gx := m.Viewport.Position.X + float64(px)/m.zoom()
	gy := m.Viewport.Position.Y + float64(py-1)/m.zoom()
	if math.Abs(gx-wx) > 1e-9 || math.Abs(gy-wy) > 1e-9 {
		t.Fatalf("fine zoom moved the point under the pointer: (%v,%v) -> (%v,%v)", wx, wy, gx, gy)
	}

	// Sideways events flagged Shift, mixed into a Shift scroll, neither pan nor zoom.
	before, z := m.Viewport.Position, m.zoom()
	wheel(m, tea.MouseButtonWheelRight, px, py, false, true)
	if m.Viewport.Position != before || m.zoom() != z {
		t.Fatalf("Shift + sideways wheel: view %v -> %v, zoom %v -> %v", before, m.Viewport.Position, z, m.zoom())
	}

	// Plain scroll climbs from where the fine zoom stopped, to the next rung up.
	later(now, time.Second)
	wheel(m, tea.MouseButtonWheelUp, px, py, false, false)
	if m.zoom() != 1.25 {
		t.Fatalf("plain scroll after a fine zoom to %v: zoom %v, want the next rung 1.25", z, m.zoom())
	}
	// Fine zoom out lands between rungs again; - goes to the rung below.
	for i := 0; i < 3; i++ {
		wheel(m, tea.MouseButtonWheelDown, px, py, false, true)
	}
	if z := m.zoom(); z >= 1.25 || z <= 1 {
		t.Fatalf("three Shift scrolls down from 125%%: zoom %v, want between the rungs", z)
	}
	m.zoomCentre(-1)
	if m.zoom() != 1 {
		t.Fatalf("- after a fine zoom out: zoom %v, want the rung below, 1", m.zoom())
	}

	// Fine zoom stops at the ladder's ends.
	for i := 0; i < 400; i++ {
		wheel(m, tea.MouseButtonWheelDown, px, py, false, true)
	}
	if m.zoom() != minZoom {
		t.Fatalf("fine zoom past the bottom: %v, want %v", m.zoom(), minZoom)
	}
}

// A fine zoom changes the zoom on every Shift + scroll event, and cards.json holds
// the zoom; each write syncs twice. So the file waits while the burst settles and is
// written once it has (Fable review, 2026-11-25: 12 writes a gesture before).
func TestFineZoomWritesCardsOnceItSettles(t *testing.T) {
	m, now := mouseModel()
	store, _ := loadLayout(t.TempDir())
	m.layout = store
	dir := filepath.Dir(store.path)
	zoomInFile := func() float64 {
		f, err := readCards(dir)
		if err != nil || len(f.Cards) == 0 {
			return -1
		}
		return f.Cards[0].Zoom
	}
	for i := 0; i < 12; i++ {
		later(now, 20*time.Millisecond)
		wheel(m, tea.MouseButtonWheelUp, 30, 10, false, true)
	}
	if got := zoomInFile(); got == m.zoom() {
		t.Fatalf("cards.json followed the burst event by event (zoom %v)", got)
	}
	later(now, 300*time.Millisecond)
	m.Update(saveTick{})
	if got := zoomInFile(); got != m.zoom() {
		t.Fatalf("cards.json after the burst settled: zoom %v, want %v", got, m.zoom())
	}
}

// A fine zoom that lands within a hair of a rung lands on it: from 250 %, 31 Shift
// scrolls down came to 99.997 %, which read 100 % while small cards drew far
// (Fable review, 2026-11-25).
func TestFineZoomSnapsToARung(t *testing.T) {
	m, _ := mouseModel()
	m.zoomTo(2.5, 30, 9)
	for i := 0; i < 31; i++ {
		wheel(m, tea.MouseButtonWheelDown, 30, 10, false, true)
	}
	if m.zoom() != 1 {
		t.Fatalf("31 Shift scrolls down from 250%%: zoom %v, want exactly 1", m.zoom())
	}
	if snapZoom(1.02) != 1.02 || snapZoom(0.9995) != 1 || snapZoom(1.2496) != 1.25 {
		t.Fatalf("snapZoom: %v %v %v", snapZoom(1.02), snapZoom(0.9995), snapZoom(1.2496))
	}
}

// A card is drawn at most 400x160 cells, so at 800 % a 57x21 card (456x168 cells
// uncapped) is drawn smaller than eight times its size. A corner drag used to start
// from the drawn size and divide by the zoom, so a one-cell outward drag turned
// 57x21 into 50x20 (review L6, 2026-11-25). It now grows the card's own size by the
// drag distance over the zoom: an outward drag never shrinks it, and the drag
// distance counts at its true scale.
func TestCornerDragAtHighZoomNeverShrinksTheCard(t *testing.T) {
	for _, out := range []struct{ dx, dy int }{{1, 1}, {0, 0}, {8, 8}, {24, 16}, {-8, -8}} {
		m, _ := mouseModel()
		m.Width, m.Height = 460, 190 // room for the whole 400x160 drawing
		a := m.Tiles[0]
		a.Layout.Geometry.Reference = Size{57, 21}
		m.zoomTo(8, 0, 0)
		m.Viewport.Position = FPoint{float64(a.Layout.Geometry.Position.X), float64(a.Layout.Geometry.Position.Y)}
		m.relayout()
		m.compose()
		if m.zoom() != 8 || a.disp != (Size{400, 160}) {
			t.Fatalf("setup: zoom %v, drawn %v; want 8 and the 400x160 cap", m.zoom(), a.disp)
		}
		f := a.frameSize()
		cx, cy := a.at.X+f.Width-1, 1+a.at.Y+f.Height-1
		press(m, cx, cy)
		if m.drag.kind != dragResize {
			t.Fatalf("a press on the corner at (%d,%d) did not start a resize: %v", cx, cy, m.drag.kind)
		}
		motion(m, cx+out.dx, cy+out.dy)
		release(m, cx+out.dx, cy+out.dy)
		got := a.Layout.Geometry.Reference
		want := Size{max(minContentWidth, 57+roundi(float64(out.dx)/8)), max(minContentHeight, 21+roundi(float64(out.dy)/8))}
		if got != want {
			t.Errorf("a drag of (%d,%d) cells at 800%%: the card is %v, want %v", out.dx, out.dy, got, want)
		}
		if out.dx >= 0 && out.dy >= 0 && (got.Width < 57 || got.Height < 21) {
			t.Errorf("an outward drag of (%d,%d) shrank the card to %v", out.dx, out.dy, got)
		}
	}
}
