package canvas

import (
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestParseFocus(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Rect
		ok   bool
	}{
		{"38,2,82,49", Rect{38, 2, 82, 49, false}, true},
		{"38,2,82,49,1", Rect{38, 2, 82, 49, true}, true},
		{"38,2,82,49,0", Rect{38, 2, 82, 49, false}, true},
		{"38,2,82,49,2", Rect{}, false},
		{" 0,0,1,1 ", Rect{0, 0, 1, 1, false}, true},
		{"", Rect{}, false},
		{"1,2,3", Rect{}, false},
		{"1,2,3,4,5", Rect{}, false},
		{"1,2,0,4", Rect{}, false},  // empty
		{"-1,2,3,4", Rect{}, false}, // tmux strips the sign, but a caller may not
		{"a,2,3,4", Rect{}, false},
	} {
		got, ok := parseFocus(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("parseFocus(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// A focus counts only when it lies within the pane as the map last read it, and
// only for a screen short enough to keep its top rows.
func TestFocusForChecksThePane(t *testing.T) {
	_, tile := snippetModel() // %1 is 49x30
	if got := tile.focusFor("%1", "10,2,39,28", 30); got != (Rect{10, 2, 39, 28, false}) {
		t.Errorf("a focus that fits: %v", got)
	}
	for _, v := range []string{"10,2,40,28", "10,2,39,29", "junk", ""} {
		if got := tile.focusFor("%1", v, 30); got != (Rect{}) {
			t.Errorf("focusFor(%q) = %v, want none", v, got)
		}
	}
	if got := tile.focusFor("%9", "0,0,1,1", 30); got != (Rect{}) {
		t.Errorf("an unknown pane took a focus: %v", got)
	}
	if got := tile.focusFor("%1", "0,0,1,1", maxScreenRows+1); got != (Rect{}) {
		t.Errorf("a screen cut from the top took a focus: %v", got)
	}
}

func TestFocusRowsCutsAndKeepsColour(t *testing.T) {
	rows := []string{"sidebar | \x1b[32mqueue one\x1b[0m", "sidebar | queue two", "sidebar | queue three"}
	got, _ := focusRows(rows, Rect{10, 1, 9, 5, false}, 2) // runs past the captured rows: no padding rows
	if len(got) != 2 || got[0] != "queue two" || !strings.HasPrefix(got[1], "queue thr") {
		t.Errorf("focusRows = %q", got)
	}
	coloured, _ := focusRows(rows, Rect{10, 0, 5, 1, false}, 1)
	if len(coloured) != 1 || !strings.Contains(coloured[0], "\x1b[32m") || !strings.Contains(coloured[0], "queue") {
		t.Errorf("colour lost: %q", coloured)
	}
}

// The batch header carries the focus, and a header without one still parses.
func TestParseCapturesReadsTheFocus(t *testing.T) {
	out := "N 4242 %1 38,2,82,49\nscreen one\nN 4242 %2\nscreen two\nN 4242 %3 a b\nbad"
	shots, focus := parseCaptures(out, "N", "4242")
	if len(shots) != 2 || focus["%1"] != "38,2,82,49" {
		t.Errorf("shots %q focus %q", shots, focus)
	}
	if _, ok := focus["%2"]; ok {
		t.Errorf("a pane with no focus has one: %q", focus)
	}
}

// A box draws the app's focus area from its top-left corner instead of the left
// edge and newest rows.
func TestDrawLiveRowsShowsTheFocus(t *testing.T) {
	tile := &Tile{Cache: *uv.NewBuffer(12, 3)}
	rows := []string{"side | top", "side | mid", "side | end", "status bar"}
	read := func() string {
		var b strings.Builder
		for y := 0; y < 3; y++ {
			for x := 0; x < 12; x++ {
				b.WriteString(tile.Cache.CellAt(x, y).Content)
			}
			b.WriteString("\n")
		}
		return b.String()
	}
	tile.drawLiveRows(0, 0, 12, 2, &Screen{Lines: rows})
	if got := read(); !strings.HasPrefix(got, "side | end  \nstatus bar  \n") {
		t.Errorf("no focus: the newest rows from the left edge, got\n%s", got)
	}
	tile.drawLiveRows(0, 0, 12, 2, &Screen{Lines: rows, Focus: Rect{7, 0, 3, 3, false}})
	if got := read(); !strings.HasPrefix(got, "top         \nmid         \n") {
		t.Errorf("focus: the named area from its top-left, got\n%s", got)
	}
	// Anchored at the bottom: the area's last rows that hold anything, so a blank
	// row at its foot does not push the newest one out.
	tall := []string{"side | one", "side | two", "side | new", "side |    "}
	tile.drawLiveRows(0, 0, 12, 2, &Screen{Lines: tall, Focus: Rect{7, 0, 3, 4, true}})
	if got := read(); !strings.HasPrefix(got, "two         \nnew         \n") {
		t.Errorf("bottom focus: the newest rows, got\n%s", got)
	}
}

// Against real tmux: the header carries @tw-focus only while the pane is on the
// alternate screen, with anything but digits and commas taken out.
func TestFocusFormatAgainstTmux(t *testing.T) {
	h := newCardServer(t)
	run := func(args ...string) string { t.Helper(); return h.run(t, args...) }
	w := run("new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.session, "exec sleep 10000")
	pane := strings.TrimSpace(run("list-panes", "-t", w, "-F", "#{pane_id}"))
	run("set-option", "-p", "-t", pane, "@tw-focus", "1,2,30,10;\t x")
	h.server.ExpectedPID = ""
	pid := strings.TrimSpace(run("display-message", "-p", "#{pid}"))
	reqs := []captureReq{{pane: pane, window: w}}
	if _, focus := runCaptures(h.server.Run, "N", pid, reqs); focus[pane] != "" {
		t.Errorf("normal screen: focus %q, want none", focus)
	}
	w2 := run("new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.session, "printf '\\033[?1049h'; exec sleep 10000")
	pane2 := strings.TrimSpace(run("list-panes", "-t", w2, "-F", "#{pane_id}"))
	run("set-option", "-p", "-t", pane2, "@tw-focus", "1,2,30,10;\t x")
	waitFor(t, "alternate screen", func() bool {
		out, _ := h.server.Run("display-message", "-p", "-t", pane2, "#{alternate_on}")
		return strings.TrimSpace(out) == "1"
	})
	if _, focus := runCaptures(h.server.Run, "N", pid, []captureReq{{pane: pane2, window: w2}}); focus[pane2] != "1,2,30,10" {
		t.Errorf("alternate screen: focus %q, want 1,2,30,10", focus)
	}
}
