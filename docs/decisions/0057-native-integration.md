# 0057 Native integration: one offer from the front to every native client, notifications the owner can finish the job from, the list of what waits, and quick entry

Date: 2026-12-31 · Status: **accepted**: the owner answered three of four questions (see "The owner's answers"); slice 1 is built (V0.native-offers, V0.native-quick-entry, V0.native-quiet-device), and slice 3 (V0.mac-offers, V0.mac-quiet-device) · Builds on 0028 and 0030 (who may act), 0037 and 0038 (the two apps), V0.mac-notify and V0.linux-desktop (the native push device), V0.merge-brief (the risk) · Amends 0042 (6): a notification action may write, under the rules below

## Context

The Linux and Mac apps are native push devices, but a notification can only open its thread. Three gaps, read in the code:

- **No action.** The payload is a title, a body, a thread and a state. It names no question, option or commit, so a client cannot offer a button, and a press could not be checked.
- **A handled notification stays.** Only an open page closes one (`clearThreadNotification`). Answer on the phone while the desktop's window is closed, and the desktop still shows the question.
- **No way in without the window.** No list of what waits, no quick entry, no `fyr://` link.

## Decision

### 1. One contract, on the owner socket

The front decides what a notification offers and checks each press. A shell draws the offer and sends back which action was pressed; it holds no rule about threads, merges or devices. A later Android app and the service worker use the same offer.

**Versioned by the client.** Today's apps show every line of the stream as a notification, so a new kind of line would appear as an empty one. A device says `offers: 1` in `POST /push/native` (`{endpoint, device, offers}`). Only then does its stream carry the fields and lines below. An app that does not say it gets what it gets today, and an app that gets no `notice` shows a notification without buttons.

**A notification line** is today's payload, plus:

| Field | Meaning |
|---|---|
| `notice` | the offer's id, random, made for this one state of the thread |
| `actions` | `[{id, label, role, suggested?}]`, best first; `role` is `answer`, `merge`, `decline`, `settle`, `snooze` or `open` |
| `reply` | `{placeholder}` when the owner may answer in their own words; absent otherwise |
| `complete` | false when the actions are not every choice there is; a client then always shows `open` |
| `private` | the neutral text for a locked screen |

**Two more kinds of line:**

- `{"type": "withdraw", "notice", "ref", "why"?}`: the thing was handled, here or elsewhere. The client closes that notification. It also reaches a device that was away: a notification waiting in its queue is dropped instead of shown.
- `{"type": "waiting", "count", "working", "rows": [{ref, title, move, subject}]}`: what needs the owner, sent at connect and on change (at most one a second). `count` is all; `rows` the first 10, in the inbox's order, with the row's own words.

**A press** is `POST /push/native/act {endpoint, notice, action, text?, commandId}`. The answer is `{ok, code, word}`. `word` is the line the client shows.

| `code` | When |
|---|---|
| `done` | it was sent; the notification closes |
| `handled` | the question or ask is already closed; the word says how it was answered |
| `changed` | the offer is not for the present state, for example a merge ask that now names another head |
| `locked` | the app's client is read-only and not unlocked: the client opens the card, where the unlock asks (V0.unlock-every-screen) |
| `offline` | the thread's host cannot be reached; nothing was sent |

**What the front keeps for a notice:** the host, the thread, the decision's id, the head for a merge, the actions it offered. It is stored, because fyrd restarts itself often, and it goes when the decision closes or after 7 days. The press runs as an ordinary owner command (`thread.answer`, `thread.snooze`, `thread.settle`) with the press's `commandId`, so a repeat changes nothing. The host checks the head again in the same step as the answer: a merge ask is updated in place when its branch moves, so the decision's id alone does not say which code the owner saw.

**Quick entry** reads `GET /quick/projects` (`[{ref, name, host, online, last?}]`) and starts a thread with `POST /quick/thread {project, text, images?, commandId}`, which is `thread.create` with the project's own provider and model.

### 2. What is offered

| Situation | Actions | Reply |
|---|---|---|
| One question, one choice to make | every option when there are at most 4 and each label has at most 30 characters; else only `open`; then snooze | yes |
| Several questions, or several options to tick | `open` | no |
| A merge ask: brief says low risk, CI green on the head | Merge, Not now, Look first | no |
| Any other merge ask (medium or high risk, or no brief) | Look first, Not now | no |
| A tool approval, a Run card, anything as root | `open` | no |
| Finished | Settle when the thread offers it, `open` | yes |
| Failed, blocked, a summary | `open` | no |

**The risk is the agent's word.** A brief can be wrong, and an agent could write "low" to get the button. What bounds it is that the owner still presses, sees the risk and what changes, and that CI is green on that head. The front, not the client, decides whether Merge is offered, and refuses a `merge` it did not offer.

