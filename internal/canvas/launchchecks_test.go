package canvas

import (
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/muesli/termenv"
)

// --help names every subcommand and flag a user can type, and points to the reference.
func TestHelpListsEverySubcommandAndFlag(t *testing.T) {
	for _, want := range []string{
		"hook wait|work|done|fail", "hook sleep", "hook clear", "place <window>", "cards [--json]",
		"glance-path [-t pane]", "glance-check [-t pane]", "uninstall [--dry-run]",
		"--state DIR", "--socket NAME", "--server PATH", "--silence D", "--print-binding", "--print-hooks claude|codex",
		"--version", "--help", "docs/reference.md", "tmux " + tmuxFloor,
	} {
		if !strings.Contains(usageText, want) {
			t.Errorf("--help does not list %q", want)
		}
	}
	if n := strings.Count(usageText, "\n"); n < 20 {
		t.Errorf("--help is %d lines; it used to be one", n)
	}
}

// The binary answers --help and --version itself, exits 0, and touches no server.
func TestRunAnswersHelpAndVersion(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no tmux at all: neither may need one
	for flag, want := range map[string]string{"--help": "Commands for programs and agents:", "-h": "Commands for programs and agents:", "--version": "tireless-watcher dev"} {
		r, w, e := os.Pipe()
		if e != nil {
			t.Fatal(e)
		}
		saved := os.Stdout
		os.Stdout = w
		err := Run([]string{flag})
		os.Stdout = saved
		w.Close()
		out, _ := io.ReadAll(r)
		if err != nil || !strings.Contains(string(out), want) {
			t.Errorf("%s: %v %q", flag, err, out)
		}
	}
}

func TestVersionIsTheTagOrDevAndTheCommit(t *testing.T) {
	build := func(v string, settings ...debug.BuildSetting) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: v}, Settings: settings}
	}
	rev := debug.BuildSetting{Key: "vcs.revision", Value: "2acf91a0123456789abcdef"}
	for _, c := range []struct {
		info *debug.BuildInfo
		want string
	}{
		{build("v0.1.0"), "v0.1.0"},
		{build("v0.2.0-rc.1"), "v0.2.0-rc.1"},
		{build("(devel)", rev), "dev 2acf91a01234"},
		{build("v0.1.1-0.20261128033027-2acf91a01234", rev), "dev 2acf91a01234"},
		{build("v0.1.1-0.20261128033027-2acf91a01234+dirty", rev, debug.BuildSetting{Key: "vcs.modified", Value: "true"}), "dev 2acf91a01234+dirty"},
		{build("(devel)"), "dev"},
	} {
		if got := versionString(c.info, true); got != c.want {
			t.Errorf("%q: got %q, want %q", c.info.Main.Version, got, c.want)
		}
	}
	if got := versionString(nil, false); got != "dev" {
		t.Errorf("no build info: %q", got)
	}
}

func TestTmuxVersionFloor(t *testing.T) {
	for v, ok := range map[string]bool{
		"tmux 3.2": true, "tmux 3.2a": true, "tmux 3.4": true, "tmux 3.7b": true, "tmux next-3.8": true,
		"tmux master": true, "tmux 4.0": true,
		"tmux 3.1c": false, "tmux 3.0a": false, "tmux 2.9": false,
	} {
		e := tmuxVersionOK(v)
		if (e == nil) != ok {
			t.Errorf("%s: %v", v, e)
		}
		if e != nil && (!strings.Contains(e.Error(), v) || !strings.Contains(e.Error(), "tmux "+tmuxFloor+" or newer")) {
			t.Errorf("%s: the refusal does not name both versions: %v", v, e)
		}
	}
}

// Below the floor, the launch stops before it asks any server anything: the only
// tmux run is `tmux -V`.
func TestLaunchChecksTheTmuxVersionBeforeTouchingTheServer(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$*\" >> " + quote(calls) + "\n[ \"$1\" = -V ] && { echo 'tmux 3.1c'; exit 0; }\nexit 1\n"
	if e := os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0o700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	for _, inside := range []string{"/private/tmp/tmux-501/tw-no-such,1,0", ""} {
		os.Remove(calls)
		t.Setenv("TMUX", inside)
		e := start(nil)
		if e == nil || !strings.Contains(e.Error(), "needs tmux "+tmuxFloor) || !strings.Contains(e.Error(), "3.1c") {
			t.Fatalf("TMUX=%q: launch on tmux 3.1c: %v", inside, e)
		}
		got, _ := os.ReadFile(calls)
		if string(got) != "-V\n" {
			t.Errorf("TMUX=%q: tmux was asked more than its version:\n%s", inside, got)
		}
	}
}

// Inside tmux the map draws at least 256 colours, unless NO_COLOR is set.
func TestColourFloorInsideTmux(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	inside := env("TMUX", "/tmp/tmux-501/default,1,0")
	for _, c := range []struct {
		name     string
		detected termenv.Profile
		getenv   func(string) string
		want     termenv.Profile
	}{
		{"no colour detected inside tmux", termenv.Ascii, inside, termenv.ANSI256},
		{"16 colours inside tmux", termenv.ANSI, inside, termenv.ANSI256},
		{"true colour stays", termenv.TrueColor, inside, termenv.TrueColor},
		{"256 stays", termenv.ANSI256, inside, termenv.ANSI256},
		{"NO_COLOR wins", termenv.Ascii, env("TMUX", "x", "NO_COLOR", "1"), termenv.Ascii},
		{"outside tmux, as detected", termenv.Ascii, env(), termenv.Ascii},
	} {
		if got := colourFloor(c.detected, c.getenv); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}

}
