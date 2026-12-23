# V0.catch-up: a thread that changed since you last looked opens with one block that says what it asks, the agent's last step, what changed and where you left off

*Amended by V0.owner-words: the last thing said instead of the last step, and no block over a card in the dock. Amended by V0.remove-catch-up: the block is gone; a thread opens at its end with nothing over it.*

→ SPEC 13.5 (the Conversation tab), 6.4 (the seen mark it reads), V0.conversation-jumps (the end arrow's count and the jump it reuses), V0.next-step-dock (the card it points at). Part of the attention-centric redesign (move 6, resumption).

**Why.** Coming back to a thread, the owner had the end of the conversation and nothing else: no word of what changed while they were away, and no way back to where they stopped but scrolling. A suspended task is picked up again through a cue tied to it (Altmann and Trafton 2002), and the time to resume is about twice the normal gap between actions without one; interrupted people work faster but under more stress (Mark, Gudith and Klocke 2008). The block is that cue.

(1) **The last look.** The later of the host's seen mark (`view.seenAt`, SPEC 6.4, the same on every front) and the time this front last left the thread with its end in view (held for the page's life only). It is taken once when the thread opens: the seen mark that moves while the owner reads is this visit's. The owner's own message (the composer or the live view, not a message from another thread) is a look too: what came before it they had seen. No look, no block. The pure part is `web/src/catch-up.ts`.

(2) **What changed.** New messages are what the end arrow counts (`counts`, V0.conversation-jumps (6)) that arrived after the look. A change with a PR adds: "PR #N merged" when it merged after the look (GitHub's merge time, else when the change last moved); "New PR #N" when the change was made after it, with its CI when that is known; "CI failing on #N" or "CI passing on #N" when its facts moved after the look (`touchedAt`, which a poll that reads the same PR again does not move). Pending CI, a closed PR and a PR the owner dismissed say nothing. The block shows only when one of these exists: what the thread asks and its last step alone are not news.

(3) **What it says.** A heading "Since you looked" with how long ago; Needs you with the row's own reason, then "in the card below" when a question, approval or Run card stands in the dock, or Show when the waiting Run card is only in the conversation (it jumps there as `w` does). It never repeats the card. Last step: the agent's last text as one plain line, or its last tool call when that came after. Changed: the phrases of (2), messages first. Where you left off: scrolls the first new message to the top (as far as the view can scroll) and marks it with the jump ring.

(4) **Goes by itself.** The block goes once the owner scrolls up past where the news starts, comes back to the end after leaving it (they read through it), presses Where you left off, or presses ×. It does not come back for the same look; the next opening takes a new one.

(5) **Never interrupt the owner (U26).** It appears only when the owner opens a thread, over the top edge of the conversation in a zero-height sticky row (as the end arrow sits at the bottom), so the conversation still opens at its end and nothing under it moves. It takes no focus. While it shows, a message that arrives updates its count in place; nothing else changes, and it never touches the composer.

(6) **Both fronts.** One component in `Conversation` (`web/src/conversation-ui.tsx`), which the desktop and the phone share. The phone uses the touch roles, its 16 px side margin and 44 px controls (touch size).

Checked: `web/test/catch-up.test.ts` (the look, what counts as changed, the block's lines, when it goes); the layout test's V0.catch-up section on the phone and the desktop (at the top, inside the screen, the conversation still at its end, no focus taken, the lines, control sizes, the jump, and the block gone after scrolling past). The mock `?mock=rail&jumps=1&since=1&open=t_jumps` shows it.
