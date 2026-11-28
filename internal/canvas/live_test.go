package canvas

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLiveTop(t *testing.T) {
	for _, tc := range []struct{ n, h, last, want int }{
		{20, 14, 19, 6}, // content to the bottom: the box's rows end there
		{20, 14, 5, 0},  // it all fits: from the top
		{20, 14, 13, 0}, // fills the box exactly
		{20, 14, 14, 1}, // one row too many: the oldest row goes
		{20, 14, -1, 0}, // nothing on screen
		{20, 30, 19, 0}, // a box taller than the screen
		{20, 14, 99, 6}, // a last row outside the screen is the bottom
		{0, 14, -1, 0},  // an empty screen
	} {
		if got := liveTop(tc.n, tc.h, tc.last); got != tc.want {
			t.Errorf("liveTop(%d, %d, %d) = %d, want %d", tc.n, tc.h, tc.last, got, tc.want)
		}
	}
}

// The option is in the palette, off, and a choice flips it.
func TestLivePaletteToggle(t *testing.T) {
	m, _ := mouseModel()
	find := func() paletteRow { return paletteRowByID(t, m, "live-near") }
	if it := find(); it.label != "Live near view" || it.right != "off" || m.live.on {
		t.Fatalf("default: %+v on=%v", it, m.live.on)
	}
	find().run(m)
	if it := find(); !m.live.on || it.right != "on" {
		t.Errorf("after choosing: on=%v right=%q", m.live.on, it.right)
	}
	find().run(m)
	if m.live.on {
		t.Error("a second choice did not turn it off")
	}
}

// It is remembered in the state file, off when the file says nothing.
func TestLiveNearIsRememberedInTheStateFile(t *testing.T) {
	dir := t.TempDir()
	m, _ := mouseModel()
	m.layout, _ = loadLayout(dir)
	if m.layout.liveNear {
		t.Fatal("on with no file")
	}
	m.setLiveNear(true)
	if s, _ := loadLayout(dir); !s.liveNear {
		t.Error("on was not saved")
	}
	data, _ := os.ReadFile(filepath.Join(dir, "layout.json"))
	if !strings.Contains(string(data), `"liveNear": true`) {
		t.Errorf("file: %s", data)
	}
	m.setLiveNear(false)
	if s, _ := loadLayout(dir); s.liveNear {
		t.Error("off was not saved")
	}
	data, _ = os.ReadFile(filepath.Join(dir, "layout.json"))
	if strings.Contains(string(data), "liveNear") {
		t.Errorf("off should leave the file as older builds wrote it: %s", data)
	}
	// A file from before this option says nothing: off, and everything else read.
	os.WriteFile(filepath.Join(dir, "layout.json"), []byte(`{"version":1,"cards":true,"camera":{"Zoom":1},"windows":{}}`), 0600)
	if s, cam := loadLayout(dir); s.liveNear || s.blocked || cam.Zoom != 1 {
		t.Errorf("older file: liveNear=%v blocked=%v zoom=%v", s.liveNear, s.blocked, cam.Zoom)
	}
}

// Only a live pane is captured with colour (-e); the others, and everything with
// the option off, are the plain call.
func TestLiveCaptureArgsAddColourOnlyForLivePanes(t *testing.T) {
	args := captureArgs("N", []captureReq{{pane: "%1", colour: true}, {pane: "%7"}})
	want := []string{"display-message", "-p", "-t", "%1", "N #{pid} #{pane_id} " + focusFormat, ";", "capture-pane", "-p", "-e", "-t", "%1", ";",
		"display-message", "-p", "-t", "%7", "N #{pid} #{pane_id} " + focusFormat, ";", "capture-pane", "-p", "-t", "%7"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("args = %q\nwant %q", args, want)
	}
}

// liveRows is a coloured capture as tmux gives it: SGR in the rows.
func liveRows(n int) []string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf("\x1b[31mred %02d\x1b[0m plain", i+1)
	}
	return rows
}

// Taking a coloured capture keeps its rows with their colours, and the plain text
// of the same rows is what the detectors read (no escapes).
func TestLiveTakeCapturesKeepsColourAndPlainText(t *testing.T) {
	m, tile := snippetModel()
	rows := append(liveRows(3), "\x1b[0m", "   ", "")
	m.takeCaptures(captureDone{reqs: []captureReq{{pane: "%1", window: "@1", colour: true}, {pane: "%2", window: "@1"}},
		shots: map[string][]string{"%1": rows, "%2": {"\x1b[32mgreen\x1b[0m"}}, at: snipT0})
	s := tile.Screens["%1"]
	if !s.Coloured || len(s.Colour) != 3 || !strings.Contains(s.Colour[0], "\x1b[31m") {
		t.Fatalf("coloured screen: %+v", s)
	}
	for _, l := range s.Lines {
		if strings.Contains(l, "\x1b") {
			t.Errorf("an escape reached the plain lines: %q", l)
		}
	}
	if len(s.Lines) != 3 || s.Lines[0] != "red 01 plain" {
		t.Errorf("plain lines %q", s.Lines)
	}
	// The pane captured without colour keeps its escapes as they came (the plain call
	// has none), and carries no colour rows.
	if o := tile.Screens["%2"]; o.Coloured || o.Colour != nil {
		t.Errorf("a plain capture is marked coloured: %+v", o)
	}
}

