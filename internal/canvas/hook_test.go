package canvas

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// A hook value maps to its kind; anything else is ignored.
func TestParseHook(t *testing.T) {
	for _, c := range []struct {
		value, text string
		kind        Kind
		wantText    string
	}{
		{"wait", "", KindWait, ""},
		{"work", "", KindWork, ""},
		{"done", "", KindDone, ""},
		{"fail", "", KindFail, ""},
		{"  WAIT ", "", KindWait, ""},                      // spaces and case do not matter
		{"Done", "tests passed", KindDone, "tests passed"}, //
		{"", "orphan text", KindNone, ""},                  // text without a state shows nothing
		{"waiting", "x", KindNone, ""},                     // unknown: ignored, text too
		{"working on it", "", KindNone, ""},                //
		{"work", "a \x1b[31mred\x1b[0m\tword\nand\x07 more  space", KindWork, "a red word and more space"},
		{"work", "✓ éé 日本語 ok", KindWork, "✓ éé 日本語 ok"},                                         // text keeps its Unicode
		{"work", strings.Repeat("x", 3*hookCap), KindWork, strings.Repeat("x", hookCap-1) + "…"}, // kept to a bound; drawing cuts to its room
	} {
		k, text := parseHook(c.value, c.text)
		if k != c.kind || text != c.wantText {
			t.Errorf("parseHook(%q, %q) = %v %q, want %v %q", c.value, c.text, k, text, c.kind, c.wantText)
		}
		if w := ansi.StringWidth(text); w > hookCap {
			t.Errorf("text %q is %d cells wide, over the cap %d", text, w, hookCap)
		}
	}
}

// Every hook kind outranks bell, silent and active; dead outranks every hook
// kind; among the four a window holds only one.
func TestHookPriority(t *testing.T) {
	for _, hook := range []Kind{KindWait, KindWork, KindDone, KindFail} {
		for bits := 0; bits < 8; bits++ {
			s := Status{Hook: hook, Bell: bits&1 != 0, Silent: bits&2 != 0, Active: bits&4 != 0}
			if got := s.Top(); got != hook {
				t.Errorf("%+v: top %v, want the hook %v", s, got, hook)
			}
			s.Dead = true
			if got := s.Top(); got != KindDead {
				t.Errorf("%+v: top %v, want dead", s, got)
			}
		}
	}
	// In the written Priority every hook kind sits between dead and bell.
	pos := map[Kind]int{}
	for i, k := range Priority {
		pos[k] = i
	}
	for _, k := range []Kind{KindWait, KindWork, KindDone, KindFail} {
		if !(pos[KindDead] < pos[k] && pos[k] < pos[KindBell]) {
			t.Errorf("%v at %d, not between dead (%d) and bell (%d)", k, pos[k], pos[KindDead], pos[KindBell])
		}
	}
	if len(pos) != len(Priority) {
		t.Error("Priority lists a kind twice")
	}
	// Each kind in Priority has a look and a word.
	for _, k := range Priority {
		l, ok := Looks[k]
		if !ok || l.Label == "" || l.Fill == "" {
			t.Errorf("%v lacks a full look: %+v", k, l)
		}
	}
}

