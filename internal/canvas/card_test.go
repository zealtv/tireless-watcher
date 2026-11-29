package canvas

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadGit(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// A plain repository, read from a subdirectory.
	write(t, filepath.Join(root, "alpha", ".git", "HEAD"), "ref: refs/heads/feature/x\n")
	write(t, filepath.Join(root, "alpha", "pkg", "deep", "file"), "")
	// A detached HEAD.
	write(t, filepath.Join(root, "beta", ".git", "HEAD"), "0123456789abcdef0123456789abcdef01234567\n")
	// A worktree: .git is a file naming the real git directory.
	write(t, filepath.Join(root, "gamma", ".git"), "gitdir: "+filepath.Join(root, "alpha-meta", "worktrees", "gamma")+"\n")
	write(t, filepath.Join(root, "alpha-meta", "worktrees", "gamma", "HEAD"), "ref: refs/heads/overview-cards\n")
	// A relative gitdir (submodules write these).
	write(t, filepath.Join(root, "delta", ".git"), "gitdir: ../delta-meta\n")
	write(t, filepath.Join(root, "delta-meta", "HEAD"), "ref: refs/heads/main\n")
	// A corrupt .git file and an unborn directory.
	write(t, filepath.Join(root, "eps", ".git"), "not a gitdir line\n")
	write(t, filepath.Join(root, "plain", "x"), "")

	for _, tc := range []struct{ dir, repo, branch string }{
		{filepath.Join(root, "alpha"), "alpha", "feature/x"},
		{filepath.Join(root, "alpha", "pkg", "deep"), "alpha", "feature/x"},
		{filepath.Join(root, "beta"), "beta", "0123456"},
		{filepath.Join(root, "gamma"), "gamma", "overview-cards"},
		{filepath.Join(root, "delta"), "delta", "main"},
		{filepath.Join(root, "eps"), "", ""},
		{filepath.Join(root, "plain"), "", ""},
		{filepath.Join(root, "missing", "dir"), "", ""},
		{"relative/path", "", ""},
		{"", "", ""},
	} {
		repo, branch := readGit(tc.dir)
		// The temp directory may itself sit inside a repository, in which case the
		// directories with no repository of their own find that one: skip the
		// "none" cases then.
		if tc.repo == "" && repo != "" && !hasGitAbove(root) {
			t.Errorf("%q: found repo %q branch %q, want none", tc.dir, repo, branch)
		} else if tc.repo != "" && (repo != tc.repo || branch != tc.branch) {
			t.Errorf("%q: got %q %q, want %q %q", tc.dir, repo, branch, tc.repo, tc.branch)
		}
	}
}

func hasGitAbove(dir string) bool {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		if filepath.Dir(d) == d {
			return false
		}
	}
}

func TestGitCacheAnswersFromMemoryUntilTTL(t *testing.T) {
	root := t.TempDir()
	head := filepath.Join(root, "r", ".git", "HEAD")
	write(t, head, "ref: refs/heads/one\n")
	var g gitCache
	now := time.Now()
	if _, b := g.lookup(filepath.Join(root, "r"), now); b != "one" {
		t.Fatalf("branch %q", b)
	}
	write(t, head, "ref: refs/heads/two\n")
	if _, b := g.lookup(filepath.Join(root, "r"), now.Add(gitTTL-time.Second)); b != "one" {
		t.Fatalf("answer changed inside the TTL: %q", b)
	}
	if _, b := g.lookup(filepath.Join(root, "r"), now.Add(gitTTL)); b != "two" {
		t.Fatalf("answer stale after the TTL: %q", b)
	}
	// Directories not asked about since the last sweep are dropped.
	g.sweep() // marks used entries unused
	g.sweep() // drops them
	if len(g.entries) != 0 {
		t.Fatalf("cache kept %d unused entries", len(g.entries))
	}
}

func TestCleanPaneTitle(t *testing.T) {
	host, _ := os.Hostname()
	for _, tc := range []struct{ title, command, want string }{
		{"", "zsh", ""},
		{host, "zsh", ""},
		{"zsh", "zsh", ""},
		{"  ✳  Claude   Code ", "node", "✳ Claude Code"},
		{"a\x1b[31mb\tc", "x", "a [31mb c"},
	} {
		if got := cleanPaneTitle(tc.title, tc.command); got != tc.want {
			t.Errorf("cleanPaneTitle(%q, %q) = %q, want %q", tc.title, tc.command, got, tc.want)
		}
	}
}

