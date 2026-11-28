package canvas

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// fill-fit-focus (2026-11-26): Fill (Space) frames one card with no 100% cap; Fit
// (f) shows every card; views stick until a manual move; the filled card draws
// live; ? shows the key table.

// frameAt is a card's frame size when drawn at zoom z, as relayout would draw it.
func frameAt(ref Size, z float64) Size {
	disp, far, rect := tileLayout(ref, z)
	if far {
		return rect
	}
	return Size{disp.Width + 2, disp.Height + 3}
}

// The design note's table (176x44, 200x55 and 250x70 with a 54x16 card) gave 100%
// where an uncapped fit gives 2.4 to 4 times that. Space now gives the largest zoom
// that shows the card with its padding, centred.
func TestFillIsUncappedAtSeveralScreenSizes(t *testing.T) {
	for _, tc := range []struct{ w, h int }{{176, 44}, {200, 55}, {250, 70}, {100, 30}} {
		t.Run(fmt.Sprintf("%dx%d", tc.w, tc.h), func(t *testing.T) {
			m, _ := keyModel([4]int{10, 5, 54, 16})
			m.Width, m.Height = tc.w, tc.h
			pressKey(m, "1")
			pressKey(m, "space")
			cw, ch := m.canvasSize()
			ref := m.Tiles[0].Layout.Geometry.Reference
			z := m.zoom()
			// The room the frame has: the canvas less the padding on each side.
			roomW, roomH := cw-2*fillPadX, ch-2*fillPadY
			if f := frameAt(ref, z); f.Width > roomW || f.Height > roomH {
				t.Fatalf("zoom %.3f: frame %v does not fit the room %dx%d", z, f, roomW, roomH)
			}
			if f := frameAt(ref, z*1.02); f.Width <= roomW && f.Height <= roomH {
				t.Errorf("zoom %.3f is not the largest that fits: 2%% more still does (frame %v in %dx%d)", z, f, roomW, roomH)
			}
			if tc.w >= 176 && z <= 2 || z <= 1 {
				t.Errorf("zoom %.3f: a 54x16 card on %dx%d should pass 200%% (the 100%% cap is gone)", z, tc.w, tc.h)
			}
			c := m.Tiles[0]
			f := c.frameSize()
			if abs(c.at.X+f.Width/2-cw/2) > 1 || abs(c.at.Y+f.Height/2-ch/2) > 1 {
				t.Errorf("card at %v size %v is off the middle of %dx%d", c.at, f, cw, ch)
			}
			if c.at.X < fillPadX-1 || c.at.Y < 0 {
				t.Errorf("no padding: card at %v", c.at)
			}
		})
	}
}

// A card too large for the screen at 100% still fits (and is not stuck at 100%).
func TestFillShrinksALargeCardToo(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 300, 80})
	pressKey(m, "1")
	pressKey(m, "space")
	cw, ch := m.canvasSize()
	if f := m.Tiles[0].frameSize(); m.zoom() >= 1 || f.Width > cw || f.Height > ch {
		t.Fatalf("zoom %v, frame %v in %dx%d", m.zoom(), f, cw, ch)
	}
}

// Fit shows every card as before, but is not held at 100% either.
func TestFitShowsEveryCardAndPassesOneHundredPercent(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 20, 6}, [4]int{24, 0, 20, 6})
	m.Viewport = Viewport{Position: FPoint{500, 500}, Zoom: 0.5}
	pressKey(m, "f")
	if m.zoom() <= 1 {
		t.Fatalf("Fit of two small cards left zoom %v", m.zoom())
	}
	m.relayout()
	cw, ch := m.canvasSize()
	for _, c := range m.Tiles {
		f := c.frameSize()
		if c.at.X < 0 || c.at.Y < 0 || c.at.X+f.Width > cw || c.at.Y+f.Height > ch {
			t.Errorf("%s at %v size %v outside %dx%d", c.Name, c.at, f, cw, ch)
		}
	}
	if m.viewing.mode != viewFit {
		t.Errorf("view %v, want Fit", m.viewing.mode)
	}
}

