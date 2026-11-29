package canvas

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/zealtv/tireless-watcher/internal/tmux"
)

func TestHookCommandTargetsPaneServer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := tmux.Server{Socket: "tw-hook,comma-" + time.Now().Format("150405.000000000")}
	t.Cleanup(func() {
		if err := s.Discard(); err != nil {
			t.Error(err)
		}
	})
	run := func(args ...string) string {
		t.Helper()
		out, err := s.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	pane := run("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "hooks", "sleep 1000")
	other := run("new-window", "-d", "-P", "-F", "#{window_id}", "-t", "hooks", "sleep 1000")
	run("select-window", "-t", other) // the target is the invoking pane, never the current window
	env := run("display-message", "-p", "-t", pane, "#{socket_path},#{pid},0")
	t.Setenv("TMUX", env)
	t.Setenv("TMUX_PANE", pane)
	for _, note := range []string{"CHECK SLOT", "a\x1b[31mred\x1b[0m\tline\nnext", "#{pid} #(/usr/bin/false)", ";", "literal;", "literal\\;", strings.Repeat("界", 100)} {
		if err := Run([]string{"hook", "work", note}); err != nil {
			t.Fatal(err)
		}
		if got := run("show-options", "-pqv", "-t", pane, "@tw_status"); got != "work" {
			t.Fatalf("status=%q", got)
		}
		if got := run("show-options", "-pqv", "-t", pane, "@tw_note"); got != cleanNote(note) {
			t.Errorf("note=%q want %q", got, cleanNote(note))
		}
		if got := run("show-options", "-pqv", "-t", other, "@tw_status"); got != "" {
			t.Errorf("other window=%q", got)
		}
	}
	for _, payload := range []string{`{"type":"approval-requested"}`, `{"type":"future"}`, `not json`} {
		reportHook([]string{"codex-notify", payload})
		if got := run("show-options", "-pqv", "-t", pane, "@tw_status"); got != "work" {
			t.Fatalf("notification overwrote work: %q", got)
		}
	}
	reportHook([]string{"codex-notify", `{"type":"agent-turn-complete","last-assistant-message":"$(false)"}`})
	if got := run("show-options", "-pqv", "-t", pane, "@tw_status"); got != "done" {
		t.Fatalf("completion not reported: %q", got)
	}

	if err := Run([]string{"hook", "done"}); err != nil {
		t.Fatal(err)
	}
	if got := run("show-options", "-pqv", "-t", pane, "@tw_note"); got != "" {
		t.Errorf("note not cleared: %q", got)
	}
	if got := run("show-options", "-pqv", "-t", pane, "@tw_status_at"); got == "" {
		t.Error("no report timestamp")
	}
	// Both new fields arrive in the existing observation, including a note without a hook.
	run("set-option", "-pu", "-t", pane, "@tw_status")
	run("set-option", "-p", "-t", pane, "@tw_note", "input\tneeded\nnow")
	c := Context{Server: s, Session: "hooks"}
	ws, err := c.windows()
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 2 || ws[0].Note != "input needed now" || ws[0].Hook != KindNone || ws[0].HookAt.IsZero() {
		t.Fatalf("observed %+v", ws)
	}
	if err := Run([]string{"hook", "clear"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"@tw_status", "@tw_note", "@tw_status_at"} {
		if got := run("show-options", "-pqv", "-t", pane, name); got != "" {
			t.Errorf("%s=%q", name, got)
		}
	}
}

func TestHookCommandSilentAndBounded(t *testing.T) {
	// The test executable exercises main's real error/exit path via TestMapHelper.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tmux, pane string
		args       []string
	}{
		{"", "", []string{"work"}}, {"bad", "%0", []string{"work"}},
		{"/no/such/tw-hook-socket,1,0", "%0", []string{"work"}},
		{"/no/such/tw-hook-socket,1,0", "%0", []string{"bad"}},
		{"/no/such/tw-hook-socket,1,0", "%0", nil},
		{"/no/such/tw-hook-socket,1,0", "%0", []string{"work", "a", "b"}},
	} {
		cmd := exec.Command(exe, append([]string{"-test.run=^TestMapHelper$", "--", "hook"}, tc.args...)...)
		cmd.Env = append(tmux.CleanEnv(), "TW_MAP_HELPER=1", "TMUX="+tc.tmux, "TMUX_PANE="+tc.pane, "HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
			t.Errorf("hook %v: %v %q", tc.args, err, out)
		}
	}
	// A stuck tmux program is killed within the hook's one-second budget.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("TMUX", "/tmp/tw-hook-missing,1,0")
	t.Setenv("TMUX_PANE", "%0")
	start := time.Now()
	reportHook([]string{"work"})
	if time.Since(start) > 2*time.Second {
		t.Fatal("hook exceeded budget")
	}
}

func TestPrintedClaudeHooks(t *testing.T) {
	var b bytes.Buffer
	if err := printHooks(&b, "claude"); err != nil {
		t.Fatal(err)
	}
	body := strings.Split(strings.Split(b.String(), "```json\n")[1], "\n```")[0]
	var cfg struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal([]byte(body), &cfg); err != nil {
		t.Fatal(err)
	}
	for event, state := range map[string]string{"UserPromptSubmit": "work", "PreToolUse": "work", "Stop": "done"} {
		if got := cfg.Hooks[event][0].Hooks[0].Command; got != guarded("tireless-watcher hook "+state) {
			t.Errorf("%s=%q", event, got)
		}
	}
	if len(cfg.Hooks["Notification"]) != 2 || cfg.Hooks["Notification"][0].Matcher != "^permission_prompt$" {
		t.Fatal("unfiltered notification hook")
	}
	for _, entry := range cfg.Hooks["Notification"] {
		if strings.Contains(entry.Matcher, "idle") {
			t.Error("idle notification reports wait")
		}
	}
	if !strings.Contains(b.String(), "Removal:") {
		t.Error("no removal instructions")
	}
}

func TestPrintedCodexHookIgnoresPayload(t *testing.T) {
	var b bytes.Buffer
	if err := printHooks(&b, "codex"); err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{"UserPromptSubmit", "PreToolUse", "PermissionRequest", "Stop"} {
		if !strings.Contains(b.String(), "[[hooks."+event+".hooks]]") {
			t.Errorf("missing %s handler", event)
		}
	}
	if !strings.Contains(b.String(), `command = "command -v tireless-watcher >/dev/null && tireless-watcher hook wait permission || true"`) || !strings.Contains(b.String(), "/hooks") || !strings.Contains(b.String(), "Removal:") {
		t.Fatal("missing permission command, trust or removal instructions")
	}

	dir := t.TempDir()
	marker := filepath.Join(dir, "args")
	// Execute the actual printed array, appending a hostile payload as Codex does.
	if err := os.WriteFile(filepath.Join(dir, "tireless-watcher"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > "+quote(marker)+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	line := strings.Split(strings.Split(b.String(), "notify = ")[1], "\n")[0]
	var args []string
	if err := json.Unmarshal([]byte(line), &args); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(args[0], append(args[1:], `{"type":"agent-turn-complete","last-assistant-message":"$(touch SHOULD_NOT_EXIST)"}`)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
		t.Fatalf("notify: %v %q", err, out)
	}
	got, err := os.ReadFile(marker)
	if err != nil || string(got) != "hook\ncodex-notify\n"+`{"type":"agent-turn-complete","last-assistant-message":"$(touch SHOULD_NOT_EXIST)"}`+"\n" {
		t.Fatalf("args %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "SHOULD_NOT_EXIST")); !os.IsNotExist(err) {
		t.Fatal("evaluated payload")
	}
}

func TestHookWaitAndStalePrecedence(t *testing.T) {
	for _, hook := range []Kind{KindWork, KindFail, KindDone, KindWait} {
		s := Status{Hook: hook, Agent: KindAgentWait}
		want := KindAgentWait
		if hook == KindWait {
			want = KindWait
		}
		if got := s.Top(); got != want {
			t.Errorf("hook %v plus wait=%v want %v", hook, got, want)
		}
	}
	for _, tc := range []struct {
		name       string
		age, quiet time.Duration
		agent      AgentState
		want       Kind
		stale      bool
	}{
		{"fresh", time.Minute, 10 * time.Minute, AgentNone, KindWork, false},
		{"output live", 10 * time.Minute, time.Second, AgentWorking, KindWork, false},
		{"idle detector", 10 * time.Minute, time.Second, AgentIdle, KindAgentIdle, true},
		{"done detector", 10 * time.Minute, time.Second, AgentDone, KindAgentDone, true},
		{"silent no detector", 5 * time.Minute, 5 * time.Minute, AgentNone, KindStaleWork, true},
		{"frozen spinner", 10 * time.Minute, 10 * time.Minute, AgentWorking, KindStaleWork, true},
		{"permission beats old work", 10 * time.Minute, time.Second, AgentWaiting, KindAgentWait, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tile := &Tile{Agents: map[string]AgentState{"%0": tc.agent}}
			tile.observe(Signals{Known: true, Hook: KindWork, HookAt: t0.Add(-tc.age), Output: t0.Add(-tc.quiet).Unix()}, t0)
			tile.refreshStatus(t0, 0, false)
			if tile.Status.Top() != tc.want || tile.Status.StaleWork != tc.stale {
				t.Fatalf("status=%+v top=%v", tile.Status, tile.Status.Top())
			}
			if got := tile.paneKind(&Pane{ID: "%0", Status: "work"}); got != tc.want {
				t.Errorf("pane=%v want %v", got, tc.want)
			}
		})
	}
	t.Run("working sibling protects old report", func(t *testing.T) {
		tile := &Tile{Agents: map[string]AgentState{"%0": AgentWorking, "%1": AgentDone}}
		tile.observe(Signals{Known: true, Hook: KindWork, HookAt: t0.Add(-10 * time.Minute), Output: t0.Unix()}, t0)
		tile.refreshStatus(t0, 0, false)
		if tile.Status.Top() != KindWork || tile.Status.StaleWork {
			t.Fatalf("status=%+v", tile.Status)
		}
	})

	tile := &Tile{}
	tile.observe(Signals{Known: true, Hook: KindWork, HookAt: t0.Add(-10 * time.Minute), Output: t0.Add(-10 * time.Minute).Unix()}, t0)
	tile.refreshStatus(t0, 0, false)
	tile.observe(Signals{Known: true, Hook: KindWork, HookAt: t0, Output: t0.Add(-10 * time.Minute).Unix()}, t0)
	tile.refreshStatus(t0, 0, false)
	if tile.Status.Top() != KindWork || tile.Status.AgeMinutes != 0 {
		t.Fatal("repeated work failed to refresh timestamp")
	}
}

func TestNoteOnMidAndNearCards(t *testing.T) {
	for _, near := range []bool{false, true} {
		tile := &Tile{near: near, Sig: Signals{Note: "CHECK SLOT"}}
		p := &Pane{ID: "%0", Title: "Agent", Repo: "repo", Command: "claude", Note: "CHECK SLOT"}
		lines := tile.paneBody(p)
		if len(lines) != 4 || lines[1].role != roleNote || lines[1].text != "CHECK SLOT" {
			t.Fatalf("lines=%+v", lines)
		}
		shown := shownLines(lines, 2, 40)
		if len(shown) != 2 || shown[1].text != "CHECK SLOT" {
			t.Fatal("note collapsed before repository")
		}
	}
	if got := cleanNote("a\x1b[31mred\x1b[0m\tline\nnext"); got != "ared line next" {
		t.Errorf("clean note=%q", got)
	}
	if ansi.StringWidth(cleanNote(strings.Repeat("界", 100))) > noteCap {
		t.Fatal("note too wide")
	}
}

// A real hook process updates the real map through its one observation read.
func TestHookCommandOnRealMap(t *testing.T) {
	h := newHarness(t)
	w := h.windows[2]
	pane := h.must(t, "display-message", "-p", "-t", h.c.Session+":"+w, "#{pane_id}")
	env := h.must(t, "display-message", "-p", "-t", pane, "#{socket_path},#{pid},0")
	h.launch(t)
	s := h.newScreen()
	for _, state := range []string{"work", "wait", "done"} {
		cmd := exec.Command(h.helper, "hook", state, "CHECK SLOT")
		cmd.Env = append(tmux.CleanEnv(), "TMUX="+env, "TMUX_PANE="+pane, "HOME="+h.scratch)
		if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
			t.Fatalf("hook %s: %v %q", state, err, out)
		}
		wantKind(t, s, w, HookValues[state], 3*time.Second)
		eventually(t, "note on the card", func() bool { _, _, ok := s.find("CHECK SLOT"); return ok })
	}
}

// ai-kit, 2026-11-22: a harness Stop hook's bare "done" at the end of a turn wiped a
// worker's own `hook wait 'CHECK SLOT'` from that turn. A bare done keeps an agent's
// noted wait/done/fail; the next turn's bare work clears it.
func TestBareHarnessDoneKeepsAnAgentsNotedReport(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := tmux.Server{Socket: "tw-hook-keep-" + time.Now().Format("150405.000000000")}
	t.Cleanup(func() {
		if err := s.Discard(); err != nil {
			t.Error(err)
		}
	})
	run := func(args ...string) string {
		t.Helper()
		out, err := s.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	pane := run("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "hooks", "sleep 1000")
	t.Setenv("TMUX", run("display-message", "-p", "-t", pane, "#{socket_path},#{pid},0"))
	t.Setenv("TMUX_PANE", pane)
	state := func() string {
		return run("show-options", "-pqv", "-t", pane, "@tw_status") + "|" + run("show-options", "-pqv", "-t", pane, "@tw_note")
	}
	step := func(want string, args ...string) {
		t.Helper()
		reportHook(args)
		if got := state(); got != want {
			t.Fatalf("after hook %q: %q, want %q", args, got, want)
		}
	}
	step("work|", "work")                         // harness: turn starts
	step("wait|CHECK SLOT", "wait", "CHECK SLOT") // the worker's own report
	step("wait|CHECK SLOT", "done")               // harness Stop: kept
	step("work|", "work")                         // next turn: cleared
	step("done|", "done")                         // a plain turn end still reports done
	step("done|ready for review", "done", "ready for review")
	step("done|ready for review", "done")
	step("work|", "work")
	step("fail|tests red", "fail", "tests red")
	step("fail|tests red", "done")
	step("work|", "work")
	step("work|busy", "work", "busy") // a noted work is not kept by a bare done
	step("done|", "done")
}

// Several agents in one window each report on their own pane, and the window speaks
// for the most pressing (one-voice-per-window). A bare Stop-hook done keeps a noted
// wait at pane scope too, and one pane's done never touches its sibling's wait. A
// window-wide value (set by hand or by an older hook) still reads back on every
// pane, and a pane's own value wins for that pane.
func TestHooksReportPerPaneAndTheWindowSpeaksForOne(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := tmux.Server{Socket: "tw-hook-pane-" + time.Now().Format("150405.000000000")}
	t.Cleanup(func() {
		if err := s.Discard(); err != nil {
			t.Error(err)
		}
	})
	run := func(args ...string) string {
		t.Helper()
		out, err := s.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	a := run("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "hooks", "sleep 1000")
	b := run("split-window", "-d", "-P", "-F", "#{pane_id}", "-t", a, "sleep 1000")
	t.Setenv("TMUX", run("display-message", "-p", "-t", a, "#{socket_path},#{pid},0"))
	hook := func(pane string, args ...string) {
		t.Helper()
		t.Setenv("TMUX_PANE", pane)
		reportHook(args)
	}
	read := func() window {
		t.Helper()
		ws, err := (Context{Server: s, Session: "hooks"}).windows()
		if err != nil || len(ws) != 1 {
			t.Fatalf("windows: %v %+v", err, ws)
		}
		return ws[0]
	}
	paneOf := func(w window, id string) Pane {
		for _, p := range w.Panes {
			if p.ID == id {
				return p
			}
		}
		t.Fatalf("no pane %s in %+v", id, w.Panes)
		return Pane{}
	}

	hook(a, "work", "running tests")
	hook(b, "done", "queue read")
	w := read()
	if w.Hook != KindWork || w.Note != "running tests" || w.Speaker != a || !w.Marked {
		t.Fatalf("work beats done: window speaks %+v", w.Signals)
	}
	// hook writes the note, and the headline is the note when there is no status text.
	if v := evaluate(w.Signals, Seen{}, t0, 0).Voice; v.Text != "running tests" || v.Role != voiceDoing || v.Speaker != a {
		t.Errorf("voice %+v", v)
	}
	if p := paneOf(w, a); p.Status != "work" || p.StatusText != "" || p.Note != "running tests" {
		t.Errorf("pane a holds its own report: %+v", p)
	}
	if p := paneOf(w, b); p.Status != "done" || p.Note != "queue read" {
		t.Errorf("pane b holds its own report: %+v", p)
	}
	// Neither wrote the window's own option.
	if got := run("show-options", "-wqv", "-t", a, "@tw_status"); got != "" {
		t.Errorf("a hook wrote the window's @tw_status: %q", got)
	}

	// An agent's noted wait outranks the other's work; a bare done from that pane keeps it.
	hook(b, "wait", "CHECK SLOT")
	if w = read(); w.Hook != KindWait || w.Note != "CHECK SLOT" || w.Speaker != b {
		t.Fatalf("wait beats work: window speaks %+v", w.Signals)
	}
	hook(b, "done") // the Stop hook of the same turn
	if w = read(); w.Hook != KindWait || w.Speaker != b {
		t.Errorf("a bare done wiped a noted wait at pane scope: %+v", w.Signals)
	}
	// The sibling's bare done reports on its own pane (it has no noted report to keep).
	hook(a, "done")
	if p := paneOf(read(), a); p.Status != "done" {
		t.Errorf("pane a after its bare done: %+v", p)
	}
	if p := paneOf(read(), b); p.Status != "wait" || p.Note != "CHECK SLOT" {
		t.Errorf("pane b's wait was touched by pane a's done: %+v", p)
	}
	// The next turn's work clears the note on its own pane.
	hook(b, "work")
	if w = read(); w.Hook != KindWork || w.Note != "" {
		t.Errorf("work after the wait: %+v", w.Signals)
	}

	// clear unsets only the pane's own values.
	hook(a, "clear")
	if p := paneOf(read(), a); p.Status != "" || p.StatusAt != "" {
		t.Errorf("clear left pane a's report: %+v", p)
	}
	if p := paneOf(read(), b); p.Status != "work" {
		t.Errorf("clear on pane a touched pane b: %+v", p)
	}
	hook(b, "clear")
	if w = read(); w.Hook != KindNone || w.Speaker != "" {
		t.Errorf("both cleared: window speaks %+v", w.Signals)
	}

	// A window-wide value reads back on every pane...
	run("set-option", "-w", "-t", a, "@tw_status", "fail")
	run("set-option", "-w", "-t", a, "@tw_status_text", "build broke")
	w = read()
	if w.Hook != KindFail || w.HookText != "build broke" || w.Marked {
		t.Errorf("window-wide fail: window speaks %+v", w.Signals)
	}
	for _, id := range []string{a, b} {
		if p := paneOf(w, id); p.Status != "fail" || p.StatusText != "build broke" {
			t.Errorf("pane %s did not read the window-wide value: %+v", id, p)
		}
	}
	// ...a pane's own value wins for that pane...
	run("set-option", "-p", "-t", a, "@tw_status", "done")
	w = read()
	if p := paneOf(w, a); p.Status != "done" {
		t.Errorf("pane a's own report lost to the window's: %+v", p)
	}
	if p := paneOf(w, b); p.Status != "fail" {
		t.Errorf("pane b stopped reading the window-wide value: %+v", p)
	}
	if w.Hook != KindFail || w.Speaker != b || !w.Marked {
		t.Errorf("window speaks %+v, want the window-wide fail on pane b, marked", w.Signals)
	}
	// ...until a hook reports from a pane of the window: it supersedes the window's value
	// (review H1), so a pane that runs no hook stops speaking for the window with a report
	// an older hook left behind.
	hook(a, "done", "shipped")
	w = read()
	if p := paneOf(w, b); p.Status != "" || p.StatusText != "" || p.Note != "" || p.StatusAt != "" {
		t.Errorf("pane b still reads the window's old report after a hook: %+v", p)
	}
	if w.Hook != KindDone || w.Speaker != a {
		t.Errorf("window speaks %+v, want pane a's done", w.Signals)
	}
	for _, name := range windowReportOptions {
		if got := run("show-options", "-wqv", "-t", a, name); got != "" {
			t.Errorf("the hook left the window's %s = %q", name, got)
		}
	}
}

// Review H1: a window-level report an older hook left (work, a noted wait) never
// speaks for a window once a hook has run in it, and `clear` removes it too.
func TestHookSupersedesAWindowLevelReportAnOlderHookLeft(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := tmux.Server{Socket: "tw-hook-h1-" + time.Now().Format("150405.000000000")}
	t.Cleanup(func() {
		if err := s.Discard(); err != nil {
			t.Error(err)
		}
	})
	run := func(args ...string) string {
		t.Helper()
		out, err := s.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	agent := run("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "hooks", "sleep 1000")
	easy := run("split-window", "-d", "-P", "-F", "#{pane_id}", "-t", agent, "sleep 1000") // never runs a hook
	t.Setenv("TMUX", run("display-message", "-p", "-t", agent, "#{socket_path},#{pid},0"))
	t.Setenv("TMUX_PANE", agent)
	read := func() window {
		t.Helper()
		ws, err := (Context{Server: s, Session: "hooks"}).windows()
		if err != nil || len(ws) != 1 {
			t.Fatalf("windows: %v %+v", err, ws)
		}
		return ws[0]
	}
	oldHook := func(status, note string) { // what master's hook left: window options
		run("set-option", "-w", "-t", agent, "@tw_status", status)
		run("set-option", "-w", "-t", agent, "@tw_note", note)
		run("set-option", "-w", "-t", agent, "@tw_status_at", "1700000000")
	}
	oldHook("work", "")
	if w := read(); w.Hook != KindWork {
		t.Fatalf("setup: window reads %+v", w.Signals)
	}
	reportHook([]string{"done"})
	if w := read(); w.Hook != KindDone || w.Speaker != agent {
		t.Errorf("old work then a new done: window speaks %+v (speaker %q, easy %q), want the done", w.Signals, w.Speaker, easy)
	}
	oldHook("wait", "CHECK SLOT")
	reportHook([]string{"work"})
	if w := read(); w.Hook != KindWork || w.Note != "" {
		t.Errorf("old noted wait then a new work: window speaks %+v", w.Signals)
	}
	oldHook("wait", "CHECK SLOT")
	reportHook([]string{"clear"})
	if w := read(); w.Hook != KindNone || w.Note != "" || w.Speaker != "" {
		t.Errorf("old noted wait then clear: window speaks %+v", w.Signals)
	}
}

// TestPrintedHooksAreQuietWithoutTheBinary runs every printed hook command (Claude's
// and Codex's native ones) through sh, once with no tireless-watcher on PATH, which
// is how a harness sees them after an uninstall, and once with a stand-in. Without
// the binary each must exit 0 and say nothing, as the hook does; with it, each must
// still reach it with the same arguments (design note 2.8).
func TestPrintedHooksAreQuietWithoutTheBinary(t *testing.T) {
	var commands []string
	for _, harness := range []string{"claude", "codex"} {
		var b bytes.Buffer
		if err := printHooks(&b, harness); err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(b.String(), "\n") {
			line = strings.TrimSpace(line)
			var cmd string
			switch {
			case strings.HasPrefix(line, `"command": `):
				json.Unmarshal([]byte(strings.TrimPrefix(line, `"command": `)), &cmd)
			case strings.HasPrefix(line, "command = "):
				json.Unmarshal([]byte(strings.TrimPrefix(line, "command = ")), &cmd)
			}
			if cmd != "" {
				commands = append(commands, cmd)
			}
		}
	}
	if len(commands) != 9 {
		t.Fatalf("found %d hook commands, want 9 (5 Claude, 4 Codex): %q", len(commands), commands)
	}
	empty, stand := t.TempDir(), t.TempDir()
	marker := filepath.Join(stand, "args")
	if err := os.WriteFile(filepath.Join(stand, "tireless-watcher"), []byte("#!/bin/sh\nprintf '%s|' \"$@\" >> "+quote(marker)+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range commands {
		run := exec.Command("/bin/sh", "-c", cmd)
		run.Env = []string{"PATH=" + empty}
		if out, err := run.CombinedOutput(); err != nil || len(out) != 0 {
			t.Errorf("without the binary, %q: %v %q", cmd, err, out)
		}
		os.Remove(marker)
		run = exec.Command("/bin/sh", "-c", cmd)
		run.Env = []string{"PATH=" + stand + ":/usr/bin:/bin"}
		if out, err := run.CombinedOutput(); err != nil || len(out) != 0 {
			t.Errorf("with the binary, %q: %v %q", cmd, err, out)
		}
		got, _ := os.ReadFile(marker)
		if !strings.HasPrefix(string(got), "hook|") {
			t.Errorf("with the binary, %q did not run it: %q", cmd, got)
		}
	}
}
