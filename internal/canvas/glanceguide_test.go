package canvas

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

// The guide for programs adopting glance (docs/glance.md, glance-guide) is checked
// here, so it cannot drift from the map:
//
//   - every ```sh block runs on a private tmux server, in the pane its TMUX_PANE
//     names, and leaves the options set or clear as its info string says;
//   - every sketch (a ```text block after a "sketch: N" marker) is the map's own
//     drawing at N per cent of what the options hold at that point of the guide;
//   - every "you write / it draws" table row goes through the parser and the drawing;
//   - the Go example builds, vets and runs against the same server;
//   - the role table and the limits it states are the code's.
//
// A block of a kind the test does not know fails, so nothing in the guide goes
// unchecked by being new.

const guidePath = "../../docs/glance.md"

// guideFence is one fenced block of the guide: its info words, its body, the line it
// opens on, and the marker comment ("sketch: 75") on the line before it, if any.
type guideFence struct {
	info   []string
	body   string
	line   int
	marker string
}

// guideTable is a table after a "check: kind" marker: its data rows' code cells.
type guideTable struct {
	kind string
	line int
	rows [][2]string
	seen int // rows read so far, header and rule included
}

var ruleRE = regexp.MustCompile(`^\|[-| ]+\|$`)

var markerRE = regexp.MustCompile(`^<!-- (\w+): ?(.*?) ?-->$`)

// readGuide splits the guide into its fences and its checked tables, in order.
func readGuide(t *testing.T) (fences []guideFence, tables []guideTable) {
	t.Helper()
	f, err := os.Open(guidePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var (
		sc      = bufio.NewScanner(f)
		n       int
		cur     *guideFence
		curT    *guideTable
		pending string // the last marker seen, until a fence or a table takes it
	)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		n++
		line := sc.Text()
		switch {
		case cur != nil:
			if strings.HasPrefix(line, "```") {
				fences = append(fences, *cur)
				cur = nil
			} else {
				cur.body += line + "\n"
			}
			continue
		case strings.HasPrefix(line, "```"):
			cur = &guideFence{info: strings.Fields(strings.TrimPrefix(line, "```")), line: n, marker: pending}
			pending = ""
			curT = nil
			continue
		}
		if m := markerRE.FindStringSubmatch(line); m != nil {
			pending = m[1] + ": " + m[2]
			continue
		}
		if strings.HasPrefix(line, "|") {
			if strings.HasPrefix(pending, "check: ") && curT == nil {
				tables = append(tables, guideTable{kind: strings.TrimPrefix(pending, "check: "), line: n})
				curT = &tables[len(tables)-1]
				pending = ""
			}
			if curT != nil {
				curT.seen++
				cells := codeCells(line)
				switch {
				case curT.seen == 1: // the header row
				case curT.seen == 2:
					if !ruleRE.MatchString(line) {
						t.Errorf("%s:%d: the row after a checked table's header is no rule row: %q", guidePath, n, line)
					}
				case len(cells) == 2:
					curT.rows = append(curT.rows, [2]string{cells[0], cells[1]})
				default:
					// A row the test cannot read would quietly go unchecked.
					t.Errorf("%s:%d: a row of a checked table with no two `code` cells: %q", guidePath, n, line)
				}
			}
			continue
		}
		curT = nil
		if strings.TrimSpace(line) != "" {
			pending = "" // a marker is for the block right after it
		}
	}
	if cur != nil {
		t.Fatalf("%s:%d: a fence is never closed", guidePath, cur.line)
	}
	return fences, tables
}

// codeCells is the contents of the `code` cells of a table row, "" for a cell with
// none; the header and rule rows have no code and give nil.
func codeCells(row string) []string {
	var out []string
	for _, c := range strings.Split(strings.Trim(row, "| "), " | ") {
		c = strings.TrimSpace(c)
		if len(c) >= 2 && c[0] == '`' && c[len(c)-1] == '`' {
			out = append(out, c[1:len(c)-1])
		} else {
			return nil
		}
	}
	return out
}

