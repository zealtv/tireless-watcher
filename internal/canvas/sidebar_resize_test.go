package canvas

import (
	"os"
	"path/filepath"
	"testing"
)

// sidebar-resize (2026-11-28): a press on the divider column and a drag sets the sidebar's
// width live, within 16–60 and leaving the canvas half the terminal; the release saves it.

func resizeModel(t *testing.T) (*Model, string) {
	t.Helper()
	dir := t.TempDir()
	m := treeSide()
	m.Width = 140
	m.layout, _ = loadLayout(dir)
	m.markAll()
	m.compose()
	return m, dir
}

func savedWidth(dir string) int {
	s, _ := loadLayout(dir)
	return s.sidebar.Width
}

func TestDividerDragSetsTheWidthLiveAndSavesOnRelease(t *testing.T) {
	m, dir := resizeModel(t)
	div := sidebarDefaultWidth - 1
	press(m, div, 5)
	motion(m, 34, 5)
	if got := m.sidebarWidth(); got != 35 {
		t.Fatalf("width after motion = %d, want 35", got)
	}
	motion(m, 39, 6)
	if got := m.sidebarWidth(); got != 40 {
		t.Fatalf("width after second motion = %d, want 40", got)
	}
	if w := savedWidth(dir); w == 40 || w == 35 {
		t.Errorf("saved %d during the drag; it saves on release", w)
	}
	release(m, 39, 6)
	if w := savedWidth(dir); w != 40 {
		t.Errorf("saved width = %d after release, want 40", w)
	}
	if m.sbResize.on {
		t.Error("still resizing after release")
	}
}

func TestDividerDragClampsAtBothEnds(t *testing.T) {
	m, _ := resizeModel(t)
	press(m, sidebarDefaultWidth-1, 5)
	motion(m, 0, 5)
	if got := m.sidebarWidth(); got != sidebarMinWidth {
		t.Errorf("dragged far left: width %d, want %d", got, sidebarMinWidth)
	}
	motion(m, 100, 5)
	if got := m.sidebarWidth(); got != sidebarMaxWidth {
		t.Errorf("dragged far right: width %d, want %d", got, sidebarMaxWidth)
	}
	release(m, 100, 5)
}

func TestDividerDragLeavesTheCanvasHalfTheTerminal(t *testing.T) {
	m, _ := resizeModel(t)
	m.Width = 90
	m.markAll()
	m.compose()
	press(m, m.sidebarWidth()-1, 5)
	motion(m, 80, 5)
	if got := m.sidebarWidth(); got != 45 {
		t.Errorf("width on 90 columns = %d, want 45", got)
	}
	release(m, 80, 5)
}

// The press on the divider does nothing else: no selection, no row drag, no pan.
func TestDividerPressIsNotARowOrAPan(t *testing.T) {
	m, dir := resizeModel(t)
	sel, view, tree0 := m.selected(), m.Viewport, parents(m)
	press(m, sidebarDefaultWidth-1, 1) // the divider beside the first row
	if m.rowDrag.tile != nil || m.control.key != "" || m.drag.kind != dragNone {
		t.Fatalf("press armed something: rowDrag=%v control=%q drag=%v", m.rowDrag.tile, m.control.key, m.drag.kind)
	}
	motion(m, 32, 7) // would be over another row
	release(m, 32, 7)
	if m.selected() != sel {
		t.Error("the selection changed")
	}
	if got := parents(m); got != tree0 {
		t.Errorf("tree changed: %s", got)
	}
	if m.Viewport.Position.Y != view.Position.Y {
		t.Error("the canvas panned")
	}
	if w := savedWidth(dir); w != 33 {
		t.Errorf("saved %d, want 33", w)
	}
}

// A press that never gets its release ends the drag on the next press, with the width saved.
func TestDividerDragRecoversFromALostRelease(t *testing.T) {
	m, dir := resizeModel(t)
	press(m, sidebarDefaultWidth-1, 5)
	motion(m, 36, 5)
	press(m, 100, 10)
	if m.sbResize.on {
		t.Error("resize stayed open past the next press")
	}
	if w := savedWidth(dir); w != 37 {
		t.Errorf("saved %d, want 37", w)
	}
}

// The width comes back after a reload.
func TestSidebarWidthSurvivesAReload(t *testing.T) {
	m, dir := resizeModel(t)
	press(m, sidebarDefaultWidth-1, 5)
	motion(m, 44, 5)
	release(m, 44, 5)
	n := treeSide()
	n.layout, _ = loadLayout(dir)
	n.applyLayout()
	if got := n.sidebarSetWidth(); got != 45 {
		t.Errorf("reloaded width = %d, want 45", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "layout.json")); err != nil {
		t.Error(err)
	}
}

// A width saved on a wide terminal is held to half of a narrower one, and comes back whole
// on a wide one again (batch 1 review, 2026-11-28).
func TestSavedWidthIsHeldToHalfANarrowerTerminal(t *testing.T) {
	m, _ := resizeModel(t)
	m.sidebar.width = 60
	m.Width = 90
	if got := m.sidebarWidth(); got != 45 {
		t.Errorf("width 60 on 90 columns = %d, want 45", got)
	}
	m.Width = 140
	if got := m.sidebarWidth(); got != 60 {
		t.Errorf("width 60 on 140 columns = %d, want 60", got)
	}
}
