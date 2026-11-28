package canvas

import (
	"strings"
	"testing"
)

// paneRow is a pane row made by field name: the rest are empty, the window and
// pane IDs are @1 and %1 unless given. The test builds it from fieldFormats' own
// indexes, so it stays right when a field moves.
func paneRow(set map[field]string) string {
	f := make([]string, windowFields)
	f[fWindowID], f[fPaneID], f[fLayout], f[fActivity], f[fWindowIndex] = "@1", "%1", "", "0", "0"
	f[windowFields-1] = sentinel
	for k, v := range set {
		f[k] = v
	}
	return strings.Join(f, "\t")
}

// Every field has a tmux format, the format has one field per name and a sentinel
// ends the row.
func TestEveryPaneFieldHasAFormat(t *testing.T) {
	seen := map[string]field{}
	for i, f := range fieldFormats {
		if f == "" {
			t.Errorf("field %d has no format", i)
		}
		if prev, dup := seen[f]; dup {
			t.Errorf("fields %d and %d share the format %q", prev, i, f)
		}
		seen[f] = field(i)
	}
	if got := strings.Count(windowFormat, "\t") + 1; got != windowFields {
		t.Errorf("windowFormat has %d fields, windowFields says %d", got, windowFields)
	}
	if !strings.HasSuffix(windowFormat, "\t"+sentinel) {
		t.Errorf("windowFormat does not end in the sentinel: %q", windowFormat[max(0, len(windowFormat)-20):])
	}
}

// parseWindows reads each field by its name: a row made by name reads back as made,
// whatever order the table lists the fields in.
func TestParseWindowsReadsFieldsByName(t *testing.T) {
	row := paneRow(map[field]string{
		fWindowID: "@7", fBell: "1", fActivity: "1234", fStatus: "work", fStatusText: "running tests",
		fWindowIndex: "3", fWindowActive: "1", fWindowLast: "1", fWindowName: "tw workers",
		fPaneID: "%9", fPaneActive: "1", fCommand: "claude", fTitle: "✳ Claude Code", fPath: "/work/tw",
		fZoomed: "1", fOrigin: "@2", fNote: "a note", fStatusAt: "1700000000", fPlace: "right-of:@1", fMeters: "5h:4:76", fParent: "@5", fGlanceFar: ":loom;busy:◐ 2", fGlanceMid: "ok:● selection-set",
	})
	ws := parseWindows(row)
	if len(ws) != 1 {
		t.Fatalf("%d windows from one row", len(ws))
	}
	w := ws[0]
	if w.ID != "@7" || w.Name != "tw workers" || w.Index != 3 || !w.Active || !w.Last || !w.Zoomed || w.Origin != "@2" || w.Parent != "@5" || w.Place != "right-of:@1" {
		t.Errorf("window fields: %+v", w)
	}
	if !w.BellFlag || w.Output != 1234 || w.Hook != KindWork || w.HookText != "running tests" || w.Note != "a note" || w.HookAt.Unix() != 1700000000 {
		t.Errorf("status fields: %+v", w.Signals)
	}
	if len(w.Panes) != 1 {
		t.Fatalf("%d panes", len(w.Panes))
	}
	p := w.Panes[0]
	if p.ID != "%9" || !p.Active || p.Command != "claude" || p.Title != "✳ Claude Code" || p.Path != "/work/tw" || p.Meters != "5h:4:76" || p.GlanceFar != ":loom;busy:◐ 2" || p.GlanceMid != "ok:● selection-set" || p.Glance == nil || len(p.Glance.far) != 2 || len(p.Glance.mid) != 1 {
		t.Errorf("pane fields: %+v", p)
	}
	// A row with the wrong number of fields is skipped, not misread.
	if got := parseWindows(row + "\textra"); len(got) != 0 {
		t.Errorf("a row with an extra field read as %d windows", len(got))
	}
	if got := parseWindows(strings.TrimSuffix(row, "\t"+sentinel)); len(got) != 0 {
		t.Errorf("a row with no sentinel read as %d windows", len(got))
	}
}
