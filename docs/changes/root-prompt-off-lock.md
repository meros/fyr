# V0.root-prompt-off-lock: a thread's root-prompt answer is read outside the engine lock, and every dependency hook is checked for it

→ V0.149 (4), V0.147, V0.182. *Amends V0.149 (4): the thread's `rootPrompt` is the last value read, refreshed on the engine's Tick.*

The engine's rule (V0.147) is that under `e.mu` it calls no other package's locking method and no callback field. Building a thread's DTO broke it: `build` ran under `e.mu` and, for a thread with a root run request, called `rootPrompt`, which (at most every 30 s) took the press lock, read every `/proc/*/cmdline` and looked for pkexec, or called the `RootPrompt` hook. The V0.182 test that guards the rule did not see it, because it checked only some dependency groups.

(1) **Read outside, show the last read.** `rootPrompt` keeps what it read in an atomic value; `build` only loads that value. The `run_request` tool reads it before it applies a root request, so the new card's DTO already has it, and `Tick` reads it again (outside `e.mu`) while any thread has a root request, sending the threads that show it when the answer changed. `rootPromptFrom` stays the pure decision.

(2) **Every hook is guarded.** The V0.182 guard now wraps `QuietDeps` and the hooks set on the engine itself (`SubagentLive`, `FolderEnv`, `RunProbe`, `RootPrompt`, `FetchIcon`), and a full run still fails when no guarded test reaches one of them. `TestRootPromptOnTheThread` is guarded and fails with the old path.

(3) **The stall's lock is the engine's.** The lock that guards the newest stall (V0.147) was one package-level lock for every engine's `stall`; it is a field of the engine now.
