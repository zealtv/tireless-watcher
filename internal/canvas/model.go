package canvas

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
)

// Tile is one window's card (card.go has the overview). Everything on it comes
// from tmux formats or the layout file; nothing on it is a client of the window.
type Tile struct {
	ID, Name    string
	WindowIndex int
	NewSpot     bool // an automatically placed window without a detected parent
	// born, placed and tagged serve the late-tag rule (membership.go): when the card
	// was placed, or restored from the layout, by a reading made after discovery, the
	// geometry it was given, and the @tw-origin the window carried then. Zero for a
	// card from the first reading, and for one that sits off the map.
	born   time.Time
	placed Geometry
	tagged string
	// origin and parent are the @tw-origin and @tw-parent the window carries now.
	// Placement reads origin one step; everything else reads the tree built from both
	// (tree.go). originName is the name of the window's parent in that tree, which the
	// title shortens against (title.go).
	origin, parent, originName string
	entering                   bool // its double-click entry is waiting (drawn with an arrow)
	first                      bool // the filter's first match: the card Enter would enter (keys.go)
	member                     bool // in the selection set as last drawn (set.go)
	setPrimary                 bool // the primary of a selection set as last drawn: a far card marks it (set.go)
	Layout                     TileLayout
	// Win is the window's own size and Panes its panes, as tmux last said (see
	// Context.windows). The card draws them; the window never follows the card.
	Win    Size
	Panes  []Pane
	Zoomed bool // a pane fills the window: the boxes show the tiling underneath
	Dirty  bool
	// asOf is the time refreshStatus last judged the card at: a pane's box reads a sleep
	// as overdue by it (paneKind), where it cannot ask the clock.
	asOf  time.Time
	Cache uv.Buffer
	// Preview is the card's content size a resize drag would apply when released.
	// The frame draws at this size while the drag is held.
	Preview *Size
	// Status chrome (status.go): the latest tmux readings, what counts as viewed,
	// and the status they add up to.
	Sig    Signals
	Seen   Seen
	Status Status
	// Layout, derived from zoom and pan by relayout (zoom.go): where the card's
	// top-left sits on the canvas (may be negative), its displayed content size,
	// and the size of the far rectangle drawn when it is zoomed out below the
	// minimum (far: name and mark only).
	at       Point
	disp     Size
	rectSize Size
	far      bool
	near     bool // drawn at least minNearW x minNearH: the live near view applies (live.go)
	liveOn   bool // near, and the live near view is on (live.go): boxes draw coloured screens
	// Screens is the recent-screen cache: what each pane showed when the map last
	// captured it, by pane ID (snippet.go). Only live near cards and detector panes are
	// captured. It is what the live near view draws from and what agent-detectors read.
	Screens map[string]*Screen
	// Agents is what the enabled detectors read from each pane (detect.go), by pane
	// ID; nil while detectors are off or no pane is an agent.
	Agents map[string]AgentState
}
type Model struct {
	layout                 *layoutStore
	discovered             bool
	activeWindow           string
	placement              string
	wheelSaveAt            time.Time
	Context                Context
	Host, Origin, Instance string
	HostSession            string
	DetachOnQuit           bool
	Sessions               []session
	NextSession            string // palette destination, opened after this map's cleanup
	Tiles                  []*Tile
	Viewport               Viewport
	Selected               int             // the selected card's index in Tiles, or -1 for none
	set                    map[string]bool // the selection set: window IDs beside the primary (set.go)
	recent                 []string        // window IDs selected before the current one, latest last (b, jump.go)
	attn                   attnMark        // where the last a left the selection (jump.go)
	Away, Dirty            bool            // Away: Bob's client shows another tmux window, so the map is not on screen
	Silence                time.Duration   // quiet time that counts as silent; zero turns it off
	shown                  string          // the window Bob's client shows
	Width, Height          int
	view                   string
	Err                    error
	nextRefresh            time.Time
	git                    gitCache
	glanceFiles            glanceFiles // the panes' glance files, read with each reading (glancefile.go)
	nextSlot, columns      int
	gridY, gridRowH        int // the first grid: where the current row starts and how tall it is so far
	tileSize               Size
	nextZ                  uint64
	drag                   drag
	lastClick              click
	bar                    []barZone
	countsW, countsAt      int              // the bar's counts field (bar.go): the widest counts seen at this width, in cells
	helpOpen, helpDismiss  bool             // launch help and the click being consumed to dismiss it
	helpKeys               bool             // the open popup is the ? key table, not the launch help (help.go)
	control                controlTarget    // tool-owned control armed by left press
	rowDrag                rowDrag          // a press on a sidebar row that may become a drag (sidebar_drag.go)
	sbResize               sidebarResizing  // a press on the sidebar divider, until its release (sidebar.go)
	pal                    cmdPalette       // the command palette (cmdpalette.go)
	clock                  func() time.Time // tests may replace it; nil means time.Now
	onEnter                func(*Tile)      // tests observe native entry without a tmux host
	stepAt                 time.Time        // when the wheel last zoomed a step
	wheelAt                time.Time        // when the last wheel event reached wheelNav
	wheelSideways          bool             // the current wheel burst's axis (wheelAxisLock, zoom.go)
	selectQueued           string           // a window to make current in Bob's session, after this event's redraw
	pressAt, prevPressAt   time.Time        // when the latest mouse press arrived, and the one before it
	entering               *Tile            // a card whose double-click entry waits out tmux's own double-click timer
	enterGen               int              // which wait is current; a new press or a replacement cancels the older
	entryDelay             time.Duration    // zero means defaultEntryDelay; negative means enter at once (tests)
	filter                 filterState      // the / input (keys.go)
	selectBusy             bool             // a select-window is running; a newer one waits in selectPending
	selectPending          string
	snip                   snippetState                         // pane captures for live near cards and detectors (snippet.go)
	live                   liveState                            // the live near view's setting (live.go)
	detectors              map[string]bool                      // detectors switched on, by Detector.Name (detect.go); nil means all off
	tmenu                  tileMenu                             // the card title-bar menu (tilemenu.go)
	sessionWindows         int                                  // how many windows Bob's session had at the latest read (the title-bar menu's "last window" warning)
	tmuxRun                func(args ...string) error           // tests may replace it; nil runs tmux on the map's server
	tmuxOut                func(args ...string) (string, error) // the same, for a command whose output is read (newwindow.go)
	readOnce               func() error                         // tests replace the read reconcile makes
	readFailures           int                                  // reads of tmux that failed in a row (reconcile)
	notice                 string                               // a line the bar shows in place of the counts while something is wrong
	small                  bool                                 // the terminal is under the minimum: only the notice draws
	cardsLast              []byte                               // the cards file as last written (script.go)
	viewing                viewState                            // Fit or Fill, and what Space returns to (view.go)
	sidebar                sidebar                              // the window list down the left (sidebar.go)
	tree                   *tree                                // who each window belongs to, as the latest read left it (tree.go)
}
type tick time.Time

