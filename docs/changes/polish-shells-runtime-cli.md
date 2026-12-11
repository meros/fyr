# V0.polish-shells-runtime-cli: polish native desktop shells, boot/PWA/reconnect, notifications, and CLI ergonomics

→ amends V0.15, V0.81, V0.130, V0.157, V0.notification-polish, V0.push-summary-batch, V0.mac-notify, V0.desktop-chromium, V0.versioned-releases.

Zero feature-surface changes; fixes polish gaps found in real usage across the runtime shell, macOS `Fyr.app`, Linux `fyr-desktop`, notifications, and the `fyr`/`fyrd` CLIs.

1. **Boot, sign-in pages, PWA and reconnect.**
   - `oncePage` and `signedOutPage` (`internal/front/authapi.go`) adopt Warm Paper light/dark styling (`#f9f6f1`/`#161412`), fix stale `"Settings, Devices, Approve"` copy to `"Settings → Sign-in"`, catch network errors on `/auth/code` with a Retry/New code button, and substitute the generated code into `fyr device approve <CODE>`.
   - `<meta name="theme-color">` and iOS status-bar styling sync dynamically to the active computed `--surface` across light/dark/system themes and all six skins (both pre-paint in `web/scripts/build.mjs` and on runtime theme/skin/system changes in `web/src/ui/theme.ts`), and the web app manifest uses the dark surface color to avoid bright cream splash flashes in dark mode.
   - `web/src/api.ts` reconnects immediately with reset backoff on `window` `"online"` and `document` `"visibilitychange"` (`visible`), adds backoff jitter, exposes `reconnect()`, and avoids flickering `"connecting"` over `"offline"` on transient command retries.
   - `web/src/sw.ts` bounds `networkFirst` with a 3.5 s abort timeout when a precached copy exists so flaky mobile networks fall back promptly; `web/src/badge.ts` updates `navigator.setAppBadge` / `clearAppBadge` alongside a contextual `document.title` that preserves the `(N)` prefix.
2. **Native desktop shells.**
   - macOS (`macos/Sources/Fyr/`, `macos/build.sh`): caches `--surface` and explicit `data-theme` appearance to eliminate white startup flashes, fixes initial double-navigation and dropped deep-link paths across sign-in, wires View Zoom (`Cmd+`/`Cmd-`/`Cmd+0`, persisted) plus `Enter Full Screen` and `NSApp.windowsMenu`, bundles the lighthouse silhouette `MenuIcon` template image, adds cancellation and a spinner to `signIn()`, guards missing log files in `showLog()`, caps long menu error lines, and unifies Quit wording.
   - Linux (`cmd/fyr-desktop/`, `internal/desktop/`): confirms before `Pause` stops `fyr.service`, falls back to the saved origin on `Open in Browser`, shows error dialogs on tray action failures, boots Chromium on `--app=about:blank` with aligned `StartupWMClass=io.github.meros.Fyr` to eliminate startup double-load, matches `offline.go` colors to Warm Paper and tailors copy when not installed as a service, falls back to icon name `"io.github.meros.Fyr"` when `icon_path` is empty, updates `.desktop` description, persists window `left`/`top`, and backs off idle geometry polling from 2 s to 10 s.
3. **Notifications.**
   - Fixes macOS `Notifier.isStale` so `"quota"` notices stay until `working`/`settled`/`archived`, matching web and Linux.
   - Away/quiet summaries use `"finished"` instead of `"done"`, assign a stable replacement topic/tag/identifier per summary title across Web Push, macOS, and Linux, clear delivered summaries when Fyr opens, and stay quiet (no sound/vibration; unentitled `.timeSensitive` removed on macOS) alongside `"done"` notices.
   - `push.Plain()` strips full Markdown (links, images, headings, blockquotes, bullets, emphasis, strikethrough, code fences, backticks) without breaking identifiers (`__init__.py`, `a*b`), and `watchAuth` routes its push text through `Plain()`.
   - Fixes macOS-only notification strings leaking onto Linux desktop (`FyrDesktop/linux`) and `"iPhone"` showing on iPad.
4. **CLI ergonomics.**
   - `cmd/fyr/main.go` adds `fyr --help`/`fyr help`, rejects unknown subcommands with exit 2 instead of launching `fyrd`, and removes `log.Fatal` daemon timestamps and duplicate flag errors on interactive subcommands.
   - `cmd/fyr/authcmd.go` and `internal/desktop/owner.go` strip synthetic `http://owner/...` URLs from Unix-socket dial errors; `fyr auth status` says `"refused"` in enforce mode, `fyr pair` substitutes the generated code, `fyr host list` omits the `systemctl` hint off Linux, and `fyr device list` formats timestamps cleanly with an empty-state message.
   - `fyrd version` prints `versionLine()` on interactive TTYs while preserving bare `BuildID()` on pipes so live hosts' self-update smoke checks stay compatible.
