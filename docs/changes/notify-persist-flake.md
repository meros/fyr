# V0.notify-persist-flake: the tests of delayed pushes across a front restart move the stored deadline and no longer race it

→ V0.persist-delayed-pushes, V0.fix-flakes. No rule change.

`TestQuotaResetPushSurvivesRestart` (`internal/front/notify_persist_test.go`) failed now and then on a busy host with `timed out waiting for quota reset push from f2`.

**The cause is in the test.** It gave the first front a `NotifyDelay` of 250 ms and had to see the reset arrive and stop that front inside that time. When this took longer, the first front sent the push itself and cleared the stored record, as it should, and the second front had nothing to resume. The other tests in the file had the same budget, with delays of 100 ms to 1.5 s; three of them skipped themselves when the machine was too slow, and so tested nothing then.

**The fix.** Every front in these tests has a `NotifyDelay` of an hour, so none sends a delayed push it planned itself. The deadline arrives because the test moves `Due` in the store while no front runs. What must be kept or dropped at a restart is read from the store once the host is online, which is after the front took up its stored pushes. The sleeps that looked for a push that must not come are gone: the store is empty after delivery, so a later front has nothing to send, or another push that comes due later shows that the first had its chance.

**`eventually`** in the same package gave up 5 s after it started, by the clock. A test process that was frozen or starved for that long failed without looking again. It now counts 250 looks with 20 ms between them, so time in which the test did not run does not count.

**Numbers.** With a 400 ms delay before the first front stops, the quota and the blocked test failed 3 of 3 runs before, and the whole file passed 10 of 10 after. Without the delay, with `-race` and two busy loops per core, it passed 50 of 50.
