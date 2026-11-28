package canvas

import (
	"fmt"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// reviewModel is a map model over the harness's real tmux server, with no
// terminal of its own: tests call reconcile and gestures directly.
func reviewModel(t *testing.T, h *harness) (*Model, *time.Time) {
	t.Helper()
	host := h.must(t, "new-window", "-P", "-F", "#{window_id}", "-t", h.c.Session, "sleep 10000")
	now := time.Now()
	m := &Model{Context: h.c, Host: host, Instance: fmt.Sprint(time.Now().UnixNano()), Width: 187, Height: 53, Selected: -1, columns: 3, tileSize: Size{57, 21}}
	m.clock = func() time.Time { return now }
	return m, &now
}
func syncReview(t *testing.T, m *Model, now *time.Time) {
	t.Helper()
	*now = now.Add(time.Second)
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
}
func rawSize(t *testing.T, h *harness, w string) string {
	t.Helper()
	return h.must(t, "display-message", "-p", "-t", h.c.Session+":"+w, "#{window_width}x#{window_height}")
}

// geometry is every source window's and pane's identity and size, as tmux reports
// them: the thing the map must never change.
func (h *harness) geometry(t *testing.T) string {
	t.Helper()
	return h.must(t, "list-panes", "-s", "-t", h.c.Session, "-F", "#{window_id} #{window_width}x#{window_height} #{pane_id} #{pane_width}x#{pane_height}@#{pane_left},#{pane_top} pid=#{pane_pid}")
}

// play sends one event to the map the way the program loop does and runs the
// commands it returns: the select-window a click queues, and whatever else the map
// asks tmux to do. Timer commands (the pulse, the delayed save) are left unrun; each
// command gets a short time to answer, and any message it answers with goes back in.
// (The press helpers drop returned commands, so with them the map never speaks to
// tmux during a gesture: review L3.)
func play(m *Model, msg tea.Msg) {
	_, cmd := m.Update(msg)
	var runAll func(tea.Cmd)
	runAll = func(c tea.Cmd) {
		if c == nil {
			return
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- c() }()
		select {
		case out := <-done:
			switch x := out.(type) {
			case tea.BatchMsg:
				for _, sub := range x {
					runAll(sub)
				}
			case nil:
			default:
				m.Update(x)
			}
		case <-time.After(150 * time.Millisecond):
		}
	}
	runAll(cmd)
}

// The invariant of the whole rebuild: no command the map runs changes any
// window's size. Record every window before, step through the gestures that used
// to resize windows (zoom both ways through every rung, fit, pan, move, resize a
// card by its corner, select, remove and add back), and compare after each. The
// clicks run the commands they queue: each selecting click really makes its window
// current in Bob's session (the map's one command on his windows), and the test
// checks that it did, so it cannot pass without the map speaking to tmux.
func TestMapNeverResizesAnyWindow(t *testing.T) {
	h := newHarness(t)
	// A split window of its own size and one at a size no client gave it, so a
	// map that "fixed" sizes toward the tile or the client would show.
	h.must(t, "resize-window", "-t", h.c.Session+":"+h.windows[1], "-x", "120", "-y", "30")
	h.must(t, "split-window", "-d", "-v", "-t", h.c.Session+":"+h.windows[2], "sleep 10000")
	m, now := reviewModel(t, h) // adds the map's own host window: part of the baseline
	before := h.geometry(t)
	check := func(step string) {
		t.Helper()
		if got := h.geometry(t); got != before {
			t.Fatalf("after %s the windows changed:\n%s\nwas:\n%s", step, got, before)
		}
	}
	syncReview(t, m, now)
	m.compose()
	check("discovery")
	for i := 0; i < len(zoomSteps); i++ {
		m.zoomCentre(-1)
		syncReview(t, m, now)
		m.compose()
	}
	check("zooming out to 10%")
	for i := 0; i < len(zoomSteps); i++ {
		m.zoomCentre(1)
		syncReview(t, m, now)
		m.compose()
	}
	check("zooming in to 800%")
	m.resetZoom()
	m.fitAll()
	m.panBy(7, -3)
	syncReview(t, m, now)
	check("fit and pan")
	// Gestures through the real mouse path, with the commands they queue run. The
	// model needs a host session for a click to queue its select-window; the fake
	// one is put back before any read of tmux, which would look for its record.
	m.compose()
	m.HostSession = "$map-host"
	clicked := ""
	for _, tl := range m.Tiles {
		if !m.visible(tl) {
			continue
		}
		x, y := tl.at.X+3, 1+tl.at.Y+1
		play(m, ev(tea.MouseActionPress, tea.MouseButtonLeft, x, y))
		play(m, ev(tea.MouseActionMotion, tea.MouseButtonLeft, x+9, y+4))
		play(m, ev(tea.MouseActionRelease, tea.MouseButtonLeft, x+9, y+4))
		f := tl.frameSize()
		cx, cy := tl.at.X+f.Width-1, 1+tl.at.Y+f.Height-1
		play(m, ev(tea.MouseActionPress, tea.MouseButtonLeft, cx, cy))
		play(m, ev(tea.MouseActionMotion, tea.MouseButtonLeft, cx+6, cy+3))
		play(m, ev(tea.MouseActionRelease, tea.MouseButtonLeft, cx+6, cy+3))
		clicked = tl.ID
		m.compose()
	}
	m.HostSession = ""
	if clicked == "" {
		t.Fatal("no card was on screen to click")
	}
	if got := h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}"); got != clicked {
		t.Fatalf("the last click made %s current in the session, want %s: the map's select-window did not run", got, clicked)
	}
	syncReview(t, m, now)
	check("moving and resizing every card")
	m.setMapped(m.Tiles[1].ID, false)
	syncReview(t, m, now)
	m.setMapped(m.Tiles[1].ID, true)
	syncReview(t, m, now)
	check("removing a card and adding it back")
	// And a window's own size, set by someone else, shows on its card but never
	// follows the card.
	h.must(t, "resize-window", "-t", h.c.Session+":"+h.windows[3], "-x", "90", "-y", "20")
	before = h.geometry(t)
	syncReview(t, m, now)
	if m.tileByID(h.windows[3]).Win != (Size{90, 20}) {
		t.Errorf("the card did not pick up the window's new size: %v", m.tileByID(h.windows[3]).Win)
	}
	check("a window resized by someone else")
}

