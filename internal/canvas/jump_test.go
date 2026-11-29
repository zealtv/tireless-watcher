package canvas

import (
	"strings"
	"testing"
)

// The jump keys b, a and u (jump-keys, Bob, 2026-11-28: "add those keys b a and u").

// sixModel is six windows A–F in one row, so reading order is A B C D E F, and window index
// is the same.
func sixModel() *Model {
	m, _ := keyModel(
		[4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8}, [4]int{80, 0, 30, 8},
		[4]int{120, 0, 30, 8}, [4]int{160, 0, 30, 8}, [4]int{200, 0, 30, 8})
	return m
}

// givenState gives a window a state, as a read of tmux would leave it.
func givenState(m *Model, name string, sig Signals) {
	sig.Known, sig.Output = true, 1000
	t := m.named(name)
	t.Sig = sig
	t.Seen.Output = 1000
	m.refreshStatuses()
}

func filledName(m *Model) string {
	if t := m.filledTile(); t != nil {
		return t.Name
	}
	return ""
}

func selectedNames(m *Model, key string, n int) string {
	var got []string
	for range n {
		pressKey(m, key)
		got = append(got, selName(m))
	}
	return strings.Join(got, " ")
}

// b goes back to the window selected before, and again to the one before that, so two windows
// flip. The selection came by key, by a click and by the sidebar, and b remembers all of them.
func TestBGoesBackAndFlipsBetweenTwo(t *testing.T) {
	m := sixModel()
	pressKey(m, "b")
	if selName(m) != "" {
		t.Fatalf("b with nothing earlier selected %q", selName(m))
	}
	pressKey(m, "2")
	pressKey(m, "b")
	if selName(m) != "B" {
		t.Fatalf("b with no earlier window moved the selection to %q", selName(m))
	}
	pressKey(m, "5") // B then E
	if got := selectedNames(m, "b", 4); got != "B E B E" {
		t.Fatalf("b flipped %q, want B E B E", got)
	}
}

func TestBRemembersASelectionWhateverMadeIt(t *testing.T) {
	m := sixModel()
	pressKey(m, "1")
	m.selectAndRaise(m.named("D")) // the one place a click, the sidebar, the palette and a menu select
	pressKey(m, "b")
	if selName(m) != "A" {
		t.Fatalf("b after a selection by selectAndRaise went to %q, want A", selName(m))
	}
	m = sixModel()
	pressKey(m, "1")
	m.reveal(m.named("E"))
	x, y := m.titleCell(m.named("E"))
	press(m, x, y) // a click on a card's title bar
	release(m, x, y)
	if selName(m) != "E" {
		t.Fatalf("the click selected %q, want E", selName(m))
	}
	pressKey(m, "b")
	if selName(m) != "A" {
		t.Fatalf("b after a click went to %q, want A", selName(m))
	}
}

// Esc leaves no window selected, and b brings it back.
func TestBComesBackAfterEscape(t *testing.T) {
	m := sixModel()
	pressKey(m, "3")
	pressKey(m, "esc")
	if selName(m) != "" {
		t.Fatalf("esc left %q selected", selName(m))
	}
	pressKey(m, "b")
	if selName(m) != "C" {
		t.Fatalf("b after esc selected %q, want C", selName(m))
	}
}

// A window that left the map is skipped: b goes to the one selected before it.
func TestBSkipsAWindowThatIsGone(t *testing.T) {
	m := sixModel()
	for _, k := range []string{"1", "2", "3"} {
		pressKey(m, k)
	}
	m.setMapped(m.named("B").ID, false)
	pressKey(m, "b")
	if selName(m) != "A" {
		t.Fatalf("b went to %q, want A (B left the map)", selName(m))
	}
	m.Tiles = m.Tiles[1:] // and A is gone from tmux altogether
	m.Selected = -1
	pressKey(m, "3")
	pressKey(m, "b") // C was selected, then nothing earlier is left: only gone windows
	if selName(m) != "C" {
		t.Fatalf("b with only gone windows earlier moved to %q", selName(m))
	}
}

// In Fill the key fills the new card, as the other selection keys do.
func TestBFollowsFill(t *testing.T) {
	m := sixModel()
	pressKey(m, "1")
	pressKey(m, "4")
	pressKey(m, "space")
	if filledName(m) != "D" {
		t.Fatalf("Fill did not take D")
	}
	pressKey(m, "b")
	if selName(m) != "A" || filledName(m) != "A" {
		t.Fatalf("after b: selected %q, filled %q; want A filled", selName(m), filledName(m))
	}
}

// a visits the windows needing attention: wait, fail, bell, then done; each rank in reading
// order; round again. A window in the same state as the selection goes after it.
func TestAGoesThroughTheWindowsNeedingAttention(t *testing.T) {
	m := sixModel()
	givenState(m, "A", Signals{Hook: KindDone})
	givenState(m, "B", Signals{BellFlag: true})
	givenState(m, "C", Signals{Hook: KindWait})
	givenState(m, "D", Signals{Hook: KindFail})
	givenState(m, "E", Signals{Hook: KindWait})
	// F says nothing. A bell is acknowledged once its window is selected, so the walk goes on
	// from B to A and does not start round again.
	if got := selectedNames(m, "a", 7); got != "C E D B A C E" {
		t.Fatalf("a visited %q, want C E D B A C E", got)
	}
}

