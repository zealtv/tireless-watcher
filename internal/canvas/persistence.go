package canvas

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The layout file keeps version 1, so an older build still reads it (an unknown
// version makes a build set the file aside and start fresh). Cards use the same
// positions, sizes, stacking, membership and camera the live-tile build wrote. A
// file written by this build carries "cards": true, which older builds ignore; a
// version 1 file without it came from the live-tile build, and this build copies it
// aside once, to layoutBackupName, before its first save replaces it. (The copy is
// timestamped, so a later live-tile write that removes the marker is backed up too.)
const layoutVersion = 1

func layoutBackupName(now time.Time) string {
	return fmt.Sprintf("layout.pre-cards-%d.json", now.Unix())
}

const maxLayoutBytes = 8 * 1024 * 1024

type layoutFile struct {
	Version int                      `json:"version"`
	Cards   bool                     `json:"cards,omitempty"` // written by the card map (see layoutVersion)
	Camera  Viewport                 `json:"camera"`
	Windows map[string][]savedWindow `json:"windows"`
	// Detectors switches agent detectors on by name ("claude", "codex"; detect.go).
	// Absent or false means off. An older build ignores the field.
	Detectors map[string]bool `json:"detectors,omitempty"`
	// LiveNear is the palette's "Live near view" (live.go). Absent means off. An older
	// build ignores the field.
	LiveNear bool `json:"liveNear,omitempty"`
	// Sidebar is the sidebar's state (sidebar.go): open or closed and its width in
	// columns. Absent means closed at the default width. An older build ignores it.
	Sidebar *savedSidebar `json:"sidebar,omitempty"`
}
type savedSidebar struct {
	Open  bool `json:"open"`
	Width int  `json:"width,omitempty"`
}
type savedWindow struct {
	Index int `json:"index"`
	// Seen is the last day (days since the Unix epoch) a window bore this name: the day of
	// the latest save that found one. A record for a name no window has carried for
	// staleDays is dropped (decision 33, 2026-11-26). A file from before the stamp has
	// none; its records are stamped when read, not dropped. An older build ignores it.
	Seen int64 `json:"seen,omitempty"`
	TileLayout
}

// staleDays is how long a layout record for a name with no window stays before the map
// forgets it (Bob, 2026-11-26: "happy to go with your recomendations"; the design's 30).
const staleDays = 30

type layoutRecord struct {
	name   string
	window savedWindow
	bound  string
}

// layoutStore holds persistence bookkeeping, never runtime or gesture state.
type layoutStore struct {
	path        string
	records     []layoutRecord
	last        []byte
	warning     string
	saveWarning string
	blocked     bool            // unreadable state must not be overwritten
	detectors   map[string]bool // the file's "detectors" as read; the model owns them after start
	liveNear    bool            // the file's "liveNear" as read
	sidebar     savedSidebar    // the file's "sidebar" as read
	migrated    bool            // the file read came from the live-tile build: back it up before the first write
	original    []byte
	clock       func() time.Time // the model's clock; nil means time.Now
}

// today is the day number a record is stamped with. A day, not a second, so the file does
// not change (and is not written, with its two syncs) on every save.
func (s *layoutStore) today() int64 {
	now := time.Now()
	if s != nil && s.clock != nil {
		now = s.clock()
	}
	return now.Unix() / 86400
}

func defaultStateDir() (string, error) {
	if root := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(root) {
		return filepath.Join(root, "tireless-watcher"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "tireless-watcher"), nil
}

// layoutDir uses the canonical socket path and literal session name. Both survive
// a server restart, unlike runtime IDs. Hashing keeps names out of filesystem paths.
func (c Context) layoutDir(state string) (string, error) {
	socket, err := c.Server.Run("display-message", "-p", "#{q:socket_path}\t.")
	if err != nil {
		return "", err
	}
	name, err := c.Server.Run("display-message", "-p", "-t", c.Session+":", "#{q:session_name}\t.")
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(unquoteFormat(strings.TrimSuffix(socket, "\t."))+"\x00"+unquoteFormat(strings.TrimSuffix(name, "\t.")))))
	return filepath.Join(state, "layouts", key), nil
}
func validCamera(v Viewport) bool {
	return !math.IsNaN(v.Zoom) && !math.IsInf(v.Zoom, 0) && (v.Zoom == 0 || v.Zoom >= minZoom && v.Zoom <= maxZoom) && finitePosition(v.Position.X) && finitePosition(v.Position.Y)
}
func finitePosition(n float64) bool { return !math.IsNaN(n) && !math.IsInf(n, 0) && math.Abs(n) <= 1e7 }
func validTile(l TileLayout) bool {
	g := l.Geometry
	return g.Position.X >= -1e7 && g.Position.X <= 1e7 && g.Position.Y >= -1e7 && g.Position.Y <= 1e7 && g.Reference.Width >= minContentWidth && g.Reference.Width <= 10000 && g.Reference.Height >= minContentHeight && g.Reference.Height <= 10000 && l.Z < 1<<60
}
func loadLayout(dir string) (*layoutStore, Viewport) {
	s := &layoutStore{path: filepath.Join(dir, "layout.json")}
	f, err := os.Open(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, Viewport{}
	}
	if err != nil {
		s.warning = "Cannot read layout: " + err.Error()
		s.blocked = true
		return s, Viewport{}
	}
	data, err := io.ReadAll(io.LimitReader(f, maxLayoutBytes+1))
	f.Close()
	var saved layoutFile
	if err == nil && len(data) > maxLayoutBytes {
		err = fmt.Errorf("file exceeds 8 MiB")
	}
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err == nil && saved.Version != layoutVersion {
		err = fmt.Errorf("unsupported version %d", saved.Version)
	}
	if err == nil && !saved.Cards {
		s.migrated, s.original = true, data
	}
	if err != nil {
		// Rename the complete original, including inputs larger than our read limit.
		backup, e := os.CreateTemp(dir, "layout-invalid-*.json")
		if e == nil {
			e = backup.Close()
			if e == nil {
				e = os.Rename(s.path, backup.Name())
			}
		}
		if e != nil {
			s.blocked = true
		}
		s.warning = "Layout reset: " + err.Error()
		if e == nil {
			s.warning += " (original: " + filepath.Base(backup.Name()) + ")"
		} else {
			if backup != nil {
				_ = os.Remove(backup.Name())
			}
			s.warning += " (backup failed; original preserved: " + e.Error() + ")"
		}
		return s, Viewport{}
	}
	s.liveNear = saved.LiveNear
	if saved.Sidebar != nil {
		s.sidebar = *saved.Sidebar
	}
	for name, on := range saved.Detectors {
		if on {
			if s.detectors == nil {
				s.detectors = map[string]bool{}
			}
			s.detectors[name] = true
		}
	}
	camera := saved.Camera
	if !validCamera(camera) {
		camera = Viewport{}
		s.warning = "Invalid camera reset"
	}
	names := make([]string, 0, len(saved.Windows))
	for name := range saved.Windows {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entries := saved.Windows[name]
		sort.SliceStable(entries, func(i, j int) bool {
			return entries[i].Index < entries[j].Index
		})
		for _, entry := range entries {
			if !validTile(entry.TileLayout) {
				s.warning = "Invalid layout entries skipped"
				continue
			}
			if entry.Seen == 0 {
				entry.Seen = s.today() // a record from before the stamp starts its 30 days now
			}
			s.records = append(s.records, layoutRecord{name: name, window: entry})
		}
	}
	return s, camera
}

