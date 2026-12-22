# V0.providers-one-form: a project stores its default provider only in its providers

→ amends decision 0046 (V0.provider-policy) and V0.model-choice: a project's top-level `profile`, `model` and `effort` are no longer stored beside `providers`. Cited in SPEC 3.15 (the project commands). A rule change: what a project stores.

**Why.** A project carried its default twice: `Profile`, `Model` and `Effort`, and the first Primary entry of `Providers`. `EffectiveProviders` fell back from one to the other, and `project.update` kept the two in step in both directions. They could drift: "None" on the simple row cleared the top-level profile while the second Primary entry still started new threads.

1. **Store migration 6** (`internal/store/migrate.go`). A project with a `profile` and no `providers` gets `providers: {primary: [{profile, model, effort}]}`. One with `providers` already held them as its first entry. Either way the three keys are dropped. A project with none of them stays as it is.
2. **`core.Project`** has no `Profile`, `Model` or `Effort`. `EffectiveProviders` is the project's `Providers`, or the zero policy without one. `ProviderPolicy.First` is the default of a new thread.
3. **The command.** A client that sends the top-level `profile`, `model` or `effort` to `project.update` edits the first Primary entry. Each arg sets that field, and an entry left without a profile is removed. With `providers` in the same call, `providers` wins.
4. **The wire.** `api.Project` still sends `profile`, `model` and `effort`, built from the first Primary entry, for any client that reads them at the top level (`internal/engine/project_wire_test.go`). The web client writes only `providers`: the simple Default provider row edits its first entry (`withFirstEntry`). It reads the top-level fields in one place only, `effectiveProviders`, for a host on an older release that sends no `providers`.

**Drift found.** "None" in the simple row with a second Primary entry left `profile: ""` on the wire while that entry started new threads. The wire now names it.

What the owner sees while typing: nothing; no field moves or loses its text.
