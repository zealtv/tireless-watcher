package canvas

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zealtv/tireless-watcher/internal/tmux"
)

// sleep-state (2026-11-27): a program says it rests until a wake time; the card shows the
// countdown and the time, ranks it between work and done, and reads it as overdue once the
// time passes. See sleep.go and docs/interface.md, "Sleeping".

// sleepNow is the fixed time these tests judge the card at: 15:08 local on 2026-11-27.
var sleepNow = time.Date(2026, 11, 27, 15, 8, 0, 0, time.Local)

func TestParseUntil(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 11, 27, h, m, 0, 0, time.Local) }
	for _, c := range []struct {
		arg  string
		want time.Time
		ok   bool
	}{
		{"15:50", at(15, 50), true},
		{"9:05", at(9, 5).AddDate(0, 0, 1), true}, // earlier today: tomorrow
		{"15:03", at(15, 3), true},                // 5 minutes past: just passed, not tomorrow
		{"15:02", at(15, 2).AddDate(0, 0, 1), true},
		{"15:08", at(15, 8), true},
		{"3:20pm", at(15, 20), true},
		{"3pm", at(15, 0).AddDate(0, 0, 1), true},
		{"4PM", at(16, 0), true},
		{"12am", at(0, 0).AddDate(0, 0, 1), true},
		{"12:30 pm", at(12, 30).AddDate(0, 0, 1), true},
		{"25m", sleepNow.Add(25 * time.Minute), true},
		{"1h30m", sleepNow.Add(90 * time.Minute), true},
		{"90s", sleepNow.Add(90 * time.Second), true},
		{"2026-11-27T15:20:00+11:00", time.Date(2026, 11, 27, 15, 20, 0, 0, time.FixedZone("", 11*3600)), true},
		{"1795836000", time.Unix(1795836000, 0), true},
		{"24:00", time.Time{}, false}, {"15:60", time.Time{}, false}, {"13pm", time.Time{}, false}, {"0pm", time.Time{}, false},
		{"2026-11-27T15:20+11:00", time.Date(2026, 11, 27, 15, 20, 0, 0, time.FixedZone("", 11*3600)), true}, // seconds optional
		{"99999999999", time.Time{}, false}, {"9999h", time.Time{}, false}, {"5", time.Time{}, false}, // too far ahead, too short for Unix
		{"25", time.Time{}, false}, {"", time.Time{}, false}, {"soon", time.Time{}, false}, {"-5m", time.Time{}, false},
		{"0s", time.Time{}, false}, {"12345", time.Time{}, false}, {"15:5", time.Time{}, false}, {"tomorrow", time.Time{}, false},
	} {
		got, ok := parseUntil(c.arg, sleepNow)
		if ok != c.ok || (ok && !got.Equal(c.want)) {
			t.Errorf("parseUntil(%q) = %v, %v; want %v, %v", c.arg, got, ok, c.want, c.ok)
		}
	}
}

func TestParseWake(t *testing.T) {
	want := time.Date(2026, 11, 27, 15, 20, 0, 0, time.FixedZone("", 11*3600))
	for _, s := range []string{"2026-11-27T15:20:00+11:00", " " + strconv.FormatInt(want.Unix(), 10) + " "} {
		if got := parseWake(s); !got.Equal(want) {
			t.Errorf("parseWake(%q) = %v, want %v", s, got, want)
		}
	}
	// RFC 3339 without its seconds reads; a short number is no Unix time, as `hook sleep` says too.
	if got := parseWake("2026-11-27T15:20+11:00"); !got.Equal(want) {
		t.Errorf("parseWake without seconds = %v, want %v", got, want)
	}
	for _, s := range []string{"", "0", "1", "5", "999999999", "-5", "abc", "12:30", "99999999999999999999", "2026-13-45T25:61:00Z"} {
		if got := parseWake(s); !got.IsZero() {
			t.Errorf("parseWake(%q) = %v, want none", s, got)
		}
	}
}

