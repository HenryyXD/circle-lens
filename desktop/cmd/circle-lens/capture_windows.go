//go:build windows

package main

// Two threads feed the lens while it is on screen:
//
//   - the ticker waits for each display refresh (DwmFlush returns when DWM composes the next frame,
//     at the monitor's rate: 60, 120, 144 Hz...) and asks the UI thread for a frame whenever something
//     moved. It does nothing else, so a slow capture never costs a frame.
//   - the capturer copies the screen around the pointer (our window is left out of captures) whenever
//     the ticker asks, as fast as it can, keeping the newest copy in a triple buffer.
//
// Each frame draws the glass at the pointer's position at that moment, over the newest capture, which
// is taken a little wider than the glass needs so the pointer can run ahead of it by a frame or two.

import (
	"bytes"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"circlelens/internal/lens"
	"circlelens/internal/render"
)

// A capture is taken when the glass would reach past the newest one, and otherwise only to see whether
// the screen changed: every liveEvery while it is changing (video, scrolling), every quietEvery while
// it is not. Moving the pointer alone needs no capture: the glass just samples a different part of the
// one it has. The pointer is read every refresh, so the glass always moves at the display's rate.
const (
	liveEvery  = 33 * time.Millisecond
	quietEvery = 100 * time.Millisecond
	// leadDip is the margin (in DIPs) a capture takes beyond what the glass needs, so the pointer can
	// move a little before a new one is due.
	leadDip = 32
	// A moving pointer has a new one taken this much early, reaching this far ahead of it, so the glass
	// doesn't get past the newest capture while the next is on its way.
	aheadDue   = 20 * time.Millisecond
	aheadReach = 60 * time.Millisecond
	aheadDip   = 300 // at most
)

type capturer struct {
	window uintptr // the UI window that receives messageFrame
	// Set by the UI thread: the glass radius in DIPs, and the zoom it last drew (smaller zoom, wider capture).
	radiusDip atomic.Uint64
	zoom      atomic.Uint64
	// strip: the strip's size, or nil for the circle. Also set by the UI thread.
	strip atomic.Pointer[stripGlass]
	// sharpZoom: the zoom to magnify each capture for before it's delivered, or 0 while the zoom moves.
	sharpZoom atomic.Uint64
	// sharpen: how much to sharpen that picture (render.Enlargement).
	sharpen atomic.Int32
	// animating: the UI wants a frame every refresh (opening, closing, a zoom glide), changed or not.
	animating atomic.Bool
	// once: capture a single still and keep drawing it (when Windows cannot leave our window out of
	// captures, a live capture would see the lens itself).
	once bool

	running atomic.Bool
	pending atomic.Bool   // a frame message is queued and not yet drawn
	fresh   atomic.Bool   // a capture arrived since the last frame
	wanted  chan struct{} // the ticker asks the capturer for a capture
	done    sync.WaitGroup

	mutex        sync.Mutex
	back, ready  *render.Capture
	front        *render.Capture
	readyIsFresh bool
	// last is the newest capture, packed, to tell whether the screen changed.
	last []byte
	// sharp is how the newest capture was magnified. Only the capturing thread uses it.
	sharp sharpness
}

// sharpness is the zoom a capture is magnified for (0: it isn't) and how much it is sharpened.
type sharpness struct {
	zoom   float64
	amount int
}

// stripGlass is half the size of the strip (the rectangular lens) on screen, in pixels.
type stripGlass struct{ halfWidth, halfHeight float64 }

func startCapturer(window uintptr, radiusDip float64, strip *stripGlass, zoom float64, sharpen int, once bool) *capturer {
	c := &capturer{window: window, once: once, wanted: make(chan struct{}, 1),
		back: &render.Capture{}, ready: &render.Capture{}, front: &render.Capture{}}
	c.radiusDip.Store(math.Float64bits(radiusDip))
	c.strip.Store(strip)
	c.zoom.Store(math.Float64bits(zoom))
	c.sharpen.Store(int32(sharpen))
	retryGraphics()
	c.running.Store(true)
	c.done.Add(1)
	go c.tickLoop()
	go c.captureLoop()
	return c
}

// stop ends both threads and waits for the capturing one. The ticker, which only reads the pointer, ends at its
// next refresh: that isn't waited for, as a monitor that is off may not have one.
func (c *capturer) stop() {
	c.running.Store(false)
	select {
	case c.wanted <- struct{}{}: // wake the capturer so it sees it should stop
	default:
	}
	c.done.Wait()
}

