package canvas

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// agentFixture is a recorded screen (testdata/agents): a header of "# key: value"
// lines (command, title, the state it should read as, where it came from), "---",
// then the screen as capture-pane printed it.
type agentFixture struct {
	name, command, title string
	want                 AgentState
	lines                []string
}

func agentFixtures(t *testing.T) []agentFixture {
	t.Helper()
	files, err := filepath.Glob("testdata/agents/*.txt")
	if err != nil || len(files) == 0 {
		t.Fatalf("no recorded screens in testdata/agents: %v", err)
	}
	var out []agentFixture
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		head, body, ok := strings.Cut(string(data), "\n---\n")
		if !ok {
			t.Fatalf("%s: no --- line", f)
		}
		fx := agentFixture{name: strings.TrimSuffix(filepath.Base(f), ".txt"), lines: strings.Split(strings.TrimRight(body, "\n"), "\n")}
		for _, l := range strings.Split(head, "\n") {
			k, v, _ := strings.Cut(strings.TrimPrefix(l, "# "), ": ")
			switch k {
			case "command":
				fx.command = v
			case "title":
				fx.title = v
			case "want":
				for s := AgentNone; s <= AgentDone; s++ {
					if s.String() == v {
						fx.want = s
					}
				}
				if fx.want == AgentNone {
					t.Fatalf("%s: unknown state %q", f, v)
				}
			}
		}
		out = append(out, fx)
	}
	return out
}

func detectorNamed(name string) Detector {
	for _, d := range Detectors {
		if d.Name() == name {
			return d
		}
	}
	return nil
}

// Each recorded screen reads as the state it was recorded in, to the detector that
// names it and to no other.
func TestDetectorsReadRecordedScreens(t *testing.T) {
	seen := map[AgentState]bool{}
	for _, fx := range agentFixtures(t) {
		agent, _, _ := strings.Cut(fx.name, "-")
		d := detectorNamed(agent)
		if d == nil {
			t.Fatalf("%s: no detector %q", fx.name, agent)
		}
		if !d.Candidate(fx.command, fx.title) && fx.name != "claude-trust" {
			t.Errorf("%s: not a candidate by command %q and title %q", fx.name, fx.command, fx.title)
		}
		if got := d.Detect(fx.command, fx.title, fx.lines); got != fx.want {
			t.Errorf("%s: %s detector reads %v, want %v", fx.name, agent, got, fx.want)
		}
		for _, other := range Detectors {
			if other.Name() != agent {
				if got := other.Detect(fx.command, fx.title, fx.lines); got != AgentNone {
					t.Errorf("%s: the %s detector claims the screen (%v)", fx.name, other.Name(), got)
				}
			}
		}
		seen[fx.want] = true
	}
	for s := AgentWorking; s <= AgentDone; s++ {
		if !seen[s] {
			t.Errorf("no recorded screen for state %v", s)
		}
	}
}

// Recorded screens carry no home path or user name.
func TestRecordedScreensAreClean(t *testing.T) {
	home, _ := os.UserHomeDir()
	for _, fx := range agentFixtures(t) {
		text := strings.Join(fx.lines, "\n") + fx.title + fx.command
		for _, bad := range []string{"/Users/", home, "atom" + "bob", "claude-502", "@" + "gmail"} {
			if bad != "" && strings.Contains(text, bad) {
				t.Errorf("%s contains %q", fx.name, bad)
			}
		}
	}
}

