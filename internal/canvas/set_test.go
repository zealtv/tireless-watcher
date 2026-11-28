package canvas

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/muesli/termenv"
)

// The selection set (set.go): Bob's four rules, 2026-11-26/27, with Option (Alt) as the
// modifier, as the probe showed it reaches the map from his Ghostty inside tmux.
//
// mouseModel's cards: A title (5,3) and body (5,5); B title (40,6) and body (45,10), clear
// of A; C title (65,3) and body (70,6).

func altEv(action tea.MouseAction, button tea.MouseButton, x, y int) tea.MouseMsg {
	e := ev(action, button, x, y)
	e.Alt = true
	return e
}
func altClick(m *Model, x, y int) {
	m.Update(altEv(tea.MouseActionPress, tea.MouseButtonLeft, x, y))
	m.Update(altEv(tea.MouseActionRelease, tea.MouseButtonLeft, x, y))
}

// setModel has A as the primary and B and C in the set.
func setModel(t *testing.T) (*Model, *Tile, *Tile, *Tile) {
	t.Helper()
	m, _ := mouseModel()
	a, b, c := m.Tiles[0], m.Tiles[1], m.Tiles[2]
	press(m, 5, 5)
	release(m, 5, 5)
	altClick(m, 45, 10)
	altClick(m, 70, 6)
	if m.selected() != a || !m.inSet(b) || !m.inSet(c) {
		t.Fatalf("setup: primary %v, B in set %v, C in set %v", tid(m.selected()), m.inSet(b), m.inSet(c))
	}
	return m, a, b, c
}

// Rule 1: Option + click adds a card to the set and the primary stays; on a member it
// takes it out again.
func TestOptionClickAddsAndRemovesSetMembers(t *testing.T) {
	m, _ := mouseModel()
	a, b, c := m.Tiles[0], m.Tiles[1], m.Tiles[2]
	press(m, 5, 5)
	release(m, 5, 5)
	m.selectQueued = ""
	altClick(m, 45, 10) // B's body
	if m.selected() != a || !m.inSet(b) || m.inSet(c) {
		t.Fatalf("Option + click on B: primary %v, B in set %v, C in set %v", tid(m.selected()), m.inSet(b), m.inSet(c))
	}
	if m.selectQueued != "" {
		t.Errorf("adding to the set told tmux to select %q", m.selectQueued)
	}
	altClick(m, 65, 3) // C's title bar
	if m.selected() != a || !m.inSet(b) || !m.inSet(c) {
		t.Fatalf("Option + click on C's title: primary %v, set %v", tid(m.selected()), m.setMembers())
	}
	altClick(m, 45, 10) // B again
	if m.selected() != a || m.inSet(b) || !m.inSet(c) {
		t.Fatalf("Option + click on member B: primary %v, B in set %v, C in set %v", tid(m.selected()), m.inSet(b), m.inSet(c))
	}
	altClick(m, 5, 5) // the primary itself: it stays the primary and does not join its own set
	if m.selected() != a || m.inSet(a) {
		t.Fatalf("Option + click on the primary: primary %v, in set %v", tid(m.selected()), m.inSet(a))
	}
	// With nothing selected an Option click selects like a plain one.
	m.deselect()
	altClick(m, 45, 10)
	if m.selected() != b || len(m.setMembers()) != 0 {
		t.Fatalf("Option + click with no primary: selected %v, set %v", tid(m.selected()), m.setMembers())
	}
	// Option + right belongs to tmux's menu, and the map does nothing with it.
	m.Update(altEv(tea.MouseActionPress, tea.MouseButtonRight, 65, 3))
	m.Update(altEv(tea.MouseActionRelease, tea.MouseButtonRight, 65, 3))
	if m.inSet(c) {
		t.Error("Option + right click joined the set")
	}
}

// An Option click is never half of a double-click: two on one card enter nothing.
func TestOptionClicksDoNotMakeADoubleClick(t *testing.T) {
	m, _ := mouseModel()
	entered := 0
	m.onEnter = func(*Tile) { entered++ }
	press(m, 5, 5)
	release(m, 5, 5)
	m.lastClick = click{}
	altClick(m, 45, 10)
	altClick(m, 45, 10)
	if entered != 0 || m.entering != nil {
		t.Fatalf("two Option clicks entered a window (%d, entering %v)", entered, m.entering)
	}
}

