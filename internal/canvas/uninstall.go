package canvas

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// `tireless-watcher uninstall [--dry-run] [--state DIR] [--socket NAME | --server PATH]`
// (design note 2.8, decision 39; Bob, 2026-11-28: "uninstall can print what only the
// user can remove, that's fine").
//
// It removes what the tool made and nothing else:
//   - on one tmux server (the one in $TMUX, or --socket/-L, --server/-S, or tmux's
//     default socket outside tmux): each tool-owned host session that no map is
//     running in, with its key table, by the session's ownership marker and exact ID;
//     and each orphaned host key table, by its exact name and its one binding;
//   - in the state directory, each only in the shape the tool makes it: the scope
//     locks (<24 hex>.lock), the layout directories (layouts/<64 hex>/ holding only
//     the map's layout files) and the glance files (glance/<server PID>/%<pane>),
//     then each of those directories left empty, then the state directory itself if
//     it is left empty. Anything else, look-alikes included, is kept and named.
//
// It refuses while a map runs on that server, or holds a lock in the state
// directory, and it stops with nothing removed when tmux does not answer: a
// timeout says nothing about what is there (glean:read-a-tmux-timeout-as-no-answer).
// Then it prints what only the user can remove. It edits no configuration.

const uninstallUsage = "usage: tireless-watcher uninstall [--dry-run] [--state DIR] [--socket NAME | --server PATH]"

const quitHint = "quit it first (in the map: > then q then Enter), then run uninstall again"

// lockName is a scope lock in the state directory: the 24 hex digits of a scope.
var lockName = regexp.MustCompile(`^[0-9a-f]{24}\.lock$`)

// leftHost is a tool-owned host session found on the server.
type leftHost struct {
	ID, Name string
	Instance string // "" for a session with only its creation-time scope marker
	record   *hostRecord
}

// leftovers is what uninstall found on one server.
type serverFind struct {
	where   string // how the server was named, for the report
	absent  bool   // no server runs there
	hosts   []leftHost
	tables  []string
	running []string // sessions a map runs (or starts, or cleans up) in
}