// In Fill, choosing another window by key fills that one; Space returns the camera
// to where it was before Fill.
func TestFillSticksToTheKeySelectionAndSpaceReturns(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8}, [4]int{0, 12, 30, 8}, [4]int{40, 12, 30, 8})
	m.Viewport = Viewport{Position: FPoint{7, 3}, Zoom: 1.25}
	pressKey(m, "1") // a key selection pans to the card; Space returns to where this left the camera
	before := m.Viewport
	pressKey(m, "space")
	filledZoom := m.zoom()
	assertFilled := func(key, name string) {
		t.Helper()
		if m.viewing.mode != viewFill || selName(m) != name || m.viewing.tile != m.named(name) {
			t.Fatalf("after %q: view %v selected %q filled %v, want Fill of %s", key, m.viewing.mode, selName(m), m.viewing.tile != nil && m.viewing.tile == m.named(name), name)
		}
		c := m.named(name)
		cw, ch := m.canvasSize()
		f := c.frameSize()
		if abs(c.at.X+f.Width/2-cw/2) > 1 || abs(c.at.Y+f.Height/2-ch/2) > 1 {
			t.Fatalf("after %q: %s at %v size %v not centred in %dx%d", key, name, c.at, f, cw, ch)
		}
		if m.zoom() != filledZoom {
			t.Fatalf("after %q: zoom %v, want %v (same-size cards)", key, m.zoom(), filledZoom)
		}
	}
	assertFilled("space", "A")
	for _, step := range []struct{ key, want string }{
		{"l", "B"}, {"j", "D"}, {"h", "C"}, {"right", "D"}, {"up", "B"}, {"n", "C"}, {"p", "B"}, {"tab", "C"}, {"shift+tab", "B"}, {"4", "D"}, {"1", "A"},
	} {
		pressKey(m, step.key)
		assertFilled(step.key, step.want)
	}
	pressKey(m, "space")
	if m.viewing.mode != viewFree || m.Viewport != before {
		t.Fatalf("Space again: view %v camera %+v, want free and %+v", m.viewing.mode, m.Viewport, before)
	}
	// And Space fills again from there.
	pressKey(m, "space")
	if m.viewing.mode != viewFill || m.zoom() != filledZoom {
		t.Fatalf("Space after the return: view %v zoom %v", m.viewing.mode, m.zoom())
	}
}

// Any manual pan or zoom drops back to the free map, whatever made it.
func TestManualMovesLeaveFill(t *testing.T) {
	for name, move := range map[string]func(m *Model){
		"+":          func(m *Model) { pressKey(m, "+") },
		"-":          func(m *Model) { pressKey(m, "-") },
		"0":          func(m *Model) { pressKey(m, "0") },
		"pan key":    func(m *Model) { pressKey(m, "L") },
		"coarse pan": func(m *Model) { pressKey(m, "ctrl+shift+left") },
		"wheel":      func(m *Model) { wheel(m, tea.MouseButtonWheelUp, 20, 5, false, false) },
		"fine wheel": func(m *Model) { wheel(m, tea.MouseButtonWheelDown, 20, 5, false, true) },
		"sideways":   func(m *Model) { wheel(m, tea.MouseButtonWheelRight, 20, 5, false, false) },
		"bar +":      func(m *Model) { clickTool(m, barKeyColumn(m, "zoom-in"), 0) },
		"drag": func(m *Model) {
			// Press on the filled card's body and drag: a pan.
			press(m, 40, 15)
			motion(m, 46, 18)
			motion(m, 50, 20)
			release(m, 50, 20)
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8})
			pressKey(m, "1")
			pressKey(m, "space")
			if m.viewing.mode != viewFill {
				t.Fatal("setup: not in Fill")
			}
			move(m)
			if m.viewing.mode != viewFree {
				t.Errorf("view %v after %s, want the free map", m.viewing.mode, name)
			}
			if m.filledTile() != nil {
				t.Errorf("a card is still filled after %s", name)
			}
		})
	}
}

// barKeyColumn is a column inside the bar zone with the given key.
func barKeyColumn(m *Model, key string) int {
	m.markAll()
	m.compose()
	for _, z := range m.bar {
		if z.key == key {
			return z.x0 + (z.x1-z.x0)/2
		}
	}
	return -1
}

// Fit is dropped by a manual move too, and Space from Fit returns to Fit.
func TestSpaceFromFitReturnsToFit(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	m.selectAndRaise(m.named("A"))
	pressKey(m, "f")
	fit := m.Viewport
	pressKey(m, "space")
	if m.viewing.mode != viewFill {
		t.Fatal("not in Fill")
	}
	pressKey(m, "space")
	if m.viewing.mode != viewFit || m.Viewport != fit {
		t.Fatalf("view %v camera %+v, want Fit at %+v", m.viewing.mode, m.Viewport, fit)
	}
	pressKey(m, "H")
	if m.viewing.mode != viewFree {
		t.Errorf("a pan left view %v", m.viewing.mode)
	}
}

// Esc clears the selection, and a view of nothing selected ends with it.
func TestDeselectingLeavesFill(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	pressKey(m, "1")
	pressKey(m, "space")
	pressKey(m, "esc")
	if m.viewing.mode != viewFree || m.filledTile() != nil {
		t.Fatalf("view %v after Esc", m.viewing.mode)
	}
}

