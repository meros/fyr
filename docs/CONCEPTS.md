# Fyr in concepts

Read this first. It names the few ideas Fyr runs on, as built, and points to the section of [`SPEC.md`](SPEC.md) that states each rule. Where this page and the spec differ, the spec is the rule; where the spec and the code differ, say so in an issue.

Fyr is a general tool for one person who runs many coding agents. It knows threads, turns, asks, claims and deliveries. It does not need a forge: **git and GitHub are the default adapter** for code changes, the one built today, not the model. A thread in a folder with no remote, or on another forge, runs, asks, waits and settles the same way; it only has no pull requests to watch.

## The work

**Thread** (SPEC 3.4). One conversation with one agent session, in one folder, on one host. It is the unit the owner sees: one row in the inbox. A thread is *active*, *settled* or *archived*; any message from the owner brings a settled thread back.

**Turn** (SPEC 3.3, 5.14). One run of the agent, started by the owner's message, a notice from Fyr that wakes the agent, or a pressed action. A turn ends when the agent stops; the thread then waits for whatever its claims say.

**Agent and provider** (SPEC 3.16, decision 0035). The agent is a CLI Fyr drives behind one adapter seam (`internal/cli`): Claude Code (`claude`), Antigravity (`agy`) and pi (`pi`) today. A *provider* is one adapter with its login or key, endpoint and models. A thread can be handed over to another provider or host.

**Project** (SPEC 3.15). A name, a colour and one folder on a host, with defaults, priority, quiet hours and two policies: how a delivery acts (*Agent says done*: settle by itself, or ask the owner) and which tool calls are allowed without asking. A project keeps a **playbook**: the stages a merged change reaches, how a change is verified, promoted and rolled back, where issues go, how the app runs, and the lessons the owner took (V0.project-playbook). Projects on several hosts can be linked into one.

**Goal** (SPEC 3.19). Work spread over several threads, followed and finished as one. A goal has points; a point is done by a fact (a change Fyr saw land) or by the owner's tick. Per goal the owner can switch on rules that let Fyr settle, restart or hold pushes for its threads. Only the owner finishes a goal.

**Change** (SPEC 3.13, 3.14). One code change a thread makes or tracks: a git branch and, with GitHub, its pull request, checks, review and deploys. A change moves through `working`, `review`, `landed` and `live`, or ends `abandoned` or `reverted`. Fyr observes the facts itself (git, `gh`, GitHub Deployments, the project's probes), so agents do not report CI. Everything a forge does (merge asks, the merge train, auto-merge) sits on the change; work that is not code (a command, a deploy that is not a merge) is a Run card, never a change.

## The owner and the agent

**Ask** (SPEC 5.6, 5.10, 5.12). Anything the agent needs the owner for goes on a card that waits beside what the owner is doing and never interrupts (CLAUDE.md, SPEC 13.1 U26): a *question* (`ask`, or the CLI's own question tool), a *tool approval*, a *Run card* (`run_request`: an exact command, run on the host on the owner's press), a *merge ask* (`change_request`: shown once CI is green on the head the owner will merge). The answer comes back to the agent as a message. Asks are asynchronous: the agent goes on with what does not depend on the answer.

**Claim** (SPEC 6.2a, V0.thread-claims). What a thread waits on, listed by the host as claims, each with a side. A **yours** claim is the owner's move: a question, an approval, a failure, a silent run, a change ready to merge, a Run card, an offer to settle. A **moving** claim is work that goes on without the owner: a live run, a quota wait, a heavy job queued for room, a background task, CI on an open PR, an armed watch. A thread with no claim left is finished when its agent reported a delivery, and stopped when it did not.

**Hold** (SPEC 3.20, V0.hold-and-stopped). A pause as a fact and not as words in a message: who holds the thread and why. It is a moving claim, so the thread waits in Moving without you, nothing settles it but the owner's own press, and Resume lets it go on.

**Attention and sections** (SPEC 6, V0.your-move, V0.ux-inbox-vocabulary-queue). The host turns a thread's claims and the owner's view of it into one state and one section, the same on every front. The inbox has six sections, in this order: **Your move** (grouped *Answer*, *Approve*, *Unblock*, *Settle*), **Stopped** (it ended and its agent did not say what it delivered), **Finished** (its agent reported a delivery; unread first), **Moving without you**, **Snoozed** and **Settled**. Pinned rows sit above them, and while a workspace is open, **Workspaces** stands after Your move: a fixed row each that unfolds to its other threads (V0.workspace-section). Clients never compute status; they draw what the host sent.

**Rule and watch** (SPEC 7). A Rule is `when <condition> then <action>`, armed by someone: the agent (`watch`: CI passes, a change reaches a stage, a time, a quota reset), the owner (snooze), or Fyr itself (the deploy watch). Notices (CI failed, a review, a merge) reach the agent through its feed (SPEC 5.14), not as Rules.

**Delivery and settle** (SPEC 7.6, decision 0052, V0.delivered). A thread is done when its purpose is delivered, wherever the work landed: *merged*, *pushed*, *ran*, *wrote*, *handoff*, *sent*, *answered* or *cancelled*. The agent says what and where with `settle_request {why, kind, ref?}`, or with `settle: true` on a merge ask, a handoff chip or a Run card. Fyr checks what it can (a landed change, a Run card's exit, a pushed commit, a written file) and refuses a claim the facts contradict. Then one policy acts: on a project set to settle, Fyr settles the thread once nothing waits for the owner and nothing runs (an answer once the owner has read it); on a project that asks, the owner sees a Settle chip. A merged PR is one kind of delivery, not the definition of done. Open-ended or paused work has no delivery and waits for the owner.

## Where it runs

**Host and front** (SPEC 3.17, decision 0016). `fyrd` runs as a *host* (it runs threads and keeps their records), a *front* (it serves the web app, follows the hosts it is paired with and sends pushes), or both. Installs trust keys, not networks (decision 0026, 0030). Every front shows every host's threads in one list; desktop and phone are the same app and stay in step.

**Job and resources** (SPEC 8). Heavy commands (builds, test suites) are admitted by the CPU and memory they need, and a memory guard freezes runaway work before the kernel kills it. An agent just runs the command; the queue is a moving claim on its thread.

## What is not built

SPEC sections marked **Post-v1** describe the design the spec started from: entities with residence and epochs, Refs, Links and Documents (SPEC 1, 3.2, 3.7, 3.9), the design-era attention precedence (6.2), modules as plugins (12), coordinators (3.6, 12.7) and the workflow module (14). They are kept because tests and decisions cite them; read them as direction, not as the system.
