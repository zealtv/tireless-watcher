package canvas

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The card model (2026-11-22, overview-cards).
//
// A window is drawn as a card, from what tmux formats say about it and nothing
// else: no client is attached to it, nothing is captured from it, and nothing the
// map does can change its size. Tile (model.go) holds one card. Its panes are read
// by Context.windows in the same single list-panes call as the status signals, and
// stored as []Pane. Levels of detail (render.go) are chosen by zoom:
//
//	far   name and the top state mark; meters and status text in the body (meters.go)
//	mid   the panes as proportional boxes: title, meters, command, repo and branch, state
//	near  mid, scaled up; with the live near view on, each pane's screen (live.go)
//
// Seams left for the stitches that build on this one:
//
//   - paneBody (cardview.go) returns the lines a box shows and is the only place a
//     box's text is chosen;
//   - paneKind is the one place a pane's state is decided; agent-detectors (detect.go)
//     reads each pane's recent screen from Tile.Screens (snippet.go) there, and
//     rolls the panes' states up into Status.Agent for the title bar and the counts.

// Pane is one pane of a window as the card knows it.
type Pane struct {
	ID                  string // "%3"
	X, Y, Width, Height int    // its rectangle in the window, in the window's own cells (from window_layout)
	Active, Dead        bool
	Float               bool   // a floating pane (tmux new-pane): drawn over the tiled ones
	Command             string // pane_current_command
	Title               string // pane_title (a shell's default is the host name: see cleanPaneTitle)
	Path                string // pane_current_path
	Repo, Branch        string // from Path, by gitCache; empty outside a repository
	Meters              string // its @tw-meters option as read, unparsed (meters.go)
	// Its report, as tmux gave it (a window-wide value reads back on every pane, a
	// pane's own wins for its pane), unparsed; Pane.report parses it (voice.go).
	Status, StatusText, Note, StatusAt string
	// Wake is its @tw_wake as read, unparsed: when a sleeping report ends (sleep.go).
	Wake string
	// Idle is its @tw-idle line as read, unparsed: what it is ready to do (voice.go).
	// Widget says it set @tw-widget (any non-empty value): the box draws only what its
	// program publishes (paneBody).
	Idle   string
	Widget bool
	// GlanceFar and GlanceMid are its @tw-glance-far (badge line) and @tw-glance-mid
	// (list) as read; Glance is them parsed when the reading came in (glance.go), nil
	// when neither holds an entry. panesEqual compares the raw text, not the parse.
	// GlanceFile says they came from the pane's glance file, not its options
	// (glancefile.go): a file is the pane's own, so it is never taken for a window's value.
	// GlanceAge is that file's age as its box's head row draws it ("12m"), "" while
	// it is fresh (glanceAge); being text, it changes, and redraws, once a minute at most.
	GlanceFar, GlanceMid string
	GlanceFile           bool
	GlanceAge            string
	Glance               *glance
}

// paneKind is a pane's state: what colours its box. A dead pane is dead whatever
// its window says. The window's bell, quiet and activity are readings about the
// window, which tmux cannot pin on one pane, so every live pane shows them. Two
// readings are per pane: the pane's own hook report (what its program set on it, or
// the window-wide value every pane reads back) and a detector's (detect.go), whose
// agent state replaces the window's rolled-up one. They rank where Priority puts
// them: a detected wait wins over other hooks, then the remaining hook and
// detector states outrank activity and silence.
func (t *Tile) paneKind(p *Pane) Kind {
	if p.Dead {
		return KindDead
	}
	s := t.Status
	s.Dead = false
	// The pane's own report sets its state, not the window's speaking one: with a
	// window-wide value every pane reads the same, as before.
	r := p.report()
	s.Hook = r.kind
	// The window's Overdue is its speaking sleeper's. A pane reads only its own report:
	// another pane's overdue sleep must not turn this box ⏰ (review M1).
	s.Overdue = sleepOverdue(r, t.asOf)
	if s.Overdue {
		s.Hook = KindNone
	}
	if s.StaleWork && s.Hook == KindWork {
		s.Hook = KindNone
	}
	s.Agent = t.Agents[p.ID].kind()
	if s.StaleWork && s.Agent == KindAgentWork {
		s.Agent = KindNone
	}
	return s.Top()
}