// match is the index of the unbound record whose name equals t's (the lowest saved
// window index among several), or -1.
func (s *layoutStore) match(t *Tile) int {
	if s == nil {
		return -1
	}
	candidate := -1
	for i, r := range s.records {
		if r.bound != "" || r.name != t.Name {
			continue
		}
		if candidate < 0 || r.window.Index < s.records[candidate].window.Index {
			candidate = i
		}
	}
	return candidate
}

func (s *layoutStore) restore(t *Tile) bool {
	candidate := s.match(t)
	if candidate < 0 {
		return false
	}
	s.records[candidate].bound = t.ID
	t.Layout = s.records[candidate].window.TileLayout
	return true
}

// claim binds the record restore would have taken to t without giving t its
// layout: the record is spent, and the next save overwrites it with t's own place.
func (s *layoutStore) claim(t *Tile) {
	if candidate := s.match(t); candidate >= 0 {
		s.records[candidate].bound = t.ID
	}
}

func (s *layoutStore) remember(t *Tile) int {
	rec := layoutRecord{name: t.Name, bound: t.ID, window: savedWindow{Index: t.WindowIndex, Seen: s.today(), TileLayout: t.Layout}}
	for i, r := range s.records {
		if r.bound == t.ID {
			s.records[i] = rec
			return i
		}
	}
	s.records = append(s.records, rec)
	return len(s.records) - 1
}
func (s *layoutStore) forget(t *Tile) {
	if s != nil {
		s.records[s.remember(t)].bound = ""
	}
}
func (s *layoutStore) snapshot(m *Model) layoutFile {
	s.clock = m.now
	for _, t := range m.Tiles {
		s.remember(t)
	}
	if m.discovered {
		// Records are bound to windows by the first reading of tmux. Before it every record
		// reads as "no window", and a save (the exit of a map that never read tmux) would
		// sweep names whose windows exist (review M3).
		s.sweep()
	}
	f := layoutFile{Version: layoutVersion, Cards: true, LiveNear: m.live.on, Camera: m.Viewport, Windows: map[string][]savedWindow{}}
	if m.sidebar.open || m.sidebar.width != 0 {
		f.Sidebar = &savedSidebar{Open: m.sidebar.open, Width: m.sidebarSetWidth()}
	}
	for name, on := range m.detectors {
		if on {
			if f.Detectors == nil {
				f.Detectors = map[string]bool{}
			}
			f.Detectors[name] = true
		}
	}
	for _, r := range s.records {
		f.Windows[r.name] = append(f.Windows[r.name], r.window)
	}
	for name, entries := range f.Windows {
		sort.SliceStable(entries, func(i, j int) bool {
			return entries[i].Index < entries[j].Index
		})
		f.Windows[name] = entries
	}
	return f
}

