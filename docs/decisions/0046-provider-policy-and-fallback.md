# 0046 Provider policy: Primary and Fallback tiers, smart new-thread balancing, server-side isolation and automatic quota fallback

Date: 2026-12-09 · Status: accepted (owner answered four design questions on 09 Dec) · Resolves #761 · Builds on 0013 (handover), 0015 (hosts, providers, models), 0017 (projects), 0020 (state machine and agent feed), V0.provider-projects, V0.quota-account-out, V0.quota-auto-continue, V0.agy-quota

## Context

Each project currently names at most one static default (`profile`, `model`, `effort`), and `Provider.Projects` (`V0.provider-projects`) only filters the web client's pickers. In practice, three failures show up:

1. **Piling onto one account until it stops.** A new thread always pre-selects the single default provider even when that account is nearly exhausted or already out of quota, leaving other available subscription accounts idle and wasting rolling 5-hour and 7-day windows.
2. **Manual recovery when an account runs out (`#761`).** When a provider hits a quota limit with a long reset ahead, `V0.quota-account-out` parks every thread on that account and offers a one-press bulk Hand over, but nothing moves a waiting thread automatically.
3. **Client-only isolation.** `Provider.Projects` is checked only in `web/src/features/new-thread/new-thread.ts`. `internal/engine/submit.go` never validates it, and agent-spawned threads (`mcp__fyr__thread_new`, `childArgs`) blindly copy the parent thread's profile into whatever folder they start in, which can run a personal account on a restricted work repository.

## Options

1. **Flat ordered list vs. separate Primary and Fallback tiers.** A flat ordered list with automatic subscription-before-API tiering is simpler, but cannot balance two preferred subscriptions (for example, two Claude accounts) while keeping a third subscription (for example, Antigravity) strictly as a fallback. Separate **Primary** and **Fallback** tiers preserve that control while staying compact on mobile.
2. **Cross-CLI automatic fallback:** Prefer same-CLI targets first and allow cross-CLI when none remain, vs. blocking cross-CLI unless an extra toggle is on. Preferring same-CLI first keeps Rung 1 session resume and CLI-specific MCP tools whenever possible without adding another knob when the owner intentionally places a second CLI in Fallback.
3. **Picking logic on the host via async RPC vs. pure shared logic over streamed quota state.** An async RPC on every project click in New Thread risks overwriting the owner's manual pick (`f.hand?.agent`). Extending the streamed `quota.Status` and `provider.Profile` with non-secret metadata makes `PickProvider` a synchronous 0-ms pure function in both Go and TypeScript.

## Decision

The owner chose **separate Primary and Fallback tiers**, **same-CLI first with cross-CLI allowed**, and building **Provider Policy first** before Project Groups (`0047`).

### 1. Data model (host-local, backward-compatible)

Each project record on a host gains an optional `Providers *ProviderPolicy` (`json:"providers,omitempty"`):

```go
type ProviderEntry struct {
	Profile string `json:"profile"`
	Model   string `json:"model,omitempty"`  // "" = provider's default
	Effort  string `json:"effort,omitempty"` // "" = provider's default
}

type ProviderPolicy struct {
	// Primary: ordered preferred providers for new threads (and tried first on fallback).
	Primary []ProviderEntry `json:"primary,omitempty"`
	// Fallback: ordered secondary providers used only when no Primary entry is eligible.
	Fallback []ProviderEntry `json:"fallback,omitempty"`
	// PickMode for new threads across Primary: "" ("order") or "balance".
	PickMode string `json:"pickMode,omitempty"`
	// QuotaFallback for running/waiting threads on quota stop: "" ("off") or "auto".
	QuotaFallback string `json:"quotaFallback,omitempty"`
	// AllowPaidFallback: explicit opt-in required for QuotaFallback="auto" to move onto an APIKey provider.
	AllowPaidFallback bool `json:"allowPaidFallback,omitempty"`
	// Strict: fail-closed restriction — only providers listed in Primary or Fallback are allowed.
	Strict bool `json:"strict,omitempty"`
}
```

- **Backward compatibility:** When `Providers == nil` and legacy `Profile != ""`, the project resolves as `ProviderPolicy{Primary: []ProviderEntry{{Profile: p.Profile, Model: p.Model, Effort: p.Effort}}}`. Existing single-provider projects behave unchanged.
- **Validation:** Duplicate `(Profile, Model, Effort)` tuples across `Primary` and `Fallback` are rejected.
- **Billing classification:** Derived from `Provider.Auth.Kind` (`cli.CLILogin` and `cli.NoAuth` are subscription/free; `cli.APIKey` is pay-per-token). Any `APIKey` entry shows a `Pay per token` badge in Settings.

