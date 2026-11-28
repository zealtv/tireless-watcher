package canvas

import (
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// openKeyTable shows the key table. Any key or click closes it, as it does the
// launch help (the same popup, with other text).
func (m *Model) openKeyTable() {
	m.helpOpen, m.helpKeys = true, true
	m.markAll()
}

// The compact explanation shown at launch. At the narrowest terminal the map runs in
// (40x12) it wraps to seven lines, which with the popup's border, title and prompt is
// all the 12 rows have room for (TestLaunchHelpFitsTheSmallestTerminal). Since the bar's
// (^+]) hint and the menu's footer went (Bob, 2026-11-21), this is where the palette's key is taught.
const helpText = "> the palette; s or ◧ the sidebar. Click selects a card, double-click enters its window. Drag to pan, scroll to zoom. Title: drag moves, right-click renames or kills. Corner: resize. Keys: hjkl, Enter, / filter, ?."

func helpLines(width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(helpText) {
		if line != "" && len(line)+1+len(word) > width {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	return append(lines, line)
}

// The key table ? shows is the action table's rows (keyTableRows, actions.go): the map's
// keys, one row each (fill-fit-focus, Bob, 2026-11-26: "?" shows the key table). The
// key table in docs/reference.md is the full one, and a test holds it to the same rows.

// keyTableLines lays the table out in width columns: the keys, then what they do
// (wrapped under it when it does not fit beside them). With less than fits it
// ends in an ellipsis, since the smallest terminal has 12 rows.
func keyTableLines(width, rows int) []string {
	kw := 0
	table := keyTableRows()
	for _, r := range table {
		kw = max(kw, ansi.StringWidth(r[0]))
	}
	kw = min(kw, width/2)
	var lines []string
	for _, r := range table {
		keys := r[0] + strings.Repeat(" ", max(0, kw+2-ansi.StringWidth(r[0])))
		lines = append(lines, ansi.Truncate(keys+r[1], width, "…"))
	}
	if len(lines) > rows {
		lines = append(lines[:max(0, rows-1)], "… (a taller terminal shows more)")
		lines[len(lines)-1] = ansi.Truncate(lines[len(lines)-1], width, "…")
	}
	return lines
}

func (m *Model) drawHelp(screen *uv.Buffer) {
	w := min(62, m.Width-2)
	title := "Map controls"
	var lines []string
	if m.helpKeys {
		title = "Keys"
		w = min(70, m.Width-2)
		lines = keyTableLines(w-4, max(1, m.Height-6))
	} else {
		lines = helpLines(w - 4)
	}
	h := len(lines) + 5
	x0, y0 := (m.Width-w)/2, (m.Height-h)/2
	body := uv.Style{Fg: colourOf("252"), Bg: colourOf("235")}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			put(screen, x0+x, y0+y, " ", body)
		}
	}
	for x := 1; x < w-1; x++ {
		put(screen, x0+x, y0, "─", body)
		put(screen, x0+x, y0+h-1, "─", body)
	}
	for y := 1; y < h-1; y++ {
		put(screen, x0, y0+y, "│", body)
		put(screen, x0+w-1, y0+y, "│", body)
	}
	put(screen, x0, y0, "┌", body)
	put(screen, x0+w-1, y0, "┐", body)
	put(screen, x0, y0+h-1, "└", body)
	put(screen, x0+w-1, y0+h-1, "┘", body)
	putString(screen, x0+2, y0+1, title, body, x0+w-2)
	for i, line := range lines {
		putString(screen, x0+2, y0+2+i, line, body, x0+w-2)
	}
	putString(screen, x0+2, y0+h-2, "Click or press any key to close", body, x0+w-2)
}
