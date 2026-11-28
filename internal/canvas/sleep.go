package canvas

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Sleeping (sleep-state, 2026-11-27; Bob, ~14:24, with the coordinator's pane waiting out
// the five-hour reset: "it would be great if in this instance, the coordinator agent
// pane made it clear it was sleeping and when it would wake up.").
//
// A program says it rests with `tireless-watcher hook sleep <until> [note]`, which sets
// @tw_status sleep, @tw_wake (Unix seconds) and the usual note and stamp on its pane.
// The map reads @tw_wake as Unix seconds or RFC 3339, so a program that sets it by hand
// works too. Everything a level draws comes from one place, chromeFor (palette.go),
// which asks sleepAge and sleepHead below:
//
//	Age   the countdown, "0:42" (hours:minutes, rounded up); "+4m" once overdue
//	Head  "till 15:50 · usage reset"; "since 15:50 · usage reset" once overdue (the ⏰ and the
//	      "+4m" beside it say overdue, so the word does not take the title bar's room: review L3)
//
// The countdown is worked out in refreshStatus from the stored wake time and the clock,
// at each redraw: no tmux call, no timer of its own. It changes once a minute, so the
// card redraws once a minute (on the map's own 1 s pulse) and no oftener.

// maxSleep is the farthest ahead a wake time is believed: a year and a day. A value past it
// is a typing slip (a Unix time in milliseconds, say), and `hook sleep` refuses it; the map
// reads one it finds already set as no wake time, so nothing counts down from 292 years
// (review L1).
const maxSleep = 366 * 24 * time.Hour

// minUnix is the least a number counts as Unix seconds: ten digits, 2001 or later. A shorter
// one is more likely a stray count than a time. `hook sleep` and the map's reading of
// @tw_wake agree on it, since both come through parseWake (review L2).
const minUnix = 1_000_000_000

// parseWake reads a time a program wrote: Unix seconds (ten digits or more), or RFC 3339
// with or without its seconds. Zero for anything else. It is the one parser of @tw_wake and
// of the unix and RFC 3339 forms of `hook sleep`'s <until>.
func parseWake(s string) time.Time {
	s = strings.TrimSpace(s)
	if sec, err := strconv.ParseInt(s, 10, 64); err == nil {
		if sec >= minUnix {
			return time.Unix(sec, 0)
		}
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// sleepOverdue says r is a sleep report whose wake time has passed by now. A sleep with
// no readable wake time never is.
func sleepOverdue(r report, now time.Time) bool {
	return r.kind == KindSleep && !r.wake.IsZero() && !now.IsZero() && !r.wake.After(now)
}

// sleepAge is the countdown the age slot shows: hours and minutes left ("0:42"), at
// least "0:01", and days from 24 hours ("2d"). Overdue, the whole minutes past the wake
// time as "+4m" ("" under a minute, as ageLabel does).
func sleepAge(s Status) string {
	if s.Overdue {
		if s.SleepMin < 1 {
			return ""
		}
		return "+" + ageLabel(s.SleepMin)
	}
	if s.Hook != KindSleep || s.Wake.IsZero() {
		return ""
	}
	m := max(1, s.SleepMin)
	if m >= 24*60 {
		return strconv.Itoa(m/(24*60)) + "d"
	}
	return strconv.Itoa(m/60) + ":" + twoDigits(m%60)
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// sleepHead is the headline of a sleeping card: the wake time first, so a cut takes the
// note and never the time. "till 15:50 · note", "till Sat 15:50 · note" when the wake
// time is not today, "since 15:50 · note" once it has passed, "asleep · note"
// with no readable wake time. now says which day is today.
func sleepHead(s Status, now time.Time) string {
	lead := "asleep"
	if !s.Wake.IsZero() {
		at := s.Wake.Local()
		clock := at.Format("15:04")
		if y, m, d := at.Date(); !now.IsZero() {
			ny, nm, nd := now.Local().Date()
			if y != ny || m != nm || d != nd {
				clock = at.Format("Mon ") + clock
			}
		}
		if s.Overdue {
			lead = "since " + clock
		} else {
			lead = "till " + clock
		}
	}
	if s.Voice.Text != "" {
		return lead + " · " + s.Voice.Text
	}
	return lead
}

// sleepGrace is how far past a clock time `hook sleep` still takes it as today's: a
// `15:18` written at 15:20 is a wake time already passed (overdue at once), not one 24
// hours off. A chosen estimate (Bob's agents write the time from a reset message, a
// minute or so old at most); a time further back means tomorrow.
const sleepGrace = 5 * time.Minute

var (
	clock24 = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	clock12 = regexp.MustCompile(`(?i)^(\d{1,2})(?::(\d{2}))?\s*(am|pm)$`)
)

// parseUntil reads the <until> argument of `hook sleep` as of now: a local clock time
// ("15:20", "3:20pm", "3pm"), a duration with a unit ("25m", "1h30m", "90s"), an RFC 3339
// time, or Unix seconds (ten digits or more). ok is false for anything else.
func parseUntil(arg string, now time.Time) (wake time.Time, ok bool) {
	arg = strings.TrimSpace(arg)
	clockAt := func(h, m int) (time.Time, bool) {
		if h < 0 || h > 23 || m < 0 || m > 59 {
			return time.Time{}, false
		}
		// Yesterday's, today's or tomorrow's, whichever is the earliest not before now less the
		// grace: just after midnight "23:59" is the minutes-old yesterday's, not a day ahead
		// (review M2). Built by calendar date, so a day with a DST change is 23 or 25 hours long.
		y, mo, d := now.Date()
		for day := d - 1; day <= d+1; day++ {
			if t := time.Date(y, mo, day, h, m, 0, 0, now.Location()); !t.Before(now.Add(-sleepGrace)) {
				return t, true
			}
		}
		return time.Time{}, false // not reached: tomorrow's is always ahead
	}
	if g := clock24.FindStringSubmatch(arg); g != nil {
		h, _ := strconv.Atoi(g[1])
		m, _ := strconv.Atoi(g[2])
		return clockAt(h, m)
	}
	if g := clock12.FindStringSubmatch(arg); g != nil {
		h, _ := strconv.Atoi(g[1])
		m, _ := strconv.Atoi(g[2])
		if h < 1 || h > 12 {
			return time.Time{}, false
		}
		h %= 12
		if strings.EqualFold(g[3], "pm") {
			h += 12
		}
		return clockAt(h, m)
	}
	if d, err := time.ParseDuration(arg); err == nil {
		if d <= 0 || d > maxSleep {
			return time.Time{}, false
		}
		return now.Add(d), true
	}
	if t := parseWake(arg); !t.IsZero() && t.Sub(now) <= maxSleep {
		return t, true
	}
	return time.Time{}, false
}