// A filled card that goes from the map takes Fill with it.
func TestFilledCardGoneLeavesFill(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	pressKey(m, "1")
	pressKey(m, "space")
	m.Tiles = m.Tiles[1:]
	m.Selected = -1
	m.compose()
	if m.filledTile() != nil {
		t.Fatal("a card no longer on the map is still filled")
	}
	if m.viewing.mode != viewFree {
		t.Errorf("the view is %v with no card to fill", m.viewing.mode)
	}
}

// With the live near view off, only the filled card draws live and is captured;
// leaving Fill stops both.
func TestFilledCardDrawsLiveWithTheToggleOff(t *testing.T) {
	m, tile := snippetModel()
	other := &Tile{ID: "@2", Name: "other", Win: Size{100, 30}, Panes: panes(Pane{ID: "%3", X: 0, Y: 0, Width: 100, Height: 30, Active: true, Command: "zsh", Path: "/tmp"})}
	other.Layout.Geometry = Geometry{Point{1, 40}, Size{50, 14}}
	other.Layout.Z = 9
	other.Sig = Signals{Known: true}
	m.Tiles = append(m.Tiles, other)
	m.Width, m.Height = 200, 60
	m.relayout()
	if m.live.on {
		t.Fatal("setup: the toggle is on")
	}
	if tile.liveOn || len(m.wantedCaptures(snipT0)) != 0 {
		t.Fatalf("before Fill: liveOn %v, %d captures wanted", tile.liveOn, len(m.wantedCaptures(snipT0)))
	}
	m.selectAndRaise(tile)
	pressKey(m, "space")
	if !tile.near || !tile.liveOn {
		t.Fatalf("filled card: near %v liveOn %v (displayed %v)", tile.near, tile.liveOn, tile.disp)
	}
	if other.liveOn {
		t.Error("a card that is not filled draws live with the toggle off")
	}
	reqs := m.wantedCaptures(snipT0)
	if len(reqs) == 0 {
		t.Fatal("the filled card's panes are not captured")
	}
	for _, r := range reqs {
		if r.window != tile.ID || !r.colour {
			t.Errorf("capture %+v: want only the filled window's, in colour", r)
		}
	}
	// Its screen draws: a captured row shows in the card.
	m.takeCaptures(captureDone{reqs: reqs, shots: map[string][]string{"%1": {"\x1b[31mhello filled\x1b[0m"}, "%2": {"$ ls"}}, at: snipT0})
	if text := strings.Join(m.screenText(), "\n"); !strings.Contains(text, "hello filled") {
		t.Errorf("the filled card does not show its pane's screen:\n%s", text)
	}
	// Space again: back to the free map, nothing live, nothing captured.
	pressKey(m, "space")
	if tile.liveOn || len(m.wantedCaptures(snipT0.Add(60e9))) != 0 {
		t.Errorf("after leaving Fill: liveOn %v, captures %d", tile.liveOn, len(m.wantedCaptures(snipT0.Add(60e9))))
	}
	// The toggle is untouched by all this.
	if m.live.on {
		t.Error("Fill turned the live near toggle on")
	}
}

// The live wake timer runs for a busy filled card even with the toggle off.
func TestLiveWakeRunsForTheFilledCard(t *testing.T) {
	m, tile := snippetModel()
	m.Width, m.Height = 200, 60
	m.clock = func() time.Time { return snipT0 }
	tile.Sig.Output = snipT0.Unix()
	m.relayout()
	if m.liveWake() != nil || m.live.wake {
		t.Fatal("a live wake with nothing live")
	}
	m.selectAndRaise(tile)
	pressKey(m, "space") // Update asks for the wake itself, once a card is live
	if !m.live.wake {
		t.Error("a busy filled card is not woken for")
	}
}

