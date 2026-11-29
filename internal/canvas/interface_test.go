package canvas

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// The interface test (one-voice-per-window): docs/interface.md lists every option the
// map reads, and an option with a value the contract says the map ignores leaves the
// card drawing as it would without the option, at every zoom.

// drawRows draws the window the rows describe as the only card of a model, at a zoom
// that draws it far, mid and near, and returns what the screen shows at each.
func drawRows(t *testing.T, rows string) []string {
	t.Helper()
	ws := parseWindows(rows)
	if len(ws) != 1 {
		t.Fatalf("%d windows from the rows", len(ws))
	}
	return drawWindow(t, ws[0])
}

// viaTmux is a value as the map's list-panes format delivers it: tmux has turned every
// control character into a space (ctrlFree, context.go) before the map sees it.
func viaTmux(v string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, v)
}

// short names a long value in a failure message.
func short(v string) string {
	if len(v) > 24 {
		return v[:24] + "…"
	}
	return v
}

// drawWindow is drawRows for a window already read.
func drawWindow(t *testing.T, w window) []string {
	t.Helper()
	var out []string
	for _, z := range []float64{0.33, 0.75, 1} {
		tile := &Tile{ID: w.ID, Name: "demo", Win: w.Size, Panes: w.Panes}
		m := cardModel(120, 44, tile)
		tile.Sig = w.Signals
		tile.observe(w.Signals, t0)
		m.clock = func() time.Time { return t0 }
		m.zoomTo(z, 0, 0)
		m.relayout()
		out = append(out, strings.Join(m.screenText(), "\n"))
	}
	return out
}

// twoPanes is a window of two panes with some of each pane's fields set, for the
// card to be drawn from.
func twoPanes(set map[field]string) string {
	first := map[field]string{fPaneID: "%1", fCommand: "claude", fTitle: "✳ Claude Code", fPath: "/work/tw"}
	second := map[field]string{fPaneID: "%2", fCommand: "zsh", fPath: "/tmp"}
	for k, v := range set {
		first[k] = v
	}
	return paneRow(first) + "\n" + paneRow(second)
}

// Values the contract says the map ignores, per option.
var ignoredValues = []struct {
	option  string
	field   field
	base    map[field]string // fields the option needs beside it to matter
	ignored []string
}{
	{"@tw_status", fStatus, map[field]string{fStatusText: "some text", fNote: "a note"},
		[]string{"", " ", "waiting", "working on it", "1", "wait now", "\x1b[31mwait", "w\x01ait", "#{pane_id}", strings.Repeat("x", 5000), "wait;work"}},
	{"@tw_status_text", fStatusText, nil, // text without a state shows nothing
		[]string{"", " ", "\t\n", "\x01\x02"}},
	{"@tw_status_at", fStatusAt, map[field]string{fStatus: "work", fStatusText: "x"},
		[]string{"", "abc", "-5", "0", "99999999999999999999", "1e9", "12:30", "\x1b[31m1", "1 2", strings.Repeat("9", 400)}},
	{"@tw_note", fNote, nil, []string{"", " ", "\t\n", "\x01\x02"}},
	// A sleep with no readable wake time reads "asleep": the card of a sleep with no option.
	{"@tw_wake", fWake, map[field]string{fStatus: "sleep", fNote: "resting"},
		[]string{"", " ", "abc", "-5", "0", "99999999999999999999", "1e9", "12:30", "tomorrow", "\x1b[31m1", "1 2", "2026-13-45T25:61:00Z", strings.Repeat("9", 400)}},
	{"@tw-meters", fMeters, nil,
		[]string{"", "garbage", "5h=4;wk:x:y;:3;a:200", ";;;", "a:b", "a:101", "a:-1", "::", "a:1:2:3", "\x1b[31m", strings.Repeat(";", 5000)}},
	// Values the parser keeps no entry from: the card is the card with no option.
	{"@tw-glance-far", fGlanceFar, nil,
		[]string{"", " ", ";", ";;", ";;;", ":", "ok:", "ok: ;busy:\t;:", "\t\n", "\x01\x02", strings.Repeat(";", 5000)}},
	{"@tw-glance-mid", fGlanceMid, nil,
		[]string{"", " ", ";", ";;", ";;;", ":", "ok:", "ok: ;busy:\t;:", "\t\n", "\x01\x02", strings.Repeat(";", 5000)}},
	{"@tw-idle", fIdle, nil, []string{"", " ", "\t\n", "\x01\x02"}},
	{"@tw-widget", fWidget, nil, []string{"", " ", "\t", "  \t  "}},
	// Read by the origin, place and focus logic rather than drawn; their garbage is
	// checked below, where each is read.
}