**Never a part as if it were the whole.** A client that has room for fewer actions than it got shows none of the answers rather than some of them, and offers `open` and the reply.

### 3. Who may act

- **An action needs an unlocked screen.** The Mac marks every action that writes `authenticationRequired` and also checks the lock itself. Linux refuses while logind's `LockedHint` is true. `LockedHint` false proves nothing: Sway's and Hyprland's lockers do not set it. There the lock screen itself is the guard, because it covers the notifications.
- **While the screen is known to be locked** a new notification shows `private` ("Something waits for you") and no action. After the unlock it gets its real text, with no second alert.
- **A read-only client** gets `locked` for a write. The app is the client its window signed in as, so the switch holds for its notifications too. Snooze is `view` and works.
- **Always in the app:** Run cards, root, tool approvals, and every change of trust.
- **Not a new hole, stated plainly:** the owner socket is open to every process of the owner's user, agents included, and `/session/once` already gives such a process a full session (0028 (6)). An action over the same socket adds nothing to that. Each one is logged with `via: notification` and the device.

### 4. The Linux app

- **Notifications stay on `org.freedesktop.Notifications`**, on one connection that lives as long as the app: GNOME drops an app's notifications when its sender goes. Version 2 of the portal is not used: neither GNOME nor Plasma delivers its reply or its lock-screen hint today.
- **What the server can do** is read from `GetCapabilities` at start and when the name changes owner:

| Server | Buttons | Reply |
|---|---|---|
| Plasma and Quickshell shells that turn it on | all | in the notification (`inline-reply`, `NotificationReplied`) |
| swaync | all | says it can even when it is off, so a Reply button that opens the card is there too |
| GNOME | 3 at most, more are dropped in silence | none: Reply opens the card |
| mako, dunst | none are drawn | none: the click opens the card, as today |

