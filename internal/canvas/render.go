package canvas

import (
	"fmt"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func put(b *uv.Buffer, x, y int, s string, style uv.Style) {
	b.SetCell(x, y, &uv.Cell{Content: s, Width: 1, Style: style})
}

// content is the size the frame draws for the card's content: its displayed size,
// or the proposed one while a resize drag is in progress.
func (t *Tile) content() Size {
	if t.Preview != nil {
		return *t.Preview
	}
	if t.disp.Width > 0 {
		return t.disp
	}
	return t.Layout.Geometry.Reference
}

// asRect says the card is drawn far: a labelled status rectangle, zoomed out
// below the minimum for its panes to read (see level, cardview.go).
func (t *Tile) asRect() bool { return t.far }

// frameSize is the whole card: content plus a border on each side and a title
// bar row above the content. Chrome drawing (cache) and hit-testing (hitTest)
// both derive from it, so they cannot drift apart.
func (t *Tile) frameSize() Size {
	if t.far {
		return t.rectSize
	}
	c := t.content()
	return Size{c.Width + 2, c.Height + 3}
}

// resizeHandle is the glyph drawn in the bottom-right corner.
const resizeHandle = "◢"

// cache draws a mid card: its frame in the colours of its status (dimmed when dim
// is set, which is for unselected cards while another card is selected) and,
// inside it, the window's panes as boxes (drawPanes).
func (t *Tile) cache(selected, dim bool) {
	w, h := t.content().Width, t.content().Height
	t.Cache.Resize(w+2, h+3)
	ch := chromeFor(t.Status, selected, dim)
	if t.member && !selected {
		// A member of the selection set (set.go): not dimmed, with the primary's marker
		// in outline and a heavy frame between its thin and double ones.
		ch.Frame, ch.Mark = frameMember, markMember
	}
	style := uv.Style{Fg: ch.Fill}
	for x := 0; x < w+2; x++ {
		put(&t.Cache, x, 0, ch.Frame.h, style)
		put(&t.Cache, x, h+2, ch.Frame.h, style)
	}
	for y := 1; y < h+2; y++ {
		put(&t.Cache, 0, y, ch.Frame.v, style)
		put(&t.Cache, w+1, y, ch.Frame.v, style)
	}
	for _, p := range []struct {
		x, y int
		s    string
	}{{0, 0, ch.Frame.tl}, {w + 1, 0, ch.Frame.tr}, {0, h + 2, ch.Frame.bl}, {w + 1, h + 2, resizeHandle}} {
		put(&t.Cache, p.x, p.y, p.s, style)
	}
	// Names can contain wide characters or terminal controls. Decode a sanitized,
	// width-limited title into cells via x/ansi's grapheme iterator. The title bar
	// carries the status colour; a right-aligned label repeats the status in words
	// so it reads without colour and where tiles overlap.
	bar := uv.Style{Bg: ch.Fill, Fg: ch.Text, Attrs: uv.AttrBold}
	for x := 0; x < w; x++ {
		put(&t.Cache, x+1, 1, " ", bar)
	}
	room := w
	if label, _ := barLabel(ch, w); label != "" {
		// The longest label that leaves the title half the bar; the bare status
		// mark always shows. Text it leaves out goes into the boxes (paneBody).
		label = " " + label + " "
		room = w - ansi.StringWidth(label)
		putString(&t.Cache, 1+room, 1, label, bar, w+1)
	}
	title := t.titleText(ch.Mark, room)
	x := 0
	for len(title) > 0 {
		cluster, width := ansi.FirstGraphemeCluster(title, ansi.GraphemeWidth)
		rest := title[len(cluster):]
		if x+width > room {
			break
		}
		if width > 0 {
			t.Cache.SetCell(x+1, 1, &uv.Cell{Content: cluster, Width: width, Style: bar})
		}
		x += width
		title = rest
	}
	t.drawPanes(selected, dim)
	t.Dirty = false
}
func cleanTitle(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, s)
}
func (m *Model) visible(t *Tile) bool {
	if t.Layout.OffMap {
		return false
	}
	s := t.frameSize()
	w, h := m.canvasSize()
	return t.at.X+s.Width > 0 && t.at.Y+s.Height > 0 && t.at.X < w && t.at.Y < h
}

