package canvas

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func persistModel(t *testing.T) (*Model, string) {
	t.Helper()
	dir := t.TempDir()
	store, camera := loadLayout(dir)
	return &Model{layout: store, Viewport: camera, Selected: -1}, dir
}
func arranged(id, name string, index int, x int) *Tile {
	return &Tile{ID: id, Name: name, WindowIndex: index, Layout: TileLayout{Geometry: Geometry{Point{x, 9}, Size{73, 19}}, Z: uint64(x + 100)}}
}
func TestLayoutRestoresLiteralNamesDuplicatesRenamesAndAbsences(t *testing.T) {
	m, dir := persistModel(t)
	a, b, c := arranged("@1", "same", 1, 10), arranged("@2", "same", 1, 100), arranged("@3", " Same ", 2, 300)
	b.Layout.OffMap = true
	m.Tiles = []*Tile{a, b, c}
	m.Viewport = Viewport{FPoint{-12.5, 9.25}, 0.6}
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	a.Name = "renamed"
	a.Layout.Geometry.Position = Point{-40, 25}
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	m.Tiles = []*Tile{a, b} // retain unavailable c
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	store, camera := loadLayout(dir)
	if camera != m.Viewport {
		t.Fatalf("camera %+v", camera)
	}
	for _, want := range []*Tile{b, c, a} {
		got := arranged("@new"+want.ID, want.Name, want.WindowIndex, 0)
		if !store.restore(got) || got.Layout != want.Layout {
			t.Fatalf("restore %q: %+v want %+v", want.Name, got.Layout, want.Layout)
		}
	}
	for _, name := range []string{"Same", "same ", "renamed ", "SAME"} {
		if store.restore(arranged("@bad", name, 1, 0)) {
			t.Fatalf("nonliteral match %q", name)
		}
	}
	data, _ := os.ReadFile(filepath.Join(dir, "layout.json"))
	if bytes.Contains(data, []byte("@1")) || bytes.Contains(data, []byte("Viewer")) {
		t.Fatal("runtime state leaked")
	}
	if st, _ := os.Stat(filepath.Join(dir, "layout.json")); st.Mode().Perm() != 0600 {
		t.Fatal(st.Mode())
	}
}
func TestLayoutDuplicateOrdinalsWithinSession(t *testing.T) {
	m, dir := persistModel(t)
	m.Tiles = []*Tile{arranged("@1", "duplicate", 2, 20), arranged("@2", "duplicate", 1, 10), arranged("@3", "duplicate", 3, 30)}
	_ = m.saveLayout()
	store, _ := loadLayout(dir)
	for i, x := range []int{10, 20, 30} {
		got := arranged("@fresh"+string(rune('a'+i)), "duplicate", i, 0)
		if !store.restore(got) || got.Layout.Geometry.Position.X != x {
			t.Fatalf("ordinal %d got %+v", i, got)
		}
	}
}
func TestLayoutRecoversBadFilesAndEntries(t *testing.T) {
	for _, input := range []string{"{bad", `{"version":99}`, `null`} {
		t.Run(input, func(t *testing.T) {
			m, dir := persistModel(t)
			path := filepath.Join(dir, "layout.json")
			_ = os.WriteFile(path, []byte(input), 0600)
			m.layout, m.Viewport = loadLayout(dir)
			if m.layout.warning == "" {
				t.Fatal("missing warning")
			}
			m.Tiles = []*Tile{arranged("@1", "test", 0, 1)}
			if e := m.saveLayout(); e != nil {
				t.Fatal(e)
			}
			backups, _ := filepath.Glob(filepath.Join(dir, "layout-invalid-*.json"))
			if len(backups) != 1 {
				t.Fatal(backups)
			}
			original, _ := os.ReadFile(backups[0])
			if string(original) != input {
				t.Fatal("original lost")
			}
			again, _ := loadLayout(dir)
			if !again.restore(arranged("@2", "test", 0, 0)) {
				t.Fatal("recovered file unusable")
			}
		})
	}
	m, dir := persistModel(t)
	f := layoutFile{Version: 1, Camera: Viewport{Zoom: 100}, Windows: map[string][]savedWindow{"good": {{TileLayout: arranged("", "", 0, 3).Layout}}, "bad": {{}}}}
	data, _ := json.Marshal(f)
	_ = os.WriteFile(filepath.Join(dir, "layout.json"), data, 0600)
	m.layout, m.Viewport = loadLayout(dir)
	if m.Viewport != (Viewport{}) || len(m.layout.records) != 1 || m.layout.warning == "" {
		t.Fatal("partial recovery failed")
	}
}
func TestLayoutWritesOnGestureCompletionAndWheelIdle(t *testing.T) {
	m, _ := mouseModel()
	store, _ := loadLayout(t.TempDir())
	m.layout = store
	press(m, 5, 3)
	motion(m, 12, 7)
	if _, e := os.Stat(store.path); !os.IsNotExist(e) {
		t.Fatal("saved during drag")
	}
	release(m, 12, 7)
	data, e := os.ReadFile(store.path)
	if e != nil {
		t.Fatal(e)
	}
	restored, _ := loadLayout(filepath.Dir(store.path))
	tl := arranged("@new", m.Tiles[0].Name, 0, 0)
	if !restored.restore(tl) || tl.Layout.Geometry != m.Tiles[0].Layout.Geometry {
		t.Fatal("gesture not persisted")
	}
	m.zoomCentre(-1)
	m.wheelSaveAt = m.now().Add(-time.Second)
	m.Update(saveTick{}) // the timer a wheel burst starts
	changed, _ := os.ReadFile(store.path)
	if bytes.Equal(data, changed) {
		t.Fatal("wheel idle did not save")
	}
}
func TestLayoutWriteFailureRetainsPreviousFile(t *testing.T) {
	m, dir := persistModel(t)
	m.Tiles = []*Tile{arranged("@1", "one", 0, 1)}
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	old, _ := os.ReadFile(m.layout.path)
	m.layout.path = filepath.Join(dir, "missing", "layout.json", "child")
	_ = os.MkdirAll(filepath.Dir(m.layout.path), 0700)
	_ = os.WriteFile(m.layout.path, []byte("obstacle"), 0600)
	m.Tiles[0].Layout.Geometry.Position.X++
	// An existing directory at the replacement target makes rename fail.
	_ = os.Remove(m.layout.path)
	_ = os.Mkdir(m.layout.path, 0700)
	if e := m.saveLayout(); e == nil {
		t.Fatal("expected error")
	}
	still, _ := os.ReadFile(filepath.Join(dir, "layout.json"))
	if !bytes.Equal(old, still) {
		t.Fatal("previous file changed")
	}
	if m.layoutNotice() == "" {
		t.Fatal("write failure not surfaced")
	}
	m.layout.path = filepath.Join(dir, "layout.json")
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	if m.layoutNotice() != "" {
		t.Fatal("stale write failure after successful retry")
	}

}
func TestDefaultStateDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	got, e := defaultStateDir()
	if e != nil || got != filepath.Join(root, "tireless-watcher") {
		t.Fatal(got, e)
	}
}

