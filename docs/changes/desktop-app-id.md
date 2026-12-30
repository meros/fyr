# V0.desktop-app-id: the Linux app's window shows Fyr's name and icon in every dock, bar and task switcher

→ amends V0.desktop-chromium (1), V0.desktop-app-boot-origin, decision 0038 (packaging). No rule change.

The situation: the owner looks for the Fyr window in a bar, a task switcher or an overview. The installed entry was `io.github.meros.Fyr.desktop`, and only its `StartupWMClass` led from the window to it. A shell that looks for a `.desktop` file with the window's app id as its name, which is what an app id means on Wayland, found nothing: it drew a generic icon and made a name out of the app id.

1. **The `.desktop` file has the window's app id as its name:** `chrome-fyr.localhost__-Default.desktop`, with the same `StartupWMClass`. It is how Chromium names the entries it writes for its own app windows. The X11 class (`--class`), the app id of the app's own dialogs and the `desktop-entry` hint of its notifications are that name too (`desktop.AppID`).
2. **The app id is always the same.** Before Fyr's origin is known the window started on the offline page itself (a `data:` URL), and Chromium made an app id out of the page's text. It now starts on `http://fyr.localhost/` and loads the offline page from there, as it already did when the origin was known.
3. **The icon is installed in 16, 22, 24, 32, 48, 64, 128, 256 and 512 px**, cut from the master render. Only 512 px was there. Each is also there under the app id's name, for a task switcher that reads no entry and looks for an icon called that. The tray icon and the browser tab's icon are unchanged.

Why the window does not get `io.github.meros.Fyr` as its app id instead: Chromium has no supported way to do it for a window without browser controls. Read from real windows in a headless sway, Chromium 159, all started with `--class=io.github.meros.Fyr`:

| Window | App id (Wayland) or class (X11) |
|---|---|
| `--app=http://fyr.localhost:PORT/`, Wayland | `chrome-fyr.localhost__-Default` |
| the same with `CHROME_DESKTOP=io.github.meros.Fyr.desktop` | `chrome-fyr.localhost__-Default` |
| `--app=data:text/html,...`, Wayland | `chrome-_text_html,...-Default` |
| `--app=http://fyr.localhost:PORT/`, X11 | class `io.github.meros.Fyr`, instance `fyr.localhost` |
| a window with tabs, Wayland | `io.github.meros.Fyr` |
| a popup of that window, Wayland | `io.github.meros.Fyr`, and it shows an address bar |

Why not a second, hidden entry beside the old one: a shell could then take the window and the pinned app for two apps. One entry whose name, `StartupWMClass` and window agree has no such case.

The cost: a launcher that was pinned to the old entry must be pinned again once.

`TestDesktopEntryIsNamedAfterTheWindow` ties the entry's name, `StartupWMClass`, `Icon` and the X11 class to the app id of each page the window can start on. The package's install check ties the installed entry to its name and its icons.