// The card with a value the contract ignores is the card without the option.
func TestIgnoredOptionValuesLeaveTheCardAsItWas(t *testing.T) {
	for _, c := range ignoredValues {
		t.Run(c.option, func(t *testing.T) {
			base := map[field]string{}
			for k, v := range c.base {
				base[k] = v
			}
			// The reference is the option unset, and for text with no state, no state.
			want := drawRows(t, twoPanes(base))
			if c.option == "@tw_status_text" || c.option == "@tw_note" {
				want = drawRows(t, twoPanes(nil))
			}
			for _, v := range c.ignored {
				set := map[field]string{}
				for k, val := range base {
					set[k] = val
				}
				set[c.field] = viaTmux(v)
				// An option whose bare-minimum partner is the state: the garbage is the option's.
				if c.option == "@tw_status" {
					set[fStatusText], set[fNote] = base[fStatusText], base[fNote]
					want = drawRows(t, twoPanes(map[field]string{fNote: base[fNote], fStatusText: base[fStatusText]}))
					if k, _ := parseHook(v, "x"); k != KindNone {
						t.Fatalf("test value %q is a valid state", v)
					}
				}
				got := drawRows(t, twoPanes(set))
				for i := range got {
					if got[i] != want[i] {
						t.Errorf("%s = %q changed the card at zoom level %d", c.option, short(v), i)
					}
				}
			}
		})
	}
}

// glanceGarbage is what the glance parser keeps from values a program might set, good
// and bad: per kept entry "role[mark] text", entries joined by " | ", then " +N more"
// for the entries beyond the cap. The one place the parser's behaviour is pinned
// (glance-in-boxes). The mark is the text's leading run of characters that are no
// letter, number or space, when it is at most two cells wide (the orchestrator's rule,
// 2026-11-27): a letter or a number is text, so "a" in "ok:a" is not one.
var glanceGarbage = []struct {
	name, in string
	keep     int // entries kept: 8 for a badge line, 16 for a list
	width    int // cells each: 16, 60
	want     string
}{
	{"empty", "", 8, 16, ""},
	{"only separators", ";;;", 8, 16, ""},
	{"colon only", ":", 8, 16, ""},
	{"role with no text", "ok:;busy: ", 8, 16, ""},
	{"no colon is plain text", "garbage", 8, 16, "plain[] garbage"},
	{"no colon, several words", "two words;three more words", 8, 16, "plain[] two words | plain[] three more words"},
	{"empty role is dim", ":loom", 8, 16, "dim[] loom"},
	{"a colon alone is a dim colon", "::", 8, 16, "dim[:]"},
	{"unknown role draws plain", "weird:thing", 8, 16, "plain[] thing"},
	{"role case and spaces ignored", " OK : done; Busy :x", 8, 16, "ok[] done | busy[] x"},
	{"mark is the first short word", "busy:◐ 2;ok:● selection-set", 8, 16, "busy[◐] 2 | ok[●] selection-set"},
	{"a word of three cells is no mark", "ok:abc d", 8, 16, "ok[] abc d"},
	{"a word of two letters is text", "ok:ab c", 8, 16, "ok[] ab c"},
	{"a mark and a count, spaced or not", "busy:◐ 2;busy:◐2;busy:◐10;busy:◐ 10", 8, 16, "busy[◐] 2 | busy[◐] 2 | busy[◐] 10 | busy[◐] 10"},
	{"a mark of two cells", "quiet:●?1;ok:✔️ done", 8, 16, "quiet[●?] 1 | ok[✔️] done"},
	{"a bare count has no mark of its own", "busy:2;ok:100", 8, 16, "busy[] 2 | ok[] 100"},
	{"a short word is text", "ok:go now", 8, 16, "ok[] go now"},
	{"punctuation leads as a mark", ":+7 more", 8, 16, "dim[+] 7 more"},
	{"a run of three cells is text", "ok:●●● x;ok:---- y", 8, 16, "ok[] ●●● x | ok[] ---- y"},
	{"mark alone", "bad:✗", 8, 16, "bad[✗]"},
	{"the first colon splits, later ones are text; a URL loses its head (write the colon)", "ok:a:b;http://x", 8, 16, "ok[] a:b | plain[//] x"},
	{"escapes and controls go", "ok:\x1b[31mred\x1b[0m \t ink;bad:a\x07b", 8, 16, "ok[] red ink | bad[] a b"},
	{"a bare escape leaves its text", "[31m", 8, 16, "plain[[] 31m"},
	{"white space squeezes", "ok:  a   b  ", 8, 16, "ok[] a b"},
	{"a long badge is cut with an ellipsis", "ok:" + strings.Repeat("x", 40), 8, 16, "ok[] " + strings.Repeat("x", 15) + "…"},
	{"a long row is cut at 60", "ok:" + strings.Repeat("y", 100), 16, 60, "ok[] " + strings.Repeat("y", 59) + "…"},
	{"wide characters count two cells", "ok:界 世界世界世界世界世界", 8, 16, "ok[] 界 世界世界世界…"},
	{"a wide word of four cells is no mark", "ok:世界 x", 8, 16, "ok[] 世界 x"},
	{"nine badges keep eight", "ok:1;ok:2;ok:3;ok:4;ok:5;ok:6;ok:7;ok:8;ok:9", 8, 16, "ok[] 1 | ok[] 2 | ok[] 3 | ok[] 4 | ok[] 5 | ok[] 6 | ok[] 7 | ok[] 8 +1 more"},
	{"seventeen rows keep sixteen", strings.TrimSuffix(strings.Repeat("ok:r;", 17), ";"), 16, 60, strings.TrimSuffix(strings.Repeat("ok[] r | ", 16), " | ") + " +1 more"},
	{"entries with no text do not count", ";;ok:a;;;bad:;ok:b", 8, 16, "ok[] a | ok[] b"},
	// glanceReadCap bytes are read: 1638 whole entries and the "ok" cut off after them,
	// which has no colon and so is plain text.
	{"a gigantic value is bounded", strings.Repeat("ok:a;", 100000), 16, 60, strings.TrimSuffix(strings.Repeat("ok[] a | ", 16), " | ") + " +1623 more"},
}

