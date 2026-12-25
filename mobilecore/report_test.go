package mobilecore

import (
	"net"
	"strings"
	"testing"
	"time"
)

// A connection that failed leaves how it went, for a feedback about it, without the address.
func TestConnectReportAfterFailure(t *testing.T) {
	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := dead.Addr().String()
	_ = dead.Close()

	r := &recorder{}
	c, err := NewCore(t.TempDir(), "iPhone", r)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Disconnect()
	if got := c.ConnectReport(); got != "" {
		t.Fatalf("a report before anything was tried: %q", got)
	}
	seq, ctx := c.begin()
	c.trail.Begin(addr)
	go c.dial(ctx, seq, addr, nil, "", "", nil, false)
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && r.last().Phase != PhaseFailed; {
		time.Sleep(20 * time.Millisecond)
	}
	got := c.ConnectReport()
	if !strings.Contains(got, "没在运行") {
		t.Fatalf("it doesn't say what came of the try: %q", got)
	}
	if _, port, _ := net.SplitHostPort(addr); strings.Contains(got, "127.0.0.1") || strings.Contains(got, port) {
		t.Fatalf("the address is in it: %q", got)
	}
}
