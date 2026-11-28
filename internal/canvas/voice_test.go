package canvas

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// Doing, else ready, else did (Bob, 2026-11-26, decisions 1 and 3), and his answer on a
// busy agent: a working pane with no line keeps the headline and the ready line shows
// only while no pane is working.
func TestVoiceRule(t *testing.T) {
	for _, c := range []struct {
		name              string
		in                voiceIn
		wantText, wantRdy string
		role              voiceRole
	}{
		{"working with text", voiceIn{hook: KindWork, text: "running tests"}, "running tests", "", voiceDoing},
		{"working, text beats note", voiceIn{hook: KindWork, text: "running tests", note: "a note"}, "running tests", "", voiceDoing},
		{"waiting, the note when there is no text", voiceIn{hook: KindWait, note: "CHECK SLOT"}, "CHECK SLOT", "", voiceDoing},
		{"failed", voiceIn{hook: KindFail, text: "build broke"}, "build broke", "", voiceDoing},
		{"waiting with something queued: the ready line rides below", voiceIn{hook: KindWait, text: "CHECK SLOT", idle: "fix-flake +2"}, "CHECK SLOT", "fix-flake +2", voiceDoing},
		{"failed with something queued: the ready line rides below", voiceIn{hook: KindFail, text: "build broke", idle: "fix-flake +2"}, "build broke", "fix-flake +2", voiceDoing},
		{"working with text and something queued: no ready line while working", voiceIn{hook: KindWork, text: "running tests", idle: "fix-flake +2"}, "running tests", "", voiceDoing},
		{"working with nothing to say keeps the headline, with its command", voiceIn{hook: KindWork, idle: "fix-flake +2", name: "claude"}, "claude working", "", voiceDoing},
		{"working with nothing to say and no command", voiceIn{hook: KindWork}, "working", "", voiceDoing},
		{"another pane working: the ready line stays away", voiceIn{hook: KindWait, idle: "fix-flake +2", working: true}, "", "", voiceNone},
		{"another pane working, the speaker has its line", voiceIn{hook: KindWait, text: "CHECK SLOT", idle: "fix-flake +2", working: true}, "CHECK SLOT", "", voiceDoing},
		{"done with something queued: the ready line", voiceIn{hook: KindDone, text: "tests passed", idle: "fix-flake +2"}, "fix-flake +2", "", voiceReady},
		{"done and nothing queued: what it did", voiceIn{hook: KindDone, text: "tests passed"}, "tests passed", "", voiceDid},
		{"nothing doing: the ready line", voiceIn{idle: "fix-flake"}, "fix-flake", "", voiceReady},
		{"a wait with no line falls to ready when nothing works", voiceIn{hook: KindWait, idle: "fix-flake"}, "fix-flake", "", voiceReady},
		{"a done state with no line has nothing", voiceIn{hook: KindDone}, "", "", voiceNone},
		{"no state, no next: nothing", voiceIn{}, "", "", voiceNone},
		{"a line starting with Next: is drawn as written", voiceIn{idle: "Next: ship it"}, "Next: ship it", "", voiceReady},
		{"a line starting like the old label is drawn as written", voiceIn{idle: "nextcloud sync"}, "nextcloud sync", "", voiceReady},
	} {
		v := voiceFrom(c.in)
		if v.Text != c.wantText || v.Ready != c.wantRdy || v.Role != c.role {
			t.Errorf("%s: got %+v, want text %q ready %q role %v", c.name, v, c.wantText, c.wantRdy, c.role)
		}
	}
}

// The voice keeps what a program says up to a bound and cuts where it draws, so a
// long line reaches a wide card whole.
func TestVoiceKeepsLongTextAndCutsAtDraw(t *testing.T) {
	long := strings.Repeat("word ", 40)
	k, text := parseHook("work", long)
	if k != KindWork || ansi.StringWidth(text) <= 24 || ansi.StringWidth(text) > hookCap {
		t.Fatalf("parsed %d cells (%q), want over 24 and within %d", ansi.StringWidth(text), text, hookCap)
	}
	v := voiceOf(KindWork, text, "", "")
	if v.Text != text {
		t.Error("the voice cut the text")
	}
	// A wide title bar carries more of it than a narrow one, always ending in the mark.
	narrow, _ := barLabel(chromeFor(Status{Hook: KindWork, Voice: v}, false, false), 40)
	wide, _ := barLabel(chromeFor(Status{Hook: KindWork, Voice: v}, false, false), 100)
	if ansi.StringWidth(wide) <= ansi.StringWidth(narrow) || !strings.HasSuffix(narrow, "🔨") || !strings.HasSuffix(wide, "🔨") {
		t.Errorf("labels %q (40) and %q (100)", narrow, wide)
	}
	if w := ansi.StringWidth(wide); w > 100/2-2 {
		t.Errorf("a wide label takes %d cells, over half the bar", w)
	}
}

