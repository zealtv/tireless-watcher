package canvas

import (
	"reflect"
	"strings"
	"testing"
)

// The strings below came from tmux 3.7b on a private socket, 2026-11-22.
func TestParseWindowLayout(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     WindowLayout
	}{
		{"one pane", "b25f,120x40,0,0,5", WindowLayout{120, 40, []PaneRect{{"%5", 0, 0, 120, 40, false}}}},
		{"two side by side", "c0e2,120x40,0,0{60x40,0,0,0,59x40,61,0,1}", WindowLayout{120, 40, []PaneRect{{"%0", 0, 0, 60, 40, false}, {"%1", 61, 0, 59, 40, false}}}},
		{"two stacked", "3ab2,120x40,0,0[120x20,0,0,3,120x19,0,21,4]", WindowLayout{120, 40, []PaneRect{{"%3", 0, 0, 120, 20, false}, {"%4", 0, 21, 120, 19, false}}}},
		{"nested", "95e4,120x40,0,0{60x40,0,0,0,59x40,61,0[59x20,61,0,1,59x19,61,21,2]}", WindowLayout{120, 40, []PaneRect{{"%0", 0, 0, 60, 40, false}, {"%1", 61, 0, 59, 20, false}, {"%2", 61, 21, 59, 19, false}}}},
		{"four corners", "ffff,101x32,0,0[101x16,0,0{50x16,0,0,0,50x16,51,0,1},101x15,0,17{50x15,0,17,2,50x15,51,17,3}]", WindowLayout{101, 32, []PaneRect{{"%0", 0, 0, 50, 16, false}, {"%1", 51, 0, 50, 16, false}, {"%2", 0, 17, 50, 15, false}, {"%3", 51, 17, 50, 15, false}}}},
		{"floating pane, from tmux 3.7b new-pane", "1a74,120x40,0,0{60x40,0,0,0,59x40,61,0,1,30x10,4,2,2}<30x10,4,2,2>", WindowLayout{120, 40, []PaneRect{{"%0", 0, 0, 60, 40, false}, {"%1", 61, 0, 59, 40, false}, {"%2", 4, 2, 30, 10, true}}}},
		{"floating pane the tiled list lacks", "1a74,120x40,0,0,0<30x10,4,2,2>", WindowLayout{120, 40, []PaneRect{{"%0", 0, 0, 120, 40, false}, {"%2", 4, 2, 30, 10, true}}}},
		{"two floats", "1a74,120x40,0,0,0<30x10,4,2,2,20x5,50,9,3>", WindowLayout{120, 40, []PaneRect{{"%0", 0, 0, 120, 40, false}, {"%2", 4, 2, 30, 10, true}, {"%3", 50, 9, 20, 5, true}}}},
		{"wide pane number", "ABCD,10x4,0,0,123456", WindowLayout{10, 4, []PaneRect{{"%123456", 0, 0, 10, 4, false}}}},
	} {
		got, err := parseWindowLayout(tc.in)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestParseWindowLayoutRejects(t *testing.T) {
	deep := "abcd," + strings.Repeat("1x1,0,0{", maxLayoutDepth+2) + "1x1,0,0,1" + strings.Repeat("}", maxLayoutDepth+2)
	for _, in := range []string{
		"", "garbage", "95e4", "95e4,", "xyz1,120x40,0,0,5", "95e,120x40,0,0,5", // checksum
		"95e4,120x40,0,0", "95e4,120x40,0", "95e4,120x,0,0,1", "95e4,-1x4,0,0,1", // truncated and negative cells
		"95e4,120x40,0,0{60x40,0,0,0", "95e4,120x40,0,0{60x40,0,0,0]", "95e4,120x40,0,0{}", // unbalanced and empty lists
		"95e4,120x40,0,0,5 extra", "95e4,120x40,0,0,5,", "95e4,0x0,0,0,5", // trailing text and empty window
		"95e4,9999999x4,0,0,1", deep,
		"1a74,120x40,0,0,0<30x10,4,2,2", "1a74,120x40,0,0,0<>", "1a74,120x40,0,0,0<30x10,4,2,2>x", // float trailers that do not close or hold nothing
	} {
		if got, err := parseWindowLayout(in); err == nil {
			t.Errorf("accepted %q as %+v", in, got)
		}
	}
}

// Whatever tmux writes must parse: compare every pane against the live server.
func TestParseWindowLayoutAgainstTmux(t *testing.T) {
	h := newCardServer(t)
	defer h.close()
	h.run(t, "split-window", "-d", "-h", "-t", "s:0")
	h.run(t, "split-window", "-d", "-v", "-t", "s:0.1")
	h.run(t, "split-window", "-d", "-v", "-t", "s:0.0")
	h.run(t, "new-window", "-d", "-t", "s:")
	h.run(t, "split-window", "-d", "-v", "-t", "s:1")
	rows := h.run(t, "list-panes", "-s", "-t", "s", "-F", "#{window_id}\t#{window_layout}\t#{pane_id}\t#{pane_left}\t#{pane_top}\t#{pane_width}\t#{pane_height}")
	got := map[string]PaneRect{}
	layouts := map[string]WindowLayout{}
	for _, row := range strings.Split(rows, "\n") {
		f := strings.Split(row, "\t")
		if _, ok := layouts[f[0]]; !ok {
			l, err := parseWindowLayout(f[1])
			if err != nil {
				t.Fatalf("tmux wrote %q: %v", f[1], err)
			}
			layouts[f[0]] = l
			for _, p := range l.Panes {
				got[p.ID] = p
			}
		}
	}
	for _, row := range strings.Split(rows, "\n") {
		f := strings.Split(row, "\t")
		var want PaneRect
		want.ID = f[2]
		for i, dst := range []*int{&want.X, &want.Y, &want.Width, &want.Height} {
			*dst = atoi(f[3+i])
		}
		if got[f[2]] != want {
			t.Errorf("pane %s: parsed %+v, tmux says %+v", f[2], got[f[2]], want)
		}
	}
	if len(got) != 6 {
		t.Errorf("parsed %d panes, want 6", len(got))
	}
}
