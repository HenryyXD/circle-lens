package lens

import (
	"math"
	"testing"
)

func TestGlassShowsTheEdgeBeforeThePointerIsThere(t *testing.T) {
	for _, zoom := range []float64{1.2, 1.5, 2, 4} {
		for _, monitor := range [][2]float64{{0, 2560}, {-1920, 0}} {
			low, high := monitor[0], monitor[1]
			const half = 175
			// Touching an edge, and past it, the screen ends in the glass just where the monitor does.
			for distance := 0.5; distance <= half; distance++ {
				pointer := low + distance
				if shown := GlassFocus(pointer, half, zoom, low, high) - distance/zoom; math.Abs(shown-low) > 1e-6 {
					t.Fatalf("zoom %v, %v from the low edge %v: the glass shows %v there", zoom, distance, low, shown)
				}
				pointer = high - distance
				if shown := GlassFocus(pointer, half, zoom, low, high) + distance/zoom; math.Abs(shown-high) > 1e-6 {
					t.Fatalf("zoom %v, %v from the high edge %v: the glass shows %v there", zoom, distance, high, shown)
				}
			}
		}
	}
}

func TestGlassShowsWhatIsUnderThePointerAwayFromTheEdges(t *testing.T) {
	for _, pointer := range []float64{350, 960, 1570} {
		if got := GlassFocus(pointer, 175, 2, 0, 1920); got != pointer {
			t.Errorf("pointer at %v: the glass shows %v", pointer, got)
		}
	}
	if got := GlassFocus(10, 175, 1, 0, 1920); got != 10 {
		t.Errorf("not enlarged, the glass shows %v, want 10", got)
	}
}

// The picture never jumps or goes backwards as the pointer crosses the monitor, however large the glass.
func TestPictureFollowsThePointerSmoothly(t *testing.T) {
	for _, half := range []float64{50, 300, 700, 1280, 2000} {
		for _, zoom := range []float64{1, 1.5, 4} {
			last := GlassFocus(0, half, zoom, 0, 2560)
			for pointer := 1.0; pointer <= 2560; pointer++ {
				next := GlassFocus(pointer, half, zoom, 0, 2560)
				if step := next - last; step <= 0 || step > 2 {
					t.Fatalf("half %v, zoom %v, pointer at %v: the picture moves by %v", half, zoom, pointer, step)
				}
				last = next
			}
		}
	}
}
