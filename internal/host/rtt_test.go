package host

import (
	"context"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// A phone hears how long the way to the computer takes after connecting, when it asks and while it
// watches a picture, not all the time.
func TestPhoneTimesTheWayOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	srv, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "24681357"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Shutdown() }()
	phone, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	rtt, beat := make(chan int64, 20), make(chan struct{}, 20)
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: srv.ln.Addr().String(), PIN: "24681357", Store: phone, ForceTCP: true, RTTOnAsk: true,
		Callbacks: clientconn.Callbacks{
			OnRTT:  func(ms int64) { rtt <- ms },
			OnBeat: func() { beat <- struct{}{} },
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	told := func(when string) {
		t.Helper()
		select {
		case <-rtt:
		case <-time.After(5 * time.Second):
			t.Fatal("not told how long the way takes", when)
		}
	}
	told("after connecting")
	select {
	case <-beat:
	case <-time.After(10 * time.Second):
		t.Fatal("the connection isn't checked any more")
	}
	time.Sleep(300 * time.Millisecond) // for an answer to that check
	if len(rtt) != 0 {
		t.Fatal("told without having asked")
	}
	cli.MeasureRTT()
	told("when asked")

	// A picture's numbers come every second, and the way's time is among what is shown with them.
	stop := time.After(6 * time.Second)
	for heard := 0; heard < 2; {
		srv.broadcastEnvelope(protocol.MsgStreamStats, protocol.StreamStats{})
		select {
		case <-rtt:
			heard++
		case <-time.After(time.Second):
		case <-stop:
			t.Fatal("not told while watching a picture")
		}
	}
}
