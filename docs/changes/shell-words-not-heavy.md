# V0.shell-words-not-heavy: `break`, `exit` and the shell's other own words are never a heavy job's name

→ Amends V0.format-not-heavy (1) (the trivial list). No rule change.

**Why.** A host had learned `break` and `exit $r` as heavy classes, because they were the last command of a line whose earlier part was the work. Every later line that ended so waited in the queue under that name, with a cost learned from someone else's build: seven calls were held as `break` in one day.

1. **The shell's own words are trivial:** `break`, `continue`, `exit`, `return`, `trap`, `shift`, `read`, `local`, `declare`, `typeset`, `readonly`, `eval` and `false`. They are never learned and never the class of a line, and a class learned before is dropped when fyrd starts.
2. **The line's work gives the name instead:** `make bench; r=$?; exit $r` is `make bench`.

*Tests:* `internal/heavy/shellwords_test.go`.