// Rule 2: a drag on any selected card's title bar moves the primary and the whole set by
// the same distance.
func TestDraggingASelectedCardMovesTheSet(t *testing.T) {
	for _, grab := range []struct {
		name string
		x, y int
	}{{"the primary's title", 5, 3}, {"a member's title", 40, 6}} {
		t.Run(grab.name, func(t *testing.T) {
			m, a, b, c := setModel(t)
			from := map[*Tile]Point{a: a.Layout.Geometry.Position, b: b.Layout.Geometry.Position, c: c.Layout.Geometry.Position}
			press(m, grab.x, grab.y)
			motion(m, grab.x+3, grab.y+2)
			motion(m, grab.x+5, grab.y+2)
			release(m, grab.x+5, grab.y+2)
			for _, o := range []*Tile{a, b, c} {
				if got, want := o.Layout.Geometry.Position, (Point{from[o].X + 5, from[o].Y + 2}); got != want {
					t.Errorf("card %s is at %v, want %v", o.ID, got, want)
				}
			}
			if m.selected() != a || !m.inSet(b) || !m.inSet(c) {
				t.Errorf("a drag changed the selection: primary %v, set %v", tid(m.selected()), m.setMembers())
			}
		})
	}
}

// Decision 27 holds for the set: a parent moves alone, each selected card by itself, so
// a child outside the set stays where it was.
func TestDraggingTheSetLeavesFamiliesAlone(t *testing.T) {
	m, a, b, c := setModel(t)
	m.set = map[string]bool{b.ID: true} // C leaves the set, and becomes B's child
	c.parent = b.ID
	m.markAll()
	m.compose()
	bFrom, cFrom := b.Layout.Geometry.Position, c.Layout.Geometry.Position
	press(m, 5, 3)
	motion(m, 9, 3)
	release(m, 9, 3)
	if b.Layout.Geometry.Position == bFrom {
		t.Fatal("the set member B did not move")
	}
	if c.Layout.Geometry.Position != cFrom {
		t.Errorf("B's child C moved with its parent: %v -> %v", cFrom, c.Layout.Geometry.Position)
	}
	_ = a
}

// Dragging an unselected card's title while a set exists is today's drag: that card
// becomes the single selection and moves alone.
func TestDraggingAnOutsiderMovesItAlone(t *testing.T) {
	m, a, b, c := setModel(t)
	m.set = map[string]bool{b.ID: true}
	cFrom, aFrom, bFrom := c.Layout.Geometry.Position, a.Layout.Geometry.Position, b.Layout.Geometry.Position
	press(m, 65, 3) // C's title: not in the selection now
	motion(m, 68, 3)
	motion(m, 70, 3)
	release(m, 70, 3)
	if c.Layout.Geometry.Position.X != cFrom.X+5 || a.Layout.Geometry.Position != aFrom || b.Layout.Geometry.Position != bFrom {
		t.Errorf("positions after moving C: A %v B %v C %v", a.Layout.Geometry.Position, b.Layout.Geometry.Position, c.Layout.Geometry.Position)
	}
	if m.selected() != c || len(m.setMembers()) != 0 {
		t.Errorf("selection after the drag: primary %v, set %v", tid(m.selected()), m.setMembers())
	}
}

// Rule 3: a plain click on a card returns to a single selection, whichever part of
// which card it hits.
func TestPlainClickReturnsToSingleSelection(t *testing.T) {
	for _, c := range []struct {
		name  string
		x, y  int
		wants string
	}{
		{"the primary's title", 5, 3, "@1"},
		{"a member's title", 40, 6, "@2"},
		{"a member's body", 45, 10, "@2"},
		{"the primary's body", 5, 5, "@1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _, _, _ := setModel(t)
			press(m, c.x, c.y)
			release(m, c.x, c.y)
			if got := tid(m.selected()); got != c.wants || len(m.setMembers()) != 0 {
				t.Errorf("after the click: primary %s, set %v; want %s alone", got, m.setMembers(), c.wants)
			}
		})
	}
}

