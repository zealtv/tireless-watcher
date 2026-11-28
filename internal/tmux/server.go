// Package tmux keeps every operation pinned to an explicit server.
package tmux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

type Server struct {
	Socket, Path, ExpectedPID string
	// UserConfig permits normal tmux startup to read the user's configuration
	// and retain the user's terminal environment.
	// Only automatic startup on the default socket enables it. Explicit fixture
	// and internal contexts keep /dev/null, including all tests.
	UserConfig bool
}

func (s Server) Args(args ...string) []string {
	var endpoint []string
	if s.Path != "" {
		endpoint = []string{"-S", s.Path}
	} else {
		endpoint = []string{"-L", s.Socket}
	}
	if !s.UserConfig {
		endpoint = append(endpoint, "-f", "/dev/null")
	}
	return append(endpoint, args...)
}
func CleanEnv() []string {
	env := []string{"TERM=xterm-256color", "COLORTERM=truecolor"}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "TMUX=") && !strings.HasPrefix(e, "TMUX_PANE=") && !strings.HasPrefix(e, "TERM=") && !strings.HasPrefix(e, "COLORTERM=") {
			env = append(env, e)
		}
	}
	return env
}

// UserEnv preserves the real terminal's identity and capabilities. Only tmux's
// nesting identity is removed, so an outer attach or new default server sees
// the user's TERM, COLORTERM, terminfo paths and other environment unchanged.
func UserEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "TMUX=") && !strings.HasPrefix(e, "TMUX_PANE=") {
			env = append(env, e)
		}
	}
	return env
}

func (s Server) commandEnv() []string {
	if s.UserConfig {
		return UserEnv()
	}
	return CleanEnv()
}

// Command builds a tmux command on this server for the caller to run and stop: a
// long-lived child (a blocking wait-for, say) that Run's three-second limit and
// output capture do not suit. No incarnation check is made.
func (s Server) Command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "tmux", s.Args(args...)...)
	cmd.Env = s.commandEnv()
	return cmd
}

// ErrTimeout is wrapped by the error Run returns when tmux gave no answer within
// its limit: the server is stopped or swamped, as against one that answered with
// an error ("can't find session", "no server running").
var ErrTimeout = errors.New("tmux did not answer in time")

func (s Server) Run(args ...string) (string, error) {
	if s.Socket == "" && s.Path == "" {
		return "", fmt.Errorf("explicit tmux server required")
	}
	if s.ExpectedPID != "" {
		unchecked := s
		unchecked.ExpectedPID = ""
		pid, err := unchecked.Run("display-message", "-p", "#{pid}")
		if err != nil {
			return "", err
		}
		if pid != s.ExpectedPID {
			return "", fmt.Errorf("server incarnation changed; refusing command")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tmux", s.Args(args...)...)
	cmd.Env = s.commandEnv()
	// The limit must hold when the server is stopped or swamped. A tmux client hands
	// its stdout to the server over the socket, so a server that is not reading keeps
	// the output pipe open after the killed client is gone, and Wait would block until
	// the server ran again (the 3 s limit did not bound a stopped server: review M1).
	cmd.WaitDelay = 200 * time.Millisecond
	// Standard output and error apart: rows and complaint of a failed `;` chain reach
	// one shared pipe in no fixed order, so only a separate stderr says which text is
	// tmux's complaint (reviewer M1, 2026-11-26).
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", runError(args, ErrTimeout, err, nil)
		}
		said := stderr.Bytes()
		if len(strings.TrimSpace(string(said))) == 0 {
			said = stdout.Bytes()
		}
		return "", runError(args, err, nil, said)
	}
	return strings.TrimSpace(stdout.String() + stderr.String()), nil
}

// runError describes a failed command with its cause first and its arguments last.
// A read's format string runs to several hundred characters, and what Bob sees of a
// stopped map is the first part of the message (stoppedMessage cuts it), so the
// command's name and tmux's own words must come before the argument list
// (reviewer L4, 2026-11-26). cause is wrapped; detail is the process's own error
// when cause is a sentinel, and out is what tmux said: its standard error, or its
// standard output when it wrote none.
func runError(args []string, cause, detail error, out []byte) error {
	name := ""
	if len(args) > 0 {
		name = args[0]
	}
	said := strings.Join(strings.Fields(string(out)), " ")
	switch {
	case detail != nil: // a sentinel (a timeout) with the process's own error
		return fmt.Errorf("tmux %s: %w (%v) %v", name, cause, detail, args)
	case said != "":
		return fmt.Errorf("tmux %s: %s (%w) %v", name, said, cause, args)
	}
	return fmt.Errorf("tmux %s: %w %v", name, cause, args)
}
