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

// Every entry gesture crosses the outer terminal. Compare raw window and pane
// geometry with a native tmux control, before any later input can repair sizing.
func TestNativeEntryAndBindingReturnEndToEnd(t *testing.T) {
	for _, base := range []string{"0", "1"} {
		t.Run("base-index-"+base, func(t *testing.T) {
			h := newHarness(t)
			h.must(t, "set-option", "-g", "base-index", base)
			h.must(t, "set-option", "-g", "mouse", "on")
			geometry := func(w string) string {
				return h.must(t, "list-panes", "-t", h.c.Session+":"+w, "-F", "#{window_id} #{window_width}x#{window_height} #{pane_id} #{pane_pid} #{pane_width}x#{pane_height} #{pane_left},#{pane_top}")
			}
			native := map[string]string{}
			for _, w := range h.windows {
				if err := h.c.selectWindow(w); err != nil {
					t.Fatal(err)
				}
				if err := h.c.handoff(w); err != nil {
					t.Fatal(err)
				}
				native[w] = geometry(w)
			}
			// A shared winlink in another session must not become that session's current
			// window when map selection changes the invoking session.
			other := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "unrelated", "sleep 10000")
			decoy := h.must(t, "display-message", "-p", "-t", other, "#{window_id}")
			h.must(t, "link-window", "-d", "-s", h.c.Session+":"+h.windows[1], "-t", other+":9")
			h.must(t, "bind", "m", "run-shell", "-b", command(h.helper, "launch", "--socket", h.c.Server.Socket, "--server-pid", h.c.ServerPID, "--session", h.c.Session, "--client", h.c.Client, "--client-pid", h.c.ClientPID, "--state", h.state))
			h.launch(t)
			host, hostSession := h.host(), h.hostSession()
			hostPID := h.must(t, "display-message", "-p", "-t", host, "#{pane_pid}")
			s := h.newScreen()
			// Leave a recognisable camera and arrangement to return to.
			px, py := s.title(t, h.windows[1])
			h.dragTo(177, 51, 180, 52, true)
			eventually(t, "pan drawn", func() bool { x, y, ok := s.findTitle(h.windows[1]); return ok && x+1 == px+3 && y == py+1 })
			layoutDir, err := h.c.layoutDir(h.state)
			if err != nil {
				t.Fatal(err)
			}
			layoutPath := filepath.Join(layoutDir, "layout.json")
			for i, action := range []string{"title", "body", "focus"} {
				w := h.windows[1+i%3]
				t.Logf("entry via %s into %s", action, w)
				x, y := s.title(t, w)
				if action == "body" {
					y += 3
				}
				// Single click follows the source session without leaving the map.
				h.click(x+3, y)
				eventually(t, "session follows selection", func() bool { return h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}") == w })
				if sid, _, e := h.c.clientLocation(); e != nil || sid != hostSession {
					t.Fatalf("single click left map: %s %v", sid, e)
				}
				// Save after selection has raised the tile; entry may raise it again, but
				// geometry/camera must stay put. Its screen position pins both on return.
				tx, ty := s.title(t, w)
				before, err := os.ReadFile(layoutPath)
				if err != nil {
					t.Fatal(err)
				}
				untouched := map[string]string{}
				for _, otherWindow := range h.windows {
					if otherWindow != w {
						untouched[otherWindow] = geometry(otherWindow)
					}
				}
				switch action {
				case "title", "body":
					time.Sleep(doubleClickGap + 50*time.Millisecond)
					h.click(x+3, y)
					h.click(x+3, y)
				case "focus":
					h.barClick(t, s, "Focus")
				}
				eventually(t, "native destination and suspended viewers", func() bool {
					sid, window, e := h.c.clientLocation()
					return e == nil && sid == h.c.Session && window == w
				})
				if got := geometry(w); got != native[w] {
					t.Fatalf("%s raw geometry:\n%s\nnative control:\n%s", action, got, native[w])
				}
				for otherWindow, before := range untouched {
					if got := geometry(otherWindow); got != before {
						t.Fatalf("entry resized another window %s: before %s after %s", otherWindow, before, got)
					}
				}
				if h.identity() != h.identities {
					t.Fatal("source pane IDs or PIDs changed")
				}
				if !strings.Contains(h.must(t, "show-messages", "-t", h.c.Client), reopenMessage) {
					t.Fatal("missing reopen message")
				}
				if got := h.must(t, "display-message", "-p", "-t", other, "#{window_id}"); got != decoy {
					t.Fatal("selected unrelated session's shared window")
				}
				if h.host() != host || h.must(t, "display-message", "-p", "-t", host, "#{pane_pid}") != hostPID {
					t.Fatal("entry restarted map")
				}
				// With tmux's mouse on, tmux runs its own DoubleClick1Pane binding about
				// 300 ms after a double-click, in whichever window is current. The map
				// waits that out before it switches, so for a second after entry no pane
				// is in copy mode and no tmux buffer holds a word picked off the screen.
				if action == "title" || action == "body" {
					for end := time.Now().Add(1200 * time.Millisecond); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
						if buffers := h.must(t, "list-buffers"); buffers != "" {
							t.Fatalf("a double-click copied text into tmux: %q", buffers)
						}
						for _, m := range strings.Fields(h.must(t, "list-panes", "-a", "-F", "#{pane_in_mode}")) {
							if m != "0" {
								t.Fatal("a double-click put a pane in copy mode")
							}
						}
					}
				}
				h.prefixKey("m")
				eventually(t, "binding returned to existing map", func() bool {
					sid, window, e := h.c.clientLocation()
					return e == nil && sid == hostSession && window == host
				})
				eventually(t, "same map position and selection", func() bool {
					rx, ry, ok := s.findTitle(w)
					_, g, _, selected := s.looks(w)
					return ok && rx+1 == tx && ry == ty && selected && g == frameSelected.v
				})
				// Decode only the durable geometry/camera; raising Z is part of selection.
				after, err := os.ReadFile(layoutPath)
				if err != nil {
					t.Fatal(err)
				}
				assertSameMap(t, before, after)
			}
			h.quit()
			h.eventuallyDiagnosed(t, "cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
		})
	}
}

