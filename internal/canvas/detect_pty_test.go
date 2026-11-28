package canvas

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeAgentSource is a program that draws a recorded screen and stays: built as
// "claude", so tmux reports it as the pane's command, as it reports a real one.
const fakeAgentSource = `package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

func main() {
	b, _ := os.ReadFile(os.Args[1])
	fmt.Print("\x1b[2J\x1b[H" + strings.ReplaceAll(strings.TrimRight(string(b), "\n"), "\n", "\r\n"))
	time.Sleep(time.Hour)
}
`

// On the real map, with the detectors switched on from the menu, a pane running a
// program called claude shows each recorded state on its card, the top bar counts
// it, and switching the detectors off takes the mark away again. A real private
// tmux server, no agent: the program only draws the recorded screens.
func TestAgentStatesOnTheRealMap(t *testing.T) {
	h := newHarness(t)
	bin := filepath.Join(h.scratch, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "main.go"), []byte(fakeAgentSource), 0o600); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-o", filepath.Join(bin, "claude"), filepath.Join(bin, "main.go"))
	build.Dir = bin
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the fake agent: %v\n%s", err, out)
	}
	screens := map[AgentState]string{}
	for _, name := range []string{"working", "approval", "done", "idle"} {
		fx := agentFixtureNamed(t, "claude-"+name)
		path := filepath.Join(bin, name+".txt")
		if err := os.WriteFile(path, []byte(strings.Join(fx.lines, "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
		screens[fx.want] = path
	}
	w := h.windows[2] // a single-pane window, as wide as the terminal
	pane := h.c.Session + ":" + w
	show := func(state AgentState) {
		h.must(t, "respawn-pane", "-k", "-t", pane, "exec "+quote(filepath.Join(bin, "claude"))+" "+quote(screens[state]))
	}
	show(AgentWorking)
	h.launch(t)
	s := h.newScreen()
	if got := h.must(t, "display-message", "-p", "-t", pane, "#{pane_current_command}"); got != "claude" {
		t.Fatalf("the fake agent's command is %q", got)
	}

	// Off by default: the pane shows what the window shows (activity), no agent mark.
	time.Sleep(2500 * time.Millisecond)
	if _, _, title, ok := s.looks(w); !ok || strings.Contains(title, markFor(KindAgentWork)) {
		t.Fatalf("an agent mark with detectors off: %q", title)
	}

	h.paletteChoose(t, s, "Agent detectors")
	const within = 12 * time.Second
	wantKind(t, s, w, KindAgentWork, within)
	eventually(t, "the top bar counts one working agent", func() bool {
		_, _, ok := s.findBar(markFor(KindAgentWork) + "1")
		return ok
	})
	show(AgentWaiting) // the approval prompt
	wantKind(t, s, w, KindAgentWait, within)
	show(AgentDone)
	wantKind(t, s, w, KindAgentDone, within)
	show(AgentIdle)
	wantKind(t, s, w, KindAgentIdle, within)

	h.paletteChoose(t, s, "Agent detectors")
	eventually(t, "the mark goes when detectors go off", func() bool {
		_, _, title, ok := s.looks(w)
		return ok && !strings.Contains(title, markFor(KindAgentIdle))
	})
	if n := len(strings.Fields(h.clientNames(t))); n != 1 {
		t.Errorf("%d clients, want only the invoking one:\n%s", n, h.clientNames(t))
	}
}