// A busy pane on the live near view is captured about four times a second; with
// the option off, or for a quiet pane, the plain 1 Hz rule stands.
func TestLiveCaptureRate(t *testing.T) {
	run := func(live bool, busy bool) (calls, coloured int) {
		m, tile := snippetModel()
		m.live.on = live
		m.relayout()
		now := snipT0.Add(time.Hour)
		m.clock = func() time.Time { return now }
		m.snip.run = func(args ...string) (string, error) {
			calls++
			for _, a := range args {
				if a == "-e" {
					coloured++
					break
				}
			}
			return fakeCapture(args), nil
		}
		quietSince := now.Unix() - 30
		for i := 0; i < 12; i++ { // three seconds in 250 ms steps
			if busy {
				tile.Sig.Output = now.Unix()
			} else {
				tile.Sig.Output = quietSince
			}
			if cmd := m.captureCmd(); cmd != nil {
				m.takeCaptures(cmd().(captureDone))
			}
			now = now.Add(250 * time.Millisecond)
		}
		return
	}
	if calls, col := run(true, true); calls < 11 || col != calls {
		t.Errorf("busy, live: %d calls (%d coloured) in 3 s, want about 12, all coloured", calls, col)
	}
	if calls, col := run(false, true); calls != 0 {
		t.Errorf("busy, live off: %d calls (%d coloured) in 3 s, want none: a near card reads no screens", calls, col)
	}
	if calls, col := run(true, false); calls != 1 || col != 1 {
		t.Errorf("quiet, live: %d calls (%d coloured), want one coloured capture", calls, col)
	}
}

// With it off a near card's panes are not read; turning it on reads them at once,
// in colour; turning it off drops the screens again.
func TestLiveToggleRereadsTheScreens(t *testing.T) {
	m, tile := snippetModel()
	m.snip.run = func(args ...string) (string, error) { return fakeCapture(args), nil }
	now := snipT0.Add(time.Hour)
	m.clock = func() time.Time { return now }
	tile.Sig.Output = now.Unix() - 30
	take := func() {
		if cmd := m.captureCmd(); cmd != nil {
			m.takeCaptures(cmd().(captureDone))
		}
	}
	take()
	if tile.Screens != nil {
		t.Fatalf("a near card with the option off was read: %+v", tile.Screens)
	}
	m.setLiveNear(true)
	m.relayout()
	now = now.Add(time.Second)
	take()
	if s := tile.Screens["%1"]; s == nil || !s.Coloured {
		t.Fatalf("after turning it on the pane is not read in colour: %+v", s)
	}
	m.setLiveNear(false)
	m.relayout()
	if tile.Screens != nil {
		t.Errorf("screens kept after turning it off: %v", tile.Screens)
	}
}

// The live layout gives a box one head line and the rest to the screen, so a short
// box that has no room for two screen rows under its three mid head lines is still
// captured once the option is on, and nothing is captured for drawing before.
func TestLiveWantsShortBoxes(t *testing.T) {
	three := &Tile{ID: "@1", Name: "stack", Win: Size{100, 30}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 100, Height: 5, Active: true, Command: "zsh", Title: "t", Repo: "tw", Branch: "main"},
		Pane{ID: "%2", X: 0, Y: 6, Width: 100, Height: 3, Command: "zsh", Title: "t", Repo: "tw", Branch: "main"},
		Pane{ID: "%3", X: 0, Y: 10, Width: 100, Height: 20, Command: "zsh", Title: "t", Repo: "tw", Branch: "main"})}
	m := cardModel(120, 44, three)
	m.Context.ServerPID = "4242"
	m.relayout()
	var heights []int
	c := three.content()
	for _, b := range paneBoxes(three.Win, three.Panes, c.Width, c.Height) {
		heights = append(heights, b.h)
	}
	off := len(m.wantedCaptures(snipT0))
	m.live.on = true
	m.relayout()
	on := len(m.wantedCaptures(snipT0))
	if off != 0 || on != 1 {
		t.Errorf("box heights %v: %d panes wanted with the option off, %d on; want 0 and 1 (the box with a head line and two screen rows)", heights, off, on)
	}
}

