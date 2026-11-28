package canvas

import "time"

// Where the status comes from (measured and chosen 2026-11-21; revised 2026-11-22
// for cards, which have no client of their own):
//
//   - One batched `list-panes -s` per refresh (1 Hz, in reconcile) returns, for
//     every window of the session, window_bell_flag, window_activity (last
//     output, in seconds) and pane_dead, with the card's pane fields. This call
//     reads no pane content; the live near view and the detectors (snippet.go) are the
//     separate, bounded capture, and they use the same window_activity.
//   - The bell flag is tmux's own and needs no option: monitor-bell is on by
//     default. Activity and silence are derived from window_activity, which tmux
//     updates on every window whether or not monitor-activity or monitor-silence
//     is set, so the map sets no option on any window or session.
//
// Harnesses and programs report through `tireless-watcher hook <state> [note]`.
// @tw_status, legacy @tw_status_text, @tw_note and @tw_status_at ride in the same
// list-panes call. The map never sets or clears them. @tw_status_at records the
// setter's Unix time; older setters without it age from the first observation.
// A detected permission/input wait wins over a hook's work/done/fail. After five
// minutes, a work report with idle/done detector liveness or no output is stale.
// Detectors and bell then outrank stale work. See palette.go and docs/reference.md.
//
// "Since last viewed": tmux clears a winlink's flags when its session shows the
// window. The flags that matter sit on the winlink in Bob's own session, which is
// not the one on screen while the map runs, so a bell stays flagged until Bob
// selects the card (the map selects the window in his session, and tmux clears
// the flag) or enters the window natively (tmux's own rule). The map also counts a
// window as viewed while its card is selected. A second ring while the first
// still stands cannot be told apart without a client's BEL, which cards no longer
// have: it shows once the first is acknowledged.

// Signals are the latest readings from tmux for one window.
type Signals struct {
	Known    bool  // false until a refresh has read this window
	BellFlag bool  // window_bell_flag on the winlink in Bob's session
	Dead     bool  // pane_dead on any pane of the window
	Output   int64 // window_activity: Unix seconds of the last output

	// The hook (see "The hook" below): what the window's @tw_status and
	// @tw_status_text options say, and the setter time (or first observation).
	Hook     Kind
	HookText string
	HookAt   time.Time
	Wake     time.Time // @tw_wake of the speaking pane: when a sleep report ends (sleep.go); zero for none
	Stamp    time.Time // @tw_status_at exactly as tmux last said it (HookAt may be the map's own observation instead)
	Note     string    // @tw_note: a short line shown under each pane title
	Idle     string    // @tw-idle: a line a program publishes with no state, "ready to do" (voice.go)
	// Speaker is the pane whose report the window's is (the most pressing state, the
	// newest breaking ties: speaking, voice.go); Marked says it was picked out from
	// panes that say something else.
	Speaker string
	Marked  bool
	// Voice is the window's one headline, worked out once per read by window.speak
	// (voice.go) and only copied by evaluate, which runs at every redraw.
	Voice Voice
}

// Seen records what the map treats as already viewed.
type Seen struct {
	Output    int64 // output at or before this time has been viewed
	BellAcked bool  // the tmux bell flag standing now has been acknowledged
}

// Status is which states hold for a tile. Several can hold at once; Top says
// which one decides the colour.
type Status struct {
	Dead, Bell, Silent, Active bool
	Agent                      Kind   // the rolled-up detected agent state of the window's panes (detect.go), or KindNone
	Hook                       Kind   // the hook state a program set, or KindNone
	HookText                   string // the program's @tw_status_text, cleaned
	Note                       string
	// Voice is the window's one headline (voice.go), as of the latest read.
	Voice     Voice
	StaleWork bool
	// Watching: the window's latest report is a bare Stop-hook done (no note) and a
	// worker of it (a mapped window whose @tw-origin names this one) shows work.
	// Set by Model.refreshWatching, which keeps it between refreshes of the tile.
	Watching bool
	// Sleep (sleep.go): a sleep report has Hook == KindSleep and, with a wake time,
	// Wake and SleepMin, the whole minutes left (rounded up, so at least 1). Once the
	// wake time passes the report reads as overdue: Hook is KindNone, Overdue is set and
	// SleepMin counts the whole minutes past it. Both change once a minute, so the card
	// redraws once a minute and no oftener.
	Overdue    bool
	Wake       time.Time
	SleepMin   int
	SleepHead  string // the headline of a sleeper or overdue card (sleepHead); "" for any other
	AgeMinutes int    // whole minutes since the report (or first observation)
}

