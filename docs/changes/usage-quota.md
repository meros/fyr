# V0.usage-quota: Settings → Usage shows live quotas, pacing, estimated tokens per quota, and estimated quota shares

→ V0.usage-page, V0.usage-overhead, V0.44, V0.agy-quota, decision 0041, SPEC 3.18. Settings → Usage previously showed only raw token counts and a single unlabelled daily bar chart, with no link to the owner's provider quotas (5 h, 7 d, scoped model windows, or prepaid balances) and no way to tell how much quota a model, project, thread, day, or Fyr's own overhead actually consumed.

(1) **Quota-weighted token rollups (`internal/store/usage.go`).** `UsageRollup` now returns `weighted` on each `UsageGroup`: input 1×, output (including thinking) 5×, 5 min cache write 1.25×, 1 h cache write 2×, cache read 0.1×, scaled by a coarse model-tier factor (Opus 1.67×, Haiku/Flash/Mini 0.33×, default 1×). Rollups remain purely additive across hosts and groupings.

(2) **Quota sample history and calibration (`internal/store/usage.go`, `internal/usage/quota_est.go`).** Fresh provider quota readings are recorded in `quota_samples(account, window, at, used_pct, resets_at)` whenever utilization moves by at least 0.5 %, the reset time changes, or 30 min pass (pruned after 30 days). `Meter.QuotaEstimate` combines live `quota.Status`, `quota_samples`, and exact UTC ledger timestamps (`usage_account_at` index) per account and window scope (`5 h`, `7 d`, `7 d Opus`, `5 h Gemini`, `7 d Claude & GPT`, etc.) to compute:
- tokens and turns Fyr observed inside the current window (`[resetsAt - span, now]`),
- elapsed time %, linear projected % at reset, and estimated run-out time when burning faster than linear pace,
- calibrated `weightedPerPct`, estimated raw tokens per 1 % and per full 100 % window at the account's current mix, and estimated remaining tokens.

Calibration works immediately on day 1 from the current window (`usedPct >= 2 %`), improves as sample intervals accumulate (using median / 70th-percentile interval ratios so sessions run outside Fyr pull the estimate down less, and reporting `windowObservedPct` when Fyr saw notably less than the provider reports), and falls back to the previous cycle right after a window resets.

(3) **Endpoint (`GET /api/usage/quota`).** Returns `usage.QuotaView` per host, exposing hashed account ids, provider names, live windows, balances, pacing, and calibration estimates. No login folders or credentials leave the host. Optional on older hosts.

(4) **Settings → Usage (`web/src/settings/settings-usage.tsx`, `web/src/usage.ts`, `web/src/usage-ui.tsx`, `web/src/settings.css`).** Shared by desktop and phone:
- **Quotas & capacity**: live progress bar per account window with a vertical linear-pace tick at elapsed time %, reset time, pace verdict, and calibrated tokens-per-quota (`in window · est. / window · / 1% · left`); tapping an account filters the page to it.
- **Compact toolbar**: Range (`Today`, `7 days`, `30 days`, `90 days`) and `Tokens | Est. quota` toggle (switching chart heights, token mix, and breakdown sort/bars between raw tokens and quota-weighted estimates).
- **Overview**: 4-metric KPI strip (Total tokens + turns + daily average, Est. quota across short/long windows, Output + input/thinking, Cache hit rate), a 4-segment token mix bar, and an interactive activity bar chart (hourly for Today, daily for multi-day ranges) with axis ticks and hover/tap readouts.
- **Breakdown & Fyr footprint**: quick grouping pills (`Model`, `Project`, `Thread`, `Account`, `Source`) plus a `More…` selector; every breakdown row, overhead line, and Fyr system call shows both raw tokens and its estimated quota % (attributed per account via `group=[by, "account"]`).

Tests: `internal/usage/quota_est_test.go` (TestParseWindowAndScope, TestWeightedMatchesSQL, TestQuotaEstimateDay1WindowAndPacing, TestQuotaEstimateFromSamplesRejectsExternalUsage, TestQuotaEstimateAfterResetUsesPreviousCycle), `internal/server/usage_test.go` (TestUsageQuotaEndpoint), `internal/server/dto_contract_test.go` (`usage.json`, `usageQuota.json`), `web/test/usage.test.ts`, `web/test/contract-dto*.test.ts`, and `web/test/layout.e2e.mjs` (settings usage screen).

*Amended by V0.linked-quota: an account linked across hosts is one card and one row.*
