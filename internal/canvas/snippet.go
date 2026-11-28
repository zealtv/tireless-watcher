package canvas

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Pane captures for the live near view and the agent detectors (near-snippets,
// 2026-11-22; the plain near snippets went with near-off-shows-mid, 2026-11-23).
//
// Bob agreed on 2026-11-22 to reverse the old rule against polling capture-pane,
// on condition that it stays bounded and measured. The bounds, each one a constant
// or one rule below:
//
//   - With agent detectors on (detect.go), a pane an enabled detector's Candidate
//     accepts is captured too, on any mapped card at any zoom, under the same
//     per-pane, per-batch and activity rules below; with them off, nothing here
//     changes.
//   - For drawing, only panes whose box shows a live screen are captured: a visible
//     card at the near level with the live near view on (zoom.go, minNearW x
//     minNearH; live.go), a bordered box with room (boxShowsLive), and Bob's client
//     on the map (nothing is captured while he is away).
//   - A pane is captured when its window shows output since the last capture
//     (Screen.due). tmux has no per-pane activity reading, only window_activity in
//     whole seconds, which the 1 Hz refresh already reads; so one busy pane makes
//     its window's other visible panes due too, and a capture taken in the same
//     second as the last output is taken once more after the second ends.
//   - No pane more often than captureEvery.
//   - One batch in flight, in a background tea.Cmd. All due panes go in ONE tmux
//     process, `display-message` and `capture-pane` pairs joined by ";".
//
// The cache: Tile.Screens holds, per pane, the visible screen as last captured
// (Screen.Lines, plain text, trailing blank rows cut, and Screen.Colour for the
// live near view). agent-detectors read Lines from there.

const (
	// captureEvery is the least time between two captures of one pane (1 Hz, the
	// brief's starting rate; see worker-result.md for the measurement).
	captureEvery = time.Second
	// captureBackoff is how long a pane whose capture failed is left alone.
	captureBackoff = 5 * time.Second
	// maxCapturePanes bounds one batch; the stalest panes go first, the rest wait
	// for the next second.
	maxCapturePanes = 32
	// maxScreenRows bounds the rows kept per pane.
	maxScreenRows = 200
)

// Screen is what the map last saw of one pane.
type Screen struct {
	Lines    []string  // the visible screen, one row each, plain text, trailing blank rows cut
	Colour   []string  // the same rows with the program's colours (SGR), only for a live near capture (live.go)
	Coloured bool      // the capture was made with colours (Colour may still be empty for a blank pane)
	At       time.Time // when the capture was issued
	Activity int64     // the window's window_activity (Unix seconds) at that time
	Failed   time.Time // when a capture of this pane last failed, for the back-off
	// Focus is the part of the screen the program named through @tw-focus while on
	// the alternate screen, in the screen's own cells (livefocus.go); zero for none.
	Focus Rect
}

// due says the pane should be captured now: never captured, or output since the
// last capture. activity is the window's current window_activity (0 when unread).
func (s *Screen) due(now time.Time, activity int64) bool {
	return s.dueEvery(now, activity, captureEvery)
}

// dueEvery is due with the least time between two captures given: captureEvery,
// or liveEvery for a busy pane on the live near view.
func (s *Screen) dueEvery(now time.Time, activity int64, every time.Duration) bool {
	if s == nil {
		return true
	}
	if !s.Failed.IsZero() && now.Sub(s.Failed) < captureBackoff {
		return false
	}
	if s.At.IsZero() {
		return true
	}
	if now.Sub(s.At) < every {
		return false
	}
	if activity > s.Activity {
		return true
	}
	// Output in the very second of the capture may have come after it, and
	// window_activity cannot say: look once more now that the second is over.
	return activity > 0 && s.Activity >= s.At.Unix()
}

// snippetState is the model's capture bookkeeping.
type snippetState struct {
	busy    bool // a batch is running; no second one starts
	nonce   string
	batches int // tmux processes started for captures, and panes in them (tests, measurement)
	panes   int
	// run replaces the tmux call in tests.
	run func(args ...string) (string, error)
}

// captureReq is one pane a batch is to capture.
type captureReq struct {
	pane, window string
	activity     int64
	colour       bool      // capture with the program's colours (the live near view, live.go)
	last         time.Time // when it was last captured (zero if never): the stalest go first
}

// captureDone is a batch's result, delivered to Update.
type captureDone struct {
	reqs  []captureReq
	shots map[string][]string // pane ID -> the screen's rows; absent when its capture failed
	focus map[string]string   // pane ID -> its @tw-focus value, read only on the alternate screen
	at    time.Time
}

// wantedCaptures lists the panes to capture now, stalest first, at most
// maxCapturePanes.
func (m *Model) wantedCaptures(now time.Time) []captureReq {
	if m.Away {
		return nil
	}
	var out []captureReq
	on := m.detectorsOn()
	for _, t := range m.Tiles {
		near := t.liveOn && m.visible(t) // only the live near view draws a pane's screen
		agents := len(on) > 0 && !t.Layout.OffMap
		if !near && !agents {
			continue
		}
		want := map[string]bool{} // pane IDs to capture on this card
		colour := map[string]bool{}
		if near {
			c := t.content()
			for _, b := range paneBoxes(t.Win, t.Panes, c.Width, c.Height) {
				if boxShowsLive(b) {
					want[b.p.ID] = true
					colour[b.p.ID] = true // the live near view draws the screen in colour
				}
			}
		}
		if agents {
			// An agent pane is read wherever its card is, mapped, at any zoom and off
			// screen: its state is on the card's title bar and in the top bar's counts.
			for i := range t.Panes {
				if agentCandidate(on, &t.Panes[i]) {
					want[t.Panes[i].ID] = true
				}
			}
		}
		for i := range t.Panes {
			id := t.Panes[i].ID
			if !want[id] {
				continue
			}
			s := t.Screens[id]
			every := captureEvery
			busy := colour[id] && t.Sig.Output >= now.Unix()-liveActiveSeconds
			if busy {
				every = liveEvery // a busy pane on the live near view: about 4 Hz
			}
			due := s.dueEvery(now, t.Sig.Output, every)
			// window_activity is read once a second and in whole seconds, so a busy
			// window's own "output since the last capture" test would stall for the rest
			// of each second: a busy pane is simply captured every liveEvery. A screen
			// read before the option went on has no colours yet: read it once more.
			if s != nil && s.Failed.IsZero() && !s.At.IsZero() && now.Sub(s.At) >= every && (busy || (colour[id] && !s.Coloured)) {
				due = true
			}
			if !due {
				continue
			}
			r := captureReq{pane: id, window: t.ID, activity: t.Sig.Output, colour: colour[id]}
			if s != nil {
				r.last = s.At
			}
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b captureReq) int { return a.last.Compare(b.last) })
	if len(out) > maxCapturePanes {
		out = out[:maxCapturePanes]
	}
	return out
}

// captureCmd starts a capture of the panes that are due, off the event loop, or
// returns nil when none is due or one is already running. It is safe to call after
// every event: the per-pane limit and the one-batch limit make it cheap.
func (m *Model) captureCmd() tea.Cmd {
	if m.snip.busy {
		return nil
	}
	run := m.snip.run
	if run == nil {
		s := m.Context.Server
		if s.Socket == "" && s.Path == "" {
			return nil // a model with no tmux behind it
		}
		s.ExpectedPID = "" // the server's PID rides in the output and is checked there
		run = s.Run
	}
	now := m.now()
	reqs := m.wantedCaptures(now)
	if len(reqs) == 0 {
		return nil
	}
	if m.snip.nonce == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		m.snip.nonce = "tw-capture-" + hex.EncodeToString(b)
	}
	m.snip.busy = true
	m.snip.batches++
	m.snip.panes += len(reqs)
	nonce, pid := m.snip.nonce, m.Context.ServerPID
	return func() tea.Msg {
		shots, focus := runCaptures(run, nonce, pid, reqs)
		return captureDone{reqs: reqs, shots: shots, focus: focus, at: now}
	}
}

