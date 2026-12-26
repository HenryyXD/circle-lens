package lens

import "math"

// GlassFocus is the point of the screen the middle of the glass shows, along one axis of the pointer's
// monitor (from low to high). The glass itself is always centred on the pointer, even where that takes part
// of it past an edge. half is half its size.
//
// Away from the edges it shows what is under the pointer. A glass that kept to that would show an edge only
// once the pointer was on it. So near one the picture runs ahead of the pointer: by the time the glass
// touches the edge, it shows the screen right up to it. From there on the picture stays still, anchored to
// the edge, and the glass moves over it, until at the edge itself it shows what is under the pointer again.
//
// The picture catches up over as much again as the glass's half, so it never jumps. A glass over half as
// long as the monitor hasn't the room for that on both sides: there the anchor starts a quarter of the
// monitor from the edge instead.
func GlassFocus(pointer, half, zoom, low, high float64) float64 {
	anchored := math.Min(half, (high-low)/4)
	ahead := func(distance float64) float64 {
		if distance > anchored {
			distance = math.Max(0, 2*anchored-distance)
		}
		return distance * (1 - 1/math.Max(1, zoom))
	}
	if pointer-low < high-pointer {
		return pointer - ahead(pointer-low)
	}
	return pointer + ahead(high-pointer)
}