// pulse is the slow heartbeat: status ages (quiet, hook age) and the 1 Hz read of
// tmux. Nothing a gesture needs waits for it, and the wheel's delayed save has its
// own timer (saveTick), so an idle map wakes once a second.
func pulse() tea.Cmd { return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tick(t) }) }

// saveSoon asks for the layout to be saved a moment from now, once a burst of wheel
// turns or key presses has settled.
func (m *Model) saveSoon() tea.Cmd {
	m.wheelSaveAt = m.now().Add(250 * time.Millisecond)
	return tea.Tick(300*time.Millisecond, func(time.Time) tea.Msg { return saveTick{} })
}

// saveTick fires a moment after a wheel burst, to save the camera once it settles.
type saveTick struct{}

func (m *Model) selected() *Tile {
	if m.Selected < 0 || m.Selected >= len(m.Tiles) {
		return nil
	}
	return m.Tiles[m.Selected]
}
func (m *Model) Init() tea.Cmd                     { return pulse() }
func (m *Model) fail(e error) (tea.Model, tea.Cmd) { m.Err = e; return m, tea.Quit }

// reconcile reads the session once (one list-panes call plus the host and client
// checks) and brings the cards in line with it: windows that appeared get cards,
// windows that left lose theirs, and every card takes the latest names, panes and
// status readings. It starts and stops nothing on the tmux side.
func (m *Model) reconcile() error {
	read := m.reconcileOnce
	if m.readOnce != nil {
		read = m.readOnce
	}
	return m.guarded(read)
}