// evaluate carries the hook through, with the age counted from the map's first
// reading of the value.
func TestHookInEvaluateAndAge(t *testing.T) {
	tile := &Tile{}
	tile.observe(Signals{Known: true, Output: 10, Hook: KindWait, HookText: "ok?"}, t0)
	tile.refreshStatus(t0, 0, false)
	if tile.Status.Hook != KindWait || tile.Status.HookText != "ok?" || tile.Status.AgeMinutes != 0 {
		t.Fatalf("status %+v", tile.Status)
	}
	// Age moves with the clock alone, and flags a change once a minute.
	if tile.refreshStatus(t0.Add(59*time.Second), 0, false) {
		t.Error("changed inside the first minute")
	}
	if !tile.refreshStatus(t0.Add(61*time.Second), 0, false) || tile.Status.AgeMinutes != 1 {
		t.Errorf("age after 61s: %+v", tile.Status)
	}
	// The same reading again keeps the age; a new value or new text restarts it.
	tile.observe(Signals{Known: true, Output: 10, Hook: KindWait, HookText: "ok?"}, t0.Add(90*time.Second))
	tile.refreshStatus(t0.Add(2*time.Minute), 0, false)
	if tile.Status.AgeMinutes != 2 {
		t.Errorf("age after a repeated reading: %d", tile.Status.AgeMinutes)
	}
	tile.observe(Signals{Known: true, Output: 10, Hook: KindWork, HookText: "ok?"}, t0.Add(2*time.Minute))
	tile.refreshStatus(t0.Add(2*time.Minute), 0, false)
	if tile.Status.Hook != KindWork || tile.Status.AgeMinutes != 0 {
		t.Errorf("after a new value: %+v", tile.Status)
	}
	// The program unsets it: the tile returns to its other states at once.
	tile.observe(Signals{Known: true, Output: 10}, t0.Add(3*time.Minute))
	tile.refreshStatus(t0.Add(3*time.Minute), 0, false)
	if tile.Status.Hook != KindNone || tile.Status.HookText != "" || tile.Status.AgeMinutes != 0 || tile.Status.Top() != KindNone {
		t.Errorf("after clearing: %+v", tile.Status)
	}
}

// Viewing a tile acknowledges the bell and never touches the hook.
func TestFocusDoesNotAcknowledgeTheHook(t *testing.T) {
	tile := &Tile{}
	tile.observe(Signals{Known: true, BellFlag: true, Output: 10, Hook: KindWait}, t0)
	tile.refreshStatus(t0, 0, true) // viewed
	if tile.Status.Bell || tile.Status.Hook != KindWait || tile.Status.Top() != KindWait {
		t.Errorf("after viewing: %+v", tile.Status)
	}
}

func TestAgeLabel(t *testing.T) {
	for m, want := range map[int]string{0: "", -3: "", 1: "1m", 59: "59m", 60: "1h", 125: "2h", 1439: "23h", 1440: "1d", 5000: "3d"} {
		if got := ageLabel(m); got != want {
			t.Errorf("ageLabel(%d) = %q, want %q", m, got, want)
		}
	}
}

func rowOf(t *Tile, y int) string {
	var row strings.Builder
	for x := 0; x < t.Cache.Width(); x++ {
		row.WriteString(t.Cache.CellAt(x, y).Content)
	}
	return row.String()
}

// The title bar shows the hook's mark, with age and text as room allows, and keeps
// the name.
func TestHookTitleBar(t *testing.T) {
	st := Status{Hook: KindWait, HookText: "run tests?", AgeMinutes: 4, Voice: voiceOf(KindWait, "run tests?", "", "")}
	for _, c := range []struct {
		width int
		want  string
		not   string
	}{
		{60, " 4m · run tests? ⏳ ", ""}, // the text sits left of the mark, the mark at the right end
		{44, " 4m · run tests? ⏳ ", ""},
		{40, " 4m · run tests? ⏳ ", ""},        // half of 40 is 20 and the full label is 20 cells
		{36, " 4m · run tes… ⏳ ", "run tests"}, // half of 36 is 18: the text is cut to what is left (one-voice-per-window)
		{30, " 4m ⏳ ", "run tes"},              // half of 30 is 15: under minLabelText cells of text are left, so none shows
		{24, " 4m ⏳ ", "run tests"},
		{20, "", "⏳"}, // narrow: no label at all, as for other states
	} {
		tile := &Tile{ID: "@9", Name: "demo", Status: st, Layout: TileLayout{Geometry: Geometry{Reference: Size{c.width, 4}}}}
		tile.cache(false, false)
		row := rowOf(tile, 1)
		if !strings.HasSuffix(strings.TrimSuffix(row, "│"), " ") || c.want != "" && !strings.HasSuffix(strings.TrimSuffix(row, "│"), "⏳ ") {
			t.Errorf("width %d: the mark is not at the right end: %q", c.width, row)
		}
		if c.want != "" && !strings.Contains(row, c.want) || c.not != "" && strings.Contains(row, c.not) || !strings.Contains(row, "@9 demo") {
			t.Errorf("width %d: title row %q (want %q, not %q)", c.width, row, c.want, c.not)
		}
	}
	// Under a minute and no text: just the mark.
	tile := &Tile{ID: "@9", Name: "demo", Status: Status{Hook: KindDone}, Layout: TileLayout{Geometry: Geometry{Reference: Size{40, 4}}}}
	tile.cache(false, false)
	if row := rowOf(tile, 1); !strings.Contains(row, " ✅ ") || strings.Contains(row, "·") {
		t.Errorf("bare done: %q", row)
	}
	// Each hook kind draws its own hue.
	hues := map[any]Kind{}
	for _, k := range []Kind{KindWait, KindWork, KindDone, KindFail} {
		c := chromeFor(Status{Hook: k, Bell: true}, false, false)
		if c.Kind != k || c.Label != Looks[k].Label {
			t.Errorf("%v with a bell showed %v %q", k, c.Kind, c.Label)
		}
		if prev, dup := hues[c.Fill]; dup {
			t.Errorf("%v and %v share a hue", k, prev)
		}
		hues[c.Fill] = k
	}
}

