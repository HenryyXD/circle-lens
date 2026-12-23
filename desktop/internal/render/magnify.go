package render

import "math"

// The sharp path. A bilinear sample per pixel softens small text, and samples it at a different phase
// every time the pointer moves, so letters shimmer. While the zoom holds still, a capture is magnified
// once instead, with a better filter, on a grid fixed to the screen: every frame then shows the same
// picture, moved by whole pixels. It is this fork's; without a magnified copy Compose stays bilinear.

// magnified is a capture enlarged by zoom. Its pixel (x, y) is output pixel (left+x, top+y), which shows
// the screen at ((left+x+0.5)/zoom, (top+y+0.5)/zoom).
type magnified struct {
	Image
	zoom      float64 // 0: none
	left, top int

	across []int16 // the capture enlarged along x only, 3 channels, in 1/acrossOne
	soft   []byte  // enlarged both ways, before sharpening
}

const (
	tapOne    = 1 << 14 // a filter weight of 1
	acrossOne = 1 << 6  // a colour step of 1 after the first pass, which can overshoot 0-255
	// sharpenBy (of 256) is how much of the difference from its four neighbours each pixel gains. It never
	// goes past the range of those pixels, so letters get no halo.
	sharpenBy = 90
)

// tap is where one output pixel reads the source along one axis: four pixels and their weights.
type tap struct {
	at     [4]int
	weight [4]int
}

// tapsFor lists the taps of `count` output pixels from `first`, for a source of `length` pixels starting at
// screen position `start`. The filter is Catmull-Rom.
func tapsFor(first, count int, zoom float64, start, length int) []tap {
	taps := make([]tap, count)
	for i := range taps {
		position := (float64(first+i)+0.5)/zoom - float64(start) - 0.5
		base := math.Floor(position)
		t := position - base
		weights := [4]float64{((2-t)*t - 1) * t / 2, ((3*t-5)*t*t + 2) / 2, ((4-3*t)*t + 1) * t / 2, (t - 1) * t * t / 2}
		left := tapOne
		for k, weight := range weights {
			taps[i].at[k] = min(length-1, max(0, int(base)-1+k))
			taps[i].weight[k] = int(math.Round(weight * tapOne))
			left -= taps[i].weight[k]
		}
		taps[i].weight[1] += left // they add up to exactly 1, so a flat colour stays as it is
	}
	return taps
}

// Reset gives the capture a new picture of the screen, keeping its buffers.
func (c *Capture) Reset(image Image, left, top int, scale float64) {
	kept := c.magnified
	kept.zoom = 0
	*c = Capture{Image: image, Left: left, Top: top, Scale: scale, magnified: kept}
}

