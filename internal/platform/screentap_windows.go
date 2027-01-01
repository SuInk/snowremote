package platform

import (
	"errors"
	"fmt"
	"hash/maphash"
	"log"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"anyremote/internal/protocol"
)

// The screen by way of the graphics card (DXGI desktop duplication): Windows hands over each new
// picture of a display in the card's memory, where it is also cut, made smaller and turned into
// NV12, so that only what the encoder takes comes to the processor. Doing all that on the
// processor, as grab and scaledPixels do, takes longer for a 4K screen than a picture may take.
//
// What this can't do goes the old way: a window under another one, a picture across two displays, a
// card without Direct3D 10, a large display without a card.

var (
	dxgiDLL        = windows.NewLazySystemDLL("dxgi.dll")
	d3dcompilerDLL = windows.NewLazySystemDLL("d3dcompiler_47.dll")

	pCreateDXGIFactory1 = dxgiDLL.NewProc("CreateDXGIFactory1")
	pD3DCompile         = d3dcompilerDLL.NewProc("D3DCompile")

	iidIDXGIFactory1   = windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	iidIDXGIOutput1    = windows.GUID{Data1: 0x00cddea8, Data2: 0x939b, Data3: 0x4b83, Data4: [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}}
	iidID3D11Texture2D = windows.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
)

// Methods by their places in the interfaces' tables.
const (
	factoryEnumAdapters1   = 12
	adapterEnumOutputs     = 7
	adapterGetDesc         = 8
	outputGetDesc          = 7
	output1DuplicateOutput = 22

	dupAcquireNextFrame = 8
	dupReleaseFrame     = 14

	deviceCreateBuffer       = 3
	deviceCreateTexture2D    = 5
	deviceCreateSRV          = 7
	deviceCreateRTV          = 9
	deviceCreateVertexShader = 12
	deviceCreatePixelShader  = 15

	ctxPSSetShaderResources = 8
	ctxPSSetShader          = 9
	ctxVSSetShader          = 11
	ctxDraw                 = 13
	ctxMap                  = 14
	ctxUnmap                = 15
	ctxPSSetConstantBuffers = 16
	ctxIASetTopology        = 24
	ctxOMSetRenderTargets   = 33
	ctxRSSetViewports       = 44
	ctxCopyResource         = 47
	ctxUpdateSubresource    = 48

	texture2DGetDesc = 10

	blobGetPointer = 3
	blobGetSize    = 4
)

const (
	dxgiRGBA8 = 28
	dxgiRG8   = 49
	dxgiR8    = 61
	dxgiBGRA8 = 87

	d3dBindConstant = 0x4
	d3dBindShader   = 0x8
	d3dBindTarget   = 0x20
	d3dUsageStaging = 3
	d3dCPURead      = 0x20000

	dxgiWaitTimeout = 0x887a0027
)

type d3dTextureDesc struct {
	width, height, mips, layers, format uint32
	samples, sampleQuality              uint32
	usage, bind, cpu, misc              uint32
}

