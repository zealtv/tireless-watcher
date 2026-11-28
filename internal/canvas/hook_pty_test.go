package canvas

import (
	"strings"
	"testing"
	"time"
)

// The hook end to end: real windows in a private tmux server set @tw_status the
// way any program would, and the real map shows it on the tile within a second
// or two (one polling interval plus a render), above a standing bell, and drops
// it when the program unsets it. The map never writes the option.
func TestHookEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.launchSilence(t, 0, 5) // silence off: only the bell and the hook colour the tile
	s := h.newScreen()
	// A detached birth is placed to the right of the active source window;
	// choose the bottom-middle tile so the new live tile is on screen.
	h.must(t, "select-window", "-t", h.c.Session+":"+h.windows[4])
	ringer := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "hooked", "exec sh")
	const within = 3 * time.Second // the map polls once a second
	set := func(args ...string) {
		h.must(t, append([]string{"set-option", "-w", "-t", h.c.Session + ":" + ringer}, args...)...)
	}
	value := func() string { return h.must(t, "show-options", "-wqv", "-t", h.c.Session+":"+ringer, "@tw_status") }

	// A standing bell first: the tile shows the bell. (It rings once the tile's
	// viewer is attached: tmux clears a window's alerts when a session first
	// selects it, so a ring during setup would be lost.)
	h.must(t, "send-keys", "-t", h.c.Session+":"+ringer, "printf '\\a'", "Enter")
	wantKind(t, s, ringer, KindBell, 12*time.Second)

	// Each value outranks the bell, which still stands in tmux throughout.
	for _, k := range []Kind{KindWait, KindWork, KindDone, KindFail} {
		word := strings.ToLower(Looks[k].Label)
		start := time.Now()
		set("@tw_status", word)
		wantKind(t, s, ringer, k, within)
		t.Logf("%s showed after %v", word, time.Since(start).Round(10*time.Millisecond))
		if flag := h.must(t, "display-message", "-p", "-t", h.c.Session+":"+ringer, "#{window_bell_flag}"); flag != "1" {
			t.Fatalf("setup: the bell flag should stand, got %q", flag)
		}
	}

	// Free text rides along; control characters in it cannot break the rows.
	set("@tw_status", "wait")
	set("@tw_status_text", "run\ttests?\nok\x07")
	eventually(t, "text on the title bar", func() bool {
		_, _, title, ok := s.looks(ringer)
		return ok && strings.Contains(title, markFor(KindWait)) && strings.Contains(title, "run tests? ok")
	})

	// Selecting the tile (which acknowledges a bell) leaves the hook alone.
	h.clickContent(t, s, ringer)
	time.Sleep(2500 * time.Millisecond)
	wantKind(t, s, ringer, KindWait, within)
	if got := value(); got != "wait" {
		t.Fatalf("the map changed @tw_status to %q", got)
	}

	// Selecting nothing: the window is no longer being viewed, so a new bell shows.
	h.click(100, 52)

	// A program in the window sets its own state from its own shell, as an agent
	// hook or a build script would; the pane id comes from $TMUX_PANE.
	h.must(t, "send-keys", "-t", h.c.Session+":"+ringer, `tmux set -w -t "$TMUX_PANE" @tw_status done`, "Enter")
	wantKind(t, s, ringer, KindDone, within)

	// A value the map does not know is ignored: the tile drops the hook it had.
	set("@tw_status", "waiting")
	eventually(t, "unknown value ignored", func() bool {
		_, _, title, ok := s.looks(ringer)
		return ok && !strings.Contains(title, "DONE") && !strings.Contains(title, markFor(KindWait))
	})

	// A hook state outranks a fresh bell; when the program clears it, the bell
	// shows. (The focus above acknowledged the first ring; this is a new one.)
	set("@tw_status", "fail")
	wantKind(t, s, ringer, KindFail, within)
	h.must(t, "send-keys", "-t", h.c.Session+":"+ringer, "printf '\\a'", "Enter")
	time.Sleep(2500 * time.Millisecond)
	wantKind(t, s, ringer, KindFail, within)
	set("-u", "@tw_status")
	set("-u", "@tw_status_text")
	wantKind(t, s, ringer, KindBell, within)
	if got := value(); got != "" {
		t.Fatalf("option should be unset, got %q", got)
	}

	// The dead pane outranks a hook state.
	// Selecting ringer above also selected its source window. Restore this
	// fixture's parent so the seventh tile is below the fold, not off to the right.
	h.must(t, "select-window", "-t", h.c.Session+":"+h.windows[4])
	dier := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "dier", "sleep 1; exit 1")
	h.must(t, "set-option", "-w", "-t", h.c.Session+":"+dier, "@tw_status", "work")
	// The seventh tile is below the fold, so it has no viewer: six are live.
	h.dragTo(100, 52, 100, 40, true) // pan down to the tile below the fold
	wantKind(t, s, dier, KindDead, 12*time.Second)

	h.quit()
	eventually(t, "map gone", func() bool { return h.host() == "" && h.leftovers() == "" })
	if h.identity() != h.identities {
		t.Fatal("originals changed")
	}
}
