package canvas

import (
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// lineEdit is the map's one single-line text editor: the rename input in the title-bar
// popup and the command palette's query both use it (palette-replaces-menu, 2026-11-26;
// it is the rename input's editing, moved here, so the palette adds no third editor).
// The `/` filter keeps its own append-and-backspace input: it has no text cursor to move
// and its text lives in the bar.
//
// Keys: ← → (Ctrl+B, Ctrl+F) move, Home End (Ctrl+A, Ctrl+E) jump, Backspace and Delete
// (Ctrl+D) remove, Ctrl+U cuts to the start, Ctrl+K to the end. Printable runes insert
// at the cursor, up to limit runes (zero means no cap).
type lineEdit struct {
	text  []rune
	pos   int // the text cursor, in runes
	limit int
}

// set replaces the text, with the cursor after it.
func (l *lineEdit) set(s string) {
	l.text = []rune(s)
	l.pos = len(l.text)
}

func (l *lineEdit) String() string { return string(l.text) }

// key edits for k and reports whether it was an editing key. Enter, Esc, the up and down
// arrows and anything else go back to the caller untouched.
func (l *lineEdit) key(k tea.KeyMsg) bool {
	switch k.Type {
	case tea.KeyLeft, tea.KeyCtrlB:
		l.pos = max(0, l.pos-1)
	case tea.KeyRight, tea.KeyCtrlF:
		l.pos = min(len(l.text), l.pos+1)
	case tea.KeyHome, tea.KeyCtrlA:
		l.pos = 0
	case tea.KeyEnd, tea.KeyCtrlE:
		l.pos = len(l.text)
	case tea.KeyBackspace:
		if l.pos > 0 {
			l.text = append(l.text[:l.pos-1], l.text[l.pos:]...)
			l.pos--
		}
	case tea.KeyDelete, tea.KeyCtrlD:
		if l.pos < len(l.text) {
			l.text = append(l.text[:l.pos], l.text[l.pos+1:]...)
		}
	case tea.KeyCtrlU:
		l.text, l.pos = l.text[l.pos:], 0
	case tea.KeyCtrlK:
		l.text = l.text[:l.pos]
	case tea.KeySpace, tea.KeyRunes: // a space key carries its own rune
		if k.Alt {
			return true // an Alt chord types nothing, and does nothing else
		}
		for _, r := range k.Runes {
			if unicode.IsPrint(r) && (l.limit == 0 || len(l.text) < l.limit) {
				l.text = append(l.text[:l.pos], append([]rune{r}, l.text[l.pos:]...)...)
				l.pos++
			}
		}
	default:
		return false
	}
	return true
}

// drawLine paints the text on one row, in a field `width` cells wide, with the text cursor
// as an inverted cell. A text longer than the field scrolls so the cursor stays in view.
func drawLine(screen *uv.Buffer, x, y, width int, l *lineEdit, field, caret uv.Style) {
	for i := 0; i < width; i++ {
		put(screen, x+i, y, " ", field)
	}
	// Start far enough along that the cursor cell fits at the right.
	start := 0
	for start < l.pos && ansi.StringWidth(string(l.text[start:l.pos]))+1 > width {
		start++
	}
	col := 0
	for i := start; i <= len(l.text); i++ {
		style, cell := field, " "
		if i == l.pos {
			style = caret
		}
		if i < len(l.text) {
			cell = string(l.text[i])
		}
		cw := max(1, ansi.StringWidth(cell))
		if col+cw > width {
			break
		}
		t := uv.Cell{Content: cell, Width: cw, Style: style}
		screen.SetCell(x+col, y, &t)
		col += cw
	}
}
