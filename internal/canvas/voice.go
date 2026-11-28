package canvas

import (
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// One voice per window (one-voice-per-window, 2026-11-26; Bob's theme of
// 2026-11-25: condense what a window is doing "down to the most valuable and dense
// information presented beautifully").
//
// A window says one thing, worked out once per read of tmux (window.speak), not once
// per card level: what it is doing, else what it is ready to do, else what it did.
//
//	doing  a wait, fail or work report's line: @tw_status_text, else @tw_note
//	ready  @tw-idle: a line a program publishes with no state ("fix-flake +2 queued")
//	did    a done report's line
//
// A ready line outranks a done line (Bob, 2026-11-26, decision 3): a window that
// finished and has more queued says what is next. The far card draws the voice
// over up to two rows (drawFarBody), a mid card on its title bar (barLabel) and in
// the boxes that have room (paneBody); the text is kept whole here, up to hookCap
// cells, and cut where it is drawn.

// voiceRole says which of the three a headline is.
type voiceRole uint8

const (
	voiceNone  voiceRole = iota
	voiceDoing           // a wait, fail or work line
	voiceReady           // @tw-idle, with nothing being done
	voiceDid             // a done line
	voiceSleep           // a sleep report's note; the wake time and countdown are the card's (sleep.go)
)

// Voice is a window's one headline, as of one read.
type Voice struct {
	Text  string    // the headline; "" when the window has nothing to say
	Role  voiceRole // doing, ready or did
	Ready string    // the @tw-idle line while the headline is a doing line: the far card's dim row
	// Speaker is the ID of the pane whose report the headline is, and Marked says
	// that pane was picked from others that say something else, so its box carries a
	// mark (paneBody). Empty and false when no pane has a state.
	Speaker string
	Marked  bool
	// Widget says the pane the headline comes from set @tw-widget: its program draws its
	// own card, so the far card shows its meters and no text headline (Bob, 2026-11-26,
	// "Widget: meters only").
	Widget bool
}

// idleLine is a @tw-idle value as a card draws it, or "" for none: the program's own
// words, cleaned, with no label added (tw-idle-line, 2026-11-28).
func idleLine(idle string) string {
	return cleanLine(idle)
}

// cleanLine is a program's text as one line of plain cells: controls and escapes
// gone, runs of white space squeezed, cut to hookCap cells.
func cleanLine(s string) string {
	return ansi.Truncate(strings.Join(strings.Fields(cleanTitle(ansi.Strip(s))), " "), hookCap, "…")
}

// voiceIn is what a window's headline is worked out from.
type voiceIn struct {
	hook       Kind   // the speaking pane's state
	text, note string // its status text and note
	idle       string // the window's @tw-idle value, raw
	name       string // the speaking pane's command, for a working pane with nothing to say
	working    bool   // some live pane's report is work
}

// voiceOf is the headline from a speaking report and a ready line alone.
func voiceOf(hook Kind, text, note, idle string) Voice {
	return voiceFrom(voiceIn{hook: hook, text: text, note: note, idle: idle})
}

// voiceFrom is the window's headline. Doing, else ready, else did, with Bob's answer of
// 2026-11-26 on a busy agent: a working pane with no line of its own keeps the headline
// ("claude working") and the ready line shows only while no pane is working, whether as
// the headline or under a doing one, so a card never reads as working on what is merely
// next.
func voiceFrom(in voiceIn) Voice {
	line := in.text
	if line == "" {
		line = cleanLine(in.note)
	}
	ready := idleLine(in.idle)
	if in.working || in.hook == KindWork {
		ready = ""
	}
	switch {
	case in.hook == KindSleep:
		// The line is the note alone, possibly none: the card says the rest (sleepHead).
		return Voice{Text: line, Role: voiceSleep, Ready: ready}
	case (in.hook == KindWait || in.hook == KindFail || in.hook == KindWork) && line != "":
		return Voice{Text: line, Role: voiceDoing, Ready: ready}
	case in.hook == KindWork:
		text := "working"
		if name := cleanLine(in.name); name != "" {
			text = name + " working"
		}
		return Voice{Text: text, Role: voiceDoing}
	case ready != "":
		return Voice{Text: ready, Role: voiceReady}
	case in.hook == KindDone && line != "":
		return Voice{Text: line, Role: voiceDid}
	}
	return Voice{}
}

// report is one pane's own report, parsed: what a program set with `hook` or by
// hand on its pane (or on the window, which every pane then reads back).
type report struct {
	kind Kind
	text string // @tw_status_text, cleaned
	note string // @tw_note, cleaned
	at   time.Time
	wake time.Time // @tw_wake, when the report is a sleep with one that reads
}

// report parses the pane's own status, text, note and setter time. An unknown state
// gives KindNone and no text, as for a window.
func (p *Pane) report() report {
	kind, text := parseHook(p.Status, p.StatusText)
	r := report{kind: kind, text: text, note: cleanNote(p.Note)}
	if sec, err := strconv.ParseInt(p.StatusAt, 10, 64); err == nil && sec > 0 {
		r.at = time.Unix(sec, 0)
	}
	if r.kind == KindSleep {
		r.wake = parseWake(p.Wake)
	}
	return r
}

// speaking is the pane the window speaks for, and whether it is a chosen voice. The
// most pressing state wins, in the order of Priority (wait, fail, work, done), and
// the newest report breaks a tie (the setter's own time, @tw_status_at; a report with
// none counts as older than any with one); a tie in that too goes to the earlier
// pane in layout order. A work report stuck for stuckWorkAfter ranks below done (see
// rankAt). Live panes speak before dead ones: a dead pane's program is
// gone. It returns -1 when no pane has a state. marked is true when another live
// pane says something else (or nothing), so the choice means something: with a
// window-wide value every pane reads back the same and none is picked out.
func speaking(panes []Pane, now time.Time) (best int, marked bool) {
	best = -1
	var br report
	for pass := 0; pass < 2 && best < 0; pass++ { // live panes, then dead ones if none was live
		for i := range panes {
			if panes[i].Dead != (pass == 1) {
				continue
			}
			r := panes[i].report()
			if r.kind == KindNone {
				continue
			}
			if best < 0 || outranks(r, br, now) {
				best, br = i, r
			}
		}
	}
	if best < 0 {
		return -1, false
	}
	for i := range panes {
		if i == best || panes[i].Dead {
			continue
		}
		if o := &panes[best]; panes[i].Status != o.Status || panes[i].StatusText != o.StatusText || panes[i].Note != o.Note || panes[i].StatusAt != o.StatusAt || panes[i].Wake != o.Wake {
			marked = true
		}
	}
	return best, marked
}

// outranks says report a speaks over b: the more pressing state, else the newer.
func outranks(a, b report, now time.Time) bool {
	if ra, rb := rankAt(a, now), rankAt(b, now); ra != rb {
		return ra < rb
	}
	return a.at.After(b.at)
}

// rankOf is a state's place in Priority: lower is more pressing.
func rankOf(k Kind) int {
	for i, p := range Priority {
		if p == k {
			return i
		}
	}
	return len(Priority)
}

// stuckWorkAfter is how old a pane's own work report may grow before it stops
// outranking done. The harness hooks Bob has set up send `work` at each PreToolUse and
// UserPromptSubmit (as read in ~/.claude/settings.json and ~/.codex/config.toml on
// 2026-11-26), so a working agent re-stamps its report at every tool call, and a stamp
// this old means it started none for that long: it was killed, ran out of usage, or sits
// in one very long call. 15 minutes was chosen as longer than the nine-minute full check
// Bob's workers run as a single call (the Bash tool's ten-minute default cap, as read on
// that day), so a worker in a long check is not read as stuck; other harnesses, a raised
// timeout or an MCP call may run longer, and then the voice goes to a done pane until the
// next tool call re-stamps.
const stuckWorkAfter = 15 * time.Minute

// rankAt is a report's place in the order of speaking: rankOf its kind, doubled, with a
// work report older than stuckWorkAfter put just below done. tmux gives no activity
// time per pane, so the report's own stamp is the one honest age a pane has; one with
// no stamp (set by hand) cannot be aged and is never stuck. Stuck work still speaks
// when no pane has a done, and the window's own stale rule (status.go) then judges it.
func rankAt(r report, now time.Time) int {
	rank := 2 * rankOf(r.kind)
	if r.kind == KindWork && stuckWork(r, now) {
		rank = 2*rankOf(KindDone) + 1
	}
	return rank
}

// stuckWork says r is a work report whose stamp is older than stuckWorkAfter.
func stuckWork(r report, now time.Time) bool {
	return r.kind == KindWork && !r.at.IsZero() && now.Sub(r.at) >= stuckWorkAfter
}

// speak sets the window's report from its speaking pane (see speaking). With no pane
// in a state the window has none; its note, if any live pane has one, is the first
// such pane's, and its setter time the first pane's, as when the first pane alone
// was read.
//
// now is the read's time: it ages the panes' work reports (stuckWorkAfter). It also works
// out the window's one headline (voiceOf), here, once per read of tmux,
// and carries it on the signals: the redraws between reads (every wheel notch, key and
// tick) only read it (review L3).
func (w *window) speak(now time.Time) {
	w.Idle = readyLine(w.Panes)
	i, marked := speaking(w.Panes, now)
	if i < 0 {
		for j := range w.Panes {
			if n := cleanNote(w.Panes[j].Note); n != "" && !w.Panes[j].Dead {
				w.Note = n
				break
			}
		}
		if len(w.Panes) > 0 {
			w.HookAt = w.Panes[0].report().at
		}
	} else {
		p := &w.Panes[i]
		r := p.report()
		w.Hook, w.HookText, w.HookAt, w.Note, w.Wake = r.kind, r.text, r.at, r.note, r.wake
		w.Speaker, w.Marked = p.ID, marked
	}
	in := voiceIn{hook: w.Hook, text: w.HookText, note: w.Note, idle: w.Idle}
	for j := range w.Panes {
		// A stuck pane is not working: nothing is, if no other pane is.
		if r := w.Panes[j].report(); !w.Panes[j].Dead && r.kind == KindWork && !stuckWork(r, now) {
			in.working = true
		}
	}
	if i >= 0 {
		in.name = programName(&w.Panes[i])
	}
	w.Voice = voiceFrom(in)
	w.Voice.Speaker, w.Voice.Marked = w.Speaker, w.Marked
	if i >= 0 {
		w.Voice.Widget = w.Panes[i].Widget
	} else if n := readyPane(w.Panes); n >= 0 {
		w.Voice.Widget = w.Panes[n].Widget
	}
}

// readyLine is the window's @tw-idle line: the first live pane's, in layout order. A
// window option reads back on every pane, so the same line on all of them is the
// window's one line.
func readyLine(panes []Pane) string {
	if i := readyPane(panes); i >= 0 {
		return panes[i].Idle
	}
	return ""
}

// readyPane is the index of the pane readyLine takes its line from, or -1.
func readyPane(panes []Pane) int {
	for i := range panes {
		if !panes[i].Dead && idleLine(panes[i].Idle) != "" {
			return i
		}
	}
	return -1
}

// paneIdle is the @tw-idle line pane p's box shows, or "". A window option reads
// back on every pane, so a line a live pane before p already says is not drawn again
// (as for meters, paneMeters).
func (t *Tile) paneIdle(p *Pane) string {
	line := idleLine(p.Idle)
	if line == "" || p.Dead {
		return ""
	}
	for i := range t.Panes {
		q := &t.Panes[i]
		if q.ID == p.ID {
			break
		}
		if !q.Dead && q.Idle == p.Idle {
			return ""
		}
	}
	return line
}
