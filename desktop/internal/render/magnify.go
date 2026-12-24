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

	across    []int16 // the capture enlarged along x only, 3 channels, in 1/acrossOne
	low, high []byte  // the range of the nearest source pixels, 3 channels, for each column and pair of source rows
	soft      []byte  // enlarged both ways, before sharpening
}

const (
	TapOne      = 1 << 14 // a filter weight of 1
	acrossOne   = 1 << 6  // a colour step of 1 after the first pass, which can overshoot 0-255
	acrossShift = 14 - 6
	downShift   = 14 + 6
)

// How much sharper the enlarged picture is made: how much (of 256) of the difference from its four
// neighbours each pixel gains.
const (
	SharpenOff    = 0
	SharpenSoft   = 64
	SharpenStrong = 256
)

// Tap is where one output pixel reads the source along one axis: four pixels and their weights, of TapOne.
// The middle two are the nearest.
type Tap struct {
	At     [4]int
	Weight [4]int
}

// Enlargement is a picture to enlarge: output pixel (x, y) reads the source through Columns[x] and Rows[y],
// then is sharpened by Sharpen (of 256). It never leaves the range of the four source pixels nearest to it,
// before or after sharpening, so letters get no light or dark outline.
type Enlargement struct {
	Source        Image
	Columns, Rows []Tap
	Sharpen       int
	Out           Image
}

// Enlarger does an Enlargement somewhere else than here: on the graphics card.
type Enlarger interface{ Enlarge(job *Enlargement) error }

// tapsFor lists the taps of `count` output pixels from `first`, for a source of `length` pixels starting at
// screen position `start`. The filter is Lanczos with two lobes.
func tapsFor(first, count int, zoom float64, start, length int) []Tap {
	taps := make([]Tap, count)
	for i := range taps {
		position := (float64(first+i)+0.5)/zoom - float64(start) - 0.5
		base := math.Floor(position)
		var weights [4]float64
		sum := 0.0
		for k := range weights {
			weights[k] = lanczos2(position - base + 1 - float64(k))
			sum += weights[k]
		}
		left := TapOne
		for k, weight := range weights {
			taps[i].At[k] = min(length-1, max(0, int(base)-1+k))
			taps[i].Weight[k] = int(math.Round(weight / sum * TapOne))
			left -= taps[i].Weight[k]
		}
		taps[i].Weight[1] += left // they add up to exactly 1, so a flat colour stays as it is
	}
	return taps
}

func lanczos2(x float64) float64 {
	if x == 0 {
		return 1
	}
	if math.Abs(x) >= 2 {
		return 0
	}
	return 2 * math.Sin(math.Pi*x) * math.Sin(math.Pi*x/2) / (math.Pi * math.Pi * x * x)
}

// Reset gives the capture a new picture of the screen, keeping its buffers.
func (c *Capture) Reset(image Image, left, top int, scale float64) {
	kept := c.magnified
	kept.zoom = 0
	*c = Capture{Image: image, Left: left, Top: top, Scale: scale, magnified: kept}
}

// Magnify prepares the capture for sharp frames at `zoom`. Compose uses it for the frames at exactly that
// zoom, with the glass at its full size and not blurred. The enlarger may be nil. If it fails, the picture is
// made here instead, the same one but slower, and the error is only for the caller to know.
func (c *Capture) Magnify(zoom float64, sharpen int, enlarger Enlarger) error {
	m := &c.magnified
	m.zoom = 0
	if zoom <= 1 || c.Width <= 0 || c.Height <= 0 {
		return nil
	}
	// Every output pixel whose centre is in the capture, and one more all round: a frame moved to whole
	// pixels can reach half a pixel past the edge of the screen.
	from := func(edge int) int { return int(math.Ceil(float64(edge)*zoom - 0.5)) }
	m.left, m.top = from(c.Left)-1, from(c.Top)-1
	m.Width, m.Height = from(c.Left+c.Width)+1-m.left, from(c.Top+c.Height)+1-m.top
	m.Pixels = sized(m.Pixels, m.Width*m.Height*4)
	job := &Enlargement{
		Source:  c.Image,
		Columns: tapsFor(m.left, m.Width, zoom, c.Left, c.Width),
		Rows:    tapsFor(m.top, m.Height, zoom, c.Top, c.Height),
		Sharpen: sharpen,
		Out:     m.Image,
	}
	var err error
	if enlarger != nil {
		err = enlarger.Enlarge(job)
	}
	if enlarger == nil || err != nil {
		m.enlarge(job)
	}
	m.zoom = zoom
	return err
}

