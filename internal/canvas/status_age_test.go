package canvas

import (
	"strconv"
	"testing"
	"time"
)

// ai-kit's hooks write @tw_status_at with the status; docs/reference.md's direct form
// (`tmux set -w @tw_status work`) does not, so an old @tw_status_at stood over the
// new status and `work` read "1h" at once, or stale after five quiet minutes (review
// M6, 2026-11-25). When the status changes and the stamp does not, the age now runs
// from when the map saw the change.
func TestDirectStatusSetOverAnOldStampReadsFresh(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	w := h.windows[1]
	stamp := func(ago time.Duration) {
		h.must(t, "set-option", "-w", "-t", w, "@tw_status_at", strconv.FormatInt(now.Add(-ago).Unix(), 10))
	}
	status := func() Status {
		syncReview(t, m, now)
		m.refreshStatuses()
		return m.tileByID(w).Status
	}

	// A hook reported done an hour ago: the map's first reading honours the stamp.
	h.must(t, "set-option", "-w", "-t", w, "@tw_status", "done")
	stamp(time.Hour)
	if s := status(); s.Hook != KindDone || s.AgeMinutes < 59 || s.AgeMinutes > 61 {
		t.Fatalf("first reading: hook %v, age %d min; want done and about 60", s.Hook, s.AgeMinutes)
	}
	// The same, a second later: still an hour old.
	if s := status(); s.AgeMinutes < 59 {
		t.Fatalf("an unchanged status lost its age: %d min", s.AgeMinutes)
	}

	// A direct set over the old stamp: fresh.
	h.must(t, "set-option", "-w", "-t", w, "@tw_status", "work")
	s := status()
	if s.Hook != KindWork || s.AgeMinutes != 0 || s.StaleWork {
		t.Fatalf("direct work over an hour-old stamp: hook %v, age %d min, stale %v; want fresh work", s.Hook, s.AgeMinutes, s.StaleWork)
	}
	// It then ages from that observation, not from the stamp, and is not stale at
	// five quiet minutes less a second.
	*now = now.Add(2*time.Minute + time.Second)
	if s := status(); s.Hook != KindWork || s.AgeMinutes != 2 {
		t.Fatalf("two minutes on: hook %v, age %d min; want work, 2", s.Hook, s.AgeMinutes)
	}

	// A changed stamp is the setter's word again: a hook (or usage-watch) that
	// writes both gets exactly its own time.
	h.must(t, "set-option", "-w", "-t", w, "@tw_status", "done")
	stamp(10 * time.Minute)
	if s := status(); s.Hook != KindDone || s.AgeMinutes < 9 || s.AgeMinutes > 11 {
		t.Fatalf("status and stamp set together: hook %v, age %d min; want done, about 10", s.Hook, s.AgeMinutes)
	}
	// And a text change over an unchanged stamp restarts the age as well.
	h.must(t, "set-option", "-w", "-t", w, "@tw_status_text", "checking tests")
	if s := status(); s.AgeMinutes != 0 || s.HookText != "checking tests" {
		t.Fatalf("direct text over an old stamp: age %d min, text %q", s.AgeMinutes, s.HookText)
	}
}

// The same rule without tmux: observe keeps the stamp it was given beside the age
// it works out, so an unchanged stamp is recognised on the next reading.
func TestObserveAgesFromObservationWhenOnlyTheStatusMoved(t *testing.T) {
	t0 := time.Unix(1_000_000, 0)
	hourAgo := t0.Add(-time.Hour)
	tile := &Tile{}
	tile.observe(Signals{Known: true, Hook: KindDone, HookAt: hourAgo}, t0)
	if !tile.Sig.HookAt.Equal(hourAgo) {
		t.Fatalf("first reading: age from %v, want the stamp %v", tile.Sig.HookAt, hourAgo)
	}
	t1 := t0.Add(time.Second)
	tile.observe(Signals{Known: true, Hook: KindWork, HookAt: hourAgo}, t1)
	if !tile.Sig.HookAt.Equal(t1) {
		t.Fatalf("status moved, stamp did not: age from %v, want %v", tile.Sig.HookAt, t1)
	}
	t2 := t1.Add(time.Minute)
	tile.observe(Signals{Known: true, Hook: KindWork, HookAt: hourAgo}, t2)
	if !tile.Sig.HookAt.Equal(t1) {
		t.Fatalf("nothing moved: age from %v, want to stay at %v", tile.Sig.HookAt, t1)
	}
	t3 := t2.Add(time.Minute)
	stamped := t3.Add(-30 * time.Second)
	tile.observe(Signals{Known: true, Hook: KindDone, HookAt: stamped}, t3)
	if !tile.Sig.HookAt.Equal(stamped) {
		t.Fatalf("a new stamp: age from %v, want %v", tile.Sig.HookAt, stamped)
	}
}