// captureArgs is the one tmux invocation for a batch: for each pane a header line
// naming the server and the pane (so output is split on something the pane's own
// text cannot forge, and a restarted server is noticed), then its screen. While the
// pane is on the alternate screen the header also carries its @tw-focus option
// (livefocus.go), with everything but digits and commas removed inside tmux.
func captureArgs(nonce string, reqs []captureReq) []string {
	var args []string
	for i, r := range reqs {
		if i > 0 {
			args = append(args, ";")
		}
		args = append(args, "display-message", "-p", "-t", r.pane, nonce+" #{pid} #{pane_id} "+focusFormat, ";", "capture-pane", "-p")
		if r.colour {
			args = append(args, "-e")
		}
		args = append(args, "-t", r.pane)
	}
	return args
}

// runCaptures captures reqs in one tmux call. tmux stops a command list at its
// first error (a pane that has just gone), so if the batch fails each pane is
// tried by itself, on this background path, and the ones that fail are left out.
func runCaptures(run func(args ...string) (string, error), nonce, serverPID string, reqs []captureReq) (map[string][]string, map[string]string) {
	if out, err := run(captureArgs(nonce, reqs)...); err == nil {
		return parseCaptures(out, nonce, serverPID)
	} else if len(reqs) == 1 {
		return nil, nil
	}
	shots, focus := map[string][]string{}, map[string]string{}
	for _, r := range reqs {
		if out, err := run(captureArgs(nonce, []captureReq{r})...); err == nil {
			s, f := parseCaptures(out, nonce, serverPID)
			for id, rows := range s {
				shots[id] = rows
			}
			for id, v := range f {
				focus[id] = v
			}
		}
	}
	return shots, focus
}

