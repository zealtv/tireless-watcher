package canvas

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePlace(t *testing.T) {
	good := map[string][]string{
		"@3 @1":      {"@3", "--right-of", "@1"},
		"flag first": {"--right-of", "@1", "@3"},
		"equals":     {"@3", "--right-of=@1"},
	}
	for name, args := range good {
		w, o, err := parsePlace(args)
		if err != nil || w != "@3" || o != "@1" {
			t.Errorf("%s: got %q %q %v", name, w, o, err)
		}
	}
	for _, args := range [][]string{
		nil, {"@3"}, {"--right-of", "@1"}, {"@3", "--right-of"}, {"@3", "--right-of", "x"},
		{"3", "--right-of", "@1"}, {"@3", "--right-of", "@3"}, {"@3", "@4", "--right-of", "@1"},
		{"@3", "--left-of", "@1"}, {"@3", "--right-of", "@1", "--right-of", "@2"}, {"%3", "--right-of", "@1"},
	} {
		if w, o, err := parsePlace(args); err == nil {
			t.Errorf("%q accepted as %q %q", args, w, o)
		}
	}
}

func TestRunDispatchesPlaceAndCards(t *testing.T) {
	t.Setenv("TMUX", "")
	for _, args := range [][]string{{"place", "@3", "--right-of", "@1"}, {"place"}, {"cards"}, {"cards", "--bogus"}} {
		if err := Run(args); err == nil {
			t.Errorf("Run(%q) succeeded outside tmux", args)
		}
	}
}

func windowOption(t *testing.T, h *harness, w string) string {
	t.Helper()
	return h.must(t, "display-message", "-p", "-t", w, "#{@tw-place}")
}

func TestPlaceSetsWindowOption(t *testing.T) {
	h := newHarness(t)
	if err := requestPlace(h.c.Server, h.windows[3], h.windows[1]); err != nil {
		t.Fatal(err)
	}
	if got := windowOption(t, h, h.windows[3]); got != "right-of:"+h.windows[1] {
		t.Fatalf("@tw-place = %q", got)
	}
	if got := windowOption(t, h, h.windows[1]); got != "" {
		t.Fatalf("the origin gained @tw-place %q", got)
	}
	if err := requestPlace(h.c.Server, "@9999", h.windows[1]); err == nil {
		t.Fatal("a window that does not exist was accepted")
	}
}

func TestMapAppliesAndClearsPlace(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		m.layout, _ = loadLayout(t.TempDir())
		a, b := m.tileByID(h.windows[1]), m.tileByID(h.windows[3])
		before := h.geometry(t)
		if err := requestPlace(h.c.Server, b.ID, a.ID); err != nil {
			t.Fatal(err)
		}
		if err := m.reconcile(); err != nil {
			t.Fatal(err)
		}
		if got := b.Layout.Geometry.Position; got.X != right(a) {
			t.Fatalf("card %s at x=%d, want beside %s at x=%d", b.ID, got.X, a.ID, right(a))
		}
		if got := windowOption(t, h, b.ID); got != "" {
			t.Fatalf("@tw-place still %q after the map read it", got)
		}
		if after := h.geometry(t); after != before {
			t.Fatalf("a tmux window changed size:\n%s\nafter\n%s", before, after)
		}
		saved, _ := loadLayout(filepath.Dir(m.layout.path))
		if len(saved.records) == 0 {
			t.Fatal("the new place was not saved")
		}
		// Bob's own move after that stands.
		b.Layout.Geometry.Position.X += 100
		moved := b.Layout.Geometry.Position
		if err := m.reconcile(); err != nil {
			t.Fatal(err)
		}
		if b.Layout.Geometry.Position != moved {
			t.Fatalf("a later reading moved the card from %v to %v", moved, b.Layout.Geometry.Position)
		}
	})
}

func TestMapClearsPlaceItCannotApply(t *testing.T) {
	h, m, _ := originWorld(t, "0")
	for i, value := range []string{"nonsense", "right-of:@9999", "right-of:" + h.windows[2]} {
		w := h.windows[2]
		if i == 2 {
			w = h.windows[2] // beside itself
		}
		h.must(t, "set-option", "-w", "-t", w, "@tw-place", value)
		pos := m.tileByID(w).Layout.Geometry.Position
		if err := m.reconcile(); err != nil {
			t.Fatal(err)
		}
		if got := windowOption(t, h, w); got != "" {
			t.Errorf("%q: @tw-place still %q", value, got)
		}
		if got := m.tileByID(w).Layout.Geometry.Position; got != pos {
			t.Errorf("%q moved the card", value)
		}
	}
}

