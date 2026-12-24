//go:build windows

package main

// The gesture runs on its own OS thread. A low-level mouse hook holds up every mouse event on the
// system until it returns, so it must never wait behind the UI thread, which can stall for half a
// second while Direct3D starts. The hook thread only feeds the detector and posts messages to the UI.

import (
	"math"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"circlelens/internal/chord"
	"circlelens/internal/gesture"
)

type mouseWatcher struct {
	window   uintptr // the UI window that receives toggle and zoom messages
	threadID atomic.Uint32
	loops    atomic.Uint64 // float64 bits of the circles needed
	gap      atomic.Uint64 // float64 bits of the gap after an open or close, in seconds
	// holdUntil (milliseconds on this watcher's clock, as float64 bits): set by the UI thread when the
	// lens opens or closes some other way, so the gap follows that too.
	holdUntil atomic.Uint64
	// Set by the UI thread: Ctrl + wheel zooms only while the lens is open.
	lensOpen atomic.Bool
	// Set by the UI thread: the side button (4 or 5) that zooms and opens the lens while held, or 0.
	sideButton atomic.Int32
	started    time.Time

	post   func(message, wParam uintptr) // to the UI thread
	replay func(button int)              // clicks a side button for real, once this event is done with
	// anyButtonDown asks Windows whether a mouse button is down now.
	anyButtonDown func() bool

	// Owned by the hook thread.
	detector    *gesture.Detector
	buttonsHeld int
	chord       chord.Chord
}

var (
	watcher           *mouseWatcher
	mouseHookCallback = syscall.NewCallback(mouseHook) // made once: Windows callbacks are finite
)

// startWatcher installs the mouse hook on a new locked thread and returns once it is in place.
func startWatcher(window, module uintptr, loops float64) *mouseWatcher {
	w := &mouseWatcher{window: window, started: time.Now(), detector: gesture.New(loops)}
	w.loops.Store(math.Float64bits(loops))
	w.post = func(message, wParam uintptr) { procPostMessage.Call(window, message, wParam, 0) }
	w.replay = func(button int) {
		procPostThreadMessage.Call(uintptr(w.threadID.Load()), threadReplay, uintptr(button), 0)
	}
	w.anyButtonDown = anyMouseButtonDown
	watcher = w
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		id, _, _ := procGetCurrentThreadId.Call()
		w.threadID.Store(uint32(id))
		hook, _, _ := procSetWindowsHookEx.Call(whMouseLL, mouseHookCallback, module, 0)
		close(ready)
		var msg message
		for {
			if result, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0); int32(result) <= 0 {
				break
			}
			if msg.Message == threadReplay && msg.Hwnd == 0 {
				clickSideButton(int(msg.WParam))
			}
		}
		procUnhookWindowsHookEx.Call(hook)
	}()
	<-ready
	return w
}

func (w *mouseWatcher) stop() { procPostThreadMessage.Call(uintptr(w.threadID.Load()), wmQuit, 0, 0) }

func mouseHook(code, wParam, lParam uintptr) uintptr {
	// The hook hands a pointer to its MSLLHOOKSTRUCT in lParam; reading it is the documented contract.
	if int32(code) >= 0 && watcher != nil && watcher.onMouse(uint32(wParam), (*mouseHookInfo)(unsafe.Pointer(lParam))) {
		return 1 // swallowed (Ctrl + wheel while the lens is open, or the side button and what goes with it)
	}
	next, _, _ := procCallNextHookEx.Call(0, code, wParam, lParam)
	return next
}

