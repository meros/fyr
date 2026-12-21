# V0.invariant-registry: each invariant is declared once, as data

→ V0.thread-invariants, V0.load-invariants.

No rule change.

**Why.** An invariant's id, its sentence and its place in the Settings list sat in three hand-kept tables per scope (an id constant, a text map, an order slice), and a sentence repeated its threshold as a literal ("more than 5 minutes" beside `InvStartingStuck = 5 * time.Minute`), so the two could drift. The tick checked every engine invariant in one function of about 285 lines.

(1) **One slice per scope.** `core.CoreThreadInvariants` (pure thread invariants), `engineThreadInvariants` (runtime thread invariants) and `loadInvariants` (the load guard) each hold one entry per invariant: its id, its sentence and its checks. The order of the slice is the display order; the text and order lookups (`invText`, `invKind`, `threadInvOrder`, `invOrder`) are built from them. Ids are the same strings, so logs, cards, the kv records and the invariant.fix command are unchanged.

(2) **Sentences take their thresholds from the constants** (`invSpan`: "30 seconds", "5 minutes", "an hour"). Every sentence is byte for byte what it was: `TestInvariantRegistryGolden` holds each invariant's kind, id, sentence and order, and was added before the change.

(3) **One small check per invariant.** `CheckThread` runs each entry's state check and `CheckTransition` each entry's transition check (the void merge ask closed as a gate reports under thread-decision-invalid, as before). The tick builds one snapshot of the threads and the agent processes (`tickItem`, `tickPass`) and runs each engine entry's tick check on it, in registry order. The checks, their dedup keys, grace timers and evidence are the same; only the order in which one thread's violations are found within one pass follows the registry now. The load guard's checks (`invEvent`, `invTick`) are untouched: only its table moved into the registry.