// panesEqual says two readings of a window's panes match, so a refresh that found
// nothing new does not redraw the card.
func panesEqual(a, b []Pane) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		// The setter's stamp is not drawn (the signals carry it, for the age); a hook that
		// re-stamps a `work` report at every tool call must not redraw the card (review L4).
		x, y := a[i], b[i]
		x.StatusAt, y.StatusAt = "", ""
		x.Glance, y.Glance = nil, nil // a parse of the raw text compared above
		if x != y {
			return false
		}
	}
	return true
}

// hostNames are the names a shell's default pane title shows (tmux sets the title
// to the host name until a program changes it). A card leaves them out.
var hostNames = func() map[string]bool {
	names := map[string]bool{}
	if h, err := os.Hostname(); err == nil {
		names[h] = true
		names[strings.SplitN(h, ".", 2)[0]] = true
	}
	return names
}()

// cleanPaneTitle is the title worth showing: not empty, not the host name, and
// free of terminal controls.
func cleanPaneTitle(title, command string) string {
	title = strings.Join(strings.Fields(cleanTitle(title)), " ")
	if title == "" || hostNames[title] || title == command {
		return ""
	}
	return title
}

// gitCache answers "which repository and branch is this directory in" from files
// alone: it reads .git/HEAD, never starts git, and remembers each answer for
// gitTTL, so a map redrawing twenty times a second asks nothing of the disk.
// Entries a refresh did not ask about are dropped, so it cannot grow.
type gitCache struct {
	entries map[string]gitEntry
}

type gitEntry struct {
	repo, branch string
	read         time.Time
	used         bool
}

// gitTTL is how long a directory's answer stands. A branch switch shows within it.
const gitTTL = 5 * time.Second

func (g *gitCache) lookup(dir string, now time.Time) (repo, branch string) {
	if dir == "" {
		return "", ""
	}
	if g.entries == nil {
		g.entries = map[string]gitEntry{}
	}
	e, ok := g.entries[dir]
	if !ok || now.Sub(e.read) >= gitTTL {
		e.repo, e.branch = readGit(dir)
		e.read = now
	}
	e.used = true
	g.entries[dir] = e
	return e.repo, e.branch
}

// sweep forgets the directories nobody asked about since the last sweep.
func (g *gitCache) sweep() {
	for dir, e := range g.entries {
		if !e.used {
			delete(g.entries, dir)
			continue
		}
		e.used = false
		g.entries[dir] = e
	}
}

// maxGitAscent bounds how far up from a pane's directory the search for .git goes.
const maxGitAscent = 40

// readGit finds the repository containing dir: the nearest ancestor with a .git
// directory, or a .git file (a worktree or submodule: "gitdir: <path>"). repo is
// that ancestor's name. branch is the checked-out branch, or the first seven
// characters of a detached HEAD. Anything unreadable gives empty strings.
func readGit(dir string) (repo, branch string) {
	if !filepath.IsAbs(dir) {
		return "", ""
	}
	for i, d := 0, filepath.Clean(dir); i < maxGitAscent; i++ {
		gitPath := filepath.Join(d, ".git")
		if info, err := os.Lstat(gitPath); err == nil {
			gitDir := gitPath
			if !info.IsDir() {
				data, err := os.ReadFile(gitPath)
				if err != nil || len(data) > 4096 {
					return "", ""
				}
				target, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
				if !ok {
					return "", ""
				}
				if !filepath.IsAbs(target) {
					target = filepath.Join(d, target)
				}
				gitDir = target
			}
			return filepath.Base(d), readHead(gitDir)
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return "", ""
}

func readHead(gitDir string) string {
	f, err := os.Open(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	head := strings.TrimSpace(string(buf[:n]))
	if ref, ok := strings.CutPrefix(head, "ref: "); ok {
		return strings.TrimPrefix(ref, "refs/heads/")
	}
	if len(head) >= 7 {
		return head[:7]
	}
	return ""
}
