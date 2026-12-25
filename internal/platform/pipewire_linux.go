//go:build linux && !android

package platform

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// PipeWire's 0.3 client ABI. The source belongs to this process and disappears
// with the connection. No modules are installed into the audio daemon.
var pw struct {
	init        func(uintptr, uintptr)
	loopNew     func(string, uintptr) uintptr
	loopGet     func(uintptr) uintptr
	loopStart   func(uintptr) int32
	loopStop    func(uintptr)
	loopDestroy func(uintptr)
	properties  func(string) uintptr
	streamNew   func(uintptr, string, uintptr, *[12]uintptr, uintptr) uintptr
	connect     func(uintptr, uint32, uint32, uint32, **uint32, uint32) int32
	destroy     func(uintptr)
	dequeue     func(uintptr) *pwBuffer
	queue       func(uintptr, *pwBuffer) int32
	events      [12]uintptr
}

type pwBuffer struct {
	buffer          *spaBuffer
	user            uintptr
	size, requested uint64
}
type spaBuffer struct {
	metas, count uint32
	meta         uintptr
	data         *spaData
}
type spaData struct {
	kind, flags     uint32
	fd              int64
	offset, maxSize uint32
	data            *byte
	chunk           *spaChunk
}
type spaChunk struct{ offset, size, stride, flags uint32 }

var pwStreams sync.Map
var pwNext atomic.Uint64

var initPipeWire = sync.OnceValue(func() error {
	lib, err := purego.Dlopen("libpipewire-0.3.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return errors.New("未找到系统 PipeWire 客户端库")
	}
	for symbol, dst := range map[string]any{
		"pw_init": &pw.init, "pw_thread_loop_new": &pw.loopNew, "pw_thread_loop_get_loop": &pw.loopGet,
		"pw_thread_loop_start": &pw.loopStart, "pw_thread_loop_stop": &pw.loopStop, "pw_thread_loop_destroy": &pw.loopDestroy,
		"pw_properties_new_string": &pw.properties, "pw_stream_new_simple": &pw.streamNew,
		"pw_stream_connect": &pw.connect, "pw_stream_destroy": &pw.destroy,
		"pw_stream_dequeue_buffer": &pw.dequeue, "pw_stream_queue_buffer": &pw.queue,
	} {
		fn, e := purego.Dlsym(lib, symbol)
		if e != nil {
			_ = purego.Dlclose(lib)
			return fmt.Errorf("系统 PipeWire 缺少 %s", symbol)
		}
		purego.RegisterFunc(dst, fn)
	}
	// pw_stream_events version 0. Only state_changed and process are needed.
	pw.events[2] = purego.NewCallback(func(id uintptr, old, state int32, reason uintptr) {
		if v, ok := pwStreams.Load(id); ok {
			m := v.(*pwMic)
			if state <= 0 {
				m.failed.Store(true)
			}
			if state <= 0 || state >= 2 {
				select {
				case m.ready <- struct{}{}:
				default:
				}
			}
		}
	})
	pw.events[8] = purego.NewCallback(func(id uintptr) {
		if v, ok := pwStreams.Load(id); ok {
			v.(*pwMic).process()
		}
	})
	pw.init(0, 0)
	return nil
})

type pwMic struct {
	id, loop, stream uintptr
	running          bool
	ready            chan struct{}
	failed           atomic.Bool
	mu               sync.Mutex
	ring             []byte
	head, used       int
	prefill          int
	priming          bool
}

// SPA_PARAM_EnumFormat for raw S16_LE, one MONO channel. SPA pods use an
// 8-byte aligned header and padded properties (key, flags, size, type, value).
func monoFormat(rate int) []uint32 {
	const (
		spaID     = 3
		spaInt    = 4
		spaArray  = 13
		spaObject = 15
	)
	pod := []uint32{
		0, spaObject, 0x40003, 3, // SPA_TYPE_OBJECT_Format
		1, 0, 4, spaID, 1, 0, // mediaType audio
		2, 0, 4, spaID, 1, 0, // mediaSubtype raw
		0x10001, 0, 4, spaID, 0x103, 0, // S16_LE
		0x10003, 0, 4, spaInt, uint32(rate), 0,
		0x10004, 0, 4, spaInt, 1, 0,
		0x10005, 0, 12, spaArray, 4, spaID, 2, 0, // SPA_AUDIO_CHANNEL_MONO
	}
	pod[0] = uint32(len(pod)*4 - 8)
	return pod
}

