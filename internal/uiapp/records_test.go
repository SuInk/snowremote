package uiapp

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func recordFiles(t *testing.T, a *App) (names []string, all []byte) {
	t.Helper()
	a.records.flush()
	_ = filepath.WalkDir(a.records.dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Base(p) != "key" {
			b, _ := os.ReadFile(p)
			names, all = append(names, p), append(all, b...)
		}
		return nil
	})
	return names, all
}

// The store: read back, unreadable on disk, not openable as another computer's, gone when deleted.
func TestRecordStore(t *testing.T) {
	dir := t.TempDir()
	s := newRecordStore(dir)
	s.put("studio", recChat, []byte("第一条"))
	s.put("studio", recChat, []byte("最后一条"))
	s.flush()
	again := newRecordStore(dir)
	if got := string(again.get("studio", recChat)); got != "最后一条" {
		t.Fatalf("read %q", got)
	}
	p := filepath.Join(dir, "records", recordPath("studio", recChat))
	raw, err := os.ReadFile(p)
	if err != nil || bytes.Contains(raw, []byte("一条")) {
		t.Fatalf("on disk: %v %q", err, raw)
	}
	if st, _ := os.Stat(p); st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("others can read it: %v", st.Mode())
	}
	other := filepath.Join(dir, "records", recordPath("other", recChat))
	_ = os.MkdirAll(filepath.Dir(other), 0o700)
	_ = os.WriteFile(other, raw, 0o600)
	if got := again.get("other", recChat); got != nil {
		t.Errorf("opened as another computer's: %q", got)
	}
	// Files created by the old explicit nonce-prefix writer must still open.
	key, err := again.loadKey()
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, legacy.NonceSize())
	rand.Read(nonce)
	old := legacy.Seal(nonce, nonce, []byte("previous"), []byte(recordPath("studio", recChat)))
	if err := os.WriteFile(p, old, 0o600); err != nil {
		t.Fatal(err)
	}
	if string(again.get("studio", recChat)) != "previous" {
		t.Fatal("old record unreadable")
	}
	again.put("studio", recChat, nil)
	again.flush()
	if _, err := os.Stat(p); !os.IsNotExist(err) || again.get("studio", recChat) != nil {
		t.Error("still there")
	}
}

// The conversation survives a restart, and 清除记录 leaves nothing of that computer, only of it.
func TestChatIsKept(t *testing.T) {
	a := newTestApp(t)
	a.records = newRecordStore(a.configDir)
	a.addChat(chatItem{hostID: "studio", kind: chatText, text: "你好", state: chatDone})
	a.addChat(chatItem{hostID: "studio", kind: chatFile, name: "大.zip"}) // still going out
	a.addChat(chatItem{hostID: "mini", kind: chatClip, text: "别的电脑", state: chatDone})
	if _, all := recordFiles(t, a); bytes.Contains(all, []byte("你好")) {
		t.Fatal("readable on disk")
	}

	b := &App{configDir: a.configDir, records: newRecordStore(a.configDir)}
	items := b.chatOf("studio")
	if len(items) != 2 || items[0].text != "你好" || items[1].state != chatFailed {
		t.Fatalf("read %+v", items)
	}
	b.settings.LastTerminals = map[string][]SavedTerminal{"studio": {{ID: "x", Name: "终端"}}}
	b.clearRecords("studio")
	if names, _ := recordFiles(t, b); len(names) != 1 {
		t.Errorf("left: %v", names)
	}
	if len(b.chatOf("studio")) != 0 || len(b.chatOf("mini")) != 1 || len(b.settings.LastTerminals) != 0 {
		t.Errorf("after clearing: %d %d", len(b.chatOf("studio")), len(b.chatOf("mini")))
	}
}

// Only the newest messages stay, and one that waits is never dropped for being old.
func TestChatCap(t *testing.T) {
	a := &App{}
	a.addChat(chatItem{hostID: "h", kind: chatText, text: "等着", state: chatQueued})
	for range chatKept + 5 {
		a.addChat(chatItem{hostID: "h", kind: chatText, text: "x", state: chatDone})
	}
	if got := a.chatOf("h"); len(got) != chatKept || got[0].state != chatQueued {
		t.Fatalf("%d kept, first %v", len(got), got[0].state)
	}
}

// What was written while the computer was away goes out once it is connected, a file too.
func TestQueuedGoOut(t *testing.T) {
	a, tt := connectFake(t)
	host := a.chatHost()
	a.records = newRecordStore(a.configDir)
	ep := a.conn.Endpoint()
	a.disconnectRemote()

	file := filepath.Join(t.TempDir(), "说明.txt")
	_ = os.WriteFile(file, []byte("hi"), 0o600)
	a.addChat(chatItem{hostID: host, kind: chatText, text: "先写着", state: chatQueued})
	a.addChat(chatItem{hostID: host, kind: chatFile, name: "说明.txt", path: file, state: chatQueued})
	a.addChat(chatItem{hostID: host, kind: chatFile, name: "没了.txt", path: file + "x", state: chatQueued})
	a.addChat(chatItem{hostID: "another", kind: chatText, text: "给别人的", state: chatQueued})
	a.connectToEndpoint(ep)
	done := func() bool {
		it := a.chatOf(host)
		return it[0].state == chatDone && it[1].state == chatDone && it[2].state == chatFailed
	}
	if !pump(t, tt, 10*time.Second, done) {
		t.Fatalf("not sent: %+v", a.chatOf(host))
	}
	if saved := a.chatOf(host)[1].saved; saved != "" {
		t.Cleanup(func() { _ = os.Remove(saved) })
	}
	if a.chatOf("another")[0].state != chatQueued {
		t.Error("sent to the wrong computer")
	}
}

