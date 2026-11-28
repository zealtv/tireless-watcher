package canvas

import (
	"testing"
	"time"
)

// Bob's selection set through the real program: SGR mouse sequences with the Alt bit
// (8), as tmux passes Option + click from Ghostty (probe, 2026-11-27: press, drag and
// release all arrive as mods=Alt), through tmux with its mouse on. Each click waits out
// tmux's double-click timer before the next (glean:wait-out-tmux-double-click-before-switching).
func TestSelectionSetEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.must(t, "set-option", "-g", "mouse", "on")
	h.launch(t)
	s := h.newScreen()
	eventually(t, "five titles", func() bool {
		for _, w := range h.windows {
			if _, _, ok := s.findTitle(w); !ok {
				return false
			}
		}
		return true
	})
	glyph := func(w string) string { _, g, _, _ := s.looks(w); return g }
	body := func(w string) (int, int) {
		x, y := s.title(t, w)
		return x - 1 + 5, y + 1 + 3
	}
	pause := func() { time.Sleep(450 * time.Millisecond) }
	altClick := func(x, y int) {
		h.sgr(8, x, y, false)
		time.Sleep(15 * time.Millisecond)
		h.sgr(8, x, y, true)
		time.Sleep(15 * time.Millisecond)
	}
	a, b := h.windows[0], h.windows[1]

	h.clickContent(t, s, a)
	pause()
	bx, by := body(b)
	altClick(bx, by)
	eventually(t, "Option + click adds B to the set, A stays the primary", func() bool {
		return glyph(b) == frameMember.v && glyph(a) == frameSelected.v
	})

	// Dragging A's title bar moves both cards the same four columns.
	ax, ay := s.title(t, a)
	bTx, bTy := s.title(t, b)
	pause()
	h.dragTo(ax+10, ay, ax+14, ay, true)
	eventually(t, "both cards moved by the drag", func() bool {
		x1, y1, ok1 := s.findTitle(a)
		x2, y2, ok2 := s.findTitle(b)
		return ok1 && ok2 && x1+1 == ax+4 && y1 == ay && x2+1 == bTx+4 && y2 == bTy
	})
	if glyph(b) != frameMember.v || glyph(a) != frameSelected.v {
		t.Fatalf("the drag changed the selection: A %q, B %q", glyph(a), glyph(b))
	}

	// Option + click on the member takes it out; again puts it back; a click on empty
	// canvas then returns to the primary alone.
	pause()
	bx, by = body(b)
	altClick(bx, by)
	eventually(t, "Option + click on a member removes it", func() bool { return glyph(b) == framePlain.v })
	pause()
	altClick(bx, by)
	eventually(t, "and adds it again", func() bool { return glyph(b) == frameMember.v })
	pause()
	h.click(150, 40)
	eventually(t, "a click away empties the set and keeps the primary", func() bool {
		return glyph(b) == framePlain.v && glyph(a) == frameSelected.v
	})
}
