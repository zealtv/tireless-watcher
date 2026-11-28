package canvas

import (
	"strings"
	"testing"
)

// @tw-idle is a program's own idle line, drawn exactly as written (tw-idle-line,
// 2026-11-28): the map adds no "next: " and reads @tw-next no more.
// The first test reads the line from tmux's own rows, as a running map does.

// The idle line reaches the far card, the mid card and the sidebar's second line, each
// without a label, whatever the program wrote.
func TestIdleLineIsDrawnAsWrittenAtEachLevel(t *testing.T) {
	for _, line := range []string{"3 new", "next: fix-flake +2", "fix-flake +2 queued"} {
		w := parseWindows(paneRow(map[field]string{fPaneID: "%1", fIdle: line}))[0]
		if w.Voice.Text != line || w.Voice.Role != voiceReady {
			t.Fatalf("%q: window voice %+v", line, w.Voice)
		}
		first := strings.Fields(line)[0]
		if first == "3" {
			first = line // the whole line: "new" alone could come from other text
		}
		if first == "next:" {
			first = strings.Fields(line)[1]
		}
		tile := meterFixture("")
		tile.Panes[1].Idle = line
		m := cardModel(120, 44, tile)
		tile.Sig.Idle = line
		tile.say(KindDone, "tests passed", "")
		for _, z := range []float64{0.75, 0.4} {
			m.zoomTo(z, 0, 0)
			m.relayout()
			text := strings.Join(m.screenText(), "\n")
			if !strings.Contains(text, first) {
				t.Errorf("%q at %v: not drawn as written:\n%s", line, z, text)
			}
			if !strings.HasPrefix(line, "next:") && strings.Contains(text, "next:") {
				t.Errorf("%q at %v: the map added a label:\n%s", line, z, text)
			}
		}
		sm, _ := sideModel([4]int{0, 0, 20, 6})
		t0 := sm.Tiles[0]
		t0.Sig = Signals{Known: true, Idle: line, Voice: voiceOf(KindNone, "", "", line)}
		t0.Dirty, sm.Dirty = true, true
		sm.refreshStatuses()
		ls := lines(sm)
		if got := side(ls[2]); !strings.Contains(got, first) || (!strings.HasPrefix(line, "next:") && strings.Contains(got, "next:")) {
			t.Errorf("%q: sidebar second line %q", line, got)
		}
	}
}

// A pane that sets only @tw-next shows nothing of it: no field reads that option.
func TestRetiredNextOptionIsNotRead(t *testing.T) {
	for i, f := range fieldFormats {
		if strings.Contains(f, "@tw-next") {
			t.Errorf("field %d reads the retired @tw-next: %q", i, f)
		}
	}
	w := parseWindows(paneRow(map[field]string{fPaneID: "%1"}))[0]
	if w.Idle != "" || w.Voice.Text != "" {
		t.Errorf("a pane with no @tw-idle shows %q / %+v", w.Idle, w.Voice)
	}
}

// A blank idle line shows nothing.
func TestBlankIdleLineShowsNothing(t *testing.T) {
	for _, blank := range []string{"", "   "} {
		w := parseWindows(paneRow(map[field]string{fPaneID: "%1", fIdle: blank}))[0]
		if w.Voice.Text != "" || w.Voice.Role != voiceNone {
			t.Errorf("blank %q: voice %+v", blank, w.Voice)
		}
	}
}
