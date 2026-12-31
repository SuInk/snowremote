package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"anyremote/internal/auth"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
	"anyremote/internal/terminalmcp"
	"anyremote/internal/wgnet"
)

// version is mygo.json's, set by the Makefile.
var version string

func main() {
	if len(os.Args) > 1 && os.Args[1] == "pair" {
		os.Exit(pairCommand(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if err := terminalmcp.Run(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	// Started again by itself for a small job (switching a phone-shaped screen to its Retina mode)?
	platform.RunHelper(os.Args)
	var (
		port       = flag.Int("port", protocol.DefaultPort, "TCP listen port for snowremoted")
		listenAddr = flag.String("listen", "", "Explicit listen address (default :<port>, dual-stack IPv4/IPv6)")
		pin        = flag.String("pin", "", "Also let in devices with this fixed pairing code")
		configDir  = flag.String("config-dir", "", "Custom configuration & key directory")
		stunURL    = flag.String("stun", strings.Join(protocol.DefaultSTUN(), ","), "Comma-separated STUN/TURN URLs (empty for LAN/Tailscale-only)")
		noMDNS     = flag.Bool("no-advertise", false, "Disable LAN UDP discovery beacons")
		tsOn       = flag.Bool("tailnet", true, "Run the built-in Tailscale node: devices on the same Tailscale account may ask to be let in")
		tsControl  = flag.String("tailnet-control", "", "Self-hosted control server for -tailnet, such as Headscale (default: Tailscale's own)")
		wgConf     = flag.String("wireguard", "", "A wg-quick configuration to join (default: wireguard.conf in the config directory, when there is one); its peers connect without a code")
		clipShare  = flag.Bool("clipboard", true, "Share this computer's clipboard text with connected devices")
		mapPorts   = flag.Bool("port-mapping", true, "Ask the router for a UDP port for a device's direct connection, while it is connected (UPnP, NAT-PMP, PCP)")
		reqPerm    = flag.Bool("request-permissions", false, "Trigger macOS Screen Recording & Accessibility permission prompts on startup")
	)
	if len(os.Args) > 1 && (os.Args[1] == "allow" || os.Args[1] == "deny") {
		os.Exit(answerCommand(os.Args[1] == "allow", os.Args[2:]))
	}
	flag.Parse()

	var ice []string
	for _, u := range strings.Split(*stunURL, ",") {
		u = strings.TrimSpace(u)
		if u != "" {
			ice = append(ice, u)
		}
	}

	dir := *configDir
	if dir == "" {
		dir = auth.DefaultConfigDir()
	}
	srv, err := host.NewServer(host.Config{
		ListenAddr: *listenAddr,
		Port:       *port,
		ConfigDir:  dir,
		FixedPIN:   *pin,
		ICEServers: ice,
		Advertise:  !*noMDNS,
		AppVersion: version,
	})
	if err != nil {
		log.Fatalf("failed to initialize snowremoted: %v", err)
	}

	srv.SetClipboardSharing(*clipShare)
	srv.SetPortMapping(*mapPorts)
	// New device group and Tailscale requests wait for "snowremoted allow".
	srv.SetAccess(true, *pin != "")
	srv.SetPairingApprover(approver(dir))
	if *reqPerm {
		srv.RequestPermissions()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	group, err := prepareGroup(dir, srv)
	if err != nil {
		log.Fatal(err)
	}
	if err := srv.Start(ctx); err != nil {
		log.Fatalf("failed to start snowremoted: %v", err)
	}

	serveGroup(ctx, dir, group, srv)
	if *tsOn {
		startTailnet(ctx, filepath.Join(dir, "tailnet"), *tsControl, srv.HostInfo().Hostname)
	}

	{
		path := *wgConf
		if path == "" {
			path = filepath.Join(dir, "wireguard.conf")
		}
		if b, err := os.ReadFile(path); err == nil {
			if err := wgnet.Start(string(b)); err != nil {
				log.Printf("wireguard: %v", err)
			} else {
				log.Printf("wireguard: up at %s", strings.Join(wgnet.Current().Addresses, ", "))
				go func() { <-ctx.Done(); wgnet.Stop() }()
			}
		} else if *wgConf != "" {
			log.Fatalf("wireguard: %v", err)
		}
	}

	info := srv.HostInfo()
	fmt.Println("==========================================================")
	fmt.Printf("  snowremoted Host Service (%s/%s)\n", info.OS, info.Arch)
	fmt.Println("==========================================================")
	fmt.Printf("  Host Name     : %s (ID: %s)\n", info.Hostname, info.HostID)
	fmt.Println("  Link devices  : snowremoted pair [code]")
	fmt.Println("  First access  : \"snowremoted allow <code>\"")
	if *pin != "" {
		fmt.Println("                  and devices with the fixed pairing code (-pin)")
	}
	fmt.Printf("  Listen Port   : %d\n", srv.Port())
	if len(info.Addresses) > 0 {
		fmt.Printf("  Reachable IPs : %s\n", strings.Join(info.Addresses, ", "))
	}
	fmt.Printf("  GUI Streaming : %v (ScreenRecording=%v, Accessibility=%v)\n",
		info.HasGUI, info.ScreenRecordingGranted, info.AccessibilityGranted)
	fmt.Println("  Headless CLI  : Ready (persistent PTY pool active)")
	fmt.Println("==========================================================")

	<-ctx.Done()
	fmt.Println("\nShutting down snowremoted...")
	platform.SettleDisplays()
}

// startTailnet runs the built-in Tailscale node and logs where it stands: the page to sign in at,
// then its tailnet address.
func startTailnet(ctx context.Context, dir, control, name string) {
	if err := tailnet.Start(tailnet.Config{Dir: dir, Hostname: tailnet.Hostname(name), ControlURL: control}); err != nil {
		log.Fatalf("tailnet: %v", err)
	}
	var lastAuth string
	var lastState tailnet.State
	stop := tailnet.Watch(func(st tailnet.Status) {
		if st.AuthURL != "" && st.AuthURL != lastAuth {
			lastAuth = st.AuthURL
			log.Printf("tailnet: sign in at %s", st.AuthURL)
		}
		if st.State != lastState {
			lastState = st.State
			log.Printf("tailnet: %s %s", st.State, strings.Join(st.IPs, ", "))
		}
	})
	go func() {
		<-ctx.Done()
		stop()
		tailnet.Stop()
	}()
}
