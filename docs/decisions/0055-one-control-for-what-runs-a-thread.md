# 0055 One control for what runs a thread: provider, model, effort and host in one sheet, and Fyr picks how the conversation moves

Date: 2026-12-29 · Status: **accepted** (the owner chose option A of #501); built (V0.runs-on-sheet) · Amends 0013 (the dialog's words and where it opens), 0039 (its dialog) · Builds on 0015 (provider + model + effort), 0046 (provider policy) · Spec: 5.3, 13.3

## Context

Three controls changed what runs a thread, and the owner had to know the difference:

1. The model and effort pickers in the thread's Details (`thread.setModel`): in place, no dialog.
2. **Hand over…** (`thread.handover`, `front.threadHandover`): another provider or host, in a dialog that named the internal ladder of decision 0013 ("Full history", "The new agent reads the old conversation", "The current agent writes a handover first"). It was greyed out while a run was live.
3. A new thread.

The ladder is a mechanism. The owner's question is whether the agent will still know what was done.

## Decision

**One sheet, "What runs this thread".** It holds the host (with several), the provider and model as one choice, and the effort. It opens on what the thread runs on now, from the Agent row in Details and from the thread menu ("Change model or provider…"). It replaces the pickers in Details and the Hand over dialog, on the desktop and the phone.

**Fyr picks how the conversation moves, and says the consequence in one line.** The owner never chooses or reads a rung.

| What moves | The line |
|---|---|
| Model or effort, same provider | Keeps the conversation. The next message uses it. |
| Provider or host, session resumed | Keeps the conversation. |
| Provider or host, new session | The new agent starts by reading the conversation so far. |
| The current agent has to write it down | The current agent writes a summary, and the new agent starts from it. |

The third line does not say "summary": the new agent gets the conversation itself, without tool output.

**The questions #501 left open.**

| Question | Answer | Why |
|---|---|---|
| Is a change on the same provider silent? | It applies when the owner presses Change, without a divider. | One button for every change; the agent's process is changed once for a model and an effort together. No divider, because the session goes on. |
| What while a run is live or a question is open? | The model and effort can change. The sheet opens and says in words why the provider or host has to wait ("To change provider, wait for the run to end."), from the host's own reason. | A disabled menu entry hid both the reason and what was still possible. |
| "After this run" as a queued command? | Not built. | It needs its own record, a way to see and cancel it, and rules for a run that ends in a question, a failure or a quota stop. The sheet can be left open: the button turns on when the run ends. |
| What does the conversation show? | The divider of 0013 stays, and says the consequence ("Kept the conversation"). The host's note on why it did not move whole is behind Details. | The note is machine text (a path, an error). |

**The commands do not change.** The client picks `thread.setModel`, `thread.handover`, `threads.handover` or `front.threadHandover` from what the pick changes, so an older host works as before.

**One list of choices.** `runsOnChoices` (`web/src/features/thread/runs-on.ts`) is the one place that lists what a thread can run on. Linked providers (#499) can make it one entry per account there.

## Consequences

- The thread's own provider is in the list also when the project's policy no longer allows it, because the thread runs there; every other choice follows the policy, and a strict project that allows nothing offers nothing (0046).
- A model change takes a press on the button after the pick; before, the pick alone applied it.
- A quota wait's "Hand over…" and "Hand over all N…" open the same sheet on the first other provider that can run.
