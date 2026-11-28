package canvas

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Exercise the real serve process, outer PTY gestures, cleanup, and a new tmux
// incarnation at the same socket. Runtime IDs deliberately differ after restart.
func TestLayoutQuitRelaunchAndServerRestartEndToEnd(t *testing.T) {
	h := newHarness(t)
	names := []string{"literal 界", "duplicate", "duplicate", "other", "off-map"}
	for i, w := range h.windows {
		h.must(t, "rename-window", "-t", w, names[i])
	}
	// An unrelated session must not appear or be resized, even for a linked window.
	other := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "other-session", "-n", "outside", "-x", "131", "-y", "41", "sleep 10000")
	h.must(t, "link-window", "-s", h.c.Session+":"+h.windows[1], "-t", other+":4")
	outside := h.must(t, "display-message", "-p", "-t", other+":0", "#{window_id}")
	outsideSize := h.must(t, "display-message", "-p", "-t", outside, "#{window_width}x#{window_height}")
	dir, err := h.c.layoutDir(h.state)
	if err != nil {
		t.Fatal(err)
	}
	read := func() layoutFile {
		t.Helper()
		data, e := os.ReadFile(filepath.Join(dir, "layout.json"))
		if e != nil {
			t.Fatal(e)
		}
		var f layoutFile
		if e = json.Unmarshal(data, &f); e != nil {
			t.Fatal(e)
		}
		return f
	}
	h.launch(t)
	s := h.newScreen()
	eventually(t, "arrangement visible", func() bool { _, _, ok := s.findTitle(h.windows[0]); return ok })
	x, y := s.title(t, h.windows[0])
	h.dragTo(x+4, y, x+12, y+3, true)
	eventually(t, "move saved", func() bool { return read().Windows[names[0]][0].Geometry.Position == (Point{9, 4}) })
	// Resize the moved card through its actual corner. A new card has the grid's
	// width and the window's shape: 57x16 for a 187x53 window.
	h.dragTo(9+58, 4+19, 9+62, 4+17, true)
	eventually(t, "resize saved", func() bool { return read().Windows[names[0]][0].Geometry.Reference != (Size{57, 16}) })
	// Remove the final window with the palette's "Remove from map": select its card, then
	// >, type remove, Enter.
	h.clickContent(t, s, h.windows[4])
	h.terminal.Write([]byte(">"))
	eventually(t, "palette opened", func() bool { s.sync(); _, _, ok := s.find("Enter run"); return ok })
	h.terminal.Write([]byte("remove"))
	time.Sleep(100 * time.Millisecond)
	h.terminal.Write([]byte("\r"))
	eventually(t, "membership saved", func() bool { return read().Windows["off-map"][0].OffMap })
	// Wheel camera changes persist once the burst has settled.
	h.sgr(65, 185, 51, false)
	eventually(t, "camera saved", func() bool { return read().Camera.Zoom == .75 })
	want := read()
	quit := func() {
		t.Helper()
		h.quit()
		h.eventuallyDiagnosed(t, "layout exit cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
		if got := h.identity(); got != h.identities {
			t.Fatal("source panes or PIDs changed")
		}
		if got := read(); !reflect.DeepEqual(got, want) {
			t.Fatalf("exit changed layout: %+v want %+v", got, want)
		}
	}
	launchRestored := func() {
		t.Helper()
		if e := Launch(h.c, h.state, h.helper); e != nil {
			t.Fatal(e)
		}
		h.dismissHelp(t)
		s = h.newScreen()
		eventually(t, "restored camera", func() bool { _, _, ok := s.findBar("75%"); return ok })
		eventually(t, "restored tile geometry", func() bool {
			x, y, ok := s.findTitle(h.windows[0])
			if !ok {
				return false
			}
			saved := want.Windows[names[0]][0]
			at := Point{roundi((float64(saved.Geometry.Position.X) - want.Camera.Position.X) * .75), roundi((float64(saved.Geometry.Position.Y) - want.Camera.Position.Y) * .75)}
			return x == at.X+1 && y == at.Y+2
		})
		if _, _, ok := s.findTitle(h.windows[4]); ok {
			t.Fatal("off-map window visible")
		}
		if _, _, ok := s.findTitle(outside); ok {
			t.Fatal("other session visible")
		}
		// The window itself is where tmux left it, whatever the card's size or zoom.
		if got := rawSize(t, h, h.windows[0]); got != "187x53" {
			t.Fatalf("restored map resized the window: %s", got)
		}
		if got := read(); !reflect.DeepEqual(got, want) {
			t.Fatalf("relaunch changed layout: %+v want %+v", got, want)
		}
	}
	quit()
	launchRestored()
	quit()
	if got := h.must(t, "display-message", "-p", "-t", outside, "#{window_width}x#{window_height}"); got != outsideSize {
		t.Fatal("other session reflowed")
	}
	oldIDs := strings.Join(h.windows, ",")
	oldPID := h.c.ServerPID
	if e := h.c.Server.Discard(); e != nil {
		t.Fatal(e)
	}
	// Shift every runtime identity while preserving the source session/window names.
	h.must(t, "new-session", "-d", "-s", "restart-pad", "sleep 10000")
	h.c.Session = h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "fixture", "-x", "187", "-y", "53", "sleep 10000")
	h.c.ServerPID = h.must(t, "display-message", "-p", "#{pid}")
	h.windows = nil
	for i, name := range names {
		var w string
		if i == 0 {
			w = h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}")
			h.must(t, "rename-window", "-t", w, name)
		} else {
			w = h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", name, "sleep 10000")
		}
		h.windows = append(h.windows, w)
		if i%2 == 1 {
			h.must(t, "split-window", "-d", "-h", "-t", w, "sleep 10000")
		}
	}
	if strings.Join(h.windows, ",") == oldIDs || h.c.ServerPID == oldPID {
		t.Fatal("restart did not change identities")
	}
	h.must(t, "set-option", "-t", h.c.Session, "status", "off")
	h.identities = h.identity()
	// A new harness handle owns the new PTY; the old handle's cleanup keeps its own.
	h2 := &harness{c: h.c, state: h.state, helper: h.helper, scratch: h.scratch, windows: h.windows, identities: h.identities}
	h2.attach(t, h2.c.Session)
	h = h2
	nextDir, e := h.c.layoutDir(h.state)
	if e != nil || nextDir != dir {
		t.Fatalf("restart layout key: %s %v", nextDir, e)
	}
	launchRestored()
	quit()
}
