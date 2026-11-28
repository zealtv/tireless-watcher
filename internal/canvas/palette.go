package canvas

// Every colour, glyph and priority the tile chrome uses for status lives in this
// file, so changing how the map looks means editing one place.
//
// The palette follows colours.md (this stitch's directory): chosen for separation under
// colour-vision deficiency and contrast on dark terminals, 2026-11-21. Marks, not colour,
// are the primary cue for died, bell and the hook states.
//
// Colours are lipgloss colours written as easyloom writes them: a 256-colour
// index ("214") or a hex string ("#ffaf00"). The values below follow easyloom's
// palette (internal/tui/tui.go, read 2026-11-21): 214 is its warn amber, 81 its
// selected sky-blue, 245/244 its dim greys. Red and the soft green have no
// easyloom counterpart and were chosen to sit beside those.

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Kind names one condition a tile can be in. The status kinds describe any
// program in any window: nothing here names an agent.
type Kind uint8

const (
	KindNone   Kind = iota
	KindDead        // a pane in the window has exited (needs remain-on-exit to stay visible)
	KindBell        // the window rang the terminal bell
	KindSilent      // no output for the silence threshold
	KindActive      // output since the window was last viewed
	// Hook states: a program in the window set the window option @tw_status.
	KindWait // wait: the program wants input
	KindWork // work: the program is busy
	KindDone // done: the program finished
	KindFail // fail: the program failed
	// Agent states (agent-detectors, detect.go): what a detector read from a pane's
	// screen, not what a program declared. A detected wait ranks above non-wait hooks.
	KindAgentWait // an agent is at an approval prompt, or ended its turn with WORKER WAITING
	KindAgentWork // an agent shows its busy line
	KindAgentDone // an agent ended its turn with WORKER DONE
	KindAgentIdle // an agent sits at its input box
	KindStaleWork // an old work report without live work
	KindWatching  // a bare Stop-hook done while the window's own workers still show work
	// Sleep (sleep-state, 2026-11-27): a program said it rests until a wake time. KindSleep
	// is a hook state, set through @tw_status with @tw_wake; KindOverdue is derived, as
	// KindStaleWork is: a sleep whose wake time has passed with no new state.
	KindSleep
	KindOverdue
	KindSelected // not a status: a selected tile that has none
)

// Priority orders the status kinds, strongest first: when several hold at once
// the first one in this list sets the tile's colour and label. The reasoning:
//
//   - dead comes first: a pane that has exited cannot be working or waiting,
//     whatever its window option still says;
//   - a hook state outranks bell (Bob, 2026-11-21): a program that said what it
//     needs says more than a bare bell. A window's own state is its speaking
//     pane's (speaking, voice.go), which picks among the panes' four hook kinds in
//     this order: the most pressing speaks, the newest report breaking a tie;
//   - permission/input waits from either source come before other hooks. This
//     prevents a stale work report from masking the prompt that needs Bob;
//   - a sleep ranks below work and above done (sleep-state, 2026-11-27): a window whose
//     agent said it rests until a time says more than a finished one, while a pane that
//     works or waits in the same window still speaks first. A sleep whose wake time has
//     passed (overdue) sits just above it: it should be awake and has said nothing;
//   - watching sits where a bare done sits, just above it: it is that done, read
//     as "waiting on its workers" while any of them shows work (see Status.Watching);
//   - remaining hook states outrank detected done/working, then bell, then idle;
//   - stale work is a quiet report, below live detector readings and the bell;
//   - bell asks for a person;
//   - silent outranks active because a watcher mostly wants to learn that a busy
//     window has gone quiet, and a window that streams while nobody looks would
//     otherwise show "active" for ever;
//   - active, "output since you last looked", is the weakest.
//
// Selected and focused are not in this list. They never compete for the hue:
// they change the border's shape (see frames) and the title marker, so a
// selected tile that also rang the bell shows both.
var Priority = []Kind{KindDead, KindWait, KindAgentWait, KindFail, KindWork, KindOverdue, KindSleep, KindWatching, KindDone, KindAgentDone, KindAgentWork, KindBell, KindAgentIdle, KindStaleWork, KindSilent, KindActive}

// HookValues maps the text of the @tw_status window option to a kind. The set is
// closed: any other value is ignored, so a window with an unknown value looks as
// if it had none. (A typo shows nothing rather than a guess; `tmux show -w
// @tw_status` tells what a window holds.) Matching trims spaces and ignores case.
var HookValues = map[string]Kind{"wait": KindWait, "work": KindWork, "done": KindDone, "fail": KindFail, "sleep": KindSleep}

// isHook says whether k is one of the kinds a program sets through @tw_status. chromeFor
// takes sleep before it asks, but tests build a status from a kind by it (status_test.go).
func isHook(k Kind) bool {
	return k == KindWait || k == KindWork || k == KindDone || k == KindFail || k == KindSleep
}

