//go:build windows

package main

import (
	"errors"
	"math"
	"math/rand"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"circlelens/internal/render"
)

func openGraphics(tb testing.TB) *graphics {
	g, err := newGraphics()
	if err != nil {
		tb.Skip("no graphics card here: ", err)
	}
	tb.Cleanup(g.close)
	return g
}

func noise(width, height int) *render.Capture {
	capture := &render.Capture{}
	capture.Reset(*render.NewImage(width, height), -7, 5, 1)
	rand.New(rand.NewSource(1)).Read(capture.Pixels)
	return capture
}

// The graphics card makes the same picture as the processor, give or take rounding, at any size and in any
// order of sizes: its textures are kept, and larger than the picture.
func TestGraphicsCardMakesTheSamePicture(t *testing.T) {
	g := openGraphics(t)
	for _, size := range [][2]int{{90, 70}, {301, 40}, {33, 200}, {1, 1}} {
		for _, zoom := range []float64{1.1, 1.5, 2, 3.7} {
			for _, sharpen := range []int{render.SharpenOff, render.SharpenSoft, render.SharpenStrong} {
				want, got := noise(size[0], size[1]), noise(size[0], size[1])
				want.Magnify(zoom, sharpen, nil)
				if err := got.Magnify(zoom, sharpen, g); err != nil {
					t.Fatal(err)
				}
				a, b, worst := want.Magnified(), got.Magnified(), 0
				if a.Width != b.Width || a.Height != b.Height {
					t.Fatalf("%v at %v: %dx%d, want %dx%d", size, zoom, b.Width, b.Height, a.Width, a.Height)
				}
				for i := range a.Pixels {
					if i%4 != 3 {
						worst = max(worst, int(a.Pixels[i])-int(b.Pixels[i]), int(b.Pixels[i])-int(a.Pixels[i]))
					}
				}
				most := 1 // of rounding, which sharpening makes up to 1+4*sharpen/256 times larger, and rounds again
				if sharpen > 0 {
					most = 2 + 4*sharpen/256
				}
				if worst > most {
					t.Errorf("%v at %v, sharpen %d: up to %d levels away from the processor's", size, zoom, sharpen, worst)
				}
			}
		}
	}
}

// The capturer makes the sharp picture again when the zoom comes to rest and when the sharpness is changed,
// though neither the pointer nor the screen may have moved.
func TestCaptureIsSharpenedAgainWhenAsked(t *testing.T) {
	surface, ok := newDIB(40, 30)
	if !ok {
		t.Fatal("no surface")
	}
	defer surface.Close()
	c := &capturer{back: &render.Capture{}, ready: &render.Capture{}, front: &render.Capture{}}
	for _, step := range []struct {
		what    string
		zoom    float64
		sharpen int32
		again   bool
	}{
		{"the zoom still moves", 0, render.SharpenSoft, false},
		{"it came to rest", 1.5, render.SharpenSoft, true},
		{"nothing changed", 1.5, render.SharpenSoft, false},
		{"another sharpness", 1.5, render.SharpenStrong, true},
		{"sharpening off", 1.5, render.SharpenOff, true},
		{"the zoom moves again", 0, render.SharpenOff, false},
		{"and rests elsewhere", 2, render.SharpenOff, true},
	} {
		c.sharpZoom.Store(math.Float64bits(step.zoom))
		c.sharpen.Store(step.sharpen)
		if got := c.unsharp(); got != step.again {
			t.Errorf("%s: made again: %v, want %v", step.what, got, step.again)
		}
		c.publish(surface, 0, 0, 40, 30, 1)
		if capture := c.take(); step.zoom > 0 && !capture.MagnifiedFor(step.zoom) {
			t.Errorf("%s: not magnified for %v", step.what, step.zoom)
		}
	}
}

