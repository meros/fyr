package main

import (
	"time"

	"github.com/meros/fyr/internal/peerwire"
)

// peerConfig is the peer side's part of the config (internal/peerwire).
func peerConfig(cfg config) peerwire.SideConfig {
	every := time.Duration(cfg.PeerEverySeconds) * time.Second
	if cfg.PeerEveryMillis > 0 {
		every = time.Duration(cfg.PeerEveryMillis) * time.Millisecond
	}
	return peerwire.SideConfig{
		Config: peerwire.Config{PeerListen: cfg.PeerListen, LANBusFile: cfg.LANBusFile, MDNS: cfg.Discovery.MDNS == nil || *cfg.Discovery.MDNS,
			LinkBackoff: time.Duration(cfg.LinkBackoffMillis) * time.Millisecond, LinkDial: time.Duration(cfg.LinkDialMillis) * time.Millisecond,
			LinkMaxBackoff: time.Duration(cfg.LinkMaxBackoffMillis) * time.Millisecond,
			Every:          every, OwnerLogin: cfg.OwnerLogin, TSSocket: cfg.tsSocket()},
		ResolveFile: cfg.ResolveFile, RootCAs: cfg.RootCAs, ServePort: servePort(cfg), ConfigNote: cfg.watch.Note,
	}
}

func servePort(cfg config) int {
	if len(cfg.PeerPorts) > 0 {
		return cfg.PeerPorts[0]
	}
	return 7443
}
