package canvas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePlace(t *testing.T) {
	good := map[string]struct {
		args []string
		want placeRequest
	}{
		"@3 @1":        {[]string{"@3", "--right-of", "@1"}, placeRequest{"@1", sideRight, stepDown}},
		"flag first":   {[]string{"--right-of", "@1", "@3"}, placeRequest{"@1", sideRight, stepDown}},
		"equals":       {[]string{"@3", "--right-of=@1"}, placeRequest{"@1", sideRight, stepDown}},
		"left":         {[]string{"@3", "--left-of", "@1"}, placeRequest{"@1", sideLeft, stepDown}},
		"above":        {[]string{"@3", "--above", "@1"}, placeRequest{"@1", sideAbove, stepRight}},
		"below":        {[]string{"@3", "--below=@1"}, placeRequest{"@1", sideBelow, stepRight}},
		"step":         {[]string{"@3", "--below", "@1", "--step", "down"}, placeRequest{"@1", sideBelow, stepDown}},
		"step first =": {[]string{"--step=up", "@3", "--left-of", "@1"}, placeRequest{"@1", sideLeft, stepUp}},
	}
	for name, c := range good {
		w, r, err := parsePlace(c.args)
		if err != nil || w != "@3" || r != c.want {
			t.Errorf("%s: got %q %+v %v, want %+v", name, w, r, err, c.want)
		}
	}
	for _, args := range [][]string{
		nil, {"@3"}, {"--right-of", "@1"}, {"@3", "--right-of"}, {"@3", "--right-of", "x"},
		{"3", "--right-of", "@1"}, {"@3", "--right-of", "@3"}, {"@3", "@4", "--right-of", "@1"},
		{"@3", "--beside", "@1"}, {"@3", "--right-of", "@1", "--right-of", "@2"}, {"%3", "--right-of", "@1"},
		{"@3", "--right-of", "@1", "--below", "@2"}, {"@3", "--right-of="}, {"@3", "--below", "@1", "--step", "sideways"},
		{"@3", "--below", "@1", "--step"}, {"@3", "--step", "down"}, {"@3", "--below", "@1", "--step", "up", "--step", "down"},
	} {
		if w, r, err := parsePlace(args); err == nil {
			t.Errorf("%q accepted as %q %+v", args, w, r)
		}
	}
}

// Each request reads back from the value requestPlace writes, and a side's own step
// is left out of it, so right-of reads as it always has.
func TestPlaceValueRoundTrips(t *testing.T) {
	want := map[placeRequest]string{
		{"@1", sideRight, stepDown}:  "right-of:@1",
		{"@1", sideLeft, stepDown}:   "left-of:@1",
		{"@1", sideAbove, stepRight}: "above:@1",
		{"@1", sideBelow, stepRight}: "below:@1",
		{"@1", sideBelow, stepDown}:  "below:@1/down",
		{"@1", sideRight, stepUp}:    "right-of:@1/up",
	}
	for r, v := range want {
		if got := r.value(); got != v {
			t.Errorf("%+v wrote %q, want %q", r, got, v)
		}
		if back, ok := parsePlaceValue(" " + v + " "); !ok || back != r {
			t.Errorf("%q read back as %+v %v", v, back, ok)
		}
	}
}

// placeWorld is three cards in a row, 20x6 at x 0, 24 and 48 (y 30), and a fourth
// to place, away from them.
func placeWorld() (*Model, *Tile, []*Tile) {
	m := &Model{Width: 100, Height: 30, Selected: -1}
	var row []*Tile
	for i := 0; i < 3; i++ {
		row = append(row, &Tile{ID: fmt.Sprintf("@%d", i+1), Layout: TileLayout{Geometry: Geometry{Point{i * 24, 30}, Size{20, 6}}}})
	}
	t := &Tile{ID: "@9", Layout: TileLayout{Geometry: Geometry{Point{500, 500}, Size{20, 8}}}}
	m.Tiles = append(row, t)
	return m, t, row
}