func runUninstall(args []string, out io.Writer) error {
	f := flag.NewFlagSet("tireless-watcher uninstall", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	var state, socket, path string
	var dry bool
	f.StringVar(&state, "state", "", "absolute state directory")
	f.StringVar(&socket, "socket", "", "tmux socket name")
	f.StringVar(&socket, "L", "", "tmux socket name")
	f.StringVar(&path, "server", "", "tmux socket path")
	f.StringVar(&path, "S", "", "tmux socket path")
	f.BoolVar(&dry, "dry-run", false, "list what would be removed and printed")
	if e := f.Parse(args); e != nil || f.NArg() != 0 || (socket != "" && path != "") {
		return fmt.Errorf(uninstallUsage)
	}
	if state == "" {
		var e error
		if state, e = defaultStateDir(); e != nil {
			return e
		}
	}
	if !filepath.IsAbs(state) {
		return fmt.Errorf("--state must be an absolute directory")
	}
	server, where, e := uninstallServer(socket, path)
	if e != nil {
		return e
	}
	found, e := findOwned(server, where)
	if e != nil {
		return e
	}
	if len(found.running) > 0 {
		return fmt.Errorf("a map is running on tmux server %s (session %s): %s", where, strings.Join(found.running, ", "), quitHint)
	}
	locks, held, e := takeStateLocks(state)
	defer func() {
		for _, l := range locks {
			unlock(l)
		}
	}()
	if e != nil {
		return e
	}
	if len(held) > 0 {
		return fmt.Errorf("a map or launcher holds %s (another tmux server, or one starting): %s", strings.Join(held, ", "), quitHint)
	}
	verb := "Removed"
	if dry {
		verb = "Would remove"
	}
	fmt.Fprintf(out, "tireless-watcher uninstall\n\n%s:\n", verb)
	var done []string
	var err error
	if !dry {
		done, err = removeOwned(server, found)
	} else {
		done = describeOwned(found)
	}
	// When tmux stopped answering, the state stays for a second run to finish: the
	// sweep is then a dry one, read only for what it keeps.
	sweep := sweepState(state, dry || err != nil)
	if err == nil {
		done = append(done, sweep.done...)
	}
	ferr := sweep.err
	for _, d := range done {
		fmt.Fprintln(out, "  "+d)
	}
	if len(done) == 0 {
		fmt.Fprintln(out, "  nothing")
	}
	switch {
	case found.absent:
		fmt.Fprintf(out, "No tmux server runs at %s, so nothing was looked for there.\n", where)
	case len(found.hosts)+len(found.tables) == 0:
		fmt.Fprintf(out, "Nothing of the tool's was on tmux server %s.\n", where)
	}
	if err == nil && ferr == nil && len(sweep.done) == 0 {
		fmt.Fprintf(out, "Nothing of the tool's was in %s.\n", state)
	}
	if len(sweep.kept) > 0 {
		fmt.Fprintf(out, "Kept in %s (not made by tireless-watcher): %s\n", state, strings.Join(sweep.kept, ", "))
	}
	fmt.Fprintln(out)
	printUserRemovals(out)
	return errors.Join(err, ferr)
}

// uninstallServer names the server uninstall looks at, as the map would: an explicit
// socket name or path, else the server in $TMUX, else tmux's default socket.
func uninstallServer(socket, path string) (tmux.Server, string, error) {
	switch {
	case socket != "":
		return tmux.Server{Socket: socket}, "-L " + socket, nil
	case path != "":
		return tmux.Server{Path: path}, path, nil
	case os.Getenv("TMUX") != "":
		s, e := scriptServer(os.Getenv("TMUX"))
		return s, s.Path, e
	}
	return tmux.Server{Socket: "default"}, "-L default", nil
}

// findOwned lists the tool's host sessions and orphaned key tables on server. Any
// timeout ends it with an error: nothing is known, so nothing may be removed.
func findOwned(server tmux.Server, where string) (serverFind, error) {
	found := serverFind{where: where}
	pid, e := server.Run("display-message", "-p", "#{pid}")
	if errors.Is(e, tmux.ErrTimeout) {
		return found, noAnswer(where, e)
	}
	if e != nil {
		if s := e.Error(); strings.Contains(s, "no server running") || strings.Contains(s, "error connecting to") {
			found.absent = true
			return found, nil
		}
		return found, e
	}
	server.ExpectedPID = pid
	c := Context{Server: server, ServerPID: pid}
	rows, e := server.Run("list-sessions", "-F", "#{session_id}\t#{session_name}")
	if e != nil {
		return found, noAnswer(where, e)
	}
	type sess struct{ id, name string }
	var all []sess
	maxID := 0
	for _, row := range strings.Split(rows, "\n") {
		p := strings.SplitN(row, "\t", 2)
		if len(p) != 2 || !id(p[0], '$') {
			continue
		}
		all = append(all, sess{p[0], p[1]})
		if n, err := strconv.Atoi(p[0][1:]); err == nil && n > maxID {
			maxID = n
		}
	}
	// A session that lost (or never got) its record still carries the scope marker
	// set at creation. A scope is a hash of this server's PID and a session ID, and
	// IDs run up from $0, so the marker is checked against every scope this server
	// incarnation could have made, never against a name.
	scopes := map[string]bool{}
	for n := 0; n <= maxID; n++ {
		scopes[(Context{ServerPID: pid, Session: "$" + strconv.Itoa(n)}).scope()] = true
	}
	// Key tables that belong to a session still here. Like sweepTables, a table
	// with a live session of its name counts as in use, whoever owns that session.
	claimed := map[string]bool{}
	for _, s := range all {
		claimed[s.name] = true
	}
	for _, s := range all {
		env, e := server.Run("show-environment", "-t", s.id)
		if errors.Is(e, tmux.ErrTimeout) {
			return found, noAnswer(where, e)
		}
		if e != nil {
			continue // gone between the two calls: not ours to judge
		}
		h := leftHost{ID: s.id, Name: s.name}
		if r, err := c.parseHost(env); err == nil {
			h.Instance, h.record = r.Instance, &r
			claimed[r.table()] = true
		} else if marker := envValue(env, "TW_MAP_SCOPE"); marker == "" || !scopes[marker] || envValue(env, "TW_MAP_HOST") != "" {
			// No marker, a marker no scope of this server matches, or a record that
			// does not hold up: a look-alike, never the tool's.
			continue
		}
		panes, e := server.Run("list-panes", "-s", "-t", s.id, "-F", "#{pane_dead}\t#{pane_start_command}")
		if errors.Is(e, tmux.ErrTimeout) {
			return found, noAnswer(where, e)
		}
		if e != nil {
			continue
		}
		if mapRuns(panes) {
			found.running = append(found.running, s.name)
			continue
		}
		found.hosts = append(found.hosts, h)
	}
	keys, e := server.Run("list-keys")
	if e != nil {
		return found, noAnswer(where, e)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(keys, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[1] != "-T" || !hostTable.MatchString(f[2]) || seen[f[2]] || claimed[f[2]] {
			continue
		}
		seen[f[2]] = true
		if ownedTable(f[2], keys) {
			found.tables = append(found.tables, f[2])
		}
	}
	return found, nil
}

// noAnswer is the error for a failed read during the search. A timeout is tmux not
// answering, so the whole uninstall stops with nothing removed.
func noAnswer(where string, e error) error {
	if errors.Is(e, tmux.ErrTimeout) {
		return fmt.Errorf("tmux server %s did not answer, so nothing was removed; try again: %w", where, e)
	}
	return e
}

func envValue(env, name string) string {
	for _, line := range strings.Split(env, "\n") {
		if v, ok := strings.CutPrefix(line, name+"="); ok {
			return v
		}
	}
	return ""
}

// mapRuns says whether a host session's panes hold a live map process: serve, or
// the rescue that follows a killed serve. A bootstrap `sleep` the launcher left is
// not one (a launcher still at work holds its scope lock, which uninstall checks).
func mapRuns(panes string) bool {
	for _, row := range strings.Split(panes, "\n") {
		dead, cmd, _ := strings.Cut(row, "\t")
		if dead == "0" && (strings.Contains(cmd, " 'serve' ") || strings.Contains(cmd, " 'rescue' ")) {
			return true
		}
	}
	return false
}

// ownedTable says whether table holds exactly what a launch binds in it, the one
// line `bind-key -T <table> Any send-keys`, so a table of someone else's that only
// shares the name shape keeps its bindings.
func ownedTable(table, keys string) bool {
	n := 0
	for _, line := range strings.Split(keys, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[1] != "-T" || f[2] != table {
			continue
		}
		n++
		if strings.Join(f, " ") != "bind-key -T "+table+" Any send-keys" {
			return false
		}
	}
	return n == 1
}

func describeOwned(found serverFind) []string {
	var out []string
	for _, h := range found.hosts {
		if h.record != nil {
			out = append(out, fmt.Sprintf("tmux host session %s (%s) and its key table %s, on %s", h.Name, h.ID, h.record.table(), found.where))
		} else {
			out = append(out, fmt.Sprintf("tmux host session %s (%s), left by a launch that never finished, on %s", h.Name, h.ID, found.where))
		}
	}
	for _, t := range found.tables {
		out = append(out, fmt.Sprintf("tmux key table %s, whose host session had gone, on %s", t, found.where))
	}
	return out
}

// removeOwned removes what findOwned found, each by its exact ID and after its
// marker is read again (removeHost). A timeout stops it, saying what was done.
func removeOwned(server tmux.Server, found serverFind) ([]string, error) {
	if found.absent {
		return nil, nil
	}
	pid, e := server.Run("display-message", "-p", "#{pid}")
	if e != nil {
		return nil, noAnswer(found.where, e)
	}
	server.ExpectedPID = pid
	c := Context{Server: server, ServerPID: pid}
	lines := describeOwned(found)
	var done []string
	i := 0
	for _, h := range found.hosts {
		if h.record != nil {
			signalWake(server, h.Instance) // a crashed map's waiter, if any, exits
			e = c.removeHost(h.ID, *h.record)
		} else {
			e = removeBareHost(c, h.ID)
		}
		if e != nil {
			return done, fmt.Errorf("stopped at host session %s: %w", h.Name, noAnswer(found.where, e))
		}
		done = append(done, lines[i])
		i++
	}
	// Read again just before: the whole list, since tmux 3.7b's `list-keys -T <table>`
	// leaves out an `Any` binding (seen 2026-11-28).
	keys := ""
	if len(found.tables) > 0 {
		if keys, e = server.Run("list-keys"); e != nil {
			return done, fmt.Errorf("stopped at the key tables: %w", noAnswer(found.where, e))
		}
	}
	for _, t := range found.tables {
		if ownedTable(t, keys) {
			if _, e = server.Run("unbind-key", "-q", "-a", "-T", t); e != nil {
				return done, fmt.Errorf("stopped at key table %s: %w", t, noAnswer(found.where, e))
			}
			done = append(done, lines[i])
		}
		i++
	}
	return done, nil
}

// removeBareHost kills a session that carries only a creation-time scope marker,
// after reading the marker again, by its exact ID.
func removeBareHost(c Context, sid string) error {
	env, e := c.Server.Run("show-environment", "-t", sid)
	if e != nil {
		return e
	}
	marker := envValue(env, "TW_MAP_SCOPE")
	if marker == "" || envValue(env, "TW_MAP_HOST") != "" {
		return fmt.Errorf("host ownership changed")
	}
	_, e = c.Server.Run("kill-session", "-t", sid)
	return e
}

// takeStateLocks takes every scope lock in state without waiting. It returns the
// locks it holds (the caller releases them) and the names of those another process
// holds: a map, or a launcher, using this state directory.
func takeStateLocks(state string) (locks []*os.File, held []string, err error) {
	list, e := os.ReadDir(state)
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil, nil
	}
	if e != nil {
		return nil, nil, e
	}
	for _, d := range list {
		if !lockName.MatchString(d.Name()) || !d.Type().IsRegular() {
			continue
		}
		f, e := os.OpenFile(filepath.Join(state, d.Name()), os.O_RDWR, 0)
		if e != nil {
			return locks, held, e
		}
		if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
			f.Close()
			if errors.Is(e, syscall.EWOULDBLOCK) {
				held = append(held, filepath.Join(state, d.Name()))
				continue
			}
			return locks, held, e
		}
		locks = append(locks, f)
	}
	return locks, held, nil
}