// From a window with no state of its own, a goes to the first of the ring; with an agent at
// a prompt counted as a wait.
func TestAFromAQuietWindowGoesToTheMostPressing(t *testing.T) {
	m := sixModel()
	givenState(m, "B", Signals{Hook: KindDone})
	m.named("E").Agents = map[string]AgentState{"%5": AgentWaiting}
	m.refreshStatuses()
	pressKey(m, "6") // F, no state
	pressKey(m, "a")
	if selName(m) != "E" {
		t.Fatalf("a went to %q, want E (an agent at a prompt waits)", selName(m))
	}
	if got := selectedNames(m, "a", 2); got != "B E" {
		t.Fatalf("a went on to %q, want B E", got)
	}
}

// With none, or with only the selection, a does nothing.
func TestADoesNothingWithNothingToVisit(t *testing.T) {
	m := sixModel()
	pressKey(m, "a")
	if selName(m) != "" {
		t.Fatalf("a with no attention window selected %q", selName(m))
	}
	pressKey(m, "2")
	givenState(m, "B", Signals{Hook: KindWait})
	pressKey(m, "a")
	if selName(m) != "B" {
		t.Fatalf("a with only the selection waiting went to %q", selName(m))
	}
	// A dead window needs nobody yet.
	givenState(m, "B", Signals{})
	givenState(m, "C", Signals{Dead: true, Hook: KindWait})
	pressKey(m, "a")
	if selName(m) != "B" {
		t.Fatalf("a went to %q with only a dead window waiting", selName(m))
	}
}

// A done that only watches its workers, and a window with no state, are not attention.
func TestAttentionRank(t *testing.T) {
	for _, c := range []struct {
		s    Status
		want int
	}{
		{Status{Hook: KindWait}, attnWait},
		{Status{Agent: KindAgentWait}, attnWait},
		{Status{Hook: KindFail}, attnFail},
		{Status{Bell: true}, attnBell},
		{Status{Bell: true, Hook: KindDone}, attnBell}, // a bell outranks done here
		{Status{Hook: KindDone}, attnDone},
		{Status{Agent: KindAgentDone}, attnDone},
		{Status{Hook: KindDone, Watching: true}, attnNone},
		{Status{Dead: true, Hook: KindWait}, attnNone},
		{Status{Hook: KindWork}, attnNone},
		{Status{Silent: true, Active: true}, attnNone},
	} {
		if got := attentionRank(c.s); got != c.want {
			t.Errorf("%+v ranks %d, want %d", c.s, got, c.want)
		}
	}
}

func TestAFollowsFill(t *testing.T) {
	m := sixModel()
	givenState(m, "E", Signals{Hook: KindWait})
	pressKey(m, "1")
	pressKey(m, "space")
	pressKey(m, "a")
	if selName(m) != "E" || filledName(m) != "E" {
		t.Fatalf("after a: selected %q, filled %q; want E filled", selName(m), filledName(m))
	}
}

// u selects the parent (@tw-parent); a top-level window has none, and nothing selected has
// nothing to go up from.
func TestUSelectsTheParent(t *testing.T) {
	m := stepModel() // C and E under A, D under B
	pressKey(m, "u")
	if selName(m) != "" {
		t.Fatalf("u with nothing selected selected %q", selName(m))
	}
	m.pick(m.named("D"))
	pressKey(m, "u")
	if selName(m) != "B" {
		t.Fatalf("u from D went to %q, want B", selName(m))
	}
	pressKey(m, "u")
	if selName(m) != "B" {
		t.Fatalf("u from a top-level window went to %q", selName(m))
	}
	// A grandchild goes up one level at a time.
	m.named("E").parent = "@3"
	m.refreshStatuses()
	m.pick(m.named("E"))
	if got := selectedNames(m, "u", 3); got != "C A A" {
		t.Fatalf("u from E went %q, want C A A", got)
	}
}

func TestUFollowsFill(t *testing.T) {
	m := stepModel()
	m.pick(m.named("D"))
	pressKey(m, "space")
	pressKey(m, "u")
	if filledName(m) != "B" {
		t.Fatalf("after u: filled %q, want B", filledName(m))
	}
}

// The three are rows of the action table, with keys b, a and u, so `?` and the reference list them.
func TestJumpKeysAreRowsOfTheTable(t *testing.T) {
	for key, id := range map[string]string{"b": "last", "a": "attention", "u": "parent"} {
		if a := actionForKey(key); a == nil || a.id != id {
			t.Errorf("key %q is %v, want %s", key, a, id)
		}
	}
	lines := strings.Join(keyTableLines(200, 100), "\n")
	for _, want := range []string{"back to the window selected before", "needing attention", "parent"} {
		if !strings.Contains(lines, want) {
			t.Errorf("the ? table lacks %q", want)
		}
	}
}
