# V0.stream-liveness: the web client notices a dead stream, rides out a blip, and can be told to try now

→ amends decision 0031 2.4 and 2.6 (the stream and the connection line); desktop and phone alike.

**What was wrong.** The browser follows Fyr over one SSE stream (`/api/stream`). It reconnected on an error, on `online`, when the page showed again and on `pageshow`, with a jittered backoff. Three gaps were left:

- **A dead stream looked live.** The server's keepalive was an SSE comment (`: ping`), which `EventSource` never surfaces. A connection that died without an error (a laptop that slept, a phone that changed networks, a NAT or proxy that forgot it) kept saying "Connected" while nothing arrived, until the owner reloaded.
- **Every blip showed.** The connection left live on the first error, so a host restarting for an update or a short network handover flashed Offline in the rail and the phone's header, put up the Reconnecting strip, and made Settings read-only under the owner, for well under a second.
- **No way to try now.** Offline, the client waited out its backoff (up to 15 s) with no control to try again.

**The rule.**

1. The stream pings every 15 s (`stream.PingEvery`) as a named event, `event: ping`, which `EventSource` delivers. The front drops its hosts' pings and sends its own to its browsers. An older client ignores the event.
2. The client counts any frame or ping as a sign of life. A stream silent for 45 s (`STREAM_STALE_MS`, three pings) is closed and a new one opens at once, with the usual refetch from where each timeline stood. The watchdog runs only while the page shows (a hidden page's timers are throttled and its frames may queue); when the page shows again or thaws (`visibilitychange`, Page Lifecycle `resume`), the check runs at once.
3. The browser's `offline` event shows Offline at once and closes the stream. While the browser says it has no network, the client waits the longest backoff, and `online` tries at once.
4. The screens read `Store.connShown`, not `conn`. It follows `conn`, but keeps "live" through a drop shorter than 2.5 s (`CONN_GRACE_MS`). Back to live, or a connection that was never live, shows at once. What depends on the real state (the timeline refetch, the push syncs) still reads `conn`, so nothing is missed during the grace.
5. Offline, the phone's Reconnecting strip has **Retry now**, and the desktop rail's connection foot is the same button. Both skip the backoff wait (`api.reconnect`).

**While the owner types.** Nothing takes the focus. The grace keeps a blip from turning Settings read-only under the owner. Retry now appears in the strip and the rail's own slot, and does something only when pressed (U26).
