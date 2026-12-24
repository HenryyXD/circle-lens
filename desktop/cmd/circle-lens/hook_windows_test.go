//go:build windows

package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"circlelens/internal/gesture"
)

// mouseScript is a watcher without a hook, which writes down what it asks for.
func mouseScript(button int32) (*mouseWatcher, func() string) {
	var asked []string
	w := &mouseWatcher{started: time.Now(), detector: gesture.New(2)}
	w.sideButton.Store(button)
	w.post = func(message, wParam uintptr) {
		asked = append(asked, fmt.Sprintf("%d:%d", message-wmApp, int32(wParam)))
	}
	w.replay = func(button int) { asked = append(asked, fmt.Sprintf("replay %d", button)) }
	w.anyButtonDown = func() bool { return false }
	return w, func() string { out := strings.Join(asked, ", "); asked = nil; return out }
}

func high(value int) uint32 { return uint32(uint16(int16(value))) << 16 }

func TestSideButtonWithTheWheelAsksForZoom(t *testing.T) {
	w, asked := mouseScript(5)
	w.lensOpen.Store(true) // the ordinary scroll would be reported too
	taken := []bool{
		w.onMouse(wmXButtonDown, &mouseHookInfo{MouseData: high(2)}),
		w.onMouse(wmMouseWheel, &mouseHookInfo{MouseData: high(120)}),
		w.onMouse(wmMouseWheel, &mouseHookInfo{MouseData: high(-240)}),
		w.onMouse(wmXButtonUp, &mouseHookInfo{MouseData: high(2)}),
	}
	if want := []bool{true, true, true, true}; fmt.Sprint(taken) != fmt.Sprint(want) {
		t.Errorf("swallowed %v, want %v", taken, want)
	}
	if got, want := asked(), "9:1, 9:-2"; got != want {
		t.Errorf("asked for %q, want %q", got, want)
	}
	if w.buttonsHeld != 0 {
		t.Errorf("%d buttons still count as held", w.buttonsHeld)
	}
}

func TestSideButtonWithTheLeftButtonAsksForTheLens(t *testing.T) {
	w, asked := mouseScript(4)
	for _, event := range []uint32{wmXButtonDown, wmLButtonDown, wmLButtonUp, wmXButtonUp} {
		if !w.onMouse(event, &mouseHookInfo{MouseData: high(1)}) {
			t.Errorf("event %#x reached the other apps", event)
		}
	}
	if got, want := asked(), fmt.Sprintf("2:%d", toggleFromMouse); got != want {
		t.Errorf("asked for %q, want %q", got, want)
	}
}

func TestSideButtonAloneIsClickedForReal(t *testing.T) {
	w, asked := mouseScript(5)
	w.onMouse(wmXButtonDown, &mouseHookInfo{MouseData: high(2)})
	w.onMouse(wmXButtonUp, &mouseHookInfo{MouseData: high(2)})
	if got := asked(); got != "replay 5" {
		t.Errorf("asked for %q, want the click back", got)
	}
	// The click it sends comes through the hook too, and must go on to the app.
	for _, event := range []uint32{wmXButtonDown, wmXButtonUp} {
		if w.onMouse(event, &mouseHookInfo{MouseData: high(2), ExtraInfo: replayTag}) {
			t.Errorf("our own click (%#x) was swallowed", event)
		}
	}
	if got := asked(); got != "" {
		t.Errorf("our own click asked for %q", got)
	}
}

func TestSideButtonOffLeavesTheMouseAlone(t *testing.T) {
	w, asked := mouseScript(0)
	for _, event := range []uint32{wmXButtonDown, wmMouseWheel, wmLButtonDown, wmLButtonUp, wmXButtonUp} {
		if w.onMouse(event, &mouseHookInfo{MouseData: high(2)}) {
			t.Errorf("event %#x was swallowed", event)
		}
	}
	if got := asked(); got != "" {
		t.Errorf("asked for %q", got)
	}
}

// Windows keeps a release from the hook when a UAC prompt or the lock screen takes the mouse in between.
func TestALostReleaseDoesNotStopTheGesture(t *testing.T) {
	w, _ := mouseScript(5)
	w.onMouse(wmLButtonDown, &mouseHookInfo{})
	w.onMouse(wmMouseMove, &mouseHookInfo{})
	if w.buttonsHeld != 0 {
		t.Errorf("%d buttons still count as held, with none down", w.buttonsHeld)
	}
}

func TestAButtonReallyHeldStillCounts(t *testing.T) {
	w, _ := mouseScript(5)
	w.anyButtonDown = func() bool { return true }
	w.onMouse(wmLButtonDown, &mouseHookInfo{})
	w.onMouse(wmMouseMove, &mouseHookInfo{})
	if w.buttonsHeld != 1 {
		t.Errorf("%d buttons count as held while dragging, want 1", w.buttonsHeld)
	}
}