// Each side lands 4 cells from the origin's card, level with its top (right-of,
// left-of) or its left edge (below, above); a taken spot steps below and above right,
// right-of and left-of down, or the way a step names.
func TestPlaceBesideEachSideAndStep(t *testing.T) {
	for _, c := range []struct {
		side       placeSide
		step       placeStep
		free, took Point // the spot beside the middle card, and where it goes once a card sits there
	}{
		{sideRight, stepDown, Point{48, 30}, Point{48, 30 + 8 + 4}},
		{sideLeft, stepDown, Point{24 - 20 - 4, 30}, Point{0, 42}},
		{sideBelow, stepRight, Point{24, 40}, Point{48, 40}},
		{sideAbove, stepRight, Point{24, 30 - 8 - 4}, Point{48, 18}},
		{sideBelow, stepDown, Point{24, 40}, Point{24, 52}},
		{sideAbove, stepUp, Point{24, 18}, Point{24, 6}},
		{sideLeft, stepLeft, Point{0, 30}, Point{-24, 30}},
	} {
		m, card, row := placeWorld()
		if got := besideSpot(row[1], card, c.side); got != c.free {
			t.Errorf("%s: the spot is %v, want %v", c.side, got, c.free)
		}
		// With only the middle card on the map, the spot is free.
		m.Tiles = []*Tile{row[1], card}
		m.placeBeside(card, row[1], c.side, c.step)
		if got := card.Layout.Geometry.Position; got != c.free {
			t.Errorf("%s/%s alone: at %v, want %v", c.side, c.step, got, c.free)
		}
		// A card on that spot moves the placed one on, the step's way.
		blocker := &Tile{ID: "@8", Layout: TileLayout{Geometry: Geometry{c.free, Size{20, 8}}}}
		m.Tiles = []*Tile{row[1], blocker, card}
		m.placeBeside(card, row[1], c.side, c.step)
		if got := card.Layout.Geometry.Position; got != c.took {
			t.Errorf("%s/%s taken: at %v, want %v", c.side, c.step, got, c.took)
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
	if err := requestPlace(h.c.Server, h.windows[3], placeRequest{h.windows[1], sideRight, stepDown}); err != nil {
		t.Fatal(err)
	}
	if got := windowOption(t, h, h.windows[3]); got != "right-of:"+h.windows[1] {
		t.Fatalf("@tw-place = %q", got)
	}
	if got := windowOption(t, h, h.windows[1]); got != "" {
		t.Fatalf("the origin gained @tw-place %q", got)
	}
	if err := requestPlace(h.c.Server, "@9999", placeRequest{h.windows[1], sideRight, stepDown}); err == nil {
		t.Fatal("a window that does not exist was accepted")
	}
}

func TestMapAppliesAndClearsPlace(t *testing.T) {
	eachBase(t, func(t *testing.T, h *harness, m *Model, right func(*Tile) int) {
		m.layout, _ = loadLayout(t.TempDir())
		a, b := m.tileByID(h.windows[1]), m.tileByID(h.windows[3])
		before := h.geometry(t)
		if err := requestPlace(h.c.Server, b.ID, placeRequest{a.ID, sideRight, stepDown}); err != nil {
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
	for _, value := range []string{"nonsense", "right-of:@9999", "right-of:" + h.windows[2], "below:" + h.windows[1] + "/sideways", "above:@9999"} {
		w := h.windows[2] // at i == 2, beside itself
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

// Through the map's read, left-of and above a card at the map's left and top edges
// land at negative world cells, below and right-of land clear of every card, and the
// negative places survive a save and a reload.
func TestMapPlacesOnEachSideAndKeepsNegativePlaces(t *testing.T) {
	h, m, _ := originWorld(t, "0")
	m.layout, _ = loadLayout(t.TempDir())
	var a *Tile // the card at the top left
	for _, c := range m.mappedTiles() {
		if a == nil || c.Layout.Geometry.Position.X+c.Layout.Geometry.Position.Y < a.Layout.Geometry.Position.X+a.Layout.Geometry.Position.Y {
			a = c
		}
	}
	var others []*Tile
	for _, c := range m.mappedTiles() {
		if c != a {
			others = append(others, c)
		}
	}
	if len(others) < 4 {
		t.Fatalf("test setup: %d other cards", len(others))
	}
	ag := a.Layout.Geometry
	for i, s := range []placeSide{sideLeft, sideAbove, sideBelow, sideRight} {
		b := others[i]
		h.must(t, "set-option", "-w", "-t", b.ID, "@tw-place", string(s)+":"+a.ID)
		if err := m.reconcile(); err != nil {
			t.Fatal(err)
		}
		if got := windowOption(t, h, b.ID); got != "" {
			t.Fatalf("%s: @tw-place still %q", s, got)
		}
		g := b.Layout.Geometry
		if m.overlaps(b) {
			t.Errorf("%s: %s at %v overlaps a card", s, b.ID, g.Position)
		}
		var ok bool
		switch s {
		case sideLeft:
			ok = g.Position == Point{ag.Position.X - g.Reference.Width - 4, ag.Position.Y} && g.Position.X < 0
		case sideAbove:
			ok = g.Position == Point{ag.Position.X, ag.Position.Y - g.Reference.Height - 4} && g.Position.Y < 0
		case sideBelow:
			ok = g.Position.Y == ag.Position.Y+ag.Reference.Height+4 && g.Position.X >= ag.Position.X
		case sideRight:
			ok = g.Position.X == ag.Position.X+ag.Reference.Width+4 && g.Position.Y >= ag.Position.Y
		}
		if !ok {
			t.Errorf("%s: %s at %v (size %v), origin %s at %v (size %v)", s, b.ID, g.Position, g.Reference, a.ID, ag.Position, ag.Reference)
		}
	}
	saved, _ := loadLayout(filepath.Dir(m.layout.path))
	for _, b := range others[:2] {
		back := &Tile{ID: b.ID, Name: b.Name}
		if !saved.restore(back) || back.Layout.Geometry != b.Layout.Geometry {
			t.Errorf("%s reloaded at %+v, was placed at %+v", b.ID, back.Layout.Geometry, b.Layout.Geometry)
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
