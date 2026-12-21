# V0.host-commands-declared: each owner host command is declared once, with typed args

→ amends V0.core-hostkinds. No rule change.

**The problem.** One owner host command (a command that changes the host's own setup and whose reply waits for its run) was spread over five to seven places that had to be kept in step by hand: a `Kind…` constant in core, a `RegisterKind` whose reduce only checked the args and packed them back into an `Effect{Request: {Args: map}}`, an `EffectKind` constant, a case in the engine's `awaited` switch that read the map again with type assertions (some unchecked, safe only because the reduce had built that map), and sometimes an `if in.Kind == …` special case in `submit`.

**What changes in the code.**

1. **`internal/engine/hostcmd.go`**: `hostCommand[A](name, parse, run)` declares a host command once. `parse` reads the command's args into a typed `A` and checks them; `run` does the work with that `A`. It registers the core kind (owner only, on the host record, `Await`), and `await` runs the declared command with the args the reduce parsed, in place of an effect. The families are in `hostcmd_setup.go` (providers, Restart now, Update now, setup fixes), `hostcmd_hosts.go` (host order, host marks, project groups and their providers), `hostcmd_work.go` (heavy queue, slot order, learned classes and commands, undeclared work, service patterns, rerun classes) and `hostcmd_host.go` (leftovers, invariants, auto-deploy, freeze all, system agents).
2. **`internal/core/hostkinds`** only names the host commands and holds the host mark rules. Core no longer holds any of these kinds, their reduces or their 24 effect kinds. The thread's message cancel and the auto-merge setting are the two `Await` kinds left in `awaited`.
3. **`internal/engine/prepare.go`**: `submit`'s per-kind special cases are a table of prepares: one entry per kind that checks what only the host can know (a project, a profile, an attachment), fills in args (a quota wake), or runs a thread first (the host's and a project's setup run, a playbook run, threads.handover). `thread.create`'s new-thread path stays in `submit`.
4. The access-class test (`TestEveryOwnerKindHasAClass`) moves from `core/hostkinds` to `internal/engine`, which is the package that sees every kind.

**What does not change.** The kind names, the JSON args and replies, the status codes, the error messages and the receipts (a 409 or a 5xx keeps none) are the same. These effects were only ever run while the command waited and were never stored, so no stored record changes. `TestHostCommandsGolden` (`internal/engine/testdata/hostcmd.golden`) pins every command's status, reply and host calls for good and bad args; it was written from the code before this change.
