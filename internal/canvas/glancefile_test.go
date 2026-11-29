package canvas

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// The file's first line is the badge line and every later line holds list entries, so
// the two options' values come out of it unchanged for the one parser.
func TestGlanceFileSplitsIntoTheTwoOptions(t *testing.T) {
	for _, c := range []struct{ in, far, mid string }{
		{":jobs;busy:◐ 2;ok:● 5\nbusy:◐ build-docs\nbad:✗ deploy\n", ":jobs;busy:◐ 2;ok:● 5", "busy:◐ build-docs;bad:✗ deploy"},
		{":jobs\r\nok:one\r\n", ":jobs", "ok:one"},        // CRLF line ends
		{"\nok:a;ok:b\n\n  \nok:c", "", "ok:a;ok:b;ok:c"}, // no badge line, blank lines skipped
		{":a\tb\x1b[31m", ":a b [31m", ""},                // control characters as tmux makes them
		{":only", ":only", ""},
	} {
		far, mid := parseGlanceFile(c.in)
		if far != c.far || mid != c.mid {
			t.Errorf("%q: got far %q mid %q, want %q %q", c.in, far, mid, c.far, c.mid)
		}
	}
}

func glanceFileWindows(panes ...Pane) []window { return []window{{ID: "@1", Panes: panes}} }

func writeGlanceFile(t *testing.T, dir, pane, text string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pane), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A pane's file gives it a glance; a pane that sets an option keeps its option, a dead
// pane gets none, and a file named for no pane of the session is not read.
func TestGlanceFileGivesAPaneItsGlance(t *testing.T) {
	dir := glanceFileDir(t.TempDir(), "4321")
	writeGlanceFile(t, dir, "%1", ":htop;busy:◐ 3\nbusy:◐ make\n")
	writeGlanceFile(t, dir, "%2", ":from-file\n")
	writeGlanceFile(t, dir, "%3", ":dead\n")
	writeGlanceFile(t, dir, "%9", ":nobody\n")
	g := glanceFiles{dir: dir}
	ws := glanceFileWindows(Pane{ID: "%1"}, Pane{ID: "%2", GlanceFar: ":from-option"}, Pane{ID: "%3", Dead: true})
	for i := range ws[0].Panes {
		ws[0].Panes[i].readGlance()
	}
	g.apply(ws, time.Now())
	p := ws[0].Panes
	if p[0].GlanceFar != ":htop;busy:◐ 3" || p[0].GlanceMid != "busy:◐ make" || p[0].Glance == nil || !p[0].GlanceFile {
		t.Errorf("pane %%1: %+v", p[0])
	}
	if p[1].GlanceFar != ":from-option" || p[1].GlanceFile {
		t.Errorf("pane %%2 lost its option to its file: %+v", p[1])
	}
	if p[2].Glance != nil || p[2].GlanceFile {
		t.Errorf("dead pane %%3 drew its file: %+v", p[2])
	}
	if _, ok := g.entries["%9"]; ok {
		t.Error("read the file of a pane the session does not have")
	}
}

