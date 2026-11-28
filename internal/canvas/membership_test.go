package canvas

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/zealtv/tireless-watcher/internal/tmux"
)

func privateDiscovery(t *testing.T) (Context, func(...string) string) {
	t.Helper()
	if _, e := exec.LookPath("tmux"); e != nil {
		t.Skip("tmux unavailable")
	}
	s := tmux.Server{Socket: fmt.Sprintf("tw-members-%d", time.Now().UnixNano())}
	t.Cleanup(func() {
		if e := s.Discard(); e != nil {
			t.Error(e)
		}
	})
	run := func(args ...string) string {
		t.Helper()
		out, e := s.Run(args...)
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	return Context{Server: s}, run
}
func TestDiscoveryOwnSessionLinksAndLiteralNames(t *testing.T) {
	c, run := privateDiscovery(t)
	a := run("new-session", "-d", "-P", "-F", "#{window_id}", "-s", "a", "sleep 10000")
	b := run("new-session", "-d", "-P", "-F", "#{window_id}", "-s", "b", "sleep 10000")
	run("link-window", "-s", "a:"+a, "-t", "b:4")
	run("new-window", "-d", "-t", "a:", "-n", "outside", "sleep 10000")
	names := []string{" leading and trailing ", "界 \\ $'\"; [api]"}
	for i, id := range []string{a, b} {
		run("rename-window", "-t", id, names[i])
		run("set-option", "-w", "-t", id, "automatic-rename", "off")
	}
	run("new-session", "-d", "-s", "tw-view-fixture", "-e", "TW_MAP_SCOPE=test", "sleep 10000")
	run("link-window", "-k", "-s", "b:"+b, "-t", "tw-view-fixture:0")
	c.Session = run("display-message", "-p", "-t", "b:", "#{session_id}")
	ws, e := c.windows()
	if e != nil {
		t.Fatal(e)
	}
	if len(ws) != 2 {
		t.Fatalf("want two distinct user windows: %+v", ws)
	}
	for _, w := range ws {
		stored := run("display-message", "-p", "-t", w.ID, "[#{window_name}]")
		stored = strings.TrimSuffix(strings.TrimPrefix(stored, "["), "]")
		want := names[0]
		if w.ID == b {
			// tmux 3.7b clean_name doubles backslashes before storing the name.
			want = "界 \\\\ $'\"; [api]"
		}
		if stored != want {
			t.Fatalf("tmux stored %q want %q", stored, want)
		}
		quoted := run("display-message", "-p", "-t", w.ID, "#{q:window_name}\t.")
		if got := unquoteFormat(strings.TrimSuffix(quoted, "\t.")); got != stored {
			t.Fatalf("q roundtrip %q != %q", got, stored)
		}
		if w.Name != stored {
			t.Errorf("literal name got %q want %q", w.Name, stored)
		}
	}
}

// Remove is one action from the palette, and a window off the map is one action back,
// from the palette or the sidebar's foot (sidebar_test.go).
func TestMembershipPaletteOneActionAndNoInputOffMap(t *testing.T) {
	m, _ := mouseModel()
	tl := m.Tiles[0]
	m.selectAndRaise(tl)
	paletteRowByID(t, m, "remove").run(m)
	if !tl.Layout.OffMap || m.selected() != nil {
		t.Fatal("the remove row failed")
	}
	if m.visible(tl) || m.hitTest(5, 5).tile == tl {
		t.Fatal("off-map window still interactive")
	}
	paletteRowByID(t, m, "add:"+tl.ID).run(m)
	if tl.Layout.OffMap || m.selected() != tl {
		t.Fatal("one add action failed")
	}
}
func TestPlacementUsesSessionActivityAndFallsBackOnAmbiguity(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	parent := m.Tiles[1]
	h.must(t, "select-window", "-t", h.c.Session+":"+parent.ID)
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	child := h.must(t, "new-window", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "child", "sleep 10000")
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	got := m.tileByID(child)
	wantX := parent.Layout.Geometry.Position.X + parent.Layout.Geometry.Reference.Width + 4
	if got == nil || got.Layout.Geometry.Position.X != wantX || got.NewSpot {
		t.Fatalf("child not right of detected parent: %+v", got)
	}
	// Detached creation preserves the session's active window.
	detached := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "detached", "sleep 10000")
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	if got := m.tileByID(detached); got.Layout.Geometry.Position.X != m.tileByID(child).Layout.Geometry.Position.X+m.tileSize.Width+4 {
		t.Fatal("detached active-parent inference failed")
	}
	m.placement = "free"
	free := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "free", "sleep 10000")
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	if got := m.tileByID(free); !got.NewSpot || m.overlaps(got) || !strings.Contains(got.displayName(), "new") {
		t.Fatal("free spot not marked or overlapping")
	}
	m.placement = "right"
	first := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "batch-one", "sleep 10000")
	second := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "batch-two", "sleep 10000")
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	if !m.tileByID(first).NewSpot || !m.tileByID(second).NewSpot {
		t.Fatal("ambiguous batch claimed a parent")
	}
	// Input keys remain the existing mouse-first contract.
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	syncReview(t, m, now)
}

func TestMembershipRemovalLeavesWindowsAlone(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	if e := m.reconcile(); e != nil {
		t.Fatal(e)
	}
	tl := m.Tiles[1]
	native := rawSize(t, h, tl.ID)
	m.selectAndRaise(tl)
	syncReview(t, m, now)
	m.setMapped(tl.ID, false)
	syncReview(t, m, now)
	if m.selected() != nil {
		t.Fatal("removed card stayed selected")
	}
	if got := rawSize(t, h, tl.ID); got != native {
		t.Fatalf("removed size %s, was %s", got, native)
	}
	if got := h.identity(); got != h.identities {
		t.Fatal("pane membership or PIDs changed")
	}
	// The map may contain no windows; Fit and the palette must still add one back.
	for _, tile := range m.Tiles {
		m.setMapped(tile.ID, false)
	}
	m.fitAll()
	syncReview(t, m, now)
	if len(m.mappedTiles()) != 0 {
		t.Fatal("all-off-map not empty")
	}
	paletteRowByID(t, m, "add:"+tl.ID).run(m)
	syncReview(t, m, now)
	if tl.Layout.OffMap {
		t.Fatal("could not add back to empty map")
	}
	if got := rawSize(t, h, tl.ID); got != native {
		t.Fatalf("size %s after adding back, was %s", got, native)
	}
}
