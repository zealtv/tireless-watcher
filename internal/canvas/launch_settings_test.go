package canvas

import (
	"os"
	"strings"
	"testing"
	"time"
)

// useHelperWithoutColourEnv replaces the harness's helper script with one that
// leaves NO_COLOR alone (the stock helper sets or unsets it for the colour tests),
// so what reaches the map is only what the launcher passed down.
func useHelperWithoutColourEnv(t *testing.T, h *harness) {
	t.Helper()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	script := "#!/bin/sh\nunset CLICOLOR\nexport CLICOLOR_FORCE=1\nexport TW_MAP_HELPER=1\nexec " + quote(exe) + " -test.run=^TestMapHelper$ -- \"$@\" 2>>" + quote(h.scratch+"/keys.log") + "\n"
	if e := os.WriteFile(h.helper, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
}

// setLaunchEnv sets (or unsets, for "") each variable in this process, which stands
// in for the shell Bob launched from. tmux's own environment, which the map's pane
// would otherwise inherit, is the test server's and holds none of them.
func setLaunchEnv(t *testing.T, vars map[string]string) {
	t.Helper()
	for k, v := range vars {
		if v == "" {
			t.Setenv(k, "x") // registers the restore
			os.Unsetenv(k)
		} else {
			t.Setenv(k, v)
		}
	}
}

// launchHarness is a harness whose tmux server was started with none of the launch
// settings in its environment: a server inherits the environment of the process that
// starts it, and the map's pane inherits the server's, which would hide the path
// under test. Set the wanted ones afterwards, in the launching "shell" (this process).
func launchHarness(t *testing.T) *harness {
	t.Helper()
	setLaunchEnv(t, map[string]string{"TW_MARKS": "", "NO_COLOR": "", "TW_NEW_WINDOW_PLACEMENT": ""})
	h := newHarness(t)
	useHelperWithoutColourEnv(t, h)
	return h
}

// The map is started by respawn-pane and reads its environment from tmux, not from
// the shell that launched it, so TW_MARKS, TW_NEW_WINDOW_PLACEMENT and NO_COLOR set
// there used to be dropped (review M4, 2026-11-25). Each test launches through the
// real path with one set and checks the map honours it.
func TestLaunchPassesTWMarksToTheMap(t *testing.T) {
	for _, c := range []struct{ env, want, not string }{{"ascii", "?", "⏳"}, {"", "⏳", "?"}} {
		t.Run("TW_MARKS="+c.env, func(t *testing.T) {
			h := launchHarness(t)
			setLaunchEnv(t, map[string]string{"TW_MARKS": c.env})
			w := h.windows[3]
			h.must(t, "set-option", "-w", "-t", w, "@tw_status", "wait")
			h.launch(t)
			s := h.newScreen()
			var last string
			defer func() { t.Logf("last title row %q", strings.TrimSpace(last)) }()
			eventually(t, "the wait mark "+c.want+" and not "+c.not, func() bool {
				_, _, title, ok := s.looks(w)
				last = title
				return ok && strings.Contains(title, c.want) && !strings.Contains(title, c.not)
			})
		})
	}
}

func TestLaunchPassesNoColorToTheMap(t *testing.T) {
	h := launchHarness(t)
	setLaunchEnv(t, map[string]string{"NO_COLOR": "1"})
	w := h.windows[3]
	h.must(t, "set-option", "-w", "-t", w, "@tw_status", "wait")
	h.launch(t)
	s := h.newScreen()
	eventually(t, "an uncoloured wait mark", func() bool {
		hue, glyph, title, ok := s.looks(w)
		return ok && hue == nil && glyph == framePlain.v && strings.Contains(title, "⏳")
	})
}

func TestLaunchPassesPlacementToTheMap(t *testing.T) {
	for _, free := range []bool{true, false} {
		h := launchHarness(t)
		env := ""
		if free {
			env = "free"
		}
		setLaunchEnv(t, map[string]string{"TW_NEW_WINDOW_PLACEMENT": env})
		h.launch(t)
		dir, e := h.c.layoutDir(h.state)
		if e != nil {
			t.Fatal(e)
		}
		cards := func() map[string]cardInfo {
			f, _ := readCards(dir)
			out := map[string]cardInfo{}
			for _, c := range f.Cards {
				out[c.ID] = c
			}
			return out
		}
		eventually(t, "the map's cards file", func() bool { return len(cards()) >= len(h.windows) })
		// A window made after launch and tagged with its origin (as ai-kit's scripts
		// do): placed "right" (the default) it sits beside that window; with
		// TW_NEW_WINDOW_PLACEMENT=free it goes to the free lane to the right of the
		// whole arrangement whatever its tag says.
		active := h.windows[1]
		w := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", "late", "sleep 10000")
		h.must(t, "set-option", "-w", "-t", w, "@tw-origin", active)
		eventually(t, "the new card in the cards file", func() bool { _, ok := cards()[w]; return ok })
		time.Sleep(2200 * time.Millisecond) // two pulses: a tag read late still counts
		all := cards()
		parent, got := all[active], all[w]
		rightmost := 0
		for id, c := range all {
			if id != w {
				rightmost = max(rightmost, c.X)
			}
		}
		beside := got.X == parent.X+parent.Width+4
		lane := got.X > rightmost
		if free && (beside || !lane) || !free && (!beside || lane) {
			t.Fatalf("TW_NEW_WINDOW_PLACEMENT=%q: new card at x=%d; its parent %s is at x=%d width %d, the rightmost other card at x=%d (beside=%v, lane=%v)", env, got.X, active, parent.X, parent.Width, rightmost, beside, lane)
		}
		h.quit()
		eventually(t, "map gone", func() bool { return h.host() == "" && h.leftovers() == "" })
	}
}

// A placement the map would refuse stops the launch with the reason, in the
// launcher, instead of starting a map that dies in its pane.
func TestLaunchRejectsABadPlacement(t *testing.T) {
	h := launchHarness(t)
	setLaunchEnv(t, map[string]string{"TW_NEW_WINDOW_PLACEMENT": "sideways"})
	if e := Launch(h.c, h.state, h.helper); e == nil || !strings.Contains(e.Error(), "TW_NEW_WINDOW_PLACEMENT") {
		t.Fatalf("Launch returned %v", e)
	}
	if h.host() != "" {
		t.Fatal("a host was made")
	}
}

// Started from a terminal outside tmux, the launcher runs under run-shell, which has
// tmux's environment: the settings ride across as env arguments, only the set ones.
func TestAttachLaunchCommandCarriesTheSettings(t *testing.T) {
	setLaunchEnv(t, map[string]string{"TW_MARKS": "ascii", "NO_COLOR": "1", "TW_NEW_WINDOW_PLACEMENT": ""})
	got := attachLaunchCommand("/bin/tw", "/state", 0)
	want := "'env' 'TW_MARKS=ascii' 'NO_COLOR=1' '/bin/tw' 'launch' '--state' '/state' '--silence' '0s' --server "
	if !strings.HasPrefix(got, want) {
		t.Fatalf("command %q does not start %q", got, want)
	}
	setLaunchEnv(t, map[string]string{"TW_MARKS": "", "NO_COLOR": ""})
	if got := attachLaunchCommand("/bin/tw", "/state", 0); !strings.HasPrefix(got, "'env' '/bin/tw' 'launch'") {
		t.Fatalf("with nothing set the command is %q", got)
	}
}

// The palette's switch of session starts the next session's launcher as a tmux job,
// which has tmux's environment and not the launching shell's. The settings must ride
// across that too (reviewer L1, 2026-11-26: they were lost at the first switch).
func TestLaunchSettingsSurviveAPaletteSessionSwitch(t *testing.T) {
	h := launchHarness(t)
	h.helper = launchBinary(t, h)
	other := h.must(t, "new-session", "-d", "-P", "-F", "#{session_id}", "-s", "other", "sleep 10000")
	setLaunchEnv(t, map[string]string{"TW_MARKS": "ascii"})
	h.launch(t)
	if got := h.must(t, "show-environment", "-t", h.hostSession(), "TW_MARKS"); got != "TW_MARKS=ascii" {
		t.Fatalf("the first host session has %q", got)
	}
	s := h.newScreen()
	h.paletteChoose(t, s, "Switch to session other")
	h.c.Session = other
	eventually(t, "the destination map", func() bool { return h.host() != "" })
	got, e := h.c.Server.Run("show-environment", "-t", h.hostSession(), "TW_MARKS")
	if e != nil || got != "TW_MARKS=ascii" {
		t.Fatalf("after the session switch the new host session has %q (%v), want TW_MARKS=ascii", got, e)
	}
}

// Every launcher a job runs is built by one function.
func TestEnvLaunchCommandCarriesTheSettings(t *testing.T) {
	setLaunchEnv(t, map[string]string{"TW_MARKS": "ascii", "TW_NEW_WINDOW_PLACEMENT": "free", "NO_COLOR": ""})
	got := envLaunchCommand("/bin/tw", "--session", "$1")
	want := "'env' 'TW_MARKS=ascii' 'TW_NEW_WINDOW_PLACEMENT=free' '/bin/tw' 'launch' '--session' '$1'"
	if got != want {
		t.Fatalf("command %q, want %q", got, want)
	}
}

// run-shell expands tmux formats in its command, so a launch setting, the state
// directory or the executable's path carrying `#{...}` or `#(...)` reached the
// launcher expanded, or ran a command (reviewer L6, 2026-11-26: `#{pid}` became a
// number). Run the commands as tmux does, against a script that records what it got.
func TestLaunchCommandsReachTheLauncherUnexpanded(t *testing.T) {
	h := newHarness(t)
	dir := h.scratch + "/bin#{pid}"
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	out := h.scratch + "/got"
	script := dir + "/tw"
	body := "#!/bin/sh\nprintf '%s\\n' \"$TW_MARKS\" \"$@\" > " + quote(out) + "\n"
	if e := os.WriteFile(script, []byte(body), 0700); e != nil {
		t.Fatal(e)
	}
	value := "it's #{pid} #(touch " + h.scratch + "/ran) 100% $HOME #[bold]"
	setLaunchEnv(t, map[string]string{"TW_MARKS": value, "NO_COLOR": "", "TW_NEW_WINDOW_PLACEMENT": ""})
	state := "/state#{pid}"
	for name, cmd := range map[string]string{
		"from outside tmux": attachLaunchCommand(script, state, 0),
		"the menu's switch": envLaunchCommand(script, "--state", state, "--session", "$1"),
	} {
		os.Remove(out)
		h.must(t, "run-shell", cmd)
		got, e := os.ReadFile(out)
		if e != nil {
			t.Fatalf("%s: the launcher did not run: %v", name, e)
		}
		lines := strings.Split(string(got), "\n")
		if lines[0] != value || lines[1] != "launch" || lines[3] != state {
			t.Errorf("%s: the launcher received\n%q\nwant the setting %q and state %q", name, lines, value, state)
		}
		if _, e := os.Stat(h.scratch + "/ran"); e == nil {
			t.Fatalf("%s: a #(command) in a setting ran", name)
		}
	}
}
