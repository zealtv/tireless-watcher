package canvas

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

var snipT0 = time.Unix(1_800_000_000, 0)

// A pane is captured when it never was, or its window has shown output since; never
// more often than captureEvery; and an idle pane is not captured a second time.
func TestScreenDue(t *testing.T) {
	at := snipT0
	captured := func(activity int64) *Screen { return &Screen{At: at, Activity: activity} }
	for _, tc := range []struct {
		name     string
		s        *Screen
		now      time.Time
		activity int64
		want     bool
	}{
		{"never captured", nil, at, 100, true},
		{"never captured, activity unread", nil, at, 0, true},
		{"no new output", captured(at.Unix() - 5), at.Add(10 * time.Second), at.Unix() - 5, false},
		{"idle for an hour is still not due", captured(at.Unix() - 5), at.Add(time.Hour), at.Unix() - 5, false},
		{"output since, too soon", captured(at.Unix() - 5), at.Add(500 * time.Millisecond), at.Unix(), false},
		{"output since, after the interval", captured(at.Unix() - 5), at.Add(captureEvery), at.Unix(), true},
		{"output in the second of the capture: once more", captured(at.Unix()), at.Add(captureEvery), at.Unix(), true},
		{"output in the second of the capture, too soon", captured(at.Unix()), at.Add(200 * time.Millisecond), at.Unix(), false},
		{"unread activity does not count", captured(at.Unix() - 5), at.Add(time.Minute), 0, false},
		{"a failed pane waits", &Screen{Failed: at}, at.Add(time.Second), 100, false},
		{"a failed pane tries again", &Screen{Failed: at}, at.Add(captureBackoff), 100, true},
	} {
		if got := tc.s.due(tc.now, tc.activity); got != tc.want {
			t.Errorf("%s: due = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Following the rule through time: one capture for an idle pane, however often the
// map looks, and one more for each burst of output.
func TestIdlePaneIsCapturedOnce(t *testing.T) {
	m, tile := liveModel()
	runs := 0
	m.snip.run = func(args ...string) (string, error) { runs++; return fakeCapture(args), nil }
	now := snipT0.Add(time.Hour)
	tile.Sig.Output = now.Unix() - 30 // the window went quiet half a minute ago
	m.clock = func() time.Time { return now }
	capture := func() {
		if cmd := m.captureCmd(); cmd != nil {
			m.takeCaptures(cmd().(captureDone))
		}
	}
	capture()
	if runs != 1 {
		t.Fatalf("first look: %d tmux calls, want 1 (both panes in one)", runs)
	}
	for i := 0; i < 20; i++ {
		now = now.Add(time.Second)
		capture()
	}
	if runs != 1 {
		t.Fatalf("an idle window was captured again: %d tmux calls", runs)
	}
	now = now.Add(time.Second)
	tile.Sig.Output = now.Unix() // output now
	capture()
	if runs != 2 {
		t.Fatalf("output did not bring a capture: %d tmux calls", runs)
	}
	// The window counts as busy for liveActiveSeconds after its output (the live
	// near view reads it at 4 Hz, a pane at most once per look here), then it is idle
	// again; after one closing look, nothing more is captured.
	for i := 0; i < liveActiveSeconds+2; i++ {
		now = now.Add(time.Second)
		capture()
	}
	settled := runs
	for i := 0; i < 10; i++ {
		now = now.Add(time.Second)
		capture()
	}
	if runs != settled {
		t.Fatalf("captured again with no further output: %d tmux calls, was %d", runs, settled)
	}
}

// snippetModel is a map of one near card with two panes side by side and a fake
// clock; its tmux runs through m.snip.run.
func snippetModel() (*Model, *Tile) {
	tile := &Tile{ID: "@1", Name: "agents", Win: Size{100, 30}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 49, Height: 30, Active: true, Command: "claude", Title: "✳ Claude Code", Path: "/work/tw", Repo: "tw", Branch: "main"},
		Pane{ID: "%2", X: 50, Y: 0, Width: 50, Height: 30, Command: "zsh", Path: "/tmp"})}
	m := cardModel(120, 44, tile)
	m.Context.ServerPID = "4242"
	m.relayout()
	return m, tile
}

// liveModel is snippetModel with the live near view on: the only state in which a
// near card's panes are captured for drawing.
func liveModel() (*Model, *Tile) {
	m, tile := snippetModel()
	m.live.on = true
	m.relayout()
	return m, tile
}

// fakeCapture answers a captureArgs call as tmux would: a header and a screen per pane.
func fakeCapture(args []string) string {
	var out []string
	for i, a := range args {
		if a == "display-message" {
			f := strings.Fields(args[i+4])
			out = append(out, f[0]+" 4242 "+args[i+3], "line one of "+args[i+3], "", "  │ line two │  ", "", "")
		}
	}
	return strings.Join(out, "\n")
}

func TestCaptureArgsAreOneInvocation(t *testing.T) {
	args := captureArgs("N", []captureReq{{pane: "%1"}, {pane: "%7"}})
	want := []string{"display-message", "-p", "-t", "%1", "N #{pid} #{pane_id} " + focusFormat, ";", "capture-pane", "-p", "-t", "%1", ";",
		"display-message", "-p", "-t", "%7", "N #{pid} #{pane_id} " + focusFormat, ";", "capture-pane", "-p", "-t", "%7"}
	if !reflect.DeepEqual(args, want) {
		t.Errorf("args = %q\nwant %q", args, want)
	}
}

func TestParseCapturesSplitsByPane(t *testing.T) {
	out := strings.Join([]string{
		"TWN 4242 %1", "first", "", "second",
		"TWN 4242 %2", "other",
		"TWN 999 %3", "from another server",
		"TWN 4242 junk", "no pane id",
		"TWN 4242 %4", "TWNX only looks like a header", "TWN", "tail",
	}, "\n")
	got, _ := parseCaptures(out, "TWN", "4242")
	want := map[string][]string{
		"%1": {"first", "", "second"},
		"%2": {"other"},
		"%4": {"TWNX only looks like a header", "TWN", "tail"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseCaptures = %q\nwant %q", got, want)
	}
	// A pane whose own text forges a header for another pane does not split anything
	// unless it knows the nonce; the nonce is random per map and not on any screen.
	forged, _ := parseCaptures("TWN 4242 %1\nOTHER 4242 %2\nx", "TWN", "4242")
	if !reflect.DeepEqual(forged, map[string][]string{"%1": {"OTHER 4242 %2", "x"}}) {
		t.Errorf("forged header split a screen: %q", forged)
	}
}

func TestScreenRowsAreBounded(t *testing.T) {
	var many []string
	for i := 0; i < 100; i++ {
		many = append(many, fmt.Sprint("row ", i))
	}
	if got := screenRows(many); len(got) != 100 || len(screenRows(append(many, many...))) != maxScreenRows {
		t.Errorf("screenRows bound: %d", len(got))
	}
	if got := screenRows([]string{"a", "", "  ", ""}); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("trailing blank rows kept: %q", got)
	}
}

func screenOf(rows ...string) *Screen {
	return &Screen{Lines: rows, At: snipT0}
}

// With the live near view off, a near card draws exactly as a mid card does, scaled
// to its size, and reads nothing from the panes; the screens it holds (kept for the
// detectors) never reach the drawing (near-off-shows-mid, 2026-11-23).
func TestNearCardWithLiveOffDrawsAsMid(t *testing.T) {
	m, tile := snippetModel()
	// Nothing is captured for drawing with the option off (before any screen is held,
	// so every pane would be due), and both panes are once it is on.
	if got := m.wantedCaptures(snipT0.Add(time.Hour)); len(got) != 0 {
		t.Errorf("live off: near card captured %v", got)
	}
	tile.Screens = map[string]*Screen{
		"%1": screenOf("old news", "│ ✻ Thinking… │", "│ > fix the bug │"),
		"%2": screenOf("$ make", "ok built"),
	}
	if tile.level() != LevelNear || tile.liveOn {
		t.Fatalf("level %v liveOn %v, want near with live off (disp %v)", tile.level(), tile.liveOn, tile.disp)
	}
	m.markAll()
	near := strings.Join(m.screenText(), "\n")
	for _, want := range []string{"✳ Claude Code", "tw · main", "claude", "zsh"} {
		if !strings.Contains(near, want) {
			t.Errorf("near card with live off lacks %q:\n%s", want, near)
		}
	}
	for _, not := range []string{"fix the bug", "ok built", "$ make", "old news"} {
		if strings.Contains(near, not) {
			t.Errorf("near card with live off shows pane output %q:\n%s", not, near)
		}
	}
	// The same card drawn at the mid level (the level alone changed) is the same picture.
	tile.near = false
	m.markAll()
	if mid := strings.Join(m.screenText(), "\n"); mid != near {
		t.Errorf("near with live off differs from mid:\nnear:\n%s\nmid:\n%s", near, mid)
	}
	tile.near = true
	m.setLiveNear(true)
	m.relayout()
	if got := m.wantedCaptures(snipT0.Add(time.Hour)); len(got) != 2 {
		t.Errorf("live on: wanted %v, want both panes", got)
	}
}

// Only a visible near card with room in a box is captured, and not while Bob is away.
func TestWantedCapturesAreBounded(t *testing.T) {
	m, tile := liveModel()
	now := snipT0.Add(time.Hour)
	ids := func() string {
		var out []string
		for _, r := range m.wantedCaptures(now) {
			out = append(out, r.pane)
		}
		return strings.Join(out, ",")
	}
	if got := ids(); got != "%1,%2" {
		t.Fatalf("near and visible: wanted %q, want both panes", got)
	}
	m.Away = true
	if got := ids(); got != "" {
		t.Errorf("away: wanted %q", got)
	}
	m.Away = false
	tile.Layout.OffMap = true
	if got := ids(); got != "" {
		t.Errorf("off the map: wanted %q", got)
	}
	tile.Layout.OffMap = false
	tile.Layout.Geometry.Position = Point{500, 500}
	m.relayout()
	if got := ids(); got != "" {
		t.Errorf("outside the view: wanted %q", got)
	}
	tile.Layout.Geometry.Position = Point{1, 1}
	m.zoomTo(0.75, 0, 0)
	m.relayout()
	if got := ids(); got != "" {
		t.Errorf("a mid card: wanted %q", got)
	}
	m.zoomTo(0.2, 0, 0)
	m.relayout()
	if got := ids(); got != "" {
		t.Errorf("a far card: wanted %q", got)
	}
	m.Viewport = Viewport{Zoom: 1}
	m.relayout()
	if got := ids(); got != "%1,%2" {
		t.Fatalf("wanted %q back at 100%%, want both panes", got)
	}
	// A box without room for a head line and two screen rows is not captured: a
	// short pane above a tall one.
	tile.Win = Size{100, 30}
	tile.Panes = panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 100, Height: 4, Command: "zsh", Title: "t", Path: "/tmp"},
		Pane{ID: "%2", X: 0, Y: 5, Width: 100, Height: 25, Command: "zsh", Title: "t", Path: "/tmp"})
	m.relayout()
	if got := ids(); got != "%2" {
		t.Errorf("a pane too short for two snippet lines was wanted: %q, want only %%2", got)
	}
}

