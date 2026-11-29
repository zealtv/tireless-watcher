package canvas

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/vt"
)

// These tests drive the real map program through the outer client's pty with
// SGR mouse sequences, exactly as Ghostty would send them, and read the result
// off an emulated screen (what the map drew) and off the tmux server (what the
// windows did).

type screen struct {
	h   *harness
	emu *vt.Emulator
	off int
}

func (h *harness) newScreen() *screen {
	rows := int(h.rows)
	if rows == 0 {
		rows = 53
	}
	s := &screen{h: h, emu: vt.NewEmulator(187, rows)}
	go io.Copy(io.Discard, s.emu) // the emulator answers terminal queries; nobody listens
	return s
}

func (s *screen) sync() {
	text := s.h.text()
	if len(text) > s.off {
		s.emu.Write([]byte(text[s.off:]))
		s.off = len(text)
	}
}

// rowText is one screen row as text, with the column each byte came from.
func (s *screen) rowText(y int) (string, []int) {
	var row strings.Builder
	var cols []int
	for x := 0; x < s.emu.Width(); x++ {
		c := s.emu.CellAt(x, y)
		text := " "
		if c != nil {
			if c.Width == 0 {
				continue // continuation of a wide glyph
			}
			if c.Content != "" {
				text = c.Content
			}
		}
		for range []byte(text) {
			cols = append(cols, x)
		}
		row.WriteString(text)
	}
	return row.String(), cols
}

// find returns the screen cell where sub starts, below the top bar.
func (s *screen) find(sub string) (int, int, bool) { return s.findFrom(1, sub) }

// findBar looks in the top bar only.
func (s *screen) findBar(sub string) (int, int, bool) {
	x, _, ok := s.findFrom(0, sub)
	return x, 0, ok
}

func (s *screen) findFrom(top int, sub string) (int, int, bool) {
	s.sync()
	for y := top; y < s.emu.Height(); y++ {
		if top == 0 && y > 0 {
			break
		}
		row, cols := s.rowText(y)
		if i := strings.Index(row, sub); i >= 0 {
			return cols[i], y, true
		}
	}
	return 0, 0, false
}

func (s *screen) char(x, y int) string {
	s.sync()
	if c := s.emu.CellAt(x, y); c != nil {
		return c.Content
	}
	return ""
}

// SGR mouse input, 0-based cells.
func (h *harness) sgr(code, x, y int, release bool) {
	end := "M"
	if release {
		end = "m"
	}
	// tmux 3.4 drops a press of one button that comes within its double-click time of
	// a press of another: its click timer starts and the press never reaches the pane
	// (tmux -vv server log on spectre, 2026-11-28; 3.7b delivers it). Bob's hand is
	// rarely that quick, a test's always is, so wait the timer out first. Wheel and
	// motion reports start no timer.
	if !release && code&(32|64) == 0 {
		button := code & 3
		if h.pressed && h.lastButton != button {
			time.Sleep(time.Until(h.lastPress.Add(doubleClickGap)))
		}
		h.pressed, h.lastButton, h.lastPress = true, button, time.Now()
	}
	h.terminal.Write([]byte(fmt.Sprintf("\x1b[<%d;%d;%d%s", code, x+1, y+1, end)))
}
func (h *harness) click(x, y int) {
	h.sgr(0, x, y, false)
	time.Sleep(15 * time.Millisecond)
	h.sgr(0, x, y, true)
	time.Sleep(15 * time.Millisecond)
}

// dragTo presses at (x0, y0), moves in steps to (x1, y1) and releases.
func (h *harness) dragTo(x0, y0, x1, y1 int, release bool) {
	h.sgr(0, x0, y0, false)
	time.Sleep(20 * time.Millisecond)
	const steps = 5
	for i := 1; i <= steps; i++ {
		h.sgr(32, x0+(x1-x0)*i/steps, y0+(y1-y0)*i/steps, false)
		time.Sleep(20 * time.Millisecond)
	}
	if release {
		h.sgr(0, x1, y1, true)
		time.Sleep(20 * time.Millisecond)
	}
}

// clickContent clicks inside a tile's content (three cells in and three rows below
// its title text), which selects it.
func (h *harness) clickContent(t *testing.T, s *screen, window string) {
	t.Helper()
	x, y := s.title(t, window)
	h.click(x+3, y+3)
	eventually(t, "click selected "+window, func() bool { _, g, _, ok := s.looks(window); return ok && g == frameSelected.v })
}

// allMotionRequested reports whether the last thing the outer terminal was told
// about any-motion mouse reporting (?1003) was to turn it on.
func (h *harness) allMotionRequested() bool {
	text := h.text()
	return strings.LastIndex(text, "\x1b[?1003h") > strings.LastIndex(text, "\x1b[?1003l")
}

func (h *harness) keysFile() string {
	b, _ := os.ReadFile(h.scratch + "/keys")
	return string(b)
}

// findTitle locates a tile's title text by its window ID and returns the cell
// just before the '@': the marker cell (a space, or the selected or focused
// marker), which is where the title bar's text begins.
func (s *screen) findTitle(window string) (int, int, bool) {
	x, y, ok := s.find(window + " ")
	return x - 1, y, ok
}

