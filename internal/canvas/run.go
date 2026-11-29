package canvas

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func Run(args []string) error {
	if len(args) == 1 {
		switch args[0] {
		case "--help", "-help", "-h", "help":
			printHelp(os.Stdout)
			return nil
		case "--version", "-version", "version":
			printVersion(os.Stdout)
			return nil
		}
	}
	if len(args) > 1 && args[0] == "hook" && args[1] == "await-jobs" {
		awaitJobs(args[2:])
		return nil
	}
	if len(args) > 0 && args[0] == "hook" {
		reportHook(args[1:])
		return nil
	}
	if len(args) > 0 && args[0] == "place" {
		return runPlace(args[1:])
	}
	if len(args) > 0 && args[0] == "glance-path" {
		return runGlancePath(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "uninstall" {
		return runUninstall(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "glance-check" {
		return runGlanceCheck(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "cards" {
		return runCards(args[1:], os.Stdout)
	}
	if len(args) == 0 || (args[0] != "launch" && args[0] != "serve" && args[0] != "rescue") {
		return start(args)
	}
	mode := args[0]
	f := flag.NewFlagSet("tireless-watcher "+mode, flag.ContinueOnError)
	var c Context
	var state, host, hostSession, origin, instance string
	silence := DefaultSilence * time.Second
	f.StringVar(&c.Server.Path, "server", "", "explicit tmux socket path")
	f.StringVar(&c.Server.Socket, "socket", "", "explicit tmux socket name (alternative to --server)")
	f.StringVar(&c.ServerPID, "server-pid", "", "expected server PID")
	f.StringVar(&c.Session, "session", "", "invoking session ID")
	f.StringVar(&c.Client, "client", "", "invoking client name/tty")
	f.StringVar(&c.ClientPID, "client-pid", "", "invoking client PID")
	f.StringVar(&state, "state", "", "user state directory (layout and locks)")
	f.StringVar(&hostSession, "host-session", "", "tool-owned host session ID (serve and rescue)")
	f.StringVar(&host, "host", "", "tool-owned host window ID (serve only)")
	f.StringVar(&instance, "instance", "", "ownership token (serve and rescue)")
	f.DurationVar(&silence, "silence", silence, "quiet time after which a card shows as silent; 0 turns the state off")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if silence < 0 {
		return fmt.Errorf("--silence must not be negative")
	}
	if (c.Server.Path == "") == (c.Server.Socket == "") {
		return fmt.Errorf("provide exactly one --server or --socket")
	}
	c.Server.ExpectedPID = c.ServerPID
	if mode == "rescue" {
		// Before every check that can fail on the environment or the state directory:
		// rescue runs because serve died, and may have died of exactly such a check
		// (a bad TW_NEW_WINDOW_PLACEMENT in tmux's environment); it must still return
		// the client and remove the host (reviewer L2).
		if !id(hostSession, '$') || instance == "" {
			return fmt.Errorf("invalid rescue context")
		}
		return rescue(c, hostSession, instance)
	}
	if state == "" {
		var err error
		state, err = defaultStateDir()
		if err != nil {
			return err
		}
	}
	placement := os.Getenv("TW_NEW_WINDOW_PLACEMENT")
	if placement != "" && placement != "right" && placement != "free" {
		return fmt.Errorf("TW_NEW_WINDOW_PLACEMENT must be right or free")
	}
	if mode == "launch" {
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		return LaunchWith(c, state, exe, silence)
	}
	if mode != "serve" || !id(hostSession, '$') || !id(host, '@') || instance == "" {
		return fmt.Errorf("invalid serve context")
	}
	record, err := c.readHost(hostSession)
	if err != nil || record.Source != c.Session || record.Instance != instance || record.Scope != c.scope() {
		return fmt.Errorf("host session ownership mismatch")
	}
	c.Client, c.ClientPID, origin = record.Client, record.ClientPID, record.Origin
	if _, e := c.Validate(); e != nil {
		return e
	}
	// Bootstrap releases its lock just after respawn/select; bounded retry only.
	var owner *os.File
	var e error
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		owner, e = lock(state, c.scope())
		if e == nil {
			break
		}
		if !errors.Is(e, syscall.EWOULDBLOCK) {
			return e
		}
		time.Sleep(20 * time.Millisecond)
	}
	if e != nil {
		return e
	}
	defer unlock(owner)
	marker, e := c.Server.Run("show-options", "-wqv", "-t", hostSession+":"+host, "@tw_map_instance")
	if e != nil || marker != instance {
		return fmt.Errorf("host ownership mismatch")
	}
	colourProfile = colourFloor(lipgloss.ColorProfile(), os.Getenv)
	lipgloss.SetColorProfile(colourProfile)
	asciiMarks = os.Getenv("TW_MARKS") == "ascii"
	if e := installWakeHook(c.Server, hostSession, instance); e != nil {
		return e
	}
	m := &Model{Context: c, Host: host, HostSession: hostSession, Origin: origin, Instance: instance, Silence: silence, Dirty: true, Selected: -1, helpOpen: true}
	layoutDir, e := c.layoutDir(state)
	if e != nil {
		return e
	}
	m.layout, m.Viewport = loadLayout(layoutDir)
	m.glanceFiles.dir, m.glanceFiles.since = glanceFileDir(state, c.ServerPID), serverStart(c.Server)
	m.applyLayout()
	m.placement = placement
	// 30 frames a second is plenty for dragging a card and wakes an idle map less
	// than the 60 it ran at while it also had live tiles to show.
	program := tea.NewProgram(m, tea.WithAltScreen(), tea.WithFPS(30), tea.WithMouseCellMotion(), tea.WithReportFocus())
	wakeCtx, stopWake := context.WithCancel(context.Background())
	go wakeLoop(wakeCtx, c.Server, instance, program.Send)
	_, runErr := program.Run()
	stopWake()
	if runErr != nil || m.Err != nil {
		fmt.Fprintln(os.Stderr, "map stopped:", runErr, m.Err)
	}
	m.endDrag()
	m.removeCards()
	var cleanup []error
	cleanup = append(cleanup, m.saveLayout())
	// Read the latest invoker: a launcher may have handed this map to another
	// client. Restore its source before detaching or removing the owned session.
	// A timeout is tmux not answering, so each read waits for it (reviewer L3, 2026-11-26).
	latest, readErr := c.readHostPatiently(hostSession)
	if readErr == nil && latest.Instance == instance && latest.Scope == c.scope() {
		returned, e := c.returnClientPatiently(hostSession, latest)
		cleanup = append(cleanup, e)
		if returned && m.NextSession == "" {
			// A quit on an error says why on Bob's own screen: the host pane's
			// stderr dies with the pane (review M1). -d keeps it up for 10 s.
			msgArgs := []string{"display-message", "-c", latest.Client, reopenMessage}
			if m.Err != nil {
				msgArgs = []string{"display-message", "-d", "10000", "-c", latest.Client, stoppedMessage(m.Err)}
			}
			_, e = c.Server.Run(msgArgs...)
			cleanup = append(cleanup, e)
		}
		if returned && m.DetachOnQuit {
			invoker := c
			invoker.Client, invoker.ClientPID = latest.Client, latest.ClientPID
			if sid, _, e := invoker.clientLocation(); e == nil && sid == c.Session {
				_, e = c.Server.Run("detach-client", "-t", invoker.Client)
				cleanup = append(cleanup, e)
			}
		}
		if returned && m.NextSession != "" && runErr == nil && m.Err == nil {
			// Removing our host terminates this serving process. The destination
			// launcher must belong to tmux's background job, not this pane.
			exe, err := os.Executable()
			if err == nil {
				_, err = c.Server.Run("switch-client", "-c", latest.Client, "-t", m.NextSession)
			}
			if err == nil {
				// The settings are in serve's own environment (the host session carries
				// them), and the launcher is a tmux job with tmux's: carry them across.
				launch := envLaunchCommand(exe, "--server", c.Server.Path, "--socket", c.Server.Socket,
					"--server-pid", c.ServerPID, "--session", m.NextSession,
					"--client", latest.Client, "--client-pid", latest.ClientPID, "--state", state, "--silence", silence.String())
				_, err = c.Server.Run("run-shell", "-b", launch)
			}
			cleanup = append(cleanup, err)
		}
		cleanup = append(cleanup, c.removeHost(hostSession, latest))
	} else if readErr != nil {
		cleanup = append(cleanup, fmt.Errorf("host not read during cleanup: %w", readErr))
	} else {
		cleanup = append(cleanup, fmt.Errorf("host ownership changed during cleanup"))
	}
	return errors.Join(append(cleanup, runErr, m.Err)...)
}

// stoppedMessage is what Bob sees on his status line when the map quit on an error:
// the reason (one line, cut short) and how to reopen. display-message expands
// formats in it, and runs strftime over it first, so a # in the error is doubled by
// escapeFormat and a % here (reviewer L5, 2026-11-26: `%3` in a pane id showed as `3`).
func stoppedMessage(err error) string {
	reason := strings.Join(strings.Fields(err.Error()), " ")
	if r := []rune(reason); len(r) > 160 {
		reason = string(r[:159]) + "…"
	}
	return strings.ReplaceAll(escapeFormat("tireless-watcher stopped: "+reason), "%", "%%") + " · " + reopenMessage
}