// sleeper is a one-pane tile whose program said it sleeps until wake (a zero wake: a sleep
// with no time), judged at sleepNow.
func sleeper(wake time.Time, note string) *Tile {
	tile := &Tile{ID: "@9", Name: "coordinator", Win: Size{120, 40}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 120, Height: 40, Active: true, Command: "claude", Path: "/tmp", Status: "sleep", Note: note})}
	if !wake.IsZero() {
		tile.Panes[0].Wake = strconv.FormatInt(wake.Unix(), 10)
	}
	tile.Sig = Signals{Known: true, Hook: KindSleep, Wake: wake, Note: note, HookAt: sleepNow.Add(-time.Minute)}
	tile.Sig.Voice = voiceOf(KindSleep, "", note, "")
	return tile
}

func TestSleepStatusCountsDownOnceAMinuteAndGoesOverdue(t *testing.T) {
	wake := time.Date(2026, 11, 27, 15, 50, 0, 0, time.Local)
	tile := sleeper(wake, "usage reset")
	step := func(now time.Time) (changed bool, s Status) {
		changed = tile.refreshStatus(now, 0, false)
		return changed, tile.Status
	}
	if _, s := step(sleepNow); s.Top() != KindSleep || s.SleepMin != 42 || sleepAge(s) != "0:42" || s.SleepHead != "till 15:50 · usage reset" {
		t.Fatalf("at 15:08: top %v, %d min, age %q, head %q", s.Top(), s.SleepMin, sleepAge(s), s.SleepHead)
	}
	// Within the same minute nothing changes, so nothing redraws; at the next minute it does.
	if changed, _ := step(sleepNow.Add(20 * time.Second)); changed {
		t.Error("the status changed within a minute: the card would redraw every second")
	}
	if changed, s := step(sleepNow.Add(61 * time.Second)); !changed || s.SleepMin != 41 {
		t.Errorf("a minute on: changed %v, %d min", changed, s.SleepMin)
	}
	// The last minute reads 0:01, and the wake time itself reads overdue.
	if _, s := step(wake.Add(-30 * time.Second)); sleepAge(s) != "0:01" {
		t.Errorf("30 s before: age %q", sleepAge(s))
	}
	if changed, s := step(wake); !changed || s.Top() != KindOverdue || !s.Overdue || s.Hook != KindNone || sleepAge(s) != "" || s.SleepHead != "since 15:50 · usage reset" {
		t.Errorf("at the wake time: top %v overdue %v age %q head %q", s.Top(), s.Overdue, sleepAge(s), s.SleepHead)
	}
	if _, s := step(wake.Add(4*time.Minute + 5*time.Second)); sleepAge(s) != "+4m" {
		t.Errorf("4 minutes over: %q", sleepAge(s))
	}
	// Overdue is not work.
	if tile.showsWork() {
		t.Error("an overdue sleeper reads as working")
	}
	// Far off: hours, then days; a wake time on another day names the day.
	for _, c := range []struct {
		wake time.Time
		age  string
		head string
	}{
		{sleepNow.Add(3*time.Hour + 5*time.Minute), "3:05", "till 18:13 · usage reset"},
		{sleepNow.Add(50 * time.Hour), "2d", "till " + sleepNow.Add(50*time.Hour).Format("Mon 15:04") + " · usage reset"},
	} {
		tile := sleeper(c.wake, "usage reset")
		tile.refreshStatus(sleepNow, 0, false)
		if got := sleepAge(tile.Status); got != c.age || tile.Status.SleepHead != c.head {
			t.Errorf("wake %v: age %q head %q, want %q %q", c.wake, got, tile.Status.SleepHead, c.age, c.head)
		}
	}
	// A wake time past a year ahead (a slip: 99999999999 is the year 5138) is no wake time, and
	// the arithmetic near the largest Duration cannot overflow into "0:01" (review L1).
	for _, far := range []time.Time{sleepNow.Add(400 * 24 * time.Hour), time.Unix(99999999999, 0), time.Unix(1<<62, 0)} {
		tile = sleeper(far, "x")
		tile.refreshStatus(sleepNow, 0, false)
		if s := tile.Status; s.Top() != KindSleep || s.Overdue || sleepAge(s) != "" || s.SleepHead != "asleep · x" {
			t.Errorf("wake %v: top %v age %q head %q", far, s.Top(), sleepAge(s), s.SleepHead)
		}
	}
	// A hand-set @tw_status sleep over a @tw_wake left by an earlier sleep reads that old time:
	// the option is the pane's, and only `hook` sets or unsets the two together. So here it is
	// overdue at once (docs/interface.md, "Sleeping").
	stale := parseWindowsAt(paneRow(map[field]string{fStatus: "sleep", fWake: strconv.FormatInt(sleepNow.Add(-time.Hour).Unix(), 10)}), sleepNow)[0]
	tile = sleeper(stale.Wake, "")
	tile.refreshStatus(sleepNow, 0, false)
	if tile.Status.Top() != KindOverdue || sleepAge(tile.Status) != "+1h" {
		t.Errorf("a stale @tw_wake: top %v age %q", tile.Status.Top(), sleepAge(tile.Status))
	}
	// A sleep with no readable wake time is asleep for ever: no countdown, never overdue.
	tile = sleeper(time.Time{}, "resting")
	tile.refreshStatus(sleepNow.Add(100*time.Hour), 0, false)
	if s := tile.Status; s.Top() != KindSleep || s.Overdue || sleepAge(s) != "" || s.SleepHead != "asleep · resting" {
		t.Errorf("no wake time: top %v overdue %v age %q head %q", s.Top(), s.Overdue, sleepAge(s), s.SleepHead)
	}
}

