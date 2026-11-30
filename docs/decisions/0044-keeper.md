# 0044 Keeper: a surface with a lane that hands work back with its context; facts from Fyr, words from Keeper

Date: 2026-11-28 · Status: **withdrawn 2026-11-30** (V0.remove-keeper: the owner found it did not help and asked for it to be removed; accepted 2026-11-28) · Builds on D4, R17, SPEC 3.6, 12.7, 13.4 (the Coordinator), V0.115 (system agents), V0.stable-groups · Spec: 3.6, 12.4, 12.7, 13.4, 13.5; change files `keeper-return-cards`, `keeper-tracks`, `keeper-brief`, `keeper-lane`, `keeper-steer`

The research thread that led here planned this record as 0038; that number went to the Linux app meanwhile, so it is 0044.

## Context

Fyr tells the owner the state of each thread well. Keeping ten states in mind is easy for Fyr and hard for a person, but it is not where the owner's time goes. The costly moment is the next one: a thread finishes, the owner opens it, and has to rebuild why it exists, read what it did, work out what that means for the work around it, and decide. Today that is done by reading the transcript.

The patterns that hurt sit between threads: one goal split over several threads (a stack of PRs in two threads, where B fails only because A is not merged), threads settled while their PR is still open, follow-ups scattered by V0.thread-focus, and the owner prodding agents with "status?". Outside research on people who run many agents points the same way: awareness of what runs helps, but only with a cheap path back to the evidence; otherwise it does not raise trust.

## Options

1. **A Keeper thread.** A pinned thread that posts digests and answers. It competes with the work it describes, its messages are stale as soon as they are written, and nothing can be done from its prose.
2. **A board of tracks with a model-written paragraph each.** The glance works and pictures carry far more than paragraphs, but a model that writes facts ("live since 11:20") is sometimes wrong, and one wrong fact makes every other line suspect. Cards that re-sort move under the reader.
3. **A Keeper view with a lane.** The Status home grows tracks, a brief and a lane; facts are Fyr's templates, only inferred lines are the model's.
4. **Option 3 plus return cards and a queue by context.** The main effort goes to the hand-back: every run that ends with something for the owner gets a card that says why the thread exists, what it did, what it means for its neighbours, what to look at, and a suggested decision wired to an action Fyr has. Your move puts the rows of one context together, so one context loads once.

## Decision

Option 4.

1. **Keeper is a surface with a lane, not a thread and not a board.** It is a panel of the Status home on both fronts and a card docked at the top of a thread's conversation. It is never a row in the inbox.
2. **Facts from Fyr, words from Keeper.** Every sentence carries `kind: fact | inferred` and evidence refs. Merged, live, CI green, checks N of M, failed: only from Fyr's records, rendered from templates on the host. The model writes only what it reads into them, marked with a hollow dot in muted ink and said in the first person. A ref the model names is kept only when it points at something real (a PR of the thread, a failed check it ran, a `path:line` inside the repo, a track or thread Fyr has).
3. **The return card is the feature.** The `keeper` system job writes it when a run hands the thread back: it is done, or a merge, a failure, a settle offer or a command waits. A question does not get one: its own card says it. The card goes stale when the thread moves on, and the next return writes a new one. One call per return.
4. **The track is the unit, built from facts only.** Change `after` and `group`, the ↳ parent, a shared feature branch, a shared change record; the owner joins, leaves and renames. Keeper may suggest a join only as a proposal.
5. **Undo or propose; never answer, never approve.** Keeper's acts are proposals the owner accepts with one press; settle, snooze and pin then run with a 5 s undo. A merge proposal opens the thread, where the PR's own Merge asks as always. The level per project is Watch, Tidy (the default) or Steer (Keeper may also propose a plan of new threads). Keeper never answers a question in the owner's name and never approves a tool call or an effect.
6. **Never interrupt (U26).** A card that arrives while the thread is open does not dock under the owner; Your move keeps arrival order while the pointer or the finger is in it; the panel holds new data while the owner types in the lane or points at it.
7. **Bounded cost.** Facts cost nothing. One `keeper` call per return, a `keeperLane` call per brief (a return after 30 minutes, the morning, the end of the day) and per lane question; each job has a daily budget and stops with its reason.

