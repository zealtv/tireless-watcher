package canvas

import (
	"image/color"
	"sync"

	uv "github.com/charmbracelet/ultraviolet"
)

// The rules of a mid card's pane boxes. Neighbouring boxes share the one rule between
// them (paneBoxes), so the rules are drawn together, as one grid of line segments, and
// each cell takes the character that joins the segments through it: a corner, a tee or a
// cross, light or heavy.
//
// A rule is heavy where the active pane's outline runs, and takes its colour from the
// pane that owns it: the active pane owns every rule it touches, else the pane to its
// right or below it (the box that has the rule as its left or top edge), so each stretch
// of a rule between a tall box and two short ones takes the colour of the short box
// beside it. A box's outer edge, against the card's own border, is that border: where a
// rule meets it, the border's character becomes a tee, in the border's own colour.

// ruleGlyphs is the box-drawing character for a cell by its four arms (up, down, left,
// right; 0 none, 1 light, 2 heavy), at index up*27 + down*9 + left*3 + right.
var ruleGlyphs = []rune(" ╶╺╴─╼╸╾━╷┌┍┐┬┮┑┭┯╻┎┏┒┰┲┓┱┳╵└┕┘┴┶┙┵┷│├┝┤┼┾┥┽┿╽┟┢┧╁╆┪╅╈╹┖┗┚┸┺┛┹┻╿┞┡┦╀╄┩╃╇┃┠┣┨╂╊┫╉╋")

// ruleStrings is ruleGlyphs as strings, made once: a glyph drawn into a cell is a string that
// outlives the call, and converting a rune each time allocates it.
var ruleStrings = func() []string {
	out := make([]string, len(ruleGlyphs))
	for i, r := range ruleGlyphs {
		out[i] = string(r)
	}
	return out
}()

// Arms of a rule cell, in order.
const (
	armUp = iota
	armDown
	armLeft
	armRight
)

// ruleGlyph is the character for a cell with arms a: a light corner is drawn rounded, as
// a plain box has always been.
func ruleGlyph(a [4]uint8) string {
	u, d, l, r := a[armUp], a[armDown], a[armLeft], a[armRight]
	if u+d+l+r == 2 && (u > 0 || d > 0) && (l > 0 || r > 0) {
		switch {
		case d > 0 && r > 0:
			return "╭"
		case d > 0:
			return "╮"
		case r > 0:
			return "╰"
		}
		return "╯"
	}
	return ruleStrings[int(u)*27+int(d)*9+int(l)*3+int(r)]
}

// boxRuleCell is what the boxes' outlines paint on one cell: the arms through it, the
// weight and rank of the strongest claim on its look, and whose colour that is (1 + the
// index of the box in drawRules' list; 0 for none), which keeps a cell at 8 bytes.
type boxRuleCell struct {
	arm    [4]uint8
	weight uint8 // 1 light, 2 heavy: the active pane's
	rank   uint8 // 1 for the box whose left or top edge it is, 2 for both (its corner); 0 for the other
	owner  uint16
}

// ruleScratch is the grid drawRules paints in, kept between cards so a redraw does not
// allocate one: the map draws from one goroutine, and the lock keeps a test that does not.
var (
	ruleMu      sync.Mutex
	ruleScratch []boxRuleCell
)

// drawRules draws the rules of every tiled box with room for them, over the content and
// on the card's own border where they meet it.
func (t *Tile) drawRules(boxes []paneBox, selected, dim bool) {
	cw, ch := t.content().Width, t.content().Height
	gw, gh := cw+2, ch+2 // the content and its border all round; cell (x, y) of the content is (x+1, y+1)
	ruleMu.Lock()
	defer ruleMu.Unlock()
	if cap(ruleScratch) < gw*gh {
		ruleScratch = make([]boxRuleCell, gw*gh)
	}
	grid := ruleScratch[:gw*gh]
	clear(grid)
	colours := make([]color.Color, 0, len(boxes))
	for _, b := range boxes {
		if b.p.Float || !b.bordered() {
			continue
		}
		colours = append(colours, paneEdge(t.paneKind(b.p), b.p.Active, selected, dim))
		owner := uint16(len(colours))
		w := uint8(1)
		if b.p.Active {
			w = 2
		}
		l, tp := b.x+1, b.y+1
		r, bt := l+b.w-1, tp+b.h-1
		paint := func(x, y int, up, down, left, right bool) {
			if x < 0 || y < 0 || x >= gw || y >= gh {
				return
			}
			c := &grid[y*gw+x]
			for i, on := range [4]bool{up, down, left, right} {
				if on {
					c.arm[i] = max(c.arm[i], w)
				}
			}
			var rank uint8
			if x == l {
				rank++
			}
			if y == tp {
				rank++
			}
			if c.owner == 0 || w > c.weight || (w == c.weight && rank > c.rank) {
				c.weight, c.rank, c.owner = w, rank, owner
			}
		}
		for x := l + 1; x < r; x++ {
			paint(x, tp, false, false, true, true)
			paint(x, bt, false, false, true, true)
		}
		for y := tp + 1; y < bt; y++ {
			paint(l, y, true, true, false, false)
			paint(r, y, true, true, false, false)
		}
		paint(l, tp, false, true, false, true)
		paint(r, tp, false, true, true, false)
		paint(l, bt, true, false, false, true)
		paint(r, bt, true, false, true, false)
	}
	for y := 0; y < gh; y++ {
		for x := 0; x < gw; x++ {
			c := grid[y*gw+x]
			if c.owner == 0 {
				continue
			}
			ax, ay := x, y+1 // in the cache: a row of border and the title bar above the content
			switch {
			case x >= 1 && x <= cw && y >= 1 && y <= ch:
				put(&t.Cache, ax, ay, ruleGlyph(c.arm), uv.Style{Fg: colours[c.owner-1], Bg: colourOf(paneBodyBg)})
			case y == gh-1 && x >= 1 && x <= cw && c.arm[armUp] > 0:
				t.teeOnBorder(ax, ay, 'b', c.arm[armUp])
			case x == 0 && y >= 1 && y <= ch && c.arm[armRight] > 0:
				t.teeOnBorder(ax, ay, 'l', c.arm[armRight])
			case x == gw-1 && y >= 1 && y <= ch && c.arm[armLeft] > 0:
				t.teeOnBorder(ax, ay, 'r', c.arm[armLeft])
			}
		}
	}
}

// teeOnBorder turns the card's own border cell at (x, y) of its cache into the tee where
// a rule of weight w meets it from inside: on its bottom ('b'), left ('l') or right ('r')
// side. The cell keeps its colours. The tee joins the rule to the border's own line: a
// thin one (the usual frame), a heavy one (a member of the selection set) or a double one
// (the selected card; no tee joins a double line to a heavy one, so it takes the light).
func (t *Tile) teeOnBorder(x, y int, side byte, w uint8) {
	c := t.Cache.CellAt(x, y)
	if c == nil {
		return
	}
	var g string
	switch c.Content {
	case "═", "║":
		g = map[byte]string{'b': "╧", 'l': "╟", 'r': "╢"}[side]
	default:
		line := uint8(1) // the border's own weight
		if c.Content == "━" || c.Content == "┃" {
			line = 2
		}
		switch side {
		case 'b':
			g = ruleGlyph([4]uint8{w, 0, line, line})
		case 'l':
			g = ruleGlyph([4]uint8{line, line, 0, w})
		default:
			g = ruleGlyph([4]uint8{line, line, w, 0})
		}
	}
	put(&t.Cache, x, y, g, c.Style)
}