func TestWrapWords(t *testing.T) {
	for _, c := range []struct {
		text        string
		width, rows int
		want        []string
	}{
		{"run tests? race suite, 2nd pass", 16, 2, []string{"run tests? race", "suite, 2nd pass"}},
		{"short", 16, 2, []string{"short"}},
		{"one two", 3, 2, []string{"one", "two"}},
	} {
		if got := wrapWords(c.text, c.width, c.rows); strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("wrapWords(%q, %d, %d) = %q, want %q", c.text, c.width, c.rows, got, c.want)
		}
	}
	// Too long for the rows: the last ends in an ellipsis and nothing is wider than a row.
	got := wrapWords("one two three four five six seven eight", 12, 2)
	if len(got) != 2 || !strings.HasSuffix(got[1], "…") {
		t.Errorf("long text: %q, want two rows, the last cut", got)
	}
	for _, l := range append(got, wrapWords("supercalifragilisticexpialidocious", 10, 2)...) {
		if ansi.StringWidth(l) > 12 {
			t.Errorf("row %q wider than its width", l)
		}
	}
	for _, l := range wrapWords("supercalifragilisticexpialidocious", 10, 2) {
		if ansi.StringWidth(l) > 10 {
			t.Errorf("row %q wider than 10", l)
		}
	}
	if wrapWords("x", 0, 2) != nil || wrapWords("", 10, 2) != nil || wrapWords("x", 10, 0) != nil {
		t.Error("no room should give no rows")
	}
}

// A far card draws a long headline over two rows, the ready line dim under a doing
// one, then the meters.
func TestFarCardDrawsHeadlineReadyThenMeters(t *testing.T) {
	tile := meterFixture("5h:4:76;wk:93:80")
	m := cardModel(120, 44, tile)
	tile.Sig.Idle = "fix-flake +2 queued"
	tile.say(KindWait, "CHECK SLOT before the race suite runs again, second pass", "")
	m.zoomTo(0.4, 0, 0)
	m.relayout()
	if !tile.far {
		t.Fatal("not far at 40%")
	}
	rows := m.screenText()
	top := tile.at.Y + 2 // the first body row
	body := rows[top : top+tile.rectSize.Height-2]
	if len(body) < 5 {
		t.Skipf("a far card of %d body rows is too short for this layout", len(body))
	}
	if !strings.Contains(body[0], "CHECK") || !strings.Contains(body[1], "suite") && !strings.Contains(body[1], "pass") {
		t.Errorf("headline over two rows:\n%s", strings.Join(body, "\n"))
	}
	if !strings.Contains(body[2], "fix-flake") {
		t.Errorf("ready line third:\n%s", strings.Join(body, "\n"))
	}
	if !strings.Contains(body[3], "5h") || !strings.Contains(body[4], "wk") {
		t.Errorf("meters after:\n%s", strings.Join(body, "\n"))
	}
	// A window done with a line queued shows the ready line as its headline, and
	// not twice.
	tile.say(KindDone, "tests passed", "")
	rows = m.screenText()
	text := strings.Join(rows, "\n")
	if strings.Count(text, "fix-flake") != 1 || strings.Contains(text, "tests passed") {
		t.Errorf("done with a ready line: want the ready line once and not the done one:\n%s", text)
	}
}

// say gives a tile one report, window-wide as a window option would: its window
// signals and every pane read back the same.
func (t *Tile) say(kind Kind, text, note string) {
	word := map[Kind]string{KindWait: "wait", KindWork: "work", KindDone: "done", KindFail: "fail"}[kind]
	t.Sig.Hook, t.Sig.HookText, t.Sig.Note = kind, text, note
	for i := range t.Panes {
		t.Panes[i].Status, t.Panes[i].StatusText, t.Panes[i].Note = word, text, note
	}
	t.Sig.Voice = voiceOf(kind, text, note, t.Sig.Idle)
}

// panesSaying makes panes %1, %2… with the given status words (and text) for the
// speaking tests.
func panesSaying(says ...[3]string) []Pane {
	var ps []Pane
	for i, s := range says {
		ps = append(ps, Pane{ID: "%" + string(rune('1'+i)), Status: s[0], StatusText: s[1], StatusAt: s[2]})
	}
	return ps
}

// The window speaks for the pane with the most pressing state, the order of
// Priority (wait, fail, work, done); the newest report breaks a tie, then layout
// order (decision 2).
func TestSpeakingPicksTheMostPressingThenTheNewest(t *testing.T) {
	for _, c := range []struct {
		name   string
		panes  []Pane
		want   int
		marked bool
	}{
		{"nobody has a state", panesSaying([3]string{}, [3]string{}), -1, false},
		{"one pane, one report", panesSaying([3]string{"work", "tests", ""}), 0, false},
		{"wait beats work beats done", panesSaying([3]string{"done", "", ""}, [3]string{"work", "", ""}, [3]string{"wait", "", ""}), 2, true},
		{"fail beats work", panesSaying([3]string{"work", "", ""}, [3]string{"fail", "", ""}), 1, true},
		{"work beats done", panesSaying([3]string{"done", "", ""}, [3]string{"work", "", ""}), 1, true},
		{"newest breaks a tie", panesSaying([3]string{"work", "old", "1000"}, [3]string{"work", "new", "2000"}), 1, true},
		{"a stamped report beats an unstamped one", panesSaying([3]string{"work", "a", ""}, [3]string{"work", "b", "5"}), 1, true},
		{"layout order breaks the last tie", panesSaying([3]string{"work", "a", "7"}, [3]string{"work", "b", "7"}), 0, true},
		{"a pane with nothing to say is not the voice", panesSaying([3]string{}, [3]string{"done", "x", ""}), 1, true},
		{"an unknown state is nothing", panesSaying([3]string{"busy", "x", ""}, [3]string{"done", "y", ""}), 1, true},
		{"a window-wide value reads the same on every pane: nobody is picked out", panesSaying([3]string{"work", "t", "9"}, [3]string{"work", "t", "9"}, [3]string{"work", "t", "9"}), 0, false},
	} {
		got, marked := speaking(c.panes, time.Unix(100, 0)) // the stamps here are small numbers: a clock beside them, so no work report is stuck
		if got != c.want || marked != c.marked {
			t.Errorf("%s: speaking = %d, %v; want %d, %v", c.name, got, marked, c.want, c.marked)
		}
	}
	// A dead pane's program is gone: a live pane speaks before it, and it speaks only
	// when nothing else does.
	panes := panesSaying([3]string{"wait", "", ""}, [3]string{"done", "", ""})
	panes[0].Dead = true
	if got, _ := speaking(panes, time.Now()); got != 1 {
		t.Errorf("dead pane spoke over a live one: %d", got)
	}
	panes[1].Dead = true
	if got, _ := speaking(panes, time.Now()); got != 0 {
		t.Errorf("all dead: want the most pressing, got %d", got)
	}
}

