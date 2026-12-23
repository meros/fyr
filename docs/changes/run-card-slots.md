# V0.run-card-slots: a Run card that ran and ended holds no action slot, so a long-lived thread can always post a new one

→ V0.149, V0.run-card-keeps-run, V0.run-card-replaces, SPEC 5.13 and the built limits.

A thread holds at most 12 actions, and every Run card counted, also one that ran days ago. A card that ran stays so its result stays in the conversation, and nothing but the owner's Close took it away. After about a dozen Run cards a long-lived thread could post none: `run_request` answered "at most 12 actions here; remove one first", and the agent had no tool that named a way out.

(1) **Ended cards hold no slot.** The limit of 12 counts a holder's open actions: chips, Run cards that wait on the owner and Run cards that run. A Run card whose last run ended, ok or failed, does not count. Threads that were full work again without any cleanup.

(2) **Replaced cards hold no slot either.** The waiting cards a new `run_request` replaces (V0.run-card-replaces) do not count against it, so a thread with 12 waiting cards can still ask without `alongside`.

(3) **The newest 20 ended cards stay.** Ended cards stand at their place in the conversation with their result and Run again. When a new Run card is posted and more than 20 ended cards stand, the oldest beyond 20 go. Their press and result stay in the thread's log as `action` lines, with the output.

(4) **An id is never taken again.** A new card's number is one above the highest in use on the thread (`run-<n>`, or `<id>-<n>` when the agent's id is taken), never the gap a dropped or replaced card left, since a card stands at the first place its id was asked in the log (V0.run-cards-stay-put).

(5) **The refusal names a way out.** When 12 open actions stand, `run_request` says to ask without `alongside: true`, so the new card replaces the waiting ones, or to remove one with `offer_action {on, id, remove: true}`.

(6) **Never interrupt the owner.** Nothing appears or moves while the owner types: an old card that goes is far back in the conversation, and its log line stays where it was.
