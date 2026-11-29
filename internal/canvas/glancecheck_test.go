package canvas

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// glance-check (2026-11-28): `tireless-watcher glance-check [-t pane]` shows how the map
// reads and draws a pane's glance file, with the map's own parser and renderer.

func checkText(t *testing.T, path string, since, now time.Time) (string, error) {
	t.Helper()
	var out strings.Builder
	err := checkGlance(&out, path, since, now)
	return out.String(), err
}

func wantLines(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("the check does not say %q:\n%s", w, out)
		}
	}
}

// Each badge and row as parsed, what is ignored and why (the jump-keys worker's `bbusy`
// among them), and the map's drawing of the box and of a far card.
func TestGlanceCheckShowsTheParseAndWhatIsIgnored(t *testing.T) {
	dir := glanceFileDir(t.TempDir(), "4321")
	var rows []string
	for i := 0; i < 17; i++ {
		rows = append(rows, fmt.Sprintf("quiet:r%d", i))
	}
	writeGlanceFile(t, dir, "%7", ":jobs;busy:◐ 2;bbusy:◐ typo;nocolon;ok:\n"+
		"ok:tests › 9/9 pass\n\nhold:a;hold:b\nbusy:"+strings.Repeat("x", 70)+"\n"+strings.Join(rows, "\n")+"\n")
	path := filepath.Join(dir, "%7")
	out, err := checkText(t, path, time.Time{}, time.Now())
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	wantLines(t, out,
		"file     "+path,
		"(fresh;",
		`1  label  text "jobs" (4 cells)`,
		`2  busy   mark ◐  text "2" (1 cell)`,
		`3  plain  mark ◐  text "typo"`,
		`4  plain  text "nocolon"`,
		`1  ok     mark ● (the role's)  head "tests" (5 cells)  body "9/9 pass"`,
		`badge 3: role "bbusy" is not one of ok busy hold bad other quiet or empty, so it draws plain`,
		`badge 4 "nocolon": no colon, so it has no role and draws plain`,
		`badge "ok:": no text after its role`,
		"line 3: blank, skipped",
		`line 4: ";" splits it into 2 rows`,
		"row 4: cut to 60 cells (it has 70)",
		"5 rows after the first 16: not drawn, counted in the last row's +N",
		"box, 30 cells wide",
		"far card (33%",
	)
	box := out[strings.Index(out, "box, 30"):strings.Index(out, "far card")]
	wantLines(t, box, "jobs ◐2 ◐ typo", "● tests", "9/9 pass")
	if strings.Contains(out, "ignored  nothing") {
		t.Error("said nothing is ignored")
	}
}

// The box the check draws is the map's own: the same pane drawn by a one-card map at mid
// zoom shows the same rows.
func TestGlanceCheckDrawsWithTheMapsRenderer(t *testing.T) {
	p := glancePane(":jobs;busy:◐ 2", "ok:tests › pass", Pane{ID: "%7", GlanceFile: true})
	got := glanceCheckDraw(p, "%7", false)
	q := p
	rows := max(minMidH, 4+len(p.Glance.mid))
	q.Width, q.Height = glanceCheckWidth, rows
	tile := &Tile{ID: "@0", Name: "pane %7", Win: Size{glanceCheckWidth, rows}, Panes: []Pane{q}}
	tile.Layout.Geometry.Reference = Size{glanceCheckWidth, rows}
	tile.Layout.Geometry.Position = Point{1, 1}
	want := dedent(nonEmpty(glanceRows(t, tile, 1.0)[1:]))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the check draws:\n%s\nthe map draws:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if far := strings.Join(glanceCheckDraw(p, "%7", true), "\n"); !strings.Contains(far, "jobs ◐2") || strings.Contains(far, "tests") {
		t.Errorf("the far card shows more or less than the badge line:\n%s", far)
	}
}

func nonEmpty(rows []string) (out []string) {
	for _, r := range rows {
		if r != "" {
			out = append(out, r)
		}
	}
	return out
}

// A stale file's age shows in the check's box as on the map; a missing file, one older
// than the server and one with no entry are errors after the report.
func TestGlanceCheckAgeAndFailures(t *testing.T) {
	dir := glanceFileDir(t.TempDir(), "4321")
	writeGlanceFile(t, dir, "%1", ":htop;busy:◐ 3\n")
	path := filepath.Join(dir, "%1")
	written := time.Now().Add(-time.Hour).Truncate(time.Second)
	os.Chtimes(path, written, written)
	out, err := checkText(t, path, time.Time{}, written.Add(12*time.Minute+5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	wantLines(t, out, "12m ago (the box shows 12m;", "htop ◐3 12m")

	if out, err := checkText(t, filepath.Join(dir, "%2"), time.Time{}, time.Now()); err == nil || !strings.Contains(out, "no file") {
		t.Errorf("a missing file: %v\n%s", err, out)
	}
	if out, err := checkText(t, path, written.Add(time.Minute), time.Now()); err == nil || !strings.Contains(out, "older than the tmux server") {
		t.Errorf("a file older than the server: %v\n%s", err, out)
	}
	writeGlanceFile(t, dir, "%3", "busy:\n\n")
	if out, err := checkText(t, filepath.Join(dir, "%3"), time.Time{}, time.Now()); err == nil || !strings.Contains(out, "drawn    nothing") {
		t.Errorf("a file with no entry: %v\n%s", err, out)
	}
}

// On a real tmux server: glance-check reads the file glance-path names, makes no
// directory (it is read-only), and refuses an unknown flag.
func TestGlanceCheckOnARealServer(t *testing.T) {
	if _, e := exec.LookPath("tmux"); e != nil {
		t.Skip("tmux unavailable")
	}
	server := tmux.Server{Socket: fmt.Sprintf("tw-glance-check-%d-%d", os.Getpid(), time.Now().UnixNano())}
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
	t.Setenv("TMUX_PANE", pane)
	dir := glanceFileDir(filepath.Join(xdg, "tireless-watcher"), pid)
	var out strings.Builder
	if err := runGlanceCheck(nil, &out); err == nil || !strings.Contains(out.String(), "no file") {
		t.Errorf("no file yet: %v\n%s", err, out.String())
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("glance-check made the directory: %v", err)
	}
	writeGlanceFile(t, dir, pane, ":real;ok:● 1\n")
	out.Reset()
	if err := runGlanceCheck([]string{"-t", pane}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	wantLines(t, out.String(), "file     "+filepath.Join(dir, pane), "real ●1")
	// The server's start comes in the same call: a file from before it is an earlier server's.
	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(dir, pane), old, old)
	out.Reset()
	if err := runGlanceCheck(nil, &out); err == nil || !strings.Contains(out.String(), "older than the tmux server") {
		t.Errorf("a file older than the server: %v\n%s", err, out.String())
	}
	if err := runGlanceCheck([]string{"-x"}, &out); err == nil {
		t.Error("took an unknown flag")
	}
}
