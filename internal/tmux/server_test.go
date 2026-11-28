package tmux

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestUserAttachAndDefaultSessionEnvironment(t *testing.T) {
	t.Setenv("TERM", "xterm-ghostty")
	t.Setenv("COLORTERM", "24bit")
	t.Setenv("TERMINFO", "/custom/terminfo")
	t.Setenv("TMUX", "nested,123,0")
	t.Setenv("TMUX_PANE", "%4")
	t.Setenv("TMUX_TMPDIR", "/custom/socket/root")
	t.Setenv("TMUX_CUSTOM", "keep")
	for name, env := range map[string][]string{
		"outer attach":               UserEnv(),
		"default-server new session": (Server{UserConfig: true}).commandEnv(),
	} {
		t.Run(name, func(t *testing.T) {
			values := map[string]string{}
			for _, entry := range env {
				key, value, _ := strings.Cut(entry, "=")
				values[key] = value
			}
			for key, want := range map[string]string{
				"TERM": "xterm-ghostty", "COLORTERM": "24bit",
				"TERMINFO": "/custom/terminfo", "TMUX_TMPDIR": "/custom/socket/root", "TMUX_CUSTOM": "keep",
			} {
				if values[key] != want {
					t.Errorf("%s = %q, want %q", key, values[key], want)
				}
			}
			for _, key := range []string{"TMUX", "TMUX_PANE"} {
				if _, found := values[key]; found {
					t.Errorf("nesting identity %s survived", key)
				}
			}
		})
	}
	// Fixture and internal contexts still advertise their emulated terminal.
	for _, entry := range (Server{}).commandEnv() {
		if strings.HasPrefix(entry, "TERM=") && entry != "TERM=xterm-256color" {
			t.Errorf("fixture terminal changed: %s", entry)
		}
		if strings.HasPrefix(entry, "COLORTERM=") && entry != "COLORTERM=truecolor" {
			t.Errorf("fixture colour support changed: %s", entry)
		}
	}
}

func TestCleanEnvKeepsSocketDirectory(t *testing.T) {
	t.Setenv("TMUX", "nested,123,0")
	t.Setenv("TMUX_PANE", "%4")
	t.Setenv("TMUX_TMPDIR", "/custom/socket/root")
	t.Setenv("TMUX_CUSTOM", "keep")
	env := strings.Join(CleanEnv(), "\n")
	for _, want := range []string{"TMUX_TMPDIR=/custom/socket/root", "TMUX_CUSTOM=keep"} {
		if !strings.Contains(env, want) {
			t.Errorf("environment dropped %s", want)
		}
	}
	for _, entry := range CleanEnv() {
		if strings.HasPrefix(entry, "TMUX=") || strings.HasPrefix(entry, "TMUX_PANE=") {
			t.Errorf("nesting identity survived: %s", entry)
		}
	}
}

func TestNamedSocketAndDiscardUseCustomDirectory(t *testing.T) {
	if _, e := exec.LookPath("tmux"); e != nil {
		t.Skip("tmux unavailable")
	}
	// Keep the socket path short enough for macOS's sockaddr_un.
	root, e := filepath.Abs("../../.scratch")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.MkdirAll(root, 0700); e != nil {
		t.Fatal(e)
	}
	dir, e := os.MkdirTemp(root, "s-")
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("TMUX_TMPDIR", dir)
	// The unique parent directory isolates this socket. A timestamp in the
	// name exceeds sockaddr_un in long worktree paths.
	s := Server{Socket: "tw-env"}
	t.Cleanup(func() {
		if e := s.Discard(); e != nil {
			t.Error(e)
		}
	})
	got, e := s.Run("new-session", "-d", "-P", "-F", "#{socket_path}", "sleep 10000")
	if e != nil {
		t.Fatal(e)
	}
	want := filepath.Join(dir, fmt.Sprintf("tmux-%d", os.Getuid()), s.Socket)
	if got != want {
		t.Errorf("socket %s, want %s", got, want)
	}
	if e = s.Discard(); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Lstat(got); !os.IsNotExist(e) {
		t.Errorf("socket remains after Discard: %s (%v)", got, e)
	}
}

// Run's three-second limit must hold against a stopped server (review M1,
// 2026-11-25). The client hands its stdout to the server over the socket, so with
// the server stopped the output pipe stayed open after the client was killed and
// Run waited until the server ran again. The stopped server here is a private one.
func TestRunReturnsOnTimeoutWhileTheServerIsStopped(t *testing.T) {
	if _, e := exec.LookPath("tmux"); e != nil {
		t.Skip("tmux unavailable")
	}
	root, e := filepath.Abs("../../.scratch")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.MkdirAll(root, 0700); e != nil {
		t.Fatal(e)
	}
	dir, e := os.MkdirTemp(root, "s-")
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("TMUX_TMPDIR", dir)
	s := Server{Socket: "tw-stall"}
	pidText, e := s.Run("new-session", "-d", "-P", "-F", "#{pid}", "sleep 10000")
	if e != nil {
		t.Fatal(e)
	}
	pid, e := strconv.Atoi(pidText)
	if e != nil {
		t.Fatal(e)
	}
	cont := func() { syscall.Kill(pid, syscall.SIGCONT) }
	t.Cleanup(func() {
		cont()
		if e := s.Discard(); e != nil {
			t.Error(e)
		}
	})
	if e := syscall.Kill(pid, syscall.SIGSTOP); e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	done := make(chan error, 1)
	go func() { _, e := s.Run("list-clients"); done <- e }()
	select {
	case e := <-done:
		if e == nil {
			t.Fatal("a stopped server answered")
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Fatalf("Run took %v against a stopped server, want about 3 s", took)
		}
	case <-time.After(10 * time.Second):
		cont()
		t.Fatal("Run was still waiting after 10 s: the limit did not hold against a stopped server")
	}
}

// A `;` chain whose second command fails prints the first command's rows on standard
// output and the complaint on standard error. Through one shared pipe they arrive in no
// fixed order (reviewer M1, 2026-11-26: the error carried a row in place of the reason
// about one run in three), so Run keeps them apart and the error says what tmux
// complained of, however often it is asked.
func TestRunErrorNamesTmuxsComplaintNotTheRowsBeforeIt(t *testing.T) {
	root, e := filepath.Abs("../../.scratch")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.MkdirAll(root, 0700); e != nil {
		t.Fatal(e)
	}
	dir, e := os.MkdirTemp(root, "s-")
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("TMUX_TMPDIR", dir)
	s := Server{Socket: "tw-err-" + strconv.Itoa(os.Getpid())}
	if _, e := s.Run("new-session", "-d", "-s", "fixture", "sleep 10000"); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := s.Discard(); e != nil {
			t.Error(e)
		}
	})
	for i := 0; i < 40; i++ {
		_, e := s.Run("list-sessions", "-F", "ROW #{session_name}", ";", "show-environment", "-t", "$999")
		if e == nil {
			t.Fatal("tmux accepted a session that does not exist")
		}
		if want := "tmux list-sessions: no such session: $999"; !strings.HasPrefix(e.Error(), want) || strings.Contains(strings.SplitN(e.Error(), "[", 2)[0], "ROW") {
			t.Fatalf("run %d: the error is %q, want it to start %q with no row in front of the arguments", i, e, want)
		}
	}
	// A command that works still returns what it printed.
	if got, e := s.Run("list-sessions", "-F", "ROW #{session_name}"); e != nil || got != "ROW fixture" {
		t.Fatalf("list-sessions gave %q, %v", got, e)
	}
}
