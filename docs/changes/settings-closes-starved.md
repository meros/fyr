# V0.settings-closes-starved: the one-off timeout in "V0.119 settings closes desktop" was the host running out of memory, not a race; the test is unchanged

→ a test finding only; amends no rule and changes no code.

**What failed.** One `make test` run failed one layout check out of 8118: `V0.119 settings closes desktop 1280x700` timed out after 10 000 ms waiting for `?mock=rail&hosts=2&dialog=settings&page=hosts/desk/updates` to show `section[aria-label="Update history"] .sg-c` (or a crash card). The branch changed only a Go test and a doc. The same section had just passed the same wait for the other host (`lab`), and the 900 px run and the phone run passed it.

**The page has no race here.** The link puts `focus: "updates"` on the host page. `HostUpdates` gives `UpdateHistory` `force` from it, and `foldNow` opens a forced fold whatever is stored (`web/src/settings/settings-rows.tsx`, `settings-fold.ts`). The history mounts as soon as the host's updates view is read. `useSettingsData` reads it once when the host list arrives, and the mock answers at once, with no timer. Nothing on that path waits on wall time or depends on the order of two events. The test's 10 s is the limit of a wait on a condition, not a sleep that stands in for one.

**It does not reproduce.**

1. Alone: the two `settings closes` desktop sections plus the phone section (`FYR_LAYOUT_ONLY="settings closes"`) passed 100 runs out of 100, on a host already at a load average of 20 to 50 from other work.
2. Under load: with 12 busy loops on 8 cores beside them, 22 runs passed (90 timed waits for Update history, both hosts and both heights). The navigation plus that wait took a median of 1.5 s, a p95 of 3.4 s and at most 5.3 s against the 10 s limit.

**The host was starved when it failed.** The host's pressure log for the window of the failed run (about 21:15 to 21:36 local time) shows a load average of 53 to 100 on 8 cores and a memory "full" stall (every runnable task waiting on memory) about every two to five minutes, with `kswapd0` and `kcompactd0` among the busiest processes. Fyr reported the host's memory as critical at that moment, and the test job alone used about 62 % of the host. A headless tab that is paged out or not scheduled for 10 s misses any 10 s wait, and in a run of 594 jobs and 8118 checks it hit whichever wait was running. This one was the only casualty.

**So nothing changes.** Raising this one wait would only move the limit for one of thousands of waits and would hide a real hang for longer. A run that must pass while the host is that short of memory belongs to Fyr's admission of heavy jobs (V0.admission-memory), which holds a new test job while memory is short, not to the test.