// memoryInUse is how much of the graphics card's own memory this program uses, in bytes.
func memoryInUse(t *testing.T, g *graphics) int {
	as := func(object *comObject, id syscall.GUID) (as *comObject) {
		if err := failed("QueryInterface", object.call(0, uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&as)))); err != nil {
			t.Skip("can't tell the memory in use: ", err)
		}
		return as
	}
	device := as(g.device, syscall.GUID{Data1: 0x54ec77fa, Data2: 0x1377, Data3: 0x44e6, Data4: [8]byte{0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c}}) // IDXGIDevice
	defer device.release()
	var adapter *comObject
	const getAdapter, queryVideoMemory = 7, 14
	if err := failed("GetAdapter", device.call(getAdapter, uintptr(unsafe.Pointer(&adapter)))); err != nil {
		t.Skip(err)
	}
	defer adapter.release()
	adapter3 := as(adapter, syscall.GUID{Data1: 0x645967a4, Data2: 0x1392, Data3: 0x4310, Data4: [8]byte{0xa7, 0x98, 0x80, 0x53, 0xce, 0x3e, 0x93, 0xfd}}) // IDXGIAdapter3
	defer adapter3.release()
	var info struct{ budget, used, available, reserved uint64 }
	if err := failed("QueryVideoMemoryInfo", adapter3.call(queryVideoMemory, 0, 0, uintptr(unsafe.Pointer(&info)))); err != nil {
		t.Skip(err)
	}
	return int(info.used)
}

// Each time the lens closes, the card's memory is given back then, not some time later: the app runs all day.
func TestGraphicsCardGivesItsMemoryBack(t *testing.T) {
	g, capture := openGraphics(t), noise(1531, 464)
	open := func() {
		for range 3 {
			if err := capture.Magnify(1.5, render.SharpenStrong, g); err != nil {
				t.Fatal(err)
			}
		}
		g.releasePictures()
	}
	open()
	before := memoryInUse(t, g)
	for range 10 {
		open()
	}
	time.Sleep(100 * time.Millisecond)
	if grown := (memoryInUse(t, g) - before) >> 20; grown > 40 { // one set of pictures is about 25 MB
		t.Errorf("%d MB more in use after opening and closing the lens 10 times", grown)
	}
}

// A card that worked and was lost gets another chance each time the lens opens, even if the first ones fail
// (the driver isn't back yet). One that never worked isn't tried again.
func TestLostGraphicsCardIsTriedAgain(t *testing.T) {
	setUp := setUpGraphics
	defer func() {
		setUpGraphics = setUp
		graphicsReady.Store(nil)
		graphicsStarted.Store(false)
		graphicsLost.Store(false)
		graphicsWorked.Store(false)
	}()
	graphicsReady.Store(nil)
	graphicsStarted.Store(false)
	graphicsLost.Store(false)
	graphicsWorked.Store(false)
	tries, works := make(chan bool, 1), false
	setUpGraphics = func() (*graphics, error) {
		defer func() { tries <- true }()
		if works {
			return &graphics{}, nil
		}
		return nil, errors.New("no card")
	}
	open := func() bool {
		retryGraphics()
		graphicsCard()
		tried := false
		select {
		case tried = <-tries:
		case <-time.After(100 * time.Millisecond):
		}
		time.Sleep(20 * time.Millisecond) // for what follows the set-up
		return tried
	}
	if !open() || open() {
		t.Error("a card that never worked: want one try")
	}
	graphicsStarted.Store(false)
	works = true
	if open(); graphicsCard() == nil {
		t.Fatal("the card isn't ready")
	}
	loseGraphics(errors.New("lost"))
	works = false
	if !open() || !open() {
		t.Error("a lost card: want a try each time the lens opens")
	}
	works = true
	if open(); graphicsCard() == nil {
		t.Error("the card came back and isn't used")
	}
}

// A capture the size of the rectangle's, one after another and with the pauses there are between captures.
func BenchmarkGraphicsCard(b *testing.B) {
	for _, pause := range []time.Duration{0, 33 * time.Millisecond, 100 * time.Millisecond} {
		b.Run("every "+pause.String(), func(b *testing.B) {
			g, capture := openGraphics(b), noise(1531, 464)
			capture.Magnify(1.5, render.SharpenStrong, g)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if pause > 0 {
					b.StopTimer()
					time.Sleep(pause)
					b.StartTimer()
				}
				if err := capture.Magnify(1.5, render.SharpenStrong, g); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