// enlarge does the job on the processor: across, then down, then the sharpening.
func (m *magnified) enlarge(job *Enlargement) {
	source, width, height := &job.Source, job.Out.Width, job.Out.Height
	m.across = sized(m.across, width*source.Height*3)
	m.low, m.high = sized(m.low, width*(source.Height+1)*3), sized(m.high, width*(source.Height+1)*3)
	m.soft = sized(m.soft, width*height*4)

	parallelRows(source.Height, func(y int) {
		row := source.Pixels[y*source.Width*4 : (y+1)*source.Width*4]
		out := m.across[y*width*3 : (y+1)*width*3]
		for x := range job.Columns {
			tap := &job.Columns[x]
			p0, p1, p2, p3 := row[tap.At[0]*4:][:3], row[tap.At[1]*4:][:3], row[tap.At[2]*4:][:3], row[tap.At[3]*4:][:3]
			w0, w1, w2, w3 := tap.Weight[0], tap.Weight[1], tap.Weight[2], tap.Weight[3]
			o := out[x*3:][:3]
			const half = TapOne / acrossOne / 2
			o[0] = int16((int(p0[0])*w0 + int(p1[0])*w1 + int(p2[0])*w2 + int(p3[0])*w3 + half) >> acrossShift)
			o[1] = int16((int(p0[1])*w0 + int(p1[1])*w1 + int(p2[1])*w2 + int(p3[1])*w3 + half) >> acrossShift)
			o[2] = int16((int(p0[2])*w0 + int(p1[2])*w1 + int(p2[2])*w2 + int(p3[2])*w3 + half) >> acrossShift)
		}
	})
	// Pair p is source rows p-1 and p; the first and the last pair are one row twice.
	parallelRows(source.Height+1, func(pair int) {
		stride := source.Width * 4
		above, below := source.Pixels[max(0, pair-1)*stride:][:stride], source.Pixels[min(source.Height-1, pair)*stride:][:stride]
		low, high := m.low[pair*width*3:][:width*3], m.high[pair*width*3:][:width*3]
		for x := range job.Columns {
			left, right := job.Columns[x].At[1]*4, job.Columns[x].At[2]*4
			p0, p1, p2, p3 := above[left:][:3], above[right:][:3], below[left:][:3], below[right:][:3]
			l, h := low[x*3:][:3], high[x*3:][:3]
			l[0], h[0] = min(p0[0], p1[0], p2[0], p3[0]), max(p0[0], p1[0], p2[0], p3[0])
			l[1], h[1] = min(p0[1], p1[1], p2[1], p3[1]), max(p0[1], p1[1], p2[1], p3[1])
			l[2], h[2] = min(p0[2], p1[2], p2[2], p3[2]), max(p0[2], p1[2], p2[2], p3[2])
		}
	})
	nearest := func(tap *Tap) (low, high []byte) {
		pair := tap.At[2]
		if tap.At[1] == tap.At[2] && pair > 0 {
			pair++ // past the last row
		}
		return m.low[pair*width*3:][:width*3], m.high[pair*width*3:][:width*3]
	}
	parallelRows(height, func(y int) {
		tap := &job.Rows[y]
		line := func(k int) []int16 { return m.across[tap.At[k]*width*3:][:width*3] }
		r0, r1, r2, r3 := line(0), line(1), line(2), line(3)
		w0, w1, w2, w3 := tap.Weight[0], tap.Weight[1], tap.Weight[2], tap.Weight[3]
		low, high := nearest(tap)
		out := m.soft[y*width*4 : (y+1)*width*4]
		const half = TapOne * acrossOne / 2
		for x := 0; x < width; x++ {
			o, i := out[x*4:][:3], x*3
			a0, a1, a2, a3 := r0[i:][:3], r1[i:][:3], r2[i:][:3], r3[i:][:3]
			l, h := low[i:][:3], high[i:][:3]
			o[0] = between((int(a0[0])*w0+int(a1[0])*w1+int(a2[0])*w2+int(a3[0])*w3+half)>>downShift, l[0], h[0])
			o[1] = between((int(a0[1])*w0+int(a1[1])*w1+int(a2[1])*w2+int(a3[1])*w3+half)>>downShift, l[1], h[1])
			o[2] = between((int(a0[2])*w0+int(a1[2])*w1+int(a2[2])*w2+int(a3[2])*w3+half)>>downShift, l[2], h[2])
		}
	})
	parallelRows(height, func(y int) {
		stride := width * 4
		line := func(y int) []byte { return m.soft[min(height-1, max(0, y))*stride:][:stride] }
		above, here, below := line(y-1), line(y), line(y+1)
		out := job.Out.Pixels[y*stride:][:stride]
		if job.Sharpen == 0 {
			copy(out, here)
			return
		}
		low, high := nearest(&job.Rows[y])
		sharpen := job.Sharpen
		for x := 0; x < width; x++ {
			i, j := x*4, x*3
			o, v, n, s := out[i:][:3], here[i:][:3], above[i:][:3], below[i:][:3]
			w, e := here[max(0, i-4):][:3], here[min(stride-4, i+4):][:3]
			l, h := low[j:][:3], high[j:][:3]
			o[0] = between(int(v[0])+(4*int(v[0])-int(n[0])-int(s[0])-int(w[0])-int(e[0]))*sharpen>>8, l[0], h[0])
			o[1] = between(int(v[1])+(4*int(v[1])-int(n[1])-int(s[1])-int(w[1])-int(e[1]))*sharpen>>8, l[1], h[1])
			o[2] = between(int(v[2])+(4*int(v[2])-int(n[2])-int(s[2])-int(w[2])-int(e[2]))*sharpen>>8, l[2], h[2])
		}
	})
}

// MagnifiedFor says whether the capture is ready for sharp frames at `zoom`.
func (c *Capture) MagnifiedFor(zoom float64) bool { return c.magnified.zoom == zoom }

// Magnified is the picture the last Magnify made.
func (c *Capture) Magnified() *Image { return &c.magnified.Image }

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

func between(value int, low, high byte) byte { return byte(min(max(value, int(low)), int(high))) }