### 2. Wire extensions for pure, synchronous `PickProvider`

Three small, non-secret additions allow Go (`internal/provider` / `internal/core`) and TypeScript (`web/src/features/providers/provider-pick.ts`) to run the exact same pure selection function:

1. `provider.Profile` (`internal/provider/profile.go`): add `AuthKind string` (`json:"authKind,omitempty"`, values `"cli-login" | "api-key" | "none"`), since `Profile.Auth` is `json:"-"`.
2. `quota.Status` (`internal/quota/quota.go`): add `Account string` (`json:"account,omitempty"`, the same opaque SHA-256 prefix hash already used by `QuotaAccountOf`, never paths or keys) and `OutUntil *time.Time` (`json:"outUntil,omitempty"`, the latest active `QuotaOut.Until` observed on this host for that account).
3. `ThreadDTO` (`web/src/types.ts`): declare `starting?: string | null` and `runEndedAt?: string | null` (already serialized on the wire by embedded `*core.Thread`). Client `loadByAccount` is best-effort for New Thread pre-selection (a device may hide projects); host Go `PickProvider` is authoritative for `thread_new` and automatic fallback.

### 3. Pure `PickProvider` algorithm (proactive new-thread selection)

1. **Applicable windows (`applicableWindows(q, resolvedModel, now)`):**
   - Drop any window where `w.ResetsAt != nil && !w.ResetsAt.After(now)` (already reset). This prevents `SourceSession` token accounts (where `Stale` is always `false`) from permanently deadlocking at 100%.
   - Drop `SourceSession` windows with `w.ResetsAt == nil` when `q.UpdatedAt` is older than 6 hours.
   - Keep unscoped span windows (`"5 h"`, `"7 d"`, `"1 d"`, `"1 mo"`). Keep model-scoped windows — Antigravity's `"5 h Gemini"`, `"7 d Gemini"`, `"5 h Claude & GPT"`, `"7 d Claude & GPT"` (`internal/quota/agy.go`) and Claude's `"7 d Opus"`, `"7 d Sonnet"` (`internal/quota/quota.go`) — only when `resolvedModel` matches the scope (or is empty/unclassifiable).