// A sleeper ranks below work and above done, in a window and in the bar's order.
func TestSleepRanksBetweenWorkAndDone(t *testing.T) {
	order := func(a, b Kind) bool { return rankOf(a) < rankOf(b) }
	if !order(KindWork, KindOverdue) || !order(KindOverdue, KindSleep) || !order(KindSleep, KindWatching) || !order(KindSleep, KindDone) || !order(KindFail, KindWork) {
		t.Errorf("Priority: %v", Priority)
	}
	wake := strconv.FormatInt(sleepNow.Add(time.Hour).Unix(), 10)
	sleeping := Pane{Status: "sleep", Wake: wake, Note: "resting"}
	for _, c := range []struct {
		name  string
		other string
		want  Kind
	}{{"done", "done", KindSleep}, {"work", "work", KindWork}, {"wait", "wait", KindWait}, {"fail", "fail", KindFail}} {
		a, b := sleeping, Pane{Status: c.other}
		a.ID, b.ID = "%1", "%2"
		w := window{Panes: []Pane{a, b}}
		w.speak(sleepNow)
		if w.Hook != c.want {
			t.Errorf("a sleeper beside %s: the window speaks %v, want %v", c.name, w.Hook, c.want)
		}
	}
	// Two sleepers with different wake times are two different things said: the speaking one is marked.
	early, late := sleeping, sleeping
	early.ID, late.ID = "%1", "%2"
	late.Wake = strconv.FormatInt(sleepNow.Add(2*time.Hour).Unix(), 10)
	w2 := window{Panes: []Pane{early, late}}
	w2.speak(sleepNow)
	if !w2.Marked {
		t.Error("two sleepers with different wake times: the speaking pane is not marked")
	}
	// And the other way round, in layout order, a sleeper still beats a done.
	a, b := Pane{ID: "%1", Status: "done"}, sleeping
	b.ID = "%2"
	w := window{Panes: []Pane{a, b}}
	w.speak(sleepNow)
	if w.Hook != KindSleep || w.Wake.Unix() != sleepNow.Add(time.Hour).Unix() {
		t.Errorf("done then sleep: %v wake %v", w.Hook, w.Wake)
	}
}

