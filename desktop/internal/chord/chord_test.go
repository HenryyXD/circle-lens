package chord

import "testing"

// hold presses side button 5 at time 0, with button 5 chosen.
func hold(t *testing.T) *Chord {
	t.Helper()
	c := &Chord{}
	if got := c.SideDown(5, 5, 0); got != (Result{Swallow: true}) {
		t.Fatalf("pressing the side button gave %+v, want it swallowed", got)
	}
	return c
}

func expect(t *testing.T, what string, got, want Result) {
	t.Helper()
	if got != want {
		t.Errorf("%s gave %+v, want %+v", what, got, want)
	}
}

func TestAPlainPressIsGivenBackOnRelease(t *testing.T) {
	c := hold(t)
	expect(t, "releasing it unused", c.SideUp(5), Result{Swallow: true, Replay: 5})
	expect(t, "a wheel after that", c.Wheel(120, 400), Result{})
}

func TestWheelWhileHeldZooms(t *testing.T) {
	c := hold(t)
	expect(t, "a notch up", c.Wheel(120, 10), Result{Swallow: true, Steps: 1})
	expect(t, "a notch down", c.Wheel(-120, 20), Result{Swallow: true, Steps: -1})
	expect(t, "two notches at once", c.Wheel(240, 30), Result{Swallow: true, Steps: 2})
	expect(t, "releasing it used", c.SideUp(5), Result{Swallow: true})
}

func TestSmoothWheelAddsUpToANotch(t *testing.T) {
	c := hold(t)
	for i := 0; i < 3; i++ {
		expect(t, "a quarter notch", c.Wheel(30, 10), Result{Swallow: true})
	}
	expect(t, "the last quarter", c.Wheel(30, 10), Result{Swallow: true, Steps: 1})
	c.Wheel(90, 10)
	expect(t, "turning back drops the part notch", c.Wheel(-30, 10), Result{Swallow: true})
	expect(t, "a full notch back", c.Wheel(-90, 10), Result{Swallow: true, Steps: -1})
}

func TestLeftClickWhileHeldToggles(t *testing.T) {
	c := hold(t)
	expect(t, "the left press", c.LeftDown(10), Result{Swallow: true, Toggle: true})
	expect(t, "the left release", c.LeftUp(), Result{Swallow: true})
	expect(t, "releasing the side button", c.SideUp(5), Result{Swallow: true})
	expect(t, "a normal click later", c.LeftDown(40), Result{})
	expect(t, "its release", c.LeftUp(), Result{})
}

func TestLeftReleaseIsSwallowedAfterTheSideButtonLetGo(t *testing.T) {
	c := hold(t)
	c.LeftDown(10)
	c.SideUp(5)
	expect(t, "the left release", c.LeftUp(), Result{Swallow: true})
}

func TestALeftButtonAlreadyDownIsLeftAlone(t *testing.T) {
	c := hold(t)
	expect(t, "releasing a left button pressed before", c.LeftUp(), Result{})
}

func TestOtherButtonsAndOffPassThrough(t *testing.T) {
	c := &Chord{}
	expect(t, "button 4 with 5 chosen", c.SideDown(4, 5, 0), Result{})
	expect(t, "its release", c.SideUp(4), Result{})
	expect(t, "button 5 with the option off", c.SideDown(5, 0, 20), Result{})
	expect(t, "its release", c.SideUp(5), Result{})
	c = hold(t)
	expect(t, "button 4 while 5 is held", c.SideDown(4, 5, 10), Result{})
	expect(t, "its release", c.SideUp(4), Result{})
	expect(t, "5 is still held", c.Wheel(120, 30), Result{Swallow: true, Steps: 1})
}

func TestChangingTheOptionWhileHeldStillPairsTheRelease(t *testing.T) {
	c := hold(t)
	expect(t, "button 4, now chosen, while 5 is held", c.SideDown(4, 4, 10), Result{})
	expect(t, "its release", c.SideUp(4), Result{})
	expect(t, "releasing 5", c.SideUp(5), Result{Swallow: true, Replay: 5})
}

func TestALostReleaseLetsTheMouseGo(t *testing.T) {
	c := hold(t)
	c.Wheel(120, 5000)
	expect(t, "a wheel in the hold", c.Wheel(120, 5000+staleAfter), Result{Swallow: true, Steps: 1})
	late := float64(5000 + 2*staleAfter + 1)
	expect(t, "a wheel long after", c.Wheel(120, late), Result{})
	expect(t, "a click long after", c.LeftDown(late), Result{})
	expect(t, "pressing it again", c.SideDown(5, 5, late+10), Result{Swallow: true})
	expect(t, "which works", c.Wheel(120, late+20), Result{Swallow: true, Steps: 1})
}

func TestALostReleaseDoesNotBlockTheOtherButton(t *testing.T) {
	c := hold(t)
	late := float64(staleAfter + 1)
	expect(t, "button 4, now chosen", c.SideDown(4, 4, late), Result{Swallow: true})
	expect(t, "its release", c.SideUp(4), Result{Swallow: true, Replay: 4})
}

// The release is lost (a UAC prompt took it), then the option changes: the next click is the app's, whole.
func TestPressAfterALostReleaseIsPassedWhole(t *testing.T) {
	for _, chosen := range []int{0, 4} {
		var c Chord
		c.SideDown(5, 5, 0)
		c.Wheel(120, 100)
		if got := c.SideDown(5, chosen, 200); got != (Result{}) {
			t.Errorf("chosen %d: down gave %+v, want nothing", chosen, got)
		}
		if got := c.SideUp(5); got != (Result{}) {
			t.Errorf("chosen %d: up gave %+v, want nothing", chosen, got)
		}
	}
}
