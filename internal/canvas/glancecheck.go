package canvas

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// `tireless-watcher glance-check [-t pane]` (glance-check, 2026-11-28, from the Fable
// review's section 4 and the workers' "Glance skill" notes): it shows a writer how the
// map reads its pane's glance file, so an agent in a pane, which cannot open the map and
// look, can check its own glance. It prints the file's path and time, each badge and row
// as the map parsed it (role, mark, head and body), what the map ignores and why, and the
// map's own drawing of a box about glanceCheckWidth cells wide and of a far card.
//
// It reads with the map's parser (parseGlanceFile, parseGlanceEntry) and draws with the
// map's renderer (a one-card Model), so it cannot disagree with the map. It is read-only:
// its one tmux call is the one glance-path makes (paneGlanceFile), and it makes no
// directory. The pane's options, which win over its file, need tmux calls of their own,
// so it names them rather than reading them.

const (
	glanceCheckWidth = 30   // the box the check draws: a pane's box is often about this wide
	glanceCheckFar   = 0.33 // the far card's zoom: only the badge line shows there
)

func runGlanceCheck(args []string, out io.Writer) error {
	path, since, err := paneGlanceFile(args, "usage: tireless-watcher glance-check [-t pane]")
	if err != nil {
		return err
	}
	return checkGlance(out, path, since, time.Now())
}

// checkGlance prints the check of the file at path for a server that started at since
// (zero: unknown), as of now. A missing or unreadable file, or one the map ignores, is an
// error after the report, so a script can test the exit status.
func checkGlance(out io.Writer, path string, since, now time.Time) error {
	w := &checkWriter{out: out}
	w.line("file     %s", path)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		w.line("         no file: the box shows the pane's command and directory")
		return w.done(fmt.Errorf("no glance file at %s", path))
	}
	if err != nil {
		return w.done(err)
	}
	if !info.Mode().IsRegular() {
		return w.done(fmt.Errorf("%s is not a regular file: the map reads none", path))
	}
	mod := info.ModTime()
	age := now.Sub(mod)
	ageNote := "fresh"
	if a := glanceAge(age); a != "" {
		ageNote = "the box shows " + a
	}
	w.line("written  %s, %s ago (%s; the box shows the age from %s)", mod.Format("15:04:05"), roughAge(age), ageNote, shortDur(glanceStale))
	w.line("size     %d bytes", info.Size())
	if !since.IsZero() && mod.Before(since) {
		w.line("ignored  the file is older than the tmux server (started %s): an earlier server's", since.Format("15:04:05"))
		return w.done(fmt.Errorf("the map ignores %s: older than its server", path))
	}
	f, err := os.Open(path)
	if err != nil {
		return w.done(err)
	}
	b, err := io.ReadAll(io.LimitReader(f, glanceFileCap+1))
	f.Close()
	if err != nil {
		return w.done(err)
	}
	var ignored []string
	if len(b) > glanceFileCap {
		b = b[:glanceFileCap]
		ignored = append(ignored, fmt.Sprintf("everything after the first %d bytes: the map reads no more", glanceFileCap))
	}
	text := string(b)
	far, mid := parseGlanceFile(text)
	ignored = append(ignored, fileNotes(text)...)
	farIgnored := w.entries("badge line (line 1)", far, glanceFarEntries, glanceFarCells, "badge")
	midIgnored := w.entries("list (lines 2 on)", mid, glanceMidRows, glanceMidCells, "row")
	ignored = append(ignored, farIgnored...)
	ignored = append(ignored, midIgnored...)
	w.line("")
	if len(ignored) == 0 {
		w.line("ignored  nothing")
	} else {
		w.line("ignored or changed")
		for _, s := range ignored {
			w.line("  %s", s)
		}
	}
	w.line("options  not read here: @tw-glance-far or @tw-glance-mid on the pane (any scope) win over the file")
	p := Pane{ID: "%0", GlanceFar: far, GlanceMid: mid, GlanceFile: true, GlanceAge: glanceAge(age)}
	p.readGlance()
	if p.Glance == nil {
		w.line("")
		w.line("drawn    nothing: no entry has text, so the box shows the pane's command and directory")
		return w.done(fmt.Errorf("%s holds no glance", path))
	}
	w.line("")
	w.line("box, %d cells wide (mid zoom; an active pane's head row starts with ▸):", glanceCheckWidth)
	for _, r := range glanceCheckDraw(p, paneOfPath(path), false) {
		w.line("  %s", r)
	}
	w.line("")
	w.line("far card (%d%%, a 59-by-22 window's card): the badge line alone, badges dropping from its end", roundi(glanceCheckFar*100))
	for _, r := range glanceCheckDraw(p, paneOfPath(path), true) {
		w.line("  %s", r)
	}
	return w.done(nil)
}

