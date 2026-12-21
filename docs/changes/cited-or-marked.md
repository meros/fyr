# V0.cited-or-marked: a change note is cited in the SPEC section it changes, or says "No rule change."; the docs get an entry point

→ docs/changes/README.md, SPEC 0, 0.5, 1, 2, 6.1, 6.2, 6.2a, 6.5, 7.6, 12, 13.1 (U11), decision 0035, decision 0052.

Why: the README of this folder asked a change that alters a rule to update the SPEC section that states it, and nothing checked it. Most notes were never cited from the spec, so a reader of a section could not tell which later notes had changed it, and the spec still opened with the design the project started from rather than the model that runs.

(1) **The check.** `TestChangeNotesAreCitedOrMarked` (`docs/changes_test.go`): every note is cited as `V0.<name>` in `SPEC.md`, or carries the words "No rule change." The notes written before the check that are neither are listed in `docs/changes/uncited.txt`; the test fails when that list grows past its count, lists a note that is now cited or marked, or names a note that does not exist. The list only shrinks.

(2) **Forward pointers.** A note that amends an earlier one adds a line to the earlier note, `*Amended by V0.<name>: what changed.*`, as V0.delivered did on V0.settle-request and V0.settle-auto-merged.

(3) **Folded back** into their sections: the settle notes (3.4, 6.2a, 7.6, 8.2, 13.1 U11), the attention and section notes (6.1, 6.2a), the change notes (3.13) and V0.one-file-per-change (0.5).

(4) **An entry point.** `docs/CONCEPTS.md` names the concepts as built (thread, turn, ask, claim, sections, delivery and settle, Rule, Change with git and GitHub as the default adapter, Project, Goal, host and front); `docs/README.md` gives the reading order; `CLAUDE.md`, `README.md` and SPEC 0 point at it.

(5) **Marked, not removed.** SPEC 1 and 2 say which concepts are built and which are Post-v1; 6.2 is superseded by 6.2a; 6.1 gives the sections as built; 12 is the design, with no `Module` type in the code, and 12.4 names the tools that are gone. The duplicate rows V0.199, V0.207 and V0.212 keep their numbers, since code and tests cite them; 0.5 says which subject each means.

(6) **Stale lines.** The README no longer offers Keeper (withdrawn, V0.remove-keeper) and splits its features into general ones and those with GitHub; decision 0035's table notes the agy and pi adapters and decision 0052; SPEC 6.5 and U11 drop the "PR merged" group (V0.settle-subgroup); the default Rules of 7.6 are marked not built; `docs/PLAN.md` drops its hand-written status, which `PROCESS.md` puts in GitHub.
