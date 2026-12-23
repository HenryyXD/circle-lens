package lens

import (
	"math"
	"testing"
)

func TestGlassStaysOnThePointersMonitor(t *testing.T) {
	for _, test := range []struct{ pointer, want float64 }{
		{960.5, 960.5}, // on the pointer
		{500, 500},     // just touching the edge
		{0.5, 500},     // at the edge, the glass stops
		{1919.5, 1420},
	} {
		if got := GlassCentre(test.pointer, 500, 0, 1920); got != test.want {
			t.Errorf("pointer at %v: the glass is centred on %v, want %v", test.pointer, got, test.want)
		}
	}
	if got := GlassCentre(-1000, 500, -1920, 0); got != -1000 {
		t.Errorf("on a monitor left of the main one: centred on %v, want -1000", got)
	}
	if got := GlassCentre(-1, 500, -1920, 0); got != -500 {
		t.Errorf("at the right edge of a monitor left of the main one: centred on %v, want -500", got)
	}
	if got := GlassCentre(10, 1000, 0, 1920); got != 960 {
		t.Errorf("a glass wider than the monitor: centred on %v, want its middle, 960", got)
	}
}

// Whatever is in the corner of the screen can be brought into the glass.
func TestPointerInACornerIsInsideTheGlass(t *testing.T) {
	x, y := GlassPlace(0.5, 0.5, 200, 0, 0, 0, 0, 1920, 1080)
	if distance := math.Hypot(x-0.5, y-0.5); distance > 176 {
		t.Errorf("a circle of radius 200 leaves the corner %v from its centre", distance)
	}
	x, y = GlassPlace(1919.5, 1079.5, 24, 600, 150, 0, 0, 1920, 1080)
	if cornerX, cornerY := 1919.5-x-600, 1079.5-y-150; math.Hypot(cornerX, cornerY) > 21.1 {
		t.Errorf("a strip leaves the corner outside its rounded one: %v, %v", cornerX, cornerY)
	}
	// At one edge only, and where the corner isn't in the way, it stops at the edge.
	if x, y = GlassPlace(0.5, 500, 200, 0, 0, 0, 0, 1920, 1080); x != 200 || y != 500 {
		t.Errorf("at the left edge the circle is on %v, %v", x, y)
	}
	if x, y = GlassPlace(150, 150, 200, 0, 0, 0, 0, 1920, 1080); x != 200 || y != 200 {
		t.Errorf("near the corner the circle is on %v, %v", x, y)
	}
}
