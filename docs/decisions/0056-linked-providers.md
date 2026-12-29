# 0056 Linked providers: one account can be on several hosts, and each host keeps its own record

Date: 2026-12-29 · Status: **accepted** (#499) · Builds on 0015 (hosts, providers, models), 0016 (one owner per record), 0034 (linked projects), 0046 (provider policy) · Spec entries: V0.provider-link, then one per slice

**Context.** 0015 promised that one account on two hosts shows as one provider with one shared quota. Providers are per host, and that is right: a provider is a login, a key and a CLI on a machine. But the same account on two hosts is listed twice, and its quota is read and shown twice.

The quota identity of V0.44 does not solve it. It names where a login lies on its host (the folder, or the key's place and endpoint), so that two providers of *one host* share a reading. Across hosts it says nothing: two hosts with `~/.claude` have the same identity with two accounts, and one account in two folders has two.

**Decision.** A provider stays a record on one host. A record may carry a `link`; the records with one link are the **members** of one account, and the client shows them as one provider with the hosts it is on. A provider without a link does not change, and a link with one member shows as an ordinary provider.

| Question | Decision |
|---|---|
| Who writes a link | the front: `front.providerLink {refs}`, `front.providerUnlink {ref}`. Each host stores its own record's link with the host kind `provider.link` |
| Why kinds of their own | `provider.update` ignores what it does not know: an older host would answer OK and store nothing. A new kind gets "unknown action", and the reply says that the host needs an update |
| Online | every host a link command names. A link stored on some members only is valid; the reply names the hosts that stored it and those that failed, and linking again finishes it |
| Members per host | at most one, checked by the front and by the host |
| Per member | everything: name, folder, key, models, defaults, limits, policy entries, threads. Nothing is synced |
| Unlink | that record leaves. When one member is left it leaves too, so that two linked providers become two plain ones. No thread changes |
| Agents | no agent can link |

**Is it one account?** A Claude login's folder notes the account and organization it belongs to. The host sends `loginId`, the first 8 bytes of a SHA-256 over those two ids, with a provider that is ready. Both ids are random (version 4 UUIDs), so nobody can find them by trying likely values, as they could for an email address. The hash goes where the provider record goes, to the owner's own fronts and clients; it is in no log. The email, the token and the key are not part of it. A host sends no `loginId` for an API key, a stored login token, or a CLI that notes no such id.

- **At link time.** Two members that both have a `loginId` must have the same one, else the link is refused with both names. When one has none, the owner's word is enough. Two kinds of provider (another CLI, a login and a key) are never one account.
- **Offered, not done.** Two unlinked providers with one `loginId` on two hosts are offered as one, quietly in Settings → Providers. Fyr never links by itself.
- **A later sign-in to another account.** The link stays, because a link is the owner's; Fyr says it no longer holds. As long as the members' ids differ, each member is shown with its own quota, as if it were not linked, and the provider's page says that the logins differ, with Unlink beside it. When the ids agree again, it is one again.

**One quota.** The client merges the hosts' readings, one entry per link:

1. The first online member, in the owner's host order, whose reading is fresh: it has figures, and is neither stale nor failed.
2. Else the first online member that has figures, shown as old, as today.
3. Else the first online member's own words for why there is none.
4. With every member offline there is no reading, as for a provider on one offline host today.

An account that a host found out of quota is out for every member, until the latest such time. Runs on every host count as the account's load when New thread picks a provider.

**A thread** runs on the member on its own host. A host without a member does not offer the account.

**Policies stay per host** (0046). A project's Primary and Fallback entries name a host's own provider ids, and the host picks for the threads its agents start from its own readings and its own threads: another host's load reaches it only through the account's quota.

**Slices.** (1) The record, the host kind and the front commands. (2) One quota and one member in every place that shows or picks a provider. (3) Settings → Providers: one row per account, its page, link, unlink and the offer.

**Not in scope.** Moving a login or a key between hosts, syncing names, models or policies, sharing one quota reading between hosts so that only one of them asks the provider.
