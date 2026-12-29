// V0.provider-link-settings, decision 0056: what Settings says and offers about one account on several hosts. Pure; the
// rows are in settings/settings-provider-link.tsx.
import type { HostId } from "../../state/hostid.ts";
import { linkedAccounts, type AccountMember, type LinkedAccount } from "./linked.ts";
import type { ProviderDTO } from "./providers.ts";

/** One host's part of Settings, as far as links need it. */
export interface LinkPart {
  host: { id?: HostId; label: string; online: boolean };
  providers: ProviderDTO[] | null;
}
export type ProviderMember = AccountMember<ProviderDTO>;
export type ProviderAccount = LinkedAccount<ProviderDTO>;

const named = (parts: readonly LinkPart[]) => parts.flatMap((d) => (d.host.id ? [{ id: d.host.id, name: d.host.label, online: d.host.online, providers: d.providers ?? [] }] : []));

export function providerAccounts(parts: readonly LinkPart[]): ProviderAccount[] {
  const hosts = named(parts);
  return linkedAccounts(Object.fromEntries(hosts.map((h) => [h.id, h.providers])), hosts);
}

/** How many providers the owner has: a linked account is one. */
export function providerCount(records: number, accounts: readonly ProviderAccount[]): number {
  return accounts.reduce((n, a) => n - (a.same ? a.members.length - 1 : 0), records);
}

/** The ref a link command names a host's provider by. */
export const providerRef = (m: { hostId: HostId; p: { id: string } }) => `${m.hostId}/${m.p.id}`;

/** "host-a, host-b and host-c" */
export function hostWords(names: readonly string[]): string {
  return names.length < 2 ? (names[0] ?? "") : `${names.slice(0, -1).join(", ")} and ${names.at(-1)}`;
}

/** Providers of two or more hosts that say they are signed in to the same account and are not linked yet. Only what the
 *  front can link now: hosts that are online, one provider each, and no two links to join. */
export function linkOffers(parts: readonly LinkPart[]): ProviderMember[][] {
  const accounts = providerAccounts(parts);
  const logins = new Map<string, ProviderMember[]>();
  for (const h of named(parts)) {
    if (!h.online) continue;
    const linkedFirst = [...h.providers].sort((a, b) => Number(!!b.link) - Number(!!a.link));
    for (const p of linkedFirst) {
      if (!p.loginId) continue;
      const list = logins.get(p.loginId) ?? [];
      if (list.some((m) => m.hostId === h.id)) continue; // a second login of one host to the account stays its own
      logins.set(p.loginId, [...list, { hostId: h.id, host: h.name, p }]);
    }
  }
  return [...logins.values()].filter((list) => {
    const links = new Set(list.flatMap((m) => (m.p.link ? [m.p.link] : [])));
    if (list.length < 2 || links.size > 1) return false;
    if (links.size === 1 && accounts.some((a) => links.has(a.link) && !a.same)) return false;
    return links.size === 0 || list.some((m) => !m.p.link);
  });
}

/** The providers of other hosts a provider can be linked with by hand, those that say they are the same account first:
 *  the same kind of login, not known to be another account, and what the front takes (an online host with no member
 *  yet, and no two links to join). */
export function linkCandidates(p: ProviderDTO, host: HostId | undefined, parts: readonly LinkPart[]): ProviderMember[] {
  const hosts = named(parts);
  const hostsOf = (link: string | undefined) => new Set(link ? hosts.filter((h) => h.providers.some((x) => x.link === link)).map((h) => h.id) : []);
  const mine = hostsOf(p.link);
  const sure = (m: ProviderMember) => !!m.p.loginId && m.p.loginId === p.loginId;
  return hosts
    .filter((h) => h.online && h.id !== host && !mine.has(h.id))
    .flatMap((h) => h.providers.map((x): ProviderMember => ({ hostId: h.id, host: h.name, p: x })))
    .filter(({ p: x }) => x.cli === p.cli && x.auth === p.auth && !(x.loginId && p.loginId && x.loginId !== p.loginId) && (!x.link || (!p.link && !!host && !hostsOf(x.link).has(host))))
    .sort((a, b) => Number(sure(b)) - Number(sure(a)));
}

/** Why a link is not whole, from the front's answer: who has it, who has not and why; null when every host stored it. */
export function linkFailure(result: unknown, hosts: readonly { id?: string; name: string; label: string }[]): string | null {
  const r = (result ?? {}) as { stored?: string[]; failed?: { host: string; error: string }[] };
  if (!r.failed?.length) return null;
  const name = (id: string) => hosts.find((h) => h.id === id)?.label ?? id;
  const why = r.failed.map((f) => `${f.error.includes(name(f.host)) ? "" : `${name(f.host)}: `}${f.error.replace(/\.$/, "")}`).join("; ");
  return `Stored on ${hostWords((r.stored ?? []).map(name)) || "no host"}, not on ${hostWords(r.failed.map((f) => name(f.host)))}. ${why}. Link again to finish it.`;
}
