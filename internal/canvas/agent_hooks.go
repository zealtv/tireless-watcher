package canvas

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// reportHook is deliberately best-effort: no output, no shell, no default server,
// and one bounded tmux process. A bad hook must never break an agent's turn.
//
// It sets its state, note and time on its own pane (set-option -p; one-voice-per-window,
// 2026-11-26), so several agents in one window each keep their own report and the map
// picks the window's voice from them (speaking, voice.go). It used to set the window's,
// so a window-wide value an older hook left would, on any pane that runs no hook,
// read back as that pane's own report for ever (review H1). Whenever it writes or
// clears a pane report it therefore also unsets the window's report options in
// the same tmux call: a hook report supersedes the window's, as it did when it wrote
// the window's. A window-wide value set by hand reads back on every pane and a pane's
// own wins for that pane, until the next hook call from a pane of that window.
func reportHook(args []string) {
	// Codex appends one JSON argument. Accept only the documented completion
	// event; unrelated/future notifications must never overwrite a wait.
	if len(args) == 2 && args[0] == "codex-notify" {
		var notification struct {
			Type string `json:"type"`
		}
		if json.Unmarshal([]byte(args[1]), &notification) != nil || notification.Type != "agent-turn-complete" {
			return
		}
		args = []string{"done"}
	}
	if len(args) < 1 || len(args) > 3 {
		return
	}
	state := strings.ToLower(strings.TrimSpace(args[0]))
	if _, ok := HookValues[state]; !ok && state != "clear" {
		return
	}
	// `hook sleep <until> [note]` takes a wake time ahead of its note (sleep.go); every
	// other state takes the note alone. An <until> that does not parse sets nothing.
	var wake time.Time
	if state == "sleep" {
		if len(args) < 2 {
			return
		}
		var ok bool
		if wake, ok = parseUntil(args[1], time.Now()); !ok {
			return
		}
		args = append([]string{args[0]}, args[2:]...)
	} else if len(args) > 2 {
		return
	}
	pane, socket, ok := hookTarget()
	if !ok {
		return
	}
	var note string
	if len(args) == 2 {
		note = cleanNote(args[1])
	}
	option := func(name, value string) []string {
		if state == "clear" {
			return []string{"set-option", "-pqu", "-t", pane, name}
		}
		// tmux treats an argv value ending in ; as a command separator, even
		// without a shell. Quote that final separator for its argv parser.
		if strings.HasSuffix(value, ";") {
			value = value[:len(value)-1] + `\;`
		}
		return []string{"set-option", "-pq", "-t", pane, name, value}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	tmuxCmd := hookTmux(ctx, socket)
	var jobs []int // background jobs that keep the pane working (bgjobs.go)
	// A harness's Stop hook reports a bare "done" at the end of every turn. An
	// agent's own report from that turn (a wait, done or fail with a note, such
	// as `hook wait 'CHECK SLOT'`) says more, so the bare done leaves it. The
	// next turn's bare "work" (UserPromptSubmit/PreToolUse) clears it as usual.
	if state == "done" && len(args) == 1 {
		if out, err := tmuxCmd("display-message", "-p", "-t", pane, "#{@tw_status}\t#{@tw_note}\t#{@tw_wake}").Output(); err == nil {
			if f := strings.SplitN(strings.TrimRight(string(out), "\n"), "\t", 3); len(f) == 3 {
				switch {
				case f[0] == "sleep":
					// A sleep keeps while its wake time is still ahead (or it has none). A
					// Stop after the wake time means the agent ran a turn past it: done is
					// true again, and the sleep would read as overdue for ever.
					if w := parseWake(f[2]); w.IsZero() || w.After(time.Now()) {
						return
					}
				case f[1] != "" && (f[0] == "wait" || f[0] == "done" || f[0] == "fail"):
					return
				}
			}
		}
		// The agent's background jobs still run: the window is still working.
		if jobs = findJobs(); len(jobs) > 0 {
			state, note = "work", jobNote(len(jobs))
		}
	}
	at := time.Now().Unix()
	// The write keeps a second of its own, whatever the read and the ps took.
	wctx, wcancel := context.WithTimeout(context.Background(), time.Second)
	defer wcancel()
	tmuxCmd = hookTmux(wctx, socket)
	cmdArgs := option("@tw_status", state)
	cmdArgs = append(cmdArgs, ";")
	cmdArgs = append(cmdArgs, option("@tw_note", note)...)
	cmdArgs = append(cmdArgs, ";")
	cmdArgs = append(cmdArgs, option("@tw_status_at", strconv.FormatInt(at, 10))...)
	cmdArgs = append(cmdArgs, ";")
	if state == "sleep" {
		cmdArgs = append(cmdArgs, option("@tw_wake", strconv.FormatInt(wake.Unix(), 10))...)
	} else {
		// Any other state ends a sleep: its wake time goes with it.
		cmdArgs = append(cmdArgs, "set-option", "-pqu", "-t", pane, "@tw_wake")
	}
	for _, name := range windowReportOptions {
		cmdArgs = append(cmdArgs, ";", "set-option", "-wqu", "-t", pane, name)
	}
	if tmuxCmd(cmdArgs...).Run() == nil && len(jobs) > 0 {
		startWatch(at, jobs)
	}
}

// hookTarget is the pane a hook reports on and its server's socket, from $TMUX_PANE
// and $TMUX; ok is false outside tmux or when either does not parse.
func hookTarget() (pane, socket string, ok bool) {
	pane = os.Getenv("TMUX_PANE")
	// TMUX ends in ,server-pid,session-index; the socket itself may contain commas.
	parts := strings.Split(os.Getenv("TMUX"), ",")
	if len(parts) < 3 || !id(pane, '%') {
		return "", "", false
	}
	socket = strings.Join(parts[:len(parts)-2], ",")
	if !filepath.IsAbs(socket) {
		return "", "", false
	}
	if pid, err := strconv.Atoi(parts[len(parts)-2]); err != nil || pid <= 0 {
		return "", "", false
	}
	return pane, socket, true
}

// hookTmux makes tmux commands for the hook's server, bounded by ctx.
func hookTmux(ctx context.Context, socket string) func(args ...string) *exec.Cmd {
	return func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "tmux", (tmux.Server{Path: socket}).Args(args...)...)
		cmd.Env = tmux.CleanEnv()
		return cmd
	}
}

