# V0.change-view: what a thread's DTO derives for a change lives in api.ChangeView, not in the stored record

→ Amends V0.97, V0.101, V0.fresh-ci and #35 only in where the fields live; the JSON every client reads is byte-identical.

Why: `core.Change` was both the stored record and the wire DTO. `Ready`, `Need`, `CIStale` and `Threads` were set only when the engine built a thread's DTO or `change_list`, never stored, yet every reducer and invariant could read them, and they held whatever an old DTO build left there. A reducer that read one would read a stale value without any test noticing.

1. **`api.ChangeView`** is a change as a thread shows it: the stored `core.Change` and the four derived fields. `api.Thread.Changes` is a list of them. The engine fills them where it built them before (`engine/dto.go`: Ready, Need, CIStale; `engine/records.go`: Threads on each host record). `Sensitive` stays on the record: it is stored (the reason an agent gave) and the DTO overwrites it with `SensitiveWhy`.
2. **The same bytes.** `ChangeView.MarshalJSON` writes the record's keys and puts `ready` and `need` after `after`, `ciStale` after `trainFresh` and `threads` after `observed`, where they were as fields of `core.Change`. `internal/api/testdata/change-view.json` was written by the old `core.Change` with every field filled and at its zero value; `TestChangeViewWire` checks that a ChangeView writes exactly it and reads it back. A new key in `core.Change` keeps its place by itself (the order is read from the type).
3. **`core.ShownChanges`** returns the records without threads; the engine adds who references each. `Engine.Shown` returns the views beside the thread, so `change_list {id}` on a host record still shows its threads, in the same JSON.
