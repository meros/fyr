# V0.delivery-slot: the settled row shows what was delivered and where, in the row's PR slot

→ decision 0052 (left for later: "the settled row and the inbox show the delivery"). Builds on V0.delivered. SPEC U16.

(1) **The slot.** The inbox row's PR slot (desktop and phone share it, `web/src/row-ui.tsx`) is a delivery slot. Open work keeps it: a PR open on GitHub, or a change still `working` or in `review`, shows its chip as before. A settled thread whose `settle.delivery` names a kind shows the delivery instead (`web/src/delivery.ts`). A settled thread without one shows its ended PR as before.

(2) **The words.** The chip is the kind word and the ref in a few words: a GitHub issue or PR URL reads as its number, another URL as its host, `PR #N` as `#N`, a commit as its first 7 characters, a `t_` id as that thread's title, a path as its file name, a quoted change title without its quotes; a bare internal id (a Run card's) is left out ("ran"). Its title is the delivery's whole line (kind, ref, proof) and the agent's why. Landed kinds (`merged`, `pushed`, `ran`, `wrote`) read calm like a merged PR; the rest quiet.

(3) **The fronts.** On the desktop the ref is a link: a URL or a PR opens in a new tab, a thread opens in place; the proof is in the hover title. The phone has no hover and its long press opens the row's actions, so a tap on the chip (a 44 px target) shows the proof in place and a second tap hides it; a tap anywhere else on the row opens the thread, as on every phone row. A delivery without proof is a plain chip there.

(4) **Never interrupt.** Nothing appears by itself while the owner types: the chip shows only on a settled row, and it changes only when the thread settles or unsettles.

(5) **Tests.** `web/test/delivery-slot.test.ts`.