// The top bar counts the windows in each state that has a mark, as marks with
// numbers, zeros left out; active and quiet are not counted there.
func TestBarCountsMarks(t *testing.T) {
	m, _ := mouseModel()
	m.Tiles[0].Sig = Signals{Known: true, Output: 1000, Hook: KindWait}
	m.Tiles[0].Seen.Output = 1000
	m.Tiles[1].Sig = Signals{Known: true, BellFlag: true, Output: 1000, Hook: KindFail}
	m.Tiles[1].Seen.Output = 1000
	m.Tiles[2].Sig = Signals{Known: true, Output: 2000}
	m.compose()
	bar := ansi.Strip(strings.SplitN(m.view, "\n", 2)[0])
	if !strings.Contains(bar, "⏳1 ❌1") {
		t.Errorf("top bar %q", bar)
	}
	for _, no := range []string{"💀", "🔔", "ACTIVE", "active"} {
		if strings.Contains(bar, no) {
			t.Errorf("top bar counts %q: %q", no, bar)
		}
	}
}

// windows() reads the two options and the name from one tmux call: a name with
// a wide character survives, text with controls arrives cleaned, unknown values
// are ignored, and a window with several panes folds into one row.
func TestWindowsReadsHookOptionsAndName(t *testing.T) {
	h := newHarness(t)
	in := func(w string) string { return h.c.Session + ":" + w }
	h.must(t, "rename-window", "-t", in(h.windows[0]), "renamed 界")
	h.must(t, "set-option", "-w", "-t", in(h.windows[0]), "@tw_status", " Wait ")
	h.must(t, "set-option", "-w", "-t", in(h.windows[0]), "@tw_status_text", "a\tb\nc ✓")
	h.must(t, "set-option", "-w", "-t", in(h.windows[1]), "@tw_status", "waiting") // unknown
	h.must(t, "set-option", "-w", "-t", in(h.windows[1]), "@tw_status_text", "ignored")
	h.must(t, "set-option", "-w", "-t", in(h.windows[2]), "@tw_status_text", "text alone")
	h.must(t, "set-option", "-w", "-t", in(h.windows[3]), "@tw_status", "fail") // window 3 has two panes
	ws, e := h.c.windows()
	if e != nil {
		t.Fatal(e)
	}
	want := map[string]struct {
		name string
		hook Kind
		text string
	}{
		h.windows[0]: {"renamed 界", KindWait, "a b c ✓"},
		h.windows[1]: {"varied-1", KindNone, ""},
		h.windows[2]: {"varied-2", KindNone, ""},
		h.windows[3]: {"varied-3", KindFail, ""},
		h.windows[4]: {"varied-4", KindNone, ""},
	}
	if len(ws) != len(want) {
		t.Fatalf("%d windows, want %d: %+v", len(ws), len(want), ws)
	}
	for _, w := range ws {
		x := want[w.ID]
		if w.Name != x.name || w.Hook != x.hook || w.HookText != x.text {
			t.Errorf("%s: got name %q hook %v text %q, want %q %v %q", w.ID, w.Name, w.Hook, w.HookText, x.name, x.hook, x.text)
		}
	}
}