// entries prints the entries of one part (the badge line or the list) as the map parses
// them, and returns what it ignores of them.
func (w *checkWriter) entries(title, v string, keep, width int, what string) (ignored []string) {
	parsed, more := parseGlanceEntries(v, keep, width)
	w.line("")
	if len(parsed) == 0 {
		w.line("%s: none", title)
	} else {
		w.line("%s: %d", title, len(parsed))
	}
	n := 0
	for rest := v; rest != ""; {
		var piece string
		piece, rest, _ = strings.Cut(rest, ";")
		e, ok := parseGlanceEntry(piece, width)
		if !ok {
			if strings.TrimSpace(piece) != "" {
				ignored = append(ignored, fmt.Sprintf("%s %q: no text after its role", what, piece))
			}
			continue
		}
		n++
		if n > keep {
			continue // counted below
		}
		w.line("  %2d  %s", n, entryText(e))
		word, body, colon := strings.Cut(piece, ":")
		if !colon {
			body = piece
		}
		switch {
		case !colon:
			ignored = append(ignored, fmt.Sprintf("%s %d %q: no colon, so it has no role and draws plain", what, n, piece))
		case e.role == glancePlain:
			ignored = append(ignored, fmt.Sprintf("%s %d: role %q is not one of %s, so it draws plain", what, n, strings.TrimSpace(word), roleWords()))
		}
		if full := strings.Join(strings.Fields(cleanTitle(ansi.Strip(body))), " "); ansi.StringWidth(full) > width {
			ignored = append(ignored, fmt.Sprintf("%s %d: cut to %d cells (it has %d)", what, n, width, ansi.StringWidth(full)))
		}
	}
	if more > 0 {
		if what == "badge" {
			ignored = append(ignored, fmt.Sprintf("%d badges after the first %d: the map keeps no more", more, keep))
		} else {
			ignored = append(ignored, fmt.Sprintf("%d rows after the first %d: not drawn, counted in the last row's +N", more, keep))
		}
	}
	return ignored
}

// entryText is one parsed entry: its role, its mark (its own or the role's default) and
// its text, or its head and body.
func entryText(e glanceEntry) string {
	role := "label"
	switch {
	case e.role == glancePlain:
		role = "plain"
	case e.role >= glanceOK:
		role = glanceRoleInfo[e.role].name
	}
	s := fmt.Sprintf("%-5s", role)
	switch mark, _ := e.markOf(); {
	case e.mark != "":
		s += fmt.Sprintf("  mark %s", mark)
	case mark != "":
		s += fmt.Sprintf("  mark %s (the role's)", mark)
	}
	if e.head != "" {
		return s + fmt.Sprintf("  head %q (%s)  body %q", e.head, cellsOf(e.headW), e.body)
	}
	return s + fmt.Sprintf("  text %q (%s)", e.text, cellsOf(e.textW))
}

func cellsOf(n int) string {
	if n == 1 {
		return "1 cell"
	}
	return strconv.Itoa(n) + " cells"
}

