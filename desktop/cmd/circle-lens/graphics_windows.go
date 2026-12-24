//go:build windows

package main

// The sharp picture of a capture (render.Capture.Magnify) made on the graphics card, with Direct3D 11 compute
// shaders (magnify.hlsl). It is this fork's. Without a card that can do it, or once it fails, the processor
// makes the same picture. Only the capturer uses it, so nothing here can hold up a frame.

import (
	_ "embed"
	"fmt"
	"sync/atomic"
	"syscall"
	"unsafe"

	"circlelens/internal/render"
)

//go:embed magnify.hlsl
var shaderSource []byte

var (
	procD3D11CreateDevice = systemDLL("d3d11.dll").NewProc("D3D11CreateDevice")
	procD3DCompile        = systemDLL("d3dcompiler_47.dll").NewProc("D3DCompile")
)

// comObject is a COM object: its first field is the table of its methods.
type comObject struct{ methods *[128]uintptr }

// The methods used here, by their place in the table.
const (
	comRelease = 2

	blobPointer = 3
	blobSize    = 4

	deviceCreateBuffer        = 3
	deviceCreateTexture       = 5
	deviceCreateResourceView  = 7
	deviceCreateUnorderedView = 8
	deviceCreateComputeShader = 18

	contextMap               = 14
	contextUnmap             = 15
	contextDispatch          = 41
	contextCopyRegion        = 46
	contextUpdate            = 48
	contextSetResources      = 67
	contextSetUnorderedViews = 68
	contextSetShader         = 69
	contextSetConstants      = 71
	contextClearState        = 110
	contextFlush             = 111
)

//go:uintptrescapes
func (o *comObject) call(method int, args ...uintptr) uintptr {
	result, _, _ := syscall.SyscallN(o.methods[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return result
}

func (o *comObject) release() {
	if o != nil {
		o.call(comRelease)
	}
}

// failed is the error in the HRESULT of `what`, or nil.
func failed(what string, result uintptr) error {
	if int32(result) >= 0 {
		return nil
	}
	return fmt.Errorf("%s: %#x", what, uint32(result))
}

type graphics struct {
	device, context           *comObject
	across, down, sharpened   *comObject // the shaders
	constants                 *comObject
	taps                      gpuBuffer
	source, wide, soft, sharp gpuTexture // what goes in, and what comes out of each shader
	readable                  gpuTexture // the finished picture, where the processor can read it
	tapData                   []gpuTap
}

type gpuTap struct {
	at     [4]int32
	weight [4]float32
}

type gpuJob struct {
	inWidth, inHeight, outWidth, outHeight int32
	sharpen                                float32
	_                                      [3]float32
}

type gpuBuffer struct {
	buffer, view *comObject
	length       int
}

type gpuTexture struct {
	texture, view, unordered *comObject
	width, height            int
}

// How a texture is used: D3D11_USAGE, D3D11_BIND_FLAG and D3D11_CPU_ACCESS_FLAG.
type gpuUse struct{ usage, bind, access uint32 }

const (
	usageDynamic, usageStaging   = 2, 3
	bindConstants, bindResource  = 4, 8
	bindUnordered                = 128
	processorWrites              = 0x10000
	processorReads               = 0x20000
	mapRead, mapWriteDiscard     = 1, 4
	formatHalfFloats, formatByte = 10, 28 // four of each
)

var (
	useSource   = gpuUse{usageDynamic, bindResource, processorWrites}
	useStep     = gpuUse{0, bindResource | bindUnordered, 0}
	useReadable = gpuUse{usageStaging, 0, processorReads}
)

func newGraphics() (g *graphics, err error) {
	if err := procD3D11CreateDevice.Find(); err != nil {
		return nil, err
	}
	if err := procD3DCompile.Find(); err != nil {
		return nil, err
	}
	g = &graphics{}
	defer func() {
		if err != nil {
			g.close()
			g = nil
		}
	}()
	const hardware, level11, sdkVersion = 1, 0xb000, 7
	level := uint32(level11)
	result, _, _ := procD3D11CreateDevice.Call(0, hardware, 0, 0, uintptr(unsafe.Pointer(&level)), 1, sdkVersion,
		uintptr(unsafe.Pointer(&g.device)), 0, uintptr(unsafe.Pointer(&g.context)))
	if err = failed("D3D11CreateDevice", result); err != nil {
		return
	}
	for _, shader := range []struct {
		entry string
		to    **comObject
	}{{"across", &g.across}, {"down", &g.down}, {"sharpened", &g.sharpened}} {
		if *shader.to, err = g.compile(shader.entry); err != nil {
			return
		}
	}
	description := [6]uint32{uint32(unsafe.Sizeof(gpuJob{})), 0, bindConstants}
	err = failed("constants", g.device.call(deviceCreateBuffer, uintptr(unsafe.Pointer(&description)), 0, uintptr(unsafe.Pointer(&g.constants))))
	return
}

func (g *graphics) compile(entry string) (shader *comObject, err error) {
	var code, messages *comObject
	name, target := append([]byte(entry), 0), []byte("cs_5_0\x00")
	const optimise = 1 << 15
	result, _, _ := procD3DCompile.Call(uintptr(unsafe.Pointer(&shaderSource[0])), uintptr(len(shaderSource)), 0, 0, 0,
		uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&target[0])), optimise, 0, uintptr(unsafe.Pointer(&code)), uintptr(unsafe.Pointer(&messages)))
	defer code.release()
	defer messages.release()
	if err = failed("D3DCompile "+entry, result); err != nil {
		return nil, err
	}
	err = failed("shader "+entry, g.device.call(deviceCreateComputeShader, code.call(blobPointer), code.call(blobSize), 0, uintptr(unsafe.Pointer(&shader))))
	return shader, err
}

