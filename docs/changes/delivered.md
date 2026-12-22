# V0.delivered: a thread is done when its purpose is delivered, wherever the work landed; every kind of delivery settles by the project's one policy

*Amended by V0.hold-and-stopped: a delivery waits while the thread is on hold, and Finished holds only threads with one.*

→ decision 0052. Amends V0.settle-auto-merged (merged work is one kind, no longer the only one that settles by itself), V0.settle-request (1) and (3), V0.offer-new-settle (3), V0.merge-settle (2). SPEC 3.4, 5.12, 7.6.

(1) **The tool.** `settle_request {why, kind, ref?}`. `kind` is where the work landed: `merged`, `pushed`, `ran`, `wrote`, `handoff`, `sent`, `answered` or `cancelled` (`core.DeliveryKinds`). Another word is refused with the list. Open-ended or paused work does not call.

(2) **Checks.** Core checks `merged` (a change of the thread landed and did not end, no PR open; `ref` names the change, default any) and `ran` (a Run card's newest run, or the one `ref` names, ended with exit 0; one still running or failed is refused). The engine checks before the reduce (`Engine.CheckDelivery`): `pushed` (the commit, default HEAD, in the thread's folder or a change's worktree, contained in a remote-tracking branch; Fyr does not fetch), `wrote` (the path, relative to the thread's folder, exists; proof is its size and the start of its sha256, for a regular file up to 64 MB), `handoff` to a `t_` id (the thread exists). `pushed` and `wrote` without the host's proof, and `handoff` or `sent` without `ref`, are refused. A refusal changes nothing.

(3) **The policy** (`deliver`, `settleDelivered`, the after-step `settle.delivered`, after `settle.goal`). On a project set to settle the thread keeps `settleAsk {delivery, auto: true}` and settles once it is idle, nothing waits for the owner, no PR is open, it is not pinned, and for `answered` once the owner's view has seen its last activity. An auto delivery is no settle offer (no `settle-offer` claim, no chip) and counts as "settles when done". On a project that asks, every kind shows the chip with its delivery. A word without `kind` only shows the chip. A goal's settle rule is unchanged.

(4) **Every route through it.** The merge ask's `settle: true` at the landing (kind `merged`), the `in: "new"` chip's `settle: true` at its start (`handoff`), and the new `run_request {settle: true}` at exit 0 (`ran`). The Run card's result is then a `next` notice and does not wake the agent; a failure or Not now still wakes it.

(5) **The record.** `settle {at, delivery, why}`: settling on an ask (Fyr's or the owner's press of the chip) keeps what was delivered; unsettle and the owner's message clear it.

(6) **Pin.** Unpin turns an auto delivery into the owner's chip (V0.106: what waited for the pin does not fire).

(7) **Words.** The `settle_request` and `run_request` descriptions, the agent prompt's settle paragraph and its no-GitHub line, and the project's *Agent says done* line (desktop and phone share it).

(8) **Tests.** `internal/core/delivery_test.go` (every kind settles on a project that settles; an answer once read; a project that asks offers the chip and the press keeps the record; no kind only offers; refused claims; open PR, pin and a live run wait; the Run card's settle; the owner's message clears), `internal/core/settle_auto_merged_test.go`, `internal/engine/deliverycheck_test.go` (a push needs a remote branch, a file is found with its digest), `internal/engine/settle_request_test.go`, `web/test/settle-request.test.ts`.
