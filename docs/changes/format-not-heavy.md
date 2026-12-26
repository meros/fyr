# V0.format-not-heavy: a formatter and a shell's syntax check never wait in the heavy-job queue

→ Amends V0.admission-blips (4) (the trivial list) and V0.heavy-nix-and-pre-push (2) (local scripts). No rule change.

**Why.** Fyr had learned `cargo fmt` as a heavy class, because it was the last command of a line whose other part was the work. On one host its runs waited in the queue 96 times in 5.5 days, 156 min in all, for a command that takes about a second. And `bash -n dev/gate.sh`, which reads a script and runs none of it, counted as running the script: an edit that ended with it waited 4 min.

1. **Formatters are trivial.** `cargo fmt` (with a toolchain too), `rustfmt` and `gofmt` join the trivial list: never learned, never the class of a line, and a class learned before is dropped when fyrd starts.
2. **`-n` runs nothing.** A shell called with `-n`, alone or among other short flags, does not run its script, so the script's body is not read for heavy work. A long option is not a bundle of short flags: `bash --norc gate.sh` runs the script and now counts.

*Tests:* `internal/heavy/format_test.go`.

*Amended by V0.shell-words-not-heavy: the shell's own words (`break`, `exit`) are trivial too.*
