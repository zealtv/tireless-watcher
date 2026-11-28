package canvas

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// A glance file (glance-for-any-program, 2026-11-28; spec: docs/glance-file.md). A
// program, or an agent or wrapper working for it, may publish its pane's glance by
// writing a plain text file instead of setting the two pane options, so it makes no
// tmux call of its own (Bob: "super simple… maybe a file the agent can write to").
//
// The file for pane %N of the tmux server whose PID is P lives at
//
//	<state>/glance/<P>/%N
//
// where <state> is the map's state directory (${XDG_STATE_HOME:-~/.local/state}/
// tireless-watcher by default). The server PID and the pane ID are both in the program's
// own environment ($TMUX and $TMUX_PANE), and tmux never reuses a pane ID within one
// server, so a path names one pane for the life of its server. Its first line is the
// badge line, written as @tw-glance-far is; every later line holds list entries,
// written as @tw-glance-mid is (one per line, or several joined by ";"). The glance
// parser reads them unchanged, so one guide covers both forms.
//
// The map lists the directory once per reading (the tick that already runs list-panes,
// once a second) and rereads a file only when its size or modification time changed,
// at most glanceFileCap bytes of it. A pane that has either option, by any scope, keeps its
// options: the file is ignored for it. A file older than the server's start is ignored too:
// it was left by an earlier server whose PID this one reuses.

// glanceFileCap is how many bytes of a file the map reads: the two options' caps
// together, so a file holds no more than the options could.
const glanceFileCap = 2 * glanceReadCap

// glanceFiles caches the files of one server's directory between readings.
type glanceFiles struct {
	dir     string    // <state>/glance/<server PID>; "" turns the files off
	since   time.Time // the server's start (#{start_time}): an older file is an earlier server's
	entries map[string]glanceFileEntry
}

type glanceFileEntry struct {
	size     int64
	mod      time.Time
	far, mid string
}

// serverStart is when the server started, read once (#{start_time}); zero if tmux would
// not say, which ignores no file.
func serverStart(server tmux.Server) time.Time {
	out, e := server.Run("display-message", "-p", "#{start_time}")
	if n, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64); e == nil && err == nil && n > 0 {
		return time.Unix(n, 0)
	}
	return time.Time{}
}

// runGlancePath is `tireless-watcher glance-path [-t pane]`: it prints the path the map
// reads for the pane (the current one, $TMUX_PANE, by default) and makes its directory,
// so a writer and the map agree on the state directory and no one parses $TMUX.
func runGlancePath(args []string, out io.Writer) error {
	const usage = "usage: tireless-watcher glance-path [-t pane]"
	pane := os.Getenv("TMUX_PANE")
	switch {
	case len(args) == 2 && args[0] == "-t":
		pane = args[1]
	case len(args) != 0:
		return fmt.Errorf(usage)
	}
	server, err := scriptServer(os.Getenv("TMUX"))
	if err != nil {
		return err
	}
	if pane == "" {
		return fmt.Errorf("$TMUX_PANE is empty: name a pane with -t")
	}
	row, err := server.Run("display-message", "-p", "-t", pane, "#{pid} #{pane_id}")
	if err != nil {
		return err
	}
	pid, id, _ := strings.Cut(strings.TrimSpace(row), " ")
	state, err := defaultStateDir()
	if err != nil {
		return err
	}
	dir := glanceFileDir(state, pid)
	if dir == "" || !strings.HasPrefix(id, "%") {
		return fmt.Errorf("tmux did not name pane %s", pane)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, filepath.Join(dir, id))
	return err
}

// glanceFileDir is where the files of the server whose PID is pid live.
func glanceFileDir(state, pid string) string {
	if state == "" || pid == "" {
		return ""
	}
	return filepath.Join(state, "glance", pid)
}

// apply gives each live pane of ws that sets neither glance option the glance its file
// holds, if it has one. One ReadDir a reading; a file is read again only when it changed.
func (g *glanceFiles) apply(ws []window) {
	if g.dir == "" {
		return
	}
	want := map[string]bool{}
	for _, w := range ws {
		for _, p := range w.Panes {
			if !p.Dead && p.GlanceFar == "" && p.GlanceMid == "" {
				want[p.ID] = true
			}
		}
	}
	seen := map[string]glanceFileEntry{}
	if len(want) > 0 {
		list, _ := os.ReadDir(g.dir) // a missing directory is no files
		for _, d := range list {
			name := d.Name()
			if !want[name] || !d.Type().IsRegular() {
				continue
			}
			info, e := d.Info()
			if e != nil || info.ModTime().Before(g.since) {
				continue
			}
			old, ok := g.entries[name]
			if !ok || old.size != info.Size() || !old.mod.Equal(info.ModTime()) {
				far, mid, e := readGlanceFile(filepath.Join(g.dir, name))
				if e != nil {
					continue
				}
				old = glanceFileEntry{size: info.Size(), mod: info.ModTime(), far: far, mid: mid}
			}
			seen[name] = old
		}
	}
	g.entries = seen
	for i := range ws {
		for j := range ws[i].Panes {
			p := &ws[i].Panes[j]
			if f, ok := seen[p.ID]; ok && want[p.ID] && (f.far != "" || f.mid != "") {
				p.GlanceFar, p.GlanceMid, p.GlanceFile = f.far, f.mid, true
				p.readGlance()
			}
		}
	}
}

// readGlanceFile reads the first glanceFileCap bytes of a glance file as the two
// options' values: the first line the badge line, the rest the list.
func readGlanceFile(path string) (far, mid string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, glanceFileCap))
	if err != nil {
		return "", "", err
	}
	far, mid = parseGlanceFile(string(b))
	return far, mid, nil
}

// parseGlanceFile splits a file's text into the two options' values. Line ends may be
// \n or \r\n; any other control character becomes a space, as tmux makes it in an
// option (ctrlFree). Blank list lines are skipped.
func parseGlanceFile(s string) (far, mid string) {
	s = strings.ToValidUTF8(s, "")
	lines := strings.Split(s, "\n")
	clean := func(l string) string {
		l = strings.TrimSuffix(l, "\r")
		return strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f {
				return ' '
			}
			return r
		}, l)
	}
	far = clean(lines[0])
	var rows []string
	for _, l := range lines[1:] {
		if l = clean(l); strings.TrimSpace(l) != "" {
			rows = append(rows, l)
		}
	}
	return far, strings.Join(rows, ";")
}
