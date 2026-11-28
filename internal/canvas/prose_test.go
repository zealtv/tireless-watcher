package canvas

import (
	"strings"
	"testing"
)

// proseModel is a map of three cards whose tmux seams record every command, so a
// test can see what typed text made tmux do. Returned commands are run in place
// (tmux is the seam; nothing is fed back).
func proseModel() (m *Model, calls *[]string) {
	m, _ = tmenuModel()
	var got []string
	m.tmuxRun = func(args ...string) error { got = append(got, strings.Join(args, "|")); return nil }
	m.tmuxOut = func(args ...string) (string, error) {
		got = append(got, strings.Join(args, "|"))
		if args[0] == "list-windows" {
			return "0\n1\n2", nil
		}
		return "@9", nil
	}
	return m, &got
}

// typeProse types text at the map key by key, as a person (or dictation) at the
// keyboard does, running each command a key returns.
func typeProse(m *Model, text string) {
	for _, r := range text {
		k := string(r)
		switch r {
		case '\n':
			k = "enter"
		case '\t':
			k = "tab"
		}
		if cmd := pressKey(m, k); cmd != nil {
			cmd()
		}
	}
}

func countCalls(calls []string, verb string) (n int) {
	for _, c := range calls {
		if strings.HasPrefix(c, verb+"|") {
			n++
		}
	}
	return n
}

// Text meant for an agent's pane lands on the map's single-letter keys (review H1,
// 2026-11-25): `next year` once ran kill-window (n selects, x asks, y confirms),
// `fix the galaxy` killed another, and `lexcel` + Enter killed too (the second l
// moved the confirmation's cursor onto Kill). Typed key by key at a model with
// cards, none of the review's phrases may kill a window.
func TestTypedProseKillsNoWindow(t *testing.T) {
	for _, phrase := range []string{
		"next year", "fix the galaxy", "lexcel\n", "check the cache", "hello world",
		"next year\n", "fix the galaxy\n",
		// Shell lines typed at the map by mistake, with a Tab for completion: a letter
		// selects a card, x asks, and Tab used to move the cursor to Kill (reviewer
		// M2, 2026-11-26; Bob: "Arrows only").
		"npx\t\n", "ls *.tx\t\n", "linux\t\n", "tmux\t\n",
	} {
		m, calls := proseModel()
		typeProse(m, phrase)
		if n := countCalls(*calls, "kill-window"); n != 0 || len(m.Tiles) != 3 {
			t.Errorf("%q: kill-window ran %d times, %d cards left; commands: %q", phrase, n, len(m.Tiles), *calls)
		}
	}
}

// What the single-key actions do with prose, as of 2026-11-26 (decision 32, "letters look,
// they don't change things"): `c` stays, since it makes a window (nothing is lost, and the
// new card can be closed), so `check the cache` still starts four; `r` and `x` left the key
// table, so `hello world` opens and renames nothing.
func TestTypedProseAndTheKeysThatStay(t *testing.T) {
	m, calls := proseModel()
	typeProse(m, "check the cache")
	if n := countCalls(*calls, "new-window"); n != 4 {
		t.Errorf("`check the cache` ran new-window %d times, want 4 (one per c); commands: %q", n, *calls)
	}
	if countCalls(*calls, "rename-window") != 0 || m.tmenu.open {
		t.Errorf("`check the cache` renamed or opened a popup: %q, %+v", *calls, m.tmenu)
	}

	m, calls = proseModel()
	typeProse(m, "hello world")
	if m.tmenu.open || m.pal.open {
		t.Errorf("`hello world` left a popup %+v or the palette open", m.tmenu)
	}
	if len(*calls) != 0 {
		t.Errorf("`hello world` ran tmux commands before any Enter: %q", *calls)
	}
}

// The confirmation takes no letters and no Tab: only the arrows move its cursor, only
// Enter on Kill confirms, and any other key closes it without acting.
func TestKillConfirmationTakesNoLetters(t *testing.T) {
	for _, key := range []string{"y", "Y", "n", "h", "j", "k", "l", "x", "r", "c", " ", "a", "1", "backspace", "tab", "shift+tab"} {
		m, calls := tmenuModel()
		b := openOn(t, m, "beta")
		pressKey(m, "x")
		if m.tmenu.mode != tmConfirm || m.tmenu.cursor != 1 {
			t.Fatalf("%q: the confirmation did not open on Cancel: %+v", key, m.tmenu)
		}
		cmd := pressKey(m, key)
		if cmd != nil || m.tmenu.open || len(*calls) != 0 || m.tileByID(b.ID) == nil {
			t.Errorf("%q: cmd=%v open=%v calls=%q", key, cmd != nil, m.tmenu.open, *calls)
		}
	}
	// The arrows move between the two buttons; the letters and Tab do not.
	for _, key := range []string{"up", "down", "left", "right"} {
		m, calls := tmenuModel()
		openOn(t, m, "beta")
		pressKey(m, "x")
		if cmd := pressKey(m, key); cmd != nil || !m.tmenu.open || m.tmenu.cursor != 0 || len(*calls) != 0 {
			t.Errorf("%q: cursor=%d open=%v calls=%q", key, m.tmenu.cursor, m.tmenu.open, *calls)
		}
		// Enter on Kill kills; one more press of the same key goes back to Cancel.
		pressKey(m, key)
		if m.tmenu.cursor != 1 {
			t.Errorf("%q twice: cursor=%d, want Cancel", key, m.tmenu.cursor)
		}
	}
}
