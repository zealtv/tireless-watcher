package canvas

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// launchSettings are the variables a launch hands to the map. The map process
// starts by respawn-pane in a host session and reads its environment from tmux, not
// from the shell that launched it, so the launcher puts each one that is set (and
// not empty) in the host session's own environment with new-session -e: nothing
// else is touched, and the map's pane inherits it. Review M4, 2026-11-25.
var launchSettings = []string{"TW_MARKS", "TW_NEW_WINDOW_PLACEMENT", "NO_COLOR"}

// envLaunchCommand is the shell command for a launcher that tmux runs as a job
// (run-shell): `env NAME=value … <exe> launch <args>`, with the launch settings
// this process has set. A job has tmux's environment, not the one the settings came
// from, so every path that starts a launcher this way goes through here (the plain
// start outside tmux, and the palette's switch of session).
//
// run-shell expands tmux formats in its command, so the shell-quoted words are
// escaped for that too: a setting, state directory or executable path with `#{pid}`
// or `#(command)` in it reaches the launcher as written (reviewer L6, 2026-11-26).
// A caller that adds formats of its own (attachLaunchCommand) appends them after.
func envLaunchCommand(exe string, args ...string) string {
	all := append([]string{"env"}, settingsEnv("")...)
	all = append(all, exe, "launch")
	return escapeFormat(command(append(all, args...)...))
}

