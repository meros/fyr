# V0.remove-keeper: Remove Keeper

→ decision 0044 (withdrawn), 3.6, 12.4, 12.7, 13.4, 13.5, V0.keeper-return-cards, V0.keeper-tracks, V0.keeper-brief, V0.keeper-lane, V0.keeper-steer, V0.keeper-now, V0.keeper-track-title, V0.keeper-card-fade, V0.status-home.

In use Keeper did not help the owner decide faster: the Now card and the return cards were more to read, not less, and each return cost a model call. The owner asked for it to go.

1. **Host.** Removed `internal/core/keeper.go`, `keeper_now.go`, `tracks.go`, `internal/engine/keeper.go`, `internal/agent/keeper.go` and their tests; the `keeper` and `keeperLane` system jobs (Settings no longer lists them); the `keeper` effect a return asked for; `keeper.made`, `thread.dismissKeeper` and `host.keeper`; `GET /api/keeper`, `POST /api/keeper/brief` and `POST /api/keeper/ask` (now 404); the fake CLI's Keeper replies.
2. **Data shape.** `keeper` and `keeperDue` are gone from the thread record and its DTO. A stored thread that carries them loads without error and saves without them. Keeper's own state in the kv table (`keeper` key) is left where it is and no longer read; a stored system-agent override for a Keeper job is no longer asked for.
3. **Client.** Removed the return card docked above the conversation, the Now card (the phone's inbox top and the desktop's right pane), Ask Keeper, the return card's decision as a Your move row's second line, and Your move's grouping by context with its hold while the pointer or a finger is in the section: Your move is ordered by its groups, then arrival (V0.stable-groups), as before decision 0044.
4. **Status home.** With no thread open, the desktop's right pane shows the day line, Today and the tokens, as the phone's Status screen does; the "Today and tokens" fold is gone with the Now card above it.
5. **Kept.** The project chip's dot when one of its threads waits for the owner (V0.keeper-now) is not Keeper's: it stays.