func TestReviewSessionOfWindowsMakesCards(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	syncReview(t, m, now)
	if len(m.Tiles) != len(h.windows) {
		t.Fatalf("%d cards for %d windows", len(m.Tiles), len(h.windows))
	}
	split := m.tileByID(h.windows[1])
	if len(split.Panes) != 2 || split.Win != (Size{187, 53}) {
		t.Fatalf("window %s: size %v panes %+v", split.ID, split.Win, split.Panes)
	}
	// The default card follows the window's shape: 187x53 at the grid's width.
	if got, want := split.Layout.Geometry.Reference, (Size{57, 16}); got != want {
		t.Errorf("default card size %v, want %v", got, want)
	}
}

func TestReviewFitContainsEveryFrame(t *testing.T) {
	for _, count := range []int{11, 20, 60} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			m := &Model{Width: 187, Height: 53, Selected: -1}
			for i := 0; i < count; i++ {
				m.Tiles = append(m.Tiles, &Tile{Layout: TileLayout{Geometry: Geometry{Point{1 + (i%3)*61, 1 + (i/3)*25}, Size{57, 21}}}})
			}
			m.fitAll()
			m.relayout()
			cw, ch := m.canvasSize()
			for i, tl := range m.Tiles {
				f := tl.frameSize()
				if tl.at.X < 0 || tl.at.Y < 0 || tl.at.X+f.Width > cw || tl.at.Y+f.Height > ch {
					t.Errorf("tile %d frame at %+v size %+v outside %dx%d (zoom %f)", i, tl.at, f, cw, ch, m.zoom())
				}
			}
		})
	}
}

// A card whose window has just gone is churn, never a failure: selecting it, or
// entering it, reads tmux again and the card goes, and the map keeps running.
func TestVanishedWindowNeverStopsTheMap(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	syncReview(t, m, now)
	victim := m.Tiles[2]
	h.must(t, "kill-window", "-t", h.c.Session+":"+victim.ID)
	// Entry: the window is gone by the time the map tries to go there.
	m.Away = true
	if cmd := m.entryFailed(fmt.Errorf("%w: %s", errWindowGone, victim.ID)); cmd != nil || m.Err != nil || m.Away {
		t.Fatalf("a vanished window stopped the map: cmd %v err %v away %v", cmd != nil, m.Err, m.Away)
	}
	if m.tileByID(victim.ID) != nil {
		t.Fatal("the card of the vanished window stayed")
	}
	// Selection: the queued select-window fails, and the answer is a reconcile.
	other := m.Tiles[0]
	m.HostSession = "$not-used-by-reconcile"
	m.selectAndRaise(other)
	if m.selectQueued != other.ID {
		t.Fatalf("selection did not queue its tmux command: %q", m.selectQueued)
	}
	m.HostSession = ""
	m.update(selectDone{fmt.Errorf("can't find window")})
	if m.Err != nil {
		t.Fatalf("a failed select-window stopped the map: %v", m.Err)
	}
	// Anything else that goes wrong on entry is still fatal.
	if cmd := m.entryFailed(fmt.Errorf("server exited")); cmd == nil || m.Err == nil {
		t.Fatal("a real failure was swallowed")
	}
}

// A click redraws before tmux hears of it: selecting only queues the command.
func TestSelectionQueuesItsTmuxCommand(t *testing.T) {
	m, _ := mouseModel()
	m.HostSession = "$1"
	m.Context.Session = "$0"
	_, cmd := m.Update(ev(tea.MouseActionPress, tea.MouseButtonLeft, 5, 3)) // a title bar press
	if m.selected() != m.Tiles[0] || m.selectQueued != "" || cmd == nil {
		t.Fatalf("press: selected %v queued %q cmd %v (the command must have been handed to the runtime, not run)", tid(m.selected()), m.selectQueued, cmd != nil)
	}
}