// screenShaders make NV12 of a part of the display, the same as averageRows and toNV12 do.
const screenShaders = `
cbuffer Cut : register(b0) {
	int2 from; int2 size; // the part, in the display's pixels
	int2 to;              // what it becomes
	int turn; int unused; // quarter turns the display makes of what it is given
	int4 seen;            // black outside of this: left, top, right, bottom
	int4 cursor;          // left, top, width, height
};
Texture2D<float4> screen : register(t0);
Texture2D<float4> onBlack : register(t1);
Texture2D<float4> onWhite : register(t2);

float4 corner(uint i : SV_VertexID) : SV_Position {
	return float4(float2((i << 1) & 2, i & 2) * float2(2, -2) + float2(-1, 1), 0, 1);
}

float3 pixel(int2 p) {
	p += from;
	if (any(p < seen.xy) || any(p >= seen.zw)) return 0;
	int2 s = p;
	if (turn != 0) {
		uint w, h;
		screen.GetDimensions(w, h);
		if (turn == 1) s = int2(p.y, h - 1 - p.x);
		else if (turn == 2) s = int2(w - 1 - p.x, h - 1 - p.y);
		else s = int2(w - 1 - p.y, p.x);
	}
	float3 c = screen.Load(int3(s, 0)).rgb;
	int2 q = p - cursor.xy;
	if (all(q >= 0) && all(q < cursor.zw)) {
		// What a pointer does to a pixel is between what it does to black and to white.
		float3 b = onBlack.Load(int3(q, 0)).rgb, w = onWhite.Load(int3(q, 0)).rgb;
		c = saturate(b + c * (w - b));
	}
	return c;
}

float4 fit(float4 at : SV_Position) : SV_Target {
	int2 p = int2(at.xy);
	if (all(size == to)) return float4(pixel(p), 1);
	float2 one = float2(size) / float2(to), a = p * one, b = a + one;
	int2 first = int2(floor(a + 0.002)), last = int2(ceil(b - 0.002));
	float3 sum = 0;
	float total = 0;
	[loop] for (int y = first.y; y < last.y; y++) {
		float wy = min(b.y, y + 1) - max(a.y, y);
		[loop] for (int x = first.x; x < last.x; x++) {
			float w = wy * (min(b.x, x + 1) - max(a.x, x));
			sum += w * pixel(int2(x, y));
			total += w;
		}
	}
	return float4(sum / total, 1);
}

float4 luma(float4 at : SV_Position) : SV_Target {
	float3 c = screen.Load(int3(at.xy, 0)).rgb;
	return (dot(c, float3(11966, 40254, 4064)) / 65536 * 255 + 16) / 255;
}

float4 chroma(float4 at : SV_Position) : SV_Target {
	int3 p = int3(int2(at.xy) * 2, 0);
	float3 c = screen.Load(p).rgb + screen.Load(p + int3(1, 0, 0)).rgb +
		screen.Load(p + int3(0, 1, 0)).rgb + screen.Load(p + int3(1, 1, 0)).rgb;
	return float4((dot(c, float3(-6596, -22189, 28784)) / 262144 * 255 + 128) / 255,
		(dot(c, float3(28784, -26145, -2639)) / 262144 * 255 + 128) / 255, 0, 1);
}
`

type screenCut struct {
	from, size, to [2]int32
	turn, _        int32
	seen, cursor   [4]int32
}

func shaderCode(entry, target string) ([]byte, error) {
	if err := pD3DCompile.Find(); err != nil {
		return nil, err
	}
	src := []byte(screenShaders)
	e, t := append([]byte(entry), 0), append([]byte(target), 0)
	var code, msg uintptr
	hr, _, _ := pD3DCompile.Call(uintptr(unsafe.Pointer(&src[0])), uintptr(len(src)), 0, 0, 0,
		uintptr(unsafe.Pointer(&e[0])), uintptr(unsafe.Pointer(&t[0])), 0, 0, uintptr(unsafe.Pointer(&code)), uintptr(unsafe.Pointer(&msg)))
	defer comFree(&code)
	defer comFree(&msg)
	text := func(b uintptr) []byte {
		return append([]byte(nil), unsafe.Slice((*byte)(nativePtr(comCall(b, blobGetPointer))), int(comCall(b, blobGetSize)))...)
	}
	if comFailed(hr) {
		if msg != 0 {
			return nil, fmt.Errorf("shader %s: %s", entry, text(msg))
		}
		return nil, hrErr("shader "+entry, hr)
	}
	return text(code), nil
}

var shaderCodes = sync.OnceValues(func() (map[string][]byte, error) {
	out := map[string][]byte{}
	for entry, target := range map[string]string{"corner": "vs_4_0", "fit": "ps_4_0", "luma": "ps_4_0", "chroma": "ps_4_0"} {
		b, err := shaderCode(entry, target)
		if err != nil {
			return nil, err
		}
		out[entry] = b
	}
	return out, nil
})

// d3dCard is a Direct3D 11 device with the shaders on it. One user at a time.
type d3dCard struct {
	dev, ctx                  uintptr
	corner, fit, luma, chroma uintptr
}

