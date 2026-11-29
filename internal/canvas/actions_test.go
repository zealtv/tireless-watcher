package canvas

import (
	"os"
	"sort"
	"strings"
	"testing"
)

// The key table in docs/reference.md is the action table's rows: the same keys, each once. Editing
// either without the other fails here (palette-replaces-menu, 2026-11-26).
func TestReadmeKeyTableMatchesTheActionTable(t *testing.T) {
	data, err := os.ReadFile("../../docs/reference.md")
	if err != nil {
		t.Fatal(err)
	}
	var readme []string
	in := false
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case strings.HasPrefix(line, "| Key | Does |"):
			in = true
		case in && strings.HasPrefix(line, "|---"):
		case in && strings.HasPrefix(line, "| "):
			cell := strings.TrimSpace(strings.Split(line, "|")[1])
			readme = append(readme, strings.Trim(cell, "`"))
		case in:
			in = false
		}
	}
	var want []string
	for _, r := range keyTableRows() {
		want = append(want, r[0])
	}
	sort.Strings(readme)
	sort.Strings(want)
	if strings.Join(readme, "\n") != strings.Join(want, "\n") {
		t.Fatalf("docs/reference.md key table has:\n  %s\nthe action table has:\n  %s", strings.Join(readme, "\n  "), strings.Join(want, "\n  "))
	}
}

// Every key runs one action, every id is one row, and the `?` table reads the same rows.
func TestActionTableKeysAndIDsAreUnique(t *testing.T) {
	keys, ids := map[string]string{}, map[string]bool{}
	for _, a := range actions() {
		if a.id == "" || ids[a.id] {
			t.Errorf("action id %q empty or repeated", a.id)
		}
		ids[a.id] = true
		if a.run == nil {
			t.Errorf("%s has nothing to run", a.id)
		}
		if a.listed && a.label == "" {
			t.Errorf("%s is in the palette with no label", a.id)
		}
		for _, k := range a.keys {
			if other, ok := keys[k]; ok {
				t.Errorf("key %q is both %s and %s", k, other, a.id)
			}
			keys[k] = a.id
		}
	}
	lines := strings.Join(keyTableLines(200, 100), "\n")
	for _, r := range keyTableRows() {
		if !strings.Contains(lines, r[0]) {
			t.Errorf("the ? table lacks %q", r[0])
		}
	}
}

// Every key of the table does what its row says, through mapKey: the table is the only
// dispatcher for single keys (it needs a selected window where the row says so).
func TestMapKeyRunsTheTablesRows(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8})
	for key, id := range map[string]string{"c": "new-window", "s": "sidebar", ">": "palette", "?": "keys", "/": "filter", "f": "fit", "v": "live-near"} {
		if a := actionForKey(key); a == nil || a.id != id {
			t.Fatalf("key %q is %v, want %s", key, a, id)
		}
	}
	pressKey(m, "s")
	if !m.sidebar.open {
		t.Error("s did not toggle the sidebar through the table")
	}
	pressKey(m, ">")
	if !m.pal.open {
		t.Error("> did not open the palette through the table")
	}
}

// The bar's buttons are rows of the same table, and the palette's button shows where there is room.
func TestBarButtonsAreActionsAndThePaletteButtonOpensThePalette(t *testing.T) {
	m, _ := mouseModel()
	m.Width = 100
	m.markAll()
	m.compose()
	for _, z := range m.bar {
		if actionByID(z.key) == nil {
			t.Errorf("bar button %q is no action", z.key)
		}
	}
	clickTool(m, zoneOf(t, m, "palette"), 0)
	if !m.pal.open {
		t.Fatal("the bar's ❯ button did not open the palette")
	}
	m.closePalette()
	m.Width = 40
	m.markAll()
	m.compose()
	for _, z := range m.bar {
		if z.key == "palette" {
			t.Fatal("the palette button crowds a 40-column bar")
		}
	}
	if pressKey(m, ">"); !m.pal.open {
		t.Fatal("the key does not open the palette where the button is dropped")
	}
}

// The palette lists a row of the table exactly when the table marks it `listed` (the rows that
// depend on tmux, windows off the map and other sessions, come from paletteAll itself).
func TestPaletteListsExactlyTheListedRows(t *testing.T) {
	m, _ := mouseModel()
	m.selectAndRaise(m.Tiles[0])
	got := map[string]bool{}
	for _, r := range m.paletteAll() {
		got[r.id] = true
	}
	for _, a := range actions() {
		if a.listed != got[a.id] {
			t.Errorf("%s: listed %v, in the palette %v", a.id, a.listed, got[a.id])
		}
	}
}

// "Letters look; they don't change things" (design 2.6, decision 32), held over every action
// of the table: only these rows may have a bare key. They move the selection or the camera,
// open the map's own panels, enter or make a window. A row that renames, kills, removes,
// toggles, switches or quits has no key and is reached through the palette or a click, so a
// sentence typed at the map changes nothing. A new keyed row has to be added here on purpose
// (review L5: giving Remove from map a key had passed every test).
func TestOnlyLookingActionsHaveKeys(t *testing.T) {
	mayHaveKeys := map[string]string{
		"select": "moves the selection", "focus": "enters the selected window (Enter)", "cycle": "moves the selection",
		"index": "moves the selection", "fill": "the camera", "fit": "the camera", "zoom-in": "the camera", "zoom-out": "the camera",
		"zoom-reset": "the camera", "pan": "the camera", "pan-far": "the camera", "filter": "dims cards, a panel of the map's own",
		"sidebar": "a panel of the map's own", "new-window": "makes a window (c): a stray shell costs nothing to close",
		"new-child": "makes a child window (C; Bob chose c and C, window-tree, 2026-11-26)",
		"live-near": "toggles a view of the map's own (v; changes no window)",
		"last":      "moves the selection (b)", "attention": "moves the selection (a)", "parent": "moves the selection (u)",
		"palette": "a panel of the map's own", "keys": "a panel of the map's own", "clear": "clears the selection",
	}
	for _, a := range actions() {
		_, ok := mayHaveKeys[a.id]
		switch {
		case len(a.keys) > 0 && !ok:
			t.Errorf("action %q has keys %v but changes things: it belongs to the palette or a click", a.id, a.keys)
		case len(a.keys) == 0 && ok:
			t.Errorf("action %q is listed as a looking key but has none", a.id)
		}
	}
	// The rows that act on a window, or on the session and the map, are exactly the keyless ones.
	for _, id := range []string{"rename", "kill", "remove", "session-new", "detectors", "back", "quit", "quit-detach"} {
		if a := actionByID(id); a == nil || len(a.keys) != 0 {
			t.Errorf("%q has a key or is missing", id)
		}
	}
}

// v toggles the live near view on and off through the table, and the ? table lists it.
func TestVTogglesTheLiveNearView(t *testing.T) {
	m, _ := keyModel([4]int{0, 0, 30, 8}, [4]int{40, 0, 30, 8})
	was := m.live.on
	pressKey(m, "v")
	if m.live.on == was {
		t.Fatalf("v left the live near view %v", was)
	}
	pressKey(m, "v")
	if m.live.on != was {
		t.Fatalf("a second v left the live near view %v, want %v", m.live.on, was)
	}
	if !strings.Contains(strings.Join(keyTableLines(200, 100), "\n"), "live near view") {
		t.Error("the ? table does not list v")
	}
}