// settingsEnv lists the launch settings in this process's environment as
// "<flag> NAME=value" arguments, or, with an empty flag, as bare NAME=value ones.
func settingsEnv(flag string) []string {
	var out []string
	for _, name := range launchSettings {
		if v := os.Getenv(name); v != "" {
			if flag != "" {
				out = append(out, flag)
			}
			out = append(out, name+"="+v)
		}
	}
	return out
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
func command(args ...string) string {
	for i := range args {
		args[i] = quote(args[i])
	}
	return strings.Join(args, " ")
}
func lock(state, scope string) (*os.File, error) {
	if !filepath.IsAbs(state) {
		return nil, fmt.Errorf("--state must be an absolute directory")
	}
	if e := os.MkdirAll(state, 0700); e != nil {
		return nil, e
	}
	f, e := os.OpenFile(filepath.Join(state, scope+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, e
	}
	return f, nil
}
func unlock(f *os.File) { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }

// recoverOwned removes host sessions this scope left behind, found by the creation-time
// marker in their environment.
// The OS lock must be held. Names and process IDs alone never establish ownership.
func recoverOwned(c Context, scope string) error {
	sessions, e := c.Server.Run("list-sessions", "-F", "#{session_id}")
	if e != nil {
		return e
	}
	for _, sid := range strings.Fields(sessions) {
		marker, _ := c.Server.Run("show-environment", "-t", sid, "TW_MAP_SCOPE")
		if marker == "TW_MAP_SCOPE="+scope {
			if r, err := c.readHost(sid); err == nil {
				signalWake(c.Server, r.Instance) // a crashed map's orphaned waiter exits
				if _, e = c.returnClient(sid, r); e != nil {
					return e
				}
				if e = c.removeHost(sid, r); e != nil {
					return e
				}
				continue
			}
			if _, e = c.Server.Run("kill-session", "-t", sid); e != nil {
				return e
			}
		}
	}
	return nil
}
func findLive(c Context, scope string) (liveHost, error) {
	sessions, e := c.Server.Run("list-sessions", "-F", "#{session_id}")
	if e != nil {
		return liveHost{}, e
	}
	for _, sid := range strings.Fields(sessions) {
		r, err := c.readHost(sid)
		if err != nil || r.Source != c.Session || r.Scope != scope {
			continue
		}
		rows, err := c.Server.Run("list-panes", "-s", "-t", sid, "-F", "#{window_id}\t#{@tw_map_instance}\t#{pane_dead}\t#{pane_start_command}")
		if err != nil {
			return liveHost{}, err
		}
		for _, row := range strings.Split(rows, "\n") {
			p := strings.SplitN(row, "\t", 4)
			if len(p) == 4 && p[1] == r.Instance && p[2] == "0" && strings.Contains(p[3], " 'serve' ") {
				return liveHost{sid, p[0], r}, nil
			}
		}
	}
	return liveHost{}, fmt.Errorf("map is starting or exiting; retry binding")
}

// LaunchWith creates an isolated host session or selects the source session's map.
// The launcher holds the lock through bootstrap; serve takes it before the map starts.
// silence is the quiet time after which a tile counts as silent
// (zero turns the state off). The map process gets it as --silence.
func LaunchWith(c Context, state, executable string, silence time.Duration) error {
	if p := os.Getenv("TW_NEW_WINDOW_PLACEMENT"); p != "" && p != "right" && p != "free" {
		return fmt.Errorf("TW_NEW_WINDOW_PLACEMENT must be right or free")
	}
	c.Server.ExpectedPID = c.ServerPID
	c, origin, e := c.launchSource()
	if e != nil {
		return e
	}
	scope := c.scope()
	f, e := lock(state, scope)
	if e != nil {
		if !errors.Is(e, syscall.EWOULDBLOCK) {
			return e
		}
		host, e := findLive(c, scope)
		if e != nil {
			return e
		}
		return c.activateHost(host, origin)
	}
	defer unlock(f)
	// Close the launcher's unlock/serve-lock handoff gap. A live serving host
	// belongs to this map even if serve has not acquired its lock yet.
	if host, err := findLive(c, scope); err == nil {
		return c.activateHost(host, origin)
	}
	if e = recoverOwned(c, scope); e != nil {
		return e
	}
	if e = sweepTables(c); e != nil {
		return e
	}
	token := make([]byte, 12)
	if _, e = rand.Read(token); e != nil {
		return e
	}
	instance := hex.EncodeToString(token)
	r := hostRecord{Source: c.Session, Scope: scope, Instance: instance, Client: c.Client, ClientPID: c.ClientPID, Origin: origin}
	// A table is a server resource: never overwrite an existing one, even with
	// our random name. Create the session marker before creating its table.
	if _, err := c.Server.Run("list-keys", "-T", r.table()); err == nil {
		return fmt.Errorf("host key table already exists")
	}
	bootstrap := "env TW_MAP_SCOPE=" + scope + " TW_MAP_INSTANCE=" + instance + " sleep 100000"
	size, e := c.Server.Run("display-message", "-p", "-c", c.Client, "#{client_width} #{client_height}")
	if e != nil {
		return e
	}
	dimensions := strings.Fields(size)
	if len(dimensions) != 2 {
		return fmt.Errorf("invalid invoking terminal size")
	}
	newSession := []string{"new-session", "-d", "-P", "-F", "#{session_id} #{window_id}", "-s", "tw-map-" + instance,
		"-e", "TW_MAP_SCOPE=" + scope, "-e", "TW_MAP_HOST=" + r.value()}
	newSession = append(newSession, settingsEnv("-e")...)
	newSession = append(newSession, "-x", dimensions[0], "-y", dimensions[1], "-n", "watcher", bootstrap)
	created, e := c.Server.Run(newSession...)
	if e != nil {
		return e
	}
	parts := strings.Fields(created)
	if len(parts) != 2 {
		return fmt.Errorf("invalid host identity %q", created)
	}
	host := liveHost{parts[0], parts[1], r}
	ok := false
	defer func() {
		if !ok {
			c.returnClient(host.Session, r)
			c.removeHost(host.Session, r)
		}
	}()
	if _, e = c.Server.Run("bind-key", "-T", r.table(), "Any", "send-keys"); e != nil {
		return e
	}
	for _, option := range [][2]string{{"prefix", "None"}, {"prefix2", "None"}, {"key-table", r.table()}, {"status", "off"}, {"mouse", "off"}} {
		if _, e = c.Server.Run("set-option", "-t", host.Session, option[0], option[1]); e != nil {
			return e
		}
	}
	for _, option := range [][2]string{{"@tw_map_scope", scope}, {"@tw_map_instance", instance}} {
		if _, e = c.Server.Run("set-option", "-w", "-t", host.Session+":"+host.Window, option[0], option[1]); e != nil {
			return e
		}
	}
	args := []string{executable, "serve", "--server", c.Server.Path, "--socket", c.Server.Socket, "--server-pid", c.ServerPID, "--session", c.Session, "--client", c.Client, "--client-pid", c.ClientPID, "--state", state, "--host-session", host.Session, "--host", host.Window, "--instance", instance, "--silence", silence.String()}
	// `serve; rescue`: if serve is killed, rescue runs in the same pane before it can
	// close (host.go). A normal quit removes the session, so rescue never starts.
	rescueArgs := []string{executable, "rescue", "--server", c.Server.Path, "--socket", c.Server.Socket, "--server-pid", c.ServerPID, "--session", c.Session, "--client", c.Client, "--client-pid", c.ClientPID, "--state", state, "--host-session", host.Session, "--instance", instance}
	if _, e = c.Server.Run("respawn-pane", "-k", "-t", host.Session+":"+host.Window, command(args...)+"; "+command(rescueArgs...)); e != nil {
		return e
	}
	if e = c.activateHost(host, origin); e != nil {
		return e
	}
	ok = true
	return nil
}
