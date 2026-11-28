package canvas

// TileLayout is durable arrangement state. Screen caches, status,
// selection and in-progress gestures belong to Tile and Model, never here.
// Geometry is in world cells; Z controls stacking independently of list order.
type TileLayout struct {
	Geometry Geometry `json:"geometry"`
	Z        uint64   `json:"z"`
	OffMap   bool     `json:"off_map,omitempty"`
}

type Point struct{ X, Y int }
type Size struct{ Width, Height int }
type Geometry struct {
	Position  Point `json:"position"`
	Reference Size  `json:"reference"`
}

// Viewport is the camera: Position is the world point at the canvas's top-left
// corner and Zoom the factor applied to every tile's position and size (zero
// means 1). Neither belongs to a tile; see zoom.go.
type Viewport struct {
	Position FPoint  `json:"position"`
	Zoom     float64 `json:"zoom"`
}

// FPoint preserves fractional world cells while zoomed in.
type FPoint struct{ X, Y float64 }