// The window's report is its speaking pane's, with the pane's own text, note and time.
func TestWindowSpeaksForItsSpeakingPane(t *testing.T) {
	rows := strings.Join([]string{
		paneRow(map[field]string{fPaneID: "%1", fStatus: "done", fStatusText: "tests passed", fStatusAt: "1700000100", fNote: "all green"}),
		paneRow(map[field]string{fPaneID: "%2", fStatus: "wait", fStatusText: "CHECK SLOT", fStatusAt: "1700000000", fNote: "ready to land"}),
		paneRow(map[field]string{fPaneID: "%3"}),
	}, "\n")
	ws := parseWindows(rows)
	if len(ws) != 1 || len(ws[0].Panes) != 3 {
		t.Fatalf("windows %+v", ws)
	}
	w := ws[0]
	if w.Hook != KindWait || w.HookText != "CHECK SLOT" || w.Note != "ready to land" || w.HookAt.Unix() != 1700000000 || w.Speaker != "%2" || !w.Marked {
		t.Errorf("window speaks %+v", w.Signals)
	}
	// Each box keeps its own report: the pane's state is its own, not the window's.
	tile := &Tile{Status: evaluate(w.Signals, Seen{}, t0, 0), Panes: w.Panes}
	for id, want := range map[string]Kind{"%1": KindDone, "%2": KindWait, "%3": KindNone} {
		for i := range tile.Panes {
			if tile.Panes[i].ID == id {
				if got := tile.paneKind(&tile.Panes[i]); got != want {
					t.Errorf("pane %s shows %v, want %v", id, got, want)
				}
			}
		}
	}
}

// A window-wide value, which every pane reads back, still draws as it did: one voice,
// no pane picked out, every box in the window's state.
func TestWindowWideValueReadsAsBefore(t *testing.T) {
	rows := strings.Join([]string{
		paneRow(map[field]string{fPaneID: "%1", fStatus: "work", fStatusText: "running tests", fStatusAt: "1700000000", fNote: "n"}),
		paneRow(map[field]string{fPaneID: "%2", fStatus: "work", fStatusText: "running tests", fStatusAt: "1700000000", fNote: "n"}),
	}, "\n")
	w := parseWindows(rows)[0]
	if w.Hook != KindWork || w.HookText != "running tests" || w.Note != "n" || w.Marked {
		t.Errorf("window %+v", w.Signals)
	}
	tile := &Tile{Status: evaluate(w.Signals, Seen{}, t0, 0), Panes: w.Panes}
	for i := range tile.Panes {
		if k := tile.paneKind(&tile.Panes[i]); k != KindWork {
			t.Errorf("pane %s shows %v, want work", tile.Panes[i].ID, k)
		}
		for _, ln := range tile.paneBody(&tile.Panes[i]) {
			if ln.role == roleSpeak {
				t.Errorf("pane %s carries a speaker mark with no one picked out", tile.Panes[i].ID)
			}
		}
	}
}

// The speaking pane's box says its full text under a mark; the others keep theirs.
func TestSpeakingPaneBoxCarriesAMark(t *testing.T) {
	rows := strings.Join([]string{
		paneRow(map[field]string{fPaneID: "%1", fCommand: "claude", fStatus: "work", fStatusText: "run tests? race suite, second pass", fStatusAt: "1700000000"}),
		paneRow(map[field]string{fPaneID: "%2", fCommand: "easyloom", fStatus: "done", fStatusText: "queue read", fStatusAt: "1700000500"}),
	}, "\n")
	w := parseWindowsAt(rows, time.Unix(1700000600, 0))[0]
	tile := &Tile{Status: evaluate(w.Signals, Seen{}, t0, 0), Panes: w.Panes}
	line := func(p *Pane, role lineRole) string {
		for _, ln := range tile.paneBody(p) {
			if ln.role == role {
				return ln.text
			}
		}
		return ""
	}
	if got := line(&tile.Panes[0], roleSpeak); got != speakMark+"run tests? race suite, second pass" {
		t.Errorf("the speaking pane's line is %q", got)
	}
	if got := line(&tile.Panes[1], roleSpeak); got != "" {
		t.Errorf("another pane carries the mark: %q", got)
	}
	if got := line(&tile.Panes[1], roleStatus); got != "queue read" {
		t.Errorf("the other pane's own text is %q", got)
	}
	// The speaking pane's text is not said twice in its box.
	n := 0
	for _, ln := range tile.paneBody(&tile.Panes[0]) {
		if strings.Contains(ln.text, "run tests") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the speaking pane's text appears %d times in its box", n)
	}
}

