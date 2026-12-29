// Decision 0056, V0.linked-quota: one account on several hosts. Each host keeps its own provider record; a link joins
// them. Pure, and the one place that says which records are one account: the quotas, the pickers, usage and Settings ask
// here.
import type { HostId } from "../../state/hostid.ts";
import type { Profile } from "../../state/types/project.ts";
import type { HostInfo } from "../hosts/hosts.ts";
import { hasData, type Quota, type QuotaMember } from "./quota.ts";

export interface AccountMember<P = Profile> {
  hostId: HostId;
  /** its host's name; the id when the front does not list the host */
  host: string;
  p: P;
}

export interface LinkedAccount<P = Profile> {
  link: string;
  /** one per host, in the owner's host order; at least two */
  members: AccountMember<P>[];
  /** the members that can say whose login they hold agree. When they do not, somebody signed in to another account
   *  since: each member then stands alone, as if it had no link, until they agree again or the owner unlinks */
  same: boolean;
}

/** Every link with members on two or more hosts, in the owner's host order. A link with one member is a plain
 *  provider. */
export function linkedAccounts<P extends Pick<Profile, "id" | "link" | "loginId"> = Profile>(byHost: Record<string, readonly P[]>, hosts: readonly Pick<HostInfo, "id" | "name">[] = []): LinkedAccount<P>[] {
  const names = new Map(hosts.flatMap((h) => (h.id ? [[h.id as string, h.name] as const] : [])));
  const order = [...names.keys(), ...Object.keys(byHost).filter((id) => !names.has(id))];
  const links = new Map<string, AccountMember<P>[]>();
  for (const id of order)
    for (const p of byHost[id] ?? []) if (p.link) links.set(p.link, [...(links.get(p.link) ?? []), { hostId: id as HostId, host: names.get(id) ?? id, p }]);
  return [...links]
    .filter(([, members]) => new Set(members.map((m) => m.hostId)).size > 1)
    .map(([link, members]) => ({ link, members, same: new Set(members.flatMap((m) => (m.p.loginId ? [m.p.loginId] : []))).size < 2 }));
}

/** The account a host's provider is a member of; none when it stands alone. */
export function accountOf<P extends { id: string }>(accounts: readonly LinkedAccount<P>[], host: HostId | undefined, profile: string): LinkedAccount<P> | undefined {
  return accounts.find((a) => a.same && a.members.some((m) => m.hostId === host && m.p.id === profile));
}

/** The provider that is the same account on another host; none when that host has no member. */
export function memberOnHost(accounts: readonly LinkedAccount[], host: HostId | undefined, profile: string, on: HostId | undefined): Profile | undefined {
  return accountOf(accounts, host, profile)?.members.find((m) => m.hostId === on)?.p;
}

const fresh = (q: Quota) => hasData(q) && !q.stale && !q.error;

/** One entry per account. The hosts' readings come in the owner's host order, from the hosts that are online: the first
 *  fresh one shows, else the first with figures, else the first one's own words. An account one host found out of quota
 *  is out on all of them. What each host read stays in `on`. */
export function mergeQuotas(list: readonly Quota[], accounts: readonly LinkedAccount[]): Quota[] {
  const done = new Set<LinkedAccount>();
  return list.flatMap((q) => {
    const a = accountOf(accounts, q.hostId, q.profile);
    if (!a) return [q];
    if (done.has(a)) return [];
    done.add(a);
    const on: QuotaMember[] = a.members.map((m) => ({ hostId: m.hostId, host: m.host, profile: m.p.id, own: list.find((x) => x.hostId === m.hostId && x.profile === m.p.id) }));
    const read = on.flatMap((m) => (m.own ? [m.own] : []));
    const best = read.find(fresh) ?? read.find(hasData) ?? read[0];
    const out = read.flatMap((x) => (x.outUntil ? [x.outUntil] : [])).sort((x, y) => Date.parse(y) - Date.parse(x))[0];
    return [{ ...best, ...(out ? { outUntil: out } : {}), on }];
  });
}