// The card of a window read from tmux rows: @tw_wake reaches the signals, and an old map's
// row with none leaves a sleep with no wake time.
func TestSleepReadFromRows(t *testing.T) {
	wake := sleepNow.Add(42 * time.Minute)
	ws := parseWindowsAt(paneRow(map[field]string{fStatus: "sleep", fWake: strconv.FormatInt(wake.Unix(), 10), fNote: "usage reset"}), sleepNow)
	if len(ws) != 1 || ws[0].Hook != KindSleep || !ws[0].Wake.Equal(wake) || ws[0].Voice.Role != voiceSleep || ws[0].Voice.Text != "usage reset" {
		t.Fatalf("read %+v", ws)
	}
	ws = parseWindowsAt(paneRow(map[field]string{fStatus: "sleep", fWake: "2026-11-27T15:50:00" + sleepNow.Format("-07:00")}), sleepNow)
	if len(ws) != 1 || ws[0].Wake.IsZero() {
		t.Errorf("an RFC 3339 wake time was not read: %+v", ws)
	}
	// A wake time that does not read leaves a sleep with none: asleep, and never overdue.
	for _, bad := range []string{"", "soon", "0", "-5", "12:30", "99999999999999999999"} {
		ws = parseWindowsAt(paneRow(map[field]string{fStatus: "sleep", fWake: bad}), sleepNow)
		if len(ws) != 1 || ws[0].Hook != KindSleep || !ws[0].Wake.IsZero() {
			t.Errorf("@tw_wake %q: %+v", bad, ws[0].Signals)
		}
	}
	// A wake time beside any other state means nothing.
	ws = parseWindowsAt(paneRow(map[field]string{fStatus: "work", fWake: strconv.FormatInt(wake.Unix(), 10)}), sleepNow)
	if len(ws) != 1 || !ws[0].Wake.IsZero() || ws[0].Hook != KindWork {
		t.Errorf("a wake time beside work: %+v", ws[0].Signals)
	}
}

// sleepModel is the card at zoom z on a model clocked at sleepNow.
func sleepModel(tile *Tile, z float64) *Model {
	sig := tile.Sig // cardModel gives every tile fresh signals
	if z > 0.4 {
		tile.Layout.Geometry.Reference = Size{90, 28} // a card at 100%: 90 by 28 cells
	}
	m := cardModel(120, 44, tile)
	tile.Sig = sig
	m.clock = func() time.Time { return sleepNow }
	m.zoomTo(z, 0, 0)
	m.relayout()
	return m
}

func TestSleepingCardFarMidAndBar(t *testing.T) {
	wake := time.Date(2026, 11, 27, 15, 50, 0, 0, time.Local)
	mark := markFor(KindSleep)
	if mark != "😴" || markFor(KindOverdue) != "⏰" || markFor(KindAgentIdle) != "💤" {
		t.Fatalf("marks: %q %q %q", mark, markFor(KindOverdue), markFor(KindAgentIdle))
	}
	// Far: the mark on the title row, the headline led by the countdown.
	tile := sleeper(wake, "usage reset")
	m := sleepModel(tile, 0.4)
	if !tile.far {
		t.Fatal("not far at 40%")
	}
	text := strings.Join(m.screenText(), "\n")
	rows := strings.Split(text, "\n")
	at := rowWith(rows, 0, "0:42")
	if !strings.Contains(text, mark) || at < 0 || strings.Contains(rows[at], "till") || !strings.Contains(rows[at+1], "till 15:50") {
		t.Errorf("far card: the countdown on a row, the wake time whole on the next:\n%s", text)
	}
	// Mid: the title bar carries the countdown, the time and the mark.
	tile = sleeper(wake, "usage reset")
	m = sleepModel(tile, 0.75)
	bar := m.screenText()[tile.at.Y+2]
	if !strings.Contains(bar, "0:42 · till 15:50") || !strings.Contains(bar, mark) {
		t.Errorf("mid title bar %q", bar)
	}
	// The minute turns: the card changes with no read of tmux.
	now := sleepNow.Add(time.Minute)
	m.clock = func() time.Time { return now }
	m.refreshStatuses()
	if !tile.Dirty {
		t.Error("the card was not marked for redraw when the minute turned")
	}
	if bar = m.screenText()[tile.at.Y+2]; !strings.Contains(bar, "0:41 · till 15:50") {
		t.Errorf("a minute later, the title bar %q", bar)
	}
	// The bar counts a sleeper as its own state, never as work.
	counts := m.barCounts()
	if !strings.Contains(counts, mark+"1") || strings.Contains(counts, markFor(KindWork)) {
		t.Errorf("bar counts %q", counts)
	}
	// Past the wake time it reads overdue, with its own mark and count.
	now = wake.Add(3 * time.Minute)
	m.clock = func() time.Time { return now }
	m.refreshStatuses()
	if bar = m.screenText()[tile.at.Y+2]; !strings.Contains(bar, "+3m · since 15:50") || !strings.Contains(bar, markFor(KindOverdue)) {
		t.Errorf("overdue title bar %q", bar)
	}
	if counts = m.barCounts(); !strings.Contains(counts, markFor(KindOverdue)+"1") || strings.Contains(counts, mark) {
		t.Errorf("overdue bar counts %q", counts)
	}
}