// @tw-idle and @tw-widget ride in the same row; the window's ready line is the first
// live pane's.
func TestParseWindowsReadsNextAndWidget(t *testing.T) {
	rows := strings.Join([]string{
		paneRow(map[field]string{fPaneID: "%1", fCommand: "claude", fStatus: "done", fStatusText: "tests passed"}),
		paneRow(map[field]string{fPaneID: "%2", fCommand: "easyloom", fIdle: "fix-flake +2 queued", fWidget: "1"}),
		paneRow(map[field]string{fPaneID: "%3", fIdle: "never shown", fWidget: "  "}),
	}, "\n")
	w := parseWindows(rows)[0]
	if w.Idle != "fix-flake +2 queued" {
		t.Errorf("window ready line %q", w.Idle)
	}
	byID := map[string]Pane{}
	for _, p := range w.Panes {
		byID[p.ID] = p
	}
	if p := byID["%2"]; p.Idle != "fix-flake +2 queued" || !p.Widget {
		t.Errorf("pane %%2 %+v", p)
	}
	if p := byID["%3"]; p.Widget {
		t.Errorf("a blank @tw-widget made a widget: %+v", p)
	}
	// The ready line outranks the done line: that is the window's headline.
	v := evaluate(w.Signals, Seen{}, t0, 0).Voice
	if v.Text != "fix-flake +2 queued" || v.Role != voiceReady {
		t.Errorf("voice %+v", v)
	}
}

// A widget's box shows what its program publishes and nothing about where it runs.
func TestWidgetBoxShowsOnlyWhatItPublishes(t *testing.T) {
	p := Pane{ID: "%1", Command: "python3", Title: "usage", Path: "/tmp/orchard-sync-demo", Repo: "orchard-sync-demo", Branch: "main",
		Meters: "5h:4:76", Status: "work", StatusText: "refreshing", Note: "a note", Idle: "reset at noon", Widget: true}
	tile := &Tile{Panes: []Pane{p}}
	tile.Status = evaluate(Signals{Known: true, Hook: KindWork, HookText: "refreshing", Note: "a note"}, Seen{}, t0, 0)
	var roles []lineRole
	for _, ln := range tile.paneBody(&tile.Panes[0]) {
		roles = append(roles, ln.role)
	}
	want := []lineRole{roleTitle, roleMeter, roleStatus, roleNote, roleIdle}
	if !reflect.DeepEqual(roles, want) {
		t.Errorf("widget roles %v, want %v", roles, want)
	}
	// The same pane as an ordinary one keeps where and command.
	tile.Panes[0].Widget = false
	roles = nil
	for _, ln := range tile.paneBody(&tile.Panes[0]) {
		roles = append(roles, ln.role)
	}
	hasWhere, hasCommand := false, false
	for _, r := range roles {
		hasWhere, hasCommand = hasWhere || r == roleWhere, hasCommand || r == roleCommand
	}
	if !hasWhere || !hasCommand {
		t.Errorf("an ordinary pane lost where or command: %v", roles)
	}
	// A widget with nothing to publish is not left blank: it shows its command.
	bare := &Tile{Panes: []Pane{{ID: "%1", Command: "python3", Path: "/tmp", Widget: true}}}
	lines := bare.paneBody(&bare.Panes[0])
	if len(lines) == 0 || lines[0].role != roleCommand {
		t.Errorf("an empty widget: %+v", lines)
	}
	// A dead widget is an ordinary dead pane.
	dead := &Tile{Panes: []Pane{{ID: "%1", Command: "python3", Path: "/tmp", Widget: true, Dead: true, Meters: "5h:4"}}}
	if lines := dead.paneBody(&dead.Panes[0]); lines[0].text != "python3 exited" {
		t.Errorf("a dead widget: %+v", lines)
	}
}

// A line a window option gives every pane is drawn once, in the first pane's box.
func TestNextLineDrawsOncePerWindow(t *testing.T) {
	tile := &Tile{Panes: []Pane{{ID: "%1", Idle: "ship it"}, {ID: "%2", Idle: "ship it"}, {ID: "%3", Idle: "other"}}}
	got := []string{tile.paneIdle(&tile.Panes[0]), tile.paneIdle(&tile.Panes[1]), tile.paneIdle(&tile.Panes[2])}
	if got[0] != "ship it" || got[1] != "" || got[2] != "other" {
		t.Errorf("next lines %q", got)
	}
}

// A mid card carries a ready line on its title bar when nothing is being done, and a
// far card shows it as its headline.
func TestReadyLineReachesMidAndFar(t *testing.T) {
	tile := meterFixture("")
	m := cardModel(120, 44, tile)
	tile.Panes[1].Idle = "fix-flake +2 queued"
	tile.Sig.Idle = "fix-flake +2 queued"
	tile.Sig.Voice = voiceOf(KindNone, "", "", tile.Sig.Idle)
	m.zoomTo(0.75, 0, 0)
	m.relayout()
	if text := strings.Join(m.screenText(), "\n"); !strings.Contains(text, "fix-flake") {
		t.Errorf("mid card lacks the ready line:\n%s", text)
	}
	m.zoomTo(0.33, 0, 0)
	m.relayout()
	if !tile.far {
		t.Fatal("not far")
	}
	if text := strings.Join(m.screenText(), "\n"); !strings.Contains(text, "fix-flake") {
		t.Errorf("far card lacks the ready line:\n%s", text)
	}
}

