# V0.keeper-return-cards: a thread that hands work back gets Keeper's return card, docked above its conversation and said on its Your move row

→ decision 0044, V0.115, V0.stable-groups, U26. *Amends V0.stable-groups (inside a Your move group, one context's rows sit together) and SPEC 13.5 (the card docks at the top of the Conversation tab).*

Fyr knows each thread's state, but the owner still rebuilds a finished thread's context by reading its transcript before deciding. The return card does that reading at the moment the thread hands work back.

(1) **When.** A run hands the thread back when it is not running and its first claim is the owner's and not a question: it is done, a merge or another non-question ask waits, a change is ready or failed, the agent offers to settle, or a command waits for the owner's press. A question has its own card and gets none. Each return (its claim and the run count, `ReturnSig`) asks once (`thread.keeperDue`); the card is stale once the thread runs again or hands back something else, and the next return writes a new one. A result for a return the thread has left lands nothing.

(2) **What.** `why` (the change group and the stack it builds on as facts, then the model's one or two sentences from the owner's first ask), `did` (each PR's state and checks, a failure, a settle offer or a waiting command as facts, then up to three of the model's lines with evidence), `means` (Fyr's facts about the threads around it: what builds on it, what it waits on, a ↳ thread it started; then the model's expectation), `look` (one hunk worth a look) and `decision` (wired to Merge, the merge ask, Retry, Settle or Open PR; the model's first-person sentence, or Fyr's template when it wrote none). Every line is `fact` or `inferred`; refs the model names are kept only when real (a PR of the thread, a failed check, a `path:line` in the repo).

(3) **The job.** The system job `keeper` (Settings → Providers → Fyr's own calls → Keeper: return cards) reads the owner's first ask, Fyr's facts and the end of the conversation (thread_read's 8000-character cap) and writes JSON. Its default is the host's fast model: it runs at every return and writes a few lines. 300 calls a day; a spent budget leaves a card of facts that says why. The fake CLI (`internal/claude/fake`) answers its print runs, so the engine test runs the whole path.

(4) **The card, both fronts.** One component (`keeper-ui.tsx`) in the tab body both fronts share: the header line (Keeper, the decision while folded, Out of date when stale, fold, dismiss), the parts, evidence chips that open the PR, the check run, the file at its line or the thread. Inferred lines have a hollow dot and muted ink. The phone's targets are 44 px (touch), its chips reach 44 px with their hit area.

(5) **Your move.** A fresh card's decision is the row's second line on both fronts (`rows.ts`). Inside each Your move group, rows of one context (a change group, a stack by `after`, a ↳ lineage) sit together, the contexts in the order their first row arrived (`keeper.ts` `byContext`).

(6) **Never interrupt (U26).** A card that arrives while its thread is open does not dock under the owner: a docked card keeps its place and offers New card in its header line, which keeps its height; with none docked, the new card waits for the next visit (its decision is on the row already). Nothing takes the focus. Your move keeps arrival order while the pointer is in the section, or a finger touched it in the last 4 s (`needs-hold.ts`), and regroups after.

(7) **Deferred.** SPEC 12.4's row summary from the same call: the row still shows the agent's last text.
