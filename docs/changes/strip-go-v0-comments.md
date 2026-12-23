# V0.strip-go-v0-comments: strip V0 history tags and changelog prose from Go comments

No rule change.

Why: Go doc and inline comments across the codebase had accumulated over six thousand `V0.*` change-log citations and changelog-style history notes ("before V0.x", "since V0.y"), making code comments read like commit history instead of describing current behaviour.

1. **Mechanical AST-guided comment pass:** stripped `V0.*` citations and `SPEC 0.5` change-log prefixes from Go comments across all packages (production and test files) using `go/parser` and `go/format`, leaving every non-comment token (including string literals, deprecation notices, and store/migration messages) untouched.
2. **Prose cleanup:** rewrote remaining changelog-style comments referencing earlier `V0.*` behaviour into concise present-tense descriptions of today's behaviour, preserving relevant `SPEC` section IDs and `decision` references.