func TestSleepingRowInTheSidebar(t *testing.T) {
	wake := time.Date(2026, 11, 27, 15, 50, 0, 0, time.Local)
	m, _ := sideModel([4]int{1, 1, 20, 8})
	m.clock = func() time.Time { return sleepNow }
	tile := m.Tiles[0]
	sl := sleeper(wake, "usage reset")
	tile.Panes, tile.Sig = sl.Panes, sl.Sig
	tile.Sig.Known = true
	rows := strings.Join(lines(m), "\n")
	if !strings.Contains(rows, "0:42 😴") || !strings.Contains(rows, "till 15:50 · usage reset") {
		t.Errorf("sidebar:\n%s", rows)
	}
}

// A folded row rolls its sleepers up as a word.
func TestRolledUpCountsSleepers(t *testing.T) {
	asleep, over := &Tile{}, &Tile{}
	asleep.Status.Hook = KindSleep
	over.Status.Overdue = true
	if got := rolledUp([]*Tile{asleep, over, asleep}); got != "+3 · 1 overdue · 2 asleep" {
		t.Errorf("rolled up: %q", got)
	}
}

// The marks are in one place, and no two kinds share one in either alphabet.
func TestMarksAreDistinct(t *testing.T) {
	seen := map[string]Kind{}
	seenASCII := map[string]Kind{}
	for k, m := range Marks {
		if o, dup := seen[m.Emoji]; dup {
			t.Errorf("%v and %v share the mark %s", k, o, m.Emoji)
		}
		if o, dup := seenASCII[m.ASCII]; dup {
			t.Errorf("%v and %v share the ASCII mark %s", k, o, m.ASCII)
		}
		seen[m.Emoji], seenASCII[m.ASCII] = k, k
	}
}

// --- the hook ---------------------------------------------------------------------------

