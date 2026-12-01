# V0.thread-chips: the thread header's work chips are one component on both fronts

*Amends V0.98 (6), V0.multi-pr, V0.thread-issues, V0.59 (8) and V0.wakeups-via-watch on the phone.*

The thread header's chips for its work (each open PR, the linked issues, a change without a PR, the settle line and
the agent's wake-up) were written twice, in `thread.tsx` and `phone.tsx`, and kept in step by comments ("as the desktop
header shows it"). They are now one component, `ThreadChips` in `web/src/thread-chips.tsx`, which each front draws
with its look (`DESKTOP_CHIPS`, `PHONE_CHIPS`), as the inbox row does (`row-ui.tsx`).

(1) **The differences that stay, each with its reason in `ChipsLook`.** The chip skin (`.chip` on the desktop,
`.m-chip` in phone.css). On the phone each chip that takes a press stands in a 44 px tap target. The desktop's PR chip
is a link, so a middle or modifier click opens the PR on GitHub; the phone has neither, so its chip is a button that
opens the PR tab. The × that dismisses a merged or closed PR is on the desktop only: beside a 44 px chip it would be a
tap target under 44 px, and the phone dismisses it in the PR tab.

(2) **The differences that go.** On the phone the change chip and the settle line stood inside the Details button, so
a tap on the change chip opened Details where the desktop's opens the Changes tab. They now stand after it with the
PRs, the issues and the wake-up, in the desktop's order (PRs, issues, change, settle line, wake-up), and a tap on the
change chip opens the Changes tab. The phone's issue chip carries the `issue` class as the desktop's does.

(3) **Not in this change.** The chips before them (state, project, host, agent pill, tokens, folder, previews) are
already shared components; their placement on the phone (inside or after the Details button, the started-by line in
the title row, the offline host as a line under the chips) keeps its stated reasons. The chips keep their own classes
and are not moved onto `ui/Chip`: the header's CSS and the layout test's selectors (`.chip.pr`, `.m-chip.prc`) style
and find them, and the chip skins are being mapped to the `--ui-*` tokens in their own change.

(4) **Test.** `web/test/layout.e2e.mjs` V0.thread-chips, desktop and phone: the stacked thread (`?mock=1&open=t_stack`)
shows the same three PR chips in the same order on both fronts; on the phone no PR, change or wake chip is inside the
Details button and every tap target is at least 44 px; a press on the first PR chip opens the PR tab with that chip
marked as the current one.