func assertSameMap(t *testing.T, before, after []byte) {
	t.Helper()
	var a, b layoutFile
	if err := json.Unmarshal(before, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(after, &b); err != nil {
		t.Fatal(err)
	}
	for name, records := range a.Windows {
		for i := range records {
			a.Windows[name][i].Z = 0
		}
	}
	for name, records := range b.Windows {
		for i := range records {
			b.Windows[name][i].Z = 0
		}
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("map changed across native entry: before %+v after %+v", a, b)
	}
}

func TestSelectionAcknowledgesOnlyViewedWindow(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	s := h.newScreen()
	ringer := h.windows[3]
	h.must(t, "respawn-pane", "-k", "-t", h.c.Session+":"+ringer, "sleep .2; printf '\\a'; exec sh")
	wantKind(t, s, ringer, KindBell, 7*time.Second)
	wantKind(t, s, h.windows[2], KindActive, 3*time.Second)
	h.clickContent(t, s, h.windows[1])
	wantKind(t, s, h.windows[2], KindActive, 3*time.Second)
	wantKind(t, s, ringer, KindBell, 2*time.Second)
	// tmux clears the selected winlink's bell. This was viewed and acknowledged;
	// another unselected window's mark above must survive selection elsewhere.
	h.clickContent(t, s, ringer)
	eventually(t, "tmux cleared selected bell flag", func() bool {
		return h.must(t, "display-message", "-p", "-t", h.c.Session+":"+ringer, "#{window_bell_flag}") == "0"
	})
	notKind(t, s, ringer, KindBell, 3*time.Second)
	h.quit()
	h.eventuallyDiagnosed(t, "cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
}

func TestNativeHandoffRejectsLostTargetAndMovedClient(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	hostSession := h.hostSession()
	record, err := h.c.readHost(hostSession)
	if err != nil {
		t.Fatal(err)
	}
	target := h.windows[3]
	h.must(t, "kill-window", "-t", h.c.Session+":"+target)
	if returned, err := h.c.returnClientTo(hostSession, record, target); err == nil || returned {
		t.Fatalf("entered lost target: %v %v", returned, err)
	}
	if sid, _, err := h.c.clientLocation(); err != nil || sid != hostSession {
		t.Fatalf("lost target changed client: %s %v", sid, err)
	}
	// A client moved out of the map must never be pulled back by stale input.
	if err := h.c.handoff(h.windows[0]); err != nil {
		t.Fatal(err)
	}
	if returned, err := h.c.returnClientTo(hostSession, record, h.windows[1]); err != nil || returned {
		t.Fatalf("moved client handed off: %v %v", returned, err)
	}
	if sid, w, err := h.c.clientLocation(); err != nil || sid != h.c.Session || w != h.windows[0] {
		t.Fatalf("moved client retargeted: %s %s %v", sid, w, err)
	}
	// Return explicitly to clean up the still-running map through its own menu.
	if err := Launch(h.c, h.state, h.helper); err != nil {
		t.Fatal(err)
	}
	eventually(t, "return for cleanup", func() bool { sid, _, err := h.c.clientLocation(); return err == nil && sid == hostSession })
	h.quit()
	h.eventuallyDiagnosed(t, "cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
}

// A card's body is canvas: clicks on it select, a quick second one enters tmux, a
// slow second one does not, and none of it reaches the program in the window.
func TestBodyDoubleClickEntersAndNothingReachesTheProgram(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	s := h.newScreen()
	x, y := s.title(t, h.windows[0])
	h.click(x+3, y) // select by the title
	eventually(t, "selection", func() bool { _, g, _, ok := s.looks(h.windows[0]); return ok && g == frameSelected.v })
	time.Sleep(doubleClickGap + 50*time.Millisecond)
	x, y = x+3, y+3
	before := h.keysFile()
	// A second press after a pause is another first click: it must not enter tmux.
	h.click(x, y)
	time.Sleep(doubleClickGap + 50*time.Millisecond)
	h.click(x, y)
	time.Sleep(300 * time.Millisecond)
	if sid, _, err := h.c.clientLocation(); err != nil || sid != h.hostSession() {
		t.Fatalf("two slow clicks entered tmux: %s %v", sid, err)
	}
	time.Sleep(doubleClickGap + 50*time.Millisecond)
	h.click(x, y)
	h.click(x, y)
	eventually(t, "body double-click entered native tmux", func() bool {
		sid, w, err := h.c.clientLocation()
		return err == nil && sid == h.c.Session && w == h.windows[0]
	})
	if delta := strings.TrimPrefix(h.keysFile(), before); delta != "" {
		t.Fatalf("a click on a card reached the program: %q", delta)
	}
	if err := Launch(h.c, h.state, h.helper); err != nil {
		t.Fatal(err)
	}
	eventually(t, "return for cleanup", func() bool { sid, _, err := h.c.clientLocation(); return err == nil && sid == h.hostSession() })
	h.quit()
	h.eventuallyDiagnosed(t, "cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
}

func TestClickingSelectedBodyResynchronizesSourceWindow(t *testing.T) {
	h := newHarness(t)
	h.launch(t)
	s := h.newScreen()
	target := h.windows[1]
	h.clickContent(t, s, target)
	h.must(t, "select-window", "-t", h.c.Session+":"+h.windows[2])
	time.Sleep(doubleClickGap + 50*time.Millisecond)
	h.clickContent(t, s, target)
	eventually(t, "existing selection follows the new click", func() bool { return h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}") == target })
	if sid, _, err := h.c.clientLocation(); err != nil || sid != h.hostSession() {
		t.Fatalf("single click entered tmux: %s %v", sid, err)
	}
	h.quit()
	h.eventuallyDiagnosed(t, "cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
}

func TestNativeFocusFromFarSelectionReturnsWithSelectionIntact(t *testing.T) {
	h := newHarness(t)
	target := h.windows[1]
	if err := h.c.handoff(target); err != nil {
		t.Fatal(err)
	}
	nativeSize := rawSize(t, h, target)
	if err := h.c.handoff(h.windows[0]); err != nil {
		t.Fatal(err)
	}
	h.launch(t)
	host, hostSession := h.host(), h.hostSession()
	s := h.newScreen()
	for i := 0; i < 5; i++ {
		h.barClick(t, s, "−")
	}
	eventually(t, "collapsed map", func() bool { _, _, ok := s.findBar("33%"); return ok })
	x, y := s.title(t, target)
	h.click(x+3, y)
	eventually(t, "collapsed selection follows source", func() bool { return h.must(t, "display-message", "-p", "-t", h.c.Session, "#{window_id}") == target })
	// Cross a normal reconciliation: nothing may clear this selection.
	time.Sleep(1200 * time.Millisecond)
	for i := 0; i < 2; i++ {
		t.Logf("collapsed entry %d", i)
		h.barClick(t, s, "Focus")
		eventually(t, "native focus without a viewer", func() bool {
			sid, w, err := h.c.clientLocation()
			return err == nil && sid == h.c.Session && w == target
		})
		if got := rawSize(t, h, target); got != nativeSize {
			t.Fatalf("native size %s, control %s", got, nativeSize)
		}
		if err := Launch(h.c, h.state, h.helper); err != nil {
			t.Fatal(err)
		}
		eventually(t, "same collapsed map returned", func() bool {
			sid, w, err := h.c.clientLocation()
			_, _, ok := s.findBar("33%")
			return err == nil && sid == hostSession && w == host && ok
		})
	}
	if h.identity() != h.identities {
		t.Fatal("source identities changed")
	}
	h.quit()
	h.eventuallyDiagnosed(t, "cleanup", func() bool { return h.host() == "" && h.leftovers() == "" })
}