// With the option on, a pane box keeps one head line and draws the captured rows in
// the program's colours, the newest at the bottom, cut at the box's left edge, in
// every pane of a split. With it off the same screens draw nothing.
func TestLiveBoxDrawsTheCapturedScreenInColour(t *testing.T) {
	m, tile := snippetModel()
	m.live.on = true
	m.relayout()
	long := liveRows(40) // far more rows than the box holds
	tile.Screens = map[string]*Screen{
		"%1": {Lines: []string{"x"}, Colour: long, Coloured: true, At: snipT0},
		"%2": {Lines: []string{"y"}, Colour: []string{"\x1b[1;34mright pane\x1b[0m"}, Coloured: true, At: snipT0},
	}
	rows := m.screenText()
	text := strings.Join(rows, "\n")
	if !strings.Contains(text, "red 40 plain") || strings.Contains(text, "red 01 plain") {
		t.Errorf("a long screen should show its newest rows and not its oldest:\n%s", text)
	}
	if rowWith(rows, 0, "right pane") < 0 {
		t.Errorf("the second pane of the split is missing:\n%s", text)
	}
	title := rowWith(rows, 0, "✳ Claude Code")
	if title < 0 || rowWith(rows, title+1, "red ") != title+1 {
		t.Errorf("the screen should follow the one head line:\n%s", text)
	}
	if strings.Contains(text, "tw · main") {
		t.Errorf("the repository line should be gone in the live layout:\n%s", text)
	}
	red := styleOf(t, tile, "red 40")
	if red.Fg == nil || colourAsRGB(red.Fg) == colourAsRGB(inkFor(false).command) {
		t.Errorf("the captured colour was lost: %+v", red)
	}
	if plain := styleOf(t, tile, "plain"); plain.Fg != nil && colourAsRGB(plain.Fg) == colourAsRGB(red.Fg) {
		t.Errorf("text after the reset kept the red: %+v", plain)
	}
	if bg := red.Bg; bg == nil {
		t.Error("a captured cell has no background of its own; it should take the box's")
	}
	// Off: the card draws as mid, with the head lines back and none of the screens.
	m.live.on = false
	m.relayout()
	tile.Screens["%1"].Coloured = false
	text = strings.Join(m.screenText(), "\n")
	if !strings.Contains(text, "tw · main") {
		t.Errorf("with the option off the repository line is back:\n%s", text)
	}
	if strings.Contains(text, "red 40") || strings.Contains(text, "right pane") {
		t.Errorf("with the option off no screen is drawn:\n%s", text)
	}
}

// colourAsRGB is a colour as a comparable string.
func colourAsRGB(c interface{ RGBA() (r, g, b, a uint32) }) string {
	if c == nil {
		return "<nil>"
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("%d,%d,%d", r>>8, g>>8, b>>8)
}

// A busy near window keeps a timer going so it is captured about four times a
// second; a quiet one, the option off, and Bob being away do not.
func TestLiveWakesWhileBusy(t *testing.T) {
	m, tile := snippetModel()
	now := snipT0.Add(time.Hour)
	m.clock = func() time.Time { return now }
	tile.Sig.Output = now.Unix()
	if m.liveWake() != nil {
		t.Error("a timer with the option off")
	}
	m.live.on = true
	m.relayout()
	if m.liveWake() == nil {
		t.Fatal("no timer for a busy near window")
	}
	if m.liveWake() != nil {
		t.Error("a second timer while one is pending")
	}
	m.Update(liveTick{})
	if m.live.wake == false && m.liveWake() == nil {
		// Update's own tail already set the next one, as it should.
		t.Error("the tick did not lead to another while the window is busy")
	}
	m.live.wake = false
	tile.Sig.Output = now.Unix() - 30
	if m.liveWake() != nil {
		t.Error("a timer for a quiet window")
	}
	tile.Sig.Output = now.Unix()
	m.Away = true
	if m.liveWake() != nil {
		t.Error("a timer while Bob is away")
	}
}

// window_activity is read once a second, in whole seconds: a busy window's reading
// is up to a second old. The capture rate must not stall on it.
func TestLiveCaptureRateSurvivesAStaleActivityReading(t *testing.T) {
	m, tile := snippetModel()
	m.live.on = true
	m.relayout()
	now := snipT0.Add(time.Hour).Add(900 * time.Millisecond) // a reconcile just before the second ends
	m.clock = func() time.Time { return now }
	calls := 0
	m.snip.run = func(args ...string) (string, error) { calls++; return fakeCapture(args), nil }
	tile.Sig.Output = now.Unix() // read at 0.9 s, and not again for a second
	for i := 0; i < 4; i++ {     // one second in 250 ms steps
		if cmd := m.captureCmd(); cmd != nil {
			m.takeCaptures(cmd().(captureDone))
		}
		now = now.Add(250 * time.Millisecond)
	}
	if calls < 4 {
		t.Errorf("%d captures in the second after a stale reading, want 4", calls)
	}
}