// tileOrigin returns the terminal cell of a tile's title text start ('@').
func (s *screen) title(t *testing.T, window string) (int, int) {
	t.Helper()
	x, y, ok := s.findTitle(window)
	if !ok {
		t.Fatalf("no title for %s on screen", window)
	}
	return x + 1, y
}

// Bob runs tmux with mouse on, where tmux itself sits between the terminal and
// the map; off is the plain pass-through. Both must give the same result.
func TestMouseGesturesEndToEnd(t *testing.T) {
	for _, mouse := range []string{"off", "on"} {
		t.Run("tmux mouse "+mouse, func(t *testing.T) { mouseGestures(t, mouse) })
	}
}

func mouseGestures(t *testing.T, mouse string) {
	h := newHarness(t)
	h.must(t, "set-option", "-g", "mouse", mouse)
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
	// The selected card is the one with the heavy double frame.
	isSelected := func(w string) bool {
		_, glyph, _, ok := s.looks(w)
		return ok && glyph == frameSelected.v
	}
	size := func(w string) string {
		return h.must(t, "display-message", "-p", "-t", h.c.Session+":"+w, "#{window_width}x#{window_height}")
	}
	native := h.geometry(t)

	// Move: drag card 1's title bar five columns right and three rows down.
	tx, ty := s.title(t, h.windows[1])
	h.dragTo(tx+20, ty, tx+25, ty+3, true)
	eventually(t, "card moved by the title-bar drag", func() bool {
		x, y := 0, 0
		if a, b, ok := s.findTitle(h.windows[1]); ok {
			x, y = a+1, b
		}
		return x == tx+5 && y == ty+3
	})
	eventually(t, "dragging a title bar selects the card", func() bool { return isSelected(h.windows[1]) })

	// Resize: card 2's corner handle, 10 columns and 4 rows smaller. The frame
	// previews the new size during the drag and keeps it at release; the window
	// itself stays exactly as it was throughout.
	rx, ry := s.title(t, h.windows[2])
	cornerX, cornerY := rx+56, ry+17 // content is 57x16 at first; the frame adds a border and the title row
	if got := s.char(cornerX, cornerY); got != resizeHandle {
		t.Fatalf("no resize handle at (%d,%d): %q", cornerX, cornerY, got)
	}
	before := size(h.windows[2])
	h.dragTo(cornerX, cornerY, cornerX-10, cornerY-4, false)
	eventually(t, "frame previews the new size", func() bool { return s.char(cornerX-10, cornerY-4) == resizeHandle })
	if got := size(h.windows[2]); got != before {
		t.Fatalf("window changed mid-drag: %s -> %s", before, got)
	}
	h.sgr(0, cornerX-10, cornerY-4, true)
	eventually(t, "card keeps the new size at release", func() bool {
		s.sync()
		return s.char(cornerX-10, cornerY-4) == resizeHandle && s.char(cornerX, cornerY) != resizeHandle
	})
	time.Sleep(300 * time.Millisecond)
	if got := size(h.windows[2]); got != before {
		t.Fatalf("resizing the card resized the window: %s -> %s", before, got)
	}

	// Pan: drag empty canvas (the sixth slot) right and down; the cards follow the hand.
	px, py := s.title(t, h.windows[3])
	h.dragTo(150, 40, 157, 42, true)
	eventually(t, "canvas panned by the drag", func() bool {
		x, y, ok := s.findTitle(h.windows[3])
		return ok && x+1 == px+7 && y == py+2
	})

	// Selection: a click on a card's body selects it and reaches nothing behind it,
	// not even with a program asking for the mouse (card 0 turned all reporting on).
	fx, fy := s.title(t, h.windows[0])
	x, y := fx-1+5, fy+1+3
	h.click(x, y)
	eventually(t, "click selected the card", func() bool { return isSelected(h.windows[0]) })
	h.dragTo(x, y+1, x+4, y+3, true) // a body drag pans (a drag on a selected body too)
	h.sgr(35, x, y, false)           // hover
	h.sgr(64, x, y, false)           // wheel: zooms the map
	eventually(t, "wheel over a selected card zooms", func() bool { _, _, ok := s.findBar("125%"); return ok })
	time.Sleep(200 * time.Millisecond)
	if k := h.keysFile(); k != "" {
		t.Fatalf("mouse events on a card reached the program: %q", k)
	}

	// A click on empty canvas selects nothing.
	h.click(150, 40)
	eventually(t, "a click on empty canvas selects nothing", func() bool { return !isSelected(h.windows[0]) })

	// The palette holds the exits; Quit is in it.
	h.paletteChoose(t, s, "Quit to tmux")
	h.eventuallyDiagnosed(t, "clean exit after clicking Quit", func() bool { return h.host() == "" && h.leftovers() == "" })
	if h.identity() != h.identities {
		t.Fatal("identity changed")
	}
	if got := h.geometry(t); got != native {
		t.Fatalf("a gesture changed a window:\n%s\nwas:\n%s", got, native)
	}
}
