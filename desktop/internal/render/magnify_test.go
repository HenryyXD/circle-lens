package render

import (
	"bytes"
	"math/rand"
	"testing"

	"circlelens/internal/lens"
)

// noiseCapture is a capture of random pixels: any change in how they are sampled shows.
func noiseCapture(left, top, width, height int) *Capture {
	random := rand.New(rand.NewSource(int64(1)))
	capture := &Capture{}
	capture.Reset(*NewImage(width, height), left, top, 1)
	random.Read(capture.Pixels)
	for i := 3; i < len(capture.Pixels); i += 4 {
		capture.Pixels[i] = 255
	}
	return capture
}

func composeSharp(capture *Capture, pointerX, pointerY, zoom, offsetX float64) *Image {
	const corner, straightX, straightY = 24, 176, 76
	capture.PointerX, capture.PointerY = pointerX, pointerY
	width, height := Size(corner, straightX, straightY, 1)
	canvas := NewImage(width, height)
	Compose(canvas, capture, Scene{Frame: lens.Frame{GlassScale: 1, Alpha: 1, Zoom: zoom}, Radius: corner, StraightX: straightX, StraightY: straightY, Theme: Light, OffsetX: offsetX})
	return canvas
}

// The picture must be the same one wherever the pointer is, moved by whole pixels: that is what keeps
// letters from shimmering as the lens moves.
func TestMagnifiedPictureOnlyMovesAsThePointerDoes(t *testing.T) {
	capture := noiseCapture(-300, 40, 700, 500)
	capture.Magnify(1.5)
	if !capture.MagnifiedFor(1.5) || capture.MagnifiedFor(2) {
		t.Fatal("magnified for the wrong zoom")
	}
	still := composeSharp(capture, 20.5, 290.5, 1.5, 0)
	for step := 1; step <= 6; step++ {
		moved := composeSharp(capture, 20.5+float64(step), 290.5, 1.5, 0)
		centre, matches := Pad(1)+100, 0
		for shift := step; shift <= 2*step; shift++ {
			same := true
			for x := -60; x <= 60; x++ {
				same = same && bytes.Equal(pixel(still, Pad(1)+200+x+shift, centre), pixel(moved, Pad(1)+200+x, centre))
			}
			if same {
				matches++
			}
		}
		if matches != 1 {
			t.Errorf("pointer moved %d px: the picture isn't the same one moved by whole pixels", step)
		}
	}
	// The same with another capture of the same screen, taken from further right.
	other := &Capture{}
	other.Reset(*NewImage(600, 500), -250, 40, 1)
	for y := 0; y < 500; y++ {
		copy(other.Pixels[y*600*4:(y+1)*600*4], capture.Pixels[(y*700+50)*4:])
	}
	other.Magnify(1.5)
	if !bytes.Equal(composeSharp(other, 20.5, 290.5, 1.5, 0).Pixels, still.Pixels) {
		t.Error("a capture taken from elsewhere shows another picture")
	}
}

func TestMagnifiedPictureIsUnderThePointer(t *testing.T) {
	capture := &Capture{}
	flat := gradientCapture(1100, 1)
	capture.Reset(flat.Image, flat.Left, flat.Top, 1)
	capture.Magnify(2)
	pointerX, pointerY := flat.PointerX, flat.PointerY
	wantX, wantY := byte(int(pointerX)-capture.Left), byte(int(pointerY)-capture.Top)
	x, y := Pad(1)+200, Pad(1)+100
	if got := pixel(composeSharp(capture, pointerX, pointerY, 2, 0), x, y); absDiff(got[0], wantX) > 1 || absDiff(got[1], wantY) > 1 {
		t.Errorf("under the pointer is %v, want about [%d %d]", got, wantX, wantY)
	}
	// The glass has stopped at an edge: the pointer is 90 px right of its centre, and its point with it.
	if got := pixel(composeSharp(capture, pointerX, pointerY, 2, 90), x+90, y); absDiff(got[0], wantX) > 1 {
		t.Errorf("under a pointer off the centre is x=%d, want %d", got[0], wantX)
	}
}