// Rule 4: a click on empty canvas returns to the primary, and the set empties. With no
// set it selects nothing, as it always did.
func TestClickAwayReturnsToThePrimary(t *testing.T) {
	m, a, _, _ := setModel(t)
	press(m, 90, 25)
	release(m, 90, 25)
	if m.selected() != a || len(m.setMembers()) != 0 {
		t.Fatalf("click away from a set: primary %v, set %v", tid(m.selected()), m.setMembers())
	}
	press(m, 90, 25)
	release(m, 90, 25)
	if m.selected() != nil {
		t.Errorf("a second click away still has %v selected", tid(m.selected()))
	}
}

// A drag that pans on empty canvas keeps the set, and so does an Option click that misses.
func TestPanAndMissedOptionClickKeepTheSet(t *testing.T) {
	m, a, b, c := setModel(t)
	press(m, 90, 25)
	motion(m, 85, 22)
	release(m, 85, 22)
	if m.selected() != a || !m.inSet(b) || !m.inSet(c) {
		t.Fatalf("a pan lost the set: primary %v, set %v", tid(m.selected()), m.setMembers())
	}
	altClick(m, 90, 25)
	if m.selected() != a || !m.inSet(b) || !m.inSet(c) {
		t.Fatalf("an Option click on empty canvas lost the set: primary %v, set %v", tid(m.selected()), m.setMembers())
	}
}

// Selecting by anything else (a key, the sidebar) is a plain selection too.
func TestKeySelectionReturnsToSingleSelection(t *testing.T) {
	m, _, b, _ := setModel(t)
	m.selectAndRaise(b)
	if m.selected() != b || len(m.setMembers()) != 0 {
		t.Errorf("selectAndRaise kept the set %v", m.setMembers())
	}
}

// A set belongs to its primary and to windows that still exist.
func TestSetForgetsWindowsThatGo(t *testing.T) {
	m, a, b, c := setModel(t)
	m.Tiles = []*Tile{a, c} // B's window closed
	m.Selected = 0
	m.pruneSet()
	if m.set[b.ID] || !m.inSet(c) {
		t.Errorf("after B went: set %v", m.set)
	}
	c.Layout.OffMap = true // C removed from the map
	m.pruneSet()
	if len(m.set) != 0 {
		t.Errorf("a member off the map stayed in the set: %v", m.set)
	}
	m, _, _, _ = setModel(t)
	m.Selected = -1 // the primary went
	m.pruneSet()
	if len(m.set) != 0 {
		t.Errorf("a set without a primary stayed: %v", m.set)
	}
}

// Members read as chosen on the map: a heavy frame and an outline marker, undimmed beside
// the dimmed rest, between the primary's double frame and the plain thin one.
func TestSetMembersLookSelected(t *testing.T) {
	m, _ := mouseModel()
	a, b, c := m.Tiles[0], m.Tiles[1], m.Tiles[2]
	press(m, 5, 5)
	release(m, 5, 5)
	altClick(m, 45, 10)
	m.compose()
	if got := a.Cache.CellAt(0, 0).Content; got != frameSelected.tl {
		t.Errorf("primary frame %q", got)
	}
	if got := b.Cache.CellAt(0, 0).Content; got != frameMember.tl {
		t.Errorf("member frame %q, want %q", got, frameMember.tl)
	}
	if got := c.Cache.CellAt(0, 0).Content; got != framePlain.tl {
		t.Errorf("outsider frame %q", got)
	}
	if row := rowOf(b, 1); !strings.Contains(row, markMember) || strings.Contains(row, markSelected) {
		t.Errorf("member title %q", row)
	}
	// Taking it out draws it plain again.
	altClick(m, 45, 10)
	m.compose()
	if got := b.Cache.CellAt(0, 0).Content; got != framePlain.tl {
		t.Errorf("removed member frame %q", got)
	}
}

