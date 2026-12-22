# V0.read-shims-migrated: the last old shapes the readers took are written into today's shape once

→ amends V0.46 (decision 0014 addendum: quiet hours stored as one object), V0.128 (the old View-tab mark) and V0.decline-reason (the old decline text). Cited in SPEC V0.46, V0.128 and the `thread.send` row.

**Why.** Three readers kept a branch for a shape that older builds stored: `QuietHours.UnmarshalJSON` read one window stored as an object, the conversation readers (`core.OldViewTyped`, `turns.speaker`, the web `fold.ts`) dropped the mark `from: "view-typed"`, and the agent feed skipped the text "The user declined it.". Every store at schema 5 can still hold these shapes: the event log is never pruned, and no migration up to 5 rewrote quiet hours or events. So each one becomes a store migration, and the readers lose their branch.

1. **Store migration 7** (`internal/store/migrate.go`):
   - a project's or group's `quiet` stored as one object becomes a list of that window;
   - a `user` event with `from: "view-typed"` loses `from`;
   - an `effect.result` event that is declined and whose text is exactly "The user declined it." loses `text`, so it reads as a plain decline.
2. **Gone:** `QuietHours.UnmarshalJSON` (`quiet` given as one object is now refused like any other bad value), `core.OldViewTyped` and the send that rewrote it, `declineLegacy`, and the web client's single-object quiet type and `view-typed` check. The client's wire check no longer needs an exception for quiet hours.

What the owner sees while typing: nothing.
