package lens

import "math"

// The strip is this fork's rectangular lens, for reading along a line. Like the circle, it stays centred on
// the pointer and follows it.

// StripCorner is the radius of the strip's corners, in DIPs.
const StripCorner = 24

// StripHalf is half the strip's width and height in whole pixels, for a size in DIPs. It is no larger
// than the monitor, and never so small that its corners would meet.
func StripHalf(widthDip, heightDip, scale, monitorWidth, monitorHeight float64) (halfWidth, halfHeight float64) {
	least := math.Round(StripCorner*scale) + 1
	half := func(dip, monitor float64) float64 {
		return math.Max(least, math.Floor(math.Min(math.Round(dip*scale), monitor)/2))
	}
	return half(widthDip, monitorWidth), half(heightDip, monitorHeight)
}

// StripResize is the strip's width or height after one step, all in DIPs, between `least` and `most`. A
// saved size can be larger than the monitor, where the strip is drawn no larger than it: the step counts
// from what is on screen, so that every press shows.
func StripResize(size, step, least, most, monitor float64) float64 {
	most = math.Max(least, math.Min(most, math.Floor(monitor)))
	if step == 0 || (step > 0 && size >= most) {
		return size
	}
	return math.Max(least, math.Min(math.Min(size, most)+step, most))
}
