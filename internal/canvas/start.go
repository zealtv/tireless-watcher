package canvas

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/zealtv/tireless-watcher/internal/tmux"
)

const binding = "bind m run-shell -b 'tireless-watcher'"
const reopenMessage = "tireless-watcher: prefix m or `tireless-watcher` to reopen"

type session struct{ ID, Name string }

func sessions(server tmux.Server) ([]session, error) {
	rows, err := server.Run("list-sessions", "-F", "#{session_id}\t#{TW_MAP_SCOPE}\t"+ctrlFree("session_name"))
	if err != nil {
		return nil, err
	}
	var out []session
	for _, row := range strings.Split(rows, "\n") {
		p := strings.SplitN(row, "\t", 3)
		if len(p) == 3 && id(p[0], '$') && p[1] == "" {
			out = append(out, session{p[0], cleanTitle(ansi.Strip(p[2]))})
		}
	}
	return out, nil
}

func newSession(server tmux.Server) (string, error) {
	// Let tmux choose its next numeric name. Never set options on this session.
	return server.Run("new-session", "-d", "-P", "-F", "#{session_id}")
}

// automaticContext turns tmux's job/pane environment into the same explicit,
// validated identities the low-level launcher requires. A run-shell job has
// TMUX but no terminal; tmux supplies the client for that session's context.
func automaticContext(server tmux.Server, sessionID string) (Context, error) {
	c := Context{Server: server, Session: sessionID}
	info, err := server.Run("display-message", "-p", "-t", sessionID+":", "#{pid}\t#{client_name}\t#{client_pid}")
	if err != nil {
		return c, err
	}
	p := strings.Split(info, "\t")
	if len(p) == 0 || p[0] == "" {
		return c, fmt.Errorf("no tmux server")
	}
	c.ServerPID = p[0]
	if len(p) == 3 {
		c.Client, c.ClientPID = p[1], p[2]
	}
	if pane := os.Getenv("TMUX_PANE"); id(pane, '%') {
		// A linked window's shell retains the TMUX of its creation session.
		// Prefer the client actually showing the invoking pane over that old
		// session's most recently used client.
		rows, e := server.Run("list-clients", "-F", "#{client_name}\t#{client_pid}\t#{session_id}\t#{pane_id}")
		if e != nil {
			return c, e
		}
		var matches []string
		for _, row := range strings.Split(rows, "\n") {
			fields := strings.Split(row, "\t")
			if len(fields) == 4 && fields[3] == pane {
				matches = append(matches, row)
			}
		}
		if len(matches) == 1 {
			fields := strings.Split(matches[0], "\t")
			c.Client, c.ClientPID, c.Session = fields[0], fields[1], fields[2]
		}
	}
	_, _, err = c.launchSource()
	return c, err
}