func TestMapWritesCardsFile(t *testing.T) {
	h, m, right := originWorld(t, "0")
	dir := t.TempDir()
	m.layout, _ = loadLayout(dir)
	if _, err := readCards(dir); err == nil {
		t.Fatal("cards read before any were written")
	}
	if err := m.reconcile(); err != nil {
		t.Fatal(err)
	}
	f, err := readCards(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Cards) != len(m.Tiles) || len(f.Cards) < 5 {
		t.Fatalf("%d cards in the file, %d on the map", len(f.Cards), len(m.Tiles))
	}
	a := m.tileByID(h.windows[1])
	var got *cardInfo
	for i := range f.Cards {
		if f.Cards[i].ID == a.ID {
			got = &f.Cards[i]
		}
	}
	g := a.Layout.Geometry
	if got == nil || got.X != g.Position.X || got.Y != g.Position.Y || got.Width != g.Reference.Width || got.Height != g.Reference.Height || got.Name != a.Name || got.OffMap || got.Zoom != 1 || got.Detail == "" {
		t.Fatalf("card %s: %+v, tile at %+v", a.ID, got, g)
	}
	// A change shows at once, and an off-map card says so.
	m.setMapped(a.ID, false)
	m.writeCards()
	f, _ = readCards(dir)
	for _, c := range f.Cards {
		if c.ID == a.ID && !c.OffMap {
			t.Fatal("an off-map card reads as on the map")
		}
	}
	// A place request shows in the file after the map's next reading.
	b := m.tileByID(h.windows[3])
	c := m.tileByID(h.windows[2])
	h.must(t, "set-option", "-w", "-t", b.ID, "@tw-place", "right-of:"+c.ID)
	if err := m.reconcile(); err != nil {
		t.Fatal(err)
	}
	f, _ = readCards(dir)
	for _, ci := range f.Cards {
		if ci.ID == b.ID && ci.X != right(c) {
			t.Fatalf("file has x=%d for %s, want %d", ci.X, b.ID, right(c))
		}
	}
	m.removeCards()
	if _, err := readCards(dir); err != errNoMap {
		t.Fatalf("after removeCards: %v", err)
	}
}

func TestCardsNeedsALiveMap(t *testing.T) {
	dir := t.TempDir()
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(cardsFile{Version: cardsVersion, PID: dead.Process.Pid, Cards: []cardInfo{{ID: "@1"}}})
	if err := os.WriteFile(filepath.Join(dir, cardsFileName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCards(dir); err != errNoMap {
		t.Fatalf("a file from a dead writer read as %v", err)
	}
}

// A script on a fixture lists the cards, places one beside another, and sees the
// change in the list.
func TestScriptListsPlacesAndSeesTheChange(t *testing.T) {
	h, m, right := originWorld(t, "0")
	xdg := t.TempDir()
	dir, err := h.c.layoutDir(filepath.Join(xdg, "tireless-watcher")) // where defaultStateDir points

	if err != nil {
		t.Fatal(err)
	}
	m.layout, _ = loadLayout(dir)
	socket := h.must(t, "display-message", "-p", "#{socket_path}")
	t.Setenv("TMUX", socket+","+h.c.ServerPID+",0")
	t.Setenv("TMUX_PANE", h.must(t, "display-message", "-p", "-t", h.windows[0], "#{pane_id}"))
	t.Setenv("XDG_STATE_HOME", xdg)
	t.Setenv("TMUX_TMPDIR", "")

	var none bytes.Buffer
	if err := runCards(nil, &none); err != errNoMap {
		t.Fatalf("cards before the map wrote anything: %v", err)
	}
	if err := m.reconcile(); err != nil {
		t.Fatal(err)
	}
	var list bytes.Buffer
	if err := runCards(nil, &list); err != nil {
		t.Fatal(err)
	}
	moving, target := h.windows[3], h.windows[1]
	if lines := strings.Count(list.String(), "\n"); lines != len(m.Tiles) {
		t.Fatalf("%d lines for %d cards:\n%s", lines, len(m.Tiles), list.String())
	}
	var before bytes.Buffer
	if err := runCards([]string{"--json"}, &before); err != nil {
		t.Fatal(err)
	}
	var f cardsFile
	if err := json.Unmarshal(before.Bytes(), &f); err != nil {
		t.Fatal(err)
	}
	x := func(f cardsFile, w string) int {
		for _, c := range f.Cards {
			if c.ID == w {
				return c.X
			}
		}
		t.Fatalf("no card %s", w)
		return 0
	}
	if x(f, moving) == right(m.tileByID(target)) {
		t.Fatal("test setup: the card already sits beside its target")
	}
	if err := Run([]string{"place", moving, "--right-of", target}); err != nil {
		t.Fatal(err)
	}
	if err := m.reconcile(); err != nil { // the map's next one-second read
		t.Fatal(err)
	}
	var after bytes.Buffer
	if err := runCards([]string{"--json"}, &after); err != nil {
		t.Fatal(err)
	}
	f = cardsFile{}
	if err := json.Unmarshal(after.Bytes(), &f); err != nil {
		t.Fatal(err)
	}
	if got, want := x(f, moving), right(m.tileByID(target)); got != want {
		t.Fatalf("%s at x=%d after place, want %d (beside %s)", moving, got, want, target)
	}
}
