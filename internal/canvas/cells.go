package canvas

import (
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

type rect struct{ x, y, w, h int }

func (r rect) contains(x, y int) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

// putString draws s from (x, y) one grapheme at a time and stops at limit.
func putString(b *uv.Buffer, x, y int, s string, style uv.Style, limit int) int {
	for len(s) > 0 {
		cluster, width := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		s = s[len(cluster):]
		if x+width > limit {
			break
		}
		if width > 0 {
			b.SetCell(x, y, &uv.Cell{Content: cluster, Width: width, Style: style})
		}
		x += width
	}
	return x
}