// The state directory's shapes, as the map and its writers make them. uninstall
// removes these and nothing else, so a --state that names someone's own directory
// (or a look-alike beneath it) loses nothing that is theirs (review M1, 2026-11-28).
var (
	// layoutKey is a layout directory: the 64 hex digits of layoutDir's sha256.
	layoutKey = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// layoutFileName is a file the map writes in a layout directory (persistence.go,
	// script.go): layout.json and cards.json, the one-time backup of a live-tile
	// layout, the renamed original of an invalid one, and atomicLayout's temporary file
	// (os.CreateTemp puts decimal digits for the *).
	layoutFileName = regexp.MustCompile(`^(layout\.json|cards\.json|layout\.pre-cards-[0-9]+\.json|layout-invalid-[0-9]+\.json|\.layout-[0-9]+)$`)
	// glanceServer is a glance directory: a tmux server's PID (glanceFileDir).
	glanceServer = regexp.MustCompile(`^[0-9]+$`)
	// glanceFileName is a pane's glance file, %<pane number>, or the temporary name
	// scripts/glance-run and the glance skill write it through.
	glanceFileName = regexp.MustCompile(`^%[0-9]+(\.tmp)?$`)
)

// stateSweep is what sweepState removed (or, in a dry run, would remove) from one
// state directory, and what it kept there.
type stateSweep struct {
	done []string // report lines, in order
	kept []string // paths relative to the state directory; a directory ends in /
	err  error
}

