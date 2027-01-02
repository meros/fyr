# V0.desktop-open-links: the Linux app can open links with a program of the owner's

→ V0.linux-desktop, V0.desktop-chromium. No rule change.

The situation: the owner clicks a link in Fyr's window while their browser is on another workspace. A compositor such as Sway goes to the browser only for a link with an activation token. The app opens links through GLib with no token, so the browser's workspace was only marked urgent.

1. **`fyr-desktop -open-links <program>`** opens http, https and mailto links with that program. It gets the link as its one argument, and no shell reads it. The schemes the app refuses are refused before it.
2. **Without the option nothing changes**, and a program that does not start falls back to the desktop's own way, so the link still opens.
3. **Why a program and not a token of the app's own:** the click is in Chromium's window, another process, so GTK has no click to make a token from. How to get one otherwise depends on the compositor.

**Never interrupt (U26):** it runs where the app already opened a link, and for nothing else.

**Desktop and phone:** the Linux app only; a phone and a browser open links themselves.

Tests: `TestOpenWithGivesTheLinkAsOneArgument`.
