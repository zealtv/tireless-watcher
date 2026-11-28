package canvas

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// cardServer is a bare private tmux server with one detached session "s" (window
// size 120x40, no config file), for tests that read tmux formats without a map.
// Every command names its -L socket; nothing here can reach another server.
type cardServer struct {
	server  tmux.Server
	session string
}

func newCardServer(t *testing.T) *cardServer {
	t.Helper()
	if _, e := exec.LookPath("tmux"); e != nil {
		t.Skip("tmux unavailable")
	}
	h := &cardServer{server: tmux.Server{Socket: fmt.Sprintf("tw-cards-test-%d-%d", os.Getpid(), time.Now().UnixNano())}}
	id, e := h.server.Run("new-session", "-d", "-P", "-F", "#{session_id}", "-s", "s", "-x", "120", "-y", "40", "sleep 10000")
	if e != nil {
		t.Fatal(e)
	}
	h.session = id
	t.Cleanup(func() { h.close() })
	return h
}

func (h *cardServer) run(t *testing.T, args ...string) string {
	t.Helper()
	s, e := h.server.Run(args...)
	if e != nil {
		t.Fatal(e)
	}
	return s
}

func (h *cardServer) close() { _ = h.server.Discard() }

// prefixKey types tmux's default prefix and then command into the outer terminal,
// the way Bob does to run his `bind m run-shell` binding.
func (h *harness) prefixKey(command string) {
	h.terminal.Write([]byte("\x02"))
	time.Sleep(80 * time.Millisecond)
	h.terminal.Write([]byte(command))
}

func execOut(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	return string(out), err
}