// sweepState removes the scope locks, the layout directories and the glance files in
// state, each only in the shape the tool makes it, then each of the tool's directories
// that is left empty, and state itself if it is left empty. Everything else is kept and
// named. With dry set it removes nothing and reports what it would remove. It reports a
// removal only when one happened (or, dry, would).
func sweepState(state string, dry bool) stateSweep {
	var s stateSweep
	sep := string(filepath.Separator)
	// gone removes one file or empty directory; a dry run takes it as removed.
	gone := func(p string) bool {
		if dry {
			return true
		}
		e := os.Remove(p)
		if e != nil && !errors.Is(e, os.ErrNotExist) && s.err == nil && !isNotEmpty(e) {
			s.err = e
		}
		return e == nil
	}
	list, e := os.ReadDir(state)
	if e != nil {
		if !errors.Is(e, os.ErrNotExist) {
			s.err = e
		}
		return s
	}
	keptHere := 0 // entries of state that stay
	for _, d := range list {
		name, p := d.Name(), filepath.Join(state, d.Name())
		switch {
		case lockName.MatchString(name) && d.Type().IsRegular():
			if gone(p) {
				s.done = append(s.done, p)
			} else {
				keptHere++
			}
		case name == "layouts" && d.IsDir():
			n, kept := sweepShaped(p, "layouts", layoutKey, layoutFileName, true, gone)
			s.kept = append(s.kept, kept...)
			s.done = append(s.done, shapedLine(p, n, "layout", "layouts", len(kept) == 0 && gone(p))...)
			if len(kept) > 0 {
				keptHere++
			}
		case name == "glance" && d.IsDir():
			n, kept := sweepShaped(p, "glance", glanceServer, glanceFileName, false, gone)
			s.kept = append(s.kept, kept...)
			s.done = append(s.done, shapedLine(p, n, "glance file", "glance files", len(kept) == 0 && gone(p))...)
			if len(kept) > 0 {
				keptHere++
			}
		default:
			if d.IsDir() {
				name += sep
			}
			s.kept = append(s.kept, name)
			keptHere++
		}
	}
	if keptHere == 0 && gone(state) {
		s.done = append(s.done, state+sep)
	}
	return s
}

