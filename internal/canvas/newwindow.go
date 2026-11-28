package canvas

import (
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// New window from the map: one action with two ways in (the `c` key and the palette's
// "New window" row; the bar's "+ New" button went on 2026-11-26).
//
// Bob decided on 2026-11-23: `c`, as tmux's prefix-c; stay on the map with the new
// card selected; no name prompt (rename later from the palette); start in the selected
// card's active pane's directory, else the session default.
//
// Two keys (window-tree, Bob's decision 26, 2026-11-26): `c` makes a top-level window,
// `C` a child of the selected window.
//
// The window is made in Bob's session (qualified by its ID, as Kill is; never the
// tool's view session), detached, so his client does not move. With a card selected
// the same tmux command line also tags the new window, so that placement puts its card
// where it belongs:
//
//   - `c` sets @tw-place to right-of the selected window: a one-shot request the map
//     applies at its next reading and unsets (script.go). It does not set @tw-origin,
//     which would nest the window under the selected one in the tree (tree.go).
//   - `C` sets @tw-parent to the selected window, and @tw-place to right-of the card at
//     the end of that window's row (its rightmost child, else the window itself), so the
//     new card lands after its siblings. It sets no @tw-origin either: @tw-parent alone
//     says whose the window is, and an origin the map wrote for placement would read as
//     belonging once the parent had gone (review M1, 2026-11-26). setParentArgs is the
//     one place the map writes @tw-parent: on a window it has just made, and when Bob drops a
//     sidebar row (sidebar_drag.go); the palette will write it through the same function.
//
// The window is made at an explicit index, one past the session's highest, so that
// `set -w` in the same line names it surely: a bare target such as `$` (the last
// window) would tag another window whenever tmux filled a gap in the numbering instead.

// newWindowDone reports the command: the new window's ID, or why there is none.
type newWindowDone struct {
	id  string
	err error
}

// newWindowArgs is the tmux command line (one argv, the commands joined by ";")
// that creates the window. sel is the selected card, or nil; index is the window
// index to make it at, used only with a selection (without one tmux picks it). With
// child set, the window is made a child of sel. Its card is asked to sit right of the
// window `after` (sel for `c`, the end of sel's row for `C`); with `after` empty (placement
// is "free") it asks for nothing and the free lane takes the card.
func newWindowArgs(session string, sel *Tile, index int, child bool, after string) []string {
	args := []string{"new-window", "-d", "-P", "-F", "#{window_id}"}
	if sel == nil {
		return append(args, "-t", session+":")
	}
	if dir := activePanePath(sel); dir != "" {
		// -c expands formats, as rename-window's name does.
		args = append(args, "-c", escapeFormat(dir))
	}
	target := session + ":" + strconv.Itoa(index)
	args = append(args, "-t", target)
	if child {
		args = append(args, ";")
		args = append(args, setParentArgs(target, sel.ID)...)
	}
	if after == "" {
		return args
	}
	return append(args, ";", "set-option", "-w", "-t", target, placeOption, placeRightOf+after)
}

// setParentArgs is the tmux command that makes window a child of parent: the one place
// the map writes @tw-parent. The parent is an exact window ID, or parentNone to declare the
// window top-level (tree.go); the window an ID or a session-qualified target.
func setParentArgs(window, parent string) []string {
	return []string{"set-option", "-w", "-t", window, "@tw-parent", parent}
}

// rowEnd is the card a new child of t goes after: t's rightmost child, else t. That is
// the end of t's row, whatever order Bob has dragged the cards into.
func (m *Model) rowEnd(t *Tile) *Tile {
	end := t
	for _, c := range m.family().children(t) {
		if end == t || c.Layout.Geometry.Position.X >= end.Layout.Geometry.Position.X {
			end = c
		}
	}
	return end
}

// activePanePath is the directory of t's active pane, or of its first pane that has
// one; empty if tmux gave none.
func activePanePath(t *Tile) string {
	for _, p := range t.Panes {
		if p.Active && p.Path != "" {
			return p.Path
		}
	}
	for _, p := range t.Panes {
		if p.Path != "" {
			return p.Path
		}
	}
	return ""
}

// runTmuxOut is runTmux for a command whose output matters, by its own seam.
func (m *Model) runTmuxOut(args ...string) (string, error) {
	if m.tmuxOut != nil {
		return m.tmuxOut(args...)
	}
	return m.Context.Server.Run(args...)
}

// newWindow makes a window in Bob's session, off the event loop. The selection is
// read now, on the loop, so a card clicked while tmux works does not change the
// command.
func (m *Model) newWindow() tea.Cmd { return m.newWindowAs(false) }

// newChildWindow is `C`: newWindow, as a child of the selected window. With nothing
// selected there is no parent to name, and it makes a top-level window as `c` does
// (newWindowArgs reads child only with a selection).
func (m *Model) newChildWindow() tea.Cmd { return m.newWindowAs(true) }

func (m *Model) newWindowAs(child bool) tea.Cmd {
	session := m.Context.Session
	var sel *Tile
	after := ""
	if t := m.selected(); t != nil {
		c := *t // the fields the command reads, fixed before the goroutine runs
		c.Panes = append([]Pane(nil), t.Panes...)
		sel = &c
		after = t.ID
		if child {
			after = m.rowEnd(t).ID
		}
		if m.placement == "free" {
			after = "" // TW_NEW_WINDOW_PLACEMENT=free: new cards take the free lane, as docs/reference.md says "always"
		}
	}
	return func() tea.Msg {
		index := 0
		if sel != nil {
			out, err := m.runTmuxOut("list-windows", "-t", session, "-F", "#{window_index}")
			if err != nil {
				return newWindowDone{err: err}
			}
			index = nextIndex(out)
		}
		out, err := m.runTmuxOut(newWindowArgs(session, sel, index, child, after)...)
		if err != nil {
			return newWindowDone{err: err}
		}
		// -P prints the new window's ID first; the tag command prints nothing.
		return newWindowDone{id: strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])}
	}
}

// nextIndex is one past the highest window index in a list-windows reading.
func nextIndex(out string) int {
	next := 0
	for _, f := range strings.Fields(out) {
		if n, err := strconv.Atoi(f); err == nil && n >= next {
			next = n + 1
		}
	}
	return next
}

// newWindowMade reads tmux at once, so the card appears now rather than at the next
// pulse, and selects it as a click would. That queues the same select-window a click
// does, in Bob's session and no client: his client stays on the map (Selection keeps
// his session's active window in step; native-focus). A failed command, or a window
// that went again at once, is no error: tmux says what the cards should be.
func (m *Model) newWindowMade(x newWindowDone) error {
	if e := m.reconcile(); e != nil {
		return e
	}
	m.nextRefresh = m.now().Add(time.Second)
	if t := m.tileByID(x.id); x.err == nil && t != nil && !t.Layout.OffMap {
		m.step(t) // as a click does; the view pans by the least, not to the centre
	}
	if !m.Away {
		m.compose()
	}
	return nil
}
