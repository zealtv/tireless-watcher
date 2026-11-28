package canvas

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A background job keeps its window working (background-job-keeps-working, Bob,
// 2026-11-28: "the TW window reports as done even when it's check is running").
//
// Claude Code's Stop hook sends a bare `hook done` at the end of every turn, even
// while a Bash command the agent sent to the background still runs. Such a command
// runs in a shell that is a child of the Claude process and sources one of its
// shell snapshots (`/bin/zsh -c source ~/.claude/shell-snapshots/snapshot-zsh-….sh
// …`); MCP servers, `caffeinate` and the like are children too, but run no snapshot.
// So at a bare done the hook looks, with one `ps`, for such shells beside its own
// ancestry. If it finds any, it reports `work` with the note jobNote, and starts a
// detached watcher (`hook await-jobs`) that reports done once they have all ended,
// unless the pane's report has changed in the meantime (a new turn's work, an
// agent's own report), which it tells by @tw_status_at.

// snapshotMark is in the command line of every shell Claude Code runs a Bash
// command in.
const snapshotMark = "shell-snapshots/snapshot-"

// jobNote is the note a pane carries while its agent's background jobs run.
func jobNote(n int) string {
	if n == 1 {
		return "background job"
	}
	return strconv.Itoa(n) + " background jobs"
}

// isJobNote says whether a note is one jobNote writes.
func isJobNote(note string) bool {
	if note == jobNote(1) {
		return true
	}
	n, rest, ok := strings.Cut(note, " ")
	v, err := strconv.Atoi(n)
	return ok && err == nil && v > 1 && rest == "background jobs"
}

// proc is one row of the process table.
type proc struct {
	pid, ppid int
	command   string
}

// backgroundJobs is the PIDs of the shells running background jobs for the agent
// that ran process self: children of self's nearest Claude ancestor that run a
// shell snapshot and are not self's own ancestors (the hook's own shell, if it
// runs in one). None when self has no Claude ancestor.
func backgroundJobs(self int, table []proc) []int {
	byPID := make(map[int]proc, len(table))
	for _, p := range table {
		byPID[p.pid] = p
	}
	ancestors := map[int]bool{}
	agent := 0
	for p, n := self, 0; p > 1 && n < 64; n++ {
		ancestors[p] = true
		row, ok := byPID[p]
		if !ok {
			break
		}
		if p != self && isClaude(row.command) {
			agent = p
			break
		}
		p = row.ppid
	}
	if agent == 0 {
		return nil
	}
	var jobs []int
	for _, p := range table {
		if p.ppid == agent && !ancestors[p.pid] && strings.Contains(p.command, snapshotMark) {
			jobs = append(jobs, p.pid)
		}
	}
	return jobs
}

// isClaude says whether a command line is Claude Code's: the native `claude`
// binary, or the npm package run by node.
func isClaude(command string) bool {
	f := strings.Fields(command)
	if len(f) == 0 {
		return false
	}
	if filepath.Base(f[0]) == "claude" {
		return true
	}
	return len(f) > 1 && strings.Contains(f[1], "claude-code/cli")
}

// readProcs is the process table from one bounded `ps`, which macOS and Linux
// both take in this form; nil if it fails.
func readProcs() []proc {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "command=").Output()
	if err != nil {
		return nil
	}
	return parseProcs(string(out))
}

func parseProcs(out string) []proc {
	var table []proc
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		if e1 != nil || e2 != nil {
			continue
		}
		table = append(table, proc{pid, ppid, strings.Join(f[2:], " ")})
	}
	return table
}

// findJobs is backgroundJobs for this process; a variable so tests run inside an
// agent's shell do not see that agent's jobs.
var findJobs = func() []int { return backgroundJobs(os.Getpid(), readProcs()) }

// startWatch is startJobWatch; a variable so a test can watch in-process.
var startWatch = startJobWatch

// startJobWatch starts `hook await-jobs <stamp> <pid>...` detached in its own
// session, with no terminal, so the Stop hook returns at once and the watcher
// outlives it. Best-effort, like every hook.
func startJobWatch(stamp int64, jobs []int) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	args := []string{"hook", "await-jobs", strconv.FormatInt(stamp, 10)}
	for _, p := range jobs {
		args = append(args, strconv.Itoa(p))
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}

// jobPoll is how often the watcher looks; every jobRecheck polls it also checks
// the pane still holds its report, and leaves once it does not; jobWatchCap is how
// long it waits at most before leaving the report as it is.
var (
	jobPoll     = 2 * time.Second
	jobRecheck  = 30
	jobWatchCap = 24 * time.Hour
)

// awaitJobs is `hook await-jobs <stamp> <pid>...`: it waits until none of the
// PIDs runs, then, if the pane still holds the report written at stamp (work, that
// stamp and the note for that many jobs), reports a bare done.
func awaitJobs(args []string) {
	if len(args) < 2 {
		return
	}
	stamp := args[0]
	var pids []int
	for _, a := range args[1:] {
		if p, err := strconv.Atoi(a); err == nil && p > 1 {
			pids = append(pids, p)
		}
	}
	if len(pids) == 0 {
		return
	}
	note := jobNote(len(pids))
	for n, end := 1, time.Now().Add(jobWatchCap); anyRunning(pids); n++ {
		if time.Now().After(end) || (n%jobRecheck == 0 && !holdsJobReport(stamp, note)) {
			return
		}
		time.Sleep(jobPoll)
	}
	if holdsJobReport(stamp, note) {
		reportHook([]string{"done"})
	}
}

// anyRunning says whether any of pids is still a process (one this user may not
// signal counts as running).
func anyRunning(pids []int) bool {
	for _, p := range pids {
		if err := syscall.Kill(p, 0); err == nil || errors.Is(err, syscall.EPERM) {
			return true
		}
	}
	return false
}
