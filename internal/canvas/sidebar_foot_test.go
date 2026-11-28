package canvas

import (
	"strings"
	"testing"
)

func footModel() (*Model, *Tile) {
	m, _ := sideModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8}, [4]int{80, 0, 30, 8})
	m.Tiles[0].Name, m.Tiles[1].Name, m.Tiles[2].Name = "alpha", "beta", "scratch"
	off := m.Tiles[2]
	off.Layout.OffMap = true
	m.markAll()
	return m, off
}

func sideText(m *Model) string {
	var out []string
	for _, l := range lines(m) {
		out = append(out, side(l))
	}
	return strings.Join(out, "\n")
}

// The windows off the map fold into one line at the sidebar's foot; the list above does not
// carry them. Clicking the line unfolds it, and clicking a name brings that window back.
func TestSidebarFootHoldsTheWindowsOffTheMap(t *testing.T) {
	m, off := footModel()
	text := sideText(m)
	if !strings.Contains(text, "▸ Off the map (1)") || strings.Contains(text, "scratch") {
		t.Fatalf("a folded foot shows the heading only:\n%s", text)
	}
	f := m.sidebarFoot()
	if f.h != 1 || f.y != m.Height-1 {
		t.Fatalf("foot %+v, want one line at the bottom", f)
	}
	lclick(m, 3, f.y)
	text = sideText(m)
	if !strings.Contains(text, "▾ Off the map (1)") || !strings.Contains(text, "scratch") {
		t.Fatalf("clicking the heading did not unfold it:\n%s", text)
	}
	f = m.sidebarFoot()
	lclick(m, 4, f.y+1)
	if off.Layout.OffMap || m.selected() != off {
		t.Fatalf("clicking the name: off-map %v, selected %v", off.Layout.OffMap, tid(m.selected()))
	}
	if text = sideText(m); strings.Contains(text, "Off the map") {
		t.Fatalf("the heading stays with nothing off the map:\n%s", text)
	}
}

// The foot takes lines the list would have had, and a click on it is never a click on a row.
func TestSidebarFootTakesItsLinesFromTheList(t *testing.T) {
	m, _ := footModel()
	m.Height = 12
	m.markAll()
	m.compose()
	f := m.sidebarFoot()
	if f.h != 1 {
		t.Fatalf("foot %+v, want its one folded line", f)
	}
	// With more windows than lines, rows fold to one line and show what the foot leaves.
	if lines, visible := m.sidebarShape(30); lines != 1 || visible != m.Height-1-f.h {
		t.Fatalf("30 rows show %d at %d lines each; the list has %d lines above the foot", visible, lines, m.Height-1-f.h)
	}
	m.sidebar.offOpen = true
	f = m.sidebarFoot()
	if f.h < 2 {
		t.Fatalf("an unfolded foot takes %d lines", f.h)
	}
	if _, visible := m.sidebarShape(30); visible != m.Height-1-f.h {
		t.Fatalf("unfolded: 30 rows show %d, want %d", visible, m.Height-1-f.h)
	}
	m.compose()
	if m.rowAt(2, f.y) != nil || m.rowAt(2, f.y+f.h-1) != nil {
		t.Fatal("a click on the foot reached a list row")
	}
}

// The layout's warning shows at the foot, in the sidebar the ≡ menu's list moved to.
func TestSidebarFootCarriesTheLayoutNotice(t *testing.T) {
	m, _ := footModel()
	m.Tiles[2].Layout.OffMap = false
	m.layout = &layoutStore{saveWarning: "Layout not saved: disk full or some such long reason here"}
	text := sideText(m)
	if !strings.Contains(text, "Layout not saved:") || strings.Contains(text, "Off the map") {
		t.Fatalf("the notice does not show at the foot:\n%s", text)
	}
	f := m.sidebarFoot()
	if len(f.notice) < 2 || len(f.notice) > footNoticeLines {
		t.Fatalf("notice lines %v, want it wrapped to 2 or 3", f.notice)
	}
	m.layout = nil
	if f := m.sidebarFoot(); f.h != 0 {
		t.Fatalf("a foot with nothing to say takes %d lines", f.h)
	}
}

// With more windows off the map than the foot has lines for, the rest are named as such.
func TestSidebarFootNamesWhatItCannotShow(t *testing.T) {
	m, _ := footModel()
	m.Height = 12
	for i := 0; i < 20; i++ {
		m.Tiles = append(m.Tiles, &Tile{ID: "@x" + string(rune('a'+i)), Name: "gone", WindowIndex: 10 + i, Layout: TileLayout{OffMap: true, Geometry: Geometry{Reference: Size{20, 6}}}})
	}
	m.sidebar.offOpen = true
	text := sideText(m)
	if !strings.Contains(text, "more: palette") {
		t.Fatalf("the foot does not say some names are not shown:\n%s", text)
	}
	if f := m.sidebarFoot(); m.Height-1-f.h < 2 {
		t.Fatalf("the foot left the list %d lines", m.Height-1-f.h)
	}
}