// At most maxCapturePanes go in one batch, the stalest first.
func TestCaptureBatchIsCappedAndStalestFirst(t *testing.T) {
	var tiles []*Tile
	for i := 0; i < maxCapturePanes+8; i++ {
		tiles = append(tiles, &Tile{ID: fmt.Sprintf("@%d", i+1), Name: "w", Win: Size{100, 30}, Panes: panes(
			Pane{ID: fmt.Sprintf("%%%d", i+1), X: 0, Y: 0, Width: 100, Height: 30, Command: "zsh", Path: "/tmp"})})
	}
	m := cardModel(120, 44, tiles...)
	for _, tl := range tiles {
		tl.Layout.Geometry.Position = Point{1, 1}
	}
	m.live.on = true
	m.relayout()
	now := snipT0.Add(time.Hour)
	for i, tl := range tiles {
		tl.Sig.Output = now.Unix()
		if i < 8 { // captured a while ago, but since then output
			tl.Screens = map[string]*Screen{tl.Panes[0].ID: {At: now.Add(-time.Minute), Activity: now.Unix() - 100}}
		}
	}
	got := m.wantedCaptures(now)
	if len(got) != maxCapturePanes {
		t.Fatalf("%d panes in a batch, want %d", len(got), maxCapturePanes)
	}
	// Never-captured panes (zero time) sort before the stale ones.
	if !got[0].last.IsZero() {
		t.Errorf("never-captured panes should lead: %+v", got[0])
	}
	for _, r := range got {
		if !r.last.IsZero() {
			t.Errorf("a stale pane %s was batched while never-captured panes waited", r.pane)
		}
	}
}

