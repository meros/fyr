# V0.calm-chrome: red means failed and amber means needs you, so load, CPU and the Settings and Changes counts turn neutral and the phone's header shows the connection and load only while they are news

→ V0.state-colors. Amends SPEC U9 (the palette) and `design/system/README.md`, State colour. Amends V0.99, V0.166 and V0.167 (the load meters' colour levels), V0.thread-load-chip (the row's CPU colour), V0.settings-ia (the gear's and the nav's badges) and V0.conversation-jumps (the jump to the next waiting card).

**Why.** Red was on screen all the time, even when nothing ran:
- the load readout (`ld 130% / job 95%+1`), twice on the desktop (the rail and the home pane's footer) and in the phone's header;
- the Settings and Changes counts on the rail;
- the CPU figure and its bar on a working row;
- the board's Needs you column head and the conversation's jump to the next card that waits.

The Settings nav's counts were amber. A colour that is always on stops meaning anything. Studies of clinical alarms find that 85–99 % of them need no action (alarm fatigue), and calm technology's rule is that normal is not news. None of these readouts said that something failed, and the counts and the heads already had their own place.

1. **Red (`signal`) is for something that failed** and needs the owner, plus two conventions that are not states: a press that destroys and a diff's removed lines. **Amber (`beam`) is for needs you.** The board's Needs you head and the jump to the next card that waits become `beam-ink`.
2. **Load and CPU are `ink-muted` at every level.** This covers the rail's and the phone's meters (both bars, the undeclared hatch), the row's CPU and its bar, a thread's CPU spark and the Settings host tabs' load figure. The length of a bar is the reading. When the load changes an outcome, words under the meters say what, in `ink` (`loadNews`, `web/src/host-load.ts`):
   - "busy · jobs about 3× slower": a new job runs 3× slower or more;
   - "busy · jobs run slower": on a host that does not measure the slowdown, the load is past the cores;
   - "memory short": memory stalls hard;
   - "1 job waits": a heavy job waits.

   The load card's Busy and Overloaded and its hot rows are ink and strong. A quota near its end is ink and strong too: nothing failed.
3. **The Settings and Changes counts are neutral:** ink on `raised` with a `line-strong` ring. The badge is `raised`, not `sunken`, because the rail is itself drawn in `sunken` and a sunken badge vanished on it. They count only what needs the owner (V0.settings-ia, the changes that need you). The Yours count stays the one amber number on the rail. The Settings nav's counts and the host tabs' counts are neutral the same way; a page's own row still says "Needs you" in amber.
4. **The phone's header shows only what is news.** The connection shows only while it is not live. The load strip shows only while a host is offline or its load is news (`stripNews`). With one host, its words sit beside the meters, two lines at most; with several hosts there is no room on a 360 px phone, so the words are in the strip's label. The More sheet gains a Host load row that opens the same sheet and carries the words. The desktop rail keeps both: they sit in its own slot and take no room from anything else. When the strip or the connection appears, it only shifts the header's own items. It never takes the focus or moves the field the owner types in (U26).
5. **Guard.** `web/test/state-colors.test.ts` names every stylesheet rule that reads `signal` or `beam`, grouped as failed, destroys, needs you, and four known exceptions left to the threads that own those surfaces:
   - the owner's message bubble;
   - a failure a tool group got past (two rules);
   - "moved first" in the heavy queue.

   The test fails on a new use that is not on the list and on a listed rule that no longer uses the hue. It also fails when the rail's Settings or Changes count goes back to red or amber.

Desktop and phone change together.