func (g *graphics) close() {
	g.releasePictures()
	for _, object := range []*comObject{g.constants, g.across, g.down, g.sharpened, g.context, g.device} {
		object.release()
	}
	*g = graphics{}
}

// releasePictures gives back what is as large as the lens. The next picture gets it again.
func (g *graphics) releasePictures() {
	for _, texture := range []*gpuTexture{&g.source, &g.wide, &g.soft, &g.sharp, &g.readable} {
		texture.release()
	}
	g.taps.release()
	g.tapData = nil
	if g.context != nil { // Direct3D only frees them once the work it has queued is sent
		g.context.call(contextClearState)
		g.context.call(contextFlush)
	}
}

func (b *gpuBuffer) release() {
	b.view.release()
	b.buffer.release()
	*b = gpuBuffer{}
}

func (t *gpuTexture) release() {
	t.unordered.release()
	t.view.release()
	t.texture.release()
	*t = gpuTexture{}
}

// fit makes the texture at least this large. Captures change a little in size as the pointer moves, so it
// grows in steps.
func (t *gpuTexture) fit(g *graphics, width, height int, format uint32, use gpuUse) error {
	if t.texture != nil && t.width >= width && t.height >= height {
		return nil
	}
	const step = 256
	width, height = (max(width, t.width)+step-1)/step*step, (max(height, t.height)+step-1)/step*step
	t.release()
	description := [11]uint32{uint32(width), uint32(height), 1, 1, format, 1, 0, use.usage, use.bind, use.access, 0}
	err := failed("texture", g.device.call(deviceCreateTexture, uintptr(unsafe.Pointer(&description)), 0, uintptr(unsafe.Pointer(&t.texture))))
	if err == nil && use.bind&bindResource != 0 {
		err = failed("texture view", g.device.call(deviceCreateResourceView, uintptr(unsafe.Pointer(t.texture)), 0, uintptr(unsafe.Pointer(&t.view))))
	}
	if err == nil && use.bind&bindUnordered != 0 {
		err = failed("texture output", g.device.call(deviceCreateUnorderedView, uintptr(unsafe.Pointer(t.texture)), 0, uintptr(unsafe.Pointer(&t.unordered))))
	}
	if err != nil {
		t.release()
		return err
	}
	t.width, t.height = width, height
	return nil
}

func (b *gpuBuffer) fit(g *graphics, length int) error {
	if b.buffer != nil && b.length >= length {
		return nil
	}
	b.release()
	const structured = 0x40
	size := uint32(unsafe.Sizeof(gpuTap{}))
	length += 512
	description := [6]uint32{uint32(length) * size, 0, bindResource, 0, structured, size}
	err := failed("taps", g.device.call(deviceCreateBuffer, uintptr(unsafe.Pointer(&description)), 0, uintptr(unsafe.Pointer(&b.buffer))))
	if err == nil {
		err = failed("taps view", g.device.call(deviceCreateResourceView, uintptr(unsafe.Pointer(b.buffer)), 0, uintptr(unsafe.Pointer(&b.view))))
	}
	if err != nil {
		b.release()
		return err
	}
	b.length = length
	return nil
}

// rows calls `copyRow` with each of the first rows of the texture, in memory the processor can use.
func (t *gpuTexture) rows(g *graphics, access uintptr, width, height int, copyRow func(y int, row []byte)) error {
	var mapped struct {
		data       *byte
		row, depth uint32
	}
	if err := failed("Map", g.context.call(contextMap, uintptr(unsafe.Pointer(t.texture)), 0, access, 0, uintptr(unsafe.Pointer(&mapped)))); err != nil {
		return err
	}
	for y := 0; y < height; y++ {
		copyRow(y, unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(mapped.data), y*int(mapped.row))), width*4))
	}
	g.context.call(contextUnmap, uintptr(unsafe.Pointer(t.texture)), 0)
	return nil
}

// run runs a shader over width x height pixels of `to`, from the source and the step before.
func (g *graphics) run(shader *comObject, before, to *gpuTexture, width, height int) {
	inputs := [3]*comObject{g.taps.view, g.source.view, before.view}
	var none [3]*comObject
	g.context.call(contextSetResources, 0, 3, uintptr(unsafe.Pointer(&inputs)))
	g.context.call(contextSetUnorderedViews, 0, 1, uintptr(unsafe.Pointer(&to.unordered)), 0)
	g.context.call(contextSetConstants, 0, 1, uintptr(unsafe.Pointer(&g.constants)))
	g.context.call(contextSetShader, uintptr(unsafe.Pointer(shader)), 0, 0)
	g.context.call(contextDispatch, uintptr((width+7)/8), uintptr((height+7)/8), 1)
	g.context.call(contextSetUnorderedViews, 0, 1, uintptr(unsafe.Pointer(&none)), 0) // it is read next
	g.context.call(contextSetResources, 0, 3, uintptr(unsafe.Pointer(&none)))
}

