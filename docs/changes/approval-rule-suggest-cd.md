# V0.approval-rule-suggest-cd: a command after one cd into the thread's folder or its worktrees keeps its shape

→ amends V0.approval-rule-suggest (1).

The approvals that motivated V0.approval-rule-suggest were nearly all of the form `cd <repo>/.claude/worktrees/<branch> && <script> review '<json>'`: an agent working in a worktree moves there before it runs the command. Under V0.approval-rule-suggest (1) the `&&` meant no shape, so the offer never came for them.

1. **One leading cd.** Before a command is shaped, one leading `cd <path> &&` (or `cd <path>;`) is taken off when `<path>` is a plain path (no quote, `$`, `~`, glob or `..` segment), absolute or relative to the thread's folder, that is inside the thread's folder or a worktree of the thread's changes (`approval.Context.ShapeRoots`). What follows must be one simple command, as before. Any other `cd`, a `cd` with nothing after it, `||`, or a second command after the first still means no shape, and `cd` itself is never a shape's program.
2. **The line says so.** The rule line now reads ``Allow `<words>` with any further arguments when it runs alone, optionally after one `cd` into the thread's folder or one of its worktrees (nothing else chained, piped or redirected), only inside the sandbox.`` (or `also outside the sandbox`). A shape already added or dismissed stays closed.