// open makes the device: on an adapter, or without one on the processor (Windows' WARP), for tests.
func (c *d3dCard) open(adapter uintptr) error {
	if err := pD3D11CreateDevice.Find(); err != nil {
		return err
	}
	codes, err := shaderCodes()
	if err != nil {
		return err
	}
	const unknown, warp, sdk = 0, 5, 7
	kind := uintptr(unknown)
	if adapter == 0 {
		kind = warp
	}
	levels := []uint32{0xb000, 0xa100, 0xa000} // 11.0 to 10.0
	if hr, _, _ := pD3D11CreateDevice.Call(adapter, kind, 0, 0, uintptr(unsafe.Pointer(&levels[0])), uintptr(len(levels)), sdk,
		uintptr(unsafe.Pointer(&c.dev)), 0, uintptr(unsafe.Pointer(&c.ctx))); comFailed(hr) {
		return hrErr("D3D11CreateDevice", hr)
	}
	for entry, into := range map[string]*uintptr{"corner": &c.corner, "fit": &c.fit, "luma": &c.luma, "chroma": &c.chroma} {
		create := deviceCreatePixelShader
		if entry == "corner" {
			create = deviceCreateVertexShader
		}
		b := codes[entry]
		if hr := comCall(c.dev, create, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, uintptr(unsafe.Pointer(into))); comFailed(hr) {
			return hrErr("shader "+entry, hr)
		}
	}
	return nil
}

func (c *d3dCard) close() {
	for _, p := range []*uintptr{&c.corner, &c.fit, &c.luma, &c.chroma, &c.ctx, &c.dev} {
		comFree(p)
	}
}

// d3dTexture is a picture on the card with what the shaders read (view) or write (target) it by.
type d3dTexture struct {
	tex, view, target uintptr
	w, h              int
	turn              int // quarter turns a display makes of it (screenTap)
}

func (t *d3dTexture) free() {
	comFree(&t.view)
	comFree(&t.target)
	comFree(&t.tex)
	t.w, t.h = 0, 0
}

// texture makes t w×h unless it is.
func (c *d3dCard) texture(t *d3dTexture, w, h int, format, bind uint32) error {
	if t.tex != 0 && t.w == w && t.h == h {
		return nil
	}
	t.free()
	d := d3dTextureDesc{width: uint32(w), height: uint32(h), mips: 1, layers: 1, format: format, samples: 1, bind: bind}
	if bind == 0 {
		d.usage, d.cpu = d3dUsageStaging, d3dCPURead
	}
	if hr := comCall(c.dev, deviceCreateTexture2D, uintptr(unsafe.Pointer(&d)), 0, uintptr(unsafe.Pointer(&t.tex))); comFailed(hr) {
		return hrErr("CreateTexture2D", hr)
	}
	if bind&d3dBindShader != 0 {
		if hr := comCall(c.dev, deviceCreateSRV, t.tex, 0, uintptr(unsafe.Pointer(&t.view))); comFailed(hr) {
			t.free()
			return hrErr("CreateShaderResourceView", hr)
		}
	}
	if bind&d3dBindTarget != 0 {
		if hr := comCall(c.dev, deviceCreateRTV, t.tex, 0, uintptr(unsafe.Pointer(&t.target))); comFailed(hr) {
			t.free()
			return hrErr("CreateRenderTargetView", hr)
		}
	}
	t.w, t.h = w, h
	return nil
}

// upload fills a texture with BGRA pixels.
func (c *d3dCard) upload(t *d3dTexture, pix []byte) {
	comCall(c.ctx, ctxUpdateSubresource, t.tex, 0, 0, uintptr(unsafe.Pointer(&pix[0])), uintptr(t.w*4), 0)
}

// nv12Maker makes the NV12 pictures of one stream on a card.
type nv12Maker struct {
	cut                uintptr // the shaders' numbers, a buffer
	small, y, uv       d3dTexture
	readY, readUV      d3dTexture
	black, white       d3dTexture // the pointer, drawn on each
	pointer            uintptr    // which it is (HCURSOR)
	hotX, hotY         int
	pointerW, pointerH int
	out, spare         []byte
	lent               bool // someone still reads out: the next picture goes into spare
}

func (m *nv12Maker) close() {
	comFree(&m.cut)
	for _, t := range []*d3dTexture{&m.small, &m.y, &m.uv, &m.readY, &m.readUV, &m.black, &m.white} {
		t.free()
	}
	m.pointer = 0
}

