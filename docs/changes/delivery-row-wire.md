# V0.delivery-row-wire: the host sends a settled thread's delivery, so its row shows it

→ V0.delivery-row, V0.delivered. No rule change.

V0.delivery-row reads `settle.delivery` for a settled row, but the thread's JSON never carried it: `api.Thread` shadowed `thread.settle` with an empty field (its time already goes out as `settledAt`), so a real host's settled rows showed no delivery; only the mock did. A check of the client's DTO keys against the host's found it.

(1) `api.Thread.Settle` is `{delivery?, why?}` (`api.SettledOf`), set when the thread settled with a delivery or a why, on the full DTO and on a cold thread's row (the row keeps `Settle`). `settledAt` and the settle Rules' fields are unchanged.

(2) Test: `TestSettleRequestAsksOrSettlesByProject` checks the settled thread's JSON. `docs/API-v0.md` names the field.
