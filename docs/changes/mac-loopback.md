# V0.mac-loopback: Fyr.app's window opens on every macOS it supports, whatever the system's resolver knows

→ corrects decision 0037 (the spike's row on `fyr.localhost`, and "Window"); amends V0.app-session-at-start (the app's own requests). Decision 0028's origin stays, but for the app on macOS 13.

**The situation.** The owner opens Fyr.app on macOS 15 or older. The window says "Fyr does not answer. A server with the specified hostname could not be found.", while fyrd runs and answers. The app has no session either, so nothing that acts with the window's session works.

**Why.** The app loads `http://fyr.localhost:PORT`. Chromium and curl answer the names under `localhost` themselves, but WKWebView and URLSession ask the system, and macOS knows those names only from version 26 ([WebKit bug 160504](https://bugs.webkit.org/show_bug.cgi?id=160504)). The spike of decision 0037 ran on macOS 26.4.1. Seen on GitHub's hosted Macs: 15 finds no address for the name, 26 answers `127.0.0.1` and `::1`.

1. **From macOS 14 the app carries the name itself** (`macos/Sources/FyrCore/Loopback.swift`). It listens on a free port of `127.0.0.1` and gives its web view and its own sign-in requests that port as a proxy for `fyr.localhost` and nothing else. A `CONNECT fyr.localhost:PORT` becomes a connection to `localhost:PORT`; every other request gets 403. The origin, the cookie and the page's stored settings stay as they are. It does this on 26 too: one way in, and no network's DNS decides where the owner's token goes.
2. **On macOS 13 the app's own origin is `http://localhost:PORT`.** A web view cannot be given a proxy there. Cookies are not isolated by port (decision 0028), but these are the app's own, not a browser's: its window loads only Fyr, and every other site opens in the browser. WKWebView forgets the cookies of `localhost` and `127.0.0.1` when the app quits (seen on 15; those of `fyr.localhost` stay), so on such an origin the app keeps its session in its own preferences and puts it back at start (`Session.again`). Without that each start would add a device in Settings.
3. **A listener that stopped starts again** with the next sign-in, which a failed load begins.

**Not taken.** A DNS record of the app's own (`DNSServiceRegisterRecord`): macOS refuses a local-only record outside `local.`, and one on the loopback interface registers but does not resolve. `localhost` on every macOS: it gives up the origin where that is not needed. `/etc/hosts` needs an administrator.

**Not covered.** Safari on macOS 15 and older does not know the name either, so `fyr open` and Open in Browser fail there when Safari is the default browser. Chrome and Firefox are fine.

What was tested, and where: `testLoopbackReachesFyrWithoutTheResolver` asks a server through the name, so `mac-pr.yml` (macOS 15) fails without this. The whole app ran on hosted macOS 15 and 26. Each start kept one signed-in device. The macOS 13 way ran on 15 with the proxy turned off; GitHub has no Mac with 13 or 14 any more.

No rule change in `docs/SPEC.md`.