// picture is from at dw×dh, both even: black outside of seen, with the pointer when it is given (where
// its hot spot is, on the display). The result is good until the next,
// or with lent set until the one after that.
func (m *nv12Maker) picture(c *d3dCard, src *d3dTexture, from, seen fitRect, dw, dh int, pointer uintptr, px, py int) ([]byte, error) {
	k := screenCut{from: [2]int32{int32(from.x), int32(from.y)}, size: [2]int32{int32(from.w), int32(from.h)},
		to: [2]int32{int32(dw), int32(dh)}, turn: int32(src.turn), seen: [4]int32{int32(seen.x), int32(seen.y), int32(seen.x + seen.w), int32(seen.y + seen.h)}}
	if from.w-dw < 2 && from.h-dh < 2 { // only made even, as in scaledPixels
		k.size = k.to
	}
	if pointer != 0 {
		if pointer != m.pointer {
			m.pointer, m.pointerW = pointer, 0
			if err := m.loadPointer(c, pointer); err != nil {
				log.Printf("Windows 图形: 画不了鼠标指针：%v", err)
			}
		}
		k.cursor = [4]int32{int32(px - m.hotX), int32(py - m.hotY), int32(m.pointerW), int32(m.pointerH)}
		if m.pointerW == 0 {
			k.cursor = [4]int32{}
		}
	}
	if m.cut == 0 {
		type bufferDesc struct{ size, usage, bind, cpu, misc, stride uint32 }
		d := bufferDesc{size: uint32(unsafe.Sizeof(k)), bind: d3dBindConstant}
		if hr := comCall(c.dev, deviceCreateBuffer, uintptr(unsafe.Pointer(&d)), 0, uintptr(unsafe.Pointer(&m.cut))); comFailed(hr) {
			return nil, hrErr("CreateBuffer", hr)
		}
	}
	comCall(c.ctx, ctxUpdateSubresource, m.cut, 0, 0, uintptr(unsafe.Pointer(&k)), 0, 0)
	for _, t := range []struct {
		t            *d3dTexture
		w, h         int
		format, bind uint32
	}{
		{&m.small, dw, dh, dxgiRGBA8, d3dBindShader | d3dBindTarget},
		{&m.y, dw, dh, dxgiR8, d3dBindTarget}, {&m.uv, dw / 2, dh / 2, dxgiRG8, d3dBindTarget},
		{&m.readY, dw, dh, dxgiR8, 0}, {&m.readUV, dw / 2, dh / 2, dxgiRG8, 0},
	} {
		if err := c.texture(t.t, t.w, t.h, t.format, t.bind); err != nil {
			return nil, err
		}
	}

	const triangles = 4
	comCall(c.ctx, ctxIASetTopology, triangles)
	comCall(c.ctx, ctxVSSetShader, c.corner, 0, 0)
	comCall(c.ctx, ctxPSSetConstantBuffers, 0, 1, uintptr(unsafe.Pointer(&m.cut)))
	draw := func(shader uintptr, to *d3dTexture, views [3]uintptr) {
		var none [3]uintptr // what is read may have been written just before
		comCall(c.ctx, ctxPSSetShaderResources, 0, 3, uintptr(unsafe.Pointer(&none)))
		comCall(c.ctx, ctxOMSetRenderTargets, 1, uintptr(unsafe.Pointer(&to.target)), 0)
		comCall(c.ctx, ctxPSSetShaderResources, 0, 3, uintptr(unsafe.Pointer(&views)))
		port := [6]float32{0, 0, float32(to.w), float32(to.h), 0, 1}
		comCall(c.ctx, ctxRSSetViewports, 1, uintptr(unsafe.Pointer(&port)))
		comCall(c.ctx, ctxPSSetShader, shader, 0, 0)
		comCall(c.ctx, ctxDraw, 3, 0)
	}
	draw(c.fit, &m.small, [3]uintptr{src.view, m.black.view, m.white.view})
	draw(c.luma, &m.y, [3]uintptr{m.small.view})
	draw(c.chroma, &m.uv, [3]uintptr{m.small.view})
	comCall(c.ctx, ctxCopyResource, m.readY.tex, m.y.tex)
	comCall(c.ctx, ctxCopyResource, m.readUV.tex, m.uv.tex)

	if m.lent {
		m.out, m.spare, m.lent = m.spare, m.out, false
	}
	if n := dw * dh * 3 / 2; cap(m.out) < n {
		m.out = make([]byte, n)
	} else {
		m.out = m.out[:n]
	}
	if err := c.read(&m.readY, dw, m.out); err != nil {
		return nil, err
	}
	if err := c.read(&m.readUV, dw, m.out[dw*dh:]); err != nil {
		return nil, err
	}
	return m.out, nil
}