// glanceDescribe renders parsed entries as glanceGarbage's wants are written.
func glanceDescribe(es []glanceEntry, more int) string {
	names := [...]string{"dim", "plain", "ok", "busy", "hold", "bad", "other", "quiet"}
	var parts []string
	for _, e := range es {
		parts = append(parts, strings.TrimSpace(names[e.role]+"["+e.mark+"] "+e.text))
	}
	s := strings.Join(parts, " | ")
	if more > 0 {
		s += fmt.Sprintf(" +%d more", more)
	}
	return s
}

// The parser keeps what the contract says and nothing else, whatever arrives.
func TestGlanceGarbageTable(t *testing.T) {
	for _, c := range glanceGarbage {
		es, more := parseGlanceEntries(c.in, c.keep, c.width)
		if got := glanceDescribe(es, more); got != c.want {
			t.Errorf("%s: parseGlanceEntries(%.40q) = %q, want %q", c.name, c.in, got, c.want)
		}
		for _, e := range es {
			if w := ansi.StringWidth(e.mark + " " + e.text); w > c.width+1 {
				t.Errorf("%s: an entry is %d cells wide, cap %d", c.name, w, c.width)
			}
			if strings.ContainsFunc(e.mark+e.text, unicode.IsControl) {
				t.Errorf("%s: a control character survived in %+v", c.name, e)
			}
		}
	}
	// The caps are the contract's: 8 badges of 16 cells, 16 rows of 60.
	nine := strings.TrimSuffix(strings.Repeat("ok:"+strings.Repeat("b", 30)+";", 9), ";")
	if g := parseGlance(nine, nine); len(g.far) != 8 || len(g.mid) != 9 || g.midMore != 0 ||
		ansi.StringWidth(g.far[0].text) != glanceFarCells || ansi.StringWidth(g.mid[0].text) != 30 {
		t.Errorf("nine badges: %d kept of %d cells; list %d rows", len(g.far), ansi.StringWidth(g.far[0].text), len(g.mid))
	}
	seventeen := strings.TrimSuffix(strings.Repeat("ok:"+strings.Repeat("r", 90)+";", 17), ";")
	if g := parseGlance("", seventeen); len(g.mid) != 16 || g.midMore != 1 || ansi.StringWidth(g.mid[0].text) != glanceMidCells {
		t.Errorf("seventeen rows: %d kept, %d beyond, %d cells", len(g.mid), g.midMore, ansi.StringWidth(g.mid[0].text))
	}
	// parseGlance keeps nothing for a pane whose two options hold nothing.
	if g := parseGlance(";;", "ok:"); g != nil {
		t.Errorf("empty options parsed to %+v", g)
	}
	if g := parseGlance("", "ok:a"); g == nil || len(g.far) != 0 || len(g.mid) != 1 {
		t.Errorf("a list alone: %+v", g)
	}
}

