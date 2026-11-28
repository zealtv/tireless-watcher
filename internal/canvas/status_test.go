package canvas

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

var t0 = time.Unix(1_000_000, 0)

func sig(out int64) Signals { return Signals{Known: true, Output: out} }

func TestEachStateOnItsOwn(t *testing.T) {
	const quiet = 30 * time.Second
	now := t0
	cases := []struct {
		name string
		sig  Signals
		seen Seen
		want Status
		top  Kind
	}{
		{"nothing known yet", Signals{}, Seen{}, Status{}, KindNone},
		{"nothing happened", sig(t0.Unix() - 5), Seen{Output: t0.Unix() - 5}, Status{}, KindNone},
		{"pane died", Signals{Known: true, Dead: true, Output: t0.Unix() - 5}, Seen{Output: t0.Unix() - 5}, Status{Dead: true}, KindDead},
		{"bell", Signals{Known: true, BellFlag: true, Output: t0.Unix() - 5}, Seen{Output: t0.Unix() - 5}, Status{Bell: true}, KindBell},
		{"output since viewed", sig(t0.Unix() - 5), Seen{Output: t0.Unix() - 9}, Status{Active: true}, KindActive},
		{"silent", sig(t0.Unix() - 40), Seen{Output: t0.Unix() - 40}, Status{Silent: true}, KindSilent},
		{"just inside the silence threshold", sig(t0.Unix() - 29), Seen{Output: t0.Unix() - 29}, Status{}, KindNone},
		{"exactly at the silence threshold", sig(t0.Unix() - 30), Seen{Output: t0.Unix() - 30}, Status{Silent: true}, KindSilent},
	}
	for _, c := range cases {
		got := evaluate(c.sig, c.seen, now, quiet)
		if got != c.want || got.Top() != c.top {
			t.Errorf("%s: got %+v (top %v), want %+v (top %v)", c.name, got, got.Top(), c.want, c.top)
		}
	}
	// Zero turns silence off; a window never heard from is not "silent".
	if evaluate(sig(1), Seen{Output: 1}, now, 0).Silent {
		t.Error("silence 0 still reports silent")
	}
	if evaluate(sig(0), Seen{}, now, quiet).Silent {
		t.Error("a window with no recorded output reports silent")
	}
}

// Every combination of the four map-side states resolves by Priority: dead,
// bell, silent, active. 16 combinations, each checked against the rule written
// out. (Hook states: hook_test.go.)
func TestStatusPriorityForEveryCombination(t *testing.T) {
	for bits := 0; bits < 16; bits++ {
		s := Status{Dead: bits&1 != 0, Bell: bits&2 != 0, Silent: bits&4 != 0, Active: bits&8 != 0}
		want := KindNone
		switch {
		case s.Dead:
			want = KindDead
		case s.Bell:
			want = KindBell
		case s.Silent:
			want = KindSilent
		case s.Active:
			want = KindActive
		}
		if got := s.Top(); got != want {
			t.Errorf("%+v: top %v, want %v", s, got, want)
		}
	}
}