// Windows never hears of a button the lens keeps for itself, so it can't say that one is down.
func TestAButtonTheLensKeepsStillCounts(t *testing.T) {
	w, _ := mouseScript(5)
	w.onMouse(wmXButtonDown, &mouseHookInfo{MouseData: high(2)})
	w.onMouse(wmMouseMove, &mouseHookInfo{})
	if w.buttonsHeld != 1 {
		t.Errorf("%d buttons count as held with the side button down, want 1", w.buttonsHeld)
	}
	w.onMouse(wmLButtonDown, &mouseHookInfo{})
	w.onMouse(wmXButtonUp, &mouseHookInfo{MouseData: high(2)})
	w.onMouse(wmMouseMove, &mouseHookInfo{})
	if w.buttonsHeld != 1 {
		t.Errorf("%d buttons count as held with the left button still down, want 1", w.buttonsHeld)
	}
}

// TestRealSideButton sends real mouse input through the real hook. A second hook, put in first so that
// Windows calls it last, records what gets past the lens and stops it there: nothing reaches the desktop.
// It takes the mouse for a moment, so it only runs when asked: CIRCLELENS_TEST_MOUSE=1.
func TestRealSideButton(t *testing.T) {
	if os.Getenv("CIRCLELENS_TEST_MOUSE") == "" {
		t.Skip("set CIRCLELENS_TEST_MOUSE=1 to send real mouse input")
	}
	if size := unsafe.Sizeof(mouseInput{}); size != 40 {
		t.Fatalf("INPUT is %d bytes, want 40", size)
	}
	const testTag = 0x54455354
	module, _, _ := procGetModuleHandle.Call(0)

	var mu sync.Mutex
	var passed, asked []string
	catch := syscall.NewCallback(func(code, wParam, lParam uintptr) uintptr {
		info := (*mouseHookInfo)(unsafe.Pointer(lParam))
		if int32(code) >= 0 && (info.ExtraInfo == testTag || info.ExtraInfo == replayTag) {
			mu.Lock()
			passed = append(passed, fmt.Sprintf("%x", wParam))
			mu.Unlock()
			return 1
		}
		next, _, _ := procCallNextHookEx.Call(0, code, wParam, lParam)
		return next
	})
	ready, thread := make(chan uintptr), uintptr(0)
	go func() {
		runtime.LockOSThread()
		id, _, _ := procGetCurrentThreadId.Call()
		hook, _, _ := procSetWindowsHookEx.Call(whMouseLL, catch, module, 0)
		if hook == 0 {
			id = 0
		}
		ready <- id
		var msg message
		for {
			if result, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0); int32(result) <= 0 {
				break
			}
		}
		procUnhookWindowsHookEx.Call(hook)
	}()
	if thread = <-ready; thread == 0 {
		t.Fatal("no hook")
	}
	defer procPostThreadMessage.Call(thread, wmQuit, 0, 0)

	w := startWatcher(0, module, 2)
	defer func() { w.stop(); watcher = nil }()
	w.post = func(message, wParam uintptr) {
		mu.Lock()
		asked = append(asked, fmt.Sprintf("%d:%d", message-wmApp, int32(wParam)))
		mu.Unlock()
	}
	w.sideButton.Store(5)

	const leftDown, leftUp, wheel = 0x0002, 0x0004, 0x0800
	send := func(flags uint32, data int32) {
		input := mouseInput{Type: inputMouse, MouseData: uint32(data), Flags: flags, ExtraInfo: testTag}
		if sent, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&input)), unsafe.Sizeof(input)); sent != 1 {
			t.Fatalf("SendInput: %v", err)
		}
	}
	check := func(what, wantPassed, wantAsked string) {
		t.Helper()
		time.Sleep(150 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		if got := strings.Join(passed, " "); got != wantPassed {
			t.Errorf("%s: %q got past the lens, want %q", what, got, wantPassed)
		}
		if got := strings.Join(asked, " "); got != wantAsked {
			t.Errorf("%s: asked for %q, want %q", what, got, wantAsked)
		}
		passed, asked = nil, nil
	}
	send(mouseEventXDown, 2)
	send(wheel, 120)
	send(wheel, -120)
	send(mouseEventXUp, 2)
	check("wheel", "", "9:1 9:-1")
	send(mouseEventXDown, 2)
	send(leftDown, 0)
	send(leftUp, 0)
	send(mouseEventXUp, 2)
	check("left click", "", "2:3")
	send(mouseEventXDown, 2)
	check("held alone", "", "")
	send(mouseEventXUp, 2)
	check("alone", "20b 20c", "")
	send(mouseEventXDown, 1)
	send(mouseEventXUp, 1)
	check("the other side button", "20b 20c", "")
	send(wheel, 120)
	check("a wheel with nothing held", "20a", "")
}