// Look is how one kind appears.
type Look struct {
	Fill  lipgloss.Color // border and title-bar colour
	Text  lipgloss.Color // title text on that fill
	Label string         // the status word, for tests and docs; title bars and the sidebar draw the Mark instead
}

// Looks holds the look of every kind. KindNone is a tile with no status and
// nothing special: dim, so that coloured tiles stand out from across the map.
// KindSelected applies only to a selected tile with no status colour of its own
// (its shape cue always applies).
var Looks = map[Kind]Look{
	KindNone:   {Fill: "240", Text: "252"},
	KindDead:   {Fill: "160", Text: "231", Label: "DIED"},
	KindBell:   {Fill: "220", Text: "16", Label: "BELL"},
	KindSilent: {Fill: "102", Text: "16", Label: "QUIET"},
	KindActive: {Fill: "114", Text: "16", Label: "ACTIVE"},
	KindWait:   {Fill: "176", Text: "16", Label: "WAIT"},
	KindWork:   {Fill: "33", Text: "16", Label: "WORK"},
	KindDone:   {Fill: "43", Text: "16", Label: "DONE"},
	KindFail:   {Fill: "202", Text: "16", Label: "FAIL"},
	// Agent states take a lighter neighbour of the hue the hook state that says the
	// same thing has (wait 176 orchid, work 33 blue, done 43 teal), so one family of
	// colour reads both while no two kinds share a fill, even dimmed
	// (TestTitleTextStaysReadableDimmedOrNot); the marks tell a detected state from
	// a declared one. Idle is a muted teal-grey (66, 5.3:1 against its text) apart
	// from silent's grey 102 and the plain card's 240.
	KindAgentWait: {Fill: "213", Text: "16", Label: "AGENT WAIT"},
	KindAgentWork: {Fill: "39", Text: "16", Label: "AGENT WORK"},
	KindAgentDone: {Fill: "79", Text: "16", Label: "AGENT DONE"},
	KindAgentIdle: {Fill: "66", Text: "16", Label: "AGENT IDLE"},
	KindStaleWork: {Fill: "214", Text: "16", Label: "STALE WORK"},
	// Watching: a quiet lavender-grey (103), apart from every other fill, even dimmed.
	KindWatching: {Fill: "103", Text: "16", Label: "WATCHING"},
	KindSleep:    {Fill: "99", Text: "16", Label: "SLEEP"},
	KindOverdue:  {Fill: "172", Text: "16", Label: "OVERDUE"},
	KindSelected: {Fill: "231", Text: "16"},
}

// Mark is the one glyph a title bar shows for a status (Bob, 2026-11-21: colour
// and shading carry active and quiet; the rest get a mark, not a word). Each is
// a single code point with default emoji presentation: no variation selector and
// no zero-width joiner, because combined graphemes break in x/vt and tmux (see the
// Known limits in the thread's instructions). All are two cells wide. ASCII is the
// one-cell stand-in beside each, for a terminal or font that draws the emoji badly:
// set TW_MARKS=ascii, or change asciiMarks.
type Mark struct{ Emoji, ASCII string }

// Marks holds the mark of every kind that has one. Active and quiet have none.
var Marks = map[Kind]Mark{
	KindDead:      {"💀", "x"}, // U+1F480
	KindBell:      {"🔔", "!"}, // U+1F514
	KindWait:      {"⏳", "?"}, // U+23F3
	KindWork:      {"🔨", "~"}, // U+1F528
	KindDone:      {"✅", "+"}, // U+2705
	KindFail:      {"❌", "X"}, // U+274C
	KindStaleWork: {"⌛", "s"}, // U+231B
	KindWatching:  {"👀", "w"}, // U+1F440 eyes: done for now, looking on while its workers work
	// The sleep marks are kept together here, for ai-kit's wording to follow if one changes.
	// 💤 already marks the detected idle agent, so a sleeping program takes 😴.
	KindSleep:   {"😴", "Z"}, // U+1F634 sleeping face: resting until its wake time
	KindOverdue: {"⏰", "o"}, // U+23F0 alarm clock: the wake time has passed and nothing happened
	// Detected agent states: a different glyph from the hook's beside each, same
	// rules (one code point, default emoji presentation, two cells).
	KindAgentWait: {"✋", "h"}, // U+270B raised hand: it wants you
	KindAgentWork: {"🌀", "*"}, // U+1F300 cyclone: turning over
	KindAgentDone: {"🏁", "f"}, // U+1F3C1 chequered flag: finished
	KindAgentIdle: {"💤", "z"}, // U+1F4A4 zzz: at rest
}

// asciiMarks switches every mark to its ASCII stand-in.
var asciiMarks bool