// windows reads each pane's rectangle from window_layout and its fields from the
// same call; the dead pane, the active pane and the order all come out right.
func TestWindowsReadsPanes(t *testing.T) {
	h := newCardServer(t)
	h.run(t, "set-option", "-g", "remain-on-exit", "on")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := h.run(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", "s:", "-n", "cards one ", "-c", dir, "sleep 10000")
	h.run(t, "split-window", "-d", "-h", "-t", w, "-c", dir, "exit 3")
	h.run(t, "split-window", "-d", "-v", "-t", w+".0", "-c", dir, "sleep 10001")
	h.run(t, "select-pane", "-t", w+".1")
	h.run(t, "select-pane", "-T", "✳ title  with  spaces", "-t", w+".1")
	c := Context{Server: h.server, Session: h.session}
	var got window
	eventually(t, "dead pane read", func() bool {
		ws, e := c.windows()
		if e != nil {
			t.Fatal(e)
		}
		for _, x := range ws {
			if x.ID == w {
				got = x
			}
		}
		return got.Dead
	})
	if got.Name != "cards one " {
		t.Errorf("window name %q", got.Name)
	}
	if len(got.Panes) != 3 || got.Size != (Size{120, 40}) || got.Zoomed {
		t.Fatalf("size %+v panes %+v", got.Size, got.Panes)
	}
	rows := h.run(t, "list-panes", "-t", w, "-F", "#{pane_id}\t#{pane_left}\t#{pane_top}\t#{pane_width}\t#{pane_height}\t#{pane_active}\t#{pane_dead}")
	byID := map[string]Pane{}
	for _, p := range got.Panes {
		byID[p.ID] = p
	}
	for _, row := range strings.Split(rows, "\n") {
		f := strings.Split(row, "\t")
		p, ok := byID[f[0]]
		if !ok {
			t.Fatalf("pane %s missing from %+v", f[0], got.Panes)
		}
		if p.X != atoi(f[1]) || p.Y != atoi(f[2]) || p.Width != atoi(f[3]) || p.Height != atoi(f[4]) || p.Active != (f[5] == "1") || p.Dead != (f[6] == "1") {
			t.Errorf("pane %s: %+v, tmux says %s", f[0], p, row)
		}
		if p.Path != dir && !p.Dead { // tmux reports no path for a dead pane
			t.Errorf("pane %s path %q, want %q", f[0], p.Path, dir)
		}
	}
	dead, active := 0, 0
	for _, p := range got.Panes {
		if p.Dead {
			dead++
		}
		if p.Active {
			active++
			if p.Title != "✳ title with spaces" {
				t.Errorf("active pane title %q", p.Title)
			}
		}
	}
	if dead != 1 || active != 1 {
		t.Errorf("dead %d active %d in %+v", dead, active, got.Panes)
	}
}

// A layout that will not parse still leaves every pane on the card.
func TestArrangePanesFallsBack(t *testing.T) {
	panes := []Pane{{ID: "%1"}, {ID: "%2"}}
	for _, layout := range []string{"", "junk", "abcd,10x4,0,0,9"} { // the last names a pane tmux did not list
		size, out := arrangePanes(layout, append([]Pane(nil), panes...))
		if len(out) != 2 || size.Width <= 0 || size.Height <= 0 || out[0].ID != "%1" || out[1].ID != "%2" || out[1].Y <= out[0].Y {
			t.Errorf("layout %q: %+v %+v", layout, size, out)
		}
	}
}

// Floating panes, a zoomed window and a dead pane, as tmux 3.7b reports them, under
// the base-index Bob's own tmux sets (window indices start at 1).
func TestWindowsReadsFloatingZoomedAndDeadPanes(t *testing.T) {
	h := newCardServer(t)
	h.run(t, "set-option", "-g", "base-index", "1")
	h.run(t, "set-option", "-g", "remain-on-exit", "on")
	w := h.run(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", "s:", "-n", "mix", "sleep 10000")
	h.run(t, "split-window", "-d", "-h", "-t", w, "exit 3")
	float, e := h.server.Run("new-pane", "-d", "-P", "-F", "#{pane_id}", "-t", w, "-x", "30", "-y", "10", "sleep 10001")
	if e != nil && strings.Contains(e.Error(), "unknown command: new-pane") {
		// Floating panes came after tmux 3.4 (Linux Mint 22.3's tmux, 2026-11-28).
		t.Skip("this tmux has no floating panes (new-pane)")
	} else if e != nil {
		t.Fatal(e)
	}
	c := Context{Server: h.server, Session: h.session}
	find := func() window {
		t.Helper()
		ws, e := c.windows()
		if e != nil {
			t.Fatal(e)
		}
		for _, x := range ws {
			if x.ID == w {
				return x
			}
		}
		t.Fatal("window not read")
		return window{}
	}
	var got window
	eventually(t, "dead pane read", func() bool { got = find(); return got.Dead })
	if len(got.Panes) != 3 || got.Zoomed {
		t.Fatalf("panes %+v zoomed %v", got.Panes, got.Zoomed)
	}
	// The float comes last, once, with the geometry tmux reports for it.
	last := got.Panes[len(got.Panes)-1]
	if last.ID != float || !last.Float {
		t.Fatalf("the floating pane %s is not last or not marked: %+v", float, got.Panes)
	}
	rows := h.run(t, "list-panes", "-t", w, "-F", "#{pane_id}\t#{pane_left}\t#{pane_top}\t#{pane_width}\t#{pane_height}\t#{pane_floating_flag}")
	byID := map[string]Pane{}
	for _, p := range got.Panes {
		byID[p.ID] = p
	}
	for _, row := range strings.Split(rows, "\n") {
		f := strings.Split(row, "\t")
		p := byID[f[0]]
		if p.X != atoi(f[1]) || p.Y != atoi(f[2]) || p.Width != atoi(f[3]) || p.Height != atoi(f[4]) || p.Float != (f[5] == "1") {
			t.Errorf("pane %s: %+v, tmux says %s", f[0], p, row)
		}
	}
	dead := 0
	for _, p := range got.Panes {
		if p.Dead {
			dead++
		}
	}
	if dead != 1 {
		t.Errorf("%d dead panes in %+v", dead, got.Panes)
	}
	// Zoomed: tmux's window_layout keeps the tiling; the card is marked, and still
	// shows every pane.
	h.run(t, "resize-pane", "-Z", "-t", w+".1")
	zoomed := find()
	if !zoomed.Zoomed || len(zoomed.Panes) != 3 {
		t.Fatalf("zoomed window read as zoomed=%v with %d panes", zoomed.Zoomed, len(zoomed.Panes))
	}
	// While a window is zoomed tmux 3.7b reports no floating flag and no trailer, so
	// the float shows as an ordinary box then (as read 2026-11-22); the card is marked.
	card := &Tile{ID: w, Name: "mix"}
	card.setWindow(zoomed)
	if !strings.Contains(card.displayName(), "zoomed") {
		t.Errorf("a zoomed window's card is not marked: %q", card.displayName())
	}
}