// holdsJobReport says whether the pane still holds the background-job report the
// hook wrote at stamp (Unix seconds) with note: nothing has reported since. Stamp
// and note together, so a new turn's bare work in the same second is not taken for it.
func holdsJobReport(stamp, note string) bool {
	pane, socket, ok := hookTarget()
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := hookTmux(ctx, socket)("display-message", "-p", "-t", pane, "#{@tw_status}\t#{@tw_status_at}\t#{@tw_note}").Output()
	return err == nil && strings.TrimRight(string(out), "\n") == "work\t"+stamp+"\t"+note
}

// windowReportOptions are the window options the hook used to write (@tw_wake is new, and
// only ever a pane's own; a hand-set window value would read back on every pane), and now unsets
// whenever it writes or clears a pane's report.
var windowReportOptions = []string{"@tw_status", "@tw_status_text", "@tw_note", "@tw_status_at", "@tw_wake"}

const noteCap = 80

func cleanNote(note string) string {
	return ansi.Truncate(strings.Join(strings.Fields(cleanTitle(ansi.Strip(note))), " "), noteCap, "…")
}

// guarded wraps each printed hook command, so that a harness whose config still names
// the hook after the binary has gone (uninstall leaves config to the user) runs a
// quiet no-op that exits 0, as the hook itself always does, instead of failing at
// every event (design note 2.8).
func guarded(command string) string {
	return "command -v tireless-watcher >/dev/null && " + command + " || true"
}

