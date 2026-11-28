package canvas

import (
	"os/exec"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// A background job is a snapshot shell under the hook's Claude ancestor, not on the
// hook's own path to it; MCP servers and other children are not, and with no Claude
// ancestor there are none. The table is the shape seen live on 2026-11-28 (macOS).
func TestBackgroundJobsFindsSnapshotShellsBesideTheHook(t *testing.T) {
	snap := "/bin/zsh -c source /u/.claude/shell-snapshots/snapshot-zsh-1795817732443-9wckdm.sh 2>/dev/null || true && eval 'go test ./...'"
	table := parseProcs(`
    1     0 /sbin/launchd
23778     1 tmux
97770 23778 -zsh
97880 97770 claude
72562 97880 ` + snap + `
72600 72562 go test ./...
21880 97880 caffeinate -i -t 300
21900 97880 node /opt/mcp/server.js
30000 97880 /bin/sh -c tireless-watcher hook done
30001 30000 tireless-watcher hook done
30100 97880 ` + snap + `
30101 30100 tireless-watcher hook done
`)
	for _, c := range []struct {
		name string
		self int
		want []int
	}{
		{"hook in a plain shell", 30001, []int{72562, 30100}},
		{"hook in a snapshot shell: its own is left out", 30101, []int{72562}},
		{"no Claude ancestor", 23778, nil},
		{"unknown process", 99999, nil},
	} {
		if got := backgroundJobs(c.self, table); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	for cmd, want := range map[string]bool{
		"claude": true, "/usr/local/bin/claude --resume": true,
		"node /usr/lib/node_modules/@anthropic-ai/claude-code/cli.js": true,
		"claude-helper": false, "vim claude": false, "": false,
	} {
		if isClaude(cmd) != want {
			t.Errorf("isClaude(%q) = %v", cmd, !want)
		}
	}
}

// readProcs reads this machine's table, and finds this test in it under its parent.
func TestReadProcsFindsThisProcess(t *testing.T) {
	cmd := exec.Command("sleep", "5")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	for _, p := range readProcs() {
		if p.pid == cmd.Process.Pid {
			return
		}
	}
	t.Fatalf("pid %d not in the table", cmd.Process.Pid)
}

// A bare done while a background job runs reports work with the job's note; the
// watcher reports done once the job ends, and leaves a report that changed since.
func TestBackgroundJobKeepsThePaneWorkingUntilItEnds(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := tmux.Server{Socket: "tw-bgjob-" + time.Now().Format("150405.000000000")}
	t.Cleanup(func() { _ = s.Discard() })
	run := func(args ...string) string {
		t.Helper()
		out, err := s.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	pane := run("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "jobs", "sleep 1000")
	t.Setenv("TMUX", run("display-message", "-p", "-t", pane, "#{socket_path},#{pid},0"))
	t.Setenv("TMUX_PANE", pane)
	savedFind, savedStart, savedPoll := findJobs, startWatch, jobPoll
	t.Cleanup(func() { findJobs, startWatch, jobPoll = savedFind, savedStart, savedPoll })
	jobPoll = 50 * time.Millisecond
	var mu sync.Mutex
	var running []int
	setJobs := func(pids ...int) { mu.Lock(); running = pids; mu.Unlock() }
	findJobs = func() []int { mu.Lock(); defer mu.Unlock(); return running }
	watched := make(chan struct{}, 4)
	startWatch = func(stamp int64, jobs []int) {
		args := []string{strconv.FormatInt(stamp, 10)}
		for _, p := range jobs {
			args = append(args, strconv.Itoa(p))
		}
		go func() { awaitJobs(args); watched <- struct{}{} }()
	}
	job := func() *exec.Cmd {
		c := exec.Command("sleep", "30")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		go c.Wait()
		return c
	}
	report := func() string {
		return run("display-message", "-p", "-t", pane, "#{@tw_status}|#{@tw_note}")
	}

	j := job()
	setJobs(j.Process.Pid)
	reportHook([]string{"done"})
	if got := report(); got != "work|background job" {
		t.Fatalf("with a job running: %q", got)
	}
	setJobs()
	_ = j.Process.Kill()
	select {
	case <-watched:
	case <-time.After(5 * time.Second):
		t.Fatal("the watcher never finished")
	}
	if got := report(); got != "done|" {
		t.Errorf("after the job: %q, want done", got)
	}

	// A new turn's report in the meantime is left alone.
	j = job()
	setJobs(j.Process.Pid)
	reportHook([]string{"done"})
	setJobs()
	reportHook([]string{"work"}) // most likely in the same second: the note tells them apart
	_ = j.Process.Kill()
	<-watched
	if got := report(); got != "work|" {
		t.Errorf("a new turn's work became %q", got)
	}
	// Two jobs say so.
	a, b := job(), job()
	setJobs(a.Process.Pid, b.Process.Pid)
	reportHook([]string{"done"})
	if got := report(); got != "work|2 background jobs" {
		t.Errorf("two jobs: %q", got)
	}
	setJobs()
	_, _ = a.Process.Kill(), b.Process.Kill()
	<-watched

	// A watcher whose report was replaced leaves while its job still runs.
	jobRecheck = 1
	t.Cleanup(func() { jobRecheck = 30 })
	j = job()
	defer j.Process.Kill()
	setJobs(j.Process.Pid)
	reportHook([]string{"done"})
	setJobs()
	reportHook([]string{"wait", "permission"})
	select {
	case <-watched:
	case <-time.After(5 * time.Second):
		t.Fatal("a watcher with a replaced report kept waiting")
	}
	if got := report(); got != "wait|permission" {
		t.Errorf("the replaced report became %q", got)
	}
}

func TestIsJobNote(t *testing.T) {
	for note, want := range map[string]bool{
		jobNote(1): true, jobNote(2): true, jobNote(12): true,
		"": false, "1 background jobs": false, "x background jobs": false, "background jobs": false, "CHECK SLOT": false,
	} {
		if isJobNote(note) != want {
			t.Errorf("isJobNote(%q) = %v", note, !want)
		}
	}
}

// A background job's work report never goes stale: an idle agent behind it is the
// point (review, 2026-11-28: a check over five minutes read STALE WORK).
func TestBackgroundJobWorkNeverGoesStale(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		note  string
		stale bool
	}{{jobNote(1), false}, {jobNote(3), false}, {"", true}, {"running", true}} {
		tile := &Tile{ID: "@1", Panes: panes(Pane{ID: "%1", Width: 80, Height: 24, Active: true})}
		tile.Sig = Signals{Known: true, Hook: KindWork, Note: c.note, HookAt: now.Add(-time.Hour)}
		tile.refreshStatus(now, time.Hour, false)
		if tile.Status.StaleWork != c.stale {
			t.Errorf("note %q: stale %v, want %v", c.note, tile.Status.StaleWork, c.stale)
		}
	}
}
