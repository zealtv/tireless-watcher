package canvas

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// window-tree (2026-11-26): a window declares its parent with @tw-parent; with none, the
// root of its @tw-origin chain is its parent. One tree, built once a read, serves the
// sidebar, watching and title shortening.

// treeSpec is one window of a test tree: its ID, @tw-parent and @tw-origin.
type treeSpec struct{ id, parent, origin string }

// treeModel is a model of windows @1.. in the specs' order (window index 1, 2, ...).
func treeModel(specs ...treeSpec) *Model {
	m := &Model{Width: 100, Height: 30, Dirty: true, Selected: -1}
	m.clock = func() time.Time { return t0 }
	for i, s := range specs {
		t := &Tile{ID: s.id, Name: "w" + strings.TrimPrefix(s.id, "@"), WindowIndex: i + 1, parent: s.parent, origin: s.origin,
			Layout: TileLayout{Geometry: Geometry{Point{i * 22, 0}, Size{20, 6}}}}
		t.observe(Signals{Known: true, Output: t0.Unix()}, t0)
		m.Tiles = append(m.Tiles, t)
	}
	m.refreshStatuses()
	return m
}

// parents reads the tree as "@2>@1 @3>@1" (child>parent), top-level windows left out.
func parents(m *Model) string {
	var out []string
	for _, t := range m.Tiles {
		if p := m.family().parentOf(t); p != nil {
			out = append(out, t.ID+">"+p.ID)
		}
	}
	return strings.Join(out, " ")
}

// A declared parent nests a window; one parent a window, depth to any level.
func TestTreeFollowsDeclaredParents(t *testing.T) {
	m := treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", "@1", ""}, treeSpec{"@3", "@2", ""}, treeSpec{"@4", "@1", ""}, treeSpec{"@5", "", ""})
	if got, want := parents(m), "@2>@1 @3>@2 @4>@1"; got != want {
		t.Fatalf("tree %q, want %q", got, want)
	}
	f := m.family()
	if got := ids(f.descendants(m.Tiles[0])); got != "@2 @3 @4" {
		t.Errorf("descendants of @1: %q, want depth first by index", got)
	}
	if got := ids(f.ancestors(m.Tiles[2])); got != "@2 @1" {
		t.Errorf("ancestors of @3: %q", got)
	}
	if got := ids(f.tops); got != "@1 @5" {
		t.Errorf("top level: %q", got)
	}
}

func ids(ts []*Tile) string {
	var s []string
	for _, t := range ts {
		s = append(s, t.ID)
	}
	return strings.Join(s, " ")
}

// Siblings list by window index, whatever order the windows were read in.
func TestTreeSiblingsFollowWindowIndex(t *testing.T) {
	m := treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", "@1", ""}, treeSpec{"@3", "@1", ""}, treeSpec{"@4", "@1", ""})
	m.Tiles[1].WindowIndex, m.Tiles[2].WindowIndex, m.Tiles[3].WindowIndex = 9, 2, 5
	m.refreshStatuses()
	if got := ids(m.family().children(m.Tiles[0])); got != "@3 @4 @2" {
		t.Errorf("children %q, want by window index (2, 5, 9)", got)
	}
}

// With no @tw-parent, a window belongs to the root of its @tw-origin chain: ai-kit's row,
// each window tagged with the one before it, nests under the orchestrator.
func TestTreeFallsBackToTheOriginChainRoot(t *testing.T) {
	m := treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", "", "@1"}, treeSpec{"@3", "", "@2"}, treeSpec{"@4", "", "@3"})
	if got, want := parents(m), "@2>@1 @3>@1 @4>@1"; got != want {
		t.Errorf("tree %q, want every row window under the root %q", got, want)
	}
}

// The origin chain stops at a window that declares its parent: it heads its own row. A
// C-made window carries @tw-parent, so a window tagged @tw-origin with it (an
// orchestrator's first row window) belongs to it, not to the window above it.
func TestTreeOriginChainStopsAtADeclaredParent(t *testing.T) {
	m := treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", "@1", "@1"}, treeSpec{"@3", "", "@2"}, treeSpec{"@4", "", "@3"})
	if got, want := parents(m), "@2>@1 @3>@2 @4>@2"; got != want {
		t.Errorf("tree %q, want %q", got, want)
	}
}

// A declared parent beats the origin chain.
func TestTreeDeclaredParentBeatsTheOriginChain(t *testing.T) {
	m := treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", "", ""}, treeSpec{"@3", "@2", "@1"})
	if got, want := parents(m), "@3>@2"; got != want {
		t.Errorf("tree %q, want %q", got, want)
	}
}