// markFor is the glyph drawn for k, or "" when the kind has none.
func markFor(k Kind) string {
	m, ok := Marks[k]
	switch {
	case !ok:
		return ""
	case asciiMarks:
		return m.ASCII
	}
	return m.Emoji
}

// DefaultSilence is how long a window must be quiet to count as silent.
// `--silence` on launch overrides it; zero turns the state off.
const DefaultSilence = 30 // seconds

// frame is the line-drawing set for a tile border.
type frame struct{ h, v, tl, tr, bl string }

// The selected tile, the one that gets the keys and the mouse, differs from the
// rest by line weight (double against thin), by brightness (the others are dimmed
// while any tile is selected) and by the ◆ marker. All three stay readable whatever
// the status hue is and where tiles overlap.
var (
	framePlain    = frame{"─", "│", "╭", "╮", "╰"}
	frameSelected = frame{"═", "║", "╔", "╗", "╚"}
	// A member of the selection set (set.go) wears a heavy line: it reads as chosen, and
	// the primary's double line still reads as the one the keys go to.
	frameMember = frame{"━", "┃", "┏", "┓", "┗"}
)

// Title markers, one cell, before the window ID. The ID follows at once: the
// plain marker is the space the title always began with.
const (
	markPlain    = " "
	markSelected = "◆"
	markMember   = "◇"
)

// dimFactor is how much of its brightness an unselected tile keeps while another
// tile is selected.
const dimFactor = 0.6

// dimColour darkens c for an unselected tile. In 256 colours it picks the nearest
// palette entry to the darkened colour; with 16 colours or none it leaves c alone
// (the heavier border and the marker still say which tile is selected).
func dimColour(c color.Color) color.Color { return darken(c, dimFactor) }

// darken scales c's brightness by f (0 to 1), as dimColour does.
func darken(c color.Color, f float64) color.Color {
	if c == nil || (colourProfile != termenv.TrueColor && colourProfile != termenv.ANSI256) {
		return c
	}
	r, g, b, _ := c.RGBA()
	return nearest(int(float64(r>>8)*f), int(float64(g>>8)*f), int(float64(b>>8)*f))
}

// mix is a moved fraction f (0 to 1) of the way from a toward b, as darken draws
// it; a or b nil (no colour), or 16 colours, gives a.
func mix(a, b color.Color, f float64) color.Color {
	if a == nil || b == nil || (colourProfile != termenv.TrueColor && colourProfile != termenv.ANSI256) {
		return a
	}
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	at := func(x, y uint32) int { return int(float64(x>>8) + (float64(y>>8)-float64(x>>8))*f) }
	return nearest(at(ar, br), at(ag, bg), at(ab, bb))
}

// nearest is the colour (dr, dg, db) as the terminal draws it: itself in true
// colour, else the nearest of the 256-colour palette's entries above the 16.
func nearest(dr, dg, db int) color.Color {
	if colourProfile == termenv.TrueColor {
		return color.RGBA{uint8(dr), uint8(dg), uint8(db), 255}
	}
	best, bestD := 16, 1<<30
	for i := 16; i < 256; i++ {
		pr, pg, pb, _ := ansi.IndexedColor(i).RGBA()
		d := sq(dr-int(pr>>8)) + sq(dg-int(pg>>8)) + sq(db-int(pb>>8))
		if d < bestD {
			best, bestD = i, d
		}
	}
	return ansi.IndexedColor(best)
}

func sq(n int) int { return n * n }

