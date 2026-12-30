# V0.quiet-leftover-memory: a quiet turn is disturbed by work that uses the CPU, not by memory left over

→ amends V0.quiet-turns (8). No rule change in SPEC.

**Situation.** A thread recorded a measurement in a quiet turn and was told that another thread "ran heavy work" the whole time, so it threw the recording away. The other thread's commands were in fact held as they should be. Its last test run had ended before the turn began, and Fyr's flag for heavy work that was not admitted stays while the thread still holds much of that memory.

**Rule.** For a flagged thread, the report looks at its CPU time between two looks: a core or more is a disturbance, less is not. Where the CPU time cannot be read, the flag counts as before, unless the work is frozen. Memory that runs short is a disturbance of its own, as before. A flag that is not work no longer hides other programs' load in the report either.

*Tests:* `internal/engine` `TestQuietTurnIgnoresLeftoverMemory`.
