package canvas

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// Context identifies one invoking client, its server incarnation and session.
// No operation infers a current server from TMUX or a default socket.
type Context struct {
	Server                                tmux.Server
	ServerPID, Session, Client, ClientPID string
}

func id(s string, prefix byte) bool {
	if len(s) < 2 || s[0] != prefix {
		return false
	}
	_, e := strconv.ParseUint(s[1:], 10, 64)
	return e == nil
}

// clientLocation says which session and window the invoking client shows. It costs
// one tmux process: the server's PID rides in every row (#{pid}), so the check that
// this is still the same server incarnation needs no call of its own. (Server.Run
// with ExpectedPID would spend a second process on it.)
func (c Context) clientLocation() (string, string, error) {
	if !id(c.Session, '$') || c.Client == "" || c.ServerPID == "" || c.ClientPID == "" {
		return "", "", fmt.Errorf("explicit server PID, session ID and invoking client identity required")
	}
	server := c.Server
	server.ExpectedPID = ""
	rows, e := server.Run("list-clients", "-F", "#{pid}\t#{client_name}\t#{client_pid}\t#{session_id}\t#{window_id}")
	if e != nil {
		return "", "", stalled(e)
	}
	for _, r := range strings.Split(rows, "\n") {
		p := strings.Split(r, "\t")
		if len(p) != 5 {
			continue
		}
		if p[0] != c.ServerPID {
			return "", "", fmt.Errorf("server incarnation changed")
		}
		if p[1] == c.Client && p[2] == c.ClientPID {
			return p[3], p[4], nil
		}
	}
	return "", "", fmt.Errorf("invoking client detached or replaced")
}
func (c Context) Validate() (string, error) {
	sid, window, e := c.clientLocation()
	if e != nil {
		return "", e
	}
	if sid != c.Session {
		r, e := c.readHost(sid)
		if errors.Is(e, tmux.ErrTimeout) {
			return "", stalled(e) // tmux not answering says nothing about who owns the session (reviewer M1, 2026-11-27)
		}
		if e != nil || r.Source != c.Session || r.Scope != c.scope() {
			return "", fmt.Errorf("invoking client changed session")
		}
	}
	return window, nil
}
func (c Context) scope() string {
	// Local server PIDs are unique across sockets. Use the validated incarnation
	// rather than the spelling of its endpoint (-L name and -S path are aliases).
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.ServerPID+"\x00"+c.Session)))[:24]
}

// errWindowGone says a card's window has left the session since the map last
// looked. It is never fatal: the map reads tmux again and the card goes.
var errWindowGone = errors.New("window left invoking session")

