package main

import (
	"log"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"path/filepath"
)

// pprofSocket is the Unix socket in the data folder where fyrd serves Go's
// profiler (V0.fyrd-pprof). A socket, not a port: only the user who owns
// the data folder reaches it, and nothing listens on the network.
// Read it with: curl --unix-socket <data>/pprof.sock http://x/debug/pprof/heap
const pprofSocket = "pprof.sock"

// pprofHandler is net/http/pprof's routes on their own mux, so they never
// reach the host or front handlers.
func pprofHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	return mux
}

// listenPprof makes the profiler's socket in data, replacing one a previous
// run left, and narrows it to its owner. It fails soft: Fyr runs on without
// a profiler.
func listenPprof(data string) net.Listener {
	path := filepath.Join(data, pprofSocket)
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		log.Printf("pprof: %v; serving no profiler", err)
		return nil
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		log.Printf("pprof: %v; serving no profiler", err)
		return nil
	}
	return l
}