// At the edge of the screen the glass is full of screen, with nothing from past it.
func TestGlassAtTheEdgeIsFull(t *testing.T) {
	for _, zoom := range []float64{1.5, 1.7, 2, 3} {
		capture := noiseCapture(0, 0, 500, 400)
		for i := range capture.Pixels {
			capture.Pixels[i] = 255
		}
		capture.Pixels = capture.Pixels[:500*400*4]
		capture.Magnify(zoom)
		centre := lens.GlassCentre(0.5, 200, 0, 1000)
		canvas := composeSharp(capture, 0.5, 200, zoom, 0.5-centre)
		inside := composeSharp(capture, 250.5, 200, zoom, 0)
		for x := 2; x < 398; x++ {
			if got, want := pixel(canvas, Pad(1)+x, Pad(1)+100), pixel(inside, Pad(1)+x, Pad(1)+100); !bytes.Equal(got, want) {
				t.Errorf("zoom %v: %d px from the edge of the glass is %v, want %v", zoom, x, got, want)
				break
			}
		}
	}
}

func TestMagnifyKeepsFlatColoursAndEdgesInRange(t *testing.T) {
	capture := &Capture{}
	capture.Reset(*NewImage(40, 40), 0, 0, 1)
	for i := range capture.Pixels {
		capture.Pixels[i] = 60
		if i/4%40 >= 20 {
			capture.Pixels[i] = 200
		}
	}
	capture.Magnify(1.5)
	m := &capture.magnified
	for x := 0; x < m.Width; x++ {
		value := pixel(&m.Image, x, m.Height/2)[0]
		if x < 24 && value != 60 || x > 36 && value != 200 || value < 50 || value > 210 {
			t.Errorf("column %d is %d: want 60 left of the edge, 200 right of it, and hardly any halo", x, value)
		}
	}
}

func BenchmarkMagnifyStrip150Percent(b *testing.B) {
	capture := noiseCapture(0, 0, 1030, 330)
	for i := 0; i < b.N; i++ {
		capture.Magnify(1.5)
	}
}

func BenchmarkComposeSharpStrip(b *testing.B) {
	capture := noiseCapture(0, 0, 1100, 400)
	capture.Magnify(1.5)
	capture.PointerX, capture.PointerY = 550.5, 200.5
	width, height := Size(24, 676, 151, 1)
	canvas, renderer := NewImage(width, height), &Renderer{}
	for i := 0; i < b.N; i++ {
		renderer.Compose(canvas, capture, Scene{Frame: lens.Frame{GlassScale: 1, Alpha: 1, Zoom: 1.5}, Radius: 24, StraightX: 676, StraightY: 151, Theme: Light})
	}
}

// The rim bends the same way on both sides wherever the pointer is: over a plain slope, moving the pointer
// inside the glass doesn't change how far each side of the rim is off it.
func TestRimBendsAboutTheGlassNotThePointer(t *testing.T) {
	capture := &Capture{}
	capture.Reset(*NewImage(400, 400), 0, 0, 1)
	for i := range capture.Pixels {
		capture.Pixels[i] = byte(max(0, min(255, (i/4%400-140)*3/2)))
	}
	capture.PointerX, capture.PointerY = 200, 200
	bend := func(offset float64) (left, right int) {
		const radius = 100
		sample := func(ramp bool, x int) int {
			canvas := NewImage(Size(radius, 0, 0, 1))
			(&Renderer{}).Compose(canvas, capture, Scene{Frame: lens.Frame{GlassScale: 1, Alpha: 1, Zoom: 2}, Radius: radius, OffsetX: offset, EdgeRamp: ramp})
			return int(pixel(canvas, Pad(1)+x, Pad(1)+radius)[0])
		}
		return sample(true, 4) - sample(false, 4), sample(true, 195) - sample(false, 195)
	}
	left, right := bend(0)
	if left >= 0 || right <= 0 {
		t.Fatalf("the rim should show a little further out on both sides, not %d and %d", left, right)
	}
	if l, r := bend(-80); l-left > 1 || left-l > 1 || r-right > 1 || right-r > 1 {
		t.Errorf("with the pointer off the centre the rim bends by %d and %d, want %d and %d", l, r, left, right)
	}
}
