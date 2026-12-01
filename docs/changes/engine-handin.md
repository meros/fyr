# V0.engine-handin: the engine owns the whole hand-in, and its handover calls return typed errors, not HTTP codes

→ amends V0.trans-host-handover (decision 0039). Behaviour does not change.

Why: the hand-in was a transaction spread over the HTTP handler. The handler called the engine to create the thread, then the agent manager to start its session, then the engine again to remove the thread when the session failed. The engine's handover calls returned HTTP status codes (404, 409, 400, 500), so the engine knew about the transport, and the rollback rule lived in the server, where no engine test checked it.

1. `Engine.HandIn` creates the linked thread, starts its session through the new dependency `AgentDeps.HandoverIn` (the agent manager's ladder), and removes the thread when the session cannot start or needs a Brief first. It calls `HandoverIn` without `e.mu`, like every dependency (V0.147); the dependency lock check covers it.
2. `CanHandover`, `ExportThread` and `HandIn` return errors of kind `ErrHandoverNoThread`, `ErrHandoverUnavailable`, `ErrHandInInvalid`, `ErrHandInRefused` or `ErrHandInUnsupported`. The server maps them to 404, 409, 400, 409 and 501, the codes it sent before; any other error is 500, as before.
3. The server's `HandoverImport` field is gone; a host without `HandoverIn` answers 501 as before.
