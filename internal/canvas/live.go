package canvas

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// The live near view (2026-11-22, near-live-option, capture-based).
//
// Bob, 2026-11-22: "maybe having an option for live terminals in the near view might
// be a useful middle ground", "that option can be a toggle in the menu". A first
// build attached read-only tmux clients to the windows (branch near-live-viewer); it
// resized stale windows, cleared bells and broke `send-keys` from outside tmux, and
// Bob chose this capture-based shape instead (advice from Fable).
//
// A palette toggle, "Live near view", off by default and remembered in the layout
// file (layoutFile.LiveNear). With it off, a near card draws exactly as a mid card
// does, scaled to its size, and nothing here runs (near-off-shows-mid, 2026-11-23).
// With it on, a visible near card's panes are captured through snippet.go's path,
// and:
//
//   - its captures keep colour (`capture-pane -e`), and a pane box draws them as the
//     program drew them (drawLiveRows);
//   - a pane whose window showed output in the last liveActiveSeconds is captured
//     every liveEvery (about 4 Hz); quiet panes keep the normal rule (new output,
//     at most once a second, captureEvery);
//   - a box keeps one head line (its glance's badge line, else its title, else its command or
//     repository and branch) and gives every
//     other interior row to the captured screen, cropped to the box: from the left
//     edge, and ending at the newest output (liveTop). Every pane of a split shows.
//     A full-screen app that names a focus area shows that area instead (livefocus.go).
//
// No tmux client, session or window is created, so no window's size, bell or
// activity flag is touched: the only tmux reading is capture-pane.
const (
	// liveEvery is the least time between two captures of a busy pane: about 4 Hz.
	liveEvery = 250 * time.Millisecond
	// liveActiveSeconds is how recently (whole seconds, window_activity) a window
	// must have shown output for its panes to be captured at liveEvery.
	liveActiveSeconds = 2
	// minLiveRows is the fewest captured rows a box shows under its head line; a
	// box with less keeps the mid layout.
	minLiveRows = 2
)

// liveState is the model's setting and its one timer.
type liveState struct {
	on   bool
	wake bool // a liveTick is pending
}

// liveTick wakes the map for the next capture of a busy pane: nothing else would
// before the 1 Hz pulse.
type liveTick struct{}

// liveWake asks for a liveTick in liveEvery while a visible near card's window has
// shown output in the last liveActiveSeconds, so a busy pane is captured about four
// times a second. One timer at a time; none while no card draws live (the option off and no card
// filled), while Bob is away,
// or when every near window is quiet (the 1 Hz pulse still looks).
func (m *Model) liveWake() tea.Cmd {
	if m.live.wake || m.Away { // the filled card draws live even with the option off
		return nil
	}
	since := m.now().Unix() - liveActiveSeconds
	for _, t := range m.Tiles {
		if t.liveOn && t.Sig.Output >= since && m.visible(t) {
			m.live.wake = true
			return tea.Tick(liveEvery, func(time.Time) tea.Msg { return liveTick{} })
		}
	}
	return nil
}

// setLiveNear turns the option on or off and saves it. Cached screens are dropped so
// every near pane is read again at once, in colour when it goes on and plain when it
// goes off.
func (m *Model) setLiveNear(on bool) {
	if m.live.on == on {
		return
	}
	m.live.on = on
	for _, t := range m.Tiles {
		t.Screens = nil
	}
	m.markAll()
	_ = m.saveLayout()
}

// boxShowsLive says a bordered box has room for one head line and minLiveRows of
// the captured screen. A smaller box keeps the mid layout.
func boxShowsLive(b paneBox) bool {
	return b.w >= 6 && b.h-2 >= 1+minLiveRows
}

// liveTop is the first row of a screen n rows tall that a box h rows tall shows,
// given the screen's last row that holds anything (last, -1 for none): the box
// ends at that row, or starts at the top when everything fits.
func liveTop(n, h, last int) int {
	if last < 0 || last >= n {
		last = min(max(last, 0), n-1)
	}
	return max(0, last-h+1)
}

// cacheScreen lets a card's cache take a StyledString, measuring widths as the map does.
type cacheScreen struct{ *uv.Buffer }

func (cacheScreen) WidthMethod() uv.WidthMethod { return ansi.GraphemeWidth }

// drawLiveRows paints a pane's captured screen into the w x h cells at (x, y) of the
// card's cache: the program's own colours on the box's background, cut at the left
// edge of the box, ending at the newest row, or the app's focus area from its
// top-left corner. Before a coloured capture arrives it draws the plain rows.
func (t *Tile) drawLiveRows(x, y, w, h int, s *Screen) {
	var rows []string
	if s != nil {
		rows = s.Colour
		if rows == nil {
			rows = s.Lines
		}
	}
	bg := colourOf(paneBodyBg)
	top := liveTop(len(rows), h, len(rows)-1) // trailing blank rows are already cut
	if s != nil && s.Focus != (Rect{}) {
		rows, top = focusRows(rows, s.Focus, h) // the app's named area (livefocus.go)
	}
	for i := 0; i < h; i++ {
		area := uv.Rect(x, y+i, w, 1)
		if top+i < len(rows) {
			uv.NewStyledString(rows[top+i]).Draw(cacheScreen{&t.Cache}, area)
		}
		for j := 0; j < w; j++ {
			c := t.Cache.CellAt(x+j, y+i)
			switch {
			case c == nil || (top+i >= len(rows) && c.Content == ""):
				put(&t.Cache, x+j, y+i, " ", uv.Style{Bg: bg})
			case c.Style.Bg == nil && c.Width > 0:
				cell := *c
				cell.Style.Bg = bg
				t.Cache.SetCell(x+j, y+i, &cell)
			}
		}
	}
}
