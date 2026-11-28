package canvas

// displayName is a card's whole title as one string: marks, ID, name, tail. The map
// draws the three parts separately (titleParts); tests read the sum.
func (t *Tile) displayName() string {
	lead, name, tail := t.titleParts()
	return lead + name + tail
}