// checkOnly is reconcile without the cards: one read of tmux that checks ownership
// (the same checks and the same handling of a stalled read) and changes nothing.
func (m *Model) checkOnly() error {
	return m.guarded(func() error { _, _, e := m.observe(); return e })
}

// guarded runs one read of tmux and applies the rule for a stalled one: a timeout
// shows a notice and counts, only a run of them is an error.
func (m *Model) guarded(read func() error) error {
	e := read()
	var stall readStall
	switch {
	case e == nil:
		if m.readFailures > 0 {
			m.readFailures, m.notice, m.Dirty = 0, "", true
			m.markAll()
		}
	case errors.As(e, &stall):
		// tmux did not answer. Keep what the map shows, say so, and look again at
		// the next pulse; only a run of failures ends the map (review M1).
		m.readFailures++
		if m.readFailures >= maxReadFailures {
			return fmt.Errorf("tmux has not answered %d reads in a row: %w", m.readFailures, stall.error)
		}
		m.notice = fmt.Sprintf("tmux is not answering (%d of %d) · retrying", m.readFailures, maxReadFailures)
		m.Dirty = true
		return nil
	}
	return e
}

func (m *Model) reconcileOnce() error {
	if m.pal.open {
		var e error
		if m.Sessions, e = sessions(m.Context.Server); e != nil {
			return stalled(e)
		}
	}
	current, windows, e := m.observe()
	if e != nil {
		return e
	}
	wasAway := m.Away
	m.sessionWindows = len(windows)
	m.shown = current
	m.Away = current != m.Host
	if !wasAway && m.Away && m.pal.open {
		m.closePalette()
	}
	if m.Away && m.tmenu.open {
		m.closeTileMenu()
	}
	now := m.now()
	m.glanceFiles.apply(windows, now)
	wanted := map[string]window{}
	for _, w := range windows {
		if w.ID != m.Host {
			m.annotate(&w, now)
			wanted[w.ID] = w
		}
	}
	m.git.sweep()
	selectedID := ""
	if t := m.selected(); t != nil {
		selectedID = t.ID
	}
	changed := false
	births := 0
	for _, w := range windows {
		if _, ok := wanted[w.ID]; ok && m.tileByID(w.ID) == nil {
			births++
		}
	}
	if !m.discovered && m.layout != nil {
		for _, r := range m.layout.records {
			m.nextZ = max(m.nextZ, r.window.Z)
		}
	}
	var kept []*Tile
	for _, t := range m.Tiles {
		w, ok := wanted[t.ID]
		if !ok {
			changed = true
			m.layout.forget(t) // retain layout, releasing the binding for a future same-name window
			m.Dirty = true
			continue
		}
		delete(wanted, t.ID)
		t.observe(w.Signals, now)
		if t.setWindow(w) {
			m.Dirty = true
		}
		if t.Name != w.Name {
			t.Name = w.Name
			changed = true
			t.Dirty = true
			m.Dirty = true // the sidebar shows every window's name, however far off the canvas its card is
		}
		if t.WindowIndex != w.Index {
			changed = true
			m.Dirty = true // and its index, and the order of its rows
		}
		t.WindowIndex = w.Index
		if o, p := strings.TrimSpace(w.Origin), strings.TrimSpace(w.Parent); o != t.origin || p != t.parent {
			t.origin, t.parent = o, p
			m.Dirty = true // the tree may nest differently now, and the sidebar draws the tree
		}
		if m.replaceLate(t, w, now) {
			changed = true
		}
		kept = append(kept, t)
	}
	m.Tiles = kept
	if m.tmenu.open && m.tileByID(m.tmenu.id) == nil {
		m.closeTileMenu() // its window has gone: nothing is left to rename or kill
	}
	for _, w := range windows {
		if _, ok := wanted[w.ID]; !ok {
			continue
		}
		t := &Tile{ID: w.ID, Name: w.Name, WindowIndex: w.Index, origin: strings.TrimSpace(w.Origin), parent: strings.TrimSpace(w.Parent), Dirty: true}
		t.setWindow(w)
		// A window that appears after the map's first reading and carries a usable
		// @tw-origin goes beside its origin, even when the layout holds a record for
		// its name: that record belongs to an earlier window, and whoever made this
		// one said where it comes from. The record is spent, not left to a later one.
		// A @tw-place that names a mapped card says the same (`c` and `C` write it), and
		// a stale off-map record must not hide the new window (review M2).
		restored := false
		if m.discovered && (m.originTile(w) != nil || m.mappedTile(placeTarget(w.Place)) != nil) {
			m.layout.claim(t)
		} else {
			restored = m.layout.restore(t)
		}
		if !restored {
			t.Layout.Z = m.raiseZ()
			m.place(t, m.parentFor(w, windows, births), !m.discovered)
		}
		// The late-tag rule covers a card that took its saved place too (unless it
		// is off the map), so a tag that lands a moment after its window still wins.
		if m.discovered && !t.Layout.OffMap {
			t.born, t.placed, t.tagged = now, t.Layout.Geometry, strings.TrimSpace(w.Origin)
		}
		m.nextZ = max(m.nextZ, t.Layout.Z)
		changed = true
		t.observe(w.Signals, now)
		m.Tiles = append(m.Tiles, t)
		m.Dirty = true
	}
	placed, applied := m.applyPlacements(windows)
	changed = changed || applied
	m.activeWindow = ""
	for _, w := range windows {
		if w.Active && w.ID != m.Host {
			m.activeWindow = w.ID
		}
	}
	m.discovered = true
	m.Selected = -1
	for i, t := range m.Tiles {
		if selectedID != "" && t.ID == selectedID {
			m.Selected = i
		}
	}
	m.pruneSet()
	m.relayout()
	if wasAway != m.Away {
		m.markAll()
	}
	m.markFirst()
	m.detectAll()
	m.refreshStatuses()
	if changed {
		_ = m.saveLayout()
	}
	m.clearPlacements(placed)
	m.writeCards()
	return nil
}