// The sidebar shows the set: a member's row takes the highlight, in a darker fill and
// without the primary's bold, and a row outside it stays plain.
func TestSidebarShowsTheSet(t *testing.T) {
	saved := colourProfile
	colourProfile = termenv.TrueColor
	t.Cleanup(func() { colourProfile = saved })
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6}, [4]int{50, 0, 20, 6})
	say(m, m.Tiles[0], KindWait, "run tests?", time.Minute)
	say(m, m.Tiles[1], KindWait, "run tests?", time.Minute)
	say(m, m.Tiles[2], KindWait, "run tests?", time.Minute)
	m.selectAndRaise(m.Tiles[0])
	m.toggleSet(m.Tiles[1])
	m.markAll()
	m.compose()
	var screen uv.Buffer
	screen.Resize(m.Width, m.Height)
	m.drawSidebar(&screen)
	primary, member, outsider := screen.CellAt(0, 1), screen.CellAt(0, 3), screen.CellAt(0, 5)
	if primary == nil || member == nil || outsider == nil {
		t.Fatal("no cells")
	}
	if primary.Style.Bg == nil || member.Style.Bg == nil || outsider.Style.Bg != nil {
		t.Fatalf("row backgrounds: primary %v, member %v, outsider %v", primary.Style.Bg, member.Style.Bg, outsider.Style.Bg)
	}
	if sameColour(member.Style.Bg, primary.Style.Bg) || member.Style.Attrs&uv.AttrBold != 0 || primary.Style.Attrs&uv.AttrBold == 0 {
		t.Errorf("member row: bg %v bold %v; primary: bg %v bold %v", member.Style.Bg, member.Style.Attrs&uv.AttrBold != 0, primary.Style.Bg, primary.Style.Attrs&uv.AttrBold != 0)
	}
}

// --- review fixes (2026-11-27) ---

func altMotion(m *Model, x, y int) {
	m.Update(altEv(tea.MouseActionMotion, tea.MouseButtonLeft, x, y))
}
func altPress(m *Model, x, y int) { m.Update(altEv(tea.MouseActionPress, tea.MouseButtonLeft, x, y)) }
func altRelease(m *Model, x, y int) {
	m.Update(altEv(tea.MouseActionRelease, tea.MouseButtonLeft, x, y))
}

// M1: an Option drag on a selected card moves the whole selection and leaves membership
// as it was; only an Option press and release that moved nothing is a click. Anywhere
// outside the selection an Option drag pans, and the card is not added.
func TestOptionDragOnASelectedCardMovesTheSet(t *testing.T) {
	for _, grab := range []struct {
		name string
		x, y int
	}{{"a member's body", 45, 10}, {"a member's title", 40, 6}, {"the primary's body", 5, 5}, {"the primary's title", 5, 3}} {
		t.Run(grab.name, func(t *testing.T) {
			m, a, b, c := setModel(t)
			from := map[*Tile]Point{a: a.Layout.Geometry.Position, b: b.Layout.Geometry.Position, c: c.Layout.Geometry.Position}
			altPress(m, grab.x, grab.y)
			altMotion(m, grab.x+3, grab.y+1)
			altMotion(m, grab.x+6, grab.y+2)
			altRelease(m, grab.x+6, grab.y+2)
			for _, o := range []*Tile{a, b, c} {
				if got, want := o.Layout.Geometry.Position, (Point{from[o].X + 6, from[o].Y + 2}); got != want {
					t.Errorf("card %s is at %v, want %v", o.ID, got, want)
				}
			}
			if m.selected() != a || !m.inSet(b) || !m.inSet(c) {
				t.Errorf("an Option drag changed the selection: primary %v, set %v", tid(m.selected()), m.setMembers())
			}
		})
	}
}

func TestOptionDragOutsideTheSelectionPansAndAddsNothing(t *testing.T) {
	m, a, b, c := setModel(t)
	m.set = map[string]bool{b.ID: true} // C is outside now
	view, cFrom := m.Viewport.Position, c.Layout.Geometry.Position
	altPress(m, 70, 6)
	altMotion(m, 66, 6)
	altMotion(m, 62, 6)
	altRelease(m, 62, 6)
	if m.inSet(c) || m.selected() != a || !m.inSet(b) {
		t.Errorf("an Option drag on C changed the set: primary %v, set %v", tid(m.selected()), m.setMembers())
	}
	if c.Layout.Geometry.Position != cFrom || m.Viewport.Position == view {
		t.Errorf("an Option drag outside the selection should pan: C %v, view %v -> %v", c.Layout.Geometry.Position, view, m.Viewport.Position)
	}
}

