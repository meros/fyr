# V0.state-glyphs: a moving thread's icon says what it does or waits for

→ SPEC U16 (the inbox row), V0.143 (the status line), V0.thread-claims, V0.rows-quiet.

A thread in Moving without you had two icons: a turning arc for Working and a dashed ring for Waiting. Thinking, a
command, an edit, a timer, CI and subagents all looked the same, and only the words on the line told them apart.

(1) **The host sends codes.** `Thread.activityKind` is what the run does now, set with `activity` from the stream
(agent/digest.go): `thinking`, `command`, `edit`, `read`, `search`, `web`, `agent`, `tool`, `approval` or `starting`;
it is cleared with `activity` when the run ends. `Attention.kind` is the claim the row comes from (`run`, `quota`, `ci`,
`watch`, `tasks`, `slot`, `machine`, …, the kinds of claims.go), so no client reads the words of a reason to draw it.

(2) **One glyph per thing** (web/src/glyph.ts, icons.tsx `ThreadIcon`), on the state icon's 16 px grid and in its ink:
a sparkle for thinking, a terminal with a cursor for a command, a pencil for an edit, a page for reading, a lens for a
search, a globe for the web, a tree of nodes for subagents, a bolt for another tool, a shield for an approval check.
Waiting: a clock for a watch on a time, an hourglass for a quota reset, a pipeline for CI, a merge for a merge in
flight, a terminal with dots for a background command, open nodes for subagents, a chip for the machine, a queue for a
held heavy job, a snowflake for a frozen thread, two arrows for a handover, a ring with a dot for another watch.
Every other state (asking, failed, done, …) keeps its state icon.

(3) **Only working glyphs move** (glyphs.css): the agent does something now. Each motion is small and slow (the sparkle
breathes, the cursor blinks, the pencil writes, the globe turns); waiting glyphs stand still, because nothing happens
until what they wait for does. Reduced motion stops all of it. The header chip and the status line no longer spin
their wrapper; the glyph moves by itself.

(4) **The same on both fronts.** The inbox row (row-ui.tsx `OneRowBody`, shared by desktop and phone), the header's
state chip, the status line above the composer and the phone's thread sheet draw `ThreadIcon`. A host from before
these codes is read from its lines (`Running …`, `Waiting for CI…`) and its waits.

Nothing appears by itself here: the icon changes in place, takes no focus and moves no text.