// A parent that is gone, off the map, not a window ID, the window itself or empty falls
// back to the origin root, else to the top level. Each case is one window.
func TestTreeUnusableParentFallsBack(t *testing.T) {
	for _, tc := range []struct{ name, parent, want string }{
		{"gone", "@99", "@2>@1"},
		{"not an ID", "garbage", "@2>@1"},
		{"a pane ID", "%1", "@2>@1"},
		{"itself", "@2", "@2>@1"},
		{"blank", "  ", "@2>@1"},
		{"hostile", "\x1b[31m@1", "@2>@1"},
		{"off the map", "@3", "@2>@1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", tc.parent, "@1"}, treeSpec{"@3", "", ""})
			m.Tiles[2].Layout.OffMap = true
			m.refreshStatuses()
			if got := parents(m); got != tc.want {
				t.Errorf("tree %q, want %q", got, tc.want)
			}
			// With no origin to fall back on, the window is top-level.
			m.Tiles[1].origin = ""
			m.refreshStatuses()
			if got := parents(m); got != "" {
				t.Errorf("no origin: tree %q, want every window top-level", got)
			}
		})
	}
}

// A padded parent ID still names its window, as @tw-origin's does.
func TestTreeTrimsTheParentID(t *testing.T) {
	m := treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", " @1 ", ""})
	if got := parents(m); got != "@2>@1" {
		t.Errorf("tree %q", got)
	}
}