2. **Eligibility filter:** An entry is ineligible if:
   - Missing on this host or `Status != "ready"`.
   - Disallowed by `AllowedProvider` (`Provider.Projects`, `Provider.Groups`, `Strict`).
   - Any applicable non-expired window has `UsedPct >= 100`.
   - `AuthKind == "api-key"` and `q.Balance != nil && q.Balance.Amount != nil && *q.Balance.Amount <= 0`.
   - Account has `q.OutUntil != nil && q.OutUntil.After(now)` — **except** when `q.Windows` proves the outage belongs to a different model bucket (another scoped window on `q` is `>= 100%` while **all** applicable non-expired windows for this entry's model are `< 95%`).
3. **Live load (`loadByAccount`):** Count distinct non-archived threads per `account` where `(Running || Starting != nil || Handover != nil)` **or** `(RunEndedAt != nil && RunEndedAt > q.UpdatedAt && now.Sub(RunEndedAt) <= 10m)`. This prevents burst stampedes during `quota.Service`'s 5-minute TTL without double-counting live threads or counting turns already reflected in a fresh quota reading. *(Known limitation: `TokenLogin` profiles key by `"token:" + p.ID`, so two profiles sharing one pasted token cannot be deduplicated automatically.)*
4. **Tiering and scoring:**
   - Consider eligible **`Primary`** entries first. Within `Primary`, `cli-login`/`none` entries always outrank `api-key` entries so a pay-per-token key is never balanced ahead of a healthy subscription.
     - `pressure = max(w.UsedPct)` across applicable non-expired windows (`pressureKnown = true`), else neutral baseline `50` (`pressureKnown = false`). No near-reset discount: a 90%-full window resetting in 20 minutes still has only 10% left and would stall a new turn.
     - `PickMode == "order"` (default): first eligible Primary with `!(pressureKnown && pressure >= 85)`, else first eligible Primary.
     - `PickMode == "balance"`: `hotPenalty = 25` when `pressureKnown && pressure >= 85`, else `0`; `score = pressure + hotPenalty + 15 * loadByAccount[account]`. Lowest score wins; list order breaks ties deterministically.
   - Only when zero `Primary` entries are eligible, pick the first eligible **`Fallback`** entry in stored order.
5. **Explainability:** `PickProvider` returns `{Entry, Reason}` (`""` when Primary entry #1 was picked normally; otherwise one quiet line in New Thread, such as `"Balanced to Claude (alt) · 22% vs 74% on Claude (main)"` or `"Skipped Claude (main) (out of quota until 18:41)"`). The owner can override freely before sending.

### 4. Server-side isolation enforcement (fail-closed)

Enforced in `internal/engine/submit.go` on `thread.create`, `thread.handover`, `thread.autoFallback`, and agent `mcp__fyr__thread_new`:

1. Resolve target project: explicit `args["projectId"]` when present, else `core.MatchFolder(e.projects, cwd)` (essential for agent `thread_new`, since `FieldThreadProject` is `ownerOnly`).
2. `AllowedProvider(p, project, group, policy)` checks:
   - **Provider-side:** `(len(p.Projects) == 0 && len(p.Groups) == 0)` or `p.Projects` contains `project.ID` or (`project.GroupID != ""` and `p.Groups` contains `project.GroupID`). Scratch threads (`project == nil`) are offered only unlimited providers.
   - **Policy-side (fail-closed):** When effective `Strict` is true, `p.ID` must appear in `policy.Primary` or `policy.Fallback`. When `Strict` is true and both lists are empty, **zero** providers are allowed (`"No providers configured for <name> on this host"`).
3. **Agent `thread_new` (`childArgs`):** Resolves target project via `MatchFolder(e.projects, cwd)`. When the target project differs from the parent's, or the parent's profile is disallowed on the target, or the parent's account is `QuotaOut`, or the target uses `PickMode == "balance"`, the host runs `PickProvider` for the target project instead of copying `parent.Profile`. If no provider is allowed/ready, `thread_new` returns a clear error.

### 5. Automatic mid-thread quota fallback (`#761`)

Opt-in (`QuotaFallback == "auto"`), off by default.

1. **Dedicated observed kind (`KindAutoFallback = "thread.autoFallback"`):** `From: observed`, `Untouched: true`. Unlike owner `thread.handover`, it **never** calls `Unsnooze(v)`, never touches `v.SeenAt`, and never revives settled or archived threads.
   - **Guards:** `!t.Asleep()`, `!t.Running && t.Starting == nil && t.Handover == nil`, `len(t.Decisions) == 0` (open asks, approvals, Run cards and merge asks stay put), `t.RunningTasks() == 0` (running background tasks are never silently killed), `QuotaStopped(t) || len(t.Held) > 0` (never touches idle bystanders), `len(t.Outbox) == 0 || QuotaStopped(t)`, `len(t.FallbackVisited) < MaxAutoFallbacks` (`2`), target `profile != t.Profile` and target account not in `t.FallbackVisited`.
   - **Loop protection (`Thread.FallbackVisited`):** Appends source account hash before starting handover. Cleared **only** on: (a) non-quota `RunEnded`, (b) `revive()`, (c) owner `thread.handover`, (d) `thread.dismiss` / `thread.settle`. Never cleared in `resetAutoResumes()` or `KindHandoverDone`.
2. **Reset threshold (`FallbackMinWait = 10m`):** Computed from `max(QuotaReset(t.Failure), t.QuotaOut.Until)` so threads revived by `holdSend` (which clears `t.Failure` and keeps the reset on `t.QuotaOut.Until`) still respect the 10-minute wait threshold. If reset is `<= 10m` away, wait instead of moving.
3. **Atomic handover continuation (`handover.go`, `transhost.go`, `KindHandoverDone`):**
   - Pass `FirstText string` inside `HandoverDoneArgs` (retiring `FirstMessage bool` and removing out-of-band `m.send(first)` from both `internal/agent/handover.go` and `internal/agent/transhost.go`). `KindHandoverDone` emits one single ordered `Effects` slice (`[FirstText, ...releaseHeld]`), eliminating the race between `first` and `releaseHeld`.
   - `KindHandoverDone` clears old `t.Outbox` entries cleanly (no orphaned `ClaimDelivering` / `WorkGoingAt` state and no duplicate `user` timeline events).
   - **Rung 1 (`resume`, same CLI):** When `len(t.Held) > 0`, `releaseHeld` wakes the session (with a `Next` notice explaining the move). When `len(t.Held) == 0`, emit one `[Fyr]` `FirstText` continuation message carrying any unread `OutMsg.Text` (and attachment paths from `OutMsg`/event log if present).
   - **Rung 2 (`adopt`, cross-CLI or resume failed):** `Conversation()` already includes the triggering user message and attachment paths from the event log; clear `t.Outbox` and emit `[FirstText, ...releaseHeld]`.
   - **Rung 3 (`brief`):** Skipped whenever `EffectHandover.NoBrief == true`. An out-of-quota provider is never asked to write a brief.
   - `markStarting(t, now)` is set inside `KindHandoverDone` whenever `len(fx) > 0`, before `afterSteps` runs, preserving `SnoozeWhenDone` and `SettleWhenDone`.
4. **Triggers, target selection and anti-thundering-herd:**
   - Triggered after: (a) `KindRunEnded` leaving `QuotaStopped(t)` (including `reset == nil`), (b) `holdSend` on an already-out account, (c) `markAccountOut` finishing peer stamps (enqueuing only `QuotaStopped(t) || len(t.Held) > 0`).
   - A serialized per-host worker (concurrency = 1) drains queued threads one at a time, re-reading fresh state and filtering out current account, `FallbackVisited`, and `cli.APIKey` (unless `AllowPaidFallback == true`).
   - Target buckets (first non-empty bucket wins; scored via `balance` inside the bucket so simultaneously stopped threads spread across available accounts):
     1. Eligible **same-CLI Primary**
     2. Eligible **same-CLI Fallback**
     3. Eligible **cross-CLI Primary**
     4. Eligible **cross-CLI Fallback**
   - **No move-back** when the original provider resets.
   - **Calm visibility:** Timeline divider `"Moved to <to> automatically · <from> is out of quota until 18:41"`. Thread stays Working; never takes focus or opens dialogs.

### 6. UI (desktop and phone in sync)

- On an ungrouped project with 0–1 provider, `ProjectEditor` keeps today's compact 3-dropdown row plus a quiet `Add another provider…` expansion link.
- Once expanded (or on a Group page from `0047`), the `Providers` group shows **Primary** and **Fallback** subsections (each reordered via `useReorder`, with a per-row button to move between Primary and Fallback — no cross-list drag-and-drop fighting touch scroll on phone), `New threads: In order | Balance` (when Primary has ≥ 2 entries), `When out of quota: Wait | Move to next`, conditional `Allow pay-per-token fallback` switch (only when an `api-key` entry is listed), `Only allow listed providers` strict switch, and a one-line note when automatic fallback mixes CLIs.

### 7. Order of work

Three vertical PRs, each keeping `make test` green with its own `docs/changes/` entry:

1. **PR 1 — `ProviderPolicy` + server-side isolation:** `ProviderPolicy` (`Primary`, `Fallback`, `Strict`) on `Project`, backward-compatible resolution, fail-closed server-side enforcement in `submit.go` and `childArgs` (`MatchFolder`), progressive-disclosure UI on desktop and phone.
2. **PR 2 — Smart new-thread picking (`PickProvider`):** Stream `authKind`, `account`, `outUntil`, `starting`, `runEndedAt`; pure `PickProvider` in Go and TypeScript with model-scoped window matching and expired-window filtering; New Thread pre-selection with 1-line reason; `thread_new` smart pick.
3. **PR 3 — Automatic quota fallback (`#761`):** Atomic `KindHandoverDone` continuation (`handover.go` + `transhost.go` + outbox cleanup + `NoBrief`), `KindAutoFallback`, `FallbackVisited`, `FallbackMinWait`, serialized fallback worker, timeline divider and settings controls.

## Consequences

- `0015` (Projects and providers row: "nothing switches automatically") is amended for projects whose owner opts into `QuotaFallback: "auto"`.
- `V0.provider-projects` becomes a real server-side boundary enforced for both owner commands and agent `thread_new`, not only a frontend filter.
- `0047` (Project Groups) layers directly on top of `ProviderPolicy` without duplicating selection, isolation, or fallback logic.
- Unresolved `#499` (linked providers) does not block this work: provider policies stay host-local today and can adopt linked provider IDs cleanly once `#499` ships.