// printHooks only prints; it never reads or writes a harness's configuration.
// Fixed commands avoid interpreting harness payloads (which may contain prompt text).
func printHooks(w io.Writer, harness string) error {
	switch harness {
	case "claude":
		type hook struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		}
		type event struct {
			Matcher string `json:"matcher,omitempty"`
			Hooks   []hook `json:"hooks"`
		}
		events := map[string][]event{}
		for name, state := range map[string]string{"UserPromptSubmit": "work", "PreToolUse": "work", "Stop": "done"} {
			events[name] = []event{{Hooks: []hook{{"command", guarded("tireless-watcher hook " + state)}}}}
		}
		events["Notification"] = []event{
			{Matcher: "^permission_prompt$", Hooks: []hook{{"command", guarded("tireless-watcher hook wait permission")}}},
			{Matcher: "^(elicitation_dialog|elicitation_url_dialog|agent_needs_input)$", Hooks: []hook{{"command", guarded("tireless-watcher hook wait 'input needed'")}}},
		}
		// No HTML escaping: the guard's > and && must read as written, not \u003e.
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"hooks": events})
		data := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
		fmt.Fprintf(w, "Merge these entries into the hooks object in ~/.claude/settings.json. Keep existing hooks.\nRequires tireless-watcher on PATH.\n\n```json\n%s\n```\n\nRemoval: remove only the hook entries whose command runs tireless-watcher hook; keep other hooks. tireless-watcher uninstall lists what else to remove.\nNotification uses notification_type: permission_prompt means approval, idle_prompt means a completed idle turn and is ignored. Permission notifications can take about six seconds. Stop reports done; no crash or usage-limit hook is installed.\n", data)
	case "codex":
		fmt.Fprintln(w, `Merge this into ~/.codex/config.toml (requires tireless-watcher on PATH).
Codex 0.169.0: use these native lifecycle hooks for work, permission wait and done.

`+"```toml")
		for _, event := range []struct{ name, command string }{
			{"UserPromptSubmit", "tireless-watcher hook work"},
			{"PreToolUse", "tireless-watcher hook work"},
			{"PermissionRequest", "tireless-watcher hook wait permission"},
			{"Stop", "tireless-watcher hook done"},
		} {
			fmt.Fprintf(w, "\n[[hooks.%s]]\n[[hooks.%s.hooks]]\ntype = \"command\"\ncommand = %q\n", event.name, event.name, guarded(event.command))
		}
		fmt.Fprintln(w, "```"+`

Review and trust these exact lifecycle commands with /hooks in Codex before relying on them; new or changed hooks are skipped until trusted. They report state only and emit no permission decision.
Removal: remove only these tireless-watcher lifecycle entries.
Native PermissionRequest does not cover every input dialog. These snippets do not report crashes or usage stops.

Legacy alternative (instead of the native lifecycle entries): add this at the top level, before any table headers:

`+"```toml"+`
notify = ["tireless-watcher", "hook", "codex-notify"]
`+"```"+`

If you already have notify, keep it and call tireless-watcher hook codex-notify with its JSON argument from your existing notifier instead. The adapter accepts only agent-turn-complete; unrelated or future notifications are ignored. Prompt text is never evaluated or shown as a note.
Removal: remove this notify entry, or the call added to your existing notifier.
notify cannot report work or permission waits: enable Agent detectors as fallback, and hook clear/work at a new turn to replace a previous done. In a real Codex 0.169.0 test, notify emitted agent-turn-complete before an approval prompt as well as after the final response; native Stop is more precise. tui.notifications can send approval-requested to the terminal but cannot run a hook.`)

	default:
		return fmt.Errorf("--print-hooks expects claude or codex")
	}
	fmt.Fprintln(w, "Clear an existing report inside its pane with: tireless-watcher hook clear. No configuration was changed.")
	return nil
}
