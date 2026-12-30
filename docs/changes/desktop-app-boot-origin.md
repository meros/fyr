# V0.desktop-app-boot-origin: the Linux app's window is an app window again

→ amends V0.polish-shells-runtime-cli, V0.desktop-chromium.

V0.polish-shells-runtime-cli started the Linux app's Chromium with `--app=about:blank`, to skip loading the page twice at startup. Chromium honours `--app` only for a web-safe scheme (http, https, data, file). For `about:blank` it opens an ordinary browser window, so the app showed tabs and an address bar.

The window starts on Fyr's origin again (`internal/desktop/chrome.go`, `bootURL`), or on the data: page while no origin is known, as V0.desktop-chromium had it. The page the app wants still loads only after the bridge and the request hooks are in place, so the start loads a page twice again. The `.desktop` file's `StartupWMClass` goes back to `chrome-fyr.localhost__-Default`, the app id of that app window.

Checked by starting Chromium under Xvfb with each `--app` page: `about:blank` gave "New Tab - Google Chrome", while an http page and a data: page each gave a window without browser chrome. `TestChromeBootPageIsWebSafe` keeps every boot page on one of those schemes.

*Amended by V0.desktop-app-id: the window starts on `http://fyr.localhost/`, not on the data: page, while no origin is known.*