// L7: a group drag raises every dragged card, in the order they were drawn, as a single
// drag raises its card; the selection and the set stay.
func TestGroupDragRaisesTheDraggedCards(t *testing.T) {
	m, a, b, c := setModel(t)
	before := m.nextZ
	order := func() []*Tile { // bottom to top
		o := m.drawOrder()
		return o
	}
	was := order()
	press(m, 5, 3)
	motion(m, 8, 3)
	motion(m, 10, 3)
	release(m, 10, 3)
	for _, o := range []*Tile{a, b, c} {
		if o.Layout.Z <= before {
			t.Errorf("card %s was not raised by the group drag: z %d, was at most %d", o.ID, o.Layout.Z, before)
		}
	}
	now := order()
	for i := range was {
		if was[i] != now[i] {
			t.Errorf("the group drag changed the cards' order: %v -> %v", tid(was[i]), tid(now[i]))
		}
	}
	if m.selected() != a || !m.inSet(b) || !m.inSet(c) {
		t.Errorf("raising changed the selection: primary %v, set %v", tid(m.selected()), m.setMembers())
	}
}

// L2: a set with no primary is no group (a title press cannot crash it), and deselect
// ends the set with the selection.
func TestASetWithoutAPrimaryIsNoGroup(t *testing.T) {
	m, _, b, c := setModel(t)
	m.Selected = -1 // the primary gone with the set still in hand: a state no path reaches today
	if g := m.selectedGroup(b); g != nil {
		t.Fatalf("group of %d cards without a primary", len(g))
	}
	press(m, 40, 6) // B's title: must not panic
	release(m, 40, 6)
	if m.selected() != b {
		t.Errorf("a plain click on B selected %v", tid(m.selected()))
	}
	_ = c
}

func TestDeselectEndsTheSet(t *testing.T) {
	m, _, _, _ := setModel(t)
	m.deselect()
	if len(m.set) != 0 || m.selected() != nil {
		t.Errorf("after deselect: primary %v, set %v", tid(m.selected()), m.set)
	}
}

// L1: Enter acts on the primary and keeps the set; a corner resize acts on its one card
// and changes neither the primary nor the set.
func TestEnterKeepsTheSet(t *testing.T) {
	m, a, b, c := setModel(t)
	var entered []string
	m.onEnter = func(o *Tile) { entered = append(entered, o.ID) }
	pressKey(m, "enter")
	if len(entered) != 1 || entered[0] != a.ID {
		t.Fatalf("Enter entered %v, want the primary %s", entered, a.ID)
	}
	if m.selected() != a || !m.inSet(b) || !m.inSet(c) {
		t.Errorf("Enter changed the selection: primary %v, set %v", tid(m.selected()), m.setMembers())
	}
}

func TestCornerResizeOfASelectedCardKeepsPrimaryAndSet(t *testing.T) {
	m, a, b, c := setModel(t)
	if h := m.hitTest(51, 15); h.tile != b || h.region != onCorner {
		t.Fatalf("setup: B's corner is %v %d", tid(h.tile), h.region)
	}
	before := b.Layout.Geometry.Reference
	press(m, 51, 15)
	motion(m, 49, 13)
	motion(m, 47, 11)
	release(m, 47, 11)
	if b.Layout.Geometry.Reference == before {
		t.Error("the corner drag did not resize B")
	}
	if m.selected() != a || !m.inSet(b) || !m.inSet(c) {
		t.Errorf("a member's corner resize changed the selection: primary %v, set %v", tid(m.selected()), m.setMembers())
	}
	if m.selectQueued != "" {
		t.Errorf("the resize told tmux to select %q", m.selectQueued)
	}
}

// L3: Esc clears the set first, and a second Esc the selection.
func TestEscClearsTheSetThenTheSelection(t *testing.T) {
	m, a, _, _ := setModel(t)
	pressKey(m, "esc")
	if m.selected() != a || len(m.setMembers()) != 0 {
		t.Fatalf("first Esc: primary %v, set %v; want the primary alone", tid(m.selected()), m.setMembers())
	}
	pressKey(m, "esc")
	if m.selected() != nil {
		t.Errorf("second Esc left %v selected", tid(m.selected()))
	}
}