func start(args []string) error {
	friendly := func() error {
		fmt.Fprintln(os.Stdout, "tireless-watcher: run in a terminal or use "+binding)
		return nil
	}
	f := flag.NewFlagSet("tireless-watcher", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	var server tmux.Server
	var state string
	var printBinding bool
	var harnessHooks string
	silence := DefaultSilence * time.Second
	f.StringVar(&server.Socket, "socket", "", "tmux socket name")
	f.StringVar(&server.Path, "server", "", "tmux socket path")
	f.StringVar(&state, "state", "", "absolute state directory")
	f.StringVar(&harnessHooks, "print-hooks", "", "print optional claude or codex hooks")
	f.BoolVar(&printBinding, "print-binding", false, "print the optional tmux binding")
	f.DurationVar(&silence, "silence", silence, "quiet time; 0 disables it")
	if err := f.Parse(args); err != nil {
		return friendly()
	}
	if harnessHooks != "" {
		return printHooks(os.Stdout, harnessHooks)
	}
	if printBinding {
		fmt.Fprintln(os.Stdout, binding)
		return nil
	}
	if f.NArg() != 0 || silence < 0 || (server.Socket != "" && server.Path != "") {
		return friendly()
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		fmt.Fprintln(os.Stdout, "tireless-watcher: install tmux, then run tireless-watcher in a terminal")
		return nil
	}
	// Before anything touches a server: an older tmux lacks what the launch needs.
	if err := checkTmuxVersion(); err != nil {
		return err
	}
	if state == "" {
		var err error
		state, err = defaultStateDir()
		if err != nil {
			return err
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// Split from the right: socket paths may themselves contain commas.
	inside := os.Getenv("TMUX")
	if inside != "" && server.Socket == "" && server.Path == "" {
		last := strings.LastIndex(inside, ",")
		if last < 0 {
			return friendly()
		}
		prior := strings.LastIndex(inside[:last], ",")
		if prior < 0 {
			return friendly()
		}
		server.Path = inside[:prior]
		server.ExpectedPID = inside[prior+1 : last]
		c, err := automaticContext(server, "$"+inside[last+1:])
		if err != nil {
			return friendly()
		}
		return LaunchWith(c, state, exe, silence)
	}
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		return friendly()
	}
	if server.Path == "" && server.Socket == "" {
		server.Socket = "default"
		server.UserConfig = true
	}
	available, err := sessions(server)
	if err != nil {
		// Distinguish an absent server from a live but unusable one. The new
		// session command reports its own error if the socket cannot be used.
		if _, probe := server.Run("display-message", "-p", "#{pid}"); probe == nil {
			return err
		}
	}
	selected := ""
	if len(available) > 0 {
		picker := &sessionPicker{sessions: available}
		if _, err = tea.NewProgram(picker, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run(); err != nil {
			return err
		}
		if picker.cancel {
			return nil
		}
		selected = picker.selected
	}
	if selected == "" {
		selected, err = newSession(server)
		if err != nil {
			return err
		}
	}
	// The command queue belongs to this newly attached client. Formats expand
	// after attach, carrying its exact identity into the existing launcher.
	launch := attachLaunchCommand(exe, state, silence)
	cmd := exec.Command("tmux", server.Args("attach-session", "-t", selected, ";", "run-shell", "-b", launch)...)
	cmd.Env = tmux.UserEnv()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// A compact launch picker. Mouse and keyboard use the same rows; the viewport
// follows the cursor so every session and New session fit a short terminal.
type sessionPicker struct {
	sessions            []session
	cursor, top, height int
	width               int
	selected            string
	cancel              bool
	pressed             int
}

func (p *sessionPicker) Init() tea.Cmd { p.pressed = -1; return nil }
func (p *sessionPicker) choose() tea.Cmd {
	if p.cursor < len(p.sessions) {
		p.selected = p.sessions[p.cursor].ID
	}
	return tea.Quit
}
func (p *sessionPicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		p.height = max(1, m.Height-5)
		p.width = m.Width
		p.pressed = -1
	case tea.BlurMsg:
		p.pressed = -1
	case tea.KeyMsg:
		p.pressed = -1
		switch m.String() {
		case "up":
			p.cursor = max(0, p.cursor-1)
		case "down":
			p.cursor = min(len(p.sessions), p.cursor+1)
		case "enter":
			return p, p.choose()
		case "esc", "q", "ctrl+c":
			p.cancel = true
			return p, tea.Quit
		}
	case tea.MouseMsg:
		ev := tea.MouseEvent(m)
		if ev.Button == tea.MouseButtonWheelUp {
			p.cursor = max(0, p.cursor-1)
		}
		if ev.Button == tea.MouseButtonWheelDown {
			p.cursor = min(len(p.sessions), p.cursor+1)
		}
		row := ev.Y - 2 + p.top
		if ev.Action == tea.MouseActionMotion && row != p.pressed {
			p.pressed = -1
		}
		if ev.Button == tea.MouseButtonLeft {
			if ev.Action == tea.MouseActionPress {
				p.pressed = row
			}
			if ev.Action == tea.MouseActionRelease && row == p.pressed && ev.Y >= 2 && ev.Y < 2+p.height && row <= len(p.sessions) {
				p.cursor = row
				return p, p.choose()
			}
		}
		if ev.Action == tea.MouseActionRelease {
			p.pressed = -1
		}
	}
	if p.cursor < p.top {
		p.top = p.cursor
	}
	if p.cursor >= p.top+max(1, p.height) {
		p.top = p.cursor - max(1, p.height) + 1
	}
	return p, nil
}
func (p *sessionPicker) View() string {
	var b strings.Builder
	b.WriteString("  tireless-watcher · Sessions\n\n")
	for i := p.top; i <= len(p.sessions) && i < p.top+max(1, p.height); i++ {
		label := "+ New session"
		if i < len(p.sessions) {
			label = p.sessions[i].Name
		}
		mark := "  "
		if i == p.cursor {
			mark = "▸ "
		}
		fmt.Fprintf(&b, "  %s%s\n", mark, ansi.Truncate(label, max(1, p.width-4), "…"))
	}
	b.WriteString("\n  ↑↓ choose · Enter open · Esc cancel")
	return b.String()
}

// attachLaunchCommand is the run-shell command that starts the launcher once the
// client has attached. Its job has tmux's environment, not this shell's, so the
// launch settings ride across as env arguments (launch.go, launchSettings). The
// formats expand after attach, carrying the new client's identity.
func attachLaunchCommand(exe, state string, silence time.Duration) string {
	return envLaunchCommand(exe, "--state", state, "--silence", silence.String()) +
		" --server #{q:socket_path} --server-pid #{pid} --session #{q:session_id} --client #{q:client_name} --client-pid #{client_pid}"
}
