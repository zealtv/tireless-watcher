package canvas

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// step-in-sidebar-order (Bob, 2026-11-27: "n and p short step through windows in the order
// they are in the side bar"): n, p, Tab and Shift+Tab step through the window tree, depth
// first with siblings by window index, whether the sidebar shows or not.

// stepModel is six windows A–F (window indexes 1–6) with C and E under A and D under B, so
// the tree reads A C E B D F, while the cards lie in reading order F A B C D E (left to
// right along one row, F first): window index order and reading order both differ from it.
func stepModel() *Model {
	m, _ := keyModel(
		[4]int{40, 0, 30, 8}, [4]int{80, 0, 30, 8}, [4]int{120, 0, 30, 8},
		[4]int{160, 0, 30, 8}, [4]int{200, 0, 30, 8}, [4]int{0, 0, 30, 8})
	m.named("C").parent, m.named("E").parent, m.named("D").parent = "@1", "@1", "@2"
	m.markAll()
	m.compose()
	return m
}

func stepNames(m *Model, key string, n int) string {
	var got []string
	for range n {
		pressKey(m, key)
		got = append(got, selName(m))
	}
	return strings.Join(got, " ")
}

// With the sidebar closed or open, n and Tab walk the tree and wrap; p and Shift+Tab walk it
// back. Reading order (F A B C D E) and window index order (A B C D E F) both fail this.
func TestStepsFollowTheSidebarsTreeOrder(t *testing.T) {
	for _, open := range []bool{false, true} {
		for _, keys := range [][2]string{{"n", "p"}, {"tab", "shift+tab"}} {
			m := stepModel()
			m.sidebar.open = open
			m.markAll()
			m.compose()
			if got := stepNames(m, keys[0], 7); got != "A C E B D F A" {
				t.Errorf("sidebar open %v, %s: %q, want A C E B D F A", open, keys[0], got)
			}
			m = stepModel()
			m.sidebar.open = open
			m.markAll()
			m.compose()
			if got := stepNames(m, keys[1], 7); got != "F D B E C A F" {
				t.Errorf("sidebar open %v, %s: %q, want F D B E C A F", open, keys[1], got)
			}
		}
	}
}

// The steps and the sidebar's rows are one order: the rows the sidebar draws are the windows
// the keys visit, so a step lands on the next row down.
func TestStepsVisitTheRowsInTheirOrder(t *testing.T) {
	m := stepModel()
	m.sidebar.open = true
	m.markAll()
	m.compose()
	var rows []string
	for _, r := range m.sidebarRows() {
		rows = append(rows, r.tile.Name)
	}
	if got := stepNames(m, "n", len(rows)); got != strings.Join(rows, " ") {
		t.Fatalf("n visited %q, the sidebar's rows are %q", got, strings.Join(rows, " "))
	}
}

// With the sidebar showing, a family folded away has no rows, so the steps pass over its
// windows; the folded parent's own row is still a stop. Closed, the folds are out of sight
// and every window is a stop.
func TestStepsPassOverAFoldedFamilyWhileTheSidebarShows(t *testing.T) {
	m := stepModel()
	m.sidebar.open = true
	m.sidebar.folded = map[string]bool{"@1": true} // A's family: C and E
	m.markAll()
	m.compose()
	if got := stepNames(m, "n", 5); got != "A B D F A" {
		t.Errorf("open and folded, n: %q, want A B D F A", got)
	}
	if got := stepNames(m, "p", 4); got != "F D B A" {
		t.Errorf("open and folded, p: %q, want F D B A", got)
	}
	m.sidebar.open = false
	m.markAll()
	m.compose()
	m.deselect()
	if got := stepNames(m, "n", 3); got != "A C E" {
		t.Errorf("closed, a fold kept: n %q, want A C E (the fold is out of sight)", got)
	}
}

// A window selected inside a folded family (a click on its card, say) steps on from where it
// stands in the tree, not from the start of the list.
func TestStepFromAWindowInAFoldedFamily(t *testing.T) {
	m := stepModel()
	m.sidebar.open = true
	m.pick(m.named("C"))
	m.sidebar.folded = map[string]bool{"@1": true} // folded after the frame that would unfold it
	m.cycleSelection(1)
	if got := selName(m); got != "B" {
		t.Errorf("n from C inside folded A: %q, want B", got)
	}
	m.pick(m.named("E"))
	m.sidebar.folded = map[string]bool{"@1": true}
	m.cycleSelection(-1)
	if got := selName(m); got != "A" {
		t.Errorf("p from E inside folded A: %q, want A", got)
	}
}

// With nothing selected, forward starts at the first window of the tree and back at the last.
func TestStepWithNothingSelectedStartsAtTheEnds(t *testing.T) {
	m := stepModel()
	pressKey(m, "n")
	if selName(m) != "A" {
		t.Errorf("n with nothing selected: %q, want A", selName(m))
	}
	m.deselect()
	pressKey(m, "p")
	if selName(m) != "F" {
		t.Errorf("p with nothing selected: %q, want F", selName(m))
	}
}

// A sidebar that is open but folded away by a narrow terminal (under 80 columns) shows no
// rows, so its folds are out of sight like a closed one's: every window is a stop (review L5).
func TestStepsTreatANarrowTerminalsSidebarAsClosed(t *testing.T) {
	m := stepModel()
	m.sidebar.open = true
	m.sidebar.folded = map[string]bool{"@1": true}
	m.Update(tea.WindowSizeMsg{Width: sidebarMinTerminal - 1, Height: 30})
	if m.sidebarWidth() != 0 || !m.sidebar.open {
		t.Fatalf("setup: width %d, open %v", m.sidebarWidth(), m.sidebar.open)
	}
	if got := stepNames(m, "n", 3); got != "A C E" {
		t.Errorf("open on a %d-column terminal, a fold kept: n %q, want A C E", sidebarMinTerminal-1, got)
	}
}
