# V0.try-starts-in-copy: a stack's Try command starts in the combined copy of the first project, so a relative command builds the changed code

→ amends V0.workspace-stacks-try-ship (SPEC 3.19) and V0.stack-explains-itself (SPEC 13.6b).

**Situation (`docs/INFORMATION.md`):** *Approve a command* ("What will it do?"), and after it the owner who reads that a workspace is live. Try made a combined copy of the first project and then started the command in its normal folder. `./scripts/try.sh` built the old code, exited 0, and the workspace was marked live with the new heads: a build that was never made.

1. **Try starts in the first project's combined copy** when it has one, else in its normal folder. That is the folder its `FYR_WS_DIR_…` names. The owner's button and the agent's Run card take it from the same plan, and the card shows it.
2. **A Try command allowed before is allowed again.** The permission is for what the command does, and the same text now runs in another place. A store migration takes `tryAllowed` back once; the workspace then shows `Allow try command in Settings`, as for a new command. The Rollback permission stays. A Run card that was already open keeps the folder it shows.
3. **Rollback starts in the normal folder**, as before: the copy goes when the workspace finishes, and may be gone when the owner rolls back.
4. **The words follow**, on desktop and phone from the same functions: the help says that Try runs in the copy, and Rollback in the normal folder. The samples are `./scripts/try.sh` and `./scripts/rollback.sh`, without the `cd`.