// cacheRect draws a far card, one zoomed out below the minimum: a rectangle in its
// status colour with a title on its top row, in a darker shade like a title bar:
// the window's ID and name from the left, truncated before the status mark, which
// sits at the right end of that row. Below it, the body shows the window's meters
// and the status text the title row has no room for (drawFarBody, meters.go). It
// costs nothing until its status or panes change.
// It can still be selected for native entry.
//
// Neighbours of one colour must stay apart at any zoom, so the last column and the
// last row are left empty (when the rectangle is big enough to spare them), and the
// darker title row marks the top of each.
func (t *Tile) cacheRect(dim bool) {
	w, h := t.rectSize.Width, t.rectSize.Height
	t.Cache.Resize(w, h)
	ch := chromeFor(t.Status, false, dim)
	bw, bh := w, h
	if w >= 4 {
		bw = w - 1
	}
	if h >= 3 {
		bh = h - 1
	}
	body := uv.Style{Bg: ch.Fill, Fg: ch.Text}
	titleFill := darken(ch.Fill, 0.8)
	titleText := ch.Text
	if light := colourOf("252"); contrast(titleText, titleFill) < contrast(light, titleFill) {
		titleText = light
	}
	title := uv.Style{Bg: titleFill, Fg: titleText, Attrs: uv.AttrBold}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			switch {
			case x >= bw || y >= bh:
				put(&t.Cache, x, y, " ", uv.Style{})
			case y == 0:
				put(&t.Cache, x, y, " ", title)
			default:
				put(&t.Cache, x, y, " ", body)
			}
		}
	}
	room := bw - 2
	if mw := ansi.StringWidth(ch.Glyph); ch.Glyph != "" && room >= mw+4 {
		putString(&t.Cache, bw-1-mw, 0, ch.Glyph, title, bw)
		room -= mw + 1
	}
	// With a set, a far card has no frame to tell its primary from its members: the title
	// row carries the same markers as a near card's (◆ the primary, ◇ a member), when it
	// has room for them beside a few letters of the name (set.go). A card alone in its
	// selection draws as it always did.
	start, mark := 1, ""
	switch {
	case t.member:
		mark = markMember
	case t.setPrimary:
		mark = markSelected
	}
	if mark != "" && room >= 2+4 {
		putString(&t.Cache, 1, 0, mark, title, bw)
		start, room = 3, room-2
	}
	putString(&t.Cache, start, 0, t.titleText("", max(0, room)), title, bw)
	t.drawFar(ch, bw-2, bh-1, dim)
	t.Dirty = false
}

// blit clips complete cells. A glyph straddling either edge becomes blank;
// neither a leading wide cell nor an orphan continuation reaches the canvas.
func blit(dst, src *uv.Buffer, dx, dy, left, top, right, bottom int) {
	for y := max(0, top-dy); y < min(src.Height(), bottom-dy); y++ {
		for x := max(0, left-dx); x < min(src.Width(), right-dx); x++ {
			c := src.CellAt(x, y)
			if c == nil || c.Width == 0 {
				continue
			}
			if dx+x+c.Width > right {
				continue
			}
			dst.SetCell(dx+x, dy+y, c)
		}
	}
}

// The least terminal the map draws in; under it only a notice shows (review M1).
const minWidth, minHeight = 40, 12

// smallView is the whole screen while the terminal is under the minimum: the cards
// need room, so say what is needed and keep running.
func (m *Model) smallView() string {
	lines := []string{"Terminal too small", fmt.Sprintf("%dx%d now, %dx%d needed", m.Width, m.Height, minWidth, minHeight), "> then q, Enter: quit to tmux"}
	var out []string
	for i := 0; i < m.Height && i < len(lines); i++ {
		out = append(out, ansi.Truncate(lines[i], m.Width, ""))
	}
	return strings.Join(out, "\n")
}

