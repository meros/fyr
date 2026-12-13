# V0.fyrd-pprof: fyrd serves Go's profiler on a socket in its data folder

(1) **Why.** On a busy host fyrd held about 450 MB resident (617 MB at its peak), almost all of it Go heap, and used about 4 % of a core while idle. Nothing showed where the heap or the CPU went: fyrd had no profiler and the host has no `perf`. Making fyrd smaller and cheaper starts with profiles of the real process.

(2) **What.** `fyrd serve` listens on the Unix socket `pprof.sock` in its data folder and serves `net/http/pprof` there, on a mux of its own (`cmd/fyrd/pprof.go`). The socket is mode 0600 inside the 0700 data folder: only the user who runs fyrd reaches it, and no network listener changes. A stale socket from the previous run is replaced. A failed listen is logged and fyrd runs on without it.

(3) **Use.** `curl --unix-socket ~/.local/share/fyr/pprof.sock -o heap.pb.gz http://x/debug/pprof/heap`, then `go tool pprof heap.pb.gz`; `/debug/pprof/profile?seconds=60` for CPU, `/debug/pprof/goroutine?debug=1` for goroutines.

Test: `cmd/fyrd/pprof_test.go`.
