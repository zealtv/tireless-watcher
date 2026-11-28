package canvas

import (
	"fmt"
	"strconv"
	"strings"
)

// A window's pane layout, as tmux's `window_layout` format writes it:
//
//	95e4,120x40,0,0{60x40,0,0,0,59x40,61,0[59x20,61,0,1,59x19,61,21,2]}
//
// A four-digit hex checksum, a comma, then one cell. A cell is `WxH,X,Y` and then
// either `,ID` (a pane: ID is the pane's number, so `%2` writes as `2`) or a
// bracketed list of child cells: `{…}` lays them out left to right, `[…]` top to
// bottom. Children are separated by commas. The panes of a window are separated by
// one-cell borders, so a pane's X is its left neighbour's X + width + 1.
//
// tmux 3.7b's floating panes (new-pane) appear twice, as read on a private socket
// on 2026-11-22: in the tiled list, and again in a trailer after the root cell,
// `<30x10,4,2,2>`, a comma-separated list of pane cells. The parser reads the
// trailer, keeps each pane once, and marks the ones the trailer names as floats.
// (A zoomed window's layout string has no trailer; the pane format
// pane_floating_flag says which panes float.)
//
// The parser reads only what a card draws from: the window's size and each pane's
// rectangle. It never executes or writes anything, and rejects anything off-shape.

// PaneRect is one pane's place in the window, in the window's own cells.
type PaneRect struct {
	ID                  string // the pane ID as tmux names it in formats: "%2"
	X, Y, Width, Height int
	Float               bool // named in the layout's floating trailer
}

// WindowLayout is a parsed layout: the window's size and its panes, in layout
// order (left to right, top to bottom).
type WindowLayout struct {
	Width, Height int
	Panes         []PaneRect
}

// maxLayoutDepth bounds recursion on hostile input; tmux itself nests far less.
const maxLayoutDepth = 32

// parseWindowLayout reads one `window_layout` string.
func parseWindowLayout(s string) (WindowLayout, error) {
	var w WindowLayout
	s = strings.TrimSpace(s)
	i := strings.IndexByte(s, ',')
	if i != 4 || !isHex(s[:4]) {
		return w, fmt.Errorf("layout %q: missing checksum", s)
	}
	p := &layoutParser{s: s, i: i + 1}
	root, err := p.cell(0)
	if err != nil {
		return w, err
	}
	var floats []layoutCell
	if p.i < len(s) && s[p.i] == '<' {
		p.i++
		for {
			c, err := p.cell(1)
			if err != nil {
				return w, err
			}
			floats = append(floats, c)
			if p.i < len(s) && s[p.i] == ',' {
				p.i++
				continue
			}
			break
		}
		if err := p.expect('>'); err != nil {
			return w, err
		}
	}
	if p.i != len(s) {
		return w, fmt.Errorf("layout %q: trailing text at %d", s, p.i)
	}
	w.Width, w.Height = root.w, root.h
	w.Panes = root.leaves(nil)
	for _, f := range floats {
		for _, r := range f.leaves(nil) {
			r.Float = true
			found := false
			for i := range w.Panes {
				if w.Panes[i].ID == r.ID {
					w.Panes[i], found = r, true // the same pane: the trailer's word wins
				}
			}
			if !found {
				w.Panes = append(w.Panes, r)
			}
		}
	}
	if len(w.Panes) == 0 || w.Width <= 0 || w.Height <= 0 {
		return WindowLayout{}, fmt.Errorf("layout %q: no panes", s)
	}
	return w, nil
}

func isHex(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return len(s) > 0
}

type layoutCell struct {
	w, h, x, y int
	id         string // set for a pane
	kids       []layoutCell
}

func (c layoutCell) leaves(out []PaneRect) []PaneRect {
	if c.id != "" {
		return append(out, PaneRect{ID: c.id, X: c.x, Y: c.y, Width: c.w, Height: c.h})
	}
	for _, k := range c.kids {
		out = k.leaves(out)
	}
	return out
}

type layoutParser struct {
	s string
	i int
}

func (p *layoutParser) number() (int, error) {
	start := p.i
	for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		p.i++
	}
	if p.i == start || p.i-start > 6 {
		return 0, fmt.Errorf("layout %q: number expected at %d", p.s, start)
	}
	n, _ := strconv.Atoi(p.s[start:p.i])
	return n, nil
}

func (p *layoutParser) expect(c byte) error {
	if p.i >= len(p.s) || p.s[p.i] != c {
		return fmt.Errorf("layout %q: %q expected at %d", p.s, c, p.i)
	}
	p.i++
	return nil
}

func (p *layoutParser) cell(depth int) (c layoutCell, err error) {
	if depth > maxLayoutDepth {
		return c, fmt.Errorf("layout %q: nested too deeply", p.s)
	}
	for _, f := range []struct {
		dst *int
		sep byte
	}{{&c.w, 'x'}, {&c.h, ','}, {&c.x, ','}, {&c.y, 0}} {
		if *f.dst, err = p.number(); err != nil {
			return c, err
		}
		if f.sep != 0 {
			if err = p.expect(f.sep); err != nil {
				return c, err
			}
		}
	}
	if p.i >= len(p.s) {
		return c, fmt.Errorf("layout %q: cell without pane or children", p.s)
	}
	switch p.s[p.i] {
	case ',': // a pane
		p.i++
		n, err := p.number()
		if err != nil {
			return c, err
		}
		c.id = "%" + strconv.Itoa(n)
	case '{', '[':
		closer := byte('}')
		if p.s[p.i] == '[' {
			closer = ']'
		}
		p.i++
		for {
			k, err := p.cell(depth + 1)
			if err != nil {
				return c, err
			}
			c.kids = append(c.kids, k)
			if p.i < len(p.s) && p.s[p.i] == ',' {
				p.i++
				continue
			}
			break
		}
		if err = p.expect(closer); err != nil {
			return c, err
		}
	default:
		return c, fmt.Errorf("layout %q: unexpected %q at %d", p.s, p.s[p.i], p.i)
	}
	return c, nil
}
