# V0.status-today-first: the status page shows today's numbers without a press and is one scroll, with the hosts and quotas after them in plain words

→ SPEC 13.6, 3.18. *Amends V0.home-next-decision (5) (Today was folded whole), V0.usage-page (the usage was read only when Today opened), V0.day-chart (which numbers stand where), V0.refresh-2026 (4) (the foot strip of chips) and V0.versioned-releases (5) (the versions at the foot).*

Situation (`docs/INFORMATION.md`): a look at the status page. The owner's question is "does anything need me, and how is today going?". On a phone with several hosts and accounts the pinned foot took more than half the screen. What was left scrolled in a small window that ended at the all-clear line, and Today was a closed fold below it, so nothing showed that the numbers were there.

(1) **One scroll.** `.home` is the scroller on both fronts, and the hosts and quotas follow the content. The desktop had the same fault in a low window or with many accounts, so it gets the same order; its foot goes to the bottom of the pane when there is room.

(2) **Today at once.** After what needs the owner and a line for a host that is down: tokens, merged and open changes. "Chart and details" keeps the rest folded, and does not repeat those three. The playbook suggestions come after Today: they can wait, and with several projects they pushed the numbers off the screen. The phone's harbour is lower.

(3) **One light read.** The sum and the chart share one usage read (by hour, today): when the page opens, then every 5 minutes, and each minute while the fold is open. The number's room is held while it loads (U26). With no answer it says so and shows no 0; a later failed read keeps the last number. The fold names the hosts that are not counted.

(4) **Hosts and quotas in words.** "Load" and "Heavy jobs" instead of "ld" and "job"; the waiting jobs are said once, in the line below. The rail and the phone's load strip keep the short words, for lack of room. A quota is its name, "7 days: 11 %" and a bar, two side by side on the phone at 44 px; one with more than two windows takes a row. An old reading says "may be out of date". Long names wrap and nothing is cut.

(5) **Versions fold.** A build's id is not status (INFORMATION rule 3); "Fyr versions" has them one press away.

(6) **No interruption.** The page takes no focus and opens nothing. What arrives late (load, quotas) is drawn below the numbers.

(7) **Tests.** `web/test/status-today.test.ts` (the order, one read, held room, no answer, the quota's words); layout e2e "V0.status-today-first" at 390 x 844, 360 x 640 and 1280 x 800, one and three hosts, six quotas, long names, in all three states. The mock gains `&fleet=1` and `&fleet=3`.
