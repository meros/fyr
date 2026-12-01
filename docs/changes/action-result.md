# V0.action-result: an Action's Apply returns events and effects, so an answer, a cancelled question and a kept message are events, and thread.send's asker step lives in its own Apply

→ SPEC 5 (the reducer), V0.ask-tool, V0.ask-cancel, V0.quota-account-out, V0.thread-issues.

No behaviour changes.

(1) **Apply returns a Result.** `Action.Apply` could return only effects, so three things that are not work were dressed up as effects: the owner's answer to an async question (`answered`), a question card closed without an answer (`cancelled`) and a message kept for the account's reset (`core.held`). The command's reduce in `register()` turned them back into events, as it did an answer to an agent's effect request (an `EffectRun` that was not the owner's own). Apply now returns `Result{Events, Effects}`. `thread.answer`, `thread.cancelAsk` and the send log their events themselves; the reduce puts its `command` event first and adds Apply's events and effects as they are. The three effect kinds and `Effect.Asked` are gone; they never left core. The other effect kinds are unchanged.

(2) **thread.send and thread.create own their asker step.** The reduce special-cased the two names to set the last asker and to link the issues the owner's message names. That step is now `noteAsker`, run by the send's own Apply after every successful send. Apply reads the sender from two arguments the command's reduce always sets, over anything the client sent: `core.sentBy` (the principal) and `core.actor` (the Input's actor). `TestSendArgsSenderIsNotTheClients` checks that an agent cannot pass for the owner through them.
