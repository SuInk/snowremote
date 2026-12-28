//go:build linux && !android

package platform

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
)

// x11ClipMax is the most text the host offers on the clipboard: one property change
// (X requests are at most 256 KiB without BIG-REQUESTS; the INCR protocol isn't spoken).
const x11ClipMax = 240 << 10

// x11Clipboard reads and owns CLIPBOARD through a connection and window of its own, whose events
// (selection requests, XFIXES owner changes) it answers.
type x11Clipboard struct {
	c   *xgb.Conn
	win xproto.Window

	aClip, aUTF8, aTargets, aProp, aIncr, aText xproto.Atom
	aURIList, aGnomeFiles, aPNG                 xproto.Atom
	hasXFixes                                   bool

	readMu sync.Mutex
	notify chan xproto.SelectionNotifyEvent

	ownMu        sync.Mutex
	owning       bool
	ownText      string
	ownURIList   string
	ownGnomeCopy string
	ownPNG       []byte
	lastText     string // without XFIXES: the text last read or written, to see a change
	lastImgHash  uint64

	changes atomic.Int64
	dead    *atomic.Bool
}

func openX11Clipboard(display string, dead *atomic.Bool) (*x11Clipboard, error) {
	c, err := xgb.NewConnDisplay(display)
	if err != nil {
		return nil, err
	}
	root := xproto.Setup(c).DefaultScreen(c).Root
	cl := &x11Clipboard{c: c, notify: make(chan xproto.SelectionNotifyEvent, 4), dead: dead}
	intern := func(name string) xproto.Atom {
		r, err := xproto.InternAtom(c, false, uint16(len(name)), name).Reply()
		if err != nil {
			return 0
		}
		return r.Atom
	}
	cl.aClip, cl.aUTF8, cl.aTargets = intern("CLIPBOARD"), intern("UTF8_STRING"), intern("TARGETS")
	cl.aProp, cl.aIncr, cl.aText = intern("ANYREMOTE_CLIP"), intern("INCR"), intern("TEXT")
	cl.aURIList, cl.aGnomeFiles, cl.aPNG = intern("text/uri-list"), intern("x-special/gnome-copied-files"), intern("image/png")
	if cl.aClip == 0 || cl.aUTF8 == 0 {
		c.Close()
		return nil, errors.New("intern atoms failed")
	}
	cl.win, err = xproto.NewWindowId(c)
	if err == nil {
		err = xproto.CreateWindowChecked(c, 0, cl.win, root, 0, 0, 1, 1, 0, xproto.WindowClassInputOnly, 0, 0, nil).Check()
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	if xfixes.Init(c) == nil {
		if _, err := xfixes.QueryVersion(c, 5, 0).Reply(); err == nil {
			mask := uint32(xfixes.SelectionEventMaskSetSelectionOwner | xfixes.SelectionEventMaskSelectionWindowDestroy |
				xfixes.SelectionEventMaskSelectionClientClose)
			cl.hasXFixes = xfixes.SelectSelectionInputChecked(c, cl.win, cl.aClip, mask).Check() == nil
		}
	}
	go cl.events()
	return cl, nil
}

func (cl *x11Clipboard) close() { cl.c.Close() }

func (cl *x11Clipboard) events() {
	for {
		ev, xerr := cl.c.WaitForEvent()
		if ev == nil && xerr == nil {
			cl.dead.Store(true)
			return
		}
		switch e := ev.(type) {
		case xproto.SelectionNotifyEvent:
			select {
			case cl.notify <- e:
			default:
			}
		case xproto.SelectionRequestEvent:
			cl.answer(e)
		case xproto.SelectionClearEvent:
			if e.Selection == cl.aClip {
				cl.ownMu.Lock()
				cl.owning, cl.ownText, cl.ownURIList, cl.ownGnomeCopy, cl.ownPNG = false, "", "", "", nil
				cl.ownMu.Unlock()
			}
		case xfixes.SelectionNotifyEvent:
			if e.Selection == cl.aClip {
				cl.changes.Add(1)
			}
		}
	}
}

// answer gives another app the text this host put on the clipboard.
func (cl *x11Clipboard) answer(e xproto.SelectionRequestEvent) {
	prop := e.Property
	if prop == 0 { // an old client: the target names the property
		prop = e.Target
	}
	reply := xproto.SelectionNotifyEvent{Time: e.Time, Requestor: e.Requestor, Selection: e.Selection, Target: e.Target, Property: prop}
	cl.ownMu.Lock()
	owning, text, uriList, gnomeCopy, pngData := cl.owning, cl.ownText, cl.ownURIList, cl.ownGnomeCopy, cl.ownPNG
	cl.ownMu.Unlock()
	switch {
	case !owning || e.Selection != cl.aClip:
		reply.Property = 0
	case e.Target == cl.aTargets:
		atoms := []xproto.Atom{cl.aTargets}
		if len(pngData) > 0 && cl.aPNG != 0 {
			atoms = append(atoms, cl.aPNG)
		} else {
			atoms = append(atoms, cl.aUTF8, xproto.AtomString, cl.aText)
			if uriList != "" {
				atoms = append(atoms, cl.aURIList, cl.aGnomeFiles)
			}
		}
		buf := make([]byte, 4*len(atoms))
		for i, a := range atoms {
			xgb.Put32(buf[i*4:], uint32(a))
		}
		xproto.ChangeProperty(cl.c, xproto.PropModeReplace, e.Requestor, prop, xproto.AtomAtom, 32, uint32(len(atoms)), buf)
	case len(pngData) > 0 && cl.aPNG != 0 && e.Target == cl.aPNG:
		xproto.ChangeProperty(cl.c, xproto.PropModeReplace, e.Requestor, prop, cl.aPNG, 8, uint32(len(pngData)), pngData)
	case uriList != "" && e.Target == cl.aURIList:
		xproto.ChangeProperty(cl.c, xproto.PropModeReplace, e.Requestor, prop, cl.aURIList, 8, uint32(len(uriList)), []byte(uriList))
	case gnomeCopy != "" && e.Target == cl.aGnomeFiles:
		xproto.ChangeProperty(cl.c, xproto.PropModeReplace, e.Requestor, prop, cl.aGnomeFiles, 8, uint32(len(gnomeCopy)), []byte(gnomeCopy))
	case e.Target == cl.aUTF8 || e.Target == cl.aText || e.Target == xproto.AtomString:
		typ := cl.aUTF8
		if e.Target == xproto.AtomString {
			typ = xproto.AtomString
		}
		xproto.ChangeProperty(cl.c, xproto.PropModeReplace, e.Requestor, prop, typ, 8, uint32(len(text)), []byte(text))
	default:
		reply.Property = 0
	}
	xproto.SendEvent(cl.c, false, e.Requestor, 0, string(reply.Bytes()))
}

// read is the clipboard's text now, "" when there is none or it isn't text.
func (cl *x11Clipboard) read() (string, bool) {
	cl.readMu.Lock()
	defer cl.readMu.Unlock()
	for len(cl.notify) > 0 {
		<-cl.notify
	}
	for _, target := range []xproto.Atom{cl.aUTF8, xproto.AtomString} {
		xproto.ConvertSelection(cl.c, cl.win, cl.aClip, target, cl.aProp, xproto.TimeCurrentTime)
		var ev xproto.SelectionNotifyEvent
		select {
		case ev = <-cl.notify:
		case <-time.After(400 * time.Millisecond):
			return "", false
		}
		if ev.Property == 0 {
			continue // refused: try the next kind of text
		}
		r, err := xproto.GetProperty(cl.c, true, cl.win, cl.aProp, xproto.GetPropertyTypeAny, 0, 1<<22).Reply()
		if err != nil {
			return "", false
		}
		if r.Type == cl.aIncr {
			log.Printf("Linux 图形: 剪贴板内容太大（INCR 传输暂不支持），没有同步")
			return "", false
		}
		return string(r.Value), true
	}
	return "", false
}

// ReadClipboard reports the clipboard's text when it changed since lastChange, not when the change
// was this host's own (WriteClipboard).
func (p *linuxProvider) ReadClipboard(lastChange int64) (string, int64, bool) {
	if p.wl != nil {
		return p.wl.readClipboard(lastChange)
	}
	x, err := p.session()
	if err != nil || x.clip == nil {
		return "", lastChange, false
	}
	cl := x.clip
	cl.ownMu.Lock()
	owning := cl.owning
	cl.ownMu.Unlock()
	if cl.hasXFixes {
		cur := cl.changes.Load()
		if (lastChange >= 0 && cur == lastChange) || owning {
			return "", cur, false
		}
		text, ok := cl.read()
		return text, cur, ok
	}
	// No XFIXES: read it each time and see whether it is different.
	if owning {
		return "", cl.changes.Load(), false
	}
	text, ok := cl.read()
	cl.ownMu.Lock()
	same := !ok || text == cl.lastText
	if !same {
		cl.lastText = text
	}
	cl.ownMu.Unlock()
	if same {
		return "", cl.changes.Load(), false
	}
	return text, cl.changes.Add(1), true
}

func (p *linuxProvider) WriteClipboard(text string) error {
	if p.wl != nil {
		return p.wl.writeClipboard(text)
	}
	x, err := p.session()
	if err != nil {
		return err
	}
	if x.clip == nil {
		return errors.New("剪贴板不可用")
	}
	if len(text) > x11ClipMax {
		return fmt.Errorf("剪贴板内容太大（%d 字节，最多 %d）", len(text), x11ClipMax)
	}
	cl := x.clip
	cl.ownMu.Lock()
	cl.owning, cl.ownText, cl.ownURIList, cl.ownGnomeCopy, cl.ownPNG = true, text, "", "", nil
	cl.lastText = text
	cl.ownMu.Unlock()
	xproto.SetSelectionOwner(cl.c, cl.win, cl.aClip, xproto.TimeCurrentTime)
	r, err := xproto.GetSelectionOwner(cl.c, cl.aClip).Reply()
	if err != nil || r.Owner != cl.win {
		cl.ownMu.Lock()
		cl.owning = false
		cl.ownMu.Unlock()
		return errors.New("没能占有 X11 剪贴板")
	}
	return nil
}

func (cl *x11Clipboard) writeFiles(uriList, gnomeCopy string) error {
	if len(uriList) > x11ClipMax {
		return fmt.Errorf("剪贴板文件列表太大")
	}
	cl.ownMu.Lock()
	cl.owning = true
	cl.ownText = strings.TrimSpace(uriList)
	cl.ownURIList = uriList
	cl.ownGnomeCopy = gnomeCopy
	cl.ownPNG = nil
	cl.lastText = cl.ownText
	cl.ownMu.Unlock()
	xproto.SetSelectionOwner(cl.c, cl.win, cl.aClip, xproto.TimeCurrentTime)
	r, err := xproto.GetSelectionOwner(cl.c, cl.aClip).Reply()
	if err != nil || r.Owner != cl.win {
		cl.ownMu.Lock()
		cl.owning = false
		cl.ownMu.Unlock()
		return errors.New("没能占有 X11 剪贴板")
	}
	return nil
}

func (cl *x11Clipboard) readImage() ([]byte, bool) {
	if cl.aPNG == 0 {
		return nil, false
	}
	cl.readMu.Lock()
	defer cl.readMu.Unlock()
	for len(cl.notify) > 0 {
		<-cl.notify
	}
	xproto.ConvertSelection(cl.c, cl.win, cl.aClip, cl.aPNG, cl.aProp, xproto.TimeCurrentTime)
	var ev xproto.SelectionNotifyEvent
	select {
	case ev = <-cl.notify:
	case <-time.After(400 * time.Millisecond):
		return nil, false
	}
	if ev.Property == 0 {
		return nil, false
	}
	r, err := xproto.GetProperty(cl.c, true, cl.win, cl.aProp, xproto.GetPropertyTypeAny, 0, 1<<22).Reply()
	if err != nil {
		return nil, false
	}
	if r.Type == cl.aIncr {
		if bin, err := exec.LookPath("xclip"); err == nil && bin != "" {
			if out, err := exec.Command(bin, "-selection", "clipboard", "-t", "image/png", "-o").Output(); err == nil && isPNGBytes(out) {
				return out, true
			}
		}
		return nil, false
	}
	if !isPNGBytes(r.Value) {
		return nil, false
	}
	out := make([]byte, len(r.Value))
	copy(out, r.Value)
	return out, true
}

func (p *linuxProvider) ReadClipboardImage(lastChange int64) ([]byte, int64, bool) {
	if p.wl != nil {
		return p.wl.readClipboardImage(lastChange)
	}
	x, err := p.session()
	if err != nil || x.clip == nil {
		return nil, lastChange, false
	}
	cl := x.clip
	cl.ownMu.Lock()
	owning := cl.owning
	cl.ownMu.Unlock()
	if cl.hasXFixes {
		cur := cl.changes.Load()
		if (lastChange >= 0 && cur == lastChange) || owning {
			return nil, cur, false
		}
		data, ok := cl.readImage()
		if !ok {
			return nil, cur, false
		}
		h := hashBytes(data)
		cl.ownMu.Lock()
		same := h == cl.lastImgHash
		if !same {
			cl.lastImgHash = h
		}
		cl.ownMu.Unlock()
		if same {
			return nil, cur, false
		}
		return data, cur, true
	}
	if owning {
		return nil, cl.changes.Load(), false
	}
	data, ok := cl.readImage()
	if !ok {
		return nil, cl.changes.Load(), false
	}
	h := hashBytes(data)
	cl.ownMu.Lock()
	same := h == cl.lastImgHash
	if !same {
		cl.lastImgHash = h
	}
	cl.ownMu.Unlock()
	if same {
		return nil, cl.changes.Load(), false
	}
	return data, cl.changes.Add(1), true
}

func (p *linuxProvider) WriteClipboardImage(pngData []byte) error {
	if len(pngData) == 0 {
		return errors.New("图片内容为空")
	}
	if p.wl != nil {
		return p.wl.writeClipboardImage(pngData)
	}
	x, err := p.session()
	if err != nil {
		return err
	}
	if x.clip == nil {
		return errors.New("剪贴板不可用")
	}
	cl := x.clip
	h := hashBytes(pngData)
	if len(pngData) > x11ClipMax {
		bin, err := exec.LookPath("xclip")
		if err != nil || bin == "" {
			return fmt.Errorf("图片较大（%d 字节），需要安装 xclip 以写入 X11 剪贴板", len(pngData))
		}
		cl.ownMu.Lock()
		cl.lastImgHash = h
		cl.ownMu.Unlock()
		cmd := exec.Command(bin, "-selection", "clipboard", "-t", "image/png", "-i")
		cmd.Stdin = bytes.NewReader(pngData)
		return cmd.Run()
	}
	buf := make([]byte, len(pngData))
	copy(buf, pngData)
	cl.ownMu.Lock()
	cl.owning, cl.ownText, cl.ownURIList, cl.ownGnomeCopy, cl.ownPNG = true, "", "", "", buf
	cl.lastImgHash = h
	cl.ownMu.Unlock()
	xproto.SetSelectionOwner(cl.c, cl.win, cl.aClip, xproto.TimeCurrentTime)
	r, err := xproto.GetSelectionOwner(cl.c, cl.aClip).Reply()
	if err != nil || r.Owner != cl.win {
		cl.ownMu.Lock()
		cl.owning, cl.ownPNG = false, nil
		cl.ownMu.Unlock()
		return errors.New("没能占有 X11 剪贴板")
	}
	return nil
}

func isPNGBytes(b []byte) bool {
	return len(b) >= 8 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
}

func hashBytes(b []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(b)
	return h.Sum64()
}
