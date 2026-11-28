package canvas

import (
	"testing"
	"time"
)

// watchingModel is a model of tiles read from signals alone: an orchestrator @1,
// its worker @2 (@tw-origin @1), and an unrelated window @3.
func watchingModel(orch, worker Signals) *Model {
	mk := func(id, origin string, sig Signals) *Tile {
		t := &Tile{ID: id, origin: origin}
		t.observe(sig, t0)
		return t
	}
	m := &Model{Tiles: []*Tile{mk("@1", "", orch), mk("@2", "@1", worker), mk("@3", "", Signals{Known: true, Output: t0.Unix()})}}
	m.clock = func() time.Time { return t0 }
	m.refreshStatuses()
	return m
}

func hookSig(hook Kind, note string) Signals {
	return Signals{Known: true, Output: t0.Unix(), Hook: hook, Note: note}
}

// idle-orchestrator-look, Bob 2026-11-23: a bare Stop-hook done on a window whose
// workers still show work reads as watching, not done.
func TestWatchingRule(t *testing.T) {
	for _, tc := range []struct {
		name          string
		orch, worker  Signals
		agent         AgentState // detected state in the worker's pane
		want, wantOrc Kind
	}{
		{"bare done, hooked worker working", hookSig(KindDone, ""), hookSig(KindWork, ""), AgentNone, KindWatching, KindWork},
		{"bare done, detected worker working", hookSig(KindDone, ""), Signals{Known: true, Output: t0.Unix()}, AgentWorking, KindWatching, KindAgentWork},
		{"bare done, worker done", hookSig(KindDone, ""), hookSig(KindDone, ""), AgentNone, KindDone, KindDone},
		{"bare done, worker waiting", hookSig(KindDone, ""), hookSig(KindWait, ""), AgentNone, KindDone, KindWait},
		{"bare done, worker idle", hookSig(KindDone, ""), Signals{Known: true, Output: t0.Unix()}, AgentIdle, KindDone, KindAgentIdle},
		{"noted done, worker working", hookSig(KindDone, "ready for review"), hookSig(KindWork, ""), AgentNone, KindDone, KindWork},
		{"waiting orchestrator, worker working", hookSig(KindWait, ""), hookSig(KindWork, ""), AgentNone, KindWait, KindWork},
		{"working orchestrator, worker working", hookSig(KindWork, ""), hookSig(KindWork, ""), AgentNone, KindWork, KindWork},
		{"failed orchestrator, worker working", hookSig(KindFail, ""), hookSig(KindWork, ""), AgentNone, KindFail, KindWork},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := watchingModel(tc.orch, tc.worker)
			m.Tiles[1].Agents = map[string]AgentState{"%1": tc.agent}
			m.refreshStatuses()
			if got := m.Tiles[0].Status.Top(); got != tc.want {
				t.Errorf("orchestrator top %v, want %v (%+v)", got, tc.want, m.Tiles[0].Status)
			}
			if got := m.Tiles[1].Status.Top(); got != tc.wantOrc {
				t.Errorf("worker top %v, want %v", got, tc.wantOrc)
			}
			if m.Tiles[2].Status.Watching {
				t.Error("an unrelated window reads as watching")
			}
		})
	}
}

// A watching card reads as done again when the last worker stops, with no new
// hook, and the card is marked for redraw each time it changes.
func TestWatchingEndsWhenLastWorkerStops(t *testing.T) {
	m := watchingModel(hookSig(KindDone, ""), hookSig(KindWork, ""))
	m.Tiles = append(m.Tiles, &Tile{ID: "@4", origin: "@1"})
	m.Tiles[3].observe(hookSig(KindWork, ""), t0)
	m.refreshStatuses()
	if m.Tiles[0].Status.Top() != KindWatching {
		t.Fatalf("not watching: %+v", m.Tiles[0].Status)
	}
	stop := func(i int) {
		m.Tiles[0].Dirty = false
		m.Tiles[i].observe(hookSig(KindDone, ""), t0)
		m.refreshStatuses()
	}
	stop(1) // one worker still works
	if m.Tiles[0].Status.Top() != KindWatching {
		t.Errorf("stopped watching with a worker still working: %v", m.Tiles[0].Status.Top())
	}
	stop(3)
	if m.Tiles[0].Status.Top() != KindDone || !m.Tiles[0].Dirty {
		t.Errorf("last worker stopped: top %v dirty %v, want done and a redraw", m.Tiles[0].Status.Top(), m.Tiles[0].Dirty)
	}
	// A refresh with nothing new changes nothing.
	m.Tiles[0].Dirty = false
	m.refreshStatuses()
	if m.Tiles[0].Dirty {
		t.Error("a steady card is redrawn every refresh")
	}
}

// A worker whose work report went stale no longer counts as working.
func TestStaleWorkDoesNotHoldWatching(t *testing.T) {
	worker := Signals{Known: true, Hook: KindWork, HookAt: t0.Add(-10 * time.Minute), Output: t0.Add(-10 * time.Minute).Unix()}
	m := watchingModel(hookSig(KindDone, ""), worker)
	if got := m.Tiles[0].Status.Top(); got != KindDone {
		t.Errorf("top %v with only a stale worker, want done", got)
	}
}

// The mark and fill are new and quiet; the card's own panes read the same.
func TestWatchingLook(t *testing.T) {
	c := chromeFor(Status{Hook: KindDone, Watching: true}, false, false)
	if c.Kind != KindWatching || c.Label != "WATCHING" || c.Glyph != "👀" {
		t.Errorf("chrome %+v", c)
	}
	for k, m := range Marks {
		if k != KindWatching && (m.Emoji == Marks[KindWatching].Emoji || m.ASCII == Marks[KindWatching].ASCII) {
			t.Errorf("watching mark shared with %v", k)
		}
	}
	// Watching sits directly above done in Priority.
	pos := map[Kind]int{}
	for i, k := range Priority {
		pos[k] = i
	}
	if pos[KindWatching]+1 != pos[KindDone] {
		t.Errorf("watching at %d, done at %d", pos[KindWatching], pos[KindDone])
	}
}

// On a real server: an orchestrator window whose Stop hook reported a bare done
// while its worker (a window tagged @tw-origin) works does not read as done.
func TestWatchingOnRealServer(t *testing.T) {
	h := newHarness(t)
	m, now := reviewModel(t, h)
	syncReview(t, m, now)
	orch, worker := h.windows[1], h.windows[2]
	set := func(w string, args ...string) { h.must(t, append([]string{"set-option", "-wq", "-t", w}, args...)...) }
	top := func() Kind { return m.tileByID(orch).Status.Top() }
	set(orch, "@tw_status", "done")
	set(worker, "@tw-origin", orch)
	set(worker, "@tw_status", "work")
	syncReview(t, m, now)
	if top() != KindWatching {
		t.Fatalf("orchestrator reads %v, want watching", top())
	}
	set(orch, "@tw_note", "ready for review")
	syncReview(t, m, now)
	if top() != KindDone {
		t.Fatalf("noted done reads %v, want done", top())
	}
	h.must(t, "set-option", "-wuq", "-t", orch, "@tw_note")
	syncReview(t, m, now)
	if top() != KindWatching {
		t.Fatalf("bare done again reads %v, want watching", top())
	}
	set(worker, "@tw_status", "done")
	syncReview(t, m, now)
	if top() != KindDone {
		t.Fatalf("worker stopped: orchestrator reads %v, want done", top())
	}
}