// The bar names the views and lights the one that is on.
func TestBarLightsTheCurrentView(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	lit := func() []string {
		m.markAll()
		m.compose()
		var screen uv.Buffer
		screen.Resize(m.Width, m.Height)
		m.drawBar(&screen)
		var out []string
		for _, z := range m.bar {
			if z.key != "fill" && z.key != "fit" {
				continue
			}
			c := screen.CellAt(z.x0, 0)
			if c != nil && c.Style.Attrs&uv.AttrReverse != 0 {
				out = append(out, z.key)
			}
		}
		return out
	}
	text := strings.SplitN(ansi.Strip(m.view), "\n", 2)[0]
	if !strings.Contains(text, "Fill") || !strings.Contains(text, "Fit") || strings.Index(text, "Fill") > strings.Index(text, "Fit") {
		t.Fatalf("the bar names neither Fill nor Fit: %q", text)
	}
	if got := lit(); len(got) != 0 {
		t.Errorf("free map: lit %v", got)
	}
	pressKey(m, "f")
	if got := lit(); strings.Join(got, ",") != "fit" {
		t.Errorf("Fit: lit %v", got)
	}
	pressKey(m, "1")
	pressKey(m, "space")
	if got := lit(); strings.Join(got, ",") != "fill" {
		t.Errorf("Fill: lit %v", got)
	}
	pressKey(m, "+")
	if got := lit(); len(got) != 0 {
		t.Errorf("after a zoom: lit %v", got)
	}
}

// The bar's Fill and Fit buttons do what Space and f do.
func TestBarFillAndFitButtons(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	clickTool(m, barKeyColumn(m, "fill"), 0)
	if m.viewing.mode != viewFree {
		t.Fatal("Fill with nothing selected did something")
	}
	pressKey(m, "2")
	clickTool(m, barKeyColumn(m, "fill"), 0)
	if m.viewing.mode != viewFill || m.viewing.tile != m.named("B") {
		t.Fatalf("the Fill button left view %v", m.viewing.mode)
	}
	clickTool(m, barKeyColumn(m, "fit"), 0)
	if m.viewing.mode != viewFit {
		t.Fatalf("the Fit button left view %v", m.viewing.mode)
	}
}

// ? shows the key table in a popup; any key closes it, and is not also a command.
func TestQuestionMarkShowsTheKeyTable(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8})
	m.Width, m.Height = 100, 40
	pressKey(m, "?")
	m.markAll()
	m.compose()
	text := ansi.Strip(m.view)
	for _, want := range []string{"Keys", "Space", "Fill", "Fit", "Enter", "Focus", "this table"} {
		if !strings.Contains(text, want) {
			t.Errorf("the key table lacks %q:\n%s", want, text)
		}
	}
	zoom := m.zoom()
	pressKey(m, "+") // closes it and does nothing else
	if m.helpOpen || m.helpKeys {
		t.Fatal("a key did not close the table")
	}
	if m.zoom() != zoom {
		t.Error("the key that closed the table also zoomed")
	}
	m.markAll()
	m.compose()
	if strings.Contains(ansi.Strip(m.view), "this table") {
		t.Error("the table is still drawn")
	}
	pressKey(m, "?")
	press(m, 5, 5) // a click closes it too
	if m.helpOpen {
		t.Error("a click did not close the table")
	}
}

// ? on the smallest terminal still draws (truncated), within the screen.
func TestKeyTableFitsTheSmallestTerminal(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8})
	m.Width, m.Height = minWidth, minHeight
	pressKey(m, "?")
	m.markAll()
	m.compose()
	rows := strings.Split(ansi.Strip(m.view), "\n")
	if len(rows) > minHeight {
		t.Fatalf("%d rows on a %d-row screen", len(rows), minHeight)
	}
	for _, r := range rows {
		if ansi.StringWidth(r) > minWidth {
			t.Fatalf("row %q wider than %d", r, minWidth)
		}
	}
	if !strings.Contains(ansi.Strip(m.view), "Keys") {
		t.Error("no key table on the small screen")
	}
}

// Every measurement of the canvas goes through canvasRect, so a sidebar can take
// columns from it: give it a 20-column left margin and the rest follows.
func TestCanvasRectIsTheOnePlaceTheCanvasIsMeasured(t *testing.T) {
	x, y, w, h := (&Model{Width: 100, Height: 30}).canvasRect()
	if x != 0 || y != 1 || w != 100 || h != 29 {
		t.Fatalf("canvasRect = %d,%d %dx%d", x, y, w, h)
	}
	m := &Model{Width: 100, Height: 30}
	if cx, cy := m.toCanvas(7, 4); cx != 7 || cy != 3 {
		t.Errorf("toCanvas(7,4) = %d,%d", cx, cy)
	}
	if sx, sy := m.fromCanvas(7, 3); sx != 7 || sy != 4 {
		t.Errorf("fromCanvas(7,3) = %d,%d", sx, sy)
	}
}

// Choosing a window by key while Fit is on moves the camera to it, which ends Fit.
func TestKeySelectionMovingTheCameraEndsFit(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{60, 20, 30, 8})
	pressKey(m, "f")
	pressKey(m, "2") // pans the view to the middle of card B
	if m.viewing.mode != viewFree {
		t.Errorf("view %v after a selection that moved the camera", m.viewing.mode)
	}
}