// read copies a texture's rows of n bytes, one after the other.
func (c *d3dCard) read(t *d3dTexture, n int, out []byte) error {
	const forReading = 1
	var at struct {
		p             uintptr
		pitch, layers uint32
	}
	if hr := comCall(c.ctx, ctxMap, t.tex, 0, forReading, 0, uintptr(unsafe.Pointer(&at))); comFailed(hr) {
		return hrErr("Map", hr)
	}
	defer comCall(c.ctx, ctxUnmap, t.tex, 0)
	pitch := int(at.pitch)
	src := unsafe.Slice((*byte)(nativePtr(at.p)), pitch*(t.h-1)+n)
	for y := range t.h {
		copy(out[y*n:(y+1)*n], src[y*pitch:])
	}
	return nil
}

func (m *nv12Maker) loadPointer(c *d3dCard, cursor uintptr) error {
	w, h, hx, hy, ok := cursorSize(cursor)
	if !ok {
		return errors.New("no size")
	}
	black, white, err := drawPointerTwice(cursor, w, h)
	if err != nil {
		return err
	}
	for _, t := range []struct {
		t   *d3dTexture
		pix []byte
	}{{&m.black, black}, {&m.white, white}} {
		if err := c.texture(t.t, w, h, dxgiBGRA8, d3dBindShader); err != nil {
			return err
		}
		c.upload(t.t, t.pix)
	}
	m.pointerW, m.pointerH, m.hotX, m.hotY = w, h, hx, hy
	return nil
}

// screenTap is the pictures of one display. Windows lets a process have only one, so the streams
// that show the display share it.
type screenTap struct {
	mu     sync.Mutex
	card   d3dCard
	dup    uintptr // IDXGIOutputDuplication
	screen d3dTexture
	area   fitRect // where the display is on the desktop
	n      uint64  // pictures so far; screen has the last
	dead   bool

	users int // guarded by taps.mu
}

var taps struct {
	mu   sync.Mutex
	list []*screenTap
}

// useTap is the pictures of the display that has all of part.
func useTap(part fitRect) (*screenTap, error) {
	if unsafe.Sizeof(uintptr(0)) == 4 || windows.RtlGetVersion().BuildNumber < 9200 {
		return nil, errors.New("use GDI capture")
	}
	taps.mu.Lock()
	defer taps.mu.Unlock()
	for _, t := range taps.list {
		if t.area.contains(part) {
			t.users++
			return t, nil
		}
	}
	t, err := openTap(part)
	if err != nil {
		return nil, err
	}
	t.users = 1
	taps.list = append(taps.list, t)
	return t, nil
}

// drop is the end of one stream's use. A dead tap makes room at once for one that works, but its
// device stays until the last has let go of it.
func (t *screenTap) drop() {
	taps.mu.Lock()
	defer taps.mu.Unlock()
	t.users--
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.dead || t.users == 0 {
		for i, o := range taps.list {
			if o == t {
				taps.list = append(taps.list[:i:i], taps.list[i+1:]...)
				break
			}
		}
		comFree(&t.dup) // two of one display can't be
	}
	if t.users == 0 {
		t.screen.free()
		t.card.close()
	}
}

func openTap(part fitRect) (t *screenTap, err error) {
	if err := pCreateDXGIFactory1.Find(); err != nil {
		return nil, err
	}
	var factory uintptr
	if hr, _, _ := pCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&factory))); comFailed(hr) {
		return nil, hrErr("CreateDXGIFactory1", hr)
	}
	defer comFree(&factory)
	for i := uintptr(0); ; i++ {
		var adapter uintptr
		if hr := comCall(factory, factoryEnumAdapters1, i, uintptr(unsafe.Pointer(&adapter))); comFailed(hr) {
			return nil, fmt.Errorf("no display has all of %v", part)
		}
		t, err := tapOn(adapter, part)
		comFree(&adapter)
		if t != nil || err != nil {
			return t, err
		}
	}
}

