# V0.home-next-decision: with no thread open, the status screen leads with the next decision, a calm all clear, or host unreachable

→ V0.status-home, V0.day-chart, V0.usage-page, SPEC 13.6 (new), 3.18. *Amends V0.status-home (3) (the summary line goes; the screen leads with one of three states) and V0.day-chart and V0.usage-page (their blocks fold under Today).*

The screen with no thread open was led by the day's charts: the largest thing on it was a token bar chart, the count of what needed the owner was a small line that did nothing, and "nothing needs you" was a grey line above the charts. Calm technology asks the opposite: the centre holds what needs the owner, quiet is shown as quiet, and a broken link must never look like a quiet one.

(1) **Three states, in this order.** `homeMode` in `home.ts`: **off** when the browser is offline or no host answers; **next** when Your move has a thread; **clear** otherwise. The screen's root carries it as `data-mode`.

(2) **Your move.** The first thread in Your move's order is a card (state word with its icon, project, title, reason without the echo of the state, `rowDetail`) with one primary button: Answer, Review or Open, which opens the thread where its Decision card is. A green PR is Review here, no longer Merge in place: the decision is read in its thread before it is pressed. The next two follow as lines; "All n in Your move →" goes to the list. On the desktop the button shows `Enter`, and Enter with no row marked and no thread open opens the card's thread (read from the screen, so the key does what is shown).

(3) **All clear.** "Nothing needs you" in the title role is the lead, over a still harbour drawn in SVG: the lighthouse (`/logo.png`) on its rock at a horizon, a moon and still water, in line colours. One line says what moves and when the next wake-up is (`clearLine`, `nextWake`: "4 agents moving · next wakes 9 Dec 06:00", "Nothing moving"). Under it a strip 4 px high has a segment per moving thread, `ink-muted` and without motion; a press on a segment opens its thread.

(4) **Host unreachable.** The same harbour with the lighthouse greyed, no moon or water and a broken horizon; the failed diamond and "Host unreachable" in `signal-ink`; and why (`offLine`): the browser has no answer from Fyr, or which host has not answered since when, that the list is the last copy and that Fyr tries again by itself. It never shows the all-clear words or a card. When only some hosts are down, the lead stays and a line in signal ink names them (`partlyDown`: "host-b unreachable since 14:07").

(5) **Today folds.** The day's numbers and chart (V0.day-chart) and today's tokens (V0.usage-page) sit in a `<details>` "Today", closed when the screen is drawn; they are built and the usage is read only while it is open.

(6) **Both fronts, and no interruption.** One component (`home-ui.tsx`). The phone uses the touch roles, 44 px targets and names no keys (no keyboard). Nothing appears that takes the focus, opens a sheet or changes a key while the owner types: the card changes with Your move like the list does, and only the owner's press or Enter (U26) opens anything. No motion anywhere on the screen.

(7) **Tests.** `web/test/home.test.ts` (the moves' verbs and reasons, the mode order, the all-clear line and next wake-up, the unreachable and part-down lines); layout e2e "V0.home-next-decision desktop" and "phone" (the card is the first needs row, at most two lines, Today folded, Enter opens it on the desktop, 44 px on the phone; all clear with a still, thin strip that counts the line's movers; unreachable in signal ink and never all clear; no focus taken, no sideways scroll), and the phone screens "status all clear" and "status unreachable" in the layout invariants. The mock gains `&calm=1` (no thread needs the owner).

*Amended by V0.status-today-first: today's main numbers show without a press, the page is one scroll, and only the chart and details fold.*
