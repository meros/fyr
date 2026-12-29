# V0.provider-link: a provider record can be linked with the same account's records on other hosts

→ Decision 0056 (slice 1, #499), SPEC 3.16. *Builds on V0.211 (`front.projectLink`), V0.front-live-copy.*

One account on two hosts is two providers with two quotas, and nothing could say that they are one. This is the record and the commands; no client shows a link yet.

1. **The record.** A provider may carry `link`. The host kind `provider.link {id, link}` stores or clears it and changes nothing else; it refuses a second provider of the host in the same link.
2. **The commands.** `front.providerLink {refs}` joins 2 to 16 providers of different hosts, into the link one of them has or a new one. `front.providerUnlink {ref}` takes one out, and the last one left with it. Every host named has to be online. A host that fails is named with its reason in `failed`, an older one as "needs an update of Fyr to link providers".
3. **Different accounts.** `loginId` on a ready Claude login is a one-way hash of the account's and organization's random ids. Two that differ are refused; a host that cannot say it leaves it to the owner.
4. **The front's copy.** A host's stream carries no providers, so the front puts a stored link into its copy and sends the clients the list. A read of the providers that was under way at that time is dropped, and the next one reads again.

Tests: `internal/provider/link_test.go`, `internal/front/providerlink_test.go`.