// noRealCard says whether an adapter is Windows' own stand-in on the processor, which makes small
// pictures quickly enough but large ones slower than scaledPixels and toNV12 do.
func noRealCard(adapter uintptr) bool {
	var d struct {
		name                                [128]uint16
		vendor, device, subsystem, revision uint32
		memory                              [3]uintptr
		id                                  uint64
	}
	const microsoft, basicRender = 0x1414, 0x8c
	return !comFailed(comCall(adapter, adapterGetDesc, uintptr(unsafe.Pointer(&d)))) && d.vendor == microsoft && d.device == basicRender
}

// tapOn opens the display that has part; nil when it isn't on this adapter.
func tapOn(adapter uintptr, part fitRect) (*screenTap, error) {
	type outputDesc struct {
		name     [32]uint16
		area     winRect
		attached int32
		rotation uint32
		monitor  uintptr
	}
	for i := uintptr(0); ; i++ {
		var output uintptr
		if hr := comCall(adapter, adapterEnumOutputs, i, uintptr(unsafe.Pointer(&output))); comFailed(hr) {
			return nil, nil
		}
		var d outputDesc
		hr := comCall(output, outputGetDesc, uintptr(unsafe.Pointer(&d)))
		if comFailed(hr) || d.attached == 0 || !toFit(d.area).contains(part) {
			comFree(&output)
			continue
		}
		defer comFree(&output)
		if all := toFit(d.area); all.w*all.h > 1920*1200 && noRealCard(adapter) {
			return nil, errors.New("no graphics card for a display this large")
		}
		t := &screenTap{area: toFit(d.area)}
		t.screen.turn = max(0, int(d.rotation)-1) // not known, not turned, 90, 180, 270 degrees
		if err := t.start(adapter, output); err != nil {
			comFree(&t.dup)
			t.card.close()
			return nil, err
		}
		return t, nil
	}
}

func (t *screenTap) start(adapter, output uintptr) error {
	if err := t.card.open(adapter); err != nil {
		return err
	}
	var output1 uintptr
	if hr := comCall(output, comQueryInterface, uintptr(unsafe.Pointer(&iidIDXGIOutput1)), uintptr(unsafe.Pointer(&output1))); comFailed(hr) {
		return hrErr("IDXGIOutput1", hr)
	}
	defer comFree(&output1)
	if hr := comCall(output1, output1DuplicateOutput, t.card.dev, uintptr(unsafe.Pointer(&t.dup))); comFailed(hr) {
		return hrErr("DuplicateOutput", hr)
	}
	return nil
}

type dupFrameInfo struct {
	presented, mouse                int64
	frames                          uint32
	coalesced, masked               int32
	pointerX, pointerY, pointerSeen int32
	metadata, shape                 uint32
}

// update takes the display's newest picture, waiting up to wait for one. t.mu is held.
func (t *screenTap) update(wait time.Duration) error {
	if t.dead || t.dup == 0 {
		return errors.New("the display's pictures ended")
	}
	var info dupFrameInfo
	var res uintptr
	hr := comCall(t.dup, dupAcquireNextFrame, uintptr(wait.Milliseconds()), uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&res)))
	if uint32(hr) == dxgiWaitTimeout {
		return nil
	}
	if comFailed(hr) {
		t.dead = true // the resolution changed, Windows' own desktop came up, the card was reset
		return hrErr("AcquireNextFrame", hr)
	}
	defer comCall(t.dup, dupReleaseFrame)
	defer comFree(&res)
	if info.presented == 0 { // only the pointer moved; the first may also be empty
		return nil
	}
	var tex uintptr
	if hr := comCall(res, comQueryInterface, uintptr(unsafe.Pointer(&iidID3D11Texture2D)), uintptr(unsafe.Pointer(&tex))); comFailed(hr) {
		return hrErr("ID3D11Texture2D", hr)
	}
	defer comFree(&tex)
	var d d3dTextureDesc
	comCall(tex, texture2DGetDesc, uintptr(unsafe.Pointer(&d)))
	w, h := t.area.w, t.area.h // a turned display's pictures come as they were before the turn
	if t.screen.turn&1 != 0 {
		w, h = h, w
	}
	if int(d.width) != w || int(d.height) != h || d.format != dxgiBGRA8 {
		t.dead = true
		return fmt.Errorf("a picture of %d×%d (%d) for a display of %d×%d", d.width, d.height, d.format, w, h)
	}
	if err := t.card.texture(&t.screen, w, h, dxgiBGRA8, d3dBindShader); err != nil {
		t.dead = true
		return err
	}
	comCall(t.card.ctx, ctxCopyResource, t.screen.tex, tex)
	t.n++
	return nil
}

