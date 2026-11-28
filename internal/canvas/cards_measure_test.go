package canvas

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// CPU and memory of the real map (serve process and the tmux commands it spawns)
// with seven, fifteen and twenty cards: idle, panning, zooming, and away in plain
// tmux. Not part of the suite: set TW_MEASURE_CARDS=1, and build without -race (the
// map runs as this test binary, so -race would measure the race detector).
//
//	TW_MEASURE_CARDS=1 TW_MEASURE_SECONDS=30 go test -count=1 -run TestMeasureCardCPU -v ./internal/canvas
//
// The serve process runs under /usr/bin/time -l, which reports its user and system
// CPU including every tmux process it waited for. Each figure is the run's total
// minus a run that quit as soon as the map was up (start-up and exit cost), so it is
// the cost of the seconds in between. tmux's own server CPU comes from ps.
// TW_MEASURE_LIVE=1 turns the live near view on first; TW_MEASURE_ONLY=15 (or 7,15)
// runs only those sizes. Memory is the map's peak resident set from time -l (bytes on
// macOS; Linux's GNU time reports differently and isn't parsed) and the tmux server's
// resident set from ps at the end of the run.
func TestMeasureCardCPU(t *testing.T) {
	if os.Getenv("TW_MEASURE_CARDS") != "1" {
		t.Skip("set TW_MEASURE_CARDS=1 to measure")
	}
	seconds := 30
	if v, err := strconv.Atoi(os.Getenv("TW_MEASURE_SECONDS")); err == nil && v > 0 {
		seconds = v
	}
	// Seven is Bob's window count on a quiet evening, fifteen his count in a
	// coordinated run, twenty the headroom (map-cost, 2026-11-25).
	sizes := []int{7, 15, 20}
	if v := os.Getenv("TW_MEASURE_ONLY"); v != "" {
		sizes = nil // TW_MEASURE_ONLY=10 measures just ten cards, 7,15 those two
		for _, f := range strings.Split(v, ",") {
			if n, err := strconv.Atoi(f); err == nil && n > 0 {
				sizes = append(sizes, n)
			}
		}
	}
	for _, n := range sizes {
		base := measureRun(t, n, "none", 0)
		idle := measureRun(t, n, "idle", seconds)
		pan := measureRun(t, n, "pan", seconds)
		zoom := measureRun(t, n, "zoom", seconds)
		away := measureRun(t, n, "away", seconds)
		s := float64(seconds)
		t.Logf("%2d cards over %ds, CPU as %% of one core; memory as the map's peak RSS and the tmux server's RSS at the end:", n, seconds)
		for _, r := range []struct {
			name string
			run  cpuRun
			note string
		}{{"idle", idle, ""}, {"pan", pan, ""}, {"zoom", zoom, ""}, {"away", away, "  (client in plain tmux, map running)"}} {
			t.Logf("    %-5s map %.2f%%  tmux server %.2f%%  map peak %.1f MB  tmux server %.1f MB%s", r.name,
				100*(r.run.map_-base.map_)/s, 100*(r.run.server-base.server)/s, r.run.mapPeakMB, r.run.serverMB, r.note)
		}
	}
}

// TW_MEASURE_FILL=1 measures what one Filled card costs (fill-fit-focus, 2026-11-26):
// the map idle on the free map, then with a quiet window filled and with a busy
// one (ten lines a second) filled, the live near toggle off throughout, so the
// difference is the one live card's captures and redraws:
//
//	TW_MEASURE_FILL=1 TW_MEASURE_SECONDS=60 go test -count=1 -run TestMeasureFillCPU -v ./internal/canvas
func TestMeasureFillCPU(t *testing.T) {
	if os.Getenv("TW_MEASURE_FILL") != "1" {
		t.Skip("set TW_MEASURE_FILL=1 to measure")
	}
	seconds := 30
	if v, err := strconv.Atoi(os.Getenv("TW_MEASURE_SECONDS")); err == nil && v > 0 {
		seconds = v
	}
	s := float64(seconds)
	for _, n := range []int{7, 15} {
		base := measureRun(t, n, "none", 0)
		idle := measureRun(t, n, "idle", seconds)
		quiet := measureRun(t, n, "fillquiet", seconds)
		busy := measureRun(t, n, "fillbusy", seconds)
		t.Logf("%2d cards over %ds, CPU as %% of one core (the map, and the tmux server):", n, seconds)
		for _, r := range []struct {
			name string
			run  cpuRun
		}{{"free map, idle", idle}, {"Fill, quiet window", quiet}, {"Fill, busy window", busy}} {
			t.Logf("    %-20s map %.2f%%  tmux server %.2f%%  map peak %.1f MB", r.name,
				100*(r.run.map_-base.map_)/s, 100*(r.run.server-base.server)/s, r.run.mapPeakMB)
		}
	}
}