func TestLayoutAbsentDuplicateRebindsAndRenameKeepsIdentity(t *testing.T) {
	m, dir := persistModel(t)
	a, b := arranged("@1", "same", 1, 10), arranged("@2", "same", 2, 100)
	m.Tiles = []*Tile{a, b}
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	m.layout.forget(a)
	m.Tiles = []*Tile{b}
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	fresh := arranged("@3", "same", 3, 0)
	if !m.layout.restore(fresh) || fresh.Layout != a.Layout {
		t.Fatal("absent duplicate binding retained")
	}
	m.Tiles = append(m.Tiles, fresh)
	b.Name = "renamed"
	if e := m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	again, _ := loadLayout(dir)
	if len(again.records) != 2 {
		t.Fatal("duplicate record appended during rename")
	}
	renamed := arranged("@4", "renamed", 2, 0)
	if !again.restore(renamed) || renamed.Layout != b.Layout {
		t.Fatal("rename lost layout")
	}
}

func TestLayoutSessionAndSocketIsolation(t *testing.T) {
	c, run := privateDiscovery(t)
	c.Session = run("new-session", "-d", "-P", "-F", "#{session_id}", "-s", "one", "sleep 10000")
	other := c
	other.Session = run("new-session", "-d", "-P", "-F", "#{session_id}", "-s", "two", "sleep 10000")
	state := t.TempDir()
	a, e := c.layoutDir(state)
	if e != nil {
		t.Fatal(e)
	}
	b, e := other.layoutDir(state)
	if e != nil || a == b {
		t.Fatal("sessions share layout", e)
	}
	alias := c
	alias.Server.Socket = ""
	alias.Server.Path = run("display-message", "-p", "#{socket_path}")
	same, e := alias.layoutDir(state)
	if e != nil || same != a {
		t.Fatal("socket alias changed layout", e)
	}
	for i, dir := range []string{a, b} {
		store, v := loadLayout(dir)
		m := &Model{layout: store, Viewport: v, Tiles: []*Tile{arranged("@1", "same", 0, i*100)}}
		if e = m.saveLayout(); e != nil {
			t.Fatal(e)
		}
	}
	for i, dir := range []string{a, b} {
		store, _ := loadLayout(dir)
		tl := arranged("@fresh", "same", 0, 0)
		if !store.restore(tl) || tl.Layout.Geometry.Position.X != i*100 {
			t.Fatal("session leaked layout")
		}
	}
}

