# V0.keeper-tracks: tracks of threads built from facts, their stage, and loose ends, in the Keeper panel of the Status home

→ decision 0044, V0.status-home, V0.stable-groups.

One goal is often several threads (a stack of PRs, a follow-up, a ↳ thread), and each row is right on its own while together they say nothing.

(1) **The builder (`core.BuildTracks`).** Threads join on facts only: a change's `after` naming another thread's change, a change `group` they share, the ↳ parent, a feature branch they share in one repo (never the default branch), a change record two threads show. The owner joins, leaves and renames (`host.keeper` ops `join`, `leave`, `rename`). Archived and shelved threads are in none. A track's id is `tr_` and its oldest thread's id; tracks are in the order they started, so a track never moves because it changed.

(2) **The stage (`core.TrackStage`)** is pure: settled when every thread is (and every change landed), live or landed when every change is, review while a PR is open, building while a change is going, exploring before any change. Its facts line lists its PRs in order with their state; its inferred line is the newest fresh return card's.

(3) **Loose ends (`core.LooseEnds`)** are rules over facts: a settled thread whose PR is open or conflicting; a PR that fails CI while a change it builds on is not merged; a change merged `NotLiveAfter` (2 h) ago whose deploy stage is not ok.

(4) **The panel.** GET /api/keeper. The Status home shows the tracks as cards (stage, facts, Keeper's line, a dot when changed since the owner looked; a press shows its threads and Ask about this) and the loose ends with Open; one component on both fronts.

(5) **Not built.** A picture per track and the "by track" lens in every section (U19).
