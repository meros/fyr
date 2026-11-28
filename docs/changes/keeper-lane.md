# V0.keeper-lane: Ask Keeper in its lane; answers in lines with evidence, track cards and proposals the owner accepts

→ decision 0044, decision 0028 (6), V0.keeper-tracks.

(1) **The lane.** An input and three suggested questions under the panel; Ask about this on a track asks with that track as context. POST /api/keeper/ask. Keeper reads the tracks, the loose ends, the last brief, the row states and, for a track asked about, capped reads of its threads (8000 characters over all of them). The lane keeps the last 60 messages on the host.

(2) **Proposals.** Settle, snooze (4 h), pin, a nudge (a message to one thread), a join of two threads into one track, and merge (it opens the thread, where the PR's own Merge asks). The host keeps only what the project's grant allows (V0.keeper-steer) and drops anything else, an approval or an answer above all. Accept runs the owner's own commands; settle, snooze and pin then offer Undo for 5 s. Not now declines. Each answer is recorded (`host.keeper` op `proposal`).

(3) **Never.** Keeper never answers a question in the owner's name, never approves a tool call or an effect, never runs a command and never edits code.

(4) **Never interrupt.** While the owner types in the lane or points at the panel, new data waits behind an Updates pill.