// L5 and L6: a member is not dimmed beside the dimmed rest, near or far, unless a filter
// says it does not match.
func TestMembersAreUndimmedUnlessTheFilterDimsThem(t *testing.T) {
	saved := colourProfile
	colourProfile = termenv.TrueColor
	t.Cleanup(func() { colourProfile = saved })
	for _, far := range []bool{false, true} {
		name := "near"
		if far {
			name = "far"
		}
		t.Run(name, func(t *testing.T) {
			m, a, b, c := setModel(t)
			for _, o := range []*Tile{a, b, c} {
				say(m, o, KindWait, "run tests?", time.Minute)
			}
			if far {
				m.zoomTo(0.3, 0, 0)
				m.relayout()
				for _, o := range []*Tile{b, c} {
					if !o.asRect() {
						t.Fatalf("setup: %s is not a far card at 30%%", o.ID)
					}
				}
			}
			// The colour read is the card's one cell in on its second row: the title bar of a
			// near card, the body of a far one. Both carry the status fill.
			fill := func(o *Tile) color.Color {
				m.markAll()
				m.compose()
				return o.Cache.CellAt(1, 1).Style.Bg
			}
			plain, dimmed := colourOf(Looks[KindWait].Fill), dimColour(colourOf(Looks[KindWait].Fill))
			if !far && !sameColour(fill(c), plain) { // near: the title bar carries the fill; the set holds B and C
				t.Fatalf("setup: member C's fill %v, want %v", fill(c), plain)
			}
			m.set = map[string]bool{b.ID: true} // C leaves the set
			if got := fill(b); !sameColour(got, plain) {
				t.Errorf("member B is drawn %v, want undimmed %v", got, plain)
			}
			if got := fill(c); !sameColour(got, dimmed) {
				t.Errorf("outsider C is drawn %v, want dimmed %v", got, dimmed)
			}
			// A filter that matches nothing dims the member like any other card.
			m.filter = filterState{open: true, text: "zzzz"}
			if got := fill(b); !sameColour(got, dimmed) {
				t.Errorf("with a filter that does not match, member B is drawn %v, want dimmed %v", got, dimmed)
			}
		})
	}
}

// L4: zoomed out, where a card has no frame, a set marks its primary and members on the
// card's title row; a card alone in its selection is drawn as before.
func TestFarCardsMarkThePrimaryAndMembersOfASet(t *testing.T) {
	row0 := func(tile *Tile) string {
		var b strings.Builder
		for x := 0; x < tile.Cache.Width(); x++ {
			if c := tile.Cache.CellAt(x, 0); c != nil {
				b.WriteString(c.Content)
			}
		}
		return b.String()
	}
	mk := func(member, primary bool) string {
		tile := &Tile{ID: "@7", Name: "build", far: true, rectSize: Size{24, 5}, member: member, setPrimary: primary}
		tile.cacheRect(false)
		return row0(tile)
	}
	if got := mk(false, true); !strings.Contains(got, markSelected) || strings.Contains(got, markMember) {
		t.Errorf("a set's primary: %q", got)
	}
	if got := mk(true, false); !strings.Contains(got, markMember) || strings.Contains(got, markSelected) {
		t.Errorf("a member: %q", got)
	}
	if got := mk(false, false); strings.Contains(got, markMember) || strings.Contains(got, markSelected) {
		t.Errorf("a card outside the set: %q", got)
	}
	// Through compose: a lone selection has no marker, a set marks both.
	m, a, b, _ := setModel(t)
	m.zoomTo(0.3, 0, 0)
	m.markAll()
	m.compose()
	if !a.asRect() || !strings.Contains(row0(a), markSelected) || !strings.Contains(row0(b), markMember) {
		t.Errorf("far cards of a set: primary %q, member %q", row0(a), row0(b))
	}
	m.clearSet()
	m.compose()
	if strings.Contains(row0(a), markSelected) {
		t.Errorf("a lone far selection gained a marker: %q", row0(a))
	}
}

// L6: a group drag moves the same world distance at any zoom (screen cells over zoom).
func TestGroupDragAtZoomMovesWorldDistance(t *testing.T) {
	m, a, b, c := setModel(t)
	m.zoomTo(2, 0, 0)
	m.relayout()
	x, y := m.titleCell(a)
	if h := m.hitTest(x, y); h.tile != a || h.region != onTitle {
		t.Fatalf("setup: A's title cell is %v %d", tid(h.tile), h.region)
	}
	from := map[*Tile]Point{a: a.Layout.Geometry.Position, b: b.Layout.Geometry.Position, c: c.Layout.Geometry.Position}
	press(m, x, y)
	motion(m, x+3, y)
	motion(m, x+6, y+2)
	release(m, x+6, y+2)
	for _, o := range []*Tile{a, b, c} {
		if got, want := o.Layout.Geometry.Position, (Point{from[o].X + 3, from[o].Y + 1}); got != want {
			t.Errorf("at 200%% card %s is at %v, want %v (6 screen cells are 3 world cells)", o.ID, got, want)
		}
	}
}

