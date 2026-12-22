# V0.providerpick-package: provider selection is a pure package

→ amends V0.provider-pick and decision 0046 §4.3 in where the code lives. No rule change.

**Why.** `PickProvider` and the provider policy checks were pure, but they lived in the engine, beside the code that reads its state. The rule for when an agent's child thread picks a provider instead of keeping its parent's sat inline in `childArgs`, mixed with the engine reads it needs.

1. **`internal/providerpick`** holds `Pick` (was `engine.PickProvider`) with `Input`, `Result` and `Thread`, `Allowed` and `DeniedReason` (the policy checks), and their tests, the Go/TypeScript parity fixture included. Quota windows are read through `quota.ParseWindow` and `quota.ModelInScope`, as before.
2. **The child rule** is `providerpick.ChildPicks`: pick when the child goes to another project that has a policy, when the parent's provider is denied there or out of quota, or when the target balances. `ChildPolicy` (every profile when the policy names none), `ChildModel` (the asked model when the provider offers it) and `NoneError` (the refusal) come out of `engine.pickForChild` too. The engine gathers the profiles, quotas, threads and accounts, and the policy.
3. The default provider still comes from one place, `provider.DefaultProfile`, through `core.Env`.

What the owner sees while typing: nothing.
