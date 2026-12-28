# V0.sse-offline-mock: the SSE reconnect test's mock browser goes offline the way a browser does

→ tests only. No rule change.

**The flake.** `SSE race: onOffline during hello loadAll …` (`web/test/sse-reconnect.test.ts`) failed once in CI on an unrelated PR: the connection states were `connecting, offline, connecting` where the test wants `connecting, offline`. The test fires `offline` on its fake window but left `navigator.onLine` true. A real browser sets it to false first, and the stream uses it to pick its wait: offline waits `BACKOFF_MAX_MS` (15 s) for `online`, otherwise about 500 ms. So in the test, `retry()` armed a real ~500 ms reconnect timer, and the test then waited twice with a 15 ms `setTimeout`. On a loaded runner those waits ran past the timer, which reconnected and reported `connecting`. The test depended on wall time.

**Reproduced.** Run alone 20 times on an idle machine: no failures. 20 times with two busy loops per CPU beside it: 3 failures, each with the extra `connecting`. After the change, 50 times under the same load: none.

1. `installBrowserMocks` installs a `navigator` (put back after the test) whose `onLine` the fake window flips before it fires `offline` or `online`, as a browser does. The offline test now arms the 15 s wait, which `api.stop()` clears, so no timer fires while the test runs.
2. The pagehide test closes the stream without a retry timer, so it never had this race. The other tests in the file fire neither event.