// The rules themselves, on small screens: pane-watch's order (prompt, busy, marker,
// idle), its markers and ignore list, and the departures written in detect.go.
func TestDetectorRules(t *testing.T) {
	claude, codex := detectorNamed("claude"), detectorNamed("codex")
	pad := func(rows ...string) []string { return append(append([]string{"", "output above"}, rows...), "", "") }
	for _, tc := range []struct {
		name  string
		d     Detector
		cmd   string
		lines []string
		want  AgentState
	}{
		{"claude spinner with seconds", claude, "2.1.330", pad("✻ Frosting… (2s · ↓ 115 tokens)", "❯ "), AgentWorking},
		{"claude spinner with minutes", claude, "2.1.330", pad("✶ Pondering… (1m 4s · esc to interrupt)"), AgentWorking},
		{"claude spinner thinking", claude, "claude", pad("· Pondering… (thinking)"), AgentWorking},
		{"claude first spinner frame has only the footer", claude, "2.1.330", pad("✻ Frosting…", "manual mode on · esc to interrupt"), AgentWorking},
		{"claude old spinner high above does not hold it busy", claude, "2.1.330", append(append([]string{"✻ Frosting… (2s · ↓ 1 tokens)"}, make([]string, 0)...), []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m"}...), AgentIdle},
		{"approval before busy: codex keeps its busy line while a prompt waits", codex, "codex", pad("• Working (4s • esc to interrupt)", "Would you like to run the following command?"), AgentWaiting},
		{"press enter", codex, "codex", pad("Press enter to confirm or esc to cancel"), AgentWaiting},
		{"claude proceed", claude, "2.1.330", pad("Do you want to proceed?", "❯ 1. Yes"), AgentWaiting},
		{"numbered yes alone", claude, "2.1.330", pad(" ❯ 1. Yes", "   2. No"), AgentWaiting},
		{"Reason at the start of a line", codex, "codex", pad("│ Reason: needs network"), AgentWaiting},
		{"Reason inside a line of code is not a prompt", codex, "codex", pad("	wantErr := Reason: string // why", "› "), AgentIdle},
		{"a marker above a newer prompt is stale", claude, "2.1.330", pad("  WORKER DONE: ok", "❯ do the next thing", "⏺ done, nothing to report", "──────────", "❯ ", "──────────"), AgentIdle},
		{"a draft in the input box does not hide a marker", claude, "2.1.330", pad("  WORKER DONE: ok", "──────────────", "❯ half a draft", "──────────────"), AgentDone},
		{"marker done", claude, "2.1.330", pad("  WORKER DONE: READY FOR REVIEW", "❯ "), AgentDone},
		{"marker done after a bullet", codex, "codex", pad("• WORKER DONE: PAUSED CLEANLY", "› "), AgentDone},
		{"marker waiting", claude, "2.1.330", pad("  WORKER WAITING: CHECK SLOT"), AgentWaiting},
		{"the last marker wins", claude, "2.1.330", pad("  WORKER WAITING: CHECK SLOT", "  ...", "  WORKER DONE: ok"), AgentDone},
		{"the brief's template line is ignored", claude, "2.1.330", pad("  end your turn with one line: WORKER DONE: <status>", "❯ "), AgentIdle},
		{"a manager's note is ignored", claude, "2.1.330", pad("  Manager: when you finish print WORKER DONE: ok"), AgentIdle},
		{"the tail of a wrapped echo is not a marker", claude, "2.1.330", pad("❯ Create a file named hello.txt. Then end your turn with the", "  line WORKER DONE: ok"), AgentIdle},
		{"busy beats a marker", claude, "2.1.330", pad("  WORKER DONE: ok", "✻ Frosting… (2s)"), AgentWorking},
		{"idle", claude, "2.1.330", pad("❯ ", "  ⏸ manual mode on"), AgentIdle},
		{"codex busy", codex, "codex", pad("• Working (12s • esc to interrupt)", "› Ask Codex"), AgentWorking},
		{"codex background wait", codex, "codex", pad("Waiting for background terminal"), AgentWorking},
		{"codex idle", codex, "codex", pad("› Ask Codex to do anything"), AgentIdle},
		{"a numbered list with the cursor on its first row is a prompt (Codex update prompt)", codex, "codex", pad("› 1. Update now (runs `brew upgrade --cask codex`)", "  2. Skip", "  enter continue · esc skip"), AgentWaiting},
		{"codex marker above its bare input box stays done", codex, "codex", pad("• done", "  WORKER DONE: READY FOR REVIEW", "  Worked for 11s • 16:51", "", "› Ask Codex to do anything", "  GPT-6.1-Sol low · 5h 90% left"), AgentDone},
		{"codex marker above a newer prompt is stale", codex, "codex", pad("  WORKER DONE: READY FOR REVIEW", "› Run: touch x", "• Ran touch x", "", "› Ask Codex to do anything", "  GPT-6.1-Sol low"), AgentIdle},
		{"the no-break space after Claude's cursor still marks its input box", claude, "2.1.330", pad("  WORKER DONE: ok", "──────────", "❯\u00a0", "──────────"), AgentDone},
		{"a Codex screen is not Claude's, whatever its command says", claude, "node", pad("› Ask Codex to do anything", "← for agents · ? for shortcuts"), AgentNone},
		{"and is Codex's by its own banner", codex, "node", pad("› Ask Codex to do anything", "← for agents · ? for shortcuts"), AgentIdle},
		{"no screen yet", claude, "2.1.330", nil, AgentNone},
		{"blank screen", claude, "2.1.330", []string{"", "  ", ""}, AgentNone},
		{"a shell is not an agent", claude, "zsh", pad("➜  repo ls", "Do you want to proceed?"), AgentNone},
		{"another agent's busy line does not fit", claude, "codex", pad("• Working (4s • esc to interrupt)"), AgentNone},
	} {
		if got := tc.d.Detect(tc.cmd, "", tc.lines); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The command and the title say a pane may run Claude Code; a screen can say so
// when they do not; a shell never is a candidate.
func TestDetectorCandidates(t *testing.T) {
	claude := detectorNamed("claude")
	for _, tc := range []struct {
		cmd, title string
		want       bool
	}{
		{"2.1.330", "", true}, // tmux reports the version as the command
		{"claude", "", true},
		{"node", "✳ Claude Code", true},
		{"node", "⠂ fix the build", true}, // a braille spinner title
		{"zsh", "✳ Claude Code", false},   // an exited agent's title left on a shell
		{"zsh", "", false},
		{"vim", "notes", false},
		{"node", "", false},
	} {
		if got := claude.Candidate(tc.cmd, tc.title); got != tc.want {
			t.Errorf("Candidate(%q, %q) = %v, want %v", tc.cmd, tc.title, got, tc.want)
		}
	}
	// Codex sets no title worth trusting (the recording's stayed the shell's command
	// line), so a shell left titled with a codex command line is not a candidate.
	codex := detectorNamed("codex")
	for _, tc := range []struct {
		cmd, title string
		want       bool
	}{{"codex", "", true}, {"zsh", "codex -m gpt-6.1-sol", false}, {"node", "codex", false}} {
		if got := codex.Candidate(tc.cmd, tc.title); got != tc.want {
			t.Errorf("codex Candidate(%q, %q) = %v, want %v", tc.cmd, tc.title, got, tc.want)
		}
	}
	// By screen alone, the pane is read though the command says nothing.
	idle := agentFixtureNamed(t, "claude-idle")
	if got := claude.Detect("node", "", idle.lines); got != AgentIdle {
		t.Errorf("a Claude screen under command node reads %v, want idle", got)
	}
}

func agentFixtureNamed(t *testing.T, name string) agentFixture {
	t.Helper()
	for _, fx := range agentFixtures(t) {
		if fx.name == name {
			return fx
		}
	}
	t.Fatalf("no fixture %s", name)
	return agentFixture{}
}

// capturing answers captureArgs calls with the screens given by pane ID, as tmux would.
func capturing(screens map[string][]string, runs *int) func(args ...string) (string, error) {
	return func(args ...string) (string, error) {
		*runs++
		var out []string
		for i, a := range args {
			if a == "display-message" {
				id := args[i+3]
				out = append(out, strings.Fields(args[i+4])[0]+" 4242 "+id)
				out = append(out, screens[id]...)
			}
		}
		return strings.Join(out, "\n"), nil
	}
}

// capture takes one batch if one is due.
func capture(m *Model) bool {
	cmd := m.captureCmd()
	if cmd == nil {
		return false
	}
	m.takeCaptures(cmd().(captureDone))
	return true
}

// With detectors off nothing agent-specific runs: no capture for a card below the
// near level, nothing read, no state, no mark.
func TestDetectorsOffRunNothing(t *testing.T) {
	m, tile := snippetModel()
	runs := 0
	m.snip.run = capturing(map[string][]string{"%1": agentFixtureNamed(t, "claude-working").lines}, &runs)
	m.clock = func() time.Time { return snipT0.Add(time.Hour) }
	tile.near = false // drawn at mid: not wanted for drawing
	if reqs := m.wantedCaptures(m.now()); len(reqs) != 0 {
		t.Fatalf("detectors off, a mid card: %d captures wanted", len(reqs))
	}
	tile.near = true
	for capture(m) {
	}
	if tile.Agents != nil || tile.Status.Agent != KindNone || tile.agentKind() != KindNone {
		t.Errorf("detectors off, yet agent state was read: %v %v", tile.Agents, tile.Status.Agent)
	}
	if got := tile.paneKind(&tile.Panes[0]); got != KindNone {
		t.Errorf("pane kind %v with detectors off, want none", got)
	}
	if m.detectorsOn() != nil {
		t.Error("detectors on by default")
	}
}

// With detectors on, an agent-looking pane is captured on a card that is not near,
// and only that pane: the shell beside it is not.
func TestAgentPanesAreCapturedBelowNear(t *testing.T) {
	m, tile := snippetModel()
	runs := 0
	m.snip.run = capturing(map[string][]string{"%1": agentFixtureNamed(t, "claude-working").lines}, &runs)
	m.clock = func() time.Time { return snipT0.Add(time.Hour) }
	m.detectors = map[string]bool{"claude": true}
	tile.near = false
	reqs := m.wantedCaptures(m.now())
	if len(reqs) != 1 || reqs[0].pane != "%1" {
		t.Fatalf("wanted %+v, want only the claude pane %%1", reqs)
	}
	if !capture(m) || runs != 1 {
		t.Fatalf("no batch, or %d runs", runs)
	}
	if got := tile.Agents["%1"]; got != AgentWorking {
		t.Fatalf("pane %%1 reads %v, want working", got)
	}
	if _, ok := tile.Agents["%2"]; ok {
		t.Error("the shell pane has an agent state")
	}
	if tile.Status.Agent != KindAgentWork || tile.Status.Top() != KindAgentWork {
		t.Errorf("the card's status %v / top %v, want agent work", tile.Status.Agent, tile.Status.Top())
	}
	// Quiet window, same activity: not captured again.
	m.clock = func() time.Time { return snipT0.Add(time.Hour + time.Minute) }
	if capture(m) {
		t.Error("an unchanged agent pane was captured again")
	}
	// An off-map card is left alone.
	tile.Layout.OffMap = true
	tile.Sig.Output += 10
	if reqs := m.wantedCaptures(m.now().Add(time.Minute)); len(reqs) != 0 {
		t.Errorf("an off-map card's panes were wanted: %+v", reqs)
	}
}

// Ten agent panes, each in its own window at mid, are captured in one tmux call, and
// the next look finds nothing due.
func TestTenAgentPanesAreOneBatch(t *testing.T) {
	var tiles []*Tile
	screens := map[string][]string{}
	for i := 0; i < 10; i++ {
		id := "%" + string(rune('1'+i%9)) + string(rune('0'+i/9))
		tiles = append(tiles, &Tile{ID: "@" + id, Name: "w" + id, Win: Size{80, 24},
			Panes: panes(Pane{ID: id, X: 0, Y: 0, Width: 80, Height: 24, Command: "2.1.330", Title: "✳ Claude Code"})})
		screens[id] = agentFixtureNamed(t, "claude-working").lines
	}
	m := cardModel(120, 44, tiles...)
	m.Context.ServerPID = "4242"
	runs := 0
	m.snip.run = capturing(screens, &runs)
	m.clock = func() time.Time { return snipT0.Add(time.Hour) }
	m.detectors = map[string]bool{"claude": true}
	for _, tl := range tiles {
		tl.near = false
	}
	if !capture(m) || runs != 1 || m.snip.panes != 10 {
		t.Fatalf("runs %d, panes %d: want one tmux call for ten panes", runs, m.snip.panes)
	}
	if capture(m) {
		t.Error("a second batch with nothing new")
	}
	for _, tl := range tiles {
		if tl.Status.Top() != KindAgentWork {
			t.Fatalf("%s reads %v", tl.Name, tl.Status.Top())
		}
	}
	if counts := m.barCounts(); !strings.Contains(counts, markFor(KindAgentWork)+"10") {
		t.Errorf("top bar counts %q, want %s10", counts, markFor(KindAgentWork))
	}
}

// Where agent states rank: below the hook, above the bell (waiting, done, working),
// the idle one below the bell, and all of them above silence and activity.
func TestAgentStatesRank(t *testing.T) {
	for _, tc := range []struct {
		name string
		s    Status
		want Kind
	}{
		{"agent work beats active and quiet", Status{Agent: KindAgentWork, Active: true, Silent: true}, KindAgentWork},
		{"agent idle beats quiet", Status{Agent: KindAgentIdle, Silent: true}, KindAgentIdle},
		{"agent idle beats active", Status{Agent: KindAgentIdle, Active: true}, KindAgentIdle},
		{"detected wait outranks work", Status{Agent: KindAgentWait, Hook: KindWork}, KindAgentWait},
		{"hook done outranks detected done", Status{Agent: KindAgentDone, Hook: KindDone, Bell: true}, KindDone},
		{"agent waiting beats the bell", Status{Agent: KindAgentWait, Bell: true}, KindAgentWait},
		{"agent working beats the bell", Status{Agent: KindAgentWork, Bell: true}, KindAgentWork},
		{"the bell beats an idle agent", Status{Agent: KindAgentIdle, Bell: true}, KindBell},
		{"dead first", Status{Agent: KindAgentWait, Dead: true}, KindDead},
	} {
		if got := tc.s.Top(); got != tc.want {
			t.Errorf("%s: top %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A card's mark is its most pressing pane's: waiting, then done, then working, then idle;
// each pane keeps its own state.
func TestAgentRollupAndPaneMarks(t *testing.T) {
	tile := &Tile{ID: "@1", Name: "workers", Win: Size{100, 30}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 49, Height: 30, Command: "2.1.330"},
		Pane{ID: "%2", X: 50, Y: 0, Width: 50, Height: 30, Command: "2.1.330"},
		Pane{ID: "%3", X: 0, Y: 0, Width: 5, Height: 5, Command: "zsh"})}
	for _, tc := range []struct {
		a, b AgentState
		want Kind
	}{
		{AgentWorking, AgentIdle, KindAgentWork},
		{AgentWorking, AgentDone, KindAgentDone},
		{AgentDone, AgentWaiting, KindAgentWait},
		{AgentIdle, AgentNone, KindAgentIdle},
		{AgentNone, AgentNone, KindNone},
	} {
		tile.Agents = map[string]AgentState{"%1": tc.a, "%2": tc.b}
		if got := tile.agentKind(); got != tc.want {
			t.Errorf("rollup of %v and %v = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
	tile.Agents = map[string]AgentState{"%1": AgentWorking, "%2": AgentWaiting}
	tile.refreshStatus(snipT0, 0, false)
	if got := tile.paneKind(&tile.Panes[0]); got != KindAgentWork {
		t.Errorf("pane 1 kind %v, want agent work", got)
	}
	if got := tile.paneKind(&tile.Panes[1]); got != KindAgentWait {
		t.Errorf("pane 2 kind %v, want agent wait", got)
	}
	if got := tile.paneKind(&tile.Panes[2]); got != KindNone {
		t.Errorf("the shell pane reads %v, want none", got)
	}
	tile.Status.Hook = KindFail // a wait outranks the hook on its own pane
	for i := range tile.Panes {
		tile.Panes[i].Status = "fail" // a window-wide value, which every pane reads back
	}
	for i := range tile.Panes {
		want := KindFail
		if i == 1 {
			want = KindAgentWait
		}
		if got := tile.paneKind(&tile.Panes[i]); got != want {
			t.Errorf("pane %d with a hook reads %v, want %v", i, got, want)
		}
	}
	tile.Panes[0].Dead = true
	if got := tile.paneKind(&tile.Panes[0]); got != KindDead {
		t.Errorf("dead pane reads %v", got)
	}
}

// Every agent mark is one code point of two cells (or one ASCII cell) and differs
// from every other mark, and each fill keeps the dark title text readable.
func TestAgentMarksAndLooks(t *testing.T) {
	seen := map[string]Kind{}
	for _, k := range []Kind{KindAgentWait, KindAgentWork, KindAgentDone, KindAgentIdle} {
		m, ok := Marks[k]
		if !ok {
			t.Fatalf("kind %v has no mark", k)
		}
		for _, s := range []string{m.Emoji, m.ASCII} {
			if other, dup := seen[s]; dup {
				t.Errorf("mark %q is shared by %v and %v", s, k, other)
			}
			seen[s] = k
		}
		if n := len([]rune(m.Emoji)); n != 1 {
			t.Errorf("%v mark %q is %d code points", k, m.Emoji, n)
		}
		if len([]rune(m.ASCII)) != 1 || m.ASCII[0] > 127 {
			t.Errorf("%v ASCII stand-in %q", k, m.ASCII)
		}
		l := Looks[k]
		if c := contrast(colourOf(l.Text), colourOf(l.Fill)); c < 4.5 {
			t.Errorf("%v: title text on its fill has contrast %.1f", k, c)
		}
	}
	for k, m := range Marks {
		if _, agent := map[Kind]bool{KindAgentWait: true, KindAgentWork: true, KindAgentDone: true, KindAgentIdle: true}[k]; agent {
			continue
		}
		if _, dup := seen[m.Emoji]; dup {
			t.Errorf("an agent mark repeats %v's %q", k, m.Emoji)
		}
	}
}

// A pane that only its screen identifies is read only while the screen is no older
// than the window's output: an agent that quit leaves its old screen behind.
func TestScreenOnlyIdentificationNeedsAFreshScreen(t *testing.T) {
	m, tile := snippetModel()
	m.detectors = map[string]bool{"claude": true}
	tile.Panes[1].Command, tile.Panes[1].Title = "node", ""
	tile.Sig.Output = 100
	tile.Screens = map[string]*Screen{"%2": {Lines: agentFixtureNamed(t, "claude-working").lines, Activity: 100}}
	tile.detectAgents(m.detectorsOn())
	if tile.Agents["%2"] != AgentWorking {
		t.Fatalf("a fresh Claude screen under node reads %v", tile.Agents["%2"])
	}
	tile.Sig.Output = 105 // output since the capture: the screen is old
	tile.detectAgents(m.detectorsOn())
	if _, ok := tile.Agents["%2"]; ok {
		t.Errorf("an old screen still identifies the pane: %v", tile.Agents)
	}
}

// The switch: in the palette, saved in the layout file's "detectors", read back, and
// turning it off clears every state at once.
func TestDetectorsToggleAndPersist(t *testing.T) {
	dir := t.TempDir()
	m, tile := snippetModel()
	m.layout, _ = loadLayout(dir)
	runs := 0
	m.snip.run = capturing(map[string][]string{"%1": agentFixtureNamed(t, "claude-approval").lines}, &runs)
	m.clock = func() time.Time { return snipT0.Add(time.Hour) }

	item := func() paletteRow { return paletteRowByID(t, m, "detectors") }
	if it := item(); it.label != "Agent detectors" || it.right != "off" {
		t.Fatalf("palette row %+v, want Agent detectors, off", it)
	}
	item().run(m)
	if it := item(); it.right != "on" {
		t.Fatalf("after the toggle, the palette says %q", it.right)
	}
	for capture(m) {
	}
	if tile.Agents["%1"] != AgentWaiting || tile.Status.Top() != KindAgentWait {
		t.Fatalf("approval prompt reads %v / %v", tile.Agents, tile.Status.Top())
	}
	data, err := os.ReadFile(filepath.Join(dir, "layout.json"))
	if err != nil || !strings.Contains(string(data), `"detectors"`) || !strings.Contains(string(data), `"claude": true`) || !strings.Contains(string(data), `"codex": true`) {
		t.Fatalf("layout file after the toggle (%v):\n%s", err, data)
	}
	if again, _ := loadLayout(dir); !again.detectors["claude"] || !again.detectors["codex"] {
		t.Errorf("reloaded detectors %v", again.detectors)
	}
	item().run(m)
	if tile.Agents != nil || tile.Status.Agent != KindNone || tile.Status.Top() != KindNone {
		t.Errorf("states survive the switch off: %v %v", tile.Agents, tile.Status)
	}
	data, _ = os.ReadFile(filepath.Join(dir, "layout.json"))
	if strings.Contains(string(data), "detectors") {
		t.Errorf("layout file still lists detectors:\n%s", data)
	}
	if again, _ := loadLayout(dir); again.detectors != nil {
		t.Errorf("reloaded detectors %v after off", again.detectors)
	}
}

// One detector can be on by hand in the file; the palette names it.
func TestOneDetectorFromTheFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "layout.json"), []byte(`{"version":1,"cards":true,"camera":{},"windows":{},"detectors":{"claude":true,"codex":false,"nonsense":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, _ := loadLayout(dir)
	m, _ := snippetModel()
	m.layout, m.detectors = store, store.detectors
	if on := m.detectorsOn(); len(on) != 1 || on[0].Name() != "claude" {
		t.Fatalf("detectors on: %v", on)
	}
	if it := paletteRowByID(t, m, "detectors"); it.right != "claude" {
		t.Errorf("palette says %q, want claude", it.right)
	}
	m.toggleDetectors() // any on: all off
	if m.detectorsOn() != nil {
		t.Error("toggle left one on")
	}
}

// countingDetector wraps a detector and counts Detect calls.
type countingDetector struct {
	Detector
	calls *int
}

func (c countingDetector) Detect(command, title string, lines []string) AgentState {
	*c.calls++
	return c.Detector.Detect(command, title, lines)
}

// Detection runs when its inputs change (a capture, a reconcile, the switch), never
// per frame: composing the map, as every pan event does, runs no detector.
func TestComposingRunsNoDetector(t *testing.T) {
	calls := 0
	saved := Detectors
	Detectors = []Detector{countingDetector{claudeDetector, &calls}}
	defer func() { Detectors = saved }()
	m, tile := snippetModel()
	m.detectors = map[string]bool{"claude": true}
	tile.Screens = map[string]*Screen{"%1": {Lines: agentFixtureNamed(t, "claude-working").lines, Activity: 1}}
	m.detectAll()
	if calls == 0 || tile.Agents["%1"] != AgentWorking {
		t.Fatalf("detectAll ran %d detectors, state %v", calls, tile.Agents)
	}
	calls = 0
	for i := 0; i < 50; i++ {
		m.markAll()
		m.compose()
		m.refreshStatuses()
	}
	if calls != 0 {
		t.Errorf("%d detector runs while composing", calls)
	}
}
