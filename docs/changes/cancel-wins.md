# V0.cancel-wins: a question or approval the CLI withdraws never leaves its card open

→ 5.6 (Withdrawn).

**Situation.** The owner presses Stop just as the agent asks for a permission or asks a question. The CLI sends the request and its cancel right after each other. The card could open after the cancel and stay open, with nobody left to withdraw it: the thread asked for an answer no agent waited for, and its process never counted as idle.

**Cause.** The reader starts each request on a goroutine of its own and handles a cancel inline. A cancel that came before the request was registered found nothing. One that came between the registration and the card's opening closed a card that was not there yet, and then the card opened. The end of the process could slip into that second gap too.

**Rule.**

1. The reader notes a permission request before its goroutine starts (`Handlers.Requested`), so a cancel always finds it. The note goes away with the permission call, so none pile up. agy and pi, which withdraw their open requests when the process exits, note them too.
2. A withdrawn request opens no card, also when the cancel comes between the approval judge's answer and the card.
3. After the card opened, Fyr looks once more: a cancel or the end of the process that came while it opened closes it again. A process that lives on over a restart of fyrd keeps its card for the next fyrd.
4. The card of a process kept over a restart is found from the cancel alone, also when the runner did not ask its request again.

*Tests:* `internal/agent` `TestCancelWins*`, `TestExitWhileCardOpens`; `internal/cli/claudecli/streamjson` `TestRequestIsNotedBeforeItsCancel`; `internal/cli/agycli`, `internal/cli/picli` `TestPermissionIsNotedFirst`.
