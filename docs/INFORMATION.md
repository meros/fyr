# What the owner sees: the rules for information

Every change that adds or alters something the owner reads (a row, a card, a header, a push, a settings line, a tool's words) follows this page. It comes from looking at the real screens with real data, desktop and phone, and asking in each situation what the owner needs to know. The rules of layout and colour are in [`SPEC.md`](SPEC.md) 13; this page is about which facts stand where.

## The principles

1. **One question per screen, and its answer first.** Name the situation and the owner's question before you add a fact. A fact that does not help that question goes one press away.
2. **Whose move, on what, and what is left.** Every line about a thread says one of these. The row, the header, the push and the round say it in the same words, from the same source on the host.
3. **No machine text as status.** Never a command, a path, an id, a commit hash, a record's code (`effect`, `deploy:prod ok`) or a raw date where the owner reads what goes on. Say what it means. The exact text stays one press away, and on a card that asks the owner to run or allow it, in sight.
4. **A count never stands alone.** "1 choice" and "4 questions" name the thing beside them. If there is room for one only, the most urgent one is named.
5. **A wait says what it waits for, and why** when the agent said why: "Waiting for PR #12 to reach prod", "Wakes 10:30: check the soak test".
6. **Red is for what is wrong now and the owner can act on.** Trouble that is over leaves by itself; its record stays in Settings. A host that sleeps is a neutral fact, by name.
7. **Finished things shrink to a line.** A run command, a helper, an answered question: its result in one line, the rest behind a press.
8. **One fact, once per screen.** Before you add a chip, look for the same fact in the title, the state word and the line beside it.
9. **The end of a turn is not the end of the work.** "Worked 5 min" is about the turn. Done, still coming and your move are about the thread, and come from its claims.
10. **Fold by default, hide nothing.** What an agent did is folded into a line that says what is inside, and one press opens all of it. No text is dropped, and an agent is told what folds (`promptReport`), so that what matters is in the message the owner sees.
11. **Not loaded is not empty.** Say that it loads, or that it cannot be read. "No messages yet" is a claim about the thread.
12. **The question before its background.** The end of a line is cut on a phone, and the start is what the owner reads.
13. **Say how far, not only done or not.** Work of days must show before it is finished: "5 of 7 changes landed". Work that ended is never called not started; say what is missing.
14. **Real data, before and after.** A screen is judged with long titles, twelve threads, a failed command and a day away, not with the three tidy rows of a fixture. Real data stays on the host: rebuild the case with made-up names for a test, a shot or a pull request.

## The situations

| Situation | The owner's question | At once | One press away |
| --- | --- | --- | --- |
| A push on the phone | Do I have to do something? | The thread, the move, the question or what the merge changes, a high risk | The card |
| Triage the inbox | What needs me, and in what order? | The move and its subject on each row; the question sentence first | The background, the options, the PR |
| Decide a question | What do I choose? | The question, the options, the suggested one | The background in full, the conversation |
| Approve a merge | Is this safe to let in? | What changes for the owner, risk and why, CI on this head, before and after | The diff, all that ran, the commit |
| Approve a command | What will it do? | Why, the exact command, where it runs | Earlier output |
| Is it moving? | On what, and does it need me later? | What the agent says it does, or what it waits for | Each command, each helper |
| Is it done? | What was delivered, what is left? | The delivery and where it landed, or that it stopped without one | The run |
| Back after hours | What changed? | What the agent last said, what landed, what is still coming | The messages before it, the run |
| How far is the goal? | What is done, what holds the rest, and is it my turn? | Points done, what waits for the owner, the lead's last words; per open point how much landed and what happens or is missing | The threads behind a point, finished points, settled threads, the rules |
| Change what runs a thread | Will the agent still know what we did, and when does it change? | What runs it now, what the press changes, what happens to the conversation, why a change has to wait | Why the conversation could not move whole |
| A look at the status page | Does anything need me, and how is today going? | The next decision or "Nothing needs you", a host that is down, today's tokens, merges and open changes | The chart, tokens per hour, versions; hosts and quotas further down |
| Something is wrong | Is it wrong now, and what can I do? | What fails, on which host, the one action | The log, the time, past trouble |

## What models say

Everything a model says or does has one of four levels. A new kind of message or tool gets its level here, in the change that adds it.

| Level | What | Where |
| --- | --- | --- |
| **Now** | A question, an approval, a merge, a command to run, an offer to settle, a failure only the owner can clear | Your move, a card, a push |
| **Headline** | The last message of a run (a lead's also on its goal's page, marked as its words), what was delivered, a preview or a link the owner asked for | Full size in the conversation; its first line on a finished row |
| **One press** | Messages during a run, tool calls, helpers, messages between threads, commands and their results | One line that says what is inside |
| **Background** | Fyr's notices to an agent, retries, queue places, freezes that thaw, a run that found nothing new | Details and the event log; never a push, never an unread mark |

While a run is live, its newest message shows, because the owner who has the thread open is watching it.

An agent's part: the last message of a run stands on its own, a question comes first in its card, a command has a description in plain words, and a merge ask says what changes for the owner.

## Checking a change

- Name the situation from the table that the change is for, in its note in [`changes/`](changes/README.md). A new situation is a new row.
- Look at it on the desktop and the phone with a long title, many rows and a failed case.
- Read each new line aloud as the owner's answer. If it needs a word from the code to be understood, it breaks rule 3.
- What a test can hold, a test holds: `TestWatchedConditionsReadAsWords`, `TestCommandWordsNeverShowsShell`, `TestQuestionFirst`, `web/test/information.test.ts`.