// The selected tile differs from the rest by the shape of its border and its
// marker, and, while any tile is selected, the others are dimmed. A status colour
// keeps its hue: selected never takes it.
func TestSelectedLooksDifferentFromEveryOtherTile(t *testing.T) {
	statuses := map[string]Status{"none": {}, "dead": {Dead: true}, "bell": {Bell: true}, "silent": {Silent: true}, "active": {Active: true}}
	for name, s := range statuses {
		sel, plain, dim := chromeFor(s, true, true), chromeFor(s, false, false), chromeFor(s, false, true)
		if sel.Frame != frameSelected || sel.Mark != markSelected || plain.Frame != framePlain || dim.Frame != framePlain || plain.Mark != markPlain {
			t.Errorf("%s: shapes selected %q/%q plain %q/%q", name, sel.Frame.tl, sel.Mark, plain.Frame.tl, plain.Mark)
		}
		if name != "none" {
			if !sameColour(sel.Fill, plain.Fill) {
				t.Errorf("%s: selecting changed the status hue", name)
			}
		}
		if sameColour(dim.Fill, plain.Fill) {
			t.Errorf("%s: dimming did not darken the colour: dim %v selected %v plain %v", name, dim.Fill, sel.Fill, plain.Fill)
		}
	}
	// A selected tile with no status takes the bright selected look.
	if !sameColour(chromeFor(Status{}, true, true).Fill, colourOf(Looks[KindSelected].Fill)) {
		t.Error("a selected tile with no status is not bright")
	}
	// Combined statuses: the winner's hue and label.
	both := chromeFor(Status{Dead: true, Bell: true, Active: true}, false, false)
	if both.Kind != KindDead || both.Label != "DIED" {
		t.Errorf("dead+bell+active showed %v %q", both.Kind, both.Label)
	}
	// No two status hues may coincide.
	hues := map[string]Kind{}
	for _, k := range append(append([]Kind{}, Priority...), KindNone, KindSelected) {
		f := string(Looks[k].Fill)
		if other, dup := hues[f]; dup {
			t.Errorf("kinds %v and %v share colour %s", k, other, f)
		}
		hues[f] = k
	}
}

func TestBellAcknowledgement(t *testing.T) {
	var seen Seen
	flag := Signals{Known: true, BellFlag: true, Output: 100}
	// A flag standing before anyone looked shows.
	if !evaluate(flag, seen, t0, 0).Bell {
		t.Fatal("unacknowledged bell flag not shown")
	}
	// Acknowledged (the card was selected): hidden while the flag stands.
	seen.view(flag)
	if evaluate(flag, seen, t0, 0).Bell {
		t.Fatal("acknowledged bell still shown")
	}
	// tmux clearing the flag (Bob entered the window natively) forgets the ack,
	// so the next bell shows without waiting for anything else.
	tile := &Tile{Sig: flag, Seen: seen}
	tile.observe(Signals{Known: true, Output: 100}, t0)
	if tile.Seen.BellAcked {
		t.Fatal("cleared flag kept its acknowledgement")
	}
	tile.observe(flag, t0)
	if !evaluate(tile.Sig, tile.Seen, t0, 0).Bell {
		t.Fatal("bell after a cleared flag not shown")
	}
}

func TestActivityBaselineAndViewing(t *testing.T) {
	tile := &Tile{}
	tile.observe(sig(500), t0) // first sight: output so far counts as already seen
	tile.refreshStatus(t0, 0, false)
	if tile.Status.Active {
		t.Fatal("output from before the map first looked shows as active")
	}
	tile.observe(sig(501), t0)
	if !tile.refreshStatus(t0, 0, false) || !tile.Status.Active {
		t.Fatal("new output not active")
	}
	// Focusing (viewed=true) marks it read; later output counts again.
	tile.refreshStatus(t0, 0, true)
	if tile.Status.Active {
		t.Fatal("viewed tile still active")
	}
	tile.observe(sig(502), t0)
	tile.refreshStatus(t0, 0, false)
	if !tile.Status.Active {
		t.Fatal("output after viewing not active")
	}
}

func TestSilentFlipsWithTheClockWithoutANewReading(t *testing.T) {
	tile := &Tile{}
	tile.observe(sig(t0.Unix()), t0)
	if tile.refreshStatus(t0.Add(10*time.Second), 20*time.Second, false); tile.Status.Silent {
		t.Fatal("silent too early")
	}
	if !tile.refreshStatus(t0.Add(21*time.Second), 20*time.Second, false) || !tile.Status.Silent {
		t.Fatal("not silent after the threshold")
	}
}