// guideServer is a private tmux server with one pane, and the environment and PATH
// shim that make a guide program talk to it: TMUX and TMUX_PANE as tmux sets them, and
// a "tmux" that always names the private socket, logs every call and runs the real one.
type guideServer struct {
	srv       *cardServer
	pane      string
	scratch   string
	shim, log string
	env       []string
}

func newGuideServer(t *testing.T) *guideServer {
	t.Helper()
	cs := newCardServer(t)
	g := &guideServer{srv: cs}
	g.pane = cs.run(t, "list-panes", "-t", cs.session, "-F", "#{pane_id}")
	sock := cs.run(t, "display-message", "-p", "#{socket_path}")
	pid := cs.run(t, "display-message", "-p", "#{pid}")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(root, ".scratch"), 0o700)
	g.scratch, err = os.MkdirTemp(filepath.Join(root, ".scratch"), "guide-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(g.scratch) })
	real, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux unavailable")
	}
	g.shim = filepath.Join(g.scratch, "bin")
	g.log = filepath.Join(g.scratch, "calls.log")
	os.MkdirAll(g.shim, 0o700)
	// With GUIDE_FAIL_ONCE=<file> set, the first call after the file is absent fails (and
	// creates it), as a tmux call that timed out would.
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> %s\nif [ -n \"$GUIDE_FAIL_ONCE\" ] && [ ! -e \"$GUIDE_FAIL_ONCE\" ]; then : > \"$GUIDE_FAIL_ONCE\"; exit 1; fi\nexec %s -S %s \"$@\"\n", shq(g.log), shq(real), shq(sock))
	if err := os.WriteFile(filepath.Join(g.shim, "tmux"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	g.env = []string{
		"PATH=" + g.shim + ":" + os.Getenv("PATH"),
		"HOME=" + g.scratch, "TMPDIR=" + g.scratch, "TERM=xterm-256color",
		"TMUX=" + sock + "," + pid + ",0", "TMUX_PANE=" + g.pane,
		"GOCACHE=" + goCache(), "GOPATH=" + goPath(), "GOFLAGS=-mod=mod", "GOWORK=off",
	}
	return g
}

func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func goCache() string { return goEnv("GOCACHE") }
func goPath() string  { return goEnv("GOPATH") }
func goEnv(name string) string {
	out, err := exec.Command("go", "env", name).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// unguarded are the environments a program must stay silent in: outside tmux (no TMUX,
// no TMUX_PANE), a shell that exported TMUX_PANE but left tmux, and one in tmux with no
// pane (TMUX but no TMUX_PANE), where an unqualified set-option would reach whichever
// pane is active.
func (g *guideServer) unguarded() map[string][]string {
	without := func(drop ...string) []string {
		var env []string
	next:
		for _, e := range g.env {
			for _, d := range drop {
				if strings.HasPrefix(e, d+"=") {
					continue next
				}
			}
			env = append(env, e)
		}
		return env
	}
	return map[string][]string{
		"outside tmux":          without("TMUX", "TMUX_PANE"),
		"TMUX_PANE but no TMUX": without("TMUX"),
		"TMUX but no TMUX_PANE": without("TMUX_PANE"),
	}
}

// callLines is every tmux call the guide's programs made since the last reset.
func (g *guideServer) callLines() []string {
	b, _ := os.ReadFile(g.log)
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func (g *guideServer) resetLog() { os.Remove(g.log) }

// options is the pane's two glance options as the server holds them.
func (g *guideServer) options(t *testing.T) (far, mid string) {
	t.Helper()
	get := func(name string) string {
		out, err := exec.Command("tmux", g.srv.server.Args("show-options", "-pqv", "-t", g.pane, name)...).Output()
		if err != nil {
			t.Fatalf("show-options %s: %v", name, err)
		}
		return strings.TrimRight(string(out), "\n")
	}
	return get("@tw-glance-far"), get("@tw-glance-mid")
}

// guideSketch is what the map draws of a window with a shell pane and a pane with the
// glance (far, mid) at zoom z, as the guide's sketches show it: the card alone, the
// bar's row and the empty ones gone, the left margin cut.
func guideSketch(t *testing.T, far, mid string, z float64) []string {
	t.Helper()
	shell := Pane{ID: "%1", X: 0, Y: 0, Width: 60, Height: 40, Active: true, Command: "zsh", Path: "/tmp"}
	app := glancePane(far, mid, Pane{ID: "%2", X: 61, Y: 0, Width: 59, Height: 40, Command: "jobs", Path: "/tmp"})
	tile := &Tile{ID: "@1", Name: "jobs", Win: Size{120, 40}, Panes: panes(shell, app)}
	tile.Layout.Geometry.Reference = Size{59, 22}
	rows := glanceRows(t, tile, z)
	var out []string
	for _, r := range rows[1:] {
		if r != "" {
			out = append(out, r)
		}
	}
	return dedent(out)
}

func dedent(rows []string) []string {
	min := -1
	for _, r := range rows {
		if n := len(r) - len(strings.TrimLeft(r, " ")); min < 0 || n < min {
			min = n
		}
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = strings.TrimRight(r[min:], " ")
	}
	return out
}

// Every shell block runs on a private server; every sketch is a real drawing of what
// the blocks before it left in the pane's two options.
func TestGuideShellBlocksRunAndSketchesAreRealDrawings(t *testing.T) {
	g := newGuideServer(t)
	fences, _ := readGuide(t)
	var sh, sketches int
	for _, f := range fences {
		where := fmt.Sprintf("%s:%d", guidePath, f.line)
		switch {
		case len(f.info) == 0:
			t.Errorf("%s: a block with no language: the test cannot tell how to check it", where)
		case f.info[0] == "sh":
			sh++
			words := strings.Join(f.info[1:], " ")
			wantSet, wantClear, guarded := strings.Contains(words, "set"), strings.Contains(words, "clear"), strings.Contains(words, "guarded")
			if wantSet == wantClear {
				t.Errorf("%s: a sh block says exactly one of `set` and `clear` (it says %q)", where, words)
				continue
			}
			g.resetLog()
			cmd := exec.Command("sh", "-c", f.body)
			cmd.Dir, cmd.Env = g.scratch, g.env
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%s: the block fails: %v\n%s", where, err, out)
				continue
			}
			far, mid := g.options(t)
			if wantSet {
				if far == "" || mid == "" {
					t.Errorf("%s: after the block @tw-glance-far=%q @tw-glance-mid=%q: want both set", where, far, mid)
				}
				if p := parseGlance(far, mid); p == nil || len(p.far) == 0 || len(p.mid) == 0 {
					t.Errorf("%s: the options the block sets hold no entries: %q, %q", where, far, mid)
				}
			}
			if wantClear && (far != "" || mid != "") {
				t.Errorf("%s: after the block the options are %q and %q: want them unset", where, far, mid)
			}
			// Everything the block sends goes to its own pane, as a pane option.
			sets := 0
			for _, c := range g.callLines() {
				if !strings.HasPrefix(c, "set-option") {
					continue
				}
				sets++
				if !strings.Contains(c, " -t "+g.pane+" ") || !(strings.HasPrefix(c, "set-option -p ") || strings.HasPrefix(c, "set-option -pu ")) {
					t.Errorf("%s: a call outside the pane scope: tmux %s", where, c)
				}
			}
			if guarded {
				// Inside tmux it publishes both, and clears both before it returns.
				log := strings.Join(g.callLines(), "\n")
				for _, name := range []string{"@tw-glance-far", "@tw-glance-mid"} {
					set := strings.Index(log, "set-option -p -t "+g.pane+" "+name+" ")
					unset := strings.LastIndex(log, "set-option -pu -t "+g.pane+" "+name)
					if set < 0 || unset < set {
						t.Errorf("%s: want %s set, then unset, in:\n%s", where, name, log)
					}
				}
				// Without both $TMUX and $TMUX_PANE it does nothing at all.
				for name, env := range g.unguarded() {
					g.resetLog()
					cmd := exec.Command("sh", "-c", f.body)
					cmd.Dir, cmd.Env = g.scratch, env
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Errorf("%s: with %s the block fails: %v\n%s", where, name, err, out)
					}
					if c := g.callLines(); len(c) != 0 {
						t.Errorf("%s: with %s the block still calls tmux: %q", where, name, c)
					}
				}
			} else if sets == 0 {
				t.Errorf("%s: the block never sets or unsets an option", where)
			}
		case f.info[0] == "text":
			var z int
			if _, err := fmt.Sscanf(f.marker, "sketch: %d", &z); err != nil || z <= 0 {
				t.Errorf("%s: a text block that is no sketch (marker %q): the test cannot check it", where, f.marker)
				continue
			}
			sketches++
			far, mid := g.options(t)
			if far == "" && mid == "" {
				t.Errorf("%s: a sketch with no options set before it", where)
				continue
			}
			want := guideSketch(t, far, mid, float64(z)/100)
			got := dedent(strings.Split(strings.TrimRight(f.body, "\n"), "\n"))
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("%s: the sketch at %d%% differs from the map's drawing of %q and %q.\nThe guide has:\n%s\nThe map draws:\n%s", where, z, far, mid, strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		case f.info[0] == "go":
			// checked by TestGuideGoExample
		default:
			t.Errorf("%s: a %q block: the test cannot check it", where, f.info[0])
		}
	}
	if sh < 3 || sketches < 3 {
		t.Errorf("the guide has %d shell blocks and %d sketches; want at least 3 of each (sketches at 75, 40 and 33)", sh, sketches)
	}
}

// listRowOf is the first row of the list v, drawn in 80 cells, as text (badgeText is
// the badge line's).
func listRowOf(v string) string {
	tile := &Tile{}
	tile.Cache = *uv.NewBuffer(80, 3)
	g := parseGlance("", v)
	if g == nil {
		return ""
	}
	tile.putGlance(0, 0, 80, "", paneLine{role: roleGlanceRow, g: g, row: 0}, false, inkFor(false), nil)
	var row strings.Builder
	for x := 0; x < 80; x++ {
		row.WriteString(tile.Cache.CellAt(x, 0).Content)
	}
	return strings.TrimRight(row.String(), " ")
}

// splitOf is how the parser reads a list row's head and body, as the guide's table words it.
func splitOf(v string) string {
	g := parseGlance("", v)
	if g == nil || g.mid[0].head == "" {
		return "no head"
	}
	return "head " + g.mid[0].head + ", body " + g.mid[0].body
}

// Each "you write / it draws" row of the guide is what the parser and the drawing do.
func TestGuideTablesAreTheDrawing(t *testing.T) {
	_, tables := readGuide(t)
	seen := map[string]int{}
	for _, tb := range tables {
		if len(tb.rows) == 0 {
			t.Errorf("%s:%d: a %s table with no row the test can read", guidePath, tb.line, tb.kind)
		}
		for _, r := range tb.rows {
			var got string
			switch tb.kind {
			case "badge":
				got = badgeText(parseGlance(r[0], ""), 80)
			case "row":
				got = listRowOf(r[0])
			case "split":
				got = splitOf(r[0])
			default:
				t.Fatalf("%s:%d: a check of kind %q", guidePath, tb.line, tb.kind)
			}
			if got != r[1] {
				t.Errorf("%s:%d: the %s %q draws %q, the guide says %q", guidePath, tb.line, tb.kind, r[0], got, r[1])
			}
			seen[tb.kind]++
		}
	}
	if seen["badge"] < 10 || seen["row"] < 3 || seen["split"] < 6 {
		t.Errorf("the guide's tables hold %d badge rows, %d list rows and %d head-and-body rows, want at least 10, 3 and 6", seen["badge"], seen["row"], seen["split"])
	}
}

// The role table in the guide is the code's: words, in order, with their default marks.
func TestGuideRoleTableIsTheCodes(t *testing.T) {
	doc, err := os.ReadFile(guidePath)
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile("(?m)^\\| `(ok|busy|hold|bad|other|quiet)` \\|[^|]*\\| `([^`]+)` \\|$")
	rows := row.FindAllStringSubmatch(string(doc), -1)
	if len(rows) != int(nGlanceRoles-glanceOK) {
		t.Fatalf("the guide has %d role rows, want %d", len(rows), nGlanceRoles-glanceOK)
	}
	for i, m := range rows {
		info := glanceRoleInfo[glanceOK+glanceRole(i)]
		if m[1] != info.name || m[2] != info.mark {
			t.Errorf("guide role row %v differs from the code's %q %q", m[1:], info.name, info.mark)
		}
	}
	for _, want := range []string{
		fmt.Sprintf("%d entries of %d cells", glanceFarEntries, glanceFarCells),
		fmt.Sprintf("%d rows of %d cells", glanceMidRows, glanceMidCells),
		fmt.Sprintf("%d KiB", glanceReadCap/1024),
	} {
		if !strings.Contains(string(doc), want) {
			t.Errorf("the guide does not state the limit %q", want)
		}
	}
}

// The guide, interface.md and the README point at each other, and every relative link
// in the guide reaches a file.
func TestGuideIsLinked(t *testing.T) {
	doc, err := os.ReadFile(guidePath)
	if err != nil {
		t.Fatal(err)
	}
	link := regexp.MustCompile(`\]\(([^)#]+)(#[^)]*)?\)`)
	for _, m := range link.FindAllStringSubmatch(string(doc), -1) {
		if strings.Contains(m[1], "://") {
			continue
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(guidePath), m[1])); err != nil {
			t.Errorf("the guide links %q, which does not exist", m[1])
		}
	}
	for file, want := range map[string]string{"../../docs/interface.md": "](glance.md)", "../../README.md": "](docs/glance.md)", "../../docs/reference.md": "](glance.md)"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), want) {
			t.Errorf("%s does not link the guide (%s)", file, want)
		}
	}
}

