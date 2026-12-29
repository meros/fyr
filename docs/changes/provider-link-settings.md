# V0.provider-link-settings: Settings shows an account on several hosts as one provider, and links and unlinks it

→ Decision 0056 (slice 3, #499), SPEC 3.16. *Builds on V0.provider-link, V0.linked-quota. Amends V0.host-tabs (a linked provider is listed above the tabs), V0.settings-ia (the count of providers on the Settings nav).*

**The situation** (`docs/INFORMATION.md`): looking after the logins. The owner asks which accounts they have, where each one works, and what needs a login. One account on two hosts read as two providers with one name.

1. **One row.** "On several hosts", above the host tabs, has one row per linked account: its name, its hosts, its quota. A host that needs a login or is offline is named on it, and the row then opens that host's part.
2. **A pointer under the tab.** A linked provider's line under its host says "Listed above, with host-b", and nothing more unless its login is missing there, which the tab's count is about.
3. **Its page** starts with its hosts: each one's login state and models. A press on one shows its part, and Back still goes to the list. Unlink is there: the providers stand alone again, and no login, model or thread changes.
4. **The offer.** Two providers of different hosts that say they are one account show there with a Link button. It is a row in Settings and nowhere else: no dialog, no count, no push (U26).
5. **By hand.** For a login that cannot say its account (a key, a token), the provider's page links it with one of the same kind on another host.
6. **A link some hosts did not store** says who has it, who has not and why, on the row that was pressed. The offer stays, to finish it.
7. **Logins that differ.** The account's row goes, each provider has its full row under its host, and its page says that the logins differ, beside Unlink.
8. **The count** on the nav counts an account once; each missing login still counts.

A front with one host, and a provider without a link, look as before.

Tests: `web/test/provider-links.test.ts`, `web/test/layout.e2e.mjs` (provider links, 1280, 390 and 320 px).
