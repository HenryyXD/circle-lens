package lens

import "math"

// GlassPlace is where the centre of a glass goes on the pointer's monitor. radius is that of its round corners,
// and straightX and straightY what it has between them (0 for a circle). It is GlassCentre along each axis,
// but in a corner of the monitor a round glass that stopped at both edges would leave the pointer, and so the
// corner, outside it: there it goes on past the edges until the pointer is well inside.
func GlassPlace(x, y, radius, straightX, straightY, left, top, right, bottom float64) (centreX, centreY float64) {
	centreX = GlassCentre(x, radius+straightX, left, right)
	centreY = GlassCentre(y, radius+straightY, top, bottom)
	offsetX, offsetY := x-centreX, y-centreY
	cornerX, cornerY := math.Abs(offsetX)-straightX, math.Abs(offsetY)-straightY
	distance := math.Hypot(cornerX, cornerY)
	if most := radius * 7 / 8; cornerX > 0 && cornerY > 0 && distance > most {
		centreX = x - math.Copysign(straightX+cornerX*most/distance, offsetX)
		centreY = y - math.Copysign(straightY+cornerY*most/distance, offsetY)
	}
	return centreX, centreY
}

// GlassCentre is where the glass's centre goes along one axis: on the pointer, but never so close to an
// edge of the pointer's monitor (from low to high) that the glass would spill over it, onto the next
// monitor. There the glass stops and the pointer goes on towards the edge inside it, the content still
// enlarged about the pointer. A glass larger than the monitor sits in the middle of it.
func GlassCentre(pointer, half, low, high float64) float64 {
	if high-low <= 2*half {
		return math.Floor((low + high) / 2)
	}
	return math.Min(math.Max(pointer, low+half), high-half)
}
