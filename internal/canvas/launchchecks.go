package canvas

import (
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/muesli/termenv"
)

// version is the release's version, set at build time for a release
// (-ldflags "-X github.com/zealtv/tireless-watcher/internal/canvas.version=v0.1.0").
// Empty, the build info decides (versionString).
var version = ""

// releaseVersion is a tag's version as Go records it for `go install …@vX.Y.Z` (or,
// from Go 1.24, `go build` on a tagged commit). A pseudo-version (a commit after a
// tag, `v0.1.1-0.20261128033027-2acf91a01234`, with its second hyphen) and a +dirty
// build do not match: they are checkouts.
var releaseVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$`)

// versionString is what --version prints: the release's tag, or `dev` and the
// commit (with +dirty for uncommitted changes) when built from a checkout.
func versionString(info *debug.BuildInfo, ok bool) string {
	if version != "" {
		return version
	}
	if !ok {
		return "dev"
	}
	if v := info.Main.Version; releaseVersion.MatchString(v) {
		return v
	}
	commit, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			commit = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if len(commit) > 12 {
		commit = commit[:12]
	}
	out := "dev"
	if commit != "" {
		out += " " + commit
		if dirty {
			out += "+dirty"
		}
	}
	return out
}

func printVersion(out io.Writer) {
	info, ok := debug.ReadBuildInfo()
	fmt.Fprintln(out, "tireless-watcher "+versionString(info, ok))
}

const usageText = `tireless-watcher: an overview map of your tmux windows, one card per window.

Usage:
  tireless-watcher [--state DIR] [--socket NAME | --server PATH] [--silence D]
      Open the map. Inside tmux it opens on the current session; outside, it asks
      which session to attach first. The binding below opens it with prefix m.
  tireless-watcher --print-binding        print the tmux binding line to add yourself
  tireless-watcher --print-hooks claude|codex
                                          print harness hook entries (edits nothing)
  tireless-watcher --version              print the version
  tireless-watcher --help                 print this

Commands for programs and agents:
  hook wait|work|done|fail [note]   report this pane's state to the map ($TMUX_PANE)
  hook sleep <until> [note]         say this pane rests until a time (15:20, 25m)
  hook clear                        remove this pane's report
  place <window> --right-of|--left-of|--above|--below <origin> [--step right|left|up|down]
                                    ask the map to put a window's card beside another
  cards [--json]                    print where each card is on the map
  glance-path [-t pane]             print the file a pane's glance is read from
  glance-check [-t pane]            show how a pane's glance parses and draws
  uninstall [--dry-run] [--state DIR] [--socket NAME | --server PATH]
                                    remove the tool's state and tmux leftovers, and
                                    print what only you can remove

Flags:
  --state DIR      state directory (default ~/.local/state/tireless-watcher)
  --socket NAME    tmux socket name, as tmux -L
  --server PATH    tmux socket path, as tmux -S
  --silence D      quiet time after which a card shows as silent (default 30s; 0 off)

Needs tmux ` + tmuxFloor + ` or newer. In the map: ? lists the keys, > opens the palette,
and > then q then Enter quits. Full reference: docs/reference.md.
`

func printHelp(out io.Writer) { fmt.Fprint(out, usageText) }

// tmuxFloor is the oldest tmux the map can run on. From tmux's CHANGES file (read
// 2026-11-28): the launch needs new-session -e and display-message -d, both new in 3.2;
// every other command, flag and format the map uses is older (pane options 3.0, the
// format regex 3.0, the Any key 2.8, #{q:} 2.9, wait-for 1.8). The oldest tmux seen
// running the map is 3.4 (linux-run, Ubuntu's package on spectre, 2026-11-28); 3.2
// and 3.3 have not been run.
const tmuxFloor = "3.2"

var tmuxVersion = regexp.MustCompile(`(\d+)\.(\d+)`)

// checkTmuxVersion reads `tmux -V`, which starts no server and asks none, and
// refuses a tmux older than the floor, naming both versions. A build with no number
// in its version (`tmux master`) is taken as new enough.
func checkTmuxVersion() error {
	out, e := exec.Command("tmux", "-V").Output()
	if e != nil {
		return fmt.Errorf("tireless-watcher: tmux -V failed: %v", e)
	}
	return tmuxVersionOK(strings.TrimSpace(string(out)))
}

func tmuxVersionOK(v string) error {
	m := tmuxVersion.FindStringSubmatch(v)
	if m == nil {
		return nil
	}
	f := tmuxVersion.FindStringSubmatch(tmuxFloor)
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	fmaj, _ := strconv.Atoi(f[1])
	fmin, _ := strconv.Atoi(f[2])
	if major < fmaj || major == fmaj && minor < fmin {
		return fmt.Errorf("tireless-watcher needs tmux %s or newer; found %q", tmuxFloor, v)
	}
	return nil
}

// colourFloor is the colour profile the map draws with. The map always runs in a
// tmux pane, and tmux itself maps 256 colours to what the outer terminal shows, so
// inside tmux it draws at least 256 colours unless NO_COLOR is set. Without the
// floor, a pane with TERM=screen and no COLORTERM (an older tmux's default) drew no
// colour at all (review section 4, "Colour"; confirmed on tmux 3.7b, 2026-11-26).
func colourFloor(detected termenv.Profile, getenv func(string) string) termenv.Profile {
	if getenv("NO_COLOR") != "" || getenv("TMUX") == "" {
		return detected
	}
	if detected == termenv.ANSI || detected == termenv.Ascii {
		return termenv.ANSI256
	}
	return detected
}