// What the map draws: border colour, title colour, shape and label per state.
func TestTileChromeIsDrawnFromItsStatus(t *testing.T) {
	for _, c := range []struct {
		name     string
		s        Status
		sel, dim bool
		label    string
		corner   string
	}{
		{"died", Status{Dead: true}, false, false, "💀", "╭"},
		{"bell selected", Status{Bell: true}, true, true, "🔔", "╔"},
		{"quiet dimmed", Status{Silent: true}, false, true, "", "╭"}, // colour and shading only: no word, no mark
		{"active", Status{Active: true}, false, false, "", "╭"},
		{"plain", Status{}, false, false, "", "╭"},
	} {
		tile := &Tile{ID: "@9", Name: "demo", Status: c.s, Layout: TileLayout{Geometry: Geometry{Reference: Size{40, 5}}}}
		tile.cache(c.sel, c.dim)
		ch := chromeFor(c.s, c.sel, c.dim)
		corner := tile.Cache.CellAt(0, 0)
		if corner.Content != c.corner || corner.Style.Fg != ch.Fill {
			t.Errorf("%s: corner %q fg %v, want %q %v", c.name, corner.Content, corner.Style.Fg, c.corner, ch.Fill)
		}
		bar := tile.Cache.CellAt(5, 1)
		if bar.Style.Bg != ch.Fill || bar.Style.Fg != ch.Text {
			t.Errorf("%s: title bar bg %v fg %v, want %v %v", c.name, bar.Style.Bg, bar.Style.Fg, ch.Fill, ch.Text)
		}
		var row strings.Builder
		for x := 0; x < tile.Cache.Width(); x++ {
			row.WriteString(tile.Cache.CellAt(x, 1).Content)
		}
		rs := row.String()
		if !strings.Contains(rs, "@9 demo") || (c.label != "" && !strings.Contains(rs, " "+c.label+" ")) {
			t.Errorf("%s: title row %q", c.name, rs)
		}
		// The words are gone from title bars: the mark, or colour and shading, says it.
		for _, word := range []string{"DIED", "BELL", "QUIET", "ACTIVE"} {
			if strings.Contains(rs, word) {
				t.Errorf("%s: title row still carries the word %s: %q", c.name, word, rs)
			}
		}
		if c.label == "" && ansi.StringWidth(rs) != len([]rune(rs)) {
			t.Errorf("%s: a tile with no mark has a wide glyph in its title: %q", c.name, rs)
		}
		// The resize handle survives every look.
		if h := tile.Cache.CellAt(tile.Cache.Width()-1, tile.Cache.Height()-1); h.Content != resizeHandle {
			t.Errorf("%s: handle %q", c.name, h.Content)
		}
	}
	// A narrow tile drops the label rather than the name.
	narrow := &Tile{ID: "@9", Name: "demo", Status: Status{Bell: true}, Layout: TileLayout{Geometry: Geometry{Reference: Size{20, 3}}}}
	narrow.cache(false, false)
	var row strings.Builder
	for x := 0; x < narrow.Cache.Width(); x++ {
		row.WriteString(narrow.Cache.CellAt(x, 1).Content)
	}
	if strings.Contains(row.String(), "🔔") || !strings.Contains(row.String(), "@9 demo") {
		t.Errorf("narrow title %q", row.String())
	}
}

// The palette must work in any terminal: full colour as written, 256 colours as
// indices, 16 colours as the nearest ANSI colour, none as no colour with every
// state still readable from its label and line weight.
func TestColoursDegradeWithTheTerminal(t *testing.T) {
	saved := colourProfile
	defer func() { colourProfile = saved }()
	for _, c := range []struct {
		profile termenv.Profile
		name    string
	}{{termenv.TrueColor, "truecolor"}, {termenv.ANSI256, "256"}, {termenv.ANSI, "16"}, {termenv.Ascii, "none"}} {
		colourProfile = c.profile
		hues := map[any]Kind{}
		for _, k := range Priority {
			got := colourOf(Looks[k].Fill)
			switch c.profile {
			case termenv.TrueColor, termenv.ANSI256:
				if _, ok := got.(ansi.IndexedColor); !ok {
					t.Errorf("%s: %v drew as %T, want a 256-colour index", c.name, k, got)
				}
			case termenv.ANSI:
				if _, ok := got.(ansi.BasicColor); !ok {
					t.Errorf("%s: %v drew as %T, want a basic colour", c.name, k, got)
				}
			case termenv.Ascii:
				if got != nil {
					t.Errorf("%s: %v drew in colour", c.name, k)
				}
			}
			if prev, dup := hues[got]; dup && got != nil {
				t.Logf("%s: %v and %v share a colour (the words still tell them apart)", c.name, k, prev)
			}
			hues[got] = k
		}
		// Whatever the terminal, the words and the line weights remain.
		tile := &Tile{ID: "@9", Name: "demo", Status: Status{Bell: true}, Layout: TileLayout{Geometry: Geometry{Reference: Size{40, 5}}}}
		tile.cache(true, true)
		var row strings.Builder
		for x := 0; x < tile.Cache.Width(); x++ {
			row.WriteString(tile.Cache.CellAt(x, 1).Content)
		}
		if !strings.Contains(row.String(), "🔔") || tile.Cache.CellAt(0, 0).Content != frameSelected.tl {
			t.Errorf("%s: state not readable without colour: %q", c.name, row.String())
		}
	}
}

