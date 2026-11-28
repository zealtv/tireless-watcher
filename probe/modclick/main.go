//go:build probe

// Command modclick is a throwaway probe: which modifiers does a click carry?
//
// It turns on SGR mouse reporting (?1000 ?1002 ?1006), then prints one line for each
// press and release: the button, the modifiers the encoding carries (Shift, Alt/Meta,
// Ctrl), and the cell. Any other bytes it reads print as hex, so a modifier the terminal
// swallows or turns into keys shows up too. q quits and restores the terminal.
//
// Run it in the terminal and tmux you use for the map, in a window of its own:
//
//	go run -tags probe ./probe/modclick            # log to ./.scratch/modclick.log
//	go run -tags probe ./probe/modclick -log FILE  # or log to FILE
//
// It sits behind the probe build tag, so no ordinary build or vet sees it.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
)

const (
	enable  = "\x1b[?1000h\x1b[?1002h\x1b[?1006h"
	disable = "\x1b[?1006l\x1b[?1002l\x1b[?1000l"
)

func main() {
	logPath := flag.String("log", ".scratch/modclick.log", "file the lines are also appended to")
	flag.Parse()

	fd := os.Stdin.Fd()
	old, err := term.MakeRaw(fd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "modclick needs a terminal:", err)
		os.Exit(1)
	}
	var lf *os.File
	if *logPath != "" {
		_ = os.MkdirAll(filepath.Dir(*logPath), 0o755)
		lf, _ = os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	}
	restore := func() {
		os.Stdout.WriteString(disable + "\x1b[?25h")
		term.Restore(fd, old)
	}
	defer restore()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() { <-sig; restore(); os.Exit(0) }()

	say := func(format string, a ...any) {
		line := fmt.Sprintf(format, a...)
		fmt.Print(line + "\r\n")
		if lf != nil {
			fmt.Fprintf(lf, "%s %s\n", time.Now().Format("15:04:05.000"), line)
		}
	}
	os.Stdout.WriteString(enable)
	say("modclick: click on this window. Try plain, Shift, Option/Alt and Ctrl, press and release. q quits.")
	say("TERM=%s TERM_PROGRAM=%s TMUX=%v", os.Getenv("TERM"), os.Getenv("TERM_PROGRAM"), os.Getenv("TMUX") != "")

	r := bufio.NewReader(os.Stdin)
	for {
		b, err := r.ReadByte()
		if err != nil {
			return
		}
		switch {
		case b == 'q':
			return
		case b == 0x1b:
			seq := []byte{b}
			// Read the rest of the sequence: a CSI runs to a final byte 0x40-0x7e.
			for r.Buffered() > 0 || len(seq) == 1 {
				if len(seq) == 1 {
					// Give a lone Esc a moment to be followed by its sequence.
					time.Sleep(15 * time.Millisecond)
					if r.Buffered() == 0 {
						break
					}
				}
				c, err := r.ReadByte()
				if err != nil {
					break
				}
				seq = append(seq, c)
				if len(seq) > 2 && seq[1] == '[' && c >= 0x40 && c <= 0x7e {
					break
				}
				if len(seq) == 2 && seq[1] != '[' && seq[1] != 'O' {
					break // Esc + key: Alt as a prefix
				}
			}
			if m, ok := sgr(string(seq)); ok {
				say("%s", m)
			} else {
				say("other bytes: %q (hex % x)", seq, seq)
			}
		default:
			say("key byte: %q (hex %02x)", b, b)
		}
	}
}

// sgr decodes CSI < b ; x ; y M|m.
func sgr(s string) (string, bool) {
	if !strings.HasPrefix(s, "\x1b[<") || len(s) < 7 {
		return "", false
	}
	final := s[len(s)-1]
	if final != 'M' && final != 'm' {
		return "", false
	}
	f := strings.Split(s[3:len(s)-1], ";")
	if len(f) != 3 {
		return "", false
	}
	b, e1 := strconv.Atoi(f[0])
	x, e2 := strconv.Atoi(f[1])
	y, e3 := strconv.Atoi(f[2])
	if e1 != nil || e2 != nil || e3 != nil {
		return "", false
	}
	var mods []string
	if b&4 != 0 {
		mods = append(mods, "Shift")
	}
	if b&8 != 0 {
		mods = append(mods, "Alt")
	}
	if b&16 != 0 {
		mods = append(mods, "Ctrl")
	}
	m := "none"
	if len(mods) > 0 {
		m = strings.Join(mods, "+")
	}
	var what string
	switch {
	case b&64 != 0:
		what = [...]string{"wheel-up", "wheel-down", "wheel-left", "wheel-right"}[b&3]
	default:
		btn := [...]string{"left", "middle", "right", "none"}[b&3]
		switch {
		case b&32 != 0:
			what = btn + " drag"
		case final == 'm':
			what = btn + " release"
		default:
			what = btn + " press"
		}
	}
	return fmt.Sprintf("%-14s mods=%-14s cell=(%d,%d)  raw=%q code=%d", what, m, x, y, s, b), true
}