// screenView is one stream's pictures from the display it is on. Nothing to set up; close it.
type screenView struct {
	tap     *screenTap
	maker   nv12Maker
	fails   int
	retryAt time.Time
	lastErr string
	told    bool
	last    viewed // what the maker's picture is of, and its sum
	sum     uint64
}

type viewed struct {
	n          uint64
	from, seen fitRect
	w, h       int
	pointer    uintptr
	px, py     int
}

func (v *screenView) close() {
	if v.tap == nil {
		return
	}
	v.tap.mu.Lock()
	v.maker.close()
	v.tap.mu.Unlock()
	v.tap.drop()
	v.tap, v.last = nil, viewed{}
}

// nv12 is what a stream shows now, w×h made dw×dh, waiting up to wait for something new; not ok when
// it has to come another way.
func (v *screenView) nv12(id uint32, limits winVideoLimits, showCursor bool, wait time.Duration) (pic []byte, dw, dh int, sum uint64, ok bool) {
	from, seen, isDisplay, ok := screenPart(id)
	if !ok || time.Now().Before(v.retryAt) {
		return nil, 0, 0, 0, false
	}
	dw, dh = limits.size(from.w, from.h)
	if dw < encMinSide || dh < encMinSide {
		return nil, 0, 0, 0, false
	}
	pic, err := v.take(from, seen, dw, dh, showCursor && isDisplay, wait)
	if err != nil {
		v.close()
		// At once for what happens now and then, as a change of resolution; seldom for what stays.
		if v.fails++; v.fails > 1 {
			v.retryAt = time.Now().Add(min(4*time.Second, 125*time.Millisecond<<min(v.fails, 8)))
		}
		if msg := err.Error(); msg != v.lastErr {
			log.Printf("Windows 图形: 显卡给不了画面，改用原来的截屏：%v", err)
			v.lastErr = msg
		}
		return nil, 0, 0, 0, false
	}
	if pic == nil {
		return nil, 0, 0, 0, false
	}
	v.fails, v.lastErr = 0, ""
	if !v.told {
		v.told = true
		log.Printf("Windows 图形: 画面由显卡提供，%d×%d", dw, dh)
	}
	return pic, dw, dh, v.sum, true
}

// take is nil when the display has given no picture yet.
func (v *screenView) take(from, seen fitRect, dw, dh int, showCursor bool, wait time.Duration) ([]byte, error) {
	if v.tap != nil && !v.tap.area.contains(seen) { // the window went to another display
		v.close()
	}
	if v.tap == nil {
		var err error
		if v.tap, err = useTap(seen); err != nil {
			return nil, err
		}
		wait = max(wait, 50*time.Millisecond) // the first
	}
	t := v.tap
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.update(wait); err != nil {
		return nil, err
	}
	if t.n == 0 {
		return nil, nil
	}
	from.x, from.y, seen.x, seen.y = from.x-t.area.x, from.y-t.area.y, seen.x-t.area.x, seen.y-t.area.y
	now := viewed{n: t.n, from: from, seen: seen, w: dw, h: dh}
	if showCursor {
		var ci winCursorInfo
		ci.CbSize = uint32(unsafe.Sizeof(ci))
		if ok, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); ok != 0 && ci.Flags&1 != 0 {
			now.pointer, now.px, now.py = ci.HCursor, int(ci.ScreenPos.X)-t.area.x, int(ci.ScreenPos.Y)-t.area.y
		}
	}
	if now == v.last {
		return v.maker.out, nil
	}
	pic, err := v.maker.picture(&t.card, &t.screen, from, seen, dw, dh, now.pointer, now.px, now.py)
	if err != nil {
		t.dead = true
		return nil, err
	}
	v.last, v.sum = now, maphash.Bytes(pictureSeed, pic)
	return pic, nil
}

