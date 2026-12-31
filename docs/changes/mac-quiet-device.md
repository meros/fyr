# V0.mac-quiet-device: the Mac app keeps its list and quick entry when its notifications are off

→ decision 0057, V0.native-quiet-device. *Amends V0.mac-offers (its list needed the notifications).* No rule change.

The situations (`docs/INFORMATION.md`): "Triage the inbox" and starting a thread. The menu-bar list came on the same stream as the notifications, so turning those off for this Mac also emptied the list, and the next line of quick entry made the app a device with notifications again.

1. **Off is a quiet device.** The app registers the same endpoint with `quiet: true`, at once when the owner turns the notifications off and at each start. The list, its count and quick entry go on. No notification shows, one that was on its way neither; one that is already shown still goes when the thing was handled.
2. **On again is the same call without `quiet`**, on the same stream. When Fyr does not answer, it stays off and the settings say so.
3. **The page keeps the device.** The answer to `off` names no endpoint, so Settings does not remove it. `status` names it while the notifications are off, so what the window hides stays out of the list.
4. **An older fyrd**, which does not repeat `quiet`, would go on sending. There it is as before: the app reads nothing, the page removes the device, and the popover says that the list comes when Fyr has updated. The app asks again every 10 minutes, and until that Fyr has updated it holds a device whose notifications nobody reads.
5. **The last choice wins.** Registrations go one at a time and each sends what is chosen then, so one that started before a switch cannot undo it.

A thread that could not be started after quick entry was closed still says so in one line: it answers the owner's own press.

Desktop and phone: only the Mac app has a menu-bar list. A phone's notifications come from its browser and have no such list.

Tests: `macos/Tests/FyrOffersTests/OffersTests.swift` (`testNotificationsOffIsAQuietDevice`, `testThePageRemovesOnlyADeviceThatCannotBeQuiet`).

Seen on GitHub's Mac (macOS 15.8.3), in the running app with its notifications switched off: against the fyrd of V0.native-quiet-device the stream stayed open, quick entry started a thread, and the list was right, also after a restart of the app; against the fyrd before it the popover said what point 4 says. Not seen: switching them on again, because that Mac does not allow the app notifications.