// sweepShaped goes through one of the tool's directories (layouts/ or glance/), whose
// subdirectories are named by dirName and hold files named by fileName. With whole set
// (layouts) a subdirectory goes only if every entry in it is the tool's, and is kept
// whole otherwise; without (glance) the tool's files go and the rest stay. It returns
// how many units it removed (layout directories, or glance files) and what it kept,
// relative to the state directory.
func sweepShaped(dir, rel string, dirName, fileName *regexp.Regexp, whole bool, gone func(string) bool) (n int, kept []string) {
	sep := string(filepath.Separator)
	list, e := os.ReadDir(dir)
	if e != nil {
		return 0, []string{rel + sep}
	}
	for _, d := range list {
		sub, subRel := filepath.Join(dir, d.Name()), rel+sep+d.Name()
		if !dirName.MatchString(d.Name()) || !d.IsDir() {
			if d.IsDir() {
				subRel += sep
			}
			kept = append(kept, subRel)
			continue
		}
		files, e := os.ReadDir(sub)
		if e != nil {
			kept = append(kept, subRel+sep)
			continue
		}
		var foreign []string
		for _, f := range files {
			if !fileName.MatchString(f.Name()) || !f.Type().IsRegular() {
				name := subRel + sep + f.Name()
				if f.IsDir() {
					name += sep
				}
				foreign = append(foreign, name)
			}
		}
		if whole && len(foreign) > 0 {
			kept = append(kept, subRel+sep)
			continue
		}
		left := len(foreign)
		for _, f := range files {
			if !fileName.MatchString(f.Name()) || !f.Type().IsRegular() {
				continue
			}
			if gone(filepath.Join(sub, f.Name())) {
				if !whole {
					n++
				}
			} else {
				left++
			}
		}
		kept = append(kept, foreign...)
		switch {
		case left == 0 && gone(sub):
			if whole {
				n++
			}
		case left == 0: // something came in meanwhile, or it would not go
			kept = append(kept, subRel+sep)
		}
	}
	return n, kept
}

