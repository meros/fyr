# V0.offer-new-settle: a chip that hands the work to a new thread can settle the thread that offered it

→ SPEC 5.13, 5.14; V0.60 (4), V0.71 (2), V0.next-step-chips, V0.settle-request, V0.merge-settle. Closes #1083.

(1) **The cause.** When the owner pressed an agent's `in: "new"` chip, the press ended when the new thread existed, and its result ("Started thread <id>.") woke the offering agent with a `[Fyr]` notice (V0.71 (2), V0.60 (4)). That agent's only act was `settle_request`: it could not settle earlier, because its chip still waited for the owner. In one day 9 such notices came, and 5 woke an agent for a turn that carried no decision.

(2) **settle: true.** `offer_action {on: "thread", run: "agent", in: "new", settle: true}` says the chip is the agent's last step, as `change_request {ask: "merge", settle: true}` does for a merge. Fyr reads the project's "Agent says done" setting at the offer, as for a merge ask. `settle` on any other action (`in: "this"`, a script, a view action) is refused.

(3) **On a successful start.** When the press starts the new thread, Fyr does what the agent's `settle_request` would have done: on a project that settles on request it arms "settle when done" as the agent's; otherwise the owner sees the Settle chip, "Settle: handed off: <label>". A thread already settled or archived stays as it is. The result is still an `action` event and still told to the agent, but as a `next` notice: it waits for the agent's next turn and wakes nothing. The event `settle.onStart` records it.

(4) **Unchanged.** A failed start wakes the agent as before and settles nothing. A chip without `settle` behaves as before. The owner's press and what the chip shows are the same; the digest does not change.

(5) **The steer.** The `offer_action` description and the Fyr prompt's line on chips name `settle: true` for an `in: "new"` chip that is the agent's last step.

`TestOfferNewSettleSettlesOnStart` (core) checks it.
