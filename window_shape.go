package main

// ShapeRect describes one visible rounded surface of the launcher window
// (in CSS / GTK logical pixels). Everything outside these rects is cut out
// of the native window so the compositor neither draws nor blurs it.
type ShapeRect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
	R float64 `json:"r"`
}

// SetWindowShape is exposed to the frontend. Passing an empty list resets the shape.
func (a *App) SetWindowShape(rects []ShapeRect) {
	if a.splashMode {
		return
	}
	applyWindowShape(rects)
}