// The map rereads a file only when its size or time changed: a file it cannot open but
// whose size and time are as they were keeps its last reading. A change is read at the
// next reading, and a removed file takes the glance with it.
func TestGlanceFileIsReadAgainOnlyWhenItChanges(t *testing.T) {
	dir := glanceFileDir(t.TempDir(), "4321")
	path := filepath.Join(dir, "%1")
	writeGlanceFile(t, dir, "%1", ":one\n")
	g := glanceFiles{dir: dir}
	read := func() Pane {
		ws := glanceFileWindows(Pane{ID: "%1"})
		g.apply(ws, time.Now())
		return ws[0].Panes[0]
	}
	if p := read(); p.GlanceFar != ":one" {
		t.Fatalf("first reading: %+v", p)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if p := read(); p.GlanceFar != ":one" {
		t.Errorf("an unchanged file was read again: %+v", p)
	}
	os.Chmod(path, 0o644)
	writeGlanceFile(t, dir, "%1", ":two\n")
	later := time.Now().Add(time.Second)
	os.Chtimes(path, later, later)
	if p := read(); p.GlanceFar != ":two" {
		t.Errorf("a changed file was not read again: %+v", p)
	}
	os.Remove(path)
	if p := read(); p.Glance != nil || p.GlanceFar != "" {
		t.Errorf("a removed file kept its glance: %+v", p)
	}
}

// Two panes whose files say the same both draw it: a file names one pane, so it is
// never taken for a window-wide value that reads back on every pane.
func TestGlanceFilesThatMatchBothDraw(t *testing.T) {
	dir := glanceFileDir(t.TempDir(), "4321")
	writeGlanceFile(t, dir, "%1", ":htop\n")
	writeGlanceFile(t, dir, "%2", ":htop\n")
	g := glanceFiles{dir: dir}
	ws := glanceFileWindows(Pane{ID: "%1"}, Pane{ID: "%2"})
	g.apply(ws, time.Now())
	tile := &Tile{Panes: ws[0].Panes}
	for i := range tile.Panes {
		if tile.paneGlance(&tile.Panes[i]) == nil {
			t.Errorf("pane %s drew no glance", tile.Panes[i].ID)
		}
	}
}

// The map reads at most glanceFileCap bytes of a file.
func TestGlanceFileReadsAFixedAmount(t *testing.T) {
	dir := glanceFileDir(t.TempDir(), "4321")
	writeGlanceFile(t, dir, "%1", ":big\n"+strings.Repeat("ok:x;", glanceFileCap)+"\nok:after-the-cap\n")
	far, mid, err := readGlanceFile(filepath.Join(dir, "%1"))
	if err != nil || far != ":big" {
		t.Fatalf("far %q err %v", far, err)
	}
	if len(mid) > glanceFileCap || strings.Contains(mid, "after-the-cap") {
		t.Errorf("read past the cap: %d bytes", len(mid))
	}
}

// On the real map: a file written for a pane of a real tmux server, at the path its
// $TMUX and $TMUX_PANE name, reaches the card with no tmux call by the writer; a
// rewrite shows at the next reading, and removing the file takes the glance away.
func TestGlanceFileOnTheRealMap(t *testing.T) {
	h := newHarness(t)
	panes3 := strings.Fields(h.must(t, "list-panes", "-t", h.c.Session+":"+h.windows[3], "-F", "#{pane_id}"))
	if len(panes3) < 2 {
		t.Fatalf("windows[3] has panes %v", panes3)
	}
	dir := glanceFileDir(h.state, h.c.ServerPID)
	writeGlanceFile(t, dir, panes3[0], ":filed;busy:◐ 2;ok:● 1\nbusy:◐ from-a-file\n")
	sizes := h.paneSizes(t)
	h.launch(t)
	s := h.newScreen()
	h.terminal.Write([]byte("3"))
	eventually(t, "the file's badge line", func() bool { s.sync(); _, _, ok := s.find("filed ◐2 ●1"); return ok })
	eventually(t, "the file's list", func() bool { s.sync(); _, _, ok := s.find("◐ from-a-file"); return ok })
	tmp := filepath.Join(dir, ".next")
	if err := os.WriteFile(tmp, []byte(":filed;bad:✗ 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, panes3[0])); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the rewrite", func() bool {
		s.sync()
		_, _, now := s.find("filed ✗1")
		_, _, old := s.find("from-a-file")
		return now && !old
	})
	os.Remove(filepath.Join(dir, panes3[0]))
	eventually(t, "the glance gone with its file", func() bool { s.sync(); _, _, ok := s.find("filed"); return !ok })
	if got := h.paneSizes(t); got != sizes {
		t.Errorf("window sizes changed:\n%s\nwas:\n%s", got, sizes)
	}
}

// The worked example on the real map: scripts/glance-run, wrapping a command in a pane
// of a real tmux server, writes the file at the path its own $TMUX and $TMUX_PANE name,
// the map draws it, and the file and the glance go when the command ends. With
// TW_GLANCE_CAPTURE_DIR set the screens are saved there (the stitch's captures).
func TestGlanceRunScriptOnTheRealMap(t *testing.T) {
	h := newHarness(t)
	script, err := filepath.Abs("../../scripts/glance-run")
	if err != nil {
		t.Fatal(err)
	}
	// The script finds the map's state directory as ${XDG_STATE_HOME}/tireless-watcher.
	xdg := filepath.Join(h.scratch, "xdg")
	os.MkdirAll(xdg, 0o755)
	os.MkdirAll(h.state, 0o700) // the map makes it at launch; the script writes before
	if err := os.Symlink(h.state, filepath.Join(xdg, "tireless-watcher")); err != nil {
		t.Fatal(err)
	}
	w := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "wrapped", "-e", "XDG_STATE_HOME="+xdg, quote(script)+" sleep 10000")
	pane := h.must(t, "list-panes", "-t", h.c.Session+":"+w, "-F", "#{pane_id}")
	index := h.must(t, "display-message", "-p", "-t", h.c.Session+":"+w, "#{window_index}")
	file := filepath.Join(glanceFileDir(h.state, h.c.ServerPID), pane)
	eventually(t, "the script's file", func() bool { _, e := os.Stat(file); return e == nil })
	h.launch(t)
	s := h.newScreen()
	h.terminal.Write([]byte(index))
	capture := func(name string) {
		t.Helper()
		if dir := os.Getenv("TW_GLANCE_CAPTURE_DIR"); dir != "" {
			os.MkdirAll(dir, 0o755)
			if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(strings.Join(s.screenRows(), "\n")+"\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
	}
	eventually(t, "the wrapper's badge line", func() bool { s.sync(); _, _, ok := s.find("sleep ◐"); return ok })
	eventually(t, "the wrapper's list", func() bool { s.sync(); _, _, ok := s.find("○ since"); return ok })
	capture("glance-run-near")
	for _, z := range []string{"75", "60", "50", "40", "33"} {
		h.terminal.Write([]byte("-"))
		eventually(t, "zoom "+z+"%", func() bool { s.sync(); _, _, ok := s.findBar(z + "%"); return ok })
		s.sync()
		if z == "75" || z == "33" {
			capture("glance-run-" + z)
		}
	}
	h.must(t, "send-keys", "-t", pane, "C-c")
	eventually(t, "the file gone with the command", func() bool { _, e := os.Stat(file); return os.IsNotExist(e) })
	eventually(t, "the glance gone with its file", func() bool { s.sync(); _, _, ok := s.find("sleep ◐"); return !ok })
}

// scripts/glance-run's clean-up loop is never a child of the command it watches (review
// L4, 2026-11-28): the command lists no child of its own, and one that reaps until no
// child is left (an init-like wrapper) still ends. The loop still removes the file once
// the command has gone, so kill -0 $$ still names it. No tmux: the script reads only
// $TMUX and $TMUX_PANE.
func TestGlanceRunLoopIsNotTheCommandsChild(t *testing.T) {
	script, err := filepath.Abs("../../scripts/glance-run")
	if err != nil {
		t.Fatal(err)
	}
	xdg := t.TempDir()
	file := filepath.Join(glanceFileDir(filepath.Join(xdg, "tireless-watcher"), "4321"), "%7")
	run := func(t *testing.T, timeout time.Duration, args ...string) (pid int) {
		t.Helper()
		cmd := exec.Command(script, args...)
		cmd.Env = append(os.Environ(), "TMUX=/tmp/tw-test,4321,0", "TMUX_PANE=%7", "XDG_STATE_HOME="+xdg)
		var out strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		pid = cmd.Process.Pid
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out.String())
			}
		case <-time.After(timeout):
			cmd.Process.Kill()
			<-done
			t.Fatalf("%v did not end within %v: it waits on a child", args, timeout)
		}
		eventually(t, "the glance file gone with the command", func() bool { _, e := os.Stat(file); return os.IsNotExist(e) })
		return pid
	}

	t.Run("no child", func(t *testing.T) {
		list := filepath.Join(t.TempDir(), "ps")
		// Once the loop has settled, the command (the script's PID after the exec) lists
		// every process; its only child may be that ps.
		pid := run(t, 10*time.Second, "sh", "-c", `sleep 1.5; test -s "$2" && ps -A -o ppid= -o pid= -o command= >"$1"`, "sh", list, file)
		b, err := os.ReadFile(list)
		if err != nil {
			t.Fatalf("the command did not list processes (was the glance file written?): %v", err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			if f := strings.Fields(line); len(f) > 2 && f[0] == fmt.Sprint(pid) && f[2] != "ps" {
				t.Errorf("the command has a child, the clean-up loop: %s", line)
			}
		}
	})

	t.Run("a reaper ends", func(t *testing.T) {
		if _, err := exec.LookPath("perl"); err != nil {
			t.Skip("perl unavailable")
		}
		// wait() until no child is left, as tini or an init does.
		run(t, 5*time.Second, "perl", "-e", "1 while wait() != -1")
	})
}

// docs/glance-file.md is the code's: its path block, run in sh with a pane's $TMUX and
// $TMUX_PANE, names the file the map reads for that pane; its example file draws the
// badge line and rows the page says; and glance.md links it.
func TestGlanceFileSpecIsTheCodes(t *testing.T) {
	doc, err := os.ReadFile("../../docs/glance-file.md")
	if err != nil {
		t.Fatal(err)
	}
	block := func(fence string) string {
		_, rest, ok := strings.Cut(string(doc), "\n"+fence+"\n")
		if !ok {
			t.Fatalf("docs/glance-file.md has no %q block", fence)
		}
		body, _, _ := strings.Cut(rest, "\n```\n")
		return body + "\n"
	}
	xdg := t.TempDir()
	cmd := exec.Command("sh", "-c", block("```sh path")+`printf %s "$f"`)
	cmd.Env = append(os.Environ(), "TMUX=/tmp/odd,name/default,4321,0", "TMUX_PANE=%12", "XDG_STATE_HOME="+xdg)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(glanceFileDir(filepath.Join(xdg, "tireless-watcher"), "4321"), "%12"); string(out) != want {
		t.Errorf("the path block names %q, the map reads %q", out, want)
	}
	if _, err := os.Stat(filepath.Dir(string(out))); err != nil {
		t.Errorf("the path block did not make its directory: %v", err)
	}
	far, mid := parseGlanceFile(block("```text"))
	g := parseGlance(far, mid)
	if got := badgeText(g, 80); got != "htop ◐3 ✗1" || !strings.Contains(string(doc), "draws `"+got+"`") {
		t.Errorf("the example's badge line draws %q", got)
	}
	if len(g.mid) != 3 {
		t.Errorf("the example has %d list rows, the page says three", len(g.mid))
	}
	guide, err := os.ReadFile("../../docs/glance.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(guide), "](glance-file.md)") {
		t.Error("docs/glance.md does not link glance-file.md")
	}
}