func TestLayoutOversizeBackupAndIntegerBounds(t *testing.T) {
	m, dir := persistModel(t)
	original := bytes.Repeat([]byte("x"), 8*1024*1024+100)
	if e := os.WriteFile(m.layout.path, original, 0600); e != nil {
		t.Fatal(e)
	}
	m.layout, m.Viewport = loadLayout(dir)
	backups, _ := filepath.Glob(filepath.Join(dir, "layout-invalid-*.json"))
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	got, e := os.ReadFile(backups[0])
	if e != nil || !bytes.Equal(got, original) {
		t.Fatal("oversize original not preserved", e)
	}
	if e = m.saveLayout(); e != nil {
		t.Fatal(e)
	}
	tl := arranged("@1", "one", 0, 0).Layout
	tl.Geometry.Position.X = -int(^uint(0)>>1) - 1
	if validTile(tl) {
		t.Fatal("minimum integer bypassed bounds")
	}
}

// A layout file written by the live-tile build (version 1, no "cards" field) still
// arranges the cards: positions, sizes, stacking and camera carry over untouched.
// This build keeps version 1, so an older build still reads what it saves, marks its
// files "cards", and copies the live-tile file aside once before replacing it.
func TestLayoutFromTheLiveTileBuildMigratesAndStaysReadable(t *testing.T) {
	m, dir := persistModel(t)
	old := `{"version":1,"camera":{"position":{"X":12.5,"Y":-3},"zoom":0.5},"windows":{
	  "api":[{"index":0,"geometry":{"position":{"x":5,"y":7},"reference":{"width":55,"height":17}},"z":4}],
	  "docs":[{"index":1,"geometry":{"position":{"x":70,"y":7},"reference":{"width":40,"height":10}},"z":2,"off_map":true}]}}`
	path := filepath.Join(dir, "layout.json")
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	var camera Viewport
	m.layout, camera = loadLayout(dir)
	m.Viewport = camera
	if m.layout.warning != "" || camera != (Viewport{Position: FPoint{12.5, -3}, Zoom: 0.5}) {
		t.Fatalf("the live-tile file not read cleanly: warning %q camera %+v", m.layout.warning, camera)
	}
	api, docs := arranged("@1", "api", 0, 0), arranged("@2", "docs", 1, 0)
	if !m.layout.restore(api) || !m.layout.restore(docs) {
		t.Fatal("cards not restored from a live-tile file")
	}
	if api.Layout.Geometry != (Geometry{Point{5, 7}, Size{55, 17}}) || api.Layout.Z != 4 || !docs.Layout.OffMap || docs.Layout.Geometry.Reference != (Size{40, 10}) {
		t.Fatalf("geometry changed in migration: %+v / %+v", api.Layout, docs.Layout)
	}
	m.Tiles = []*Tile{api, docs}
	if err := m.saveLayout(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var saved layoutFile
	if err := json.Unmarshal(data, &saved); err != nil || saved.Version != 1 || !saved.Cards {
		t.Fatalf("saved %v version %d cards %v: an older build must still read it", err, saved.Version, saved.Cards)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, "layout.pre-cards-*.json"))
	if len(backups) != 1 {
		t.Fatalf("%d backups of the live-tile file: %v", len(backups), backups)
	}
	if backup, err := os.ReadFile(backups[0]); err != nil || string(backup) != old {
		t.Fatalf("the original was not kept: %v %q", err, backup)
	}
	// Later saves make no more backups, and a reload keeps its marker.
	api.Layout.Geometry.Position.X = 9
	if err := m.saveLayout(); err != nil {
		t.Fatal(err)
	}
	if again, _ := filepath.Glob(filepath.Join(dir, "layout.pre-cards-*.json")); len(again) != 1 {
		t.Fatalf("a later save wrote another backup: %v", again)
	}
	reloaded, _ := loadLayout(dir)
	got := arranged("@3", "api", 0, 0)
	if reloaded.warning != "" || reloaded.migrated || !reloaded.restore(got) || got.Layout.Geometry.Position.X != 9 {
		t.Fatalf("reload: %q migrated %v %+v", reloaded.warning, reloaded.migrated, got.Layout)
	}
	// If the live-tile build later overwrites the file (no marker), the next save of
	// this build backs that one up too.
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	m.layout, _ = loadLayout(dir)
	m.layout.records, m.Tiles = nil, []*Tile{arranged("@4", "api", 0, 3)}
	time.Sleep(1100 * time.Millisecond) // backups are named by the second
	if err := m.saveLayout(); err != nil {
		t.Fatal(err)
	}
	if again, _ := filepath.Glob(filepath.Join(dir, "layout.pre-cards-*.json")); len(again) != 2 {
		t.Fatalf("the second live-tile file was not backed up: %v", again)
	}
}