// The tmux call runs in the returned Cmd, never in Update, and one batch at a time.
func TestCaptureRunsOffTheEventLoop(t *testing.T) {
	m, _ := liveModel()
	runs := 0
	m.snip.run = func(args ...string) (string, error) { runs++; return fakeCapture(args), nil }
	m.clock = func() time.Time { return snipT0.Add(time.Hour) }
	_, cmd := m.Update(tick(snipT0.Add(time.Hour)))
	if runs != 0 {
		t.Fatalf("Update ran tmux itself (%d calls)", runs)
	}
	if cmd == nil {
		t.Fatal("Update returned no command: nothing would capture")
	}
	if !m.snip.busy {
		t.Error("a batch was started but not marked busy")
	}
	// A second event while the batch runs starts nothing.
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 44})
	if again := m.captureCmd(); again != nil {
		t.Error("a second batch started while one ran")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if c == nil {
				continue
			}
			if d, ok := c().(captureDone); ok {
				msg = d
			}
		}
	}
	d, ok := msg.(captureDone)
	if !ok {
		t.Fatalf("no captureDone among the command's messages: %T", msg)
	}
	if runs != 1 {
		t.Fatalf("%d tmux calls for two panes, want 1", runs)
	}
	m.Update(d)
	if m.snip.busy {
		t.Error("still busy after the result")
	}
	tile := m.Tiles[0]
	if s := tile.Screens["%1"]; s == nil || !reflect.DeepEqual(s.Lines, []string{"line one of %1", "", "  │ line two │  "}) {
		t.Errorf("screen not stored: %v %+v", s, s)
	}
	if !strings.Contains(ansi.Strip(m.view), "line two of") && !strings.Contains(ansi.Strip(m.view), "line two") {
		t.Errorf("the result was not drawn:\n%s", ansi.Strip(m.view))
	}
}

