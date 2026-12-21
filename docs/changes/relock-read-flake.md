# V0.relock-read-flake: the sign-in browser test reads the lock after the front answered Lock now

→ tests only; V0.passkey-unlock.

`make web-auth` failed one check on a busy host during a full `make test` ("phone: the front says the device is locked again", the front still gave an `until`), and passed alone. The front was right; the test read too early. `lock()` (`web/src/unlock.ts`) clears the page's own unlock at the press, so the lock mark drops its `open` class at once, and only then sends POST /auth/lock. The test waited for that class and then read GET /api/front/state, which could reach the front before the POST did. The overlay closes only once the POST has answered (`lock().then(() => setOpen(false))`), so the test now also waits for the overlay to be gone before it reads.

Found by holding POST /auth/lock for one second in the page: the old wait failed the check every time; the new wait passes. Six runs beside a busy loop on every core passed both before and after, the window is that narrow on localhost.