func openPipeWire(rate int) (micSink, error) {
	if err := initPipeWire(); err != nil {
		return nil, err
	}
	m := &pwMic{id: uintptr(pwNext.Add(1)), ready: make(chan struct{}, 1), ring: make([]byte, 2*(rate/4)), prefill: rate / 10, priming: true}
	m.loop = pw.loopNew("AnyRemote Mic", 0)
	if m.loop == 0 {
		return nil, errors.New("无法创建 PipeWire 音频循环")
	}
	pwStreams.Store(m.id, m)
	ok := false
	defer func() {
		if !ok {
			m.close()
		}
	}()
	props := pw.properties(`media.type=Audio media.class=Audio/Source node.name=anyremote_mic node.description="AnyRemote Mic" node.virtual=true node.autoconnect=false priority.session=1`)
	if props == 0 {
		return nil, errors.New("无法配置 PipeWire 音频源")
	}
	m.stream = pw.streamNew(pw.loopGet(m.loop), "AnyRemote Mic", props, &pw.events, m.id)
	if m.stream == 0 {
		return nil, errors.New("无法创建 PipeWire 音频源")
	}
	format := monoFormat(rate)
	param := &format[0]
	// OUTPUT from the client, mapped buffers, no auto-connect to speakers.
	if pw.connect(m.stream, 1, ^uint32(0), 1<<2, &param, 1) < 0 || pw.loopStart(m.loop) < 0 {
		return nil, errors.New("无法启动 PipeWire 麦克风设备")
	}
	m.running = true
	select {
	case <-m.ready:
		if m.failed.Load() {
			return nil, errors.New("PipeWire 连接已断开")
		}
	case <-time.After(1500 * time.Millisecond):
		return nil, errors.New("等待 PipeWire 麦克风设备超时")
	}
	ok = true
	return m, nil
}
func (m *pwMic) route() string { return "source" }
func (m *pwMic) close() {
	if m.running {
		pw.loopStop(m.loop)
	}
	if m.stream != 0 {
		pw.destroy(m.stream)
	}
	pw.loopDestroy(m.loop)
	pwStreams.Delete(m.id)
}
func (m *pwMic) write(p []byte) error {
	if m.failed.Load() {
		return errors.New("PipeWire 已断开，请在手机上重新点「说话」")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.ring)
	if len(p) > n {
		p = p[len(p)-n:]
	}
	tail := (m.head + m.used) % n
	copied := copy(m.ring[tail:], p)
	copy(m.ring, p[copied:])
	m.used += len(p)
	if m.used > n {
		m.head = (m.head + m.used - n) % n
		m.used = n
	}
	return nil
}
func (m *pwMic) read(dst []byte) {
	clear(dst)
	if !m.mu.TryLock() {
		return
	}
	defer m.mu.Unlock()
	if m.priming && m.used < m.prefill {
		return
	}
	n := min(len(dst), m.used)
	copied := copy(dst[:n], m.ring[m.head:])
	copy(dst[copied:n], m.ring)
	m.head = (m.head + n) % len(m.ring)
	m.used -= n
	m.priming = n < len(dst)
}
func (m *pwMic) process() {
	b := pw.dequeue(m.stream)
	if b == nil {
		return
	}
	if b.buffer != nil && b.buffer.count > 0 && b.buffer.data != nil {
		d := b.buffer.data
		if d.chunk != nil && d.data != nil {
			frames := uint64(d.maxSize / 2)
			if b.requested > 0 {
				frames = min(frames, b.requested)
			}
			m.read(unsafe.Slice(d.data, frames*2))
			*d.chunk = spaChunk{size: uint32(frames * 2), stride: 2}
			b.size = frames
		}
	}
	if pw.queue(m.stream, b) < 0 {
		m.failed.Store(true)
	}
}
