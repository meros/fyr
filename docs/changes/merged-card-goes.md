# V0.merged-card-goes: a merge card goes soon after its PR is merged on GitHub, and says so

→ V0.github-merge-recheck, V0.101, V0.199, V0.round, 5.10, U26, 13.6a. *Amends V0.github-merge-recheck (1): coming back to Fyr reads the PR of every merge card on screen, not only of one that links GitHub.*

**The situation:** the owner merges a PR on GitHub, comes back to Fyr, and the card still asks for the merge.

Why: the host reads PRs every 2 minutes, so a card could ask for up to that long after the merge. A host's log showed no lost ask: each closed at the next read, or soon after the host woke from sleep. The wait itself looked like a broken card. Reading the code found four more ways to wait or to end badly, fixed here too.

(1) **Coming back reads the PRs on screen.** When the page shows again, or its window has the focus again after 1.5 s or more, the client asks the host to read (`change.refresh`) the PRs of the merge cards in view and of Your move's rows. A merge card that comes on screen is read too, unless the host read its PR in the last 15 s. One PR is asked for at most once in 15 s and at most 12 PRs at a time; cards that still wait are read once more 10 s after the return, since GitHub may still be merging. The poll's interval does not change. A read-only device asks nothing.

(2) **A read asked for now is not lost and does not wait.** The poller's queue held 16 threads and dropped the rest without a word; it now keeps every one, once each. Reads asked for together go as one query per repo. A poll in progress serves them between its queries, not after its last deploy read. The read also closes the card of the same PR on the host's other threads.

(3) **The owner's read is not held back.** While the GitHub budget holds polls back (500 calls left, or a pause), a `change.refresh` was skipped without a word. It now runs as the owner's act, as a merge does.

(4) **Merge on a PR that is already merged ends well.** The host reads the PR before it merges, and now answers that it was already merged, also when it merged with a later commit; the thread's log says "#12 was already merged on GitHub". When the host knew it before the press arrived, the client waits up to 1.5 s for the news and says the same in place of an error. This holds for every Merge: the card, the row, the board and the PR tab. A closed PR says that there is nothing to merge.

(5) **The card says that it no longer waits.** In a thread, a merge card whose PR ended on GitHub stays in its place without its Merge button, and says so. It goes with Close, or by itself after 8 s, but not while the pointer or the focus is on it. The Round's card already stayed; it now names the reason.

(6) **One PR, however its URL is written.** An ask that named its PR in another case or with `/files` behind it did not find the PR's change, and was held as if Fyr had not read the PR.

**While the owner is typing:** the reads draw nothing. The card changes in its own place; it takes no focus and no key.

**Not changed.** A card of a host that is asleep or offline stays as last read until the host answers. When another question waits in the same thread, it takes the closed card's place at once, as after any answer given elsewhere.

Tests: `internal/github/merged_card_test.go`, `internal/core/merged_card_test.go`, `internal/engine/need_test.go`, `web/test/merged-elsewhere.test.ts`; the sections `V0.merged-card-goes` of `web/test/layout.e2e.mjs`.
