package canvas

import (
	"os"
	"strings"
	"testing"
)

// useStockHelper replaces the harness's helper with one that adds nothing to the
// map's environment: no CLICOLOR_FORCE (the harness forces colour so its tests can
// read it), no NO_COLOR, nothing but what tmux gives a pane, and with dropColorterm
// not even the COLORTERM tmux gives it.
func useStockHelper(t *testing.T, h *harness, dropColorterm bool) {
	t.Helper()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	unset := "CLICOLOR CLICOLOR_FORCE NO_COLOR"
	if dropColorterm {
		unset += " COLORTERM" // tmux 3.7b sets it in every pane; an older tmux or a stripped one does not
	}
	script := "#!/bin/sh\nunset " + unset + "\nenv > " + quote(h.scratch+"/pane-env.txt") + "\nexport TW_MAP_HELPER=1\nexec " + quote(exe) + " -test.run=^TestMapHelper$ -- \"$@\" 2>>" + quote(h.scratch+"/keys.log") + "\n"
	if e := os.WriteFile(h.helper, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
}

// The harness forces colour (CLICOLOR_FORCE), starts its server with
// COLORTERM=truecolor and sets remain-on-exit on, so colour detection as a stock
// tmux pane gives it never ran under test (review L3, 2026-11-25). Here the map
// starts with nothing forced, in a pane whose environment is what tmux makes it
// (TERM from default-terminal, COLORTERM present or not), and must still draw
// colour: it always runs inside tmux, so it has at least 256 colours to use unless
// NO_COLOR says otherwise. The third case, TERM=screen without COLORTERM (an older
// tmux's default), drew plain until launch-checks (2026-11-28): lipgloss reads that pair
// as no colour (review section 4, "Colour"; confirmed here 2026-11-26), and the map now
// floors it at 256 colours inside tmux (colourFloor). (The stock pane-exit path, and a killed map under tmux's
// defaults, are covered by TestExitClosesPaneThenWindowAndCard and
// TestKilledMapReturnsTheClientAndLeavesNothing, which set remain-on-exit off.)
func TestColourIsDetectedInAStockPaneWithNothingForced(t *testing.T) {
	for _, c := range []struct {
		name, term string
		colorterm  bool
	}{
		{"tmux's default TERM with COLORTERM", "", true},
		{"tmux's default TERM without COLORTERM", "", false},
		{"TERM=screen without COLORTERM", "screen", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := launchHarness(t)
			useStockHelper(t, h, !c.colorterm)
			h.must(t, "set-option", "-g", "remain-on-exit", "off")
			if c.term != "" {
				h.must(t, "set-option", "-g", "default-terminal", c.term)
			}
			w := h.windows[3]
			h.must(t, "set-option", "-w", "-t", w, "@tw_status", "wait")
			h.launch(t)
			s := h.newScreen()
			eventually(t, "a coloured wait card", func() bool {
				colour, _, title, ok := s.looks(w)
				return ok && colour != nil && strings.Contains(title, "⏳")
			})
			// The pane really was what the case says (so a stray COLORTERM or an
			// unchanged TERM cannot make the case pass for the wrong reason).
			env, e := os.ReadFile(h.scratch + "/pane-env.txt")
			if e != nil {
				t.Fatal(e)
			}
			lines := "\n" + string(env)
			if has := strings.Contains(lines, "\nCOLORTERM="); has != c.colorterm {
				t.Errorf("COLORTERM in the pane = %v, want %v", has, c.colorterm)
			}
			if c.term != "" && !strings.Contains(lines, "\nTERM="+c.term+"\n") {
				t.Errorf("TERM in the pane is not %s:\n%s", c.term, lines)
			}
			for _, forced := range []string{"CLICOLOR_FORCE=", "NO_COLOR="} {
				if strings.Contains(lines, "\n"+forced) {
					t.Errorf("the pane has %s set", forced)
				}
			}
		})
	}
}
