# V0.typed-events-tokens: token counts live in `internal/tokens`, so the store and the meter no longer import the CLI seam

→ decision 0045, step 5 of (5). Builds on V0.typed-events-claude-under-claudecli.

**Why.** `internal/store` and `internal/usage` imported `internal/cli` only for `cli.TokenCount`, `cli.UsageReport` and `cli.Num`. Those are plain number types, not the CLI seam.

1. **A leaf package.** The token types move to `internal/tokens`:
   - `cli.TokenCount` becomes `tokens.Count`.
   - `cli.UsageReport` becomes `tokens.Report`.
   - `cli.UsageScope` becomes `tokens.Scope`, with `tokens.Cumulative` and `tokens.PerTurn`.
   - `cli.Num` becomes `tokens.Num`.

   Every user follows the new names. A struct that embedded `TokenCount` now embeds `Count`.
2. **`BillingOf` moves to `internal/provider`.** It reads a provider's auth and endpoint, so it belongs with providers. `internal/usage` was its only reason to import `cli`.
3. **Stored data is unchanged.** The JSON tags stay as they were, and an embedded count stays at the row's top level. `TestCountJSONIsUnchanged` pins both, so ledger rows and API answers written before the move read the same after it, and the other way round.