// @tw-status_at: the age of a report whose stamp is garbage runs from the map's first
// sight of it, as for a report with no stamp.
func TestGarbageStampAgesFromFirstSight(t *testing.T) {
	for _, v := range []string{"abc", "-5", "0", "99999999999999999999"} {
		w := parseWindows(paneRow(map[field]string{fStatus: "work", fStatusAt: v}))[0]
		if !w.HookAt.IsZero() {
			t.Errorf("@tw_status_at %q gave the stamp %v", short(v), w.HookAt)
		}
	}
}

// Text options carry hostile text without breaking a card. tmux has already turned
// controls into spaces (viaTmux, ctrlFree); the map strips escapes and controls again
// whatever arrives, so a program or a reader of another version cannot smuggle one in.
// The card of the hostile text is the card of its plain text, and nothing a terminal
// would act on reaches the screen.
func TestHostileTextDrawsAsPlainText(t *testing.T) {
	const hostile = "ev\x1b[31mil\x07 te\txt\n#{pane_id} \x1b]0;pwned\x07 end"
	plain := cleanLine(hostile)
	if strings.ContainsFunc(plain, unicode.IsControl) {
		t.Fatalf("cleaned text %q still holds controls", plain)
	}
	for _, c := range []struct {
		option string
		set    func(p *Pane, v string)
	}{
		{"@tw_status_text", func(p *Pane, v string) { p.Status, p.StatusText = "work", v }},
		{"@tw_note", func(p *Pane, v string) { p.Status, p.Note = "wait", v }},
		{"@tw-idle", func(p *Pane, v string) { p.Idle = v }},
	} {
		t.Run(c.option, func(t *testing.T) {
			draw := func(v string) []string {
				ws := parseWindows(twoPanes(nil))
				c.set(&ws[0].Panes[0], v)
				ws[0].Signals = Signals{Known: true, Output: 1}
				ws[0].speak(time.Now())
				return drawWindow(t, ws[0])
			}
			got, want := draw(hostile), draw(plain)
			for i := range got {
				if got[i] != want[i] {
					t.Errorf("hostile %s differs from its plain text at zoom level %d", c.option, i)
				}
				if strings.ContainsAny(got[i], "\x00\x07\x1b") {
					t.Errorf("a control character reached the screen at zoom level %d", i)
				}
			}
		})
	}
}

// Garbage in the options the origin, place and focus logic read is ignored.
func TestGarbageOriginPlaceAndFocusAreIgnored(t *testing.T) {
	m := &Model{Tiles: []*Tile{{ID: "@1"}, {ID: "@2"}}}
	for _, v := range []string{"", " ", "garbage", "@", "@x", "%3", "1", "@1;@2", "@99999999999999999999", "\x1b[31m@1", "@2 "} {
		if got := m.originOf("@1", v); v == "@2 " && got == nil {
			t.Errorf("a padded window ID is still a window ID: %q", v)
		} else if v != "@2 " && got != nil {
			t.Errorf("@tw-origin %q named %s", v, got.ID)
		}
	}
	if got := m.originOf("@1", "@1"); got != nil {
		t.Error("a window is not its own origin")
	}
	// @tw-parent: the same values name nothing (the tree falls back to the window's origin
	// chain, else the top level), and so does the window's own ID; a window ID, padded or
	// not, names a parent. The word none is not among the values that name nothing: it
	// declares the window top-level (TestParentNoneDeclaresTopLevelDespiteTheOriginChain).
	for _, v := range []string{"", " ", "garbage", "@", "@x", "%3", "1", "@1;@2", "@99999999999999999999", "\x1b[31m@1", "@2"} {
		if got := parents(treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", v, ""})); got != "" {
			t.Errorf("@tw-parent %q gave the tree %q, want every window top-level", short(v), got)
		}
	}
	for _, v := range []string{"@1", " @1 "} {
		if got := parents(treeModel(treeSpec{"@1", "", ""}, treeSpec{"@2", v, ""})); got != "@2>@1" {
			t.Errorf("@tw-parent %q gave the tree %q, want @2>@1", v, got)
		}
	}
	for _, v := range []string{"", "garbage", "right-of:", "right-of:@", "right-of:x", "beside:@1", "right-of:@1;@2", "@1", "right-of:%1", "below:@1/", "below:@1/sideways", "below:@1/down/up", "Below:@1", "above :@1", ":@1"} {
		if got := placeTarget(v); got != "" {
			t.Errorf("@tw-place %q named %q", v, got)
		}
	}
	for _, v := range []string{"", "garbage", "1,2,3", "1,2,3,4,5,6", "-1,0,5,5", "0,0,0,5", "0,0,5,0", "a,b,c,d", "1,2,3,4,2", "99999999999999999999,0,1,1"} {
		if r, ok := parseFocus(v); ok {
			t.Errorf("@tw-focus %q parsed as %+v", v, r)
		}
	}
}