// cpuRun is one measured run: CPU seconds of the map (user+sys, including the
// tmux commands it spawned) and of the tmux server, the map's peak resident
// memory (from /usr/bin/time -l) and the tmux server's at the end, in MB.
type cpuRun struct{ map_, server, mapPeakMB, serverMB float64 }

// measureAgents turns a measurement into the agent-detectors one: the first n
// windows after the first run a fake "claude" that redraws a working screen every second (as a
// real agent's spinner does), detect switches the detectors on from the menu, and
// fit zooms the map to fit every card (cards at mid, none near) before measuring.
var measureAgents struct {
	n           int
	detect, fit bool
}

// TW_MEASURE_AGENTS=1 measures ten cards that all run an agent, with the detectors
// off and on, in the fitted view (every card mid) and the default one (some near,
// some off screen), idle and panning:
//
//	TW_MEASURE_AGENTS=1 TW_MEASURE_SECONDS=20 go test -count=1 -run TestMeasureAgentCPU -v ./internal/canvas
func TestMeasureAgentCPU(t *testing.T) {
	if os.Getenv("TW_MEASURE_AGENTS") != "1" {
		t.Skip("set TW_MEASURE_AGENTS=1 to measure")
	}
	seconds := 30
	if v, err := strconv.Atoi(os.Getenv("TW_MEASURE_SECONDS")); err == nil && v > 0 {
		seconds = v
	}
	defer func() { measureAgents.n, measureAgents.detect, measureAgents.fit = 0, false, false }()
	const cards = 11 // ten agent windows and the harness's own first window
	s := float64(seconds)
	measureAgents.n = 10
	views := []string{"default", "fit"}
	if v := os.Getenv("TW_MEASURE_VIEWS"); v != "" {
		views = strings.Split(v, ",")
	}
	for _, view := range views {
		measureAgents.fit = view == "fit"
		measureAgents.detect = false
		base := measureRun(t, cards, "none", 0)
		for _, detect := range []bool{false, true} {
			measureAgents.detect = detect
			idle := measureRun(t, cards, "idle", seconds)
			pan := measureRun(t, cards, "pan", seconds)
			t.Logf("%d windows, ten of them agents, %s view, detectors %v, over %ds, %% of one core: idle map %.2f tmux %.2f   pan map %.2f tmux %.2f",
				cards, view, detect, seconds, 100*(idle.map_-base.map_)/s, 100*(idle.server-base.server)/s, 100*(pan.map_-base.map_)/s, 100*(pan.server-base.server)/s)
		}
	}
}

// tickingAgentSource draws a recorded working screen and redraws it once a second
// with a running seconds count, as a busy agent does.
const tickingAgentSource = `package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

func main() {
	b, _ := os.ReadFile(os.Args[1])
	re := regexp.MustCompile(` + "`\\([0-9]+s`" + `)
	for n := 1; ; n++ {
		s := re.ReplaceAllString(strings.TrimRight(string(b), "\n"), fmt.Sprintf("(%ds", n))
		fmt.Print("\x1b[H" + strings.ReplaceAll(s, "\n", "\x1b[K\r\n") + "\x1b[K")
		time.Sleep(time.Second)
	}
}
`

// measureRows is the terminal height for the measurement: TW_MEASURE_ROWS, or with
// TW_MEASURE_TALL=1 enough rows for every card to be on screen at 100% (110 for ten
// cards, 190 for twenty), so all of them are near and none is skipped as off-screen.
func measureRows(cards int) uint16 {
	if v, err := strconv.Atoi(os.Getenv("TW_MEASURE_ROWS")); err == nil && v > 0 {
		return uint16(v)
	}
	if os.Getenv("TW_MEASURE_TALL") == "1" {
		return uint16(30 + 8*cards) // three cards a row, each 16 rows and an 8-row gap
	}
	return 53
}

var (
	timeLine = regexp.MustCompile(`([0-9.]+)\s+real\s+([0-9.]+)\s+user\s+([0-9.]+)\s+sys`)
	peakLine = regexp.MustCompile(`([0-9]+)\s+maximum resident set size`)
)