// Every status keeps its title text readable, at full strength and dimmed.
func TestTitleTextStaysReadableDimmedOrNot(t *testing.T) {
	for _, k := range append(append([]Kind{}, Priority...), KindNone, KindSelected) {
		s := Status{}
		switch k {
		case KindDead:
			s.Dead = true
		case KindStaleWork:
			s.StaleWork = true
		case KindWatching:
			s.Watching = true
		case KindBell:
			s.Bell = true
		case KindSilent:
			s.Silent = true
		case KindActive:
			s.Active = true
		case KindWait, KindWork, KindDone, KindFail:
			s.Hook = k
		case KindAgentWait, KindAgentWork, KindAgentDone, KindAgentIdle:
			s.Agent = k
		}
		for _, dim := range []bool{false, true} {
			c := chromeFor(s, k == KindSelected, dim)
			if r := contrast(c.Text, c.Fill); r < 3.5 {
				t.Errorf("%v dim=%v: text on fill has contrast %.1f", k, dim, r)
			}
		}
	}
	// The fills stay apart from every other fill under dimming too.
	seen := map[any]Kind{}
	for _, k := range Priority {
		agent := KindNone
		if k >= KindAgentWait && k <= KindAgentIdle {
			agent = k
		}
		c := chromeFor(Status{StaleWork: k == KindStaleWork, Watching: k == KindWatching, Hook: map[bool]Kind{true: k}[isHook(k)], Agent: agent, Dead: k == KindDead, Bell: k == KindBell, Silent: k == KindSilent, Active: k == KindActive}, false, true)
		if prev, dup := seen[c.Fill]; dup {
			t.Errorf("%v and %v dim to the same fill", k, prev)
		}
		seen[c.Fill] = k
	}
}

// Cards have no client, so nothing of the map's own clears a window's bell flag:
// the bell shows for as long as tmux flags it, until the card is viewed
// (selected, which also selects the window in Bob's session and so clears the
// flag) and a later ring raises it again.
func TestBellFollowsTmuxFlagUntilViewed(t *testing.T) {
	now := time.Unix(1000, 0)
	tile := &Tile{ID: "@9"}
	tile.observe(Signals{Known: true, BellFlag: true, Output: 900}, now)
	tile.refreshStatus(now, 0, false)
	if !tile.Status.Bell {
		t.Fatal("setup: no bell")
	}
	// Panning, zooming and refreshing leave it alone: nothing here clears the flag.
	for i := 0; i < 3; i++ {
		tile.observe(Signals{Known: true, BellFlag: true, Output: 900}, now)
		tile.refreshStatus(now, 0, false)
		if !tile.Status.Bell {
			t.Fatal("the bell vanished with no one viewing it")
		}
	}
	// Viewing the card acknowledges it, and tmux clears its flag.
	tile.refreshStatus(now, 0, true)
	tile.observe(Signals{Known: true, BellFlag: false, Output: 900}, now)
	tile.refreshStatus(now, 0, false)
	if tile.Status.Bell {
		t.Fatalf("viewing did not end the bell: %+v", tile.Status)
	}
	// A new ring after that shows again.
	tile.observe(Signals{Known: true, BellFlag: true, Output: 900}, now)
	tile.refreshStatus(now, 0, false)
	if !tile.Status.Bell {
		t.Fatal("a new ring did not raise the bell")
	}
}