// screenPart is where on the desktop a stream's picture is: from is all of it, seen what is really
// there. Not ok for a window that isn't wholly in view.
func screenPart(id uint32) (from, seen fitRect, isDisplay, ok bool) {
	if id == 0 || protocol.IsDisplayStream(id) {
		x, y, w, h, err := targetRect(id)
		r := fitRect{x, y, w, h}
		return r, r, true, err == nil && w > 0 && h > 0
	}
	h := windows.HWND(uintptr(id))
	if v, _, _ := pIsWindowVisible.Call(uintptr(h)); v == 0 || cloaked(h) {
		return from, seen, false, false
	}
	if v, _, _ := pIsIconic.Call(uintptr(h)); v != 0 {
		return from, seen, false, false
	}
	from, seen, ok = frameOf(h)
	if !ok || from.w <= 0 || from.h <= 0 || seen.w <= 0 || seen.h <= 0 {
		return from, seen, false, false
	}
	// Clamp minor edge overhangs (up to 24px on HiDPI displays, e.g. maximized or edge-snapped windows)
	// to the monitor's bounds while keeping `from` unchanged so mouse (rx, ry) stays pixel-exact and DXGI works.
	for _, m := range rawMonitors() {
		if clipped, ok := clampMonitorOverhang(seen, toFit(m.rect), 24); ok {
			seen = clipped
			break
		}
	}
	var covered bool
	seen, covered = trimOrCoveredWindow(h, seen)
	if covered || seen.w <= 0 || seen.h <= 0 {
		return from, seen, false, false
	}
	return from, seen, false, true
}

// coveredWindow says whether something is in front of a part of the window.
func coveredWindow(h windows.HWND, seen fitRect) bool {
	_, covered := trimOrCoveredWindow(h, seen)
	return covered
}

// trimOrCoveredWindow checks windows above h in Z-order: 1–2px DWM border rounding overlaps are
// ignored, a docked Windows taskbar overlapping an edge strip trims `seen` cleanly so GPU DXGI
// capture stays active, and any real covering window reports covered=true (falling back to PrintWindow).
func trimOrCoveredWindow(h windows.HWND, seen fitRect) (fitRect, bool) {
	const (
		previous  = 3 // GW_HWNDPREV: the one in front
		exStyle   = ^uintptr(19)
		clickThru = 0x80000 | 0x20 // WS_EX_LAYERED, WS_EX_TRANSPARENT: graphics cards' own overlays
	)
	w := uintptr(h)
	for range 2000 { // the order may change under the way through it
		if w, _, _ = pGetWindow.Call(w, previous); w == 0 {
			return seen, false
		}
		if v, _, _ := pIsWindowVisible.Call(w); v == 0 {
			continue
		}
		if v, _, _ := pIsIconic.Call(w); v != 0 {
			continue
		}
		_, r, ok := frameOf(windows.HWND(w))
		o := r.overlap(seen)
		if !ok || o.w <= 2 || o.h <= 2 {
			continue
		}
		if ex, _, _ := pGetWindowLongW.Call(w, exStyle); ex&clickThru == clickThru || cloaked(windows.HWND(w)) {
			continue
		}
		// If only the Windows taskbar overlaps a narrow edge strip of a tall/wide window, trim `seen`
		// at the taskbar boundary instead of dropping off GPU DXGI onto slow CPU PrintWindow.
		if classOf(windows.HWND(w)) == "Shell_TrayWnd" || classOf(windows.HWND(w)) == "Shell_SecondaryTrayWnd" {
			if trimmed, ok := trimTaskbarEdge(seen, o); ok {
				seen = trimmed
				continue
			}
		}
		return seen, true
	}
	return seen, true
}
