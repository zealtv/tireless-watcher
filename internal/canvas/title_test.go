package canvas

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Bob picked "drop the shared prefix" on 2026-11-23 for a card title that does not
// fit: the part of a worker's name after its origin's name tells it apart. What is left
// is a name, so when it still does not fit it takes the middle cut too (glance-legibility
// item 4, 2026-11-27; it ended in "…" before).
func TestShortenNameDropsTheOriginsPrefix(t *testing.T) {
	cases := []struct {
		name, origin string
		room         int
		want         string
	}{
		// The renders Bob chose from on 2026-11-23, in a 20-column title, the first cut now
		// in the middle.
		{"workbench-dev moot-archive-dm-presence", "workbench-dev", 20, "moot-arch…m-presence"},
		{"workbench-dev", "workbench-dev", 20, "workbench-dev"},
		{"my-very-long-standalone-window-name", "", 20, "my-very-l…indow-name"},
		// What fits is drawn whole, whatever its origin.
		{"workbench-dev moot-x", "workbench-dev", 20, "workbench-dev moot-x"},
		// Every separator ends the origin's name, and runs of them go with it.
		{"workbench-dev - moot-archive-dm-presence", "workbench-dev", 20, "moot-arch…m-presence"},
		{"app_worker-a-very-long-worker-name-here", "app", 20, "worker-a-…-name-here"},
		{"repo/feature-branch-with-a-long-name", "repo", 20, "feature-b…-long-name"},
		{"repo:feature-branch-with-a-long-name", "repo", 20, "feature-b…-long-name"},
		// No separator after the origin's name: not a shared prefix, so the middle cut.
		{"workbench-devious-plan-for-the-weekend", "workbench-dev", 20, "workbench…he-weekend"},
		// Only the whole origin name counts; a prefix the two merely share does not.
		{"tw-card-title-keeps-the-difference", "tw-dev", 20, "tw-card-t…difference"},
		// Nothing after the origin and its separator: keep the name rather than blank it.
		{"workbench-dev  ", "workbench-dev", 8, "wor…ev  "},
	}
	for _, c := range cases {
		got := shortenName(c.name, c.origin, c.room)
		if got != c.want {
			t.Errorf("shortenName(%q, %q, %d) = %q, want %q", c.name, c.origin, c.room, got, c.want)
		}
		if w := ansi.StringWidth(got); w > c.room {
			t.Errorf("shortenName(%q, %q, %d) = %q is %d cells wide", c.name, c.origin, c.room, got, w)
		}
	}
}

// Names hold wide characters: widths count cells, and a cut never splits one.
func TestShortenNameCountsCells(t *testing.T) {
	names := []string{
		"日本語のウィンドウ名前がとても長い場合",
		"ab日本語のウィンドウ名前がとても長いcd",
		"origin 日本語のウィンドウ名前がとても長い場合",
	}
	for _, name := range names {
		for room := 1; room <= 24; room++ {
			got := shortenName(name, "origin", room)
			if w := ansi.StringWidth(got); w > room {
				t.Errorf("shortenName(%q, room %d) = %q is %d cells wide", name, room, got, w)
			}
			if strings.ContainsRune(got, '�') {
				t.Errorf("shortenName(%q, room %d) = %q holds a broken character", name, room, got)
			}
		}
	}
	// 20 cells: 9 for the start (four wide characters fill 8; a fifth would not fit),
	// the ellipsis, and the 10 that remain for the end (five wide characters). 19
	// cells are drawn, never 21.
	got := shortenName("日本語のウィンドウ名前がとても長い場合", "", 20)
	if got != "日本語の…も長い場合" || ansi.StringWidth(got) != 19 {
		t.Errorf("wide name in 20 cells = %q (%d cells)", got, ansi.StringWidth(got))
	}
}

// The ID, marks and entering arrow stay whole; only the name is cut, and the
// " · zoomed" tail goes before the name does.
func TestTitleTextCutsTheNameOnly(t *testing.T) {
	w := &Tile{ID: "@12", Name: "workbench-dev moot-archive-dm-presence", origin: "@1", originName: "workbench-dev"}
	if got := w.titleText("", 20); got != "@12 moot-ar…presence" {
		t.Errorf("worker title in 20 = %q", got)
	}
	if got := w.titleText("", 80); got != "@12 workbench-dev moot-archive-dm-presence" {
		t.Errorf("a title that fits changed: %q", got)
	}
	w.Zoomed = true
	if got := w.titleText("", 42); got != "@12 workbench-dev moot-archive-dm-presence" {
		t.Errorf("zoomed tail should drop before the name is cut: %q", got)
	}
	if got := w.titleText("", 51); !strings.HasSuffix(got, " · zoomed") {
		t.Errorf("zoomed tail missing when it fits: %q", got)
	}
	free := &Tile{ID: "@3", Name: "my-very-long-standalone-window-name"}
	if got := free.titleText("", 20); got != "@3 my-very-…dow-name" {
		t.Errorf("standalone title in 20 = %q", got)
	}
}

// A mid card of a worker draws the part of its name that differs from its
// origin's, and follows the origin when that card's name changes.
func TestWorkerCardTitleKeepsTheDifference(t *testing.T) {
	origin, _ := cardFixture()
	origin.Name = "workbench-dev"
	worker := &Tile{ID: "@9", Name: "workbench-dev moot-archive-dm-presence-with-a-very-long-suffix", origin: "@1", Panes: origin.Panes, Win: origin.Win}
	m := cardModel(120, 24, origin, worker)
	text := strings.Join(m.screenText(), "\n")
	if !strings.Contains(text, "@1 workbench-dev") || !strings.Contains(text, "@9 moot-archive-") {
		t.Fatalf("worker card title lacks the part that differs:\n%s", text)
	}
	if strings.Contains(text, "@9 workbench-dev") {
		t.Errorf("worker card still starts with the origin's name:\n%s", text)
	}
	origin.Name = "other"
	text = strings.Join(m.screenText(), "\n")
	if !strings.Contains(text, "@9 workbench-dev moot-") {
		t.Errorf("worker card did not follow its origin's rename:\n%s", text)
	}
}
