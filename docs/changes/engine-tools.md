# V0.engine-tools: the agent tools that need only Apply and read queries move into internal/engine/tools, behind a narrow Host interface

→ V0.12, V0.engine-boundaries. No behaviour change: the tool list's hash (names, descriptions and schemas, `mcp.Server.Hash`) is the same before and after, and the MCP tool tests pass unchanged.

(1) **What moved.** Ten tools: `ask`, `change_list`, `fyr_state`, `issue_link`, `offer_action`, `run_request`, `settle_request`, `thread_read`, `threads` and `watch`. They live in `internal/engine/tools` with their descriptions (`AskDesc`, `ChangeListDesc`, `OfferActionDesc`, `SettleRequestDesc`) and the schema helpers (`Obj`, `Str`, `SArg`, `ListArg`). `Engine.Tools` stays the one entry point and calls `tools.Register(s, e)`. The tools package never imports the engine, so the engine's own tests (package `engine`) can import it.

(2) **The interface.** `tools.Host` is `Apply`, the read queries `Thread`, `Shown` and `Snapshot`, and six methods: `Clock` (the `Now` field is the setter), `ReadMessages` (thread_read's text), `RootPromptWhy` (the `RootPrompt` field is the hook), `PinNote`, `SettlesOnRequest` and `ResolveQuotaWhen`. The last three were unexported methods. No engine state (locks, maps, rate windows) is exported.

(3) **What stays, and why.** Moving the other fifteen would need the engine's internals as methods, one or more each, which would make Host about as wide as the engine itself:
- `change_open`, `change_update`, `pr_create`: `changeInput`, `openWorkspace`, `OnPR` and `CreatePR`;
- `change_request`: `heldReply`, `onFyrRepo` and `readPRForMergeAsk`;
- `thread_send`, `thread_new`: the `sendLimit` and `newLimit` windows and `submit`;
- `thread_rename`: `makeTitle`;
- `show`: `addPreview`, `showFolder`, `storeHTML`, the `shotLimit` window, `Attach` and `Shooter`;
- `view_publish`, `view_state`, `view_unchanged`: `viewOff` and `storeOnce`; the three stay together;
- `project_setup`, `project_learn`: `applyProject`, `findProject` and `loadIcon`;
- `host_setup`: `changeAgentMark` and `ownerMarkBy`;
- `keep_process`: the `LeftoverDeclare` dependency.
