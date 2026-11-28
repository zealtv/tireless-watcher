package canvas

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// tmux reports Claude Code's version as the pane's command ("2.1.332"). A version is no
// command (Bob, 2026-11-27: "i don't know what 2.1.332 is or why i'm seeing it"): a box
// shows the program's real name when the map knows it, and no command line when not.
func TestIsVersion(t *testing.T) {
	for v, want := range map[string]bool{
		"2.1.332": true, "0.169.0": true, "3.12": true, " 2.1.332 ": true,
		"": false, "zsh": false, "python3.12": false, "node": false, "2": false, "2.": false, ".5": false, "2.1.x": false, "v2.1.3": false,
	} {
		if got := isVersion(v); got != want {
			t.Errorf("isVersion(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestVersionIsNotACommand(t *testing.T) {
	var tile Tile
	cmd := func(text string) paneLine { return paneLine{text: text, role: roleCommand} }
	title := paneLine{text: "✳ Claude Code", role: roleTitle}
	for _, tc := range []struct {
		name string
		pane Pane
		want []paneLine
	}{
		{"claude, by its title", Pane{Command: "2.1.332", Title: "✳ Claude Code"}, []paneLine{title, cmd("claude")}},
		{"claude, by its spinner title", Pane{Command: "2.1.332", Title: "⠋ fix it"}, []paneLine{{text: "⠋ fix it", role: roleTitle}, cmd("claude")}},
		{"claude, the detector reads three numbers as its version", Pane{Command: "2.1.332"}, []paneLine{cmd("claude")}},
		{"a version of no program the map knows: no command line, and no blank box", Pane{Command: "3.12"}, []paneLine{cmd("–")}},
		{"a version of no program, with a place", Pane{Command: "3.12", Path: "/tmp"}, []paneLine{{text: "/tmp", role: roleWhere, lead: 4}}},
		{"dead claude", Pane{Command: "2.1.332", Title: "✳ Claude Code", Dead: true}, []paneLine{title, cmd("claude exited")}},
		{"dead, program unknown", Pane{Command: "3.12", Dead: true}, []paneLine{cmd("exited")}},
		{"a command with a number in it stays", Pane{Command: "python3.12"}, []paneLine{cmd("python3.12")}},
	} {
		got := tile.paneBody(&tc.pane)
		if len(got) == 0 && len(tc.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: paneBody = %+v, want %+v", tc.name, got, tc.want)
		}
		for _, ln := range got {
			if isVersion(ln.text) || strings.Contains(ln.text, "2.1.332") {
				t.Errorf("%s: a version shows as %+v", tc.name, ln)
			}
		}
	}
	// The raw command stays what tmux said: the card filter and the detector read it.
	if got := (Pane{Command: "2.1.332"}).Command; got != "2.1.332" {
		t.Errorf("command %q", got)
	}
}

// A working pane with nothing to say reads "claude working", never "2.1.332 working".
func TestVersionIsNotTheNameInAWorkingHeadline(t *testing.T) {
	rows := paneRow(map[field]string{fPaneID: "%1", fCommand: "2.1.332", fTitle: "✳ Claude Code", fStatus: "work", fStatusAt: "1700000000"})
	w := parseWindowsAt(rows, time.Unix(1700000010, 0))[0]
	if got := w.Voice.Text; got != "claude working" {
		t.Errorf("headline %q, want \"claude working\"", got)
	}
	if w.Panes[0].Command != "2.1.332" {
		t.Errorf("the raw command is %q: the filter and the detector read what tmux said", w.Panes[0].Command)
	}
	// With a program the map does not know, the headline says only "working".
	rows = paneRow(map[field]string{fPaneID: "%1", fCommand: "3.12", fStatus: "work", fStatusAt: "1700000000"})
	if got := parseWindowsAt(rows, time.Unix(1700000010, 0))[0].Voice.Text; got != "working" {
		t.Errorf("headline %q, want \"working\"", got)
	}
}

// A version of a program the map does not know has no command text at all, so todayBody
// leaves the line out (the live box's fallback head line then shows a dash).
func TestVersionOfAnUnknownProgramHasNoCommandText(t *testing.T) {
	if got := commandLine(&Pane{Command: "3.12"}); got.text != "" {
		t.Errorf("a version of no known program has text %q: todayBody leaves the line out", got.text)
	}
}

// A version of an unknown program on a pane with no title and no directory leaves the box a
// first line, so it keeps its active marker: master drew "▸ 3.12" (review L1).
func TestVersionOfAnUnknownProgramOnABarePaneKeepsTheBoxFirstLine(t *testing.T) {
	tile := &Tile{ID: "@7", Name: "w", Win: Size{60, 40}, Panes: panes(Pane{ID: "%1", Width: 60, Height: 40, Active: true, Command: "3.12"})}
	rows := boxText(glanceRows(t, tile, 0.75))
	if len(rows) == 0 || !strings.HasPrefix(strings.TrimSpace(rows[0]), activeMark+" –") {
		t.Errorf("the box's first row is %q, want %q first:\n%s", rows, activeMark+" –", strings.Join(rows, "\n"))
	}
	if strings.Contains(strings.Join(rows, ""), "3.12") {
		t.Errorf("a version shows:\n%s", strings.Join(rows, "\n"))
	}
}

// The live view's head line for such a pane is a dash as well.
func TestLiveViewHeadLineOfAVersionIsADash(t *testing.T) {
	p := Pane{ID: "%1", Width: 60, Height: 40, Active: true, Command: "3.12", Meters: "5h:4:76"}
	tile := &Tile{ID: "@7", Name: "w", Win: Size{60, 40}, Panes: panes(p)}
	m := cardModel(120, 44, tile)
	m.live.on = true
	m.zoomTo(1.0, 0, 0)
	m.relayout()
	text := strings.Join(m.screenText(), "\n")
	if !strings.Contains(text, activeMark+" –") || strings.Contains(text, "3.12") {
		t.Errorf("the live box's head line is not a dash:\n%s", text)
	}
}

// tmux names a window after its command, so Claude Code started with no name is a window
// called "2.1.332". The map shows "claude" in the card's title, the sidebar and the palette;
// a window that someone named, or a version of a program the map does not know, keeps its
// name (review M3).
func TestWindowNamedAfterAVersionShowsTheProgram(t *testing.T) {
	claude := Pane{ID: "%1", Width: 60, Height: 40, Active: true, Command: "2.1.332", Title: "✳ Claude Code"}
	tile := &Tile{ID: "@7", Name: "2.1.332", Win: Size{60, 40}, Panes: panes(claude)}
	if got := tile.titleText("", 40); got != "@7 claude" {
		t.Errorf("card title %q", got)
	}
	if got := tileName(tile); got != "claude" {
		t.Errorf("palette name %q", got)
	}
	m, _ := sideModel([4]int{0, 0, 20, 6})
	m.Tiles[0].Name, m.Tiles[0].Panes = "2.1.332", panes(claude)
	m.markAll()
	if row := lines(m)[1]; !strings.Contains(row, "claude") || strings.Contains(row, "2.1.332") {
		t.Errorf("sidebar row %q", row)
	}
	for _, c := range []struct{ name, command, want string }{
		{"work", "2.1.332", "work"}, // named by someone
		{"3.12", "3.12", "3.12"},    // a version of no program the map knows
		{"zsh", "zsh", "zsh"},       // an ordinary command
	} {
		w := &Tile{ID: "@8", Name: c.name, Panes: panes(Pane{ID: "%1", Active: true, Command: c.command})}
		if got := w.shownName(); got != c.want {
			t.Errorf("window %q on %q shows as %q, want %q", c.name, c.command, got, c.want)
		}
	}
}