// contrast is the WCAG contrast ratio of two colours (1 to 21); nil, the terminal's
// own colour, counts as black.
func contrast(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

func luminance(c color.Color) float64 {
	if c == nil {
		return 0
	}
	r, g, b, _ := c.RGBA()
	lin := func(v uint32) float64 {
		f := float64(v>>8) / 255
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// colourProfile is how many colours the outer terminal shows. Run sets it from
// the terminal (lipgloss.ColorProfile); it defaults to full colour, which draws
// the palette as written. The map assumes nothing about the terminal program:
//
//   - 256 colours or more: the palette entries draw as written;
//   - 16 colours: each entry maps to its nearest ANSI colour (termenv's table);
//   - none: no colour at all. The label in the title bar, the border's line
//     weight and the marker still carry every state, so nothing relies on colour.
var colourProfile = termenv.TrueColor

// colourOf turns a palette entry into a colour the cell buffer can draw, within
// what the terminal can show. A nil result means the terminal's default colour.
func colourOf(c lipgloss.Color) color.Color {
	switch v := colourProfile.Color(string(c)).(type) {
	case termenv.ANSIColor:
		return ansi.BasicColor(v)
	case termenv.ANSI256Color:
		return ansi.IndexedColor(v)
	case termenv.RGBColor:
		return lipgloss.Color(string(v))
	}
	return nil
}

// Top is the status kind that wins, or KindNone.
func (s Status) Top() Kind {
	for _, k := range Priority {
		if s.has(k) {
			return k
		}
	}
	return KindNone
}

// has says whether kind k holds in s.
func (s Status) has(k Kind) bool {
	switch k {
	case KindDead:
		return s.Dead
	case KindStaleWork:
		return s.StaleWork
	case KindWatching:
		return s.Watching
	case KindOverdue:
		return s.Overdue
	case KindBell:
		return s.Bell
	case KindSilent:
		return s.Silent
	case KindActive:
		return s.Active
	case KindWait, KindWork, KindDone, KindFail, KindSleep:
		return s.Hook == k
	case KindAgentWait, KindAgentWork, KindAgentDone, KindAgentIdle:
		return s.Agent == k
	}
	return false
}

// chrome is what the border and title bar of one tile are made of.
type chrome struct {
	Fill, Text color.Color
	Frame      frame
	Mark       string
	Label      string // the status word, for the legend and counts
	Glyph      string // the status mark, or "" (active, quiet and plain tiles have none)
	Age        string // how long the hook state has stood ("4m"), or "" under a minute
	Head       string // the window's headline (Status.Voice), which the title bar may carry; cut where drawn (barLabel)
	Kind       Kind   // the status kind that set the hue, or KindNone
}

// chromeFor decides a tile's look from its status and the map's own highlights.
// With a status, the status hue wins; without one, focused and selected tint the
// tile themselves; otherwise it stays dim.
func chromeFor(s Status, selected, dim bool) chrome {
	k := s.Top()
	look := Looks[k]
	c := chrome{Frame: framePlain, Mark: markPlain, Kind: k, Label: look.Label, Glyph: markFor(k)}
	if k == KindSleep || k == KindOverdue {
		// A sleeper's age slot is its countdown, and its headline starts with the wake time
		// (sleep.go), both worked out in refreshStatus.
		c.Age = sleepAge(s)
	} else if isHook(k) {
		// A hook state may carry its age (how long the map has seen it).
		c.Age = ageLabel(s.AgeMinutes)
	}
	if !s.Dead && (k == KindSleep || k == KindOverdue) {
		c.Head = s.SleepHead
	} else if !s.Dead && (isHook(k) || s.Voice.Role == voiceReady) {
		// The window's one voice (voice.go): the title bar carries as much of it as
		// fits, left of the mark: "4m · run tests? ⏳".
		c.Head = s.Voice.Text
	}
	if selected {
		c.Frame, c.Mark = frameSelected, markSelected
		if k == KindNone {
			look = Looks[KindSelected]
		}
	}
	c.Fill, c.Text = colourOf(look.Fill), colourOf(look.Text)
	if dim && !selected {
		c.Fill = dimColour(c.Fill)
		// A darkened fill may no longer carry the dark text: use the lighter text
		// when it reads better.
		if light := colourOf("252"); contrast(c.Text, c.Fill) < contrast(light, c.Fill) {
			c.Text = light
		}
	}
	return c
}

// ageMark is the age and the status mark together ("4m ⏳"), the mark alone when there
// is no age, and "" with no mark: the one place that string is composed (the title bar's
// label and the sidebar's rows read it).
func (c chrome) ageMark() string {
	switch {
	case c.Glyph == "":
		return ""
	case c.Age != "":
		return c.Age + " " + c.Glyph
	}
	return c.Glyph
}

// ageLabel writes how long a hook state has stood as a short string, or "" when
// it is under a minute old. Hooks timestamp reports; legacy options without
// a timestamp count from the map's first observation.
func ageLabel(minutes int) string {
	switch {
	case minutes < 1:
		return ""
	case minutes < 60:
		return strconv.Itoa(minutes) + "m"
	case minutes < 60*24:
		return strconv.Itoa(minutes/60) + "h"
	}
	return strconv.Itoa(minutes/(60*24)) + "d"
}

// hookCap is the most cells of @tw_status_text the map keeps. It bounds what a
// program can make the map hold, not what a card shows: text is cut where it is
// drawn (barLabel, drawFarBody, paneBody), to the room that card has at that zoom
// (one-voice-per-window; it was 24 cells at parse before).
const hookCap = 120

// parseHook reads the two window options. An unknown or empty value gives
// KindNone and no text. The text is cleaned of terminal controls, squeezed to
// single spaces and cut to hookCap cells (a generous bound; drawing cuts to room).
func parseHook(value, text string) (Kind, string) {
	k, ok := HookValues[strings.ToLower(strings.TrimSpace(value))]
	if !ok {
		return KindNone, ""
	}
	text = strings.Join(strings.Fields(cleanTitle(ansi.Strip(text))), " ")
	return k, ansi.Truncate(text, hookCap, "…")
}
