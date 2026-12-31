# V0.native-quiet-device: a native app with notifications off keeps its list and quick entry

→ 5.4, decision 0057, V0.native-offers, V0.native-quick-entry.

The situation: the owner turns notifications off in the Linux or Mac app, and still wants the tray's list ("Triage the inbox" without the window) and the quick-entry field. Turning them off removed the app's device, and without a device there is no endpoint: no `waiting` lines, and quick entry answered 404.

1. **An app registers with `quiet: true`** when its notifications are off. It stays a device, tied to its client as before, so the read-only switch holds for quick entry.
2. **Nothing is pushed to it**: no notification, no test, and none that waited or was on its way when it went quiet. It counts as off where Fyr asks whether a device gets pushes. A notification it already shows is still withdrawn when the thing is handled.
3. **The same endpoint registered without `quiet`** gets notifications again. What the device hides and wants to be told about is kept in between.
4. **The reply repeats `quiet`**, so that an app can tell an older fyrd, which ignores the field and would go on pushing.
5. **Two settings of one device written at the same time are both kept.** The window sends what the device hides while the app registers; one could undo the other.

An app that does not send `quiet` sees no change. The apps use it in changes of their own.

Tests: `internal/push/quiet_test.go`, `internal/front/quiet_test.go`.