func roleWords() string {
	var ws []string
	for r := glanceOK; r < nGlanceRoles; r++ {
		ws = append(ws, glanceRoleInfo[r].name)
	}
	return strings.Join(ws, " ") + " or empty"
}

// fileNotes is what parseGlanceFile drops or changes in a file's text, by line.
func fileNotes(text string) (notes []string) {
	if !utf8.ValidString(text) {
		notes = append(notes, "bytes that are not UTF-8: dropped")
	}
	lines := strings.Split(strings.ToValidUTF8(text, ""), "\n")
	for i, l := range lines {
		l = strings.TrimSuffix(l, "\r")
		if strings.ContainsFunc(l, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			notes = append(notes, fmt.Sprintf("line %d: control characters, drawn as spaces", i+1))
		}
		switch {
		case i == 0 && strings.TrimSpace(l) == "":
			notes = append(notes, "line 1 is empty: no badge line")
		case i > 0 && strings.TrimSpace(l) == "" && i < len(lines)-1:
			notes = append(notes, fmt.Sprintf("line %d: blank, skipped", i+1))
		case i > 0 && strings.Count(l, ";") > 0:
			notes = append(notes, fmt.Sprintf("line %d: \";\" splits it into %d rows", i+1, strings.Count(l, ";")+1))
		}
	}
	return notes
}

// glanceCheckDraw is the map's drawing of a window with the one pane p, as a box about
// glanceCheckWidth cells wide, or as a far card: the card's rows alone, its left margin cut.
func glanceCheckDraw(p Pane, id string, far bool) []string {
	rows := max(minMidH, 4+len(p.Glance.mid))
	p.X, p.Y, p.Width, p.Height = 0, 0, glanceCheckWidth, rows
	tile := &Tile{ID: "@0", Name: "pane " + id, Win: Size{glanceCheckWidth, rows}, Panes: []Pane{p}}
	tile.Layout.Geometry.Reference = Size{glanceCheckWidth, rows}
	z := 1.0
	if far {
		tile.Layout.Geometry.Reference = Size{59, 22} // the guide's card: far at 33%
		z = glanceCheckFar
	}
	tile.Layout.Geometry.Position = Point{1, 1}
	tile.Layout.Z = 1
	tile.Sig = Signals{Known: true}
	tile.Dirty = true
	m := &Model{Width: glanceCheckWidth + 40, Height: rows + 8, Selected: -1, Dirty: true, columns: 3, tileSize: Size{50, 16}}
	m.Tiles = []*Tile{tile}
	m.zoomTo(z, 0, 0)
	m.relayout()
	m.markAll()
	m.compose()
	var out []string
	for i, r := range strings.Split(ansi.Strip(m.view), "\n") {
		if r = strings.TrimRight(r, " "); i > 0 && r != "" { // row 0 is the map's bar
			out = append(out, r)
		}
	}
	cut := -1
	for _, r := range out {
		if n := len(r) - len(strings.TrimLeft(r, " ")); cut < 0 || n < cut {
			cut = n
		}
	}
	for i := range out {
		out[i] = out[i][max(cut, 0):]
	}
	return out
}

// paneOfPath is the pane ID a glance file's name is.
func paneOfPath(path string) string { return filepath.Base(path) }

// roughAge is d as a reader says it: seconds, then whole minutes, hours and days.
func roughAge(d time.Duration) string {
	switch {
	case d < 0:
		return "0s (its time is ahead of the clock)"
	case d < time.Minute:
		return strconv.Itoa(int(d/time.Second)) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + "d"
}

func shortDur(d time.Duration) string { return strconv.Itoa(int(d/time.Minute)) + "m" }

// checkWriter writes the report's lines and keeps the first write error.
type checkWriter struct {
	out io.Writer
	err error
}

func (w *checkWriter) line(format string, a ...any) {
	if w.err == nil {
		_, w.err = fmt.Fprintf(w.out, format+"\n", a...)
	}
}

func (w *checkWriter) done(err error) error {
	if err != nil {
		return err
	}
	return w.err
}
