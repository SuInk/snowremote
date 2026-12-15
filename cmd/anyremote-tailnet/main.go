// anyremote-tailnet checks the built-in Tailscale node from a terminal: it signs in (printing the
// page to open), lists the devices on the tailnet, and with -connect connects to a computer and
// says which way the connection went.
//
//	anyremote-tailnet -connect 100.101.102.103:7890 -pin 12345678
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/tailnet"
)

func main() {
	var (
		dir     = flag.String("config-dir", filepath.Join(os.TempDir(), "anyremote-tailnet-check"), "Where the check keeps its own identity and Tailscale login")
		control = flag.String("control", "", "Self-hosted control server, such as Headscale")
		connect = flag.String("connect", "", "A computer to connect to (tailnet address:port)")
		pin     = flag.String("pin", "", "Its pairing code, the first time")
		wait    = flag.Duration("wait", 3*time.Minute, "How long to wait for signing in")
	)
	flag.Parse()

	host, _ := os.Hostname()
	if err := tailnet.Start(tailnet.Config{Dir: filepath.Join(*dir, "tailnet"), Hostname: tailnet.Hostname(host + "-check"), ControlURL: *control}); err != nil {
		log.Fatal(err)
	}
	defer tailnet.Stop()
	shown := ""
	deadline := time.Now().Add(*wait)
	for !tailnet.Running() {
		st := tailnet.Current()
		if st.AuthURL != "" && st.AuthURL != shown {
			shown = st.AuthURL
			fmt.Println("Sign in at:", st.AuthURL)
		}
		if time.Now().After(deadline) {
			log.Fatalf("not on the tailnet after %s (state %s %s)", *wait, st.State, st.Error)
		}
		time.Sleep(500 * time.Millisecond)
	}
	st := tailnet.Current()
	fmt.Printf("On tailnet %s as %s %v\n", st.Tailnet, st.DNSName, st.IPs)
	for _, p := range st.Peers {
		fmt.Printf("  %-28s %-16v online=%v %s %s\n", p.Name, p.IPs, p.Online, p.Path, p.PathAddr)
	}
	if *connect == "" {
		return
	}

	store, err := auth.LoadOrCreateStore(*dir, "")
	if err != nil {
		log.Fatal(err)
	}
	store.SetDeviceName("tailnet-check")
	start := time.Now()
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: *connect, PIN: *pin, Store: store})
	if err != nil {
		log.Fatalf("connect %s: %v", *connect, err)
	}
	defer cli.Close()
	fmt.Printf("Connected to %s (%s) in %s, route=%q\n", snap.Host.Hostname, snap.Host.HostID, time.Since(start).Round(time.Millisecond), cli.Route())
	h, _, _ := net.SplitHostPort(*connect)
	for i := 0; i < 15; i++ {
		path, addr := tailnet.PeerPath(h)
		fmt.Printf("  WireGuard path to %s: %q %s\n", h, path, addr)
		if path == "direct" {
			break
		}
		time.Sleep(2 * time.Second)
	}
}