// annotate fills in each pane's repository and branch from its directory.
func (m *Model) annotate(w *window, now time.Time) {
	for i := range w.Panes {
		w.Panes[i].Repo, w.Panes[i].Branch = m.git.lookup(w.Panes[i].Path, now)
	}
}

// setWindow takes the window's size and panes from a fresh reading, and reports
// whether the card must be redrawn because of it.
func (t *Tile) setWindow(w window) bool {
	if t.Win == w.Size && t.Zoomed == w.Zoomed && panesEqual(t.Panes, w.Panes) {
		return false
	}
	t.Win, t.Panes, t.Zoomed, t.Dirty = w.Size, w.Panes, w.Zoomed, true
	t.pruneScreens()
	return true
}

// observe reads, in ONE tmux process, everything a reconcile needs: where Bob's
// client is, the host's ownership record and every window with its panes (three tmux
// commands joined by ";"; rows carry a tag so they sort apart). It then does what
// refreshInvoker, Validate and windows did as separate calls: checks the server is
// the same incarnation (its PID rides in each client row), takes the invoking
// client from the host record, finds that client, and accepts it on the source
// session or on this map's own host session. That is one process a second, where
// seven used to run.
func (m *Model) observe() (string, []window, error) {
	c := m.Context
	if m.HostSession == "" { // model-only callers have no host to read
		current, e := c.Validate()
		if e != nil {
			return "", nil, e
		}
		ws, e := c.windows()
		return current, ws, e
	}
	server := c.Server
	server.ExpectedPID = ""
	out, e := server.Run("list-clients", "-F", "C\t#{pid}\t#{client_name}\t#{client_pid}\t#{session_id}\t#{window_id}", ";",
		"show-environment", "-t", m.HostSession, ";",
		"list-panes", "-s", "-t", c.Session, "-F", windowFormat)
	if e != nil {
		return "", nil, stalled(e)
	}
	var clients [][]string
	var env, panes []string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "C\t"):
			clients = append(clients, strings.Split(line, "\t")[1:])
		case len(line) > 1 && line[0] == '@' && strings.Count(line, "\t") == windowFields-1:
			panes = append(panes, line)
		default:
			env = append(env, line)
		}
	}
	r, e := c.parseHost(strings.Join(env, "\n"))
	if e != nil {
		return "", nil, e
	}
	if r.Scope != c.scope() || r.Instance != m.Instance {
		return "", nil, fmt.Errorf("host ownership changed")
	}
	m.Context.Client, m.Context.ClientPID, m.Origin = r.Client, r.ClientPID, r.Origin
	c = m.Context
	if !id(c.Session, '$') || c.ServerPID == "" {
		return "", nil, fmt.Errorf("explicit server PID, session ID and invoking client identity required")
	}
	sid, current := "", ""
	for _, p := range clients {
		if p[0] != c.ServerPID {
			return "", nil, fmt.Errorf("server incarnation changed")
		}
		if p[1] == c.Client && p[2] == c.ClientPID {
			sid, current = p[3], p[4]
		}
	}
	if sid == "" {
		return "", nil, fmt.Errorf("invoking client detached or replaced")
	}
	if sid != c.Session && sid != m.HostSession {
		// The client is somewhere else: the general check decides whether that is ours.
		if current, e = c.Validate(); e != nil {
			return "", nil, e
		}
	}
	return current, parseWindowsAt(strings.Join(panes, "\n"), m.now()), nil
}

