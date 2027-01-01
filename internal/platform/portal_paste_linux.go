//go:build linux && !android

package platform

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"
)

// KWin 5 can't synthesize characters outside the active keyboard layout.
// Offer UTF-8 briefly with Klipper's no-history hint. Never replace images,
// files or rich selections. Recheck ownership before restoring plain text.
const kdeHint = "x-kde-passwordManagerHint"

func (ws *waylandSession) pastePortalText(p *portalStream, text string, paste func() error) error {
	if ws.wlCopy == "" || ws.wlPaste == "" {
		return errors.New("Wayland 中文输入需要 wl-clipboard")
	}
	ws.clipMu.Lock()
	defer ws.clipMu.Unlock()
	// Give the focused window time to regain keyboard focus after wl-copy.
	if !ws.kde {
		defer time.Sleep(90 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	list := func() ([]byte, error) {
		cmd := exec.CommandContext(ctx, ws.wlPaste, "--list-types")
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		return cmd.CombinedOutput()
	}
	types, err := list()
	empty := err != nil && strings.Contains(string(types), "Nothing is copied")
	if err != nil && !empty {
		return err
	}
	var old []byte
	if !empty {
		if !plainSelection(string(types)) {
			return errors.New("剪贴板中有非文本内容，无法临时粘贴")
		}
		old, err = exec.CommandContext(ctx, ws.wlPaste, "--no-newline").Output()
		if err != nil {
			return err
		}
	}
	marker := "application/x-snowremote-" + strconv.FormatInt(time.Now().UnixNano(), 16)
	if ws.kde {
		conn, err := offerKDEText(ws.name, text, marker)
		if err != nil {
			return err
		}
		defer conn.Close()
	} else {
		stop, err := p.offerText(ctx, text, marker)
		if err != nil {
			return err
		}
		defer stop()
	}
	// Wait until the compositor has published the new selection.
	current, e := list()
	for i := 0; i < 4 && (e != nil || !strings.Contains(string(current), marker)); i++ {
		time.Sleep(30 * time.Millisecond)
		current, e = list()
	}
	if e != nil || !strings.Contains(string(current), marker) {
		return errors.New("无法临时粘贴文本")
	}
	if !ws.kde {
		time.Sleep(90 * time.Millisecond)
	}
	err = paste()
	time.Sleep(120 * time.Millisecond)
	current, e = list()
	if e == nil && strings.Contains(string(current), marker) {
		if empty {
			if ws.kde {
				return err
			} // closing the source releases this selection
			return errors.Join(err, exec.CommandContext(ctx, ws.wlCopy, "--clear").Run())
		}
		cmd := exec.CommandContext(ctx, ws.wlCopy, "--type", "text/plain;charset=utf-8")
		cmd.Stdin = strings.NewReader(string(old))
		return errors.Join(err, cmd.Run())
	}
	return err
}

func plainSelection(types string) bool {
	plain := false
	for _, typ := range strings.Fields(types) {
		switch typ {
		case "application/x-kde-onlyReplaceEmpty":
			continue
		case "text/plain", "text/plain;charset=utf-8", "UTF8_STRING", "TEXT", "STRING", "COMPOUND_TEXT":
			plain = true
		default:
			return false
		}
	}
	return plain
}

func wlString(s string) []uint32 {
	words := []uint32{uint32(len(s) + 1)}
	for b := []byte(s + "\x00\x00\x00\x00"); len(b) >= 4; b = b[4:] {
		words = append(words, binary.NativeEndian.Uint32(b))
	}
	return words
}

// https://github.com/swaywm/wlr-protocols/blob/master/unstable/wlr-data-control-unstable-v1.xml
func offerKDEText(display, text, marker string) (net.Conn, error) {
	if !filepath.IsAbs(display) {
		runtime := os.Getenv("XDG_RUNTIME_DIR")
		if !filepath.IsAbs(runtime) {
			return nil, errors.New("缺少 Wayland 运行目录")
		}
		display = filepath.Join(runtime, display)
	}
	c, err := net.DialTimeout("unix", display, time.Second)
	if err != nil {
		return nil, err
	}
	p := &wlPointer{Conn: c}
	const manager = "zwlr_data_control_manager_v1"
	var name, seat uint32
	err = p.roundtrip(wlRequest(nil, 1, 1, 2), 3, func(id uint32, iface string) {
		if iface == manager {
			name = id
		}
		if iface == "wl_seat" && seat == 0 {
			seat = id
		}
	})
	if err != nil || name == 0 || seat == 0 {
		c.Close()
		return nil, errors.New("当前 KDE 会话不支持临时粘贴")
	}
	var req []byte
	bind := func(global uint32, iface string, id uint32) {
		args := append([]uint32{global}, wlString(iface)...)
		req = wlRequest(req, 2, 0, append(args, 1, id)...)
	}
	bind(name, manager, 4)
	bind(seat, "wl_seat", 5)
	req = wlRequest(req, 4, 0, 6)    // create_data_source
	req = wlRequest(req, 4, 1, 7, 5) // get_data_device
	for _, mime := range []string{"text/plain;charset=utf-8", "text/plain", kdeHint, marker} {
		req = wlRequest(req, 6, 0, wlString(mime)...)
	}
	req = wlRequest(req, 7, 0, 6) // set_selection
	if _, err = c.Write(req); err != nil {
		c.Close()
		return nil, err
	}
	go serveKDEText(c.(*net.UnixConn), text)
	return c, nil
}

// Only the source's send event has an attached descriptor. Read complete
// events without consuming descriptors that belong to the following event.
func serveKDEText(c *net.UnixConn, text string) {
	defer c.Close()
	var header [8]byte
	oob := make([]byte, unix.CmsgSpace(4))
	for {
		n, o, _, _, err := c.ReadMsgUnix(header[:], oob)
		if err != nil {
			return
		}
		var f *os.File
		if o > 0 {
			msgs, err := unix.ParseSocketControlMessage(oob[:o])
			if err != nil || len(msgs) != 1 {
				return
			}
			fds, err := unix.ParseUnixRights(&msgs[0])
			if err != nil || len(fds) != 1 {
				for _, fd := range fds {
					unix.Close(fd)
				}
				return
			}
			unix.SetNonblock(fds[0], true)
			f = os.NewFile(uintptr(fds[0]), "Wayland selection")
		}
		err = sendKDEText(c, header[:], n, f, text)
		if f != nil {
			f.Close()
		}
		if err != nil {
			return
		}
	}
}

func sendKDEText(c io.Reader, h []byte, n int, f *os.File, text string) error {
	if _, err := io.ReadFull(c, h[n:]); err != nil {
		return err
	}
	id, word := binary.NativeEndian.Uint32(h), binary.NativeEndian.Uint32(h[4:])
	size := int(word>>16) - 8
	if size < 0 || size%4 != 0 {
		return io.ErrUnexpectedEOF
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(c, body); err != nil {
		return err
	}
	if id != 6 {
		return nil
	}
	if uint16(word) != 0 || f == nil || size < 4 {
		return io.EOF
	} // cancelled
	mime := strings.TrimRight(string(body[4:]), "\x00")
	switch mime {
	case kdeHint:
		text = "secret"
	case "text/plain", "text/plain;charset=utf-8":
	default:
		return nil
	}
	f.SetWriteDeadline(time.Now().Add(time.Second))
	_, err := io.WriteString(f, text)
	return err
}

// Use the Clipboard portal on Mutter when the local user grants it. Unlike
// a keyboard layout, a UTF-8 selection can represent an entire IME commit.
const portalClipboard = "org.freedesktop.portal.Clipboard"

func (p *portalStream) offerText(ctx context.Context, text, marker string) (func(), error) {
	signals := make(chan *dbus.Signal, 16)
	p.bus.Signal(signals)
	obj := p.bus.Object(portalName, portalRoot)
	types := []string{marker, kdeHint, "text/plain;charset=utf-8", "text/plain", "UTF8_STRING"}
	set := func(types []string) error {
		return obj.CallWithContext(ctx, portalClipboard+".SetSelection", 0, p.session, portalOptions{"mime_types": dbus.MakeVariant(types)}).Err
	}
	if err := set(types); err != nil {
		p.bus.RemoveSignal(signals)
		return nil, err
	}
	work, cancel := context.WithCancel(ctx)
	go func() {
		defer p.bus.RemoveSignal(signals)
		for {
			select {
			case <-work.Done():
				return
			case sig := <-signals:
				if sig == nil {
					return
				}
				if sig.Name != portalClipboard+".SelectionTransfer" || len(sig.Body) != 3 || sig.Body[0] != p.session {
					continue
				}
				typ, _ := sig.Body[1].(string)
				serial, ok := sig.Body[2].(uint32)
				if !ok {
					continue
				}
				var fd dbus.UnixFD
				if err := obj.CallWithContext(work, portalClipboard+".SelectionWrite", 0, p.session, serial).Store(&fd); err != nil {
					continue
				}
				value := ""
				switch typ {
				case kdeHint:
					value = "secret"
				case "text/plain;charset=utf-8", "text/plain", "UTF8_STRING":
					value = text
				}
				unix.SetNonblock(int(fd), true)
				f := os.NewFile(uintptr(fd), "portal selection")
				f.SetWriteDeadline(time.Now().Add(time.Second))
				_, err := io.WriteString(f, value)
				f.Close()
				obj.CallWithContext(work, portalClipboard+".SelectionWriteDone", 0, p.session, serial, err == nil)
			}
		}
	}()
	return cancel, nil
}