// A failed batch (a pane that has just gone) costs only that pane.
func TestFailedCaptureLosesOnlyItsPane(t *testing.T) {
	m, tile := liveModel()
	m.snip.run = func(args ...string) (string, error) {
		if len(args) > 12 { // the batch of two panes; one pane with colour is 11 words
			return "", fmt.Errorf("can't find pane: %%2")
		}
		if args[3] == "%2" {
			return "", fmt.Errorf("can't find pane: %%2")
		}
		return fakeCapture(args), nil
	}
	now := snipT0.Add(time.Hour)
	m.clock = func() time.Time { return now }
	cmd := m.captureCmd()
	m.takeCaptures(cmd().(captureDone))
	if s := tile.Screens["%1"]; s == nil || len(s.Lines) == 0 || !s.Failed.IsZero() {
		t.Errorf("the surviving pane lost its screen: %v", s)
	}
	if s := tile.Screens["%2"]; s == nil || s.Failed.IsZero() || len(s.Lines) != 0 {
		t.Errorf("the failed pane is not marked failed: %v", s)
	}
	now = now.Add(captureEvery * 2)
	tile.Sig.Output = now.Unix()
	reqs := m.wantedCaptures(now)
	if len(reqs) != 1 || reqs[0].pane != "%1" {
		t.Errorf("a failed pane should wait out its back-off: %+v", reqs)
	}
}

// Screens of panes that left the window are forgotten.
func TestScreensFollowThePanes(t *testing.T) {
	_, tile := liveModel()
	tile.Screens = map[string]*Screen{"%1": screenOf("a"), "%2": screenOf("b")}
	tile.setWindow(window{Size: tile.Win, Panes: tile.Panes[:1]})
	if _, ok := tile.Screens["%2"]; ok || tile.Screens["%1"] == nil {
		t.Errorf("screens after a pane left: %v", tile.Screens)
	}
}

// Against real tmux: one process captures two panes of a window, each screen is the
// pane's own text, and a pane that vanished mid-batch costs only itself.
func TestCaptureAgainstTmux(t *testing.T) {
	h := newCardServer(t)
	run := func(args ...string) string { t.Helper(); return h.run(t, args...) }
	w := run("new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.session,
		"printf 'alpha\\nbeta 界 gamma\\n\\n'; exec sleep 10000")
	run("split-window", "-d", "-h", "-t", w, "printf '\\033[31mred text\\033[0m\\n'; exec sleep 10000")
	h.server.ExpectedPID = ""
	pid := run("display-message", "-p", "#{pid}")
	var reqs []captureReq
	for _, p := range strings.Fields(run("list-panes", "-t", w, "-F", "#{pane_id}")) {
		reqs = append(reqs, captureReq{pane: p, window: w})
	}
	waitFor(t, "pane text", func() bool {
		out, _ := h.server.Run("capture-pane", "-p", "-t", reqs[0].pane)
		o2, _ := h.server.Run("capture-pane", "-p", "-t", reqs[1].pane)
		return strings.Contains(out, "gamma") && strings.Contains(o2, "red text")
	})
	shots, _ := runCaptures(h.server.Run, "tw-capture-test", pid, reqs)
	if len(shots) != 2 {
		t.Fatalf("%d screens, want 2: %q", len(shots), shots)
	}
	if got := screenRows(shots[reqs[0].pane]); !reflect.DeepEqual(got, []string{"alpha", "beta 界 gamma"}) {
		t.Errorf("first pane snippet %q", got)
	}
	if got := screenRows(shots[reqs[1].pane]); !reflect.DeepEqual(got, []string{"red text"}) {
		t.Errorf("second pane snippet %q (colour must not reach the text)", got)
	}
	// Server PID mismatch: the sections are dropped.
	if got, _ := runCaptures(h.server.Run, "tw-capture-test", "1", reqs); len(got) != 0 {
		t.Errorf("a different server's PID was accepted: %q", got)
	}
	// A pane that has just gone: the others still arrive.
	run("kill-pane", "-t", reqs[0].pane)
	shots, _ = runCaptures(h.server.Run, "tw-capture-test", pid, reqs)
	if _, gone := shots[reqs[0].pane]; gone || len(shots[reqs[1].pane]) == 0 {
		t.Errorf("after a pane vanished, shots = %q", shots)
	}
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}