// Loops never hang or recurse without bound. A declared loop falls back to the origin
// roots, else to the top level; a loop through an origin chain falls to the top level;
// a window whose chain leads into a loop is not part of it.
func TestTreeBreaksLoops(t *testing.T) {
	for _, tc := range []struct {
		name  string
		specs []treeSpec
		want  string
	}{
		{"two declared parents of each other",
			[]treeSpec{{"@1", "@2", ""}, {"@2", "@1", ""}}, ""},
		{"three declared in a ring",
			[]treeSpec{{"@1", "@2", ""}, {"@2", "@3", ""}, {"@3", "@1", ""}}, ""},
		{"a declared loop falls back to origin roots",
			[]treeSpec{{"@1", "", ""}, {"@2", "@3", "@1"}, {"@3", "@2", "@1"}}, "@2>@1 @3>@1"},
		{"an origin loop has no root",
			[]treeSpec{{"@1", "", "@2"}, {"@2", "", "@1"}}, ""},
		{"an origin chain into a loop",
			[]treeSpec{{"@1", "", "@2"}, {"@2", "", "@1"}, {"@3", "", "@1"}}, ""},
		{"a window under a declared loop keeps its parent",
			[]treeSpec{{"@1", "@2", ""}, {"@2", "@1", ""}, {"@3", "@1", ""}}, "@3>@1"},
		{"a declared parent whose origin chain leads back keeps what was declared",
			[]treeSpec{{"@1", "@2", ""}, {"@2", "", "@1"}}, "@1>@2"},
		{"self origin",
			[]treeSpec{{"@1", "", "@1"}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			done := make(chan *Model)
			go func() { done <- treeModel(tc.specs...) }()
			select {
			case m := <-done:
				if got := parents(m); got != tc.want {
					t.Errorf("tree %q, want %q", got, tc.want)
				}
				for _, tl := range m.Tiles { // and nothing walks forever afterwards
					m.family().ancestors(tl)
					m.family().descendants(tl)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("building the tree hung")
			}
		})
	}
}

// A chain of many windows is walked to its root, however long (bounded by the windows).
func TestTreeWalksALongOriginChain(t *testing.T) {
	var specs []treeSpec
	specs = append(specs, treeSpec{"@1", "", ""})
	for i := 2; i <= 60; i++ {
		specs = append(specs, treeSpec{fmt.Sprintf("@%d", i), "", fmt.Sprintf("@%d", i-1)})
	}
	m := treeModel(specs...)
	for _, tl := range m.Tiles[1:] {
		if p := m.family().parentOf(tl); p == nil || p.ID != "@1" {
			t.Fatalf("%s under %v, want @1", tl.ID, p)
		}
	}
}

// M2's probe (review-as-is, 2026-11-25): @1 is a bare done, @2 (origin @1) a bare done,
// @3 (origin @2) works. The row's root reads watching, not done, and the finished
// worker does not (it has nothing under it).
func TestWatchingReadsTheWholeOriginChain(t *testing.T) {
	m := treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", "", "@1"}, treeSpec{"@3", "", "@2"})
	m.Tiles[0].observe(hookSig(KindDone, ""), t0)
	m.Tiles[1].observe(hookSig(KindDone, ""), t0)
	m.Tiles[2].observe(hookSig(KindWork, ""), t0)
	m.refreshStatuses()
	if got := m.Tiles[0].Status.Top(); got != KindWatching {
		t.Errorf("the row's root reads %v, want watching", got)
	}
	if got := m.Tiles[1].Status.Top(); got != KindDone {
		t.Errorf("a finished worker reads %v, want done", got)
	}
	m.Tiles[2].observe(hookSig(KindDone, ""), t0)
	m.refreshStatuses()
	if got := m.Tiles[0].Status.Top(); got != KindDone {
		t.Errorf("the row finished: its root reads %v, want done", got)
	}
}

// A coordinator over orchestrators over workers: the coordinator watches while any
// window below it works, however deep, and an orchestrator watches for its own row.
func TestWatchingReadsEveryLevelOfADeclaredTree(t *testing.T) {
	m := treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", "@1", ""}, treeSpec{"@3", "@2", ""}, treeSpec{"@4", "@1", ""})
	for _, i := range []int{0, 1, 3} {
		m.Tiles[i].observe(hookSig(KindDone, ""), t0)
	}
	m.Tiles[2].observe(hookSig(KindWork, ""), t0)
	m.refreshStatuses()
	for i, want := range []Kind{KindWatching, KindWatching, KindWork, KindDone} {
		if got := m.Tiles[i].Status.Top(); got != want {
			t.Errorf("@%d reads %v, want %v", i+1, got, want)
		}
	}
}

// A window that is off the map does not hold its parent watching (as before).
func TestWatchingIgnoresWorkOffTheMap(t *testing.T) {
	m := treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", "@1", ""})
	m.Tiles[0].observe(hookSig(KindDone, ""), t0)
	m.Tiles[1].observe(hookSig(KindWork, ""), t0)
	m.Tiles[1].Layout.OffMap = true
	m.refreshStatuses()
	if got := m.Tiles[0].Status.Top(); got != KindDone {
		t.Errorf("reads %v, want done", got)
	}
}

// A card's title shortens against its parent in the tree: the root of its origin chain,
// not the window before it.
func TestTitleShortensAgainstTheParent(t *testing.T) {
	origin, _ := cardFixture()
	origin.ID, origin.Name = "@1", "workbench-dev"
	mid := &Tile{ID: "@8", Name: "workbench-dev reviewer", origin: "@1", Panes: origin.Panes, Win: origin.Win}
	last := &Tile{ID: "@9", Name: "workbench-dev reviewer moot-archive-dm-presence-with-a-very-long-suffix", origin: "@8", Panes: origin.Panes, Win: origin.Win}
	m := cardModel(140, 24, origin, mid, last)
	m.refreshStatuses()
	m.syncOrigins()
	if last.originName != "workbench-dev" {
		t.Fatalf("the last row window shortens against %q, want its root workbench-dev", last.originName)
	}
	if got := last.titleText("", 45); !strings.HasPrefix(got, "@9 reviewer moot") {
		t.Errorf("title %q, want the root's name dropped", got)
	}
	// Declared, the parent is the declared one.
	last.parent = "@8"
	m.refreshStatuses()
	m.syncOrigins()
	if last.originName != "workbench-dev reviewer" {
		t.Fatalf("shortens against %q, want its declared parent", last.originName)
	}
	if got := last.titleText("", 45); !strings.HasPrefix(got, "@9 moot-archive") {
		t.Errorf("title %q, want the parent's name dropped", got)
	}
}

// On a real server: @tw-parent read from tmux nests a window, and changing it later
// redraws the sidebar (the list is the tree, and a window far off the canvas shows in it).
func TestTreeFromTmuxOptions(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	m.sidebar.open = true
	syncReview(t, m, now)
	m.compose()
	a, b, c := h.windows[1], h.windows[2], h.windows[3]
	set := func(w, name, v string) { h.must(t, "set-option", "-wq", "-t", w, name, v) }
	names := func() string {
		m.compose()
		var s []string
		for _, r := range m.sidebarRows() {
			s = append(s, fmt.Sprint(r.depth, ":", r.tile.ID))
		}
		return strings.Join(s, " ")
	}
	flat := names()
	if strings.Contains(flat, "1:") {
		t.Fatalf("a flat session already nests: %s", flat)
	}
	set(b, "@tw-parent", a)
	set(c, "@tw-origin", b) // no declared parent: the origin chain's root (b) is its parent
	syncReview(t, m, now)
	if !m.Dirty && !strings.Contains(names(), "1:"+b) {
		t.Fatal("the model neither redrew nor nested")
	}
	got := names()
	for _, want := range []string{"0:" + a, "1:" + b, "2:" + c} {
		if !strings.Contains(got, want) {
			t.Errorf("rows %q lack %q", got, want)
		}
	}
	if p := m.family().parentOf(m.tileByID(c)); p == nil || p.ID != b {
		t.Errorf("c under %v, want its chain's root %s", p, b)
	}
	// Moving the parent redraws the sidebar although no card on the canvas changed.
	m.Dirty = false
	set(b, "@tw-parent", c)
	set(c, "@tw-origin", "")
	syncReview(t, m, now)
	if !m.Dirty {
		t.Error("a changed @tw-parent left the model clean: the sidebar would show the old tree")
	}
	if p := m.family().parentOf(m.tileByID(b)); p == nil || p.ID != c {
		t.Errorf("rows %q after b moved under c", names())
	}
	// A parent that names a window that is gone falls back to the top level.
	set(b, "@tw-parent", "@999")
	syncReview(t, m, now)
	if p := m.family().parentOf(m.tileByID(b)); p != nil {
		t.Errorf("b under %s, want top-level for a parent that is gone", p.ID)
	}
}
