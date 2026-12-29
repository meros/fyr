# V0.linked-quota: an account linked across hosts has one quota, and a pick keeps the account when the host changes

→ Decision 0056 (slice 2, #499), SPEC 3.16. *Builds on V0.provider-link. Amends V0.127 (2) (the same id on two hosts was always two quotas), V0.usage-quota (one card per host's account).*

**The situation** (`docs/INFORMATION.md`): *A look at the status page*, and picking what runs a thread. The owner asks how much is left. An account on two hosts answered twice, often with two different figures, because each host reads at its own time.

1. **One quota per account.** The front's list still has each host's reading; the client joins those of a linked account (`web/src/features/providers/linked.ts`). It shows the first fresh reading in the owner's host order, else the first with figures, else the first host's own words. A host that reads later adds no entry. With every host offline nothing shows, as for any provider. The name is the one on the first host.
2. **Out on one is out on all.** The latest reset any host knows holds for the account.
3. **Each host's own word stays where it matters.** A provider's Ready or Login expired badge, and the reset a thread waits for, are what that host read.
4. **A pick keeps the account.** Another host in New thread, and a hand over to another host, start on the account's provider there, whatever its id. A host without the account does not offer it.
5. **Load counts once.** New thread's balance counts the account's threads on every host.
6. **Usage.** The account is one card and one row that name its hosts, and one share of its quota.
7. **Logins that differ.** When two hosts say they are signed in to different accounts, each has its own quota and choice again. The link stays until the owner unlinks.
8. **A picker's figure is its host's.** With several hosts, the quota beside a provider in a picker could be another host's with the same id. It names the host now.

Without a link everything is as before, but for (8).

Tests: `web/test/linked-quota.test.ts`.