func measureRun(t *testing.T, cards int, mode string, seconds int) cpuRun {
	t.Helper()
	h := newHarnessRows(t, measureRows(cards))
	for i := len(h.windows); i < cards; i++ {
		cmd := "sleep 10000"
		if i%3 == 0 {
			cmd = "while :; do printf '\\033[3" + fmt.Sprint(i%7) + "mstreaming line\\033[0m\\n'; sleep .1; done"
		}
		w := h.must(t, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", h.c.Session, "-n", fmt.Sprintf("card-%d", i), cmd)
		if i%2 == 0 {
			h.must(t, "split-window", "-d", "-h", "-t", h.c.Session+":"+w, "cat")
		}
		h.windows = append(h.windows, w)
	}
	if measureAgents.n > 0 {
		bin := filepath.Join(h.scratch, "bin")
		os.MkdirAll(bin, 0o700)
		os.WriteFile(filepath.Join(bin, "main.go"), []byte(tickingAgentSource), 0o600)
		if out, err := func() ([]byte, error) {
			c := exec.Command("go", "build", "-o", filepath.Join(bin, "claude"), filepath.Join(bin, "main.go"))
			c.Dir = bin
			return c.CombinedOutput()
		}(); err != nil {
			t.Fatalf("building the fake agent: %v\n%s", err, out)
		}
		fx := agentFixtureNamed(t, "claude-working")
		os.WriteFile(filepath.Join(bin, "working.txt"), []byte(strings.Join(fx.lines, "\n")), 0o600)
		for i := 1; i <= measureAgents.n && i < len(h.windows); i++ { // window 0 is the harness's own input sink
			h.must(t, "respawn-pane", "-k", "-t", h.c.Session+":"+h.windows[i]+".0", "exec "+quote(filepath.Join(bin, "claude"))+" "+quote(filepath.Join(bin, "working.txt")))
		}
	}
	// Every source window keeps the size it was made at (187x53) whatever the client's
	// height, so the cards keep their shape on a tall terminal.
	for _, w := range h.windows {
		h.must(t, "set-window-option", "-t", h.c.Session+":"+w, "window-size", "manual")
		h.must(t, "resize-window", "-t", h.c.Session+":"+w, "-x", "187", "-y", "53")
	}
	// A helper that reports the serve process's resource use when it exits.
	report := h.scratch + "/rusage"
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	timed := h.scratch + "/helper-timed"
	// TW_MEASURE_SHIM=1 puts a tmux in front of the map's PATH that logs each
	// invocation's arguments, to count processes. It costs CPU of its own, so the
	// CPU figures come from runs without it.
	shimPath, shimLog := "", h.scratch+"/tmux-calls.log"
	if os.Getenv("TW_MEASURE_SHIM") == "1" {
		real, err := exec.LookPath("tmux")
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(h.scratch+"/shim", 0700)
		shim := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + quote(shimLog) + "\nexec " + quote(real) + " \"$@\"\n"
		if err := os.WriteFile(h.scratch+"/shim/tmux", []byte(shim), 0700); err != nil {
			t.Fatal(err)
		}
		shimPath = "export PATH=" + quote(h.scratch+"/shim") + ":$PATH\n"
	}
	// TW_MEASURE_PROFILE=<dir> writes the map process's CPU profile for each run.
	profile := ""
	if dir := os.Getenv("TW_MEASURE_PROFILE"); dir != "" {
		profile = "export TW_MAP_CPUPROFILE=" + quote(fmt.Sprintf("%s/%s-%d-detect%v-fit%v.prof", dir, mode, cards, measureAgents.detect, measureAgents.fit)) + "\n"
	}
	script := "#!/bin/sh\ntrap '' HUP\n" + shimPath + "unset NO_COLOR CLICOLOR\nexport CLICOLOR_FORCE=1\nexport TW_MAP_HELPER=1\n" + profile + "exec /usr/bin/time -l -o " + quote(report) + " " + quote(exe) + " -test.run=^TestMapHelper$ -- \"$@\" 2>>" + quote(h.scratch+"/keys.log") + "\n"
	if err := os.WriteFile(timed, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	h.helper = timed
	h.launch(t)
	time.Sleep(2 * time.Second) // let first reconcile, git reads and drawing settle
	if os.Getenv("TW_MEASURE_LIVE") == "1" {
		// The live near view on (menu toggle), so the measured seconds are its steady
		// state. The base run (mode "none") does the same, so the toggle's own cost is
		// subtracted with the rest of the start-up.
		h.paletteChoose(t, h.newScreen(), "Live near view")
		time.Sleep(2 * time.Second)
	}
	if mode == "fillbusy" || mode == "fillquiet" {
		// Fill one card (Space) with the live near toggle off: window 1 (varied-1) prints
		// ten lines a second and window 3 (varied-3) sits quiet, by the harness's own
		// fixture (canvas_test.go; the map's host window comes after them, so the digits
		// are the windows' tmux indexes). The titles logged below say which card filled.
		key := "1"
		if mode == "fillquiet" {
			key = "3"
		}
		h.terminal.Write([]byte(key))
		time.Sleep(300 * time.Millisecond)
		h.terminal.Write([]byte(" "))
		time.Sleep(4 * time.Second) // the first captures and redraws
		// Say which cards show, so a wrong digit cannot pass for a measurement: a filled
		// card is the only title left on screen.
		scr := h.newScreen()
		scr.sync()
		var shown []string
		for _, w := range h.windows {
			if _, _, ok := scr.findTitle(w); ok {
				shown = append(shown, w)
			}
		}
		t.Logf("    %s: card titles on screen after Space: %v; windows (index id name): %q", mode, shown,
			h.must(t, "list-windows", "-t", h.c.Session, "-F", "#{window_index}:#{window_id}:#{window_name}"))
	}
	if mode != "none" && measureAgents.n > 0 {
		scr := h.newScreen()
		if measureAgents.fit {
			x, y, ok := scr.findBar("Fit")
			if !ok {
				t.Fatal("no Fit control")
			}
			h.click(x, y)
		}
		if measureAgents.detect {
			h.paletteChoose(t, scr, "Agent detectors")
		}
		time.Sleep(4 * time.Second) // the first batches and redraws
	}
	serverCPU := func() float64 {
		out, _ := exec.Command("ps", "-o", "cputime=", "-p", h.c.ServerPID).Output()
		return parseCPUTime(strings.TrimSpace(string(out)))
	}
	serverMB := func() float64 { // ps reports rss in KiB on macOS and Linux
		out, _ := exec.Command("ps", "-o", "rss=", "-p", h.c.ServerPID).Output()
		kb, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
		return kb / 1024
	}
	before := serverCPU()
	calls := func() (all, captures int) {
		data, _ := os.ReadFile(shimLog)
		for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if l == "" {
				continue
			}
			all++
			if strings.Contains(l, "capture-pane") {
				captures++
			}
		}
		return
	}
	allBefore, capBefore := calls()
	report1 := func() { // the counts of the measured seconds only, not the start-up or the trip back
		if shimPath != "" && mode != "none" {
			all, caps := calls()
			t.Logf("    %d cards %s: %.2f tmux processes/s, of them %.2f capture batches/s", cards, mode, float64(all-allBefore)/float64(seconds), float64(caps-capBefore)/float64(seconds))
		}
	}
	end := time.Now().Add(time.Duration(seconds) * time.Second)
	switch mode {
	case "idle", "fillbusy", "fillquiet":
		time.Sleep(time.Duration(seconds) * time.Second)
	case "away":
		h.must(t, "switch-client", "-c", h.c.Client, "-t", h.c.Session+":"+h.windows[0])
		time.Sleep(time.Duration(seconds) * time.Second)
		run := cpuRun{server: serverCPU() - before, serverMB: serverMB()}
		report1()
		if e := Launch(h.c, h.state, h.helper); e != nil {
			t.Fatal(e)
		}
		eventually(t, "back on the map", func() bool { cur, e := h.c.Validate(); return e == nil && cur == h.host() })
		h.quit()
		h.eventuallyDiagnosed(t, "exit", func() bool { return h.host() == "" })
		return finishRun(t, report, run)
	case "zoom":
		// Wheel notches about the middle of the map, in and out by turns: about
		// twelve a second, so most pass the 80 ms damping and climb a rung, and the
		// cards cross far, mid and near both ways.
		for dir := 0; time.Now().Before(end); dir ^= 1 {
			for i := 0; i < 6 && time.Now().Before(end); i++ {
				h.sgr(64+dir, 93, 30, false)
				time.Sleep(85 * time.Millisecond)
			}
		}
	case "pan":
		// A drag of the canvas back and forth, about 40 motion events a second.
		x := 100
		h.sgr(0, x, 50, false)
		for dir := 1; time.Now().Before(end); dir = -dir {
			for i := 0; i < 20 && time.Now().Before(end); i++ {
				x += dir * 2
				h.sgr(32, x, 50, false)
				time.Sleep(25 * time.Millisecond)
			}
		}
		h.sgr(0, x, 50, true)
	}
	run := cpuRun{server: serverCPU() - before, serverMB: serverMB()}
	report1()
	h.quit()
	h.eventuallyDiagnosed(t, "exit", func() bool { return h.host() == "" })
	return finishRun(t, report, run)
}

func finishRun(t *testing.T, report string, run cpuRun) cpuRun {
	t.Helper()
	var data []byte
	eventually(t, "rusage report", func() bool {
		data, _ = os.ReadFile(report)
		return timeLine.Match(data)
	})
	m := timeLine.FindSubmatch(data)
	user, _ := strconv.ParseFloat(string(m[2]), 64)
	sys, _ := strconv.ParseFloat(string(m[3]), 64)
	run.map_ = user + sys
	if m := peakLine.FindSubmatch(data); m != nil { // bytes on macOS's time -l
		b, _ := strconv.ParseFloat(string(m[1]), 64)
		run.mapPeakMB = b / (1024 * 1024)
	}
	return run
}

// parseCPUTime reads ps's cputime: [[hh:]mm:]ss.cc
func parseCPUTime(s string) float64 {
	total := 0.0
	for _, part := range strings.Split(s, ":") {
		v, _ := strconv.ParseFloat(part, 64)
		total = total*60 + v
	}
	return total
}
