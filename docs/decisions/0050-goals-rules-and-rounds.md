# 0050 Goals, rules and rounds: less switching between threads, in three steps

Date: 2026-12-20 · Status: accepted (built: the Round, goals, the rules' host part) · Builds on 0024 (the change as a work item), 0049 (one route model, one ActionCard), V0.merge-brief · Learns from 0044 (withdrawn)

## Context

Fyr is built around the thread. An owner with many of them works on the level above: what is the goal, what waits for me, what may go on without me. Today they get there by opening threads one after another. Two things cost the most: the switch itself (find the card, load the context, answer, find the next), and answers that are always the same.

Keeper (0044) tried to solve this with a surface that described the work in a model's words. It was withdrawn: it was more to read beside everything there was already. So whatever comes next must take reading away.

## Options

1. **A board or panel over the threads.** It adds a place to read; the answers are still in the threads. This is 0044 again.
2. **Let Fyr answer more by itself.** It saves the most presses, but a merge is the owner's word on what goes live, and no record yet says which answers are always the same.
3. **Change how what waits is answered (a round), then give threads a shared purpose (goals), then let the owner turn repeated answers into rules.** Each step works alone and gives the next what it needs.

## Decision

Option 3, in this order.

1. **Rounds (accepted, V0.round).** Your move answered one card at a time, in place, on today's threads and records. The order is fixed at the start and grouped so that one context loads once. The merge card is the one that matters most: it is shown in its context and stays the owner's press.
2. **Goals (built, V0.goals-record and V0.goals-client).** A goal is a short text the owner writes, and threads belong to it. The round then groups by goal and gets one more kind of card. A goal's state is read from its threads' records.
3. **Rules (the host part is built, V0.goal-rules).** Where the owner gives the same answer again and again, a goal has a switch for it; only the owner's press turns one on, and each rule shows what it did. Fyr does not offer or suggest one.

Rules that hold for all three:

- **They replace reading.** No panel beside the work, no summary written by a model, no model call to build a card. *Amended by V0.goal-progress: the start of the lead's own last message shows on the goal's page, marked as its words; still no model call.*
- **Facts stay apart from claims** (V0.merge-brief): what Fyr read is never mixed with what an agent says.
- **No new way to approve.** A round calls the same commands as the thread's card. Auto-merge is neither added nor widened here.
- **Nothing promises an undo it does not have.** A sent answer or merge has none.

### Goals (V0.goals-record, SPEC 3.19)

- **A record of its own.** A thread's `parent` says where it was started, not what it is for: a good share of the large families are unrelated work begun in one place. A change's `group` and a project group mean other things. So only the owner makes a goal or chooses its threads; the one exception is a thread that a member's agent starts, which joins unless the agent says it is separate work.
- **Points, not progress.** A goal is done when its points are, and a point's state is worked out from merged changes and from the threads, or it is the owner's own tick. An agent writes the draft and links the work; it cannot tick, finish, or take away what is not done.
- **The owner's words win**, and the work never waits for the owner to read the draft.
- **One goal per thread.** Two would put a thread in two rows, and the row must replace rows.
- **The row replaces rows** (V0.goals-client, SPEC 13.6b). All threads is one press away and unchanged, so a goal never hides work for good. Without a goal nothing in the inbox is new.
- **Fyr offers a goal once, and guesses no members.** The offer is a notice in the thread that started three others; the owner ticks what belongs.
- **Finish is the bulk settle**, with its undo. It is not a second way to end threads.

### Rules per goal (V0.goal-rules, SPEC 3.19)

- **A switch on the goal, not a Rule of section 7.** A Rule belongs to one thread and an agent may arm some. These belong to the owner alone, cover many threads, and must stop at once, so they are read from the goal in the reduce that would act.
- **They act on records, never on words.** The agent's settle request is a call, a dead process is something Fyr saw. A cause Fyr cannot place leaves the card.
- **Settling needs no merge here.** V0.settle-auto-merged stays the rule everywhere else; in a goal the thread stays listed and the settle has an undo, which is what makes the opt-in safe.
- **A held push is not an act.** It leaves no line: the thread stands where it always does.

**Left out: moving main forward on this computer.** The fourth rule was to run an agent's plain fast-forward of main without a Run card, after passed checks, in a project without pull requests. The script can be parsed strictly and Fyr can run its own argv, but the checks cannot be established: Fyr's only observed check results come from a pull request on GitHub, and these projects have none. What it sees of a local test run is that a command ran and what it cost, not its result and not the commit it tested; the working tree may have differed from any commit. The agent's own report is not a fact. So the Run card stays. The rule becomes possible once Fyr runs a project's check itself, on a clean checkout of a named commit, and keeps the result for that commit. That is a feature of its own, and the next step if this card is still among the most pressed.

## Consequences

- The thread's cards must work without the thread around them: a question needs its own answer field, and a card's "Not now" needs words that do not clash with the round's.
- A card is known by a key made from the record behind it (a decision's id, a change and its head), so a new head is a new card and an answer never lands on something the owner has not seen.
- The round is kept per browser tab. Two devices can be in two rounds at once; what one answers, the other shows as no longer waiting.
- Measure after a week: thread switches should fall by about half, with no more merges stopped or reverted than before. If switches do not fall, goals should not be built on this.
- Several low-risk merges of one project share one card (V0.round-merges), each listed and openable, each landing by itself. The press is still the owner's, and "low risk" is the agent's word, so the card says so and Fyr's own signs (a sensitive mark or path) keep a merge off it.