// shapedLine is the report line for one of the tool's directories: the directory, with
// how many of its units went, when it went too; otherwise how many went from it.
func shapedLine(dir string, n int, one, many string, dirGone bool) []string {
	unit := many
	if n == 1 {
		unit = one
	}
	switch {
	case dirGone:
		return []string{fmt.Sprintf("%s%s (%d %s)", dir, string(filepath.Separator), n, unit)}
	case n > 0:
		return []string{fmt.Sprintf("%d %s in %s%s", n, unit, dir, string(filepath.Separator))}
	}
	return nil
}

// isNotEmpty is os.Remove's error for a directory that still holds something.
func isNotEmpty(e error) bool {
	return errors.Is(e, syscall.ENOTEMPTY) || errors.Is(e, syscall.EEXIST)
}

// printUserRemovals prints what only the user can remove, and where each is likely
// to be. It reads (never writes) the usual files to say which mention the tool.
func printUserRemovals(out io.Writer) {
	home, _ := os.UserHomeDir()
	tilde := func(p string) string {
		if home != "" && strings.HasPrefix(p, home+string(filepath.Separator)) {
			return "~" + p[len(home):]
		}
		return p
	}
	where := func(also string, paths ...string) string {
		var named, found []string
		for _, p := range paths {
			named = append(named, tilde(p))
			if b, e := os.ReadFile(p); e == nil && strings.Contains(string(b), "tireless-watcher") {
				found = append(found, tilde(p))
			}
		}
		s := "usually in " + strings.Join(named, " or ") + also
		if len(found) > 0 {
			s += "; tireless-watcher appears in " + strings.Join(found, ", ")
		}
		return s
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(home, ".config")
	}
	codex := os.Getenv("CODEX_HOME")
	if !filepath.IsAbs(codex) {
		codex = filepath.Join(home, ".codex")
	}
	exe := "tireless-watcher (on your PATH)"
	if p, e := os.Executable(); e == nil {
		if r, e := filepath.EvalSymlinks(p); e == nil {
			p = r
		}
		exe = p
	}
	fmt.Fprintf(out, `Only you can remove these (uninstall changes no configuration):
  The binary: rm %s
  The binding line: %s
    %s.
    The line replaced stock tmux's prefix m (select-pane -m, mark pane). To put that back on
    a running server: tmux bind m select-pane -m   (tmux unbind m would leave m bound to nothing).
  Claude Code hooks: the entries whose command runs tireless-watcher hook,
    %s.
  Codex hooks: the [[hooks.*]] entries whose command runs tireless-watcher hook,
    and any notify = ["tireless-watcher", "hook", "codex-notify"],
    %s.
  Options the tool set on your own windows and panes (@tw-origin, @tw_status,
    @tw_note and the like) go when those windows close.
`, exe, binding,
		where("", filepath.Join(home, ".tmux.conf"), filepath.Join(config, "tmux", "tmux.conf")),
		where(" (or a project's .claude/settings.json or .claude/settings.local.json)", filepath.Join(home, ".claude", "settings.json"), filepath.Join(home, ".claude", "settings.local.json")),
		where("", filepath.Join(codex, "config.toml"), filepath.Join(codex, "hooks.json")))
}
