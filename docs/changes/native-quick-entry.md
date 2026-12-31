# V0.native-quick-entry: a native app can list the projects and start a thread without the window

→ 5.4, decision 0057 (slice 1, quick entry), V0.native-offers.

The situation: the owner thinks of something to start while they do something else, and opening the window, finding the project and typing takes them out of it. This is fyrd's side; the small window itself comes with each app.

1. **`GET /quick/projects`** lists the projects of every host, the one used last first and marked.
2. **`POST /quick/thread`** starts a thread in one of them with a text and up to four images. It answers as a press on a notification does (`done`, `locked`, `offline`, `changed`, `unsure`), with the thread's ref. The same `commandId` makes one thread.
3. **The project's host chooses the provider and model** (`thread.create {pick: true}`), as the New thread form fills them in: by the project's or its group's policy and what has quota left, and the policy's first entry when nothing has. The front does not know a host's group policies and quotas well enough to choose. A host from before this ignores `pick` and starts on its own default provider, or refuses where the project's policy is strict.
4. **The app acts as the client its window is signed in as.** Starting a thread is a write, so a read-only client is refused before anything is sent.

Tests: `internal/front/quick_test.go`, `TestThreadNewPickProviderBalancing` in `internal/engine/provider_pick_test.go`.