// docs/interface.md names every option the map reads, so a new one cannot land without
// the contract saying so.
func TestInterfaceDocNamesEveryOptionTheMapReads(t *testing.T) {
	doc, err := os.ReadFile("../../docs/interface.md")
	if err != nil {
		t.Fatal(err)
	}
	name := regexp.MustCompile(`@tw[-_][a-z_-]*[a-z]`)
	read := map[string]bool{}
	for _, f := range append(fieldFormats[:], focusFormat) {
		for _, o := range name.FindAllString(f, -1) {
			read[o] = true
		}
	}
	if len(read) < 10 {
		t.Fatalf("found only %d options in the code: %v", len(read), read)
	}
	for o := range read {
		if !strings.Contains(string(doc), "`"+o+"`") {
			t.Errorf("docs/interface.md does not name `%s`", o)
		}
	}
	// What the map writes on windows it does not own is named too.
	for _, w := range []string{"@tw-origin", "@tw-parent", "@tw-place", "@tw_map_scope", "@tw_map_instance"} {
		if !strings.Contains(string(doc), w) {
			t.Errorf("docs/interface.md does not name what the map writes: %s", w)
		}
	}
}

// Each option's format reads that option, from a real tmux, on the pane that set it and
// on the other panes of a window-wide one: the table of formats and the table of names
// agree.
func TestWindowsReadsEachOptionFromTmux(t *testing.T) {
	s := tmux.Server{Socket: "tw-iface-" + time.Now().Format("150405.000000000")}
	t.Cleanup(func() {
		if err := s.Discard(); err != nil {
			t.Error(err)
		}
	})
	run := func(args ...string) string {
		t.Helper()
		out, err := s.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	a := run("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "iface", "sleep 1000")
	b := run("split-window", "-d", "-P", "-F", "#{pane_id}", "-t", a, "sleep 1000")
	for name, value := range map[string]string{
		"@tw_status": "wait", "@tw_status_text": "ok?", "@tw_status_at": "1700000000", "@tw_note": "a note",
		"@tw-idle": "ship it", "@tw-widget": "1", "@tw-meters": "5h:4:76",
		"@tw-glance-far": ":loom;busy:◐ 2", "@tw-glance-mid": "ok:● selection-set;hold:‖ a: b",
	} {
		run("set-option", "-p", "-t", a, name, value)
	}
	run("set-option", "-w", "-t", b, "@tw-origin", "@7")
	run("set-option", "-w", "-t", b, "@tw-parent", "@8")
	run("set-option", "-w", "-t", b, "@tw-place", "right-of:@7")
	ws, err := (Context{Server: s, Session: "iface"}).windows()
	if err != nil || len(ws) != 1 {
		t.Fatalf("windows: %v %+v", err, ws)
	}
	w := ws[0]
	var pa, pb Pane
	for _, p := range w.Panes {
		if p.ID == a {
			pa = p
		} else {
			pb = p
		}
	}
	if pa.Status != "wait" || pa.StatusText != "ok?" || pa.StatusAt != "1700000000" || pa.Note != "a note" || pa.Idle != "ship it" || !pa.Widget || pa.Meters != "5h:4:76" || pa.GlanceFar != ":loom;busy:◐ 2" || pa.GlanceMid != "ok:● selection-set;hold:‖ a: b" || pa.Glance == nil || len(pa.Glance.mid) != 2 {
		t.Errorf("pane that set the options: %+v", pa)
	}
	if pb.Status != "" || pb.Idle != "" || pb.Widget || pb.Meters != "" || pb.GlanceFar != "" || pb.GlanceMid != "" || pb.Glance != nil {
		t.Errorf("a pane-scoped option reached the other pane: %+v", pb)
	}
	if w.Origin != "@7" || w.Parent != "@8" || w.Place != "right-of:@7" {
		t.Errorf("window options: origin %q parent %q place %q", w.Origin, w.Parent, w.Place)
	}
	if w.Hook != KindWait || w.HookText != "ok?" || w.Note != "a note" || w.Idle != "ship it" || w.Speaker != a {
		t.Errorf("window speaks %+v", w.Signals)
	}
}
