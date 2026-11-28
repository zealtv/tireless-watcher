package canvas

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// Scripts reach the running map through tmux and one file, never a socket:
//
//   - `place <window> --right-of <origin>` sets the window option @tw-place on the
//     server in $TMUX. The map reads it in its one-second read, places the card the
//     way it places a new @tw-origin window, and unsets it. With no map running the
//     option waits for the next one.
//   - `cards [--json]` reads cards.json, which the running map keeps beside its
//     layout.json whenever its cards (or its camera) change.

const (
	placeOption   = "@tw-place"
	placeRightOf  = "right-of:"
	cardsFileName = "cards.json"
	cardsVersion  = 1
)

// scriptServer is the tmux server in $TMUX (the same reading reportHook makes: the
// value ends in ,server-pid,session-index, and the socket path may hold commas).
func scriptServer(env string) (tmux.Server, error) {
	parts := strings.Split(env, ",")
	if len(parts) < 3 || !filepath.IsAbs(strings.Join(parts[:len(parts)-2], ",")) {
		return tmux.Server{}, fmt.Errorf("not inside tmux: $TMUX does not name a server")
	}
	return tmux.Server{Path: strings.Join(parts[:len(parts)-2], ",")}, nil
}

// parsePlace reads `place <window> --right-of <origin>` (the flag may come first).
func parsePlace(args []string) (window, origin string, err error) {
	const usage = "usage: tireless-watcher place <window> --right-of <origin>   (window IDs, like @3)"
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--right-of":
			if i+1 >= len(args) || origin != "" {
				return "", "", errors.New(usage)
			}
			i++
			origin = args[i]
		case strings.HasPrefix(a, "--right-of="):
			if origin != "" {
				return "", "", errors.New(usage)
			}
			origin = strings.TrimPrefix(a, "--right-of=")
		default:
			rest = append(rest, a)
		}
	}
	if len(rest) != 1 || origin == "" {
		return "", "", errors.New(usage)
	}
	window = rest[0]
	if !id(window, '@') || !id(origin, '@') {
		return "", "", fmt.Errorf("window and origin must be window IDs like @3, got %q and %q", window, origin)
	}
	if window == origin {
		return "", "", fmt.Errorf("a card cannot sit beside itself (%s)", window)
	}
	return window, origin, nil
}

func runPlace(args []string) error {
	window, origin, err := parsePlace(args)
	if err != nil {
		return err
	}
	server, err := scriptServer(os.Getenv("TMUX"))
	if err != nil {
		return err
	}
	return requestPlace(server, window, origin)
}

// requestPlace sets the option on window; tmux refuses a window that does not exist.
func requestPlace(server tmux.Server, window, origin string) error {
	_, err := server.Run("set-option", "-w", "-t", window, placeOption, placeRightOf+origin)
	return err
}

// placeTarget is the origin window a @tw-place value names, or "" for a value this
// build does not understand.
func placeTarget(value string) string {
	if o, ok := strings.CutPrefix(strings.TrimSpace(value), placeRightOf); ok && id(o, '@') {
		return o
	}
	return ""
}

// applyPlacements moves each card whose window carries @tw-place beside the card
// that names, the way a new @tw-origin window is placed. A card's own size, and
// every tmux window's, stay as they were; Bob's moves after this stand. It returns
// the windows whose option to unset (every request is spent once read, understood or
// not, or a bad one would come back each second and undo Bob's moves), and whether
// any card moved.
func (m *Model) applyPlacements(windows []window) (spent []string, moved bool) {
	for _, w := range windows {
		if strings.TrimSpace(w.Place) == "" {
			continue
		}
		t := m.tileByID(w.ID)
		if t == nil {
			continue // the map's own window, or one it does not draw: leave the option
		}
		spent = append(spent, w.ID)
		parent := m.mappedTile(placeTarget(w.Place))
		if parent == nil || parent == t {
			continue
		}
		t.Layout.Geometry.Position = rightOf(parent)
		m.clearOverlaps(t)
		t.NewSpot = false
		t.born = time.Time{} // a late @tw-origin must not take the card from where it was asked to go
		t.Dirty, m.Dirty, moved = true, true, true
	}
	return spent, moved
}

// clearPlacements unsets @tw-place on the windows applyPlacements spent, after the
// layout holds their new places. A window that has gone meanwhile is not an error.
func (m *Model) clearPlacements(windows []string) {
	for _, w := range windows {
		args := []string{"set-option", "-wqu", "-t", w, placeOption}
		if m.tmuxRun != nil {
			_ = m.tmuxRun(args...)
		} else {
			_, _ = m.Context.Server.Run(args...)
		}
	}
}

// cardsFile is what the running map writes for `cards`: its process, and each card
// as it is held now (not as layout.json last saved it).
type cardsFile struct {
	Version int        `json:"version"`
	PID     int        `json:"pid"`
	Zoom    float64    `json:"zoom"`
	Cards   []cardInfo `json:"cards"`
}

