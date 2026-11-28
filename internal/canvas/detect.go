package canvas

import (
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Agent detectors (2026-11-22, agent-detectors).
//
// Bob, 2026-11-22: "this is for agential work in my case so optional detectors
// sounds like a good approach". A Detector reads one pane's command, title and
// recent screen lines and says what an agent in that pane is doing: working,
// waiting for approval or input, idle at its input box, or done (it printed its
// turn-ending marker), or nothing when the pane is not its agent. Detectors are
// off by default (Model.detectors, the "detectors" object of the layout file, and
// the palette's "Agent detectors" toggle); with them off nothing in this file runs
// and no pane is captured for it.
//
// The rules are a port of ~/repos/ai-kit/tools/pane-watch, as of ai-kit commit
// e54d8ab (2026-11-18, "pane-watch: match "Reason:" only at the start of a line"):
// its prompt_re, busy_claude, busy_codex and WORKER (DONE|WAITING) marker with
// its --ignore default, tested in its order (prompt, then busy, then marker, then
// idle) over the last 25 non-blank lines of the screen, busy over the bottom
// 12 (Claude) or 8 (Codex). Where this port departs from pane-watch, the reason
// is written next to the line:
//
//   - pane-watch watches one pane over time and compares marker counts with the
//     count when it began; the map has no "when it began", so a marker line
//     visible at the bottom of an idle agent's screen reads as done (or waiting).
//   - a marker followed on screen by a newer echoed prompt (not the input box) is
//     stale: the first turn's WORKER DONE can stay above a second turn that ended
//     without one, and pane-watch's count comparison would have caught that.
//   - pane-watch joins wrapped lines (capture-pane -J); the map reads the screen
//     near-snippets captured (no -J), so a marker must start its line, after at
//     most a bullet, or the tail of a wrapped echo of the brief would match.
//   - pane-watch reads Codex's recent scrollback (-S -60); the map has the visible
//     screen only.

// AgentState is what a detector says about a pane.
type AgentState uint8

const (
	AgentNone    AgentState = iota // not an agent pane, or nothing known yet
	AgentWorking                   // a busy line shows
	AgentWaiting                   // an approval or confirmation prompt, or a WORKER WAITING marker
	AgentIdle                      // at its input box, nothing running, no marker
	AgentDone                      // not busy, and its turn ended with a WORKER DONE marker
)

func (s AgentState) String() string {
	return [...]string{"none", "working", "waiting", "idle", "done"}[s]
}

// Detector recognises one kind of agent. Name is its key in the layout file's
// "detectors" object.
type Detector interface {
	Name() string
	// Candidate says, from the pane's command and title alone, that the pane may
	// run this agent. Only candidate panes are captured for detection when their
	// card is not drawn at the near level, so it must be cheap and must not be
	// loose: a shell must not be a candidate.
	Candidate(command, title string) bool
	// Detect reads the pane. lines is the pane's visible screen as plain text
	// (Screen.Lines), possibly empty before the first capture. It returns
	// AgentNone for a pane that does not look like this agent.
	Detect(command, title string, lines []string) AgentState
}

// Detectors lists every detector the map knows, in the order they are tried.
var Detectors = []Detector{claudeDetector, codexDetector}

// agentRules is one agent's recognition and state rules; the two detectors differ
// only in these.
type agentRules struct {
	name string
	// command and title say a pane runs the agent; sig says the screen does.
	command func(command string) bool
	title   func(title string) bool
	sig     *regexp.Regexp
	busy    *regexp.Regexp
	busyTop int // busy lines are looked for in this many of the bottom lines
}

// screenTail is how many non-blank lines of the screen are judged (pane-watch snap()).
const screenTail = 25

var (
	// pane-watch prompt_re, plus shapes recorded from real screens that it does not
	// list: Claude Code 2.1.330's folder-trust screen ends "Enter to confirm · Esc
	// to cancel", and its file-write approval asks "Do you want to create
	// hello.txt?" over a list whose first row is "❯ 1. Yes"; Codex 0.169.0's update
	// prompt is a list whose first row is "› 1. Update now" under "enter continue ·
	// esc skip". So any list whose first row carries the cursor (❯ or ›) is a
	// prompt, as is a ">" cursor on a first row "1. Yes".
	promptRe = regexp.MustCompile(`Would you like|Press enter|enter to submit|Enter to confirm|Do you want to proceed|Do you want to make|Allow command|\[y/N\]|Yes, proceed|Allow Computer Use|^[\s│┃>]*Reason:|^\s*[❯›]\s*1\.\s+\S|^\s*>\s*1\.\s+Yes`)
	// pane-watch's marker (--done) and its --ignore default (the manager's own
	// messages and a pasted brief's `WORKER DONE: <status>` template line). The
	// marker must start its line (see the departures above).
	markerRe = regexp.MustCompile(`^\s*(?:[⏺●•·*-]\s*)?WORKER (DONE|WAITING):`)
	ignoreRe = regexp.MustCompile(`Manager|manager|end your turn|<`)

	versionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+`)
	shells    = map[string]bool{"zsh": true, "bash": true, "fish": true, "sh": true, "dash": true, "ksh": true, "tcsh": true, "nu": true}
)

var (
	claudeDetector Detector = agentRules{
		name: "claude",
		// Tmux reports Claude Code's version as the command (2.1.330).
		command: func(c string) bool {
			return strings.Contains(strings.ToLower(c), "claude") || versionRe.MatchString(c)
		},
		// Claude Code titles its pane "✳ Claude Code" or "✳ <task>" (a braille spinner
		// while it works, in some versions).
		title: func(t string) bool {
			r := []rune(strings.TrimSpace(t))
			return len(r) >= 2 && (r[0] == '✳' || (r[0] >= 0x2800 && r[0] <= 0x28ff)) && r[1] == ' '
		},
		// pane-watch's guess for a Claude pane without a clue in the command, plus the
		// banner Claude Code 2.1.330 draws and the mode line it ends with. pane-watch's
		// "? for shortcuts" is left out: Codex 0.169.0's footer says it too, and a
		// Codex screen must not read as Claude's.
		sig:     regexp.MustCompile(`Claude Code v[0-9]|⏵⏵|bypass permissions|(auto|manual) mode on|accept edits on`),
		busy:    regexp.MustCompile(`[\p{L}’'-]+… \((?:[0-9]+[hm] )*[0-9]+s|[\p{L}’'-]+… \((?:deep in thought|still thinking|thinking)|esc to interrupt`),
		busyTop: 12,
	}
	// Checked against real Codex 0.169.0 screens (testdata/agents/codex-*.txt, the
	// recorded ones: update prompt, idle, working, working with a command, done,
	// idle after a later turn). Not yet recorded: an approval prompt, a WORKER WAITING
	// marker and "Waiting for background terminal"; those fixtures are synthetic and
	// built from pane-watch's strings. tmux reports the command as "codex"; Codex set
	// no pane title in the recording (it stayed the shell's command line), so the
	// title is not a clue, and a shell left titled "codex …" must not be a candidate.
	codexDetector Detector = agentRules{
		name:    "codex",
		command: func(c string) bool { return strings.Contains(strings.ToLower(c), "codex") },
		title:   func(string) bool { return false },
		sig:     regexp.MustCompile(`OpenAI Codex|Ask Codex to do anything`),
		busy:    regexp.MustCompile(`Working \(|esc to|Waiting for background`),
		busyTop: 8,
	}
)

func (r agentRules) Name() string { return r.name }

func (r agentRules) Candidate(command, title string) bool {
	return r.command(command) || (r.title(title) && !shells[command])
}

func (r agentRules) Detect(command, title string, lines []string) AgentState {
	tail := lastNonBlank(lines, screenTail)
	if len(tail) == 0 {
		return AgentNone
	}
	if !r.Candidate(command, title) && !r.sig.MatchString(strings.Join(tail, "\n")) {
		return AgentNone
	}
	for _, l := range tail {
		if promptRe.MatchString(l) {
			return AgentWaiting
		}
	}
	for _, l := range tail[max(0, len(tail)-r.busyTop):] {
		if r.busy.MatchString(l) {
			return AgentWorking
		}
	}
	// The last marker on the screen decides; lines that echo the manager's words
	// are skipped, and so is a marker followed by a newer prompt of Bob's or the
	// manager's (the recorded claude-idle-after-reject screen: the first turn's
	// WORKER DONE still shows above a second turn that ended without one).
	marker := ""
	box := lastPromptLine(tail)
	for i, l := range tail {
		if m := markerRe.FindStringSubmatch(l); m != nil && !ignoreRe.MatchString(l) {
			marker = m[1]
		} else if i != box && echoesPrompt(tail, i) {
			marker = ""
		}
	}
	switch marker {
	case "DONE":
		return AgentDone
	case "WAITING":
		return AgentWaiting
	}
	return AgentIdle
}

var (
	// promptLineRe starts a line the agent shows a prompt on: Claude Code's ❯,
	// Codex's › or a plain >, then some text.
	promptLineRe = regexp.MustCompile(`^\s*[❯›>][\s\x{a0}]+\S`)
	ruleRe       = regexp.MustCompile(`^\s*[─╌━]{8,}`)
)

// promptishRe is any line that starts at a prompt glyph, empty or not.
// Claude Code writes a no-break space after its ❯ (recorded: U+00A0), which \s
// does not match in Go.
var promptishRe = regexp.MustCompile(`^\s*[❯›>](?:[\s\x{a0}]|$)`)

// lastPromptLine is the index of the last line that starts at a prompt glyph: the
// input box, which both agents draw below everything else (Claude Code between two
// horizontal rules, Codex bare, above its status lines: "› Ask Codex to do
// anything"). -1 when there is none.
func lastPromptLine(tail []string) int {
	for i := len(tail) - 1; i >= 0; i-- {
		if promptishRe.MatchString(tail[i]) {
			return i
		}
	}
	return -1
}

// echoesPrompt says tail[i] is a submitted prompt echoed into the transcript: a
// prompt line with text that is not the input box (the caller passes the last
// prompt line as the box; a line between two horizontal rules is one too).
func echoesPrompt(tail []string, i int) bool {
	if !promptLineRe.MatchString(tail[i]) {
		return false
	}
	return !(i > 0 && ruleRe.MatchString(tail[i-1])) && !(i+1 < len(tail) && ruleRe.MatchString(tail[i+1]))
}

// lastNonBlank is the last n lines of lines that have something on them.
func lastNonBlank(lines []string, n int) []string {
	var out []string
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		if strings.TrimFunc(lines[i], unicode.IsSpace) != "" {
			out = append(out, lines[i])
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// agentRank orders the states for a card's rollup: what needs Bob most first. A
// finished worker needs reviewing before a busy one needs anything.
func agentRank(s AgentState) int {
	switch s {
	case AgentWaiting:
		return 4
	case AgentDone:
		return 3
	case AgentWorking:
		return 2
	case AgentIdle:
		return 1
	}
	return 0
}

// kind is the status kind that draws the state (palette.go), or KindNone.
func (s AgentState) kind() Kind {
	switch s {
	case AgentWorking:
		return KindAgentWork
	case AgentWaiting:
		return KindAgentWait
	case AgentIdle:
		return KindAgentIdle
	case AgentDone:
		return KindAgentDone
	}
	return KindNone
}

// detectorsOn lists the enabled detectors, in order; nil when none is.
func (m *Model) detectorsOn() []Detector {
	var on []Detector
	for _, d := range Detectors {
		if m.detectors[d.Name()] {
			on = append(on, d)
		}
	}
	return on
}

// detectAgents recomputes what the enabled detectors say about each of the card's
// panes, from the cached screens (snippet.go) and the pane's command and title: no
// tmux call. A pane the command and title mark as a candidate is read whatever its
// screen age, since a fresh capture is on its way; a pane only the screen
// identifies must have a screen no older than the window's latest output, so a
// finished agent's old screen cannot hold a shell pane in its state. It reports
// whether a pane's state changed.
func (t *Tile) detectAgents(on []Detector) bool {
	var next map[string]AgentState
	for i := range t.Panes {
		p := &t.Panes[i]
		s := t.Screens[p.ID]
		if p.Dead || s == nil || len(s.Lines) == 0 {
			continue
		}
		fresh := s.Activity >= t.Sig.Output
		for _, d := range on {
			if !d.Candidate(p.Command, p.Title) && !fresh {
				continue
			}
			if st := d.Detect(p.Command, p.Title, s.Lines); st != AgentNone {
				if next == nil {
					next = map[string]AgentState{}
				}
				next[p.ID] = st
				break
			}
		}
	}
	changed := len(next) != len(t.Agents)
	for id, st := range next {
		if t.Agents[id] != st {
			changed = true
		}
	}
	t.Agents = next
	return changed
}

// detectAll reads every card's panes with the enabled detectors. It runs when what
// the detectors read changes (a reconcile, which brings new commands and titles; a
// capture, which brings new screens; the switch) and never per frame: compose
// would otherwise run every regular expression on every pan event (found by
// profiling ten agent cards panning, 2026-11-22: 39% of the map's CPU).
func (m *Model) detectAll() {
	on := m.detectorsOn()
	for _, t := range m.Tiles {
		if (len(on) > 0 || t.Agents != nil) && t.detectAgents(on) {
			t.Dirty = true
			m.Dirty = true
		}
	}
}

// agentKind is the card's rollup: the kind of its most pressing pane state.
func (t *Tile) agentKind() Kind {
	best := AgentNone
	for _, st := range t.Agents {
		if agentRank(st) > agentRank(best) {
			best = st
		}
	}
	return best.kind()
}

// agentCandidate says an enabled detector would read this pane even when its card
// is not near, so it is captured on activity (snippet.go wantedCaptures).
func agentCandidate(on []Detector, p *Pane) bool {
	if p.Dead {
		return false
	}
	for _, d := range on {
		if d.Candidate(p.Command, p.Title) {
			return true
		}
	}
	return false
}

// toggleDetectors switches every detector on, or all off when any is on. Off
// clears what they read at once and stops their captures; on makes every cached
// screen due, so cards read their panes as soon as the next event runs.
func (m *Model) toggleDetectors() {
	if len(m.detectorsOn()) > 0 {
		m.detectors = nil
	} else {
		m.detectors = map[string]bool{}
		for _, d := range Detectors {
			m.detectors[d.Name()] = true
		}
		for _, t := range m.Tiles {
			for _, s := range t.Screens {
				s.At = time.Time{}
			}
		}
	}
	m.markAll()
	m.detectAll()
	m.refreshStatuses()
	_ = m.saveLayout()
}
