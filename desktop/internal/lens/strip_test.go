package lens

import "testing"

func TestStripHalfFitsTheMonitor(t *testing.T) {
	for _, c := range []struct{ width, height, scale, monitorWidth, monitorHeight, halfWidth, halfHeight float64 }{
		{1400, 350, 1, 2560, 1440, 700, 175},
		{1400, 350, 1.5, 1920, 1080, 960, 262},
		{2400, 800, 1, 1366, 768, 683, 384},
		{10, 10, 1, 2560, 1440, 25, 25},
	} {
		w, h := StripHalf(c.width, c.height, c.scale, c.monitorWidth, c.monitorHeight)
		if w != c.halfWidth || h != c.halfHeight {
			t.Errorf("%+v gave %v by %v", c, w, h)
		}
	}
}

func TestStripResizeCountsFromWhatShows(t *testing.T) {
	for _, c := range []struct{ size, step, monitor, want float64 }{
		{1400, 100, 2560, 1500},
		{1400, -100, 2560, 1300},
		{2350, 100, 2560, 2400},  // the most
		{450, -100, 2560, 400},   // the least
		{1900, 100, 1920, 1920},  // the monitor's width
		{2400, -100, 1920, 1820}, // one press shows
		{2200, 100, 1920, 2200},  // already as wide as it goes: the choice is kept
		{2200, 0, 1920, 2200},    // the other side changed
		{400, -100, 300, 400},    // a monitor smaller than the least
	} {
		if got := StripResize(c.size, c.step, 400, 2400, c.monitor); got != c.want {
			t.Errorf("%v %+v on %v: got %v, want %v", c.size, c.step, c.monitor, got, c.want)
		}
	}
}