// Review L3: the headline is worked out once per read (window.speak) and carried on the
// signals; a redraw only copies it, so evaluate, which runs at every compose, takes
// the voice as read and allocates nothing for it.
func TestVoiceIsWorkedOutOncePerRead(t *testing.T) {
	rows := strings.Join([]string{
		paneRow(map[field]string{fPaneID: "%1", fStatus: "wait", fStatusText: "running the race suite, second pass", fNote: "a long note for the headline", fIdle: "fix-flake +2 queued"}),
		paneRow(map[field]string{fPaneID: "%2"}),
	}, "\n")
	w := parseWindows(rows)[0]
	if w.Voice.Text != "running the race suite, second pass" || w.Voice.Ready != "fix-flake +2 queued" || w.Voice.Speaker != "%1" {
		t.Fatalf("the read left the voice %+v", w.Voice)
	}
	// The status takes what the read worked out, not a second reading of the fields.
	sig := w.Signals
	sig.HookText = "changed after the read"
	if got := evaluate(sig, Seen{}, t0, 0).Voice; got != w.Voice {
		t.Errorf("evaluate worked the voice out again: %+v, read %+v", got, w.Voice)
	}
	if n := testing.AllocsPerRun(200, func() { evaluate(w.Signals, Seen{}, t0, 0) }); n > 0 {
		t.Errorf("evaluate allocates %v times a compose for a window with a voice", n)
	}
}

// Review L1: one place decides whether a card has a headline, so the far card draws
// none where the mid title bar draws none: a stale work report, a detected wait over a
// hook, a dead window.
func TestFarAndMidAgreeOnWhetherThereIsAHeadline(t *testing.T) {
	const text = "running tests"
	for name, setup := range map[string]func(tile *Tile){
		"stale work": func(tile *Tile) { // an hour old, in a window that has been quiet
			tile.say(KindWork, text, "")
			tile.Sig.HookAt, tile.Sig.Output = time.Now().Add(-time.Hour), time.Now().Add(-time.Hour).Unix()
		},
		"a detected wait over a hook": func(tile *Tile) {
			tile.say(KindWork, text, "")
			tile.Agents = map[string]AgentState{tile.Panes[0].ID: AgentWaiting}
		},
		"a dead window": func(tile *Tile) {
			tile.say(KindWait, text, "")
			tile.Sig.Dead = true
		},
	} {
		t.Run(name, func(t *testing.T) {
			tile := meterFixture("5h:4:76")
			m := cardModel(120, 44, tile)
			setup(tile)
			shows := func(z float64, title bool) bool { // mid: its title bar (the boxes say their own pane's text)
				m.zoomTo(z, 0, 0)
				m.relayout()
				rows := m.screenText()
				if title {
					return strings.Contains(rows[tile.at.Y+2], text)
				}
				return strings.Contains(strings.Join(rows, "\n"), text)
			}
			if far, mid := shows(0.33, false), shows(0.75, true); far || mid {
				t.Errorf("headline drawn where the card has none: far %v, mid title bar %v", far, mid)
			}
		})
	}
	// And where there is one, both draw it.
	tile := meterFixture("5h:4:76")
	m := cardModel(120, 44, tile)
	tile.say(KindWork, text, "")
	for _, z := range []float64{0.33, 0.75} {
		m.zoomTo(z, 0, 0)
		m.relayout()
		if !strings.Contains(strings.Join(m.screenText(), "\n"), text) {
			t.Errorf("a live work report is not drawn at zoom %v", z)
		}
	}
}

// Bob, 2026-11-26, "Widget: meters only": a window whose speaking pane set @tw-widget
// has no text headline on its far card, only its meters; the mid card keeps its title bar.
func TestWidgetGivesTheFarCardNoTextHeadline(t *testing.T) {
	rows := paneRow(map[field]string{fPaneID: "%1", fCommand: "python3", fTitle: "usage", fWidget: "1", fMeters: "5h:4:76;wk:93:80",
		fStatus: "work", fStatusText: "5h 4% · wk 93%", fIdle: "reset at noon"})
	got := drawRows(t, rows)
	if far := got[0]; strings.Contains(far, "5h 4%") || strings.Contains(far, "next:") || !strings.Contains(far, "93%") {
		t.Errorf("a widget's far card:\n%s", far)
	}
	if mid := got[1]; !strings.Contains(mid, "5h 4% · wk 93%") {
		t.Errorf("a widget's mid card lost its title-bar text:\n%s", mid)
	}
	// The same pane as an ordinary one leads its far card with the text.
	rows = paneRow(map[field]string{fPaneID: "%1", fCommand: "python3", fTitle: "usage", fMeters: "5h:4:76;wk:93:80",
		fStatus: "work", fStatusText: "5h 4% · wk 93%"})
	if far := drawRows(t, rows)[0]; !strings.Contains(far, "5h 4%") {
		t.Errorf("an ordinary pane's far card lacks its headline:\n%s", far)
	}
}

// A dead window's last ready line is not a headline either (L7: removing the dead gate
// had passed every test).
func TestDeadWindowHasNoReadyHeadline(t *testing.T) {
	tile := meterFixture("5h:4:76")
	m := cardModel(120, 44, tile)
	tile.Sig.Dead = true
	tile.Sig.Idle = "ship it"
	tile.Sig.Voice = voiceOf(KindNone, "", "", "ship it")
	for _, z := range []float64{0.33, 0.75} {
		m.zoomTo(z, 0, 0)
		m.relayout()
		if text := strings.Join(m.screenText(), "\n"); strings.Contains(text, "ship it") && z < 0.5 {
			t.Errorf("zoom %v: a dead window's far card draws its ready line:\n%s", z, text)
		}
		if rows := m.screenText(); z > 0.5 && strings.Contains(rows[tile.at.Y+2], "ship it") {
			t.Errorf("zoom %v: a dead window's title bar carries its ready line: %q", z, rows[tile.at.Y+2])
		}
	}
}