func (c Context) validateWindow(window string) error {
	if _, e := c.Validate(); e != nil {
		return e
	}
	rows, e := c.windows()
	if e != nil {
		return e
	}
	found := false
	for _, w := range rows {
		if w.ID == window {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("%w: %s", errWindowGone, window)
	}
	return nil
}

func (c Context) selectWindow(window string) error {
	if e := c.validateWindow(window); e != nil {
		return e
	}
	_, e := c.Server.Run("select-window", "-t", c.Session+":"+window)
	return e
}

// handoff makes the invoking client current for native latest-client sizing,
// including when another client shares its session. Session selection alone
// can leave the source window at its last size.
func (c Context) handoff(window string) error {
	if e := c.validateWindow(window); e != nil {
		return e
	}
	_, e := c.Server.Run("switch-client", "-c", c.Client, "-t", c.Session+":"+window)
	return e
}

// window is one window of the invoking session as the map reads it: identity,
// plus the status readings that come in the same tmux call.
type window struct {
	ID, Name     string
	Index        int
	Active, Last bool
	Origin       string // the window ID its @tw-origin option names, or "" (see parentFor)
	Parent       string // the window ID its @tw-parent option names, parentNone, or "" (see buildTree)
	Place        string // its @tw-place option: a script's request to move the card (script.go), or ""
	Zoomed       bool   // a pane fills the window (resize-pane -Z); window_layout still shows the tiling
	Size         Size   // the window's own size, from window_layout; zero if the layout would not parse
	Panes        []Pane // in layout order
	Signals
}

// windows reads every window of the session with one tmux command. list-panes -s
// gives window formats (evaluated for the winlink in this session) and pane
// formats together, so status and the card's panes cost no extra process. The
// final sentinel keeps Server.Run's output trimming away from literal names ending
// in spaces. Pane rows fold into their window: a window is dead if any of its
// panes is. Windows keep list order, panes keep the window layout's order.
func (c Context) windows() ([]window, error) {
	rows, e := c.Server.Run("list-panes", "-s", "-t", c.Session, "-F", windowFormat)
	if e != nil {
		return nil, stalled(e)
	}
	return parseWindows(rows), nil
}

// A field of the pane row, by name. The row is one tmux format per field, joined by
// tabs; every reader says which field it wants by these names, so adding, dropping
// or moving a field is one edit to fieldFormats and no index anywhere shifts (the
// review found the row parsed by position: a worker had to renumber every reader by
// hand when one field went, one-voice-per-window, 2026-11-26).
type field int

const (
	fWindowID field = iota
	fBell
	fActivity
	fPaneDead
	fStatus
	fStatusText
	fWindowIndex
	fWindowActive
	fWindowLast
	fWindowName
	fPaneID
	fPaneActive
	fCommand
	fTitle
	fPath
	fLayout
	fFloating
	fZoomed
	fOrigin
	fNote
	fStatusAt
	fWake
	fPlace
	fMeters
	fIdle
	fWidget
	fParent
	fGlanceFar
	fGlanceMid
	nFields
)

// fieldFormats is the tmux format of each field. An array keyed by name, so the
// order here is free; TestEveryPaneFieldHasAFormat holds it complete. window_layout
// carries commas but never a tab; user options and pane text go through ctrlFree.
var fieldFormats = [nFields]string{
	fWindowID:     "#{window_id}",
	fBell:         "#{window_bell_flag}",
	fActivity:     "#{window_activity}",
	fPaneDead:     "#{pane_dead}",
	fStatus:       ctrlFree("@tw_status"),
	fStatusText:   ctrlFree("@tw_status_text"),
	fWindowIndex:  "#{window_index}",
	fWindowActive: "#{window_active}",
	fWindowLast:   "#{window_last_flag}",
	fWindowName:   "#{q:window_name}",
	fPaneID:       "#{pane_id}",
	fPaneActive:   "#{pane_active}",
	fCommand:      ctrlFree("pane_current_command"),
	fTitle:        ctrlFree("pane_title"),
	fPath:         ctrlFree("pane_current_path"),
	fLayout:       "#{window_layout}",
	fFloating:     "#{pane_floating_flag}",
	fZoomed:       "#{window_zoomed_flag}",
	fOrigin:       ctrlFree("@tw-origin"),
	fNote:         ctrlFree("@tw_note"),
	fStatusAt:     ctrlFree("@tw_status_at"),
	fWake:         ctrlFree("@tw_wake"),
	fPlace:        ctrlFree("@tw-place"),
	fMeters:       ctrlFree("@tw-meters"),
	fIdle:         ctrlFree("@tw-idle"),
	fWidget:       ctrlFree("@tw-widget"),
	fParent:       ctrlFree("@tw-parent"),
	fGlanceFar:    ctrlFree("@tw-glance-far"),
	fGlanceMid:    ctrlFree("@tw-glance-mid"),
}

// sentinel ends every row, so Server.Run's trimming never eats a field that ends in
// spaces.
const sentinel = "."

// windowFields is how many tab-separated fields a row has: the named ones and the
// sentinel.
const windowFields = int(nFields) + 1

// windowFormat is the one row per pane that windows reads: the window's fields,
// then the pane's, then the sentinel.
var windowFormat = strings.Join(fieldFormats[:], "\t") + "\t" + sentinel

func parseWindows(rows string) []window { return parseWindowsAt(rows, time.Now()) }

// parseWindowsAt reads rows as of now, which ages each pane's work report (voice.go).
func parseWindowsAt(rows string, now time.Time) []window {
	var out []window
	at := map[string]int{}
	pending := map[string][]Pane{} // panes in row order, until the window's layout orders them
	layouts := map[string]string{}
	for _, r := range strings.Split(rows, "\n") {
		p := strings.SplitN(r, "\t", windowFields)
		if len(p) != windowFields || p[windowFields-1] != sentinel || !id(p[fWindowID], '@') {
			continue
		}
		wid := p[fWindowID]
		dead := p[fPaneDead] == "1"
		pane := Pane{ID: p[fPaneID], Active: p[fPaneActive] == "1", Dead: dead, Command: p[fCommand], Title: cleanPaneTitle(p[fTitle], p[fCommand]), Path: p[fPath], Float: p[fFloating] == "1", Meters: p[fMeters],
			Status: p[fStatus], StatusText: p[fStatusText], Note: p[fNote], StatusAt: p[fStatusAt], Wake: p[fWake],
			Idle: p[fIdle], Widget: strings.TrimSpace(p[fWidget]) != "", GlanceFar: p[fGlanceFar], GlanceMid: p[fGlanceMid]}
		pane.readGlance()
		pending[wid] = append(pending[wid], pane)
		if i, seen := at[wid]; seen {
			out[i].Dead = out[i].Dead || dead
			continue
		}
		output, _ := strconv.ParseInt(p[fActivity], 10, 64)
		index, _ := strconv.Atoi(p[fWindowIndex])
		at[wid] = len(out)
		layouts[wid] = p[fLayout]
		out = append(out, window{Zoomed: p[fZoomed] == "1", Origin: p[fOrigin], Parent: p[fParent], Place: p[fPlace], ID: wid, Name: unquoteFormat(p[fWindowName]), Index: index, Active: p[fWindowActive] == "1", Last: p[fWindowLast] == "1", Signals: Signals{Known: true, BellFlag: p[fBell] == "1", Dead: dead, Output: output}})
	}
	for i := range out {
		out[i].Size, out[i].Panes = arrangePanes(layouts[out[i].ID], pending[out[i].ID])
		out[i].speak(now) // the window's report is its speaking pane's (voice.go)
	}
	return out
}

// arrangePanes gives each pane its rectangle from the window's layout string, in
// layout order. A layout that will not parse, or that does not match the panes
// tmux listed, falls back to equal rows in the window's list order, so a card
// still shows every pane.
func arrangePanes(layout string, panes []Pane) (Size, []Pane) {
	l, err := parseWindowLayout(layout)
	if err == nil {
		byID := map[string]Pane{}
		for _, p := range panes {
			byID[p.ID] = p
		}
		out := make([]Pane, 0, len(l.Panes))
		for _, r := range l.Panes {
			p, ok := byID[r.ID]
			if !ok {
				err = fmt.Errorf("layout names pane %s, which tmux did not list", r.ID)
				break
			}
			p.X, p.Y, p.Width, p.Height = r.X, r.Y, r.Width, r.Height
			p.Float = p.Float || r.Float
			out = append(out, p)
		}
		if err == nil && len(out) == len(panes) {
			// Floating panes draw over the tiled ones: last, in their own order.
			sort.SliceStable(out, func(i, j int) bool { return !out[i].Float && out[j].Float })
			return Size{l.Width, l.Height}, out
		}
	}
	n := len(panes)
	out := make([]Pane, n)
	for i, p := range panes {
		p.X, p.Y, p.Width, p.Height = 0, i*10, 80, 9
		out[i] = p
	}
	if n == 0 {
		return Size{}, out
	}
	return Size{80, n*10 - 1}, out
}

// ctrlFree expands a user option with every terminal control character (tab,
// newline, escape and the rest) turned into a space inside tmux, so a program's
// text cannot break the tab-separated rows or smuggle a row of its own.
func ctrlFree(option string) string { return "#{s/[\x01-\x1f\x7f]/ /:" + option + "}" }

// readStall marks a read of tmux that timed out (Server.Run gives each command three
// seconds): the server is stopped or swamped. It says nothing about who owns the
// map, so a reconcile retries it at the next pulse and gives up only after
// maxReadFailures in a row. An error tmux itself gave (the session is gone, no server
// is running) and a failed ownership check (a changed host record, server
// incarnation or client) are not readStalls and still end the map at once.
type readStall struct{ error }

func (e readStall) Unwrap() error { return e.error }

// stalled marks e as a readStall if it is a timeout, and returns it unchanged otherwise.
func stalled(e error) error {
	if errors.Is(e, tmux.ErrTimeout) {
		return readStall{e}
	}
	return e
}

// maxReadFailures is how many reads in a row may time out before the map quits. A
// timed-out read holds the map for three seconds and the pulse is a second, so five
// is about twenty seconds of a server that will not answer: long enough to ride out
// a stopped or swamped server (the review's probe stopped one for 4.5 s), short
// enough that a map whose server has really hung does not sit there for ever.
const maxReadFailures = 5
