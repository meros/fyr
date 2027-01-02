# V0.lead-hands-over: a workspace's lead hands the work to threads instead of doing it itself

→ amends SPEC 3.19, 5.12 and 5.14, V0.workspace-core and V0.thread-focus.

A lead's instruction said what the workspace is, and nothing about who does the work. So a lead fixed things itself: it was busy when the owner wrote to it, its context grew long, and its own PRs stood among the ones it coordinated.

1. **The role.** A lead plans, starts a thread with a full brief for each piece of work (a small fix too), follows the threads, clears what blocks them and reports. It does not change code, run long tests or builds, or open PRs. Reading, short checks, questions, Run cards, its notes and what the owner explicitly asks it to do itself stay its own. A change it already has open is finished as it is. The same words are in the lead's prompt and in each notice that makes a thread the lead later.
2. **From the start, not only when there are other threads.** A lead alone is where the habit begins: if the rule waited for a second thread, nothing would tell it to start one, and it would do the whole list itself. The exception is in the role: a workspace that is one piece of work with no other thread is done in the lead, because a second thread would only repeat the context. Only the agent can judge that, so Fyr does not nudge a lead that is alone.
3. **A cheaper handover.** Briefs repeated who leads, what to report and when, and the folder. A member's prompt now names its lead and says to tell it when the work is delivered or something the lead can clear is in the way. `thread_new` says to leave that out of the brief, and without `cwd` or `project` it starts in the caller's folder and names it in the answer.
4. **The nudge.** When a lead with other threads gets a new piece of work of its own (`change_open`, or a push or PR Fyr saw), the answer of that tool call says once that this thread leads and how to hand the change over. Once per workspace, never to a worker, never to the owner, and nothing is blocked. A change that builds on one the lead already had (`after`, a group) is that work going on and says nothing. It takes the place of the `split` nudge for a lead, which said almost the same.
5. **A lead that stops leading** is told that it does its own work again. A replaced lead heard nothing before.

Removed: the lead's prompt no longer says that the owner sees the workspace as one row (not so since V0.workspace-section), and the words about points no longer tell a lead to go on working.

Tests: `TestLeadNudgeOnce`, `TestLeadNudgeOnlyTheLeadsNewWork`, `TestLeadRoleText` (internal/core), and the `thread_new` case without a folder (internal/engine).
