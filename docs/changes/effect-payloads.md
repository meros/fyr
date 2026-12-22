# V0.effect-payloads: an effect carries one payload per kind instead of thirty optional fields

→ decision 0020 (3), SPEC 5.10 (effects run by Fyr). No rule change.

`core.Effect` held about thirty optional fields for twenty kinds, so a reader could not tell which fields a send, a handover or a merge sets, and a reduce could set a field its kind's runner never reads.

1. **The payloads.** The fields every kind may carry stay on `Effect`: `id`, `kind`, `allow` (the owner's yes, to an answer's permission or to a run), `byOwner` and `press`. Everything else moves into a payload type: `SendFx` (send, the first message of thread.create, the message a cancelMessage names), `AnswerFx` (answer, cancel), `ModelFx` (setModel, a handover's target model), `HandoverFx`, `RunFx` (effect, autoMerge.set), `MergeFx` (a merge's settle and then snapshot), `ScriptFx`, `ThreadFx`, `GitFx`, `MergeTextFx` and `TitleFx`. `core.EffectPayloads` names the payloads each kind takes. Core's tests check every effect a reduce returns against it.
2. **The bytes stay.** The payloads are embedded without a json tag, so encoding/json flattens their fields into the effect's object. The embedding order keeps every kind's keys in the order they were stored in. No two payloads share a key, because encoding/json would drop a shared key from both. That is why `allow` stays on `Effect` and a cancel reads `AnswerFx` and `SendFx`. Durable effects in the store (`store.OpenEffects`) and the effect.result Inputs in the log read and write the same JSON as before. `internal/core/testdata/effects.golden`, written by the code before this change, holds one effect of every kind and three results. The test checks that the new types build those bytes and that each one survives a decode and an encode unchanged.
3. **Reading.** The runners read a payload with `Effect.As<Payload>()`, which gives the zero value for a payload the effect does not carry. The agent's outbox takes a `SendFx` and handover takes a `ModelFx` and a `HandoverFx`, so neither needs the whole effect.

Tests: `internal/core/effect_golden_test.go` (TestEffectJSONGolden, TestEffectJSONRoundTrip).