func (m *Model) compose() {
	if m.small {
		m.view, m.Dirty = m.smallView(), false
		return
	}
	if m.Width == 0 || m.Height < 2 {
		return
	}
	m.relayout()
	m.refreshStatuses()
	m.syncOrigins()
	dirty := m.Dirty
	for i, t := range m.Tiles {
		if m.visible(t) && t.Dirty {
			t.member, t.setPrimary = m.inSet(t), len(m.set) > 0 && i == m.Selected
			dim := m.dims(t)
			if t.member && !m.filtering() {
				dim = false // a member stands out with the primary, unless the filter says it does not match
			}
			switch {
			case t.asRect():
				t.cacheRect(dim && i != m.Selected)
			default:
				t.cache(i == m.Selected, dim)
			}
			dirty = true
		}
	}
	if !dirty {
		return
	}
	m.sidebarSync() // the list this frame draws, and the one a click is tested against until the next
	var screen uv.Buffer
	screen.Resize(m.Width, m.Height)
	for _, t := range m.drawOrder() {
		if !m.visible(t) {
			continue
		}
		sx, sy := m.fromCanvas(t.at.X, t.at.Y)
		cx, cy, cw, ch := m.canvasRect()
		blit(&screen, &t.Cache, sx, sy, cx, cy, cx+cw, cy+ch)
	}
	m.drawSidebar(&screen)
	m.drawBar(&screen)
	if m.pal.open {
		m.drawPalette(&screen)
	}
	if m.tmenu.open {
		m.drawTileMenu(&screen)
	}
	if m.helpOpen {
		m.drawHelp(&screen)
	}
	m.view = screen.Render()
	m.Dirty = false
}

// dims says whether a card is drawn dimmed. While the / filter has text, the cards
// that do not match are; otherwise, while any card is selected, the others are, so
// the selected one stands out. (A selected card is never dimmed: chromeFor.)
func (m *Model) dims(t *Tile) bool {
	if m.filtering() {
		return !m.matches(t)
	}
	return m.selected() != nil
}

// titleParts splits a card's title into what always shows (the lead: state marks and
// the window's ID), the window's name, which may be shortened (title.go), and the
// tail that goes first when the title does not fit.
// shownName is the window's name as the map draws it (a card's title, the sidebar, the
// palette). tmux names a window after its command until someone renames it, so Claude Code
// started with no name gives a window called "2.1.332". A version is no name (Bob,
// 2026-11-27: "i don't know what 2.1.332 is"): where the map knows the active pane's
// program, the window shows that name instead ("claude"). The name in tmux, and the one
// the filter and the rename prompt read, stay as they are.
func (t *Tile) shownName() string {
	name := ansi.Strip(t.Name)
	if !isVersion(name) || len(t.Panes) == 0 {
		return name
	}
	p := &t.Panes[0]
	for i := range t.Panes {
		if t.Panes[i].Active {
			p = &t.Panes[i]
			break
		}
	}
	if program := programName(p); program != "" {
		return program
	}
	return name
}

func (t *Tile) titleParts() (lead, name, tail string) {
	lead = t.ID + " "
	if t.entering {
		lead = "→ " + lead
	} else if t.first {
		lead = "↵ " + lead // the filter's first match: Enter enters it
	}
	if t.NewSpot {
		lead = "new · " + lead
	}
	if t.Zoomed {
		tail = " · zoomed"
	}
	return lead, t.shownName(), tail
}

// syncOrigins gives each card the name of its parent in the tree, which the card's
// title shortens against (shortenName), and marks a card whose parent's name changed
// for redraw. A window that declares no parent takes the root of its @tw-origin chain
// (tree.go), so a row's later windows shorten against their orchestrator, not against
// the window before them.
func (m *Model) syncOrigins() {
	f := m.family()
	for _, t := range m.Tiles {
		name := ""
		if o := f.parentOf(t); o != nil {
			name = o.Name
		}
		if name != t.originName {
			t.originName, t.Dirty = name, true
		}
	}
}
