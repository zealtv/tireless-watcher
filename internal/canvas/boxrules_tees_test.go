package canvas

import (
	"strings"
	"testing"
)

// A selected card's double frame and a selection-set member's heavy one each take the tee
// that joins a rule to their own line (review M2): double for the selected, heavy for the
// member (a heavy line takes a heavy rule's tee, `┻`, and a light one's, `┷`).
func TestTeesOnTheBordersOfSelectedAndMemberCards(t *testing.T) {
	tile := splitCard()
	cardRows(t, tile, 0.6)
	for _, c := range []struct {
		name     string
		selected bool
		member   bool
		want     []string // the foot, and the right side where a light rule meets it
	}{
		{"plain", false, false, []string{"┸", "┤"}},
		{"selected", true, false, []string{"╧", "╢"}},
		{"member", false, true, []string{"┻", "┨"}},
	} {
		tile.member = c.member
		tile.cache(c.selected, false)
		text := tile.Cache.String()
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("a %s card's border has no %q:\n%s", c.name, want, text)
			}
		}
	}
}

// BenchmarkMidCardDraw is a redraw of the coordinator's card at 170 x 50 cells (review L1).
func BenchmarkMidCardDraw(b *testing.B) {
	tile := legibilityWindow()
	m := cardModel(178, 54, tile)
	tile.Layout.Geometry.Reference = Size{170, 50}
	m.zoomTo(1, 0, 0)
	m.relayout()
	tile.cache(false, false)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tile.cache(false, false)
	}
}