// onMouse handles one mouse event. It must return quickly: anything slow is posted to the UI thread.
func (w *mouseWatcher) onMouse(event uint32, info *mouseHookInfo) bool {
	if info.ExtraInfo == replayTag {
		return false // our own click, on its way to the app
	}
	taken := w.onChord(event, info)
	switch event {
	case wmLButtonDown, wmRButtonDown, wmMButtonDown, wmXButtonDown:
		w.buttonsHeld++
		w.detector.Reset()
	case wmLButtonUp, wmRButtonUp, wmMButtonUp, wmXButtonUp:
		w.buttonsHeld = max(0, w.buttonsHeld-1)
	case wmMouseMove:
		// A release can be lost (a UAC prompt takes the mouse, say). Without this check the button would
		// count as held for good, and no circle would open the lens again.
		if w.buttonsHeld > 0 && !w.chord.Holding(float64(time.Since(w.started).Milliseconds())) && !w.anyButtonDown() {
			w.buttonsHeld = 0
		}
		w.detector.SetLoops(math.Float64frombits(w.loops.Load()))
		w.detector.SetGap(math.Float64frombits(w.gap.Load()))
		w.detector.Hold(math.Float64frombits(w.holdUntil.Load()))
		scale := monitorScale(info.Pt)
		now := float64(time.Since(w.started).Milliseconds())
		if found, _, _ := w.detector.Feed(float64(info.Pt.X)/scale, float64(info.Pt.Y)/scale, now, w.buttonsHeld > 0); found {
			procPostMessage.Call(w.window, messageToggle, toggleFromGesture, 0)
		}
	case wmMouseWheel:
		if taken {
			return true
		}
		if w.lensOpen.Load() && keyHeld(vkControl) {
			step := 1
			if int16(info.MouseData>>16) < 0 {
				step = -1
			}
			procPostMessage.Call(w.window, messageZoom, uintptr(step), 0)
			return true
		}
		if w.lensOpen.Load() {
			// How far it scrolled (120 a notch; finer for smooth wheels), and let the scroll through.
			procPostMessage.Call(w.window, messageScrolled, uintptr(abs16(info.MouseData>>16)), 0)
		}
	case wmMouseHWheel:
		if w.lensOpen.Load() {
			procPostMessage.Call(w.window, messageScrolled, uintptr(abs16(info.MouseData>>16)), 0)
		}
	}
	return taken
}

// onChord follows the side button held with the wheel or the left button, and reports whether to keep the
// event from the other apps.
func (w *mouseWatcher) onChord(event uint32, info *mouseHookInfo) bool {
	now := float64(time.Since(w.started).Milliseconds())
	side := int(info.MouseData>>16) + 3 // XBUTTON1 is mouse button 4, XBUTTON2 is 5
	var result chord.Result
	switch event {
	case wmXButtonDown:
		result = w.chord.SideDown(side, int(w.sideButton.Load()), now)
	case wmXButtonUp:
		result = w.chord.SideUp(side)
	case wmMouseWheel:
		result = w.chord.Wheel(int(int16(info.MouseData>>16)), now)
	case wmLButtonDown:
		result = w.chord.LeftDown(now)
	case wmLButtonUp:
		result = w.chord.LeftUp()
	}
	if result.Steps != 0 {
		w.post(messageMouseZoom, uintptr(result.Steps))
	}
	if result.Toggle {
		w.post(messageToggle, toggleFromMouse)
	}
	if result.Replay != 0 {
		w.replay(result.Replay)
	}
	return result.Swallow
}

// threadReplay asks the hook thread to click a side button (wParam: 4 or 5). It isn't sent from inside the
// hook, which would hold the mouse up until the click had gone through it.
const threadReplay = wmApp

// replayTag marks our own clicks, so the hook lets them through ("CLNS").
const replayTag = 0x434C4E53

func clickSideButton(button int) {
	data := uint32(button - 3)
	click := [2]mouseInput{
		{Type: inputMouse, MouseData: data, Flags: mouseEventXDown, ExtraInfo: replayTag},
		{Type: inputMouse, MouseData: data, Flags: mouseEventXUp, ExtraInfo: replayTag},
	}
	procSendInput.Call(uintptr(len(click)), uintptr(unsafe.Pointer(&click[0])), unsafe.Sizeof(click[0]))
}

func keyHeld(key int) bool {
	state, _, _ := procGetAsyncKeyState.Call(uintptr(key))
	return state&0x8000 != 0
}

// holdForGap starts the gap now: no circle counts until it has passed. Called from the UI thread.
func (w *mouseWatcher) holdForGap() {
	now := float64(time.Since(w.started).Milliseconds())
	w.holdUntil.Store(math.Float64bits(now + math.Float64frombits(w.gap.Load())*1000))
}

// abs16 is the size of a signed 16-bit wheel delta.
func abs16(value uint32) int {
	delta := int(int16(value))
	if delta < 0 {
		return -delta
	}
	return delta
}

// anyMouseButtonDown asks about the left, right, middle and two side buttons (VK_LBUTTON to VK_XBUTTON2).
func anyMouseButtonDown() bool {
	for _, button := range [...]int{0x01, 0x02, 0x04, 0x05, 0x06} {
		if keyHeld(button) {
			return true
		}
	}
	return false
}
