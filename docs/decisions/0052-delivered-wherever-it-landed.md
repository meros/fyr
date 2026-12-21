# 0052 Delivered, wherever it landed: a thread is done when its purpose is delivered, and GitHub is one place work lands

Date: 2026-12-21 · Status: **accepted** (the owner asked for it); slice 1 is built (V0.delivered) · Amends 0024 (done = merged becomes the merged kind of delivery), 0035 (the forge is the default adapter, not the model), V0.settle-auto-merged, V0.settle-request (2), V0.changes-code-only (the reason it gave stays) · Spec: 3.4, 5.12, 7.6

## Context

Fyr decided "done" in pull-request terms. The only rule that let a thread leave the inbox on its agent's word was `EndsInMergedWork` (a change landed, no PR open). Five routes ended a thread, each with its own gate:

| Route | Settled by itself when |
|---|---|
| `settle_request` | a change of the thread landed |
| a merge ask with `settle: true` | the PR landed |
| an `in: "new"` chip with `settle: true` | the new thread started (no merged work needed) |
| a goal's settle rule | the agent asked under the rule (no merged work needed) |
| `watch {then: "settle"}` | its condition held |

Measured on one host over three days (19 to 21 Dec): 172 threads, 205 settles. Agents called `settle_request` 183 times; 117 of those got only the Settle chip. 78 of the owner's 102 presses of Settle came after such a chip, for work that was already delivered: research or a file written (29), a handoff (18), a Run card that exited 0 (16), a PR asked before its merge or on a project that asks (9), a question answered (6). The median press came 1.3 minutes after the chip, the longest after 38 hours. One thread merged and pushed its branch with a Run card and was never offered a settle at all, because none of its changes reached landed.

V0.settle-auto-merged (three days earlier) had a real reason: an answered question settled before the owner had read the answer, and a pause settled though nothing was done. Those two cases must stay fixed.

## Decision

1. **A thread is done when its purpose is delivered, wherever the work landed.** Merged, pushed, ran (a Run card exited 0), wrote (a file), handoff (another thread or a person has the rest), sent (a message, post, issue or mail left the host), answered (the reply is the deliverable), cancelled (the owner called it off). These are `core.DeliveryKind`. Open-ended work (exploring, options proposed, a discussion the owner will continue) and a pause have no delivery: the agent does not call, and the thread waits for the owner with no Settle offer.
2. **The agent says what and where; Fyr checks what it can.** `settle_request {why, kind, ref?}`. Core reads its own records: a landed change and no open PR (merged), the Run card's run and exit (ran). The host checks what only it can see, through one adapter per kind (`internal/engine/deliverycheck.go`): git for a push (a remote-tracking branch contains the commit; Fyr does not fetch), the file system for a file (its size and digest), the thread table for a handoff to a thread. A claim the facts contradict is refused with the next step, and nothing changes. `sent`, `answered` and `cancelled` cannot be checked and are the agent's word, as a message is.
3. **One policy for every route.** `deliver()` records the delivery on the thread. On a project set to settle (or under a goal's settle rule) Fyr settles the thread once it is idle, nothing waits for the owner, no PR is open and the thread is not pinned, and for `answered` once the owner has read it (the view's `seenAt` is not before the thread's activity). On a project that asks, the owner sees the Settle chip, now for every kind. The merge ask's `settle: true`, the handoff chip's `settle: true` and the new Run card `settle: true` all come through `deliver()`; the goal rule only makes the agent's word auto.
4. **The record stays.** A thread settled on a delivery keeps `settle.delivery` and `settle.why` (also when the owner pressed the chip), so the settled row and later readers know what was delivered and where. Unsettle and a new message clear it.
5. **GitHub is the default adapter, not the model.** A merged PR is one kind of delivery. A forge, a host, a file system or a chat each add a kind or a check behind the same seam, instead of a new settle path.

## Consequences

- An auto delivery asks nothing: it shows no chip and no settle-offer claim, and a pin turns it into the owner's chip (V0.106: what waited for the pin does not fire).
- A `settle_request` without `kind` (an older agent or CLI) only offers the chip, never settles by itself.
- A Run card with `settle: true` delivers on exit 0 and its result does not wake the agent; a failure or Not now still does.
- The prompt and the tool tell the agent not to call for open-ended or paused work, which V0.settle-request had asked it to.

## Left for later slices

- The settled row and the inbox show the delivery (kind, ref, proof) instead of only "settled"; the row's PR slot becomes a delivery slot. *Handed to its own thread by 0053.*
- The git adapter: a branch merged locally and pushed should make its change landed (today a change opened with `change_open` can stay `working`), and a direct push to the default branch makes no record. *0053: git is read when a Run card's command ends, so a branch the command merged and pushed lands before its result reduces (a branch merged after the thread's last run was the gap); a direct push needs no record, since `settle_request {kind: "pushed"}` delivers it.*
- The core rule vocabulary still names PRs (`noOpenPR`, "no open PR" in `workDone`); they become "nothing open on any adapter", with the open PR as the GitHub adapter's part. *Built by 0053 (V0.open-work).*
- GitHub merge mechanics (merge asks, the train, auto-merge) live in `internal/core`; they move behind the adapter seam with the rest of the PR model. *Built by 0053: they are core's forge files behind a test-enforced seam.*
