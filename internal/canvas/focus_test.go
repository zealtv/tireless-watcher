package canvas

import (
	"fmt"
	"testing"
	"time"
)

func TestNativeEntryActionsPreserveCameraAndGeometry(t *testing.T) {
	for _, action := range []string{"title", "body", "focus"} {
		t.Run(action, func(t *testing.T) {
			m, now := mouseModel()
			target := m.Tiles[0]
			m.Viewport = Viewport{Zoom: 1.5, Position: FPoint{2.5, -1.5}}
			m.relayout()
			camera, geometry := m.Viewport, target.Layout.Geometry
			var entered *Tile
			m.onEnter = func(tile *Tile) { entered = tile }
			switch action {
			case "title", "body":
				x, y := target.at.X+3, target.at.Y+2
				if action == "body" {
					y += 2
				}
				press(m, x, y)
				release(m, x, y)
				if entered != nil {
					t.Fatal("single click entered tmux")
				}
				later(now, 100*time.Millisecond)
				press(m, x, y)
				release(m, x, y)
			case "focus":
				m.selectAndRaise(target)
				m.compose()
				clickTool(m, zoneOf(t, m, "focus"), 0)
			}
			if entered != target || m.selected() != target || m.pal.open {
				t.Fatalf("entry: entered %v selected %v palette %v", tid(entered), tid(m.selected()), m.pal.open)
			}
			if m.Viewport != camera || target.Layout.Geometry != geometry {
				t.Fatalf("entry changed map: camera %v geometry %v", m.Viewport, target.Layout.Geometry)
			}
		})
	}
}

func TestNativeFocusDisabledWithoutSelection(t *testing.T) {
	m, _ := mouseModel()
	for _, z := range m.bar {
		if z.key == "focus" {
			t.Fatal("Focus clickable without selection")
		}
	}
	m.onEnter = func(*Tile) { t.Fatal("entered without selection") }
	m.barAction("focus")
	for _, z := range m.bar {
		if z.key == "map" || z.key == "focus-title" {
			t.Fatalf("retired mode control %q", z.key)
		}
	}
}

func TestBodyDragOrLostReleaseNeverEntersTmux(t *testing.T) {
	for _, lost := range []bool{false, true} {
		m, now := mouseModel()
		m.onEnter = func(*Tile) { t.Fatal("drag or lost release entered tmux") }
		press(m, 5, 5)
		release(m, 5, 5)
		later(now, 100*time.Millisecond)
		press(m, 5, 5)
		if lost {
			m.endDrag()
		} else {
			motion(m, 12, 5)
			motion(m, 5, 5)
			release(m, 5, 5)
		}
		later(now, 100*time.Millisecond)
		press(m, 5, 5)
		release(m, 5, 5)
	}
}

// A click selects the card and draws it before tmux hears of it. If the context
// behind the map is broken (no usable server or client), the queued select-window
// fails and the map's follow-up read stops it: the failure is not lost, and it never
// happens inside the click.
func TestSelectionFailureSurfacesThroughTheFollowUpRead(t *testing.T) {
	for _, y := range []int{3, 5} {
		m, _ := mouseModel()
		m.HostSession = "$999" // an owned host with no usable context behind it
		press(m, 5, y)
		release(m, 5, y)
		if m.Err != nil || m.selected() == nil {
			t.Fatalf("the click itself failed or selected nothing: selected %v error %v", tid(m.selected()), m.Err)
		}
		m.Update(selectDone{err: fmt.Errorf("tmux: no server")})
		if m.Err == nil {
			t.Fatal("a broken context went unnoticed after the failed select-window")
		}
	}
}