- **The list** is the tray's menu, in plain lines ("Answer: …", "Merge: …"), because a StatusNotifierItem menu holds nothing else. The item's status is `NeedsAttention` while the count is over zero, and its icon carries the count.
- **Quick entry** is a small GTK window, not Chromium, so it opens at once. With layer-shell it lies above other windows; without it (GNOME) it is a normal window that asks for focus with the press's activation token.
- **The key.** The app registers it through the GlobalShortcuts portal where there is one (GNOME, KDE; Hyprland and niri with a line of the owner's own). Sway has none: `fyr-desktop -quick` opens it in the running app, and Settings shows the line to add to the config.

### 5. The Mac app

- **Two buttons show**, the rest are in the notification's Options menu, so the order of `actions` matters. macOS wants categories registered before use: the shell registers one per set of actions.
- **The list** is a popover on the menu-bar item, with the row's title and its subject. The rest of the menu stays in it.
- **Quick entry** is an `NSPanel` that does not activate the app. The key is Control-Option-Space by default, registered with `RegisterEventHotKey`, and can be changed or turned off. No double-tap of a modifier: that needs the Accessibility permission.
- **With today's certificate** all of this should work without an entitlement. Two things must not be tried without a Developer ID: the time-sensitive entitlement (without a profile macOS is expected to stop the app at launch) and App Intents (they are listed and then do not run).

### 6. Never interrupt (U26)

- The quick window and the list open only from the owner's press. Closing the quick window keeps the text.
- A withdrawn or replaced notification makes no sound and takes no focus. A refused press changes the text of that notification; it opens nothing.
- Quiet hours, presence, hidden projects and finished threads are decided in the front before an offer is made, as today.

### 7. Android

The owner left this question open, so this is a direction and starts nothing. By its source, Chrome shows two actions or a typed reply for an installed web app, so the same offer can reach the phone through the service worker first (after a test on a real phone). The web gives no way to demand an unlock for a button, and new phones are read-only, so there most writes open the app. A native app would be a thin shell around the web client, with Web Push to the app itself or UnifiedPush and no relay. Before a first release it needs a decision on Google's developer verification, which is to cover apps from outside the store during 2027.

**The difference between desktop and phone** until then: the phone's notifications only open the thread, because the service worker's offer is a slice of its own.

## Amended while slice 3 was built

What was seen, and where (`macos/spike/notify`, V0.mac-offers). GitHub's Mac ran macOS 15.8.3 with a desktop but nobody at it; it shows no question for the notification permission, so it says nothing about notifications.

| Question | GitHub's Mac | A real Mac with its owner |
|---|---|---|
| Which buttons show, in both alert styles, with 2, 3 and 5 actions | not seen | open |
| An action and a reply on a locked screen, with and without `authenticationRequired` | not seen | open |
| Does a replaced notification alert again, as active and as passive | not seen | open |
| Do `com.apple.screenIsLocked` and `screenIsUnlocked` still come | not seen | open |
| Does `RegisterEventHotKey` with Control-Option-Space ask for a permission | no: it registered, the press came, and the app had no Accessibility permission | open |

The app is built so that a bad answer costs comfort, not safety: it looks at the lock itself before it sends, it looks again every 3 s while a notification waits for its words, and a replaced notification is `passive` and has no sound. macOS uses Control-Option-Space for "select the next input source" too, which matters with more than one keyboard layout; the key's window says so.

**On 1 January 2027, on a real Mac.** The installed app had updated itself to the newest release. Two questions were sent, with two and three answers, and both were answered; whether that was on the notification or in Fyr was not noted. The owner then took the rest as good without trying it, so "open" in the table still means that nobody has seen it. The questions come back if a notification on the Mac does something odd; `macos/spike/notify` answers them in a few minutes.

## Not now

| What | Why |
|---|---|
| Widgets, Shortcuts and Spotlight actions, Live Activities, alerts through Focus on the Mac | need, or probably need, a paid Apple membership. The owner said not now; asked again when widgets are next |
| Progress of a long run in a notification | Linux has no way that all servers share; macOS has no field for it. The list says how many threads work |
| Before and after pictures | Plasma shrinks them to 256 px; a merge that needs a look opens the app |
| A native Android client, screen by screen | a second client to keep in step |
| `fyr://` links, sharing into a thread, search from the launcher, a thread in its own window | the releases after this one |

## Order of work

| Slice | What | Depends on |
|---|---|---|
| 1 | The contract: offers, withdraw, waiting, act, quick entry, the host's check of the head, the classes and `docs/API-v0.md` | – |
| 2 | Linux: buttons and reply per server, the list, quick entry and its key | 1 |
| 3 | Mac: the same | 1, and a Mac to test on |
| 4 | The phone's web app: the same offer through the service worker | 1, and a test on a phone |

**On a real Mac, before slice 3 is built on:** which buttons show in both alert styles; an action and a reply while locked, with and without `authenticationRequired`; whether a replaced notification alerts again; whether the lock notification still comes. **Before the release:** the whole of slice 3 from an installed, signed build.

## The owner's answers

| Asked | Recommended | Owner |
|---|---|---|
| What the first release holds | notifications and the list, quick entry after | **quick entry too** |
| Which merges a notification may approve | low risk only | **low risk only** |
| A paid Apple membership | not now | **not now** |
| Android | a better web app first, then a thin app | left open |

## Amended while slice 1 was built

`docs/API-v0.md` ("Native apps") has the wire format. It differs from section 1 in this:

- **`POST /push/native` also takes `cookie`** and answers `signedIn`: "the app is the client its window signed in as" needs the app to say which. An app tied to no client gets `locked` for every press.
- **A sixth code, `unsure`**: the press was sent and no answer came. `offline` promises that nothing was sent, which nobody knows then.
- **`action: "reply"`** carries the typed text. The ids of the other actions are in the API page.
- **The head is part of the decision's id** (`<id>@<head>`) in the command to the host, so that a host that does not know it refuses.
- **A `waiting` row may have `url`**: a workspace that asks something of its own is a row of Your move too.
- **`POST /quick/thread` also takes `endpoint`** (which app asks, so that the read-only switch holds) and answers as a press does, with the new thread's `ref`.
- **`POST /push/native` takes `quiet: true`** (V0.native-quiet-device): turning notifications off removed the device, and with it the endpoint that `waiting` and quick entry need. A quiet device keeps both and gets no notification.
- **A closed notice is kept for a day**, so that a late press hears how the thing was handled.

## Sources

Read on 31 Dec 2026; not tested on a device. [Desktop Notifications 1.3](https://specifications.freedesktop.org/notification/latest-single/), [Plasma's server](https://raw.githubusercontent.com/KDE/plasma-workspace/master/libnotificationmanager/server_p.cpp), [GNOME's daemon](https://gitlab.gnome.org/GNOME/gnome-shell/-/raw/main/js/ui/notificationDaemon.js), [swaync's](https://raw.githubusercontent.com/ErikReider/SwayNotificationCenter/main/src/notiDaemon/notiDaemon.vala), [the notification portal](https://raw.githubusercontent.com/flatpak/xdg-desktop-portal/main/data/org.freedesktop.portal.Notification.xml), [layer-shell support](https://wayland.app/protocols/wlr-layer-shell-unstable-v1), [notification categories on macOS](https://developer.apple.com/documentation/usernotifications/unnotificationcategory), [provisioning profiles, TN3125](https://developer.apple.com/documentation/technotes/tn3125-inside-code-signing-provisioning-profiles), [Chrome's notification actions](https://chromium.googlesource.com/chromium/src/+/HEAD/third_party/blink/renderer/modules/notifications/notification_action.idl), [Android developer verification](https://developer.android.com/blog/posts/android-developer-verification-2027).