// A file older than the server's start was left by an earlier server whose PID this one
// reuses: the map ignores it, and reads one written since.
func TestGlanceFileOlderThanTheServerIsIgnored(t *testing.T) {
	dir := glanceFileDir(t.TempDir(), "4321")
	writeGlanceFile(t, dir, "%1", ":stale\n")
	writeGlanceFile(t, dir, "%2", ":fresh\n")
	start := time.Now().Add(-time.Minute)
	old := start.Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "%1"), old, old); err != nil {
		t.Fatal(err)
	}
	g := glanceFiles{dir: dir, since: start}
	ws := glanceFileWindows(Pane{ID: "%1"}, Pane{ID: "%2"})
	g.apply(ws, time.Now())
	if p := ws[0].Panes[0]; p.Glance != nil {
		t.Errorf("drew a file older than the server: %+v", p)
	}
	if p := ws[0].Panes[1]; p.GlanceFar != ":fresh" {
		t.Errorf("a file newer than the server did not draw: %+v", p)
	}
}

// `tireless-watcher glance-path` prints the path the map reads for the current pane, or
// for -t's, on a real tmux server, and makes its directory; the server's start reads.
func TestGlancePathNamesTheFileTheMapReads(t *testing.T) {
	if _, e := exec.LookPath("tmux"); e != nil {
		t.Skip("tmux unavailable")
	}
	server := tmux.Server{Socket: fmt.Sprintf("tw-glance-path-%d-%d", os.Getpid(), time.Now().UnixNano())}
	if _, err := server.Run("new-session", "-d", "-x", "80", "-y", "24", "sleep 10000"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Discard() })
	row, err := server.Run("display-message", "-p", "#{socket_path},#{pid},0 #{pid} #{pane_id}")
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(row)
	env, pid, pane := f[0], f[1], f[2]
	xdg := t.TempDir()
	t.Setenv("XDG_STATE_HOME", xdg)
	t.Setenv("TMUX", env)
	want := filepath.Join(glanceFileDir(filepath.Join(xdg, "tireless-watcher"), pid), pane)
	for _, c := range []struct {
		pane string
		args []string
	}{{pane, nil}, {"", []string{"-t", pane}}} {
		t.Setenv("TMUX_PANE", c.pane)
		var out strings.Builder
		if err := runGlancePath(c.args, &out); err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if got := strings.TrimSpace(out.String()); got != want {
			t.Errorf("%v: printed %q, the map reads %q", c.args, got, want)
		}
	}
	if _, err := os.Stat(filepath.Dir(want)); err != nil {
		t.Errorf("did not make the directory: %v", err)
	}
	if err := runGlancePath([]string{"-x"}, io.Discard); err == nil {
		t.Error("took an unknown flag")
	}
	if s := serverStart(server); s.IsZero() || time.Since(s) > time.Minute {
		t.Errorf("server start %v", s)
	}
}