func TestTermTextKept(t *testing.T) {
	long := strings.Repeat("一行字\n", 20000) + "最后"
	if got := termTail(long + "\n\n"); len(got) > termTextKept || !strings.HasPrefix(got, "一行字\n") || !strings.HasSuffix(got, "最后") {
		t.Fatalf("%d bytes, %q…", len(got), got[:12])
	}
	a := newTestApp(t)
	a.records = newRecordStore(a.configDir)
	a.snapshot = protocol.StateSnapshot{Host: protocol.HostInfo{HostID: "h"}, Sessions: []protocol.TermSessionInfo{{SessionID: "1", Running: true, Cwd: "/w"}}}
	a.activeTermID, a.termFallbackLog = "1", "$ make\nok"
	a.keepTermText(true)
	a.records.flush()
	b := &App{records: newRecordStore(a.configDir)}
	if got := b.termTextsOf("h")["1"]; got.Text != "$ make\nok" || got.Cwd != "/w" {
		t.Fatalf("read %+v", got)
	}
	b.forgetEndedTerms(protocol.StateSnapshot{Host: protocol.HostInfo{HostID: "h"}})
	if len(b.termTextsOf("h")) != 0 {
		t.Error("an ended one is kept")
	}
}

func TestRecordsSkipUnchangedWrites(t *testing.T) {
	a := newTestApp(t)
	a.records = newRecordStore(a.configDir)
	host := "host-unchanged"
	a.snapshot = protocol.StateSnapshot{
		Host:     protocol.HostInfo{HostID: host},
		Sessions: []protocol.TermSessionInfo{{SessionID: "1", Running: true, Cwd: "/w"}},
		Apps: []protocol.AppEntry{{
			ID: "app1", Name: "Editor", Category: protocol.CategoryAICoding,
			Windows: []protocol.WindowInfo{{WindowID: 7, Title: "main.go"}},
		}},
	}
	a.activeTermID, a.termFallbackLog = "1", "$ go test\nok"

	past := time.Now().Add(-time.Hour)
	backdate := func(kind string) string {
		t.Helper()
		p := filepath.Join(a.records.dir, recordPath(host, kind))
		if err := os.Chtimes(p, past, past); err != nil {
			t.Fatalf("chtimes %s: %v", kind, err)
		}
		return p
	}
	assertUnchanged := func(kind, p string) {
		t.Helper()
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("stat %s: %v", kind, err)
		}
		if !info.ModTime().Equal(past) {
			t.Fatalf("%s was rewritten when unchanged (mtime %v != %v)", kind, info.ModTime(), past)
		}
	}

	// 1. Terminal text
	a.keepTermText(true)
	a.records.flush()
	tp := backdate(recTerms)
	a.keepTermText(true)
	a.records.flush()
	assertUnchanged(recTerms, tp)

	// 2. Windows list
	a.keepWindows(true)
	a.records.flush()
	wp := backdate(recWindows)
	a.keepWindows(true)
	a.records.flush()
	assertUnchanged(recWindows, wp)

	// 3. Screen still
	img := []byte("fake-jpeg-bytes")
	a.noteStill(1, img, nil, true)
	a.records.flush()
	sp := backdate(recScreen)
	a.noteStill(1, img, nil, true)
	a.records.flush()
	assertUnchanged(recScreen, sp)

	// 4. Wallpaper
	a.keepWallpaper(host, img, nil)
	a.records.flush()
	wpp := backdate(recWallpaper)
	a.keepWallpaper(host, img, nil)
	a.records.flush()
	assertUnchanged(recWallpaper, wpp)
}

func TestTrimScreenPeeksCapsDirectorySize(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-time.Hour)
	for i := range 50 {
		p := filepath.Join(dir, fmt.Sprintf("%02d.jpg", i))
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := base.Add(time.Duration(i) * time.Second)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	trimScreenPeeks(dir, 10)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 10 {
		t.Fatalf("kept %d files, want 10", len(entries))
	}
	// Oldest 40 (00..39) should be removed; newest 10 (40..49) kept.
	if _, err := os.Stat(filepath.Join(dir, "00.jpg")); !os.IsNotExist(err) {
		t.Fatal("oldest file 00.jpg was not evicted")
	}
	if _, err := os.Stat(filepath.Join(dir, "49.jpg")); err != nil {
		t.Fatalf("newest file 49.jpg missing: %v", err)
	}
}