// take returns the newest capture (the same one again if nothing newer has arrived), or nil before the first.
func (c *capturer) take() *render.Capture {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.readyIsFresh {
		c.front, c.ready = c.ready, c.front
		c.readyIsFresh = false
	}
	if c.front.Width == 0 {
		return nil
	}
	return c.front
}

// tickLoop runs once per display refresh.
func (c *capturer) tickLoop() {
	runtime.LockOSThread()
	var lastCursor point
	first := true
	var clock refreshClock
	defer clock.close()
	for c.running.Load() {
		var cursor point
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
		moved := cursor != lastCursor || first
		lastCursor, first = cursor, false

		// Ask for a capture every refresh; the capturer decides whether one is due, and a request
		// made while it is busy simply waits for it.
		select {
		case c.wanted <- struct{}{}:
		default:
		}
		if moved || c.animating.Load() || c.fresh.Load() {
			c.requestFrame()
		}
		clock.wait(cursor)
	}
}

func (c *capturer) requestFrame() {
	if c.pending.CompareAndSwap(false, true) {
		procPostMessage.Call(c.window, messageFrame, 0, 0)
	}
}

// ahead is how far a pointer moving at `speed` (pixels a second) gets in `within`, before and after it.
func ahead(speed float64, within time.Duration, most float64) (before, after float64) {
	distance := math.Max(-most, math.Min(most, speed*within.Seconds()))
	return math.Max(0, -distance), math.Max(0, distance)
}

// captureLoop copies the screen around the pointer each time the ticker asks and a capture is due.
func (c *capturer) captureLoop() {
	defer c.done.Done()
	runtime.LockOSThread()
	screen, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screen)
	var surface *dib
	defer func() {
		if surface != nil {
			surface.Close()
		}
		if card := graphicsReady.Load(); card != nil {
			card.releasePictures()
		}
	}()
	var (
		captured                 bool
		left, top, right, bottom int
		lastCapture              time.Time
		changing                 bool
		last                     point
		lastAt                   time.Time
	)
	for range c.wanted {
		if !c.running.Load() {
			return
		}
		if c.once && captured {
			continue // a still: drawn again each frame, never re-taken
		}
		started := time.Now()
		var cursor point
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
		scale := monitorScale(cursor)
		radius := math.Float64frombits(c.radiusDip.Load()) * scale
		zoom := math.Float64frombits(c.zoom.Load())
		half, corner := stripGlass{radius, radius}, radius
		if strip := c.strip.Load(); strip != nil {
			half, corner = *strip, math.Round(lens.StripCorner*scale)
		}
		var speedX, speedY float64
		if elapsed := started.Sub(lastAt).Seconds(); !lastAt.IsZero() && elapsed > 0 {
			speedX, speedY = float64(cursor.X-last.X)/elapsed, float64(cursor.Y-last.Y)/elapsed
		}
		last, lastAt = cursor, started

		// What the glass shows (lens.GlassPlace), which is all on the pointer's monitor, and what it will
		// show if the pointer goes on.
		monitor := screenArea(cursor)
		x, y := float64(cursor.X)+0.5, float64(cursor.Y)+0.5
		centreX, centreY := lens.GlassPlace(x, y, corner, half.halfWidth-corner, half.halfHeight-corner,
			float64(monitor.Left), float64(monitor.Top), float64(monitor.Right), float64(monitor.Bottom))
		reach := func(pointer, centre, half, low, high, speed float64, within time.Duration, lead float64) (int, int) {
			middle := pointer - (pointer-centre)/math.Max(1, zoom)
			source := render.SourceRadius(half, zoom, scale)
			before, after := ahead(speed, within, aheadDip*scale)
			return int(math.Max(low, math.Floor(middle-source-before-lead))), int(math.Min(high, math.Ceil(middle+source+after+lead)))
		}
		area := func(within time.Duration, lead float64) (left, top, right, bottom int) {
			left, right = reach(x, centreX, half.halfWidth, float64(monitor.Left), float64(monitor.Right), speedX, within, lead)
			top, bottom = reach(y, centreY, half.halfHeight, float64(monitor.Top), float64(monitor.Bottom), speedY, within, lead)
			return
		}
		needLeft, needTop, needRight, needBottom := area(aheadDue, 0)
		covered := captured && needLeft >= left && needTop >= top && needRight <= right && needBottom <= bottom
		every := quietEvery
		if changing {
			every = liveEvery
		}
		// The zoom came to rest, or the sharpness was changed: the picture is made again, changed or not.
		unsharp := c.unsharp()
		if covered && !unsharp && started.Sub(lastCapture) < every {
			continue
		}

		nextLeft, nextTop, nextRight, nextBottom := area(aheadReach, math.Ceil(leadDip*scale))
		if c.once {
			// A still is all the glass will ever show, so it takes the whole monitor: the pointer can go
			// anywhere on it. (Sized from the zoom, it covered little more than the glass, and moving
			// away showed backdrop.)
			nextLeft, nextTop, nextRight, nextBottom = int(monitor.Left), int(monitor.Top), int(monitor.Right), int(monitor.Bottom)
		}
		width, height := nextRight-nextLeft, nextBottom-nextTop
		if width <= 0 || height <= 0 {
			continue
		}
		if surface == nil || surface.Width < width || surface.Height < height {
			if surface != nil {
				surface.Close()
			}
			if surface, _ = newDIB(width, height); surface == nil {
				continue
			}
		}
		// Without CAPTUREBLT, which can make the pointer flicker at every copy. While DWM composes the
		// screen, as it always does since Windows 8, layered windows are in the copy anyway.
		procBitBlt.Call(surface.dc, 0, 0, uintptr(width), uintptr(height), screen, uintptr(nextLeft), uintptr(nextTop), srcCopy)
		procGdiFlush.Call()
		moved := !captured || nextLeft != left || nextTop != top || nextRight != right || nextBottom != bottom
		left, top, right, bottom = nextLeft, nextTop, nextRight, nextBottom
		lastCapture, captured = started, true
		if c.once {
			c.publish(surface, left, top, width, height, scale) // never compared, so never kept twice
			continue
		}
		changed := c.remember(surface, width, height)
		changing = changed && !moved
		if moved || changed || unsharp {
			c.publish(surface, left, top, width, height, scale)
		}
	}
}