// evaluate is the whole rule set for the four status states, as a pure function.
// silence is the quiet time that counts as silent (zero turns Silent off).
func evaluate(sig Signals, seen Seen, now time.Time, silence time.Duration) Status {
	if !sig.Known {
		return Status{}
	}
	s := Status{Dead: sig.Dead, Hook: sig.Hook, HookText: sig.HookText, Note: sig.Note, Wake: sig.Wake}
	s.Voice = sig.Voice
	if sig.Hook != KindNone && !sig.HookAt.IsZero() && now.After(sig.HookAt) {
		s.AgeMinutes = int(now.Sub(sig.HookAt) / time.Minute)
	}
	// A bell shows while tmux still flags it, unless it was acknowledged.
	s.Bell = sig.BellFlag && !seen.BellAcked
	s.Silent = silence > 0 && sig.Output > 0 && now.Unix()-sig.Output >= int64(silence/time.Second)
	s.Active = sig.Output > seen.Output
	return s
}

// view marks everything read so far as viewed.
func (s *Seen) view(sig Signals) {
	s.Output = sig.Output
	s.BellAcked = sig.BellFlag
}

// observe stores fresh readings. The first reading of a window sets the activity
// baseline, so only output after the map first saw the window counts as active.
// A bell flag that tmux has cleared forgets its acknowledgement.
func (t *Tile) observe(sig Signals, now time.Time) {
	if !t.Sig.Known {
		t.Seen.Output = sig.Output
	}
	// A hook value that changed (or text that changed) restarts its age. The map
	// only reads it; clearing belongs to the program.
	//
	// The age comes from @tw_status_at, the setter's own time, when there is one that
	// moved. A program that sets @tw_status directly (the reference's `tmux set -w
	// @tw_status work`) leaves an old @tw_status_at standing, and the old time would
	// make the new status read as an hour old (review M6): when the status or its text
	// changed and the stamp did not, the age runs from when the map saw the change.
	raw := sig.HookAt
	sig.Stamp = raw
	changed := sig.Hook != t.Sig.Hook || sig.HookText != t.Sig.HookText
	switch {
	case raw.IsZero():
		if changed || !t.Sig.Known {
			sig.HookAt = now
		} else {
			sig.HookAt = t.Sig.HookAt
		}
	case t.Sig.Known && raw.Equal(t.Sig.Stamp):
		if changed {
			sig.HookAt = now
		} else {
			sig.HookAt = t.Sig.HookAt
		}
	}
	if !sig.BellFlag {
		t.Seen.BellAcked = false
	}
	t.Sig = sig
}

// refreshStatus recomputes the card's status from what is stored: no tmux call.
// viewed says the card is in front of Bob (selected, or its window shown natively).
// It reports whether the status changed, and so whether the card must be redrawn.
func (t *Tile) refreshStatus(now time.Time, silence time.Duration, viewed bool) bool {
	sig := t.Sig
	if viewed && sig.Known {
		t.Seen.view(sig)
	}
	s := evaluate(sig, t.Seen, now, silence)
	s.Agent = t.agentKind()
	t.asOf = now
	if s.Hook == KindSleep && !s.Wake.IsZero() {
		if left := s.Wake.Sub(now); left > maxSleep {
			s.Wake = time.Time{} // not believed (sleep.go): asleep with no countdown
		} else if left > 0 {
			s.SleepMin = int(left / time.Minute)
			if left%time.Minute != 0 {
				s.SleepMin++ // rounded up, and with no overflow near the largest Duration
			}
		} else {
			s.Hook, s.Overdue, s.SleepMin = KindNone, true, int(-left/time.Minute)
		}
	}
	if s.Hook == KindSleep || s.Overdue {
		s.SleepHead = sleepHead(s, now)
	}
	s.Watching = t.Status.Watching // owned by Model.refreshWatching; the tile alone cannot see its workers
	// A work report for the agent's background jobs (bgjobs.go) stands while they run,
	// however long and however quiet: the hook's watcher reports done when they end.
	if s.Hook == KindWork && !sig.HookAt.IsZero() && now.Sub(sig.HookAt) >= staleWorkAfter && !isJobNote(sig.Note) {
		idle := s.Agent == KindAgentIdle || s.Agent == KindAgentDone
		for _, state := range t.Agents {
			if state == AgentWorking {
				idle = false
				break
			}
		}
		quiet := sig.Output == 0 || now.Sub(time.Unix(sig.Output, 0)) >= staleWorkAfter
		if idle || quiet {
			s.Hook, s.StaleWork = KindNone, true
			if quiet && s.Agent == KindAgentWork {
				s.Agent = KindNone
			}
		}
	}
	changed := s != t.Status
	t.Status = s
	return changed
}

// staleWorkAfter bounds an unrefreshed work report once output stops or a detector reads idle/done.
const staleWorkAfter = 5 * time.Minute

// showsWork says the tile's status reads as work: a hook's work report or a
// detected working agent (stale work has already cleared both).
func (t *Tile) showsWork() bool {
	return t.Status.Hook == KindWork || t.Status.Agent == KindAgentWork
}

// isBareDone says the tile's latest report is a bare done: the Stop hook's, with
// no note. A noted `hook done <note>` is the agent's own finish and stays done.
func (s Status) isBareDone() bool {
	return s.Hook == KindDone && s.Note == "" && !s.Dead
}
