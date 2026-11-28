package canvas

// The levels of detail, as the tests name them. The product reads t.far and t.near
// directly (zoom.go, tileLayout); nothing outside the tests asks for a Level.

// Levels of detail (card.go has the overview). The level follows from the size a
// card is drawn at, never from a setting: zoom out far enough and a card becomes
// its name and mark, zoom in and it shows its panes.
type Level uint8

const (
	// LevelFar is a status rectangle: the window's name on a dark title row, the
	// top state mark at its right end, and the body in the status colour. See
	// cacheRect (render.go). It costs one fill and a label.
	LevelFar Level = iota
	// LevelMid is the card frame with the window's panes inside it as boxes in
	// proportion to the real layout. drawPanes (below) draws it.
	LevelMid
	// LevelNear is a card large enough for the live near view (live.go). With the
	// option off it draws exactly as mid, scaled to the larger card; with it on,
	// each box shows its pane's screen under one head line. A card is near when its
	// displayed content reaches minNearW x minNearH (zoom.go).
	LevelNear
)

// level is how much of the card to draw. The cutoff is tileLayout's (zoom.go): a
// card shown below minMidW x minMidH, while zoomed out, is far.
func (t *Tile) level() Level {
	switch {
	case t.far:
		return LevelFar
	case t.near:
		return LevelNear
	}
	return LevelMid
}
