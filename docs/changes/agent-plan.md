# V0.agent-plan: the agent's own list of steps shows on the thread, whatever CLI keeps it

→ decision 0045 (V0.typed-events-define), V0.16 (the agents strip), V0.no-interrupt.

Some agent CLIs keep a list of steps while they work and update it as they go: claude's to-do list (its `TodoWrite` tool), an ACP agent's plan (`session/update` with `sessionUpdate: "plan"`). Fyr hid the to-do call as plumbing and read nothing of an ACP plan, so the owner saw only the last tool call, not where the agent stood in its work.

(1) **One event for every CLI.** `cli.Plan` is the main agent's whole list now: steps with a text and a status, `pending`, `active` or `done` (`cli.StepStatusOf` reads a CLI's own words: `in_progress` is active, `completed` is done). An adapter translates its protocol into it, as with every other event: claudecli from a main-agent `TodoWrite` call (the active step reads in its `activeForm`, "Running the tests"), agycli from an ACP plan update. A subagent's to-do list is its own and is not the thread's. A new CLI with a step list only adds its translation.

(2) **On the thread.** The engine observes it as `agent.plan`; the thread keeps `plan`, the whole list replacing the one before, at most 50 steps of at most 200 bytes. An empty list clears it, and so does settling the thread. It counts as the run's progress (V0.no-progress).

(3) **The plan strip.** Under the thread header, above the agents strip, one line: "Step 3 of 5 · Running the map tests" and a small bar of the steps done; a press opens the list with each step's state. It shows while a step is left, and while the run goes after the last one is done. Desktop and phone share the component (`plan-strip.tsx`); the phone's line and rows are 44 px for the finger. As the agents strip, it hides on the phone while a card is open.

(4) **Never interrupt.** The strip appears and changes by itself, beside what the owner does: it takes no focus, opens only on the owner's press, and changes nothing in the composer.