// remember keeps a copy of the newest capture and says whether it differs from the one before.
func (c *capturer) remember(surface *dib, width, height int) bool {
	need := width * height * 4
	changed := len(c.last) != need
	if cap(c.last) < need {
		c.last = make([]byte, need)
	}
	c.last = c.last[:need]
	for y := 0; y < height; y++ {
		row := surface.Pixels[y*surface.Width*4 : y*surface.Width*4+width*4]
		kept := c.last[y*width*4 : (y+1)*width*4]
		if !changed && !bytes.Equal(row, kept) {
			changed = true
		}
		if changed {
			copy(kept, row)
		}
	}
	return changed
}

// sharpness is what the UI thread wants now.
func (c *capturer) sharpness() sharpness {
	return sharpness{math.Float64frombits(c.sharpZoom.Load()), int(c.sharpen.Load())}
}

// unsharp says whether the newest capture isn't magnified the way the UI thread wants now.
func (c *capturer) unsharp() bool {
	wanted := c.sharpness()
	return wanted.zoom > 0 && wanted != c.sharp
}

// magnify makes the sharp picture of a capture, on the graphics card if there is one.
func magnify(capture *render.Capture, how sharpness) {
	started, card := time.Now(), graphicsCard()
	var err error
	if card != nil {
		err = capture.Magnify(how.zoom, how.amount, card)
	} else {
		capture.Magnify(how.zoom, how.amount, nil)
	}
	if err != nil {
		loseGraphics(err)
	}
	if debugFile != nil {
		where := "the processor"
		if card != nil && err == nil {
			where = "the graphics card"
		}
		debugLog("magnified %dx%d at %.2f in %.1f ms on %s", capture.Width, capture.Height, how.zoom, float64(time.Since(started).Microseconds())/1000, where)
	}
}

// publish copies the captured rows into the back buffer and swaps it in as the newest capture.
func (c *capturer) publish(surface *dib, left, top, width, height int, scale float64) {
	back := c.back
	need := width * height * 4
	if cap(back.Pixels) < need {
		back.Pixels = make([]byte, need)
	}
	back.Pixels = back.Pixels[:need]
	for y := 0; y < height; y++ {
		copy(back.Pixels[y*width*4:(y+1)*width*4], surface.Pixels[y*surface.Width*4:])
	}
	back.Reset(render.Image{Pixels: back.Pixels, Width: width, Height: height}, left, top, scale)
	if c.sharp = c.sharpness(); c.sharp.zoom > 0 {
		magnify(back, c.sharp) // here, so it doesn't hold up a frame
	}

	c.mutex.Lock()
	c.back, c.ready = c.ready, back
	c.readyIsFresh = true
	c.mutex.Unlock()
	c.fresh.Store(true)
}
