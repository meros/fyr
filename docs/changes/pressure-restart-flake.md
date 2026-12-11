# V0.pressure-restart-flake: TestNoAutoRestartUnderPressure turns the pressure on before the mark and waits for held restarts, not a sleep

→ a test only; amends no rule.

**The flake.** `TestNoAutoRestartUnderPressure` failed once ("restarted while the host thrashes") in a full `go test ./...` on a host under memory pressure. It passes alone and beside busy loops on every core (50 of 50): a CPU-bound host still schedules Go's goroutines. It fails when the whole test process stalls, as it does when the host thrashes: stopping the process for 500 ms at random moments (`kill -STOP`/`-CONT`) failed 1 run in 40 serially.

**The cause, in the test.** The automatic restart is armed when the turn is marked unresponsive, with `RestartAfter` 300 ms. The test turned the fake pressure on only after its 20 ms poll saw the mark. A stall longer than 300 ms between the mark and that store let the restart timer fire on a calm host, and the restart was correct for what it saw. The `time.Sleep(900ms)` after it was a sleep standing in for a wait. The code (V0.153: a restart is held while the host thrashes) is right.

1. The pressure is on before the message is sent, so the restart timer can never see a calm host before the test lets it. `PressureMaxWait` is 1 ms so the ack check still marks the turn under pressure.
2. In place of the sleep the test waits until the pressure was asked twice after the mark: once marked, only the held restart asks it, so two asks are two restarts held. Then it checks no restart happened, turns the pressure off and waits for the automatic restart as before.