// Review L2: a word wider than a row carries on over the next rows instead of being cut
// and lost; when the rows run out the cut is marked.
func TestWrapWordsLosesNothingUnmarked(t *testing.T) {
	flat := func(s string) string { return strings.ReplaceAll(s, " ", "") }
	for _, c := range []struct {
		text        string
		width, rows int
		want        []string
	}{
		{"one-voice-per-window landed", 14, 2, []string{"one-voice-per-", "window landed"}},
		{"/home/user/repos/tireless-watcher-next-builds ok", 16, 3, []string{"/home/user/repos", "/tireless-watche", "r-next-builds ok"}},
		{"/home/user/repos/tireless-watcher-next-builds ok", 16, 2, []string{"/home/user/repos", "/tireless-watch…"}},
	} {
		if got := wrapWords(c.text, c.width, c.rows); strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("wrapWords(%q, %d, %d) = %q, want %q", c.text, c.width, c.rows, got, c.want)
		}
	}
	// For any text, width and rows: no row is too wide, nothing is lost without an
	// ellipsis, and what is shown is the start of the text.
	texts := []string{"a b c", "stitch-names-run-longer-than-a-far-card-is-wide and then some words", "界界界界界界界界 日本語 ok", "x", "tw", "  spaced   out  ", "a-very-long-word-with-no-spaces-at-all-whatsoever-in-it"}
	for _, text := range texts {
		for width := 1; width <= 24; width++ {
			for rows := 1; rows <= 3; rows++ {
				got := wrapWords(text, width, rows)
				if len(got) > rows {
					t.Fatalf("wrapWords(%q, %d, %d): %d rows", text, width, rows, len(got))
				}
				joined := strings.Join(got, " ")
				for _, l := range got {
					if ansi.StringWidth(l) > width && !(width == 1 && ansi.StringWidth(l) == 2) {
						t.Errorf("wrapWords(%q, %d, %d): row %q is wider than %d", text, width, rows, l, width)
					}
				}
				if !strings.HasSuffix(joined, "…") {
					if flat(joined) != flat(text) {
						t.Errorf("wrapWords(%q, %d, %d) = %q lost text with no ellipsis", text, width, rows, got)
					}
				} else if !strings.HasPrefix(flat(text), flat(strings.TrimSuffix(joined, "…"))) {
					t.Errorf("wrapWords(%q, %d, %d) = %q is not the start of the text", text, width, rows, got)
				}
			}
		}
	}
}

// Review L4: a hook that only re-stamps its report (PreToolUse sends `work` at every
// tool call) redraws nothing; a change to what is drawn still does.
func TestRestampedReportDoesNotRedrawTheCard(t *testing.T) {
	read := func(stamp, text string) window {
		return parseWindows(paneRow(map[field]string{fStatus: "work", fStatusText: text, fStatusAt: stamp}))[0]
	}
	first := read("1700000000", "running")
	tile := &Tile{}
	if !tile.setWindow(first) {
		t.Fatal("the first reading did not draw")
	}
	tile.Dirty = false
	if tile.setWindow(read("1700000007", "running")) || tile.Dirty {
		t.Error("a re-stamped report redrew the card")
	}
	if !tile.setWindow(read("1700000009", "running tests")) || !tile.Dirty {
		t.Error("changed text did not redraw the card")
	}
	tile.Dirty = false
	changed := read("1700000009", "running tests")
	changed.Panes[0].Status = "wait"
	if !tile.setWindow(changed) || !tile.Dirty {
		t.Error("a changed state did not redraw the card")
	}
}

// Review L5: in the live near view an untitled widget, whose box would hold only meters
// and text, still has a head line: its command.
func TestUntitledWidgetKeepsAHeadLineInTheLiveView(t *testing.T) {
	tile := &Tile{ID: "@1", Name: "usage", Win: Size{100, 30}, Panes: []Pane{{ID: "%1", Width: 100, Height: 30, Active: false, Command: "python3", Widget: true, Meters: "5h:4:76;wk:93:80", Status: "work", StatusText: "refreshing"}}}
	m := cardModel(130, 44, tile)
	m.live.on = true
	m.relayout()
	tile.Screens = map[string]*Screen{"%1": {Lines: []string{"own screen"}}}
	if tile.level() != LevelNear || !tile.liveOn {
		t.Fatalf("not a live near card: level %v live %v", tile.level(), tile.liveOn)
	}
	text := strings.Join(m.screenText(), "\n")
	if !strings.Contains(text, "python3") || !strings.Contains(text, "own screen") {
		t.Errorf("an untitled widget's live box has no head line:\n%s", text)
	}
}

// The review's M2 case, with Bob's answer ("Ready line only when idle"): an agent whose
// harness hooks send a bare work beside easyloom's @tw-idle. The card says the agent is
// working, and shows `next:` only once nothing works.
func TestWorkingAgentBesideAQueueKeepsTheHeadline(t *testing.T) {
	rows := func(agent string) string {
		return paneRow(map[field]string{fPaneID: "%1", fCommand: "claude", fStatus: agent, fStatusAt: "1700000000"}) + "\n" +
			paneRow(map[field]string{fPaneID: "%2", fCommand: "easyloom", fIdle: "fix-flake +2 queued"})
	}
	got := drawRows(t, rows("work"))
	if far := got[0]; !strings.Contains(far, "claude") || !strings.Contains(far, "working") || strings.Contains(far, "fix-flake") {
		t.Errorf("a working agent's far card:\n%s", far)
	}
	// The mid title bar carries the headline too (the queue's own box says its line).
	ws := parseWindows(rows("work"))
	if v := ws[0].Voice; v.Text != "claude working" || v.Role != voiceDoing || v.Ready != "" {
		t.Errorf("voice %+v", v)
	}
	// Idle (the turn ended): the ready line is the headline.
	got = drawRows(t, rows("done"))
	if far := got[0]; !strings.Contains(far, "fix-flake") || strings.Contains(far, "next:") || strings.Contains(far, "working") {
		t.Errorf("an idle agent's far card:\n%s", far)
	}
}

