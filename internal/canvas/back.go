package canvas

import (
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// enterWindow switches Bob's client to the card's window natively, so tmux sizes
// it for his client as it always does. The destination is explicit; the saved
// camera and layout never move.
func (m *Model) enterWindow(t *Tile) tea.Cmd {
	if t == nil {
		return nil
	}
	keep, wasPrimary := m.set, t == m.selected()
	m.selectAndRaise(t)
	if wasPrimary {
		m.set = keep // Enter acts on the primary and leaves the set for when Bob is back (set.go)
	}
	m.selectQueued, m.selectPending = "", "" // entry selects the window itself, below
	_ = m.saveLayout()
	if m.onEnter != nil {
		m.onEnter(t)
		return nil
	}
	if m.HostSession == "" {
		return nil // model-only callers have no client to hand back
	}
	if err := m.Context.selectWindow(t.ID); err != nil {
		return m.entryFailed(err)
	}
	return m.backToWindow(t.ID)
}

// defaultEntryDelay is how long after the second press of a double-click the map
// waits before it switches Bob's client to the window. With mouse on, tmux itself
// reads the pair as a double-click, but only when its own timer (about 300 ms, with no
// option to change it in tmux 3.7b) runs out, and it then runs its DoubleClick1Pane
// binding in whichever window is current: select the word under the pointer, copy it
// into a tmux buffer, flash copy mode, or send a double-click to a program that asked
// for the mouse. Switching first lands all of that in Bob's own window, so the map
// waits until tmux has run it on the map. (Measured by the mid-stitch review,
// 2026-11-22: a switch 50 to 200 ms after the second click copied the word under the
// pointer; one at 500 ms left nothing.)
const defaultEntryDelay = 350 * time.Millisecond

// enterAfterClick enters t for a gesture made with a click: the Focus button (it was
// also a row of the ≡ menu, before the palette). tmux reads any two presses within its double-click time as a
// double-click, whatever they hit, so a click on a card followed within that time by
// a click on Focus or a menu row ends in the same DoubleClick1Pane run in Bob's own
// window that enterSoon exists to avoid (found 2026-11-22: TestNativeEntryAndBinding-
// ReturnEndToEnd began failing on master once its select-then-menu-click gap fell
// under 300 ms; tmux copied blank lines, put the pane in copy mode and took the
// prefix key). When the latest two presses were that close, wait the timer out as a
// double-click does; otherwise enter at once, as before. A key (Enter in the menu)
// has no recent press of its own and enters at once.
func (m *Model) enterAfterClick(t *Tile) tea.Cmd {
	if t != nil && m.tmuxMayReadDoubleClick() {
		return m.enterSoon(t)
	}
	return m.enterWindow(t)
}

// tmuxMayReadDoubleClick says the latest mouse press came close enough after the one
// before it for tmux to count a double-click, and tmux's timer has not yet run out.
func (m *Model) tmuxMayReadDoubleClick() bool {
	return !m.prevPressAt.IsZero() && m.pressAt.Sub(m.prevPressAt) < doubleClickGap && m.now().Sub(m.pressAt) < defaultEntryDelay
}

// enterMsg ends the wait that enterSoon began.
type enterMsg struct{ gen int }

// enterSoon enters t after tmux's double-click timer, counted from the second
// press, and marks the card at once so the double-click visibly took.
func (m *Model) enterSoon(t *Tile) tea.Cmd {
	delay := m.entryDelay
	if delay == 0 {
		delay = defaultEntryDelay
	}
	wait := delay - m.now().Sub(m.pressAt)
	if delay < 0 || wait <= 0 {
		return m.enterWindow(t)
	}
	m.cancelEntry()
	m.entering, t.entering = t, true
	t.Dirty, m.Dirty = true, true
	gen := m.enterGen
	return tea.Tick(wait, func(time.Time) tea.Msg { return enterMsg{gen} })
}

// cancelEntry drops a pending entry and its marker.
func (m *Model) cancelEntry() {
	if m.entering != nil {
		m.entering.entering = false
		m.entering.Dirty, m.Dirty = true, true
		m.entering = nil
	}
	m.enterGen++
}

func (m *Model) backToTmux() tea.Cmd { return m.backToWindow("") }

func (m *Model) backToWindow(window string) tea.Cmd {
	// The model, geometry and host process remain alive for an immediate return.
	m.Away = true
	r, err := m.Context.readHost(m.HostSession)
	if err == nil {
		var returned bool
		returned, err = m.Context.returnClientTo(m.HostSession, r, window)
		if returned {
			_, err = m.Context.Server.Run("display-message", "-c", r.Client, reopenMessage)
		}
	}
	if err != nil {
		return m.entryFailed(err)
	}
	return nil
}

// entryFailed handles a failed entry, which is one of three things. A window that left
// the session since the map last looked is ordinary churn: stay on the map and read
// tmux now. A timeout is a stalled read like any other: stay, say so, and count it
// toward the five that end the map (reviewer L7, 2026-11-26: it ended the map at the
// first). Anything else is real and stops the map.
func (m *Model) entryFailed(err error) tea.Cmd {
	if errors.Is(err, tmux.ErrTimeout) {
		m.Away = false // the next read says where the client is
		if e := m.guarded(func() error { return stalled(err) }); e != nil {
			m.Err = e
			return tea.Quit
		}
		return nil
	}
	if errors.Is(err, errWindowGone) {
		m.Away = false
		if e := m.reconcile(); e != nil {
			m.Err = e
			return tea.Quit
		}
		m.nextRefresh = m.now().Add(time.Second)
		return nil
	}
	m.Err = err
	return tea.Quit
}