// parseCaptures splits a batch's output into screens by pane, and the @tw-focus
// values the headers carried. A section whose header names another server, or
// carries no pane ID, is dropped.
func parseCaptures(out, nonce, serverPID string) (map[string][]string, map[string]string) {
	shots, focus := map[string][]string{}, map[string]string{}
	var rows []string
	cur := ""
	flush := func() {
		if cur != "" {
			shots[cur] = rows
		}
		cur, rows = "", nil
	}
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(line, nonce+" "); ok {
			flush()
			if f := strings.Fields(rest); (len(f) == 2 || len(f) == 3) && (serverPID == "" || f[0] == serverPID) && id(f[1], '%') {
				cur = f[1]
				if len(f) == 3 {
					focus[cur] = f[2]
				}
			}
			continue
		}
		if cur != "" {
			rows = append(rows, line)
		}
	}
	flush()
	return shots, focus
}

// takeCaptures stores a batch's results in the cards' screens and redraws the cards
// whose screen changed.
func (m *Model) takeCaptures(d captureDone) {
	m.snip.busy = false
	for _, r := range d.reqs {
		t := m.tileByID(r.window)
		if t == nil {
			continue
		}
		if t.Screens == nil {
			t.Screens = map[string]*Screen{}
		}
		s := t.Screens[r.pane]
		if s == nil {
			s = &Screen{}
			t.Screens[r.pane] = s
		}
		rows, ok := d.shots[r.pane]
		if !ok {
			s.Failed = d.at
			continue
		}
		focus := t.focusFor(r.pane, d.focus[r.pane], len(rows))
		// A coloured capture keeps its rows with their colours; everything else (the
		// detectors) reads the plain text of the same rows.
		var colour []string
		if r.colour {
			plain := make([]string, len(rows))
			for i, row := range rows {
				plain[i] = ansi.Strip(row)
			}
			lines := screenRows(plain)
			colour = slices.Clone(rows[:len(lines)])
			rows = plain
		}
		lines := screenRows(rows)
		if !slices.Equal(lines, s.Lines) || !slices.Equal(colour, s.Colour) || s.Coloured != r.colour || s.Focus != focus {
			t.Dirty, m.Dirty = true, true
		}
		*s = Screen{Lines: lines, Colour: colour, Coloured: r.colour, At: d.at, Activity: r.activity, Focus: focus}
	}
	// New screens may change what the detectors read; the cards' marks follow now,
	// not at the next 1 Hz look.
	if len(m.detectorsOn()) > 0 {
		m.detectAll()
		m.refreshStatuses()
	}
}

// pruneScreens forgets the screens of panes the window no longer has.
func (t *Tile) pruneScreens() {
	for id := range t.Screens {
		if !slices.ContainsFunc(t.Panes, func(p Pane) bool { return p.ID == id }) {
			delete(t.Screens, id)
		}
	}
}

// screenRows cuts the blank rows from the bottom of a captured screen and bounds
// what is kept.
func screenRows(rows []string) []string {
	n := len(rows)
	for n > 0 && strings.TrimSpace(rows[n-1]) == "" {
		n--
	}
	rows = rows[:n]
	if len(rows) > maxScreenRows {
		rows = rows[len(rows)-maxScreenRows:]
	}
	return slices.Clone(rows)
}

// String lets a Screen read well in test failures.
func (s *Screen) String() string {
	if s == nil {
		return "<nil>"
	}
	return fmt.Sprintf("screen(%d rows, at %v, activity %d)", len(s.Lines), s.At.Format(time.TimeOnly), s.Activity)
}
