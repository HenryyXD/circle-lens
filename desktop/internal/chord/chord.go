// Package chord reads a mouse's side button held down as a modifier for the lens: with the wheel it zooms,
// with the left button it opens or closes the lens. Everything in a chord is kept from the other apps; a
// side button pressed and released on its own is given back, so Back and Forward still work.
package chord

// notch is one step of an ordinary wheel; smooth wheels send parts of it.
const notch = 120

// staleAfter (milliseconds): a hold this long since it was last used stops counting. Windows can keep the
// release from the hook (a UAC prompt, the lock screen), and the wheel must not stay taken because of it.
const staleAfter = 10_000

// Result is what to do with one mouse event.
type Result struct {
	// Swallow keeps the event from the other apps.
	Swallow bool
	// Steps is how far to zoom: notches up, or down if negative.
	Steps int
	// Toggle opens or closes the lens.
	Toggle bool
	// Replay is the side button (4 or 5) to click for real, now that it was released unused, or 0.
	Replay int
}

// Chord follows one mouse. Times are in milliseconds, on any clock.
type Chord struct {
	held      int // the side button being held, or 0
	used      bool
	leftTaken bool // the left button's press was swallowed, so its release must be too
	wheel     int  // what has been scrolled towards the next notch
	last      float64
}

func (c *Chord) active(now float64) bool { return c.held != 0 && now-c.last <= staleAfter }

// Holding tells whether a button kept from the other apps is still down.
func (c *Chord) Holding(now float64) bool { return c.active(now) || c.leftTaken }

// SideDown is a side button (4 or 5) pressed; chosen is the one the lens uses, or 0 for none.
func (c *Chord) SideDown(button, chosen int, now float64) Result {
	if button == c.held {
		c.held = 0 // its release was lost (a UAC prompt took it, say)
	}
	if button != chosen || c.active(now) {
		return Result{}
	}
	c.held, c.used, c.wheel, c.last = button, false, 0, now
	return Result{Swallow: true}
}

// SideUp is a side button released.
func (c *Chord) SideUp(button int) Result {
	if button != c.held {
		return Result{}
	}
	c.held = 0
	if c.used {
		return Result{Swallow: true}
	}
	return Result{Swallow: true, Replay: button}
}

// Wheel is the wheel turned by delta (120 a notch, negative towards the user).
func (c *Chord) Wheel(delta int, now float64) Result {
	if !c.active(now) {
		return Result{}
	}
	c.used, c.last = true, now
	if (delta < 0) != (c.wheel < 0) {
		c.wheel = 0
	}
	c.wheel += delta
	steps := c.wheel / notch
	c.wheel -= steps * notch
	return Result{Swallow: true, Steps: steps}
}

// LeftDown is the left button pressed.
func (c *Chord) LeftDown(now float64) Result {
	c.leftTaken = c.active(now)
	if !c.leftTaken {
		return Result{}
	}
	c.used, c.last = true, now
	return Result{Swallow: true, Toggle: true}
}

// LeftUp is the left button released.
func (c *Chord) LeftUp() Result {
	taken := c.leftTaken
	c.leftTaken = false
	return Result{Swallow: taken}
}