// Magnify prepares the capture for sharp frames at `zoom`. Compose uses it for the frames at exactly that
// zoom, with the glass at its full size and not blurred.
func (c *Capture) Magnify(zoom float64) {
	m := &c.magnified
	m.zoom = 0
	if zoom <= 1 || c.Width <= 0 || c.Height <= 0 {
		return
	}
	// Every output pixel whose centre is in the capture, and one more all round: a frame moved to whole
	// pixels can reach half a pixel past the edge of the screen.
	from := func(edge int) int { return int(math.Ceil(float64(edge)*zoom - 0.5)) }
	m.left, m.top = from(c.Left)-1, from(c.Top)-1
	m.Width, m.Height = from(c.Left+c.Width)+1-m.left, from(c.Top+c.Height)+1-m.top
	width, height := m.Width, m.Height
	m.across = sized(m.across, width*c.Height*3)
	m.soft = sized(m.soft, width*height*4)
	m.Pixels = sized(m.Pixels, width*height*4)

	columns := tapsFor(m.left, width, zoom, c.Left, c.Width)
	parallelRows(c.Height, func(y int) {
		row := c.Pixels[y*c.Width*4 : (y+1)*c.Width*4]
		out := m.across[y*width*3 : (y+1)*width*3]
		for x := range columns {
			tap := &columns[x]
			p0, p1, p2, p3 := row[tap.at[0]*4:][:3], row[tap.at[1]*4:][:3], row[tap.at[2]*4:][:3], row[tap.at[3]*4:][:3]
			w0, w1, w2, w3 := tap.weight[0], tap.weight[1], tap.weight[2], tap.weight[3]
			o := out[x*3:][:3]
			const half = tapOne / acrossOne / 2
			o[0] = int16((int(p0[0])*w0 + int(p1[0])*w1 + int(p2[0])*w2 + int(p3[0])*w3 + half) / (tapOne / acrossOne))
			o[1] = int16((int(p0[1])*w0 + int(p1[1])*w1 + int(p2[1])*w2 + int(p3[1])*w3 + half) / (tapOne / acrossOne))
			o[2] = int16((int(p0[2])*w0 + int(p1[2])*w1 + int(p2[2])*w2 + int(p3[2])*w3 + half) / (tapOne / acrossOne))
		}
	})
	rows := tapsFor(m.top, height, zoom, c.Top, c.Height)
	parallelRows(height, func(y int) {
		tap := &rows[y]
		line := func(k int) []int16 { return m.across[tap.at[k]*width*3:][:width*3] }
		r0, r1, r2, r3 := line(0), line(1), line(2), line(3)
		w0, w1, w2, w3 := tap.weight[0], tap.weight[1], tap.weight[2], tap.weight[3]
		out := m.soft[y*width*4 : (y+1)*width*4]
		const half = tapOne * acrossOne / 2
		for x, i := 0, 0; x < width; x, i = x+1, i+3 {
			o := out[x*4:][:3]
			o[0] = toByte((int(r0[i])*w0 + int(r1[i])*w1 + int(r2[i])*w2 + int(r3[i])*w3 + half) / (tapOne * acrossOne))
			o[1] = toByte((int(r0[i+1])*w0 + int(r1[i+1])*w1 + int(r2[i+1])*w2 + int(r3[i+1])*w3 + half) / (tapOne * acrossOne))
			o[2] = toByte((int(r0[i+2])*w0 + int(r1[i+2])*w1 + int(r2[i+2])*w2 + int(r3[i+2])*w3 + half) / (tapOne * acrossOne))
		}
	})
	parallelRows(height, func(y int) {
		stride := width * 4
		line := func(y int) []byte { return m.soft[min(height-1, max(0, y))*stride:][:stride] }
		above, here, below := line(y-1), line(y), line(y+1)
		out := m.Pixels[y*stride:][:stride]
		for x := 0; x < width; x++ {
			i := x * 4
			west, east := max(0, i-4), min(stride-4, i+4)
			for c := 0; c < 3; c++ {
				v, n, s, w, e := int(here[i+c]), int(above[i+c]), int(below[i+c]), int(here[west+c]), int(here[east+c])
				value := v + (4*v-n-s-w-e)*sharpenBy/256
				out[i+c] = byte(min(max(value, min(v, n, s, w, e)), max(v, n, s, w, e)))
			}
		}
	})
	m.zoom = zoom
}

// MagnifiedFor says whether the capture is ready for sharp frames at `zoom`.
func (c *Capture) MagnifiedFor(zoom float64) bool { return c.magnified.zoom == zoom }

// row adds one row of the glass, from the magnified picture's pixel (x+shiftX, y).
func (m *magnified) row(out, layer []byte, weights []uint16, span [2]int, shiftX, y int, backdrop [3]byte) {
	inside := y >= 0 && y < m.Height
	backB, backG, backR := int(backdrop[2])<<8, int(backdrop[1])<<8, int(backdrop[0])<<8
	var row []byte
	if inside {
		row = m.Pixels[y*m.Width*4 : (y+1)*m.Width*4]
	}
	for x := span[0]; x < span[1]; x++ {
		w := int(weights[x])
		if w == 0 {
			continue
		}
		if at := x + shiftX; inside && at >= 0 && at < m.Width {
			pixel := row[at*4:][:3]
			addContent(out, layer, x*4, int(pixel[0])<<8, int(pixel[1])<<8, int(pixel[2])<<8, w)
		} else {
			addContent(out, layer, x*4, backB, backG, backR, w)
		}
	}
}

// sized is a buffer of `length`, the same one again if it is large enough.
func sized[T any](buffer []T, length int) []T {
	if cap(buffer) < length {
		return make([]T, length)
	}
	return buffer[:length]
}

func toByte(value int) byte { return byte(min(255, max(0, value))) }