// The Go example builds and vets as a package of its own (standard library only), and
// its usage snippet, run as written, publishes to the pane and clears on the way out;
// an unset TMUX makes it write nothing; unchanged values are not sent again.
func TestGuideGoExample(t *testing.T) {
	g := newGuideServer(t)
	fences, _ := readGuide(t)
	var pkg, usage string
	for _, f := range fences {
		if len(f.info) > 0 && f.info[0] == "go" {
			if len(f.info) > 1 && f.info[1] == "usage" {
				usage = f.body
			} else {
				pkg = f.body
			}
		}
	}
	if pkg == "" || usage == "" {
		t.Fatalf("the guide needs a go block and a go usage block (found %d and %d bytes)", len(pkg), len(usage))
	}
	if n := strings.Count(pkg, "\n"); n > 110 {
		t.Errorf("the Go example is %d lines: the brief says keep it short", n)
	}
	mod := filepath.Join(g.scratch, "mod")
	write := func(rel, text string) {
		p := filepath.Join(mod, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module guidecheck\n\ngo 1.21\n")
	write("glance/glance.go", pkg)
	write("driver/main.go", `package main

import (
	"bufio"
	"fmt"
	"os"

	"guidecheck/glance"
)

// usage is the guide's snippet as written, and then a stop before its deferred Clear.
func usage() {
`+usage+`
	fmt.Println("READY")
	bufio.NewReader(os.Stdin).ReadString('\n')
}

func main() {
	switch os.Args[1] {
	case "usage":
		usage()
	case "retry":
		q := glance.New()
		q.Set(nil, nil) // the first call of this fails: the next Set must state both again
		q.Set(nil, nil)
		q.Set(nil, nil) // both stated: nothing more
	case "api":
		p := glance.New()
		a := []glance.Entry{{Role: "", Text: "x"}, {Role: "ok", Text: "● 1"}}
		p.Set(a, a)
		p.Set(a, a) // unchanged: sent no more
		p.Set(nil, a)
		p.Set(nil, nil)
		p.Clear()
		p.Set(a, a) // after Clear: nothing
		q := glance.New()
		q.Set(nil, nil) // the first Set states both, so a glance a dead run left is unset
		r := glance.New()
		r.Set([]glance.Entry{{Role: "o;k:", Text: "y;z"}}, nil) // no ";" or ":" in a role, no ";" in text
	}
}
`)
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command("go", args...)
		cmd.Dir, cmd.Env = mod, g.env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: go %s: %v\n%s", name, strings.Join(args, " "), err, out)
		}
	}
	run("the example builds", "build", "-o", filepath.Join(g.scratch, "driver"), "./driver")
	run("the example vets", "vet", "./...")
	bin := filepath.Join(g.scratch, "driver")

	// The snippet, inside tmux: both options set while it runs, both unset after.
	g.resetLog()
	cmd := exec.Command(bin, "usage")
	cmd.Dir, cmd.Env = g.scratch, g.env
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ready := make(chan string, 1)
	go func() { l, _ := bufio.NewReader(stdout).ReadString('\n'); ready <- l }()
	select {
	case <-ready:
	case <-time.After(20 * time.Second):
		cmd.Process.Kill()
		t.Fatal("the usage snippet never reached its stop")
	}
	far, mid := g.options(t)
	if want := ":jobs;busy:◐ 2;ok:● 5"; far != want {
		t.Errorf("@tw-glance-far while it runs: %q, want %q", far, want)
	}
	if want := "busy:◐ build-docs;ok:● 10:52 standup, later"; mid != want {
		t.Errorf("@tw-glance-mid while it runs: %q, want %q", mid, want)
	}
	if p := parseGlance(far, mid); p == nil || len(p.far) != 3 || len(p.mid) != 2 || p.mid[1].text != "10:52 standup, later" || p.mid[1].mark != "●" {
		t.Errorf("the map reads the example's values as %+v", p)
	}
	stdin.Write([]byte("\n"))
	if err := cmd.Wait(); err != nil {
		t.Errorf("the usage snippet failed: %v", err)
	}
	if far, mid = g.options(t); far != "" || mid != "" {
		t.Errorf("after it exits the options are %q and %q: want them unset", far, mid)
	}

	// The publisher's own rules, by the calls it makes.
	g.resetLog()
	api := exec.Command(bin, "api")
	api.Dir, api.Env = g.scratch, g.env
	if out, err := api.CombinedOutput(); err != nil {
		t.Fatalf("api: %v\n%s", err, out)
	}
	// The first Set states both; the second, unchanged, sends nothing; Set(nil, a) unsets
	// the badge line only and Set(nil, nil) then the list; Clear unsets both, and the Set
	// after it sends nothing.
	want := []string{
		"set-option -p -t " + g.pane + " @tw-glance-far :x;ok:● 1",
		"set-option -p -t " + g.pane + " @tw-glance-mid :x;ok:● 1",
		"set-option -pu -t " + g.pane + " @tw-glance-far",
		"set-option -pu -t " + g.pane + " @tw-glance-mid",
		"set-option -pu -t " + g.pane + " @tw-glance-far",
		"set-option -pu -t " + g.pane + " @tw-glance-mid",
		"set-option -pu -t " + g.pane + " @tw-glance-far", // q
		"set-option -pu -t " + g.pane + " @tw-glance-mid",
		"set-option -p -t " + g.pane + " @tw-glance-far ok:y,z", // r
		"set-option -pu -t " + g.pane + " @tw-glance-mid",
	}
	if got := g.callLines(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the publisher's calls:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// A failed first write is tried again: the first call fails, so the first Set has not
	// stated both options and the second Set states both; the third sends nothing.
	g.resetLog()
	retry := exec.Command(bin, "retry")
	retry.Dir, retry.Env = g.scratch, append(g.env, "GUIDE_FAIL_ONCE="+filepath.Join(g.scratch, "failed-once"))
	if b, err := retry.CombinedOutput(); err != nil {
		t.Fatalf("retry: %v\n%s", err, b)
	}
	wantRetry := []string{
		"set-option -pu -t " + g.pane + " @tw-glance-far", // fails
		"set-option -pu -t " + g.pane + " @tw-glance-mid",
		"set-option -pu -t " + g.pane + " @tw-glance-far",
		"set-option -pu -t " + g.pane + " @tw-glance-mid",
	}
	if got := g.callLines(); strings.Join(got, "\n") != strings.Join(wantRetry, "\n") {
		t.Errorf("after a failed first write the publisher's calls:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(wantRetry, "\n"))
	}

	// Without both $TMUX and $TMUX_PANE: nothing is sent.
	for name, env := range g.unguarded() {
		g.resetLog()
		out := exec.Command(bin, "api")
		out.Dir, out.Env = g.scratch, env
		if b, err := out.CombinedOutput(); err != nil {
			t.Fatalf("api with %s: %v\n%s", name, err, b)
		}
		if c := g.callLines(); len(c) != 0 {
			t.Errorf("with %s the publisher called tmux: %q", name, c)
		}
	}
}

// The guide's first example, set on a pane of a real tmux server, reaches the real map
// and draws as the guide says at 100%, and is gone from the card once unset.
func TestGuideValuesOnTheRealMap(t *testing.T) {
	fences, _ := readGuide(t)
	var far, mid string
	opt := regexp.MustCompile(`@tw-glance-(far|mid) '([^']*)'`)
	for _, f := range fences {
		if len(f.info) > 1 && f.info[0] == "sh" && f.info[1] == "set" {
			for _, m := range opt.FindAllStringSubmatch(f.body, -1) {
				if m[1] == "far" {
					far = m[2]
				} else {
					mid = m[2]
				}
			}
			break
		}
	}
	if far == "" || mid == "" {
		t.Fatalf("the guide's first set block holds far %q and mid %q", far, mid)
	}
	h := newHarness(t)
	ps := strings.Fields(h.must(t, "list-panes", "-t", h.c.Session+":"+h.windows[3], "-F", "#{pane_id}"))
	h.must(t, "set-option", "-p", "-t", ps[0], "@tw-glance-far", far)
	h.must(t, "set-option", "-p", "-t", ps[0], "@tw-glance-mid", mid)
	h.launch(t)
	s := h.newScreen()
	h.terminal.Write([]byte("3"))
	eventually(t, "the guide's badge line", func() bool { s.sync(); _, _, ok := s.find("jobs ◐2 ●5 ✗1"); return ok })
	for _, row := range []string{"◐ build-docs", "◐ lint", "✗ deploy-staging", "● test-unit", "○ nightly"} {
		eventually(t, "the guide's row "+row, func() bool { s.sync(); _, _, ok := s.find(row); return ok })
	}
	// With TW_GLANCE_CAPTURE_DIR set, the screens at each rung down to 25% are saved there
	// (guide-100.txt ...), the real map's drawing of the guide's values.
	if dir := os.Getenv("TW_GLANCE_CAPTURE_DIR"); dir != "" {
		os.MkdirAll(dir, 0o755)
		save := func(name string) {
			s.sync()
			if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(strings.Join(s.screenRows(), "\n")+"\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
		save("guide-100")
		for _, z := range []string{"75", "60", "50", "40", "33", "25"} {
			h.terminal.Write([]byte("-"))
			eventually(t, "zoom "+z+"%", func() bool { s.sync(); _, _, ok := s.findBar(z + "%"); return ok })
			time.Sleep(300 * time.Millisecond)
			save("guide-" + z)
		}
	}
	h.must(t, "set-option", "-pu", "-t", ps[0], "@tw-glance-far")
	h.must(t, "set-option", "-pu", "-t", ps[0], "@tw-glance-mid")
	eventually(t, "the glance gone once unset", func() bool {
		s.sync()
		_, _, a := s.find("jobs ◐2")
		_, _, b := s.find("deploy-staging")
		return !a && !b
	})
}
