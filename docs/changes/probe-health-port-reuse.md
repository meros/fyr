# V0.probe-health-port-reuse: the health probe's test keeps its port while the build stops answering

→ a test only; amends no rule.

**The flake.** On a PR that does not touch `internal/deploy`, `TestProbeHealthReportsTheLastAnswer` failed with `/healthz answered 404: 404 page not found`. The test stands for a build that answers /healthz with a 503 and then stops answering. It made the build stop by closing its server after 150 ms, which also freed its port. The deploy tests run in parallel and several of them listen on `127.0.0.1:0`. The kernel may hand the freed port to the next of those listeners. The fake GitHub server in `update_test.go` answers every unknown path with `http.NotFound`, so when it got the port, the probe's next request was answered by it with a 404. A later answer rightly replaces an earlier one in `probeHealth`, so the probe reported the 404. The code is right and the test gave its port away.

**How it was confirmed.** A throwaway copy of the old test bound a `http.NotFoundHandler` server to the freed port right after the close. The probe then reported `/healthz answered 404: 404 page not found` on every run, the text of the CI failure. The old test passed alone and beside busy loops on a quiet machine, because the window is only the time from the close to the next probe (up to 200 ms), and another listener must take that exact port in it.

1. The test's server keeps its listener for the whole test. It answers the first request with the 503 and drops every later connection without an answer (it hijacks and closes it). The probe still meets a connection error after the answer, and no other server can answer on that port.
2. The test no longer sleeps and no longer gives the probe a 500 ms budget. It ends the probe's context once its server has dropped a connection after the answer. A 30 s timeout only ends a hung probe, and the test then says that the probe never met the dropped connection.