## The four simulated rounds, in short

Each design was walked through eight scenarios built from this host's thread patterns (about 30 threads a morning over 6 projects, stacks across threads, settled threads with open PRs), with a simulated owner who works phone first in the morning, prods for status, and reads little.

- **Round 1, a Keeper thread:** failed the morning (47 digest messages), deep work (a row that turns done every 30 s) and trust (a digest that said deployed from the agent's own text). The chat answers to "where was I?" were the best part: keep talking, elsewhere.
- **Round 2, a board with AI paragraphs:** the glance worked; paragraphs did not fit a phone; a card said done for settled threads with open PRs; "live" was the model's reading of a log line, and the owner stopped trusting every bar. The model must never write facts, loose ends must be rules, cards must not move.
- **Round 3, the Keeper view:** passed the morning, deep work, "where was I", the short list and trust. A goal ("make the panel faster") stayed partial: whether Keeper starts threads itself is the owner's setting.
- **Round 4, return cards and the queue by context:** a two-hour thread judged in 50 s instead of 4 min of scrolling; three finished tracks decided with two context switches instead of four. The hand-back matters more than the overview.

These are simulated walkthroughs, not a study; real use should confirm them.

## Consequences

- Two new system jobs, `keeper` and `keeperLane`; the owner picks their provider and model in Settings like the others. Their default is the host's default provider's fast model (Haiku on Claude): a card reads a capped tail (thread_read's 8000 characters) and writes a few short lines, and it runs at every return, so it must be cheap and quick; the owner can raise either job to a larger model per job.
- `thread.keeper` is on the thread record and in the DTO; `keeper.card` and `keeper.stale` are in the thread's log.
- The Status home grows the Keeper panel; the inbox and the rows stay as they are, except that a fresh card's decision is a Your move row's second line and Your move puts one context's rows together.
- Deferred: the row summary written by the same call (SPEC 12.4), a picture per track, the "by track" lens in every section (U19), loose ends that need time rules beyond NotLiveAfter (a thread silent while its track waits on it), and Keeper starting threads by itself on Steer (a plan always waits for Accept).

## Amended 2026-11-28 (V0.keeper-now)

Real use showed the panel as built was a board of every goal the host ever had: settled work weeks old, quiet projects, thread ids for names, a growing chat and two tracks of more than fifty unrelated threads (a coordinator's children and a checkout's shared change record joined them). The owner's verdict: human readable, always-relevant overview, never quiet projects, phone first.

1. Point 1 becomes: **Keeper is a Now card, not a board and not a lane.** On the phone it sits at the top of the inbox screen; on the desktop it is the right pane while no thread is open. It shows only what a single row cannot: an order between threads, trouble left in settled or merged work, what can be closed, and goals of several threads, by project. Never ids, never a project in its quiet hours, never old settled work.
2. Point 4 adds: a ↳ parent, a shared change record and a shared feature branch join only a few threads (at most 6) close in time; the default branch's record joins none.
3. The anchor "since you looked" is the owner's Mark seen, kept on every host, not the last time the screen was left.
4. The lane becomes Ask: one answer at a time; the brief is no longer shown, its endpoint stays.
5. Point 6 adds: what arrives while the owner is in the card changes only the words of its foot ("N changes while you're here · show").

## Amended 2026-11-28 (V0.keeper-track-title)

1. Point 4 drops the ↳ parent as a join: an agent starts a thread for a separate topic, so the link joined a finished experiment, the spec it led to and the build of that spec into one goal. A follow-up of the same goal joins through its change group or after.
2. A track is named after its change group, else its newest thread that is not settled, so a settled first thread no longer names live work; its id stays the oldest thread's.

## Withdrawn 2026-11-30 (V0.remove-keeper)

In use Keeper did not earn its place, and the owner asked for it to go. Every part of it is removed: the return cards, the Now card, the tracks, the brief and the lane, the `keeper` and `keeperLane` system jobs, `host.keeper`, `thread.dismissKeeper`, `GET /api/keeper` and Your move's grouping by context. The record stays as the history of what was tried.
