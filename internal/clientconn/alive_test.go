package clientconn

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"anyremote/internal/auth"
	"anyremote/internal/securechan"
)

// A connection the computer must have ended long ago isn't given time to answer.
func TestCheckAliveKnowsWhatIsGone(t *testing.T) {
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ws, err := up.Upgrade(w, r, nil); err == nil {
			defer ws.Close()
			_, _, _ = ws.ReadMessage() // says nothing
		}
	}))
	defer srv.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	c := &Client{ws: ws, wire: &heardConn{Conn: ws.NetConn()}}
	c.heard.Store(time.Now().Add(-time.Minute).UnixNano())
	ended := make(chan struct{})
	go func() { _, _, _ = ws.ReadMessage(); close(ended) }()
	time.Sleep(50 * time.Millisecond)
	c.CheckAlive(3*time.Second, time.Second, nil)
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Fatal("still waiting for an answer that can't come")
	}
}

// What the computer sent before the app slept is still there to read afterwards. It is no answer: a
// dead connection was given another 8 seconds for it.
func TestCheckAliveIsNotFooledByLeftovers(t *testing.T) {
	for _, tc := range []struct {
		name     string
		leftover bool // something read right after the check began
		later    bool // something new well after that, though no pong
		want     bool
	}{
		{"nothing", false, false, false},
		{"leftovers only", true, false, false},
		{"slow but there", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			host, err := auth.LoadOrCreateStore(t.TempDir(), "")
			if err != nil {
				t.Fatal(err)
			}
			phone, err := auth.LoadOrCreateStore(t.TempDir(), "")
			if err != nil {
				t.Fatal(err)
			}
			up := websocket.Upgrader{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if ws, err := up.Upgrade(w, r, nil); err == nil {
					defer ws.Close()
					sec, err := securechan.Server(ws, host.Identity(), time.Second)
					if err != nil {
						return
					}
					_, _, _ = sec.ReadMessage()
					_, _, _ = sec.ReadMessage()
				}
			}))
			defer srv.Close()
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close()
			sec, err := securechan.Client(ws, phone, host.Identity().DeviceID, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			c := &Client{ws: ws, sec: sec, wire: &heardConn{Conn: ws.NetConn()}, closed: make(chan struct{})}
			c.heard.Store(time.Now().UnixNano())
			if tc.leftover {
				time.AfterFunc(50*time.Millisecond, func() { c.heard.Store(time.Now().UnixNano()) })
			}
			if tc.later {
				time.AfterFunc(700*time.Millisecond, func() { c.heard.Store(time.Now().UnixNano()) })
			}
			doubts := 0
			if got := c.CheckAlive(time.Second, 200*time.Millisecond, func() { doubts++ }); got != tc.want {
				t.Fatalf("alive = %v, want %v", got, tc.want)
			}
			if doubts != 1 {
				t.Fatalf("called in doubt %d times, want once", doubts)
			}
		})
	}
}