// selectDone reports the select-window a click queued.
type selectDone struct{ err error }

// selectCmd makes window the current window of Bob's session, off the event loop.
func (m *Model) selectCmd(window string) tea.Cmd {
	c := m.Context
	return func() tea.Msg {
		_, e := c.Server.Run("select-window", "-t", c.Session+":"+window)
		return selectDone{e}
	}
}

// wakeRetry asks for another look after a wake that found Bob still away.
type wakeRetry struct{ n int }

var wakeRetries = []time.Duration{40 * time.Millisecond, 120 * time.Millisecond, 300 * time.Millisecond}

// wakeLook reads where Bob's client is and, if it is back on the map, reads tmux and
// draws at once. Otherwise it schedules the next look (try n of wakeRetries).
func (m *Model) wakeLook(n int) tea.Cmd {
	if !m.Away {
		return nil
	}
	if e := m.probeAway(); e != nil {
		m.Err = e
		return tea.Quit
	}
	if !m.Away {
		m.compose() // the old frame is what he sees until we draw
		return nil
	}
	if n >= len(wakeRetries) {
		return nil
	}
	return tea.Tick(wakeRetries[n], func(time.Time) tea.Msg { return wakeRetry{n + 1} })
}

// awayProbe is how often the map reads tmux while Bob's client shows another
// window: a slow safety net for a detach or a vanished server. His return does not
// wait for it: the hook and waiter in wake.go, or his first key or click, bring the
// map back at once.
const awayProbe = 5 * time.Second

// probeAway checks whether Bob's client has come back to the map: one tmux call for
// where his client is. Only when he is back does it run a full reconcile, at once,
// so the map is current the moment it shows. A client that cannot be found here
// goes to the full reconcile, which judges whether that is a detach.
func (m *Model) probeAway() error {
	sid, current, err := m.Context.clientLocation()
	if err != nil {
		return m.reconcile()
	}
	m.shown = current
	if sid != m.HostSession || current != m.Host {
		return nil
	}
	if e := m.reconcile(); e != nil {
		return e
	}
	m.nextRefresh = m.now().Add(time.Second)
	m.markAll()
	return nil
}

// refreshStatuses recomputes every tile's status from stored readings (no tmux
// call) and marks tiles whose status changed for redrawing. A tile counts as
// viewed while it is selected (it has the keys) or while Bob's client shows its
// window in tmux itself.
func (m *Model) refreshStatuses() {
	m.tree = m.buildTree() // one tree for this read: watching, titles and the sidebar all read it
	now := m.now()
	for i, t := range m.Tiles {
		viewed := (!m.Away && i == m.Selected) || (m.Away && t.ID == m.shown)
		if t.refreshStatus(now, m.Silence, viewed) {
			t.Dirty = true
			m.Dirty = true
		}
	}
	m.refreshWatching()
}

