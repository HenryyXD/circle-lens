package main

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// refreshClock waits for the next refresh of the monitor the pointer is on. DwmFlush, the simpler way, was
// measured to return for only about every other refresh of a 155 Hz monitor while the lens is moving, and it
// knows no monitor. It stays as the fallback. Use it from one locked thread.
type refreshClock struct {
	monitor uintptr // the monitor it's for, opened or not
	open    bool
	retry   time.Time // when to try again to open it, after a wait failed
	event   waitForVerticalBlank
}

// The D3DKMT_ structures, from d3dkmthk.h.
type (
	openAdapterFromHdc struct {
		DC      uintptr
		Adapter uint32
		LUID    [2]uint32
		Source  uint32
	}
	waitForVerticalBlank struct{ Adapter, Device, Source uint32 }
	monitorInfoEx        struct {
		monitorInfo
		Device [32]uint16
	}
)

// wait returns at the next refresh of the monitor `at` is on.
func (c *refreshClock) wait(at point) {
	started := time.Now()
	if monitor, _, _ := procMonitorFromPoint.Call(pointArgument(at), monitorDefaultToNearest); monitor != c.monitor || !c.open && started.After(c.retry) {
		c.close()
		c.monitor = monitor
		c.open = c.openFor(monitor)
		c.retry = started.Add(2 * time.Second)
	}
	if c.open {
		if status, _, _ := procWaitForVerticalBlank.Call(uintptr(unsafe.Pointer(&c.event))); int32(status) < 0 {
			debugLog("waiting for the refresh failed (%#x): pacing by DwmFlush", uint32(status))
			c.close()
		}
	}
	if !c.open {
		procDwmFlush.Call()
	}
	// Either can return at once (screen off, composition paused): then pace by the clock instead.
	if elapsed := time.Since(started); elapsed < time.Millisecond {
		if c.open {
			// Also what a wait that began just before the refresh looks like: only skip to the next one.
			time.Sleep(3 * time.Millisecond)
		} else {
			time.Sleep(8*time.Millisecond - elapsed)
		}
	}
}

func (c *refreshClock) openFor(monitor uintptr) bool {
	if procOpenAdapterFromHdc.Find() != nil || procCloseAdapter.Find() != nil || procWaitForVerticalBlank.Find() != nil {
		return false
	}
	info := monitorInfoEx{}
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := procGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return false
	}
	dc, _, _ := procCreateDC.Call(0, uintptr(unsafe.Pointer(&info.Device[0])), 0, 0)
	if dc == 0 {
		return false
	}
	defer procDeleteDC.Call(dc)
	adapter := openAdapterFromHdc{DC: dc}
	status, _, _ := procOpenAdapterFromHdc.Call(uintptr(unsafe.Pointer(&adapter)))
	runtime.KeepAlive(&info)
	if int32(status) < 0 {
		debugLog("no refresh event for %s (%#x): pacing by DwmFlush", syscall.UTF16ToString(info.Device[:]), uint32(status))
		return false
	}
	c.event = waitForVerticalBlank{Adapter: adapter.Adapter, Source: adapter.Source}
	return true
}

func (c *refreshClock) close() {
	if c.open {
		procCloseAdapter.Call(uintptr(unsafe.Pointer(&c.event.Adapter)))
		c.open = false
	}
}