// L6: a Option click is never half of a double-click, and a member taken off the map
// leaves the group between two readings of tmux.
func TestOptionClickClearsTheLastClick(t *testing.T) {
	m, _ := mouseModel()
	press(m, 5, 5)
	release(m, 5, 5)
	m.lastClick = click{tile: m.Tiles[1], x: 45, y: 10, at: m.now()}
	altClick(m, 45, 10)
	if m.lastClick.tile != nil || !m.lastClick.at.IsZero() {
		t.Errorf("an Option click left lastClick %+v", m.lastClick)
	}
}

func TestMemberOffTheMapIsNoPartOfTheGroup(t *testing.T) {
	m, a, b, c := setModel(t)
	b.Layout.OffMap = true
	if m.inSet(b) {
		t.Error("a member off the map is still in the set")
	}
	bFrom := b.Layout.Geometry.Position
	press(m, 5, 3)
	motion(m, 9, 3)
	release(m, 9, 3)
	if b.Layout.Geometry.Position != bFrom || c.Layout.Geometry.Position.X == 60 || a.Layout.Geometry.Position.X == 2 {
		t.Errorf("group drag with B off the map: A %v B %v C %v", a.Layout.Geometry.Position, b.Layout.Geometry.Position, c.Layout.Geometry.Position)
	}
}

// L6: the wiring in reconcile. Closing a member's window drops it from the set, and
// closing the primary's drops the set, so no title press finds a set without a primary.
func TestReconcileDropsGoneWindowsFromTheSet(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	syncReview(t, m, now)
	if len(m.Tiles) < 3 {
		t.Fatalf("setup: %d cards", len(m.Tiles))
	}
	a, b, c := m.Tiles[0], m.Tiles[1], m.Tiles[2]
	m.selectAndRaise(a)
	m.toggleSet(b)
	m.toggleSet(c)
	if !m.inSet(b) || !m.inSet(c) {
		t.Fatal("setup: no set")
	}
	h.must(t, "kill-window", "-t", h.c.Session+":"+b.ID)
	syncReview(t, m, now)
	if m.tileByID(b.ID) != nil || m.set[b.ID] || !m.inSet(c) || m.selected() != a {
		t.Fatalf("after B's window closed: set %v, primary %v", m.set, tid(m.selected()))
	}
	h.must(t, "kill-window", "-t", h.c.Session+":"+a.ID)
	syncReview(t, m, now)
	if len(m.set) != 0 || m.selected() != nil {
		t.Fatalf("after the primary's window closed: set %v, primary %v", m.set, tid(m.selected()))
	}
	// No path leaves a set that a title press could trip on.
	press(m, 5, 3)
	release(m, 5, 3)
}

// L8: Option + click on a sidebar row toggles that window in the set, and selects, Fills
// and enters nothing.
func TestOptionClickOnASidebarRowTogglesTheSet(t *testing.T) {
	m, _ := sideModel([4]int{0, 0, 20, 6}, [4]int{25, 0, 20, 6}, [4]int{50, 0, 20, 6})
	a, b := m.Tiles[0], m.Tiles[1]
	m.selectAndRaise(a)
	m.selectQueued = ""
	view := m.Viewport
	altClick(m, 3, 3) // B's row
	if m.selected() != a || !m.inSet(b) {
		t.Fatalf("Option + click on B's row: primary %v, set %v", tid(m.selected()), m.setMembers())
	}
	if m.viewing.mode == viewFill || m.Viewport != view || m.selectQueued != "" {
		t.Errorf("the row click Filled or selected: viewing %v, view %v -> %v, queued %q", m.viewing.mode, view, m.Viewport, m.selectQueued)
	}
	altClick(m, 3, 3)
	if m.inSet(b) {
		t.Error("a second Option + click on B's row left it in the set")
	}
	// A plain click on a row is still select and Fill, and ends a set.
	m.toggleSet(b)
	press(m, 3, 5)
	release(m, 3, 5)
	if m.selected() != m.Tiles[2] || len(m.setMembers()) != 0 {
		t.Errorf("plain row click: primary %v, set %v", tid(m.selected()), m.setMembers())
	}
}