// Review L7: with meters, the headline never takes the last meter row, even when it
// would wrap to a second row; and a dead pane says nothing, not even its @tw-idle line.
func TestFarBodyKeepsAMeterAheadOfTheHeadlinesSecondRow(t *testing.T) {
	body := func(rows int) []string {
		tile := meterFixture("5h:4:76;wk:93:80")
		tile.Status.Voice = voiceOf(KindWait, "CHECK SLOT before the suite runs again", "", "")
		tile.Status.Hook = KindWait
		ch := chromeFor(tile.Status, false, false)
		tile.Cache.Resize(18, rows+1)
		tile.drawFarBody(ch, 16, rows)
		var out []string
		for y := 1; y <= rows; y++ {
			out = append(out, strings.TrimRight(rowOf(tile, y), " "))
		}
		return out
	}
	two := body(2)
	if !strings.Contains(two[0], "CHECK") || !strings.Contains(two[1], "%") {
		t.Errorf("two body rows: want the headline, then a meter:\n%s", strings.Join(two, "\n"))
	}
	three := body(3)
	if !strings.Contains(three[0], "CHECK") || strings.Contains(three[1], "%") || !strings.Contains(three[2], "%") {
		t.Errorf("three body rows: want the headline over two rows, then a meter:\n%s", strings.Join(three, "\n"))
	}
}

func TestDeadPaneSaysNothingNotEvenItsNextLine(t *testing.T) {
	tile := &Tile{Panes: []Pane{{ID: "%1", Idle: "ship it", Dead: true}, {ID: "%2"}}}
	if got := tile.paneIdle(&tile.Panes[0]); got != "" {
		t.Errorf("a dead pane draws its next line: %q", got)
	}
	w := parseWindows(paneRow(map[field]string{fPaneID: "%1", fPaneDead: "1", fIdle: "ship it"}) + "\n" + paneRow(map[field]string{fPaneID: "%2"}))[0]
	if w.Idle != "" || w.Voice.Text != "" {
		t.Errorf("a dead pane's next line reached the window: next %q voice %+v", w.Idle, w.Voice)
	}
}

// The stitch's "Done when": a workers window with several agent panes shows the most
// pressing one's line on its far and mid card, drawn from the rows tmux would give.
func TestWorkersWindowShowsTheMostPressingLineFarAndMid(t *testing.T) {
	rows := strings.Join([]string{
		paneRow(map[field]string{fPaneID: "%1", fCommand: "claude", fStatus: "work", fStatusText: "running tests", fStatusAt: "1700000100"}),
		paneRow(map[field]string{fPaneID: "%2", fCommand: "claude", fStatus: "done", fStatusText: "landed review-fixes", fStatusAt: "1700000200"}),
		paneRow(map[field]string{fPaneID: "%3", fCommand: "claude", fStatus: "wait", fStatusText: "CHECK SLOT", fStatusAt: "1700000050"}),
		paneRow(map[field]string{fPaneID: "%4", fCommand: "claude", fStatus: "wait", fStatusText: "NEED ANSWER", fStatusAt: "1700000150"}),
	}, "\n")
	got := drawRows(t, rows)
	far, mid := got[0], got[1]
	// Waits outrank work and done; the newer wait speaks.
	if !strings.Contains(far, "NEED ANSWER") || strings.Contains(far, "running tests") || strings.Contains(far, "landed") {
		t.Errorf("far card of a workers window:\n%s", far)
	}
	var title string
	for _, r := range strings.Split(mid, "\n") {
		if strings.Contains(r, "@") && strings.Contains(r, "demo") {
			title = r
			break
		}
	}
	if !strings.Contains(title, "NEED ANSWER") {
		t.Errorf("mid card's title bar %q lacks the newest wait", title)
	}
	// The boxes of a four-pane card are small, so the lines of the quieter panes may be
	// cut; the speaking pane's box carries the mark and its full text, and only it does.
	for _, want := range []string{speakMark + "NEED ANSWER", "CHECK SLOT"} {
		if !strings.Contains(mid, want) {
			t.Errorf("mid card lacks %q:\n%s", want, mid)
		}
	}
	if n := strings.Count(mid, speakMark); n != 1 {
		t.Errorf("%d boxes carry the speaker mark, want 1", n)
	}
}