// cardInfo is one card: its place and size in world cells (the layout's own), the
// camera zoom, and the detail it draws at that zoom. "near" shows only while the
// live near view is on; with it off a near-sized card draws as mid.
type cardInfo struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	X      int     `json:"x"`
	Y      int     `json:"y"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Zoom   float64 `json:"zoom"`
	Detail string  `json:"detail"`
	OffMap bool    `json:"offMap"`
}

func (m *Model) cardsInfo() cardsFile {
	z := m.zoom()
	f := cardsFile{Version: cardsVersion, PID: os.Getpid(), Zoom: z, Cards: []cardInfo{}}
	for _, t := range m.Tiles {
		g := t.Layout.Geometry
		detail := "mid"
		switch {
		case t.far:
			detail = "far"
		case t.liveOn:
			detail = "near"
		}
		f.Cards = append(f.Cards, cardInfo{ID: t.ID, Name: t.Name, X: g.Position.X, Y: g.Position.Y, Width: g.Reference.Width, Height: g.Reference.Height, Zoom: z, Detail: detail, OffMap: t.Layout.OffMap})
	}
	return f
}

// writeCards keeps cards.json current. It waits while a card is being dragged (the
// release writes it) and while a wheel burst is still settling (saveSoon's
// wheelSaveAt: Update's tail after the saveTick, or after any later event, writes it), writes only
// when the content changed, and replaces the file atomically like the layout. A
// failure is not worth a notice: a stale file is caught by `cards` through the
// writer's pid. (Fine zoom changes the zoom on every Shift + scroll event, and each
// write syncs twice; a Fable review on 2026-11-25 measured 12 writes a gesture.)
func (m *Model) writeCards() {
	if m.layout == nil || m.layout.path == "" {
		return
	}
	if m.drag.kind == dragMove || m.drag.kind == dragResize || m.drag.kind == dragPan {
		return
	}
	if m.now().Before(m.wheelSaveAt) {
		return
	}
	data, err := json.MarshalIndent(m.cardsInfo(), "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	if bytes.Equal(m.cardsLast, data) {
		return
	}
	dir := filepath.Dir(m.layout.path)
	if os.MkdirAll(dir, 0700) != nil || atomicLayout(filepath.Join(dir, cardsFileName), data) != nil {
		return
	}
	m.cardsLast = data
}

// removeCards withdraws the file as the map stops, so `cards` says no map at once.
func (m *Model) removeCards() {
	if m.layout != nil && m.layout.path != "" {
		_ = os.Remove(filepath.Join(filepath.Dir(m.layout.path), cardsFileName))
	}
}

var errNoMap = errors.New("no map is running for this session")

// readCards reads cards.json from a layout directory and checks its writer lives.
func readCards(dir string) (cardsFile, error) {
	var f cardsFile
	data, err := os.ReadFile(filepath.Join(dir, cardsFileName))
	if errors.Is(err, os.ErrNotExist) {
		return f, errNoMap
	}
	if err != nil {
		return f, err
	}
	if err = json.Unmarshal(data, &f); err != nil || f.Version != cardsVersion {
		return f, fmt.Errorf("unreadable cards file in %s", dir)
	}
	if e := syscall.Kill(f.PID, 0); f.PID <= 0 || e != nil && !errors.Is(e, syscall.EPERM) {
		return f, errNoMap // the map that wrote it has gone (it crashed, or was killed)
	}
	return f, nil
}

func runCards(args []string, out io.Writer) error {
	asJSON := false
	for _, a := range args {
		if a != "--json" {
			return fmt.Errorf("usage: tireless-watcher cards [--json]")
		}
		asJSON = true
	}
	server, err := scriptServer(os.Getenv("TMUX"))
	if err != nil {
		return err
	}
	state, err := defaultStateDir()
	if err != nil {
		return err
	}
	return printCards(server, os.Getenv("TMUX_PANE"), state, asJSON, out)
}

// printCards finds the map for the session pane is in (layouts are keyed by server
// and session, as the map keys them) and prints its cards.
func printCards(server tmux.Server, pane, state string, asJSON bool, out io.Writer) error {
	if !id(pane, '%') {
		return fmt.Errorf("$TMUX_PANE does not name a pane: run cards from inside tmux")
	}
	session, err := server.Run("display-message", "-p", "-t", pane, "#{session_id}")
	if err != nil {
		return err
	}
	dir, err := (Context{Server: server, Session: session}).layoutDir(state)
	if err != nil {
		return err
	}
	f, err := readCards(dir)
	if err != nil {
		return err
	}
	if asJSON {
		data, err := json.MarshalIndent(f, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s\n", data)
		return err
	}
	for _, c := range f.Cards {
		off := ""
		if c.OffMap {
			off = " off-map"
		}
		// The name comes last: it may hold spaces.
		fmt.Fprintf(out, "%s x=%d y=%d w=%d h=%d zoom=%s %s%s %s\n", c.ID, c.X, c.Y, c.Width, c.Height, strconv.FormatFloat(c.Zoom, 'g', -1, 64), c.Detail, off, c.Name)
	}
	return nil
}
