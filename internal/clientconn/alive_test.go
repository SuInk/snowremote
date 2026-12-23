package clientconn

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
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
	c := &Client{ws: ws}
	c.heard.Store(time.Now().Add(-time.Minute).UnixNano())
	ended := make(chan struct{})
	go func() { _, _, _ = ws.ReadMessage(); close(ended) }()
	time.Sleep(50 * time.Millisecond)
	c.CheckAlive(3 * time.Second)
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Fatal("still waiting for an answer that can't come")
	}
}