// Enlarge does the job on the graphics card and waits for it.
func (g *graphics) Enlarge(job *render.Enlargement) error {
	source, out := &job.Source, &job.Out
	for _, texture := range []struct {
		*gpuTexture
		width, height int
		format        uint32
		use           gpuUse
	}{
		{&g.source, source.Width, source.Height, formatByte, useSource},
		{&g.wide, out.Width, source.Height, formatHalfFloats, useStep},
		{&g.soft, out.Width, out.Height, formatByte, useStep},
		{&g.sharp, out.Width, out.Height, formatByte, useStep},
		{&g.readable, out.Width, out.Height, formatByte, useReadable},
	} {
		if err := texture.fit(g, texture.width, texture.height, texture.format, texture.use); err != nil {
			return err
		}
	}
	if err := g.taps.fit(g, len(job.Columns)+len(job.Rows)); err != nil {
		return err
	}

	err := g.source.rows(g, mapWriteDiscard, source.Width, source.Height, func(y int, row []byte) {
		copy(row, source.Pixels[y*source.Width*4:])
	})
	if err != nil {
		return err
	}
	g.tapData = g.tapData[:0]
	for _, taps := range [][]render.Tap{job.Columns, job.Rows} {
		for i := range taps {
			var tap gpuTap
			for k := range tap.at {
				tap.at[k], tap.weight[k] = int32(taps[i].At[k]), float32(taps[i].Weight[k])/render.TapOne
			}
			g.tapData = append(g.tapData, tap)
		}
	}
	box := [6]uint32{0, 0, 0, uint32(len(g.tapData)) * uint32(unsafe.Sizeof(gpuTap{})), 1, 1} // left, top, front, right, bottom, back
	g.context.call(contextUpdate, uintptr(unsafe.Pointer(g.taps.buffer)), 0, uintptr(unsafe.Pointer(&box)), uintptr(unsafe.Pointer(&g.tapData[0])), 0, 0)
	constants := gpuJob{inWidth: int32(source.Width), inHeight: int32(source.Height), outWidth: int32(out.Width), outHeight: int32(out.Height),
		sharpen: float32(job.Sharpen) / 256}
	g.context.call(contextUpdate, uintptr(unsafe.Pointer(g.constants)), 0, 0, uintptr(unsafe.Pointer(&constants)), 0, 0)

	g.run(g.across, &g.source, &g.wide, out.Width, source.Height)
	g.run(g.down, &g.wide, &g.soft, out.Width, out.Height)
	finished := &g.soft
	if job.Sharpen != 0 {
		g.run(g.sharpened, &g.soft, &g.sharp, out.Width, out.Height)
		finished = &g.sharp
	}
	box = [6]uint32{0, 0, 0, uint32(out.Width), uint32(out.Height), 1}
	g.context.call(contextCopyRegion, uintptr(unsafe.Pointer(g.readable.texture)), 0, 0, 0, 0, uintptr(unsafe.Pointer(finished.texture)), 0, uintptr(unsafe.Pointer(&box)))
	return g.readable.rows(g, mapRead, out.Width, out.Height, func(y int, row []byte) {
		copy(out.Pixels[y*out.Width*4:(y+1)*out.Width*4], row)
	})
}

// The graphics card in use, for the capturer: one for the whole run of the app.
var (
	graphicsReady   atomic.Pointer[graphics]
	graphicsStarted atomic.Bool // it is being set up, is ready, or can't be used
	graphicsWorked  atomic.Bool // it has been ready before
	graphicsLost    atomic.Bool // it worked and then failed (a driver update, say)
	setUpGraphics   = newGraphics
)

// graphicsCard is the graphics card, or nil if there is none or it isn't ready. Setting it up takes a few
// tenths of a second, so the first call starts that and doesn't wait.
func graphicsCard() *graphics {
	if card := graphicsReady.Load(); card != nil {
		return card
	}
	if graphicsStarted.CompareAndSwap(false, true) {
		go func() {
			card, err := setUpGraphics()
			if err != nil {
				debugLog("graphics card not used: %v", err)
				graphicsLost.Store(graphicsWorked.Load()) // the driver may not be back yet
				return
			}
			graphicsWorked.Store(true)
			graphicsReady.Store(card)
		}()
	}
	return nil
}

// loseGraphics gives up on a card that failed, until the lens next opens.
func loseGraphics(err error) {
	debugLog("graphics card failed: %v", err)
	if card := graphicsReady.Swap(nil); card != nil {
		card.close()
	}
	graphicsLost.Store(true)
}

// retryGraphics is for when the lens opens: a card that worked before gets another chance.
func retryGraphics() {
	if graphicsLost.CompareAndSwap(true, false) {
		graphicsStarted.Store(false)
	}
}
