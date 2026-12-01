# V0.pr-state-type: a PR's state is a type, and the text clippers are one set

→ V0.72, #36. *Amends nothing a person sees; the JSON is the same.*

A PR's state was a bare string, compared against `"OPEN"`, `"MERGED"` and `"CLOSED"` in some fifty places across core, engine, agent and github, while the other states of the model (State, Section, Phase, Side) are types. A typo in one of those literals compiled. The text helpers had drifted the same way: three files each kept their own copy of a clip or a truncation.

(1) **`core.PRState`.** `PR.State` (and the PR detail's `State`) is `PRState`, with `PROpen`, `PRMerged`, `PRClosed` and `PRMissing` (V0.72). `PR.Open()`, `Merged()` and `Closed()` read it and are false on a nil PR, so `c.PR != nil && c.PR.State == "OPEN"` is `c.PR.Open()`. A check for "not open" keeps its nil check, since a nil PR is not a non-open PR. The JSON value is the same string. An issue's state (OPEN, CLOSED) is a separate thing and stays a string.

(2) **One set of clippers in `core/text.go`**, one function per meaning: `TruncHead`/`TruncTail` (a byte budget with "…" counted in it), `ClipBytes` (a byte budget with no mark, the former `truncateUTF8` of the approval prompt; `TruncHead` is built on it), `ClipRunes` (n characters, no mark; `cli.Clip` calls it), and `TruncHeadRunes`/`TruncTailRunes` (n characters plus "…", the former `clipStart`/`clipEnd` of search and the tail of `cli.ErrText`). `clipConversation` (head and tail with a gap), the playbook's `clip` (which rejects, never cuts) and `ago` (the only Go copy) stay where they are.

(3) **One fix that comes with it.** A run request's `why` on a moment was cut at a byte (`s[:maxWhy-1] + "…"`), which could split a character. It is `TruncHead(s, maxWhy)` now: at most `maxWhy` bytes, never inside a character.
