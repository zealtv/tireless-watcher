package tmux

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Discard kills a private test server and removes its socket file, so that
// tests and fixtures leave nothing under the tmux socket directory (before this
// they left one dead file per run). It refuses anything but a -L name beginning
// "tw-", and removes the file only after the server has stopped answering and
// nothing accepts a connection on it.
func (s Server) Discard() error {
	if s.Socket == "" || !strings.HasPrefix(s.Socket, "tw-") || strings.ContainsAny(s.Socket, "/\\") {
		return fmt.Errorf("refusing to discard %q: only private tw-* sockets named with -L", s.Socket)
	}
	s.ExpectedPID = ""
	s.Run("kill-server") // already gone is fine
	dir := os.Getenv("TMUX_TMPDIR")
	if dir == "" {
		dir = "/tmp"
	}
	path := filepath.Join(dir, fmt.Sprintf("tmux-%d", os.Getuid()), s.Socket)
	deadline := time.Now().Add(3 * time.Second)
	for {
		c, err := net.DialTimeout("unix", path, 200*time.Millisecond)
		if err != nil {
			break // nobody listens
		}
		c.Close()
		if time.Now().After(deadline) {
			return fmt.Errorf("server on %s still answers; socket left in place", path)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
		return os.Remove(path)
	}
	return nil
}