// A pane whose agent was killed or ran out of usage never reports again, so its
// `work` stands for ever; a sibling's newer `done` must not sit under it (reviewer M1
// of one-voice-per-window, 2026-11-26: the window kept 🔨, then ⌛ once quiet, and the
// done line never became the headline). tmux gives no per-pane activity time, so the
// rule runs on the report's own age: a `work` stamp older than stuckWorkAfter ranks
// below `done`, and speaks only when no pane has a done.
func TestAStuckWorkPaneDoesNotOutrankADonePane(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	at := func(ago time.Duration) string { return strconv.FormatInt(now.Add(-ago).Unix(), 10) }
	for _, c := range []struct {
		name  string
		panes []Pane
		want  int
	}{
		{"work stamped an hour ago under a fresh done", panesSaying([3]string{"work", "", at(time.Hour)}, [3]string{"done", "DONE: landed", at(30 * time.Second)}), 1},
		{"the same, the other way round in layout order", panesSaying([3]string{"done", "DONE: landed", at(30 * time.Second)}, [3]string{"work", "", at(time.Hour)}), 0},
		{"work just inside the limit still speaks", panesSaying([3]string{"work", "", at(stuckWorkAfter - time.Minute)}, [3]string{"done", "", at(30 * time.Second)}), 0},
		{"a fresh work report speaks over a done", panesSaying([3]string{"work", "", at(2 * time.Minute)}, [3]string{"done", "", at(30 * time.Second)}), 0},
		{"an older done still outranks stuck work", panesSaying([3]string{"work", "", at(time.Hour)}, [3]string{"done", "", at(3 * time.Hour)}), 1},
		{"stuck work alone still speaks (the window's own stale rule judges it)", panesSaying([3]string{"work", "", at(time.Hour)}, [3]string{}), 0},
		{"stuck work over nothing else but a bare done pane", panesSaying([3]string{"work", "", at(time.Hour)}, [3]string{"done", "", ""}), 1},
		{"a work report with no stamp cannot be aged, so it is never stuck", panesSaying([3]string{"work", "", ""}, [3]string{"done", "", at(30 * time.Second)}), 0},
		{"a wait outranks everything, stuck work or not", panesSaying([3]string{"work", "", at(time.Hour)}, [3]string{"wait", "", at(time.Hour)}), 1},
		{"two stuck work panes: the newest of them", panesSaying([3]string{"work", "a", at(2 * time.Hour)}, [3]string{"work", "b", at(time.Hour)}), 1},
	} {
		if got, _ := speaking(c.panes, now); got != c.want {
			t.Errorf("%s: speaking = %d, want %d", c.name, got, c.want)
		}
	}
}

// Read from rows the way the map does: the window reports the done pane, its
// headline is the done line, the stuck pane no longer counts as working (so a queued
// line can show), and a pane that is still working keeps the window's voice.
func TestAWindowWithAStuckWorkPaneSpeaksForTheDonePane(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	at := func(ago time.Duration) string { return strconv.FormatInt(now.Add(-ago).Unix(), 10) }
	rows := func(workAgo time.Duration) string {
		return strings.Join([]string{
			paneRow(map[field]string{fPaneID: "%1", fStatus: "work", fStatusAt: at(workAgo), fCommand: "claude"}),
			paneRow(map[field]string{fPaneID: "%2", fStatus: "done", fNote: "DONE: landed", fStatusAt: at(30 * time.Second), fIdle: "fix-flake +2 queued"}),
		}, "\n")
	}
	w := parseWindowsAt(rows(time.Hour), now)[0]
	if w.Hook != KindDone || w.Speaker != "%2" || w.Voice.Role == voiceDoing {
		t.Fatalf("an hour-old work pane held the voice: hook %v speaker %q voice %+v", w.Hook, w.Speaker, w.Voice)
	}
	if w.Voice.Text != "fix-flake +2 queued" {
		t.Errorf("nothing is working, so the queued line is the headline; got %+v", w.Voice)
	}
	w = parseWindowsAt(rows(2*time.Minute), now)[0]
	if w.Hook != KindWork || w.Speaker != "%1" || w.Voice.Text != "claude working" {
		t.Fatalf("a pane that reported work two minutes ago lost the voice: hook %v speaker %q voice %+v", w.Hook, w.Speaker, w.Voice)
	}
}

// The same through a real tmux: two panes of one window, set the way `hook` sets them
// (pane options), one `work` stamped an hour ago by an agent that has since died, one
// `done` stamped a moment ago. The listing the map reads says done.
func TestStuckWorkPaneYieldsInARealWindow(t *testing.T) {
	h := newHarness(t)
	w := h.windows[1]
	second := h.must(t, "split-window", "-d", "-P", "-F", "#{pane_id}", "-t", h.c.Session+":"+w, "sleep 10000")
	first := strings.Fields(h.must(t, "list-panes", "-t", h.c.Session+":"+w, "-F", "#{pane_id}"))[0]
	stamp := func(ago time.Duration) string { return strconv.FormatInt(time.Now().Add(-ago).Unix(), 10) }
	for pane, set := range map[string][3]string{first: {"work", "", stamp(time.Hour)}, second: {"done", "DONE: landed", stamp(20 * time.Second)}} {
		h.must(t, "set-option", "-p", "-t", pane, "@tw_status", set[0])
		h.must(t, "set-option", "-p", "-t", pane, "@tw_note", set[1])
		h.must(t, "set-option", "-p", "-t", pane, "@tw_status_at", set[2])
	}
	ws, e := h.c.windows()
	if e != nil {
		t.Fatal(e)
	}
	for _, win := range ws {
		if win.ID == w {
			if win.Hook != KindDone || win.Speaker != second || win.Voice.Text != "DONE: landed" {
				t.Fatalf("an hour-old work pane held the window: hook %v speaker %q (the done pane is %q) voice %+v", win.Hook, win.Speaker, second, win.Voice)
			}
			// And with the agent reporting again, it speaks again.
			h.must(t, "set-option", "-p", "-t", first, "@tw_status_at", stamp(time.Second))
			ws, _ = h.c.windows()
			for _, win := range ws {
				if win.ID == w && (win.Hook != KindWork || win.Speaker != first) {
					t.Fatalf("a fresh work report did not speak: hook %v speaker %q", win.Hook, win.Speaker)
				}
			}
			return
		}
	}
	t.Fatal("the window is not in the listing")
}
