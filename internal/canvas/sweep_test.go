package canvas

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeSeen(t *testing.T, dir string, seen map[string]int64) {
	t.Helper()
	f := layoutFile{Version: 1, Cards: true, Windows: map[string][]savedWindow{}}
	for name, day := range seen {
		f.Windows[name] = []savedWindow{{Seen: day, TileLayout: arranged("", "", 0, 3).Layout}}
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "layout.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

// A record for a name with no window goes once unseen for 30 days (decision 33); one with a
// window bound to it never does, and is stamped again.
func TestAbsentNamesAreForgottenAfterThirtyDays(t *testing.T) {
	dir := t.TempDir()
	const day = 100
	writeSeen(t, dir, map[string]int64{"thirty": day - 30, "twentynine": day - 29, "ancient": 1, "t": 1})
	m, now := mouseModel() // its windows are all named "t"
	m.discovered = true    // the map has read tmux once
	*now = time.Unix(day*86400+3600, 0)
	m.layout, _ = loadLayout(dir)
	m.layout.restore(m.Tiles[0]) // the record "t" is bound to a live window
	if err := m.saveLayout(); err != nil {
		t.Fatal(err)
	}
	again, _ := loadLayout(dir)
	have := map[string]int64{}
	for _, r := range again.records {
		have[r.name] = r.window.Seen
	}
	if _, ok := have["thirty"]; ok {
		t.Error("a name unseen for 30 days stayed")
	}
	if _, ok := have["ancient"]; ok {
		t.Error("a name unseen for 99 days stayed")
	}
	if _, ok := have["twentynine"]; !ok {
		t.Error("a name unseen for 29 days went")
	}
	if have["t"] != day {
		t.Errorf("the name a window bears was stamped day %d, want today (%d)", have["t"], day)
	}
}

// A file from before the stamp has none: its records are stamped when read, not dropped.
func TestRecordsWithoutAStampAreStampedNotDropped(t *testing.T) {
	dir := t.TempDir()
	writeSeen(t, dir, map[string]int64{"old": 0})
	store, _ := loadLayout(dir)
	if len(store.records) != 1 {
		t.Fatalf("records %d, want the old one kept", len(store.records))
	}
	if got, want := store.records[0].window.Seen, time.Now().Unix()/86400; got != want {
		t.Fatalf("stamped day %d, want today (%d)", got, want)
	}
	if n := store.sweep(); n != 0 {
		t.Fatalf("a record stamped just now was swept")
	}
}

// The stamp is a day, so a save that changes nothing writes nothing (the layout's two
// syncs stay off the per-event path).
func TestTheStampDoesNotRewriteTheFileWithinADay(t *testing.T) {
	m, now := mouseModel()
	store, _ := loadLayout(t.TempDir())
	m.layout = store
	*now = time.Unix(200*86400, 0)
	if err := m.saveLayout(); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(10 * time.Hour)
	last := store.last
	if err := m.saveLayout(); err != nil {
		t.Fatal(err)
	}
	if string(store.last) != string(last) {
		t.Fatal("ten hours later the saved bytes changed")
	}
}

// Before the map's first reading of tmux no record has a window bound to it, so none may be
// swept: a save then (the exit of a map that never read tmux) must lose nothing (review M3).
func TestNothingIsSweptBeforeTheFirstReading(t *testing.T) {
	dir := t.TempDir()
	const day = 100
	writeSeen(t, dir, map[string]int64{"ancient": 1, "thirty": day - 31})
	m, now := mouseModel()
	*now = time.Unix(day*86400, 0)
	m.discovered = false
	m.layout, _ = loadLayout(dir)
	if err := m.saveLayout(); err != nil {
		t.Fatal(err)
	}
	names := func() map[string]bool {
		again, _ := loadLayout(dir)
		got := map[string]bool{}
		for _, r := range again.records {
			got[r.name] = true
		}
		return got
	}
	if got := names(); !got["ancient"] || !got["thirty"] {
		t.Fatalf("a save before the first reading lost records: %v", got)
	}
	m.discovered = true
	if err := m.saveLayout(); err != nil {
		t.Fatal(err)
	}
	if got := names(); got["ancient"] || got["thirty"] {
		t.Fatalf("after the first reading the stale records stayed: %v", got)
	}
}
