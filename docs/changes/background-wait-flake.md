# V0.background-wait-flake: the old-CLI background test no longer races the clock

→ tests only; SPEC 0.5 (V0.background-on-message).

`TestMessageWaitsWhenCLICannotBackground` failed once in a full `go test ./...` on a loaded host with `summary "echo: steer A"`. The fake CLI's `long 400` ended its foreground command when 400 ms had passed, whether or not the test's message had reached it. When `thread.send` took longer than that, the tool call returned with an empty queue, and "steer A" then ran as a turn of its own ("echo:") instead of being taken in at the command's end. Running it 50 times beside busy loops on every core passed, so the window is narrow. With `long 1` it fails every time with the same message, which confirms the cause. The host was right.

The fake now takes `long N queued`: the foreground command ends only once N ms have passed and a message waits in its queue. The test uses `long 100 queued`. It passes with `long 1 queued` too (20 runs), and 50 runs under load pass.
