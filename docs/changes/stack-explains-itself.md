# V0.stack-explains-itself: `Save as stack` and the Stacks settings say what a stack is for, whether one is needed, and what its command gets

→ amends V0.workspace-stacks-ui (SPEC 13.6b).

**Situation (`docs/INFORMATION.md`):** *Approve a command* ("What will it do?"), and before it the owner who meets a stack for the first time and asks: what is this, and do I need it? The screens named things ("environment slugs", `FYR_WS_DIR_…`, a Rust sample) and explained none, and every project carried a variable that only a command uses.

1. **What it is for comes first.** `Save as stack`, the Stacks card, `New stack` and the editor open with the same words: a stack saves a list of projects for other workspaces, and a workspace works without one.
2. **The folder names are folded** (`StackNames`, one component for both screens and both fronts), below the command fields, with one line on what they are. The fold opens by itself when a Try or Rollback command is typed, as the owner presses otherwise, and always while a name is invalid or used twice. It stands below the commands, so its opening moves nothing the owner types in (U26), and it stays open while they type in a name.
3. **Each variable says which folder it is:** the combined copy of the project, or its normal folder when nothing changed there. The other variables have a line too.
4. **Beside a command:** what it does, that it runs in the normal folder of the first project (by name), and that it needs permission. The sample was `./scripts/try.sh`, which runs the script of the normal checkout and not the changed one. It now goes to the first project's combined copy first: `cd "$FYR_WS_DIR_ACME_WM" && ./scripts/try.sh`.
5. The name field has the full width of the phone, so a long name is not cut. In the editor a changed name has its own `Save names` beside it.

What Try, Rollback and the variables do is unchanged.

*Amended by V0.try-starts-in-copy: Try starts in the combined copy, so the samples need no `cd`.*
