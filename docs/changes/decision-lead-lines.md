# V0.decision-lead-lines: a decision card's title keeps up to three lines in a short window

→ V0.one-decision, SPEC U26.

The decision card is capped at 58% of the thread's height. When that cap bit (a short window), the lead (the PR's
title) and the payload under it (the sensitive note, the command) shrank by the same rule, so the title could end up
one line high with its own scrollbar while the payload scrolled beside it. The lead of a decision card (`.dcard`) now
keeps its height, up to three lines, and only the payload shrinks and scrolls. A longer title still scrolls inside its
three lines. The question card is unchanged: its options do not shrink, so its question was never squeezed.

The phone needs no change: its card (`.m-q` in `.m-abody`) is one scroll and its question never shrinks.
