// anyremote-tailnet checks the built-in Tailscale node from a terminal: it signs in (printing the
// page to open), lists the devices on the tailnet, and with -connect connects to a computer and
// says which way the connection went.
//
//	anyremote-tailnet -connect 100.101.102.103:24946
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
	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
)

func main() {
	var (
		dir     = flag.String("config-dir", filepath.Join(os.TempDir(), "anyremote-tailnet-check"), "Where the check keeps its own identity and Tailscale login")
		control = flag.String("control", "", "Self-hosted control server, such as Headscale")
		connect = flag.String("connect", "", "A computer to connect to (tailnet address:port)")
		wait    = flag.Duration("wait", 3*time.Minute, "How long to wait for signing in")
		noNode  = flag.Bool("no-node", false, "Don't run a node of its own: connect over this machine's network (its Tailscale app, say)")
	)
	flag.Parse()

	store, err := auth.LoadOrCreateStore(*dir, "")
	if err != nil {
		log.Fatal(err)
	}
	host, _ := os.Hostname()
	if *noNode {
		if *connect == "" {
			log.Fatal("-no-node needs -connect")
		}
		connectTo(store, *connect)
		return
	}
	if err := tailnet.Start(tailnet.Config{Dir: filepath.Join(*dir, "tailnet"), Hostname: tailnet.Hostname("check-"+host, store.Identity().DeviceID), ControlURL: *control}); err != nil {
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

	connectTo(store, *connect)
}

// connectTo connects to the computer at endpoint as this check's own device, and reports the way.
func connectTo(store *auth.Store, endpoint string) {
	store.SetDeviceName("tailnet-check")
	start := time.Now()
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: endpoint, Store: store, UserInitiated: true, AskApproval: true, OnApproval: func(code string, _ protocol.HostInfo) {
		fmt.Println("Waiting for approval. Compare these digits on the computer:", code)
	}})
	if err != nil {
		log.Fatalf("connect %s: %v", endpoint, err)
	}
	defer cli.Close()
	fmt.Printf("Connected to %s (%s) in %s, route=%q\n", snap.Host.Hostname, snap.Host.HostID, time.Since(start).Round(time.Millisecond), cli.Route())
	h, _, _ := net.SplitHostPort(endpoint)
	for i := 0; i < 15 && tailnet.Running(); i++ {
		path, addr := tailnet.PeerPath(h)
		fmt.Printf("  WireGuard path to %s: %q %s\n", h, path, addr)
		if path == "direct" {
			break
		}
		time.Sleep(2 * time.Second)
	}
}
