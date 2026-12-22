# V0.readonly-default: a new phone starts read-only

→ decision 0042 Amendment 1 (2). Builds on V0.passkey-unlock, which lets a phone unlock writes by itself.

**Why.** A phone is the device most likely to be lost, borrowed or unlocked by someone else. Once a phone can unlock writes for 5 minutes with its own passkey, starting it read-only costs the owner one fingerprint and keeps a lost phone from doing anything it was not unlocked for.

1. **Which clients.** A new Android, iPhone or iPad client. The system is read from tailscaled (`Hostinfo.OS` in whois: `android`, `iOS`, `iPadOS`) when the phone came through the tailnet, else from the browser's name (`… on Android`, `… on iPhone`, `… on iPad`). Either can be faked, so the reading sets the default and nothing else. A computer starts full as before.
2. **When.** When the client is let in: an approval by code or in Settings → Sign-in (from a full device or the owner socket), or a sign-in link a full device or the owner socket made. Only a new client: one with no other session signed in here, none on another install (the roster says where it is signed in), and no switch made for it before. A client that exists keeps what it is, and so does a client the owner switched to full, whose next session joins it. The switch travels in the roster, so the phone is read-only on every host.
3. **It may set up its unlock at once.** The approval that let the phone in is the full client's allow of 0042 rule 4: the switch opens the phone's 10-minute window, and the lock mark offers Set up unlock. After the window, Allow unlock setup on its row opens it again.
4. **The machine's own sessions stay full.** A session the owner socket made (`fyr open`, and the desktop apps on the laptop and the Mac, which sign in that way) is never a new phone, whatever its browser says.
5. **The first device stays full.** The first device of an empty install is let in with no press (0030); it stays full, so the owner is never left with only a read-only device.
6. **Audit.** The default is a line `new-phone` in the audit trail, beside the `read-only` line of the switch.

Nothing changes for clients that exist, and nothing appears by itself while the owner types: the phone learns it is read-only from its state, as with a switch the owner made.

*Tests:* `internal/session` `TestANewPhoneStartsReadOnly`, `TestTheFirstDeviceStaysFull`, `TestAPhoneKnownElsewhereIsNotNew`, `TestTheMachinesOwnSessionsStayFull`; `internal/testkit/authtest` `TestAPasskeyUnlocksAReadOnlyPhoneOnEveryHost` (a new phone is read-only with its window open, on every host).

*Amended by V0.readonly-from-the-start: the switch is made in the step that lets the phone in, and a roster change at that moment no longer undoes it.*
