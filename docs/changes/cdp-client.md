# V0.cdp-client: one DevTools-protocol client for the screenshot tool and the desktop window

→ V0.19, V0.desktop-chromium. No behaviour changes.

The screenshot tool (`internal/preview`) and the desktop window (`internal/desktop`) each had their own client of the DevTools protocol in pipe mode: the message type, the pipes on fd 3 and 4, the NUL-ended reader, the table of calls that wait for an answer, and the lookup of a browser on PATH, about 150 lines written twice. A fix to one (a call that leaves its pending entry behind, V0.review-hangs (8)) had to be found again in the other.

1. `internal/cdp` holds the shared part: `Msg`, `Conn` (`New`, `Call` with a context, `Done`, `Pending`), `Start` (starts a browser with the pipes as its fd 3 and 4) and `Find`. Events reach one handler in order on a goroutine of their own, so a handler may call; a pipe that ends ends every waiting call with `ErrClosed`; a call whose context ends leaves no pending entry.
2. `Find` takes the search order from its caller, because the two orders are deliberately opposite: the screenshot tool tries Chrome first (then the macOS apps), the desktop window the Chromium it was built with, then Chromium, then Chrome. An entry with a slash is a path, any other a name on PATH.
3. What each does with a page stays in its package. The screenshot tool keeps its one-shot-at-a-time tabs and its own event queue (an event no shot waits for is dropped, as before), and a call still ends when Chrome's process does. The desktop window keeps its sessions, bindings, popups and fetch rules, and its calls still wait 10 s at most and say "the window is closed" when the owner closed it.