func sleepHookPane(t *testing.T) (pane string, run func(args ...string) string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	s := tmux.Server{Socket: "tw-hook-sleep-" + time.Now().Format("150405.000000000")}
	t.Cleanup(func() {
		if err := s.Discard(); err != nil {
			t.Error(err)
		}
	})
	run = func(args ...string) string {
		t.Helper()
		out, err := s.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	pane = run("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "hooks", "sleep 1000")
	t.Setenv("TMUX", run("display-message", "-p", "-t", pane, "#{socket_path},#{pid},0"))
	t.Setenv("TMUX_PANE", pane)
	return pane, run
}

func TestHookSleepSetsTheWakeTimeAndOtherStatesEndIt(t *testing.T) {
	pane, run := sleepHookPane(t)
	opt := func(name string) string { return run("show-options", "-pqv", "-t", pane, name) }
	state := func() string { return opt("@tw_status") + "|" + opt("@tw_note") + "|" + opt("@tw_wake") }
	wakeAt := func(sec int64) string { return strconv.FormatInt(sec, 10) }

	before := time.Now()
	reportHook([]string{"sleep", "25m", "usage reset"})
	sec, err := strconv.ParseInt(opt("@tw_wake"), 10, 64)
	if err != nil || opt("@tw_status") != "sleep" || opt("@tw_note") != "usage reset" || opt("@tw_status_at") == "" {
		t.Fatalf("after hook sleep 25m: %q", state())
	}
	if d := time.Unix(sec, 0).Sub(before); d < 25*time.Minute-time.Second || d > 25*time.Minute+5*time.Second {
		t.Errorf("wake time %v from now, want 25 minutes", d)
	}
	reportHook([]string{"sleep", "1795836000"}) // no note
	if got := state(); got != "sleep||1795836000" {
		t.Errorf("a sleep with no note: %q", got)
	}
	// Anything else ends it, and takes the wake time away.
	for _, args := range [][]string{{"work"}, {"wait", "input"}, {"done", "finished"}, {"fail", "x"}} {
		reportHook([]string{"sleep", "1795836000", "n"})
		reportHook(args)
		if opt("@tw_wake") != "" || opt("@tw_status") != args[0] {
			t.Errorf("after sleep then %v: %q", args, state())
		}
	}
	reportHook([]string{"sleep", "1795836000", "n"})
	reportHook([]string{"clear"})
	if got := state(); got != "||" {
		t.Errorf("after clear: %q", got)
	}
	// An <until> that does not read, or none, sets nothing: the report before stands.
	reportHook([]string{"work", "busy"})
	for _, args := range [][]string{{"sleep"}, {"sleep", "soon"}, {"sleep", "25", "note"}, {"sleep", ""}, {"sleep", "-5m", "x"}, {"sleep", "99999999999"}, {"sleep", "9999h"}, {"sleep", "a", "b", "c"}, {"work", "a", "b"}} {
		reportHook(args)
		if got := state(); got != "work|busy|" {
			t.Errorf("hook %q changed the report: %q", args, got)
		}
	}
	// The wake time is a pane option, and the hook unsets any window-wide one.
	run("set-option", "-w", "-t", pane, "@tw_wake", wakeAt(1))
	reportHook([]string{"sleep", "1795836000"})
	if got := run("show-options", "-wqv", "-t", pane, "@tw_wake"); got != "" {
		t.Errorf("a window-wide @tw_wake outlived the hook: %q", got)
	}
}

// A harness's Stop hook sends a bare done at the end of every turn. It keeps a sleep whose
// wake time is still ahead; one that has passed means the agent ran a turn after it.
func TestBareDoneKeepsASleepUntilItsWakeTime(t *testing.T) {
	pane, run := sleepHookPane(t)
	status := func() string { return run("show-options", "-pqv", "-t", pane, "@tw_status") }
	reportHook([]string{"sleep", "30m", "usage reset"})
	reportHook([]string{"done"})
	if status() != "sleep" {
		t.Errorf("a bare done replaced a sleep with 30 minutes to go: %q", status())
	}
	reportHook([]string{"work"})
	if status() != "work" {
		t.Errorf("work did not end it: %q", status())
	}
	run("set-option", "-p", "-t", pane, "@tw_status", "sleep")
	run("set-option", "-p", "-t", pane, "@tw_wake", strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10))
	reportHook([]string{"done"})
	if status() != "done" {
		t.Errorf("a bare done after the wake time kept the sleep: %q", status())
	}
	// A hand-set sleep with no wake time is kept, as a noted wait is.
	run("set-option", "-p", "-t", pane, "@tw_status", "sleep")
	run("set-option", "-pu", "-t", pane, "@tw_wake")
	reportHook([]string{"done"})
	if status() != "sleep" {
		t.Errorf("a bare done replaced a sleep with no wake time: %q", status())
	}
}

// --- pinned renders (for the coordinator's look) ----------------------------------------

func sleepingWindow() *Tile {
	wake := time.Date(2026, 11, 27, 15, 50, 0, 0, time.Local)
	tile := &Tile{ID: "@71", Name: "coordinator", Win: Size{120, 40}, Panes: panes(
		Pane{ID: "%1", X: 0, Y: 0, Width: 59, Height: 40, Active: true, Command: "2.1.332", Title: "✳ Claude Code", Repo: "coordinator", Branch: "main", Path: "/home/user/repos/coordinator",
			Status: "sleep", Note: "usage reset", Wake: strconv.FormatInt(wake.Unix(), 10)},
		glancePane(":loom;busy:◐3;hold:○2",
			"busy:◐ glance-phase-3-apps;hold:○ glance-phase-4-pushes;hold:○ glance-reflection",
			Pane{ID: "%2", X: 60, Y: 0, Width: 59, Height: 40, Command: "easyloom", Path: "/home/user/repos/coordinator"}))}
	tile.Sig = Signals{Known: true, Hook: KindSleep, Wake: wake, Note: "usage reset", HookAt: sleepNow.Add(-time.Minute)}
	tile.Sig.Voice = voiceOf(KindSleep, "", "usage reset", "")
	tile.Sig.Voice.Speaker = "%1"
	return tile
}

func TestSleepPinnedRenders(t *testing.T) {
	update := os.Getenv("TW_UPDATE_GOLDEN") != ""
	capture := os.Getenv("TW_SLEEP_CAPTURE_DIR")
	renders := map[string]string{}
	for _, c := range []struct {
		name string
		zoom float64
	}{{"sleeping-far", 0.33}, {"sleeping-mid-60", 0.6}, {"sleeping-mid-75", 0.75}} {
		tile := sleepingWindow()
		renders[c.name] = sleepCardRows(tile, sleepNow, c.zoom)
	}
	// Overdue, at far and mid.
	for _, c := range []struct {
		name string
		zoom float64
	}{{"overdue-far", 0.33}, {"overdue-mid-60", 0.6}} {
		tile := sleepingWindow()
		renders[c.name] = sleepCardRows(tile, time.Date(2026, 11, 27, 15, 54, 0, 0, time.Local), c.zoom)
	}
	// The sidebar, with a sleeper, an overdue one and an ordinary window.
	{
		m, _ := sideModel([4]int{1, 1, 20, 8}, [4]int{25, 1, 20, 8}, [4]int{50, 1, 20, 8})
		m.clock = func() time.Time { return sleepNow }
		a, b := sleepingWindow(), sleepingWindow()
		b.Sig.Wake = sleepNow.Add(-4 * time.Minute)
		for i, s := range []*Tile{a, b} {
			m.Tiles[i].Name, m.Tiles[i].Panes, m.Tiles[i].Sig = []string{"coordinator", "tireless-watcher"}[i], s.Panes, s.Sig
			m.Tiles[i].Sig.Known = true
		}
		rows := lines(m)
		var side []string
		for _, r := range rows[1:9] {
			side = append(side, strings.TrimRight(sideCells(r), " "))
		}
		renders["sidebar"] = strings.Join(side, "\n") + "\n"
	}
	for name, got := range renders {
		path := filepath.Join("testdata", "sleep", name+".txt")
		if update {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if capture != "" {
			if err := os.WriteFile(filepath.Join(capture, name+".txt"), []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s differs from %s:\n%s\nwant:\n%s", name, path, got, want)
		}
	}
}

func sideCells(line string) string { return side(line) }

// sleepCardRows is cardRows for a model clocked at now.
func sleepCardRows(tile *Tile, now time.Time, z float64) string {
	sig := tile.Sig
	m := cardModel(178, 54, tile)
	tile.Sig = sig
	m.clock = func() time.Time { return now }
	if z > 0.4 {
		tile.Layout.Geometry.Reference = Size{90, 28}
	}
	tile.Layout.Geometry.Position = Point{1, 1}
	m.zoomTo(z, 0, 0)
	m.relayout()
	rows := m.screenText()[1:]
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	for len(rows) > 0 && rows[0] == "" {
		rows = rows[1:]
	}
	return strings.Join(rows, "\n") + "\n"
}

// An overdue sleep is its own pane's: another pane's box takes its own report's mark, and a
// sleeper that is overdue without speaking is ⏰ in its own box (review M1, 2026-11-27).
func TestPaneBoxesTakeTheirOwnReportsOverdueMark(t *testing.T) {
	wake := sleepNow.Add(-4 * time.Minute)
	tile := sleeper(wake, "usage reset")
	tile.Panes = append(tile.Panes, Pane{ID: "%2", Command: "easyloom"}, Pane{ID: "%3", Command: "zsh", Status: "done"})
	tile.refreshStatus(sleepNow, 0, false)
	if tile.Status.Top() != KindOverdue {
		t.Fatalf("the window is %v, want overdue", tile.Status.Top())
	}
	for i, want := range []Kind{KindOverdue, KindNone, KindDone} {
		if got := tile.paneKind(&tile.Panes[i]); got != want {
			t.Errorf("pane %s beside an overdue sleeper: %v, want %v", tile.Panes[i].ID, got, want)
		}
	}
	// A sleeper that has passed its time while another pane (waking later) speaks.
	late := sleepNow.Add(2 * time.Hour)
	tile = sleeper(late, "later")
	tile.Panes = append(tile.Panes, Pane{ID: "%2", Status: "sleep", Wake: strconv.FormatInt(wake.Unix(), 10)})
	tile.refreshStatus(sleepNow, 0, false)
	if tile.Status.Top() != KindSleep {
		t.Fatalf("the window is %v, want asleep", tile.Status.Top())
	}
	for i, want := range []Kind{KindSleep, KindOverdue} {
		if got := tile.paneKind(&tile.Panes[i]); got != want {
			t.Errorf("pane %s: %v, want %v", tile.Panes[i].ID, got, want)
		}
	}
}

// A clock time from just before midnight, read just after it, is the minutes-old one of
// yesterday and not a day ahead (review M2); and "tomorrow" is a calendar day, so across a
// DST change it keeps the clock time (review L5).
func TestParseUntilAroundMidnightAndDST(t *testing.T) {
	sydney, err := time.LoadLocation("Australia/Sydney")
	if err != nil {
		t.Skip("no tzdata:", err)
	}
	at := func(y int, mo time.Month, d, h, m int) time.Time { return time.Date(y, mo, d, h, m, 0, 0, sydney) }
	for _, c := range []struct {
		name string
		now  time.Time
		arg  string
		want time.Time
	}{
		{"00:02, 23:59 is yesterday's", at(2026, 11, 28, 0, 2), "23:59", at(2026, 11, 27, 23, 59)},
		{"00:10, 23:59 is today's", at(2026, 11, 28, 0, 10), "23:59", at(2026, 11, 28, 23, 59)},
		{"23:58, 00:02 is tomorrow's", at(2026, 11, 27, 23, 58), "00:02", at(2026, 11, 28, 0, 2)},
		{"00:02, 00:01 is just passed", at(2026, 11, 28, 0, 2), "00:01", at(2026, 11, 28, 0, 1)},
		{"before DST starts (2026-10-04)", at(2026, 10, 3, 16, 0), "15:00", at(2026, 10, 4, 15, 0)},
		{"before DST ends (2027-04-04)", at(2027, 4, 3, 16, 0), "15:00", at(2027, 4, 4, 15, 0)},
	} {
		got, ok := parseUntil(c.arg, c.now)
		if !ok || !got.Equal(c.want) {
			t.Errorf("%s: parseUntil(%q) at %v = %v, %v; want %v", c.name, c.arg, c.now, got, ok, c.want)
		}
	}
}

// A far card with room for one row says the whole headline on it, led by the countdown; the
// overdue one says the word its title-bar head leaves out (review L3, L5).
func TestFarOneRowHeadlineLeadsWithTheCountdown(t *testing.T) {
	wake := time.Date(2026, 11, 27, 15, 50, 0, 0, time.Local)
	for _, c := range []struct {
		now  time.Time
		want string
	}{
		{sleepNow, "0:42 · till 15:50 · usage reset"},
		{wake.Add(4 * time.Minute), "+4m overdue · since 15:50 · usage reset"},
		{wake.Add(10 * time.Second), "overdue · since 15:50 · usage reset"},
	} {
		tile := sleeper(wake, "usage reset")
		tile.refreshStatus(c.now, 0, false)
		if got := tile.voice(chromeFor(tile.Status, false, false)).Text; got != c.want {
			t.Errorf("at %v: far headline %q, want %q", c.now.Format("15:04:05"), got, c.want)
		}
	}
	// And in rows: the first row is the countdown alone, the second the wake time whole.
	tile := sleeper(wake, "usage reset")
	tile.refreshStatus(wake.Add(4*time.Minute), 0, false)
	if got := sleepFarRows(chromeFor(tile.Status, false, false), 14); len(got) != 2 || got[0] != "+4m overdue" || got[1] != "since 15:50 ·…" {
		t.Errorf("overdue far rows %q", got)
	}
}