// refreshWatching marks each card whose latest report is a bare done while any window
// under it in the tree shows work (its children, and theirs: a row whose last window
// still works keeps the orchestrator watching). This reads stored statuses only; the
// next refresh clears it when the last of them stops.
func (m *Model) refreshWatching() {
	working := map[string]bool{}
	f := m.family()
	for _, t := range m.mappedTiles() {
		if t.showsWork() {
			for _, a := range f.ancestors(t) {
				working[a.ID] = true
			}
		}
	}
	for _, t := range m.Tiles {
		watching := t.Status.isBareDone() && working[t.ID] && !t.Layout.OffMap
		if watching != t.Status.Watching {
			t.Status.Watching = watching
			t.Dirty = true
			m.Dirty = true
		}
	}
}
func (m *Model) markAll() {
	m.Dirty = true
	for _, t := range m.Tiles {
		t.Dirty = true
	}
}
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	viewBefore, selBefore := m.Viewport, m.Selected
	_, cmd := m.update(msg)
	if id := m.selectQueued; id != "" {
		m.selectQueued = ""
		// One select-window runs at a time, so a held arrow key cannot leave tmux
		// on an older card than the one selected: the newest waits its turn.
		if m.selectBusy {
			m.selectPending = id
		} else {
			m.selectBusy = true
			cmd = tea.Batch(cmd, m.selectCmd(id))
		}
	}
	m.relayout()
	m.writeCards()
	// Near cards want their panes' recent lines: a background capture when one is
	// due (never in this event; the result arrives as a captureDone).
	cmd = tea.Batch(cmd, m.captureCmd(), m.liveWake())
	if _, ok := msg.(tea.KeyMsg); ok {
		// A key shows at once, like a gesture, and saves the camera once it settles.
		if !m.Away {
			m.compose()
		}
		if m.Viewport != viewBefore || m.Selected != selBefore {
			cmd = tea.Batch(cmd, m.saveSoon())
		}
	}
	if ev, ok := msg.(tea.MouseMsg); ok {
		if tea.MouseEvent(ev).IsWheel() {
			cmd = tea.Batch(cmd, m.saveSoon())
		} else if tea.MouseEvent(ev).Action == tea.MouseActionRelease {
			_ = m.saveLayout()
		}
		// A gesture shows at once: nothing waits for the next pulse.
		if !m.Away {
			m.compose()
		}
	}
	return m, cmd
}
func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(liveTick); ok {
		m.live.wake = false // Update's tail captures what is due and sets the next one
		return m, nil
	}
	if m.Away {
		// A key, a mouse event or a focus report reaches this process only while its
		// pane is on Bob's screen, so any of them says he is back: look now, and let
		// the event through if the map is current again, rather than losing it to the
		// next probe.
		switch msg.(type) {
		case tea.MouseMsg, tea.KeyMsg, tea.FocusMsg:
			if e := m.probeAway(); e != nil {
				return m.fail(e)
			}
			if !m.Away {
				m.compose() // back: draw what changed while he was away
			}
		}
	}
	if m.small {
		// Nothing is drawn but the notice, so no gesture or key has a target. The ways
		// out stay: `>` opens the palette (unseen, but the notice names it) and typing `q`
		// then Enter quits, so a terminal Bob cannot widen does not hold him on the map
		// (review M1). The palette takes every key while it is open, except that `>` always
		// starts a fresh, empty one: he cannot see whether an earlier press already opened
		// it, so "> q Enter" must work after any number of them (review L3).
		switch x := msg.(type) {
		case tea.MouseMsg:
			return m, nil
		case tea.KeyMsg:
			switch {
			case x.String() == ">":
				m.openPalette()
			case m.pal.open:
				return m, m.paletteKey(x)
			}
			return m, nil
		}
	}
	switch x := msg.(type) {
	case tea.MouseMsg:
		return m, m.mouse(tea.MouseEvent(x))
	case tea.BlurMsg:
		// The window lost focus: a release may never arrive, so end any drag.
		m.endDrag()
		return m, nil
	case waitedRun:
		return m, x.run(m)
	case enterMsg:
		if x.gen != m.enterGen || m.entering == nil {
			return m, nil // cancelled by a later press
		}
		t := m.entering
		m.cancelEntry()
		if m.tileByID(t.ID) == nil {
			return m, nil
		}
		return m, m.enterWindow(t)
	case captureDone:
		m.takeCaptures(x)
		if !m.Away {
			m.compose()
		}
		return m, nil
	case selectDone:
		m.selectBusy = false
		if x.err != nil {
			// The window may have just gone; read tmux now. Nothing here is fatal.
			if e := m.reconcile(); e != nil {
				return m.fail(e)
			}
			m.nextRefresh = m.now().Add(time.Second)
		}
		if id := m.selectPending; id != "" {
			m.selectPending = ""
			if m.tileByID(id) != nil {
				m.selectBusy = true
				return m, m.selectCmd(id)
			}
		}
		return m, nil
	case tileOpDone:
		// A rename, kill or sidebar drop has run, or failed because the window had already gone.
		// Either way tmux now says what the cards should be: read it at once and
		// draw, rather than wait for the next pulse. Nothing here is fatal.
		if e := m.reconcile(); e != nil {
			return m.fail(e)
		}
		m.nextRefresh = m.now().Add(time.Second)
		if !m.Away {
			m.compose()
		}
		return m, nil
	case newWindowDone:
		if e := m.newWindowMade(x); e != nil {
			return m.fail(e)
		}
		return m, nil
	case wakeMsg:
		// A client arrived on the host session (wake.go): look now. tmux runs the
		// hook just before the client's window settles, so the first look can still
		// see it elsewhere; look again shortly, a few times, while it does.
		return m, m.wakeLook(0)
	case wakeRetry:
		return m, m.wakeLook(x.n)
	case saveTick:
		if !m.wheelSaveAt.IsZero() && !m.now().Before(m.wheelSaveAt) && m.drag.kind == dragNone {
			m.wheelSaveAt = time.Time{}
			_ = m.saveLayout()
		}
		return m, nil
	case tea.FocusMsg:
		// A focus report (when tmux passes them on) also says Bob's terminal is on the map.
		return m, nil
	case tea.WindowSizeMsg:
		m.control = controlTarget{}
		m.Width, m.Height = x.Width, x.Height
		if m.small = m.Width < minWidth || m.Height < minHeight; m.small {
			// Too small to draw cards: say so, keep running, and draw the map when
			// the terminal grows (review M1). Nothing else reads the screen's size
			// until then.
			m.Dirty = true
			m.compose()
			return m, nil
		}
		m.Dirty = true
		if m.columns == 0 {
			m.columns = min(3, max(1, m.Width/55))
			m.tileSize = Size{max(20, (m.Width-2)/m.columns-4), max(6, (m.Height-3)/2-4)}
		}
		m.markAll()
		if e := m.reconcile(); e != nil {
			return m.fail(e)
		}
		m.nextRefresh = time.Now().Add(time.Second)
		m.remakeView() // the canvas changed size: a lit Fit or Fill is made for the new one
		m.compose()
		return m, nil
	case tick:
		now := time.Time(x)
		if !now.Before(m.nextRefresh) {
			read := m.reconcile
			if m.columns == 0 {
				// Never sized yet (the first size was too small): cards cannot be
				// placed, but tmux is still asked who owns the map, so a detach or a
				// lost host is noticed.
				read = m.checkOnly
			}
			if e := read(); e != nil {
				return m.fail(e)
			}
			every := time.Second
			if m.Away {
				every = awayProbe
			}
			m.nextRefresh = now.Add(every)
		}
		if !m.Away {
			m.compose()
		}
		return m, pulse()
	case tea.KeyMsg:
		// A key press means the hand is on the keyboard: a drag whose release
		// was lost ends here rather than staying stuck.
		m.endDrag()
		if m.helpOpen {
			m.helpOpen, m.helpKeys = false, false
			m.markAll()
			return m, nil
		}
		if m.tmenu.open {
			return m, m.tmenuKey(x)
		}
		if m.pal.open {
			return m, m.paletteKey(x)
		}
		// No window has the keys, so every key is the map's (keys.go); one that arrives
		// while Bob is still away is dropped, except `>`, which opens the palette as Ctrl+]
		// did (it opened it even then, until 2026-11-27), so "> q Enter" works at the first
		// key after he returns, before the map has noticed, and when another client shows the
		// host window. In the / filter `>` is text, as `:` was.
		if m.Away {
			if x.String() == ">" && !m.filter.open {
				m.openPalette()
			}
			return m, nil
		}
		return m, m.mapKey(x)
	}
	return m, nil
}

func (m *Model) View() string {
	if m.view == "" {
		return "Starting live map…"
	}
	return m.view
}