// applyLayout takes the settings the layout file holds (besides the cards and the camera)
// onto the model at launch: the detectors, the live near view and the sidebar.
func (m *Model) applyLayout() {
	m.detectors = m.layout.detectors
	m.live.on = m.layout.liveNear
	m.sidebar = sidebar{open: m.layout.sidebar.Open, width: m.layout.sidebar.Width}
	m.layout.clock = m.now
}
func (m *Model) saveLayout() (err error) {
	s := m.layout
	if s == nil {
		return nil
	}
	if m.drag.kind == dragMove || m.drag.kind == dragResize || m.drag.kind == dragPan {
		return nil
	}
	defer func() {
		if err != nil {
			s.saveWarning = "Layout not saved: " + err.Error()
			m.Dirty = true
		} else {
			s.saveWarning = ""
		}
	}()
	if s.blocked {
		return fmt.Errorf("layout is unreadable; original file preserved")
	}
	data, err := json.MarshalIndent(s.snapshot(m), "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > maxLayoutBytes {
		return fmt.Errorf("file exceeds 8 MiB")
	}
	if bytes.Equal(s.last, data) {
		return nil
	}
	if err = os.MkdirAll(filepath.Dir(s.path), 0700); err == nil && s.migrated {
		// Keep the live-tile build's file as it was, once, before the first card layout replaces it.
		err = atomicLayout(filepath.Join(filepath.Dir(s.path), layoutBackupName(time.Now())), s.original)
		if err == nil {
			s.migrated, s.original = false, nil
		}
	}
	if err == nil {
		err = atomicLayout(s.path, data)
	}
	if err != nil {
		return err
	}
	s.last = data
	return nil
}
func atomicLayout(path string, data []byte) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".layout-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err == nil {
		dir, e := os.Open(filepath.Dir(path))
		if e != nil {
			return e
		}
		err = dir.Sync()
		if e = dir.Close(); err == nil {
			err = e
		}
	}
	return err
}

// sweep drops the records for names with no window now that no window has carried for
// staleDays, and reports how many went. A record with a window bound to it is current.
func (s *layoutStore) sweep() int {
	if s == nil {
		return 0
	}
	today := s.today()
	kept, n := s.records[:0], 0
	for _, r := range s.records {
		if r.bound == "" && today-r.window.Seen >= staleDays {
			n++
		} else {
			kept = append(kept, r)
		}
	}
	s.records = kept
	return n
}
