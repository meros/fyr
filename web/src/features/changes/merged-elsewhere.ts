// V0.merged-card-goes: a PR somebody merged (or closed) on GitHub while its merge card was on screen. The card says so
// before it goes, a press on Merge that comes too late ends well, and coming back to Fyr reads the PRs of the merge cards
// on screen. Desktop and phone read it here.

import type { Api } from "../../api/contract.ts";
import type { HostId } from "../../state/hostid.ts";
import type { Change } from "../../state/types/change.ts";
import type { CommandReply } from "../../state/types/state.ts";
import type { Decision, Thread } from "../../state/types/thread.ts";

type Rec = Pick<Thread, "changes" | "decisions">;

const isMerge = (d: Decision | null | undefined): d is Decision => d?.kind === "effect" && d.effect?.action === "pr.merge";

/** The change a merge ask is about. */
function askChange(t: Pick<Thread, "changes">, d: Decision): Change | undefined {
  const args = (d.effect?.args ?? {}) as Record<string, unknown>;
  return t.changes.find((c) => c.id === args.change || (!!c.pr?.url && c.pr.url === args.pr));
}

export interface MergedElsewhere {
  /** the ask that closed */
  id: string;
  /** "#12", or "The PR" */
  ref: string;
  merged: boolean;
}

function endOf(id: string, c: Change | undefined): MergedElsewhere | null {
  const merged = c?.pr?.state === "MERGED";
  if (!merged && c?.pr?.state !== "CLOSED") return null;
  return { id, ref: c?.pr?.number ? `#${c.pr.number}` : "The PR", merged };
}

/** Why the merge ask d no longer waits: its PR ended on GitHub. Null while it is open, and for any other card. */
export function mergedElsewhere(d: Decision | null | undefined, t: Rec | null | undefined): MergedElsewhere | null {
  if (!isMerge(d) || !t || t.decisions.some((x) => x.id === d.id)) return null;
  return endOf(d.id, askChange(t, d));
}

export const mergedElsewhereText = (m: MergedElsewhere) => (m.merged ? `${m.ref} is already merged on GitHub.` : `${m.ref} was closed on GitHub. There is nothing to merge.`);

// ---- a press that comes too late ----

/** The change a command would merge, or undefined for any other command. */
export function pressedMerge(t: Rec | undefined, action: string, args: Record<string, unknown> | undefined): string | undefined {
  if (!t) return undefined;
  if (action === "thread.answer") {
    const d = args?.allow === true ? t.decisions.find((x) => x.id === args.decisionId) : undefined;
    return isMerge(d) ? askChange(t, d)?.id : undefined;
  }
  if (action === "action.run") {
    const c = t.changes.find((x) => x.id === args?.on);
    return c?.offers?.some((o) => o.id === args?.action && o.effect === "pr.merge") ? c.id : undefined;
  }
  if (action === "pr.merge") return t.changes.find((c) => (args?.pr ? c.pr?.url === args.pr : args?.change ? c.id === args.change : false))?.id;
  return undefined;
}

/** The host's refusals that can mean the PR ended while the press was on its way. */
const TOO_LATE = /already merged|not open|nothing to answer|no open decision|action changed/i;
/** How long such a refusal waits for the host's news of the PR to reach this page. */
export const NEWS_WAIT_MS = 1500;
const NEWS_STEP_MS = 100;

interface Witness {
  thread(id: string): Thread | undefined;
  notify(text: string): void;
}

let witness: Witness | null = null;
/** The app's threads and its toast, for `mergesEndWell`; null when the app goes. */
export function setMergeWitness(w: Witness | null): void {
  witness = w;
}

/** The Api whose Merge, pressed anywhere, ends well on a PR that is already merged or closed: the owner reads that in
 *  plain words and the press counts as taken. Any other refusal comes back as it is. */
export function mergesEndWell(api: Api, sleep = (ms: number) => new Promise<void>((r) => setTimeout(r, ms))): Api {
  const command: Api["command"] = async (host: HostId, action, id, args): Promise<CommandReply> => {
    const change = id ? pressedMerge(witness?.thread(id), action, args) : undefined;
    const r = await api.command(host, action, id, args);
    if (r.ok || !id || !change || !TOO_LATE.test(r.error ?? "")) return r;
    for (let waited = 0; ; waited += NEWS_STEP_MS) {
      const end = endOf("", witness?.thread(id)?.changes.find((c) => c.id === change));
      if (end) {
        witness?.notify(mergedElsewhereText(end));
        return { ...r, ok: true, error: undefined };
      }
      if (waited >= NEWS_WAIT_MS) return r;
      await sleep(NEWS_STEP_MS);
    }
  };
  return Object.assign(Object.create(api) as Api, { command });
}

// ---- reading the PRs of the merge cards on screen ----

/** One PR is not asked for again within this, whatever the owner does. */
export const READ_GAP_MS = 15_000;
/** GitHub may still be merging when the owner comes back: the cards that still wait are read once more. */
export const READ_AGAIN_MS = 10_000;
/** A window that lost the focus for less than this was not left for GitHub. */
export const AWAY_MIN_MS = 1500;
/** The most PRs one return reads. */
export const READ_MAX = 12;

export interface MergeCard {
  /** the PR on its host */
  key: string;
  thread: string;
  change: string;
  /** when the host last read the PR, ISO */
  checkedAt?: string;
}

/** The merge cards among the threads on screen, one per PR and host: the first ones first. */
export function mergeCards(threads: readonly (Thread | null | undefined)[]): MergeCard[] {
  const out = new Map<string, MergeCard>();
  for (const t of threads) {
    if (!t || t.archivedAt) continue;
    const asked = new Set(t.decisions.filter(isMerge).map((d) => askChange(t, d)?.id));
    for (const c of t.changes) {
      if (!c.pr?.url || (c.pr.state ?? "OPEN") !== "OPEN") continue;
      if (!asked.has(c.id) && !(c.need?.cause === "ready" && !c.need.muted)) continue;
      const key = `${t.hostId} ${c.pr.url.toLowerCase()}`;
      if (!out.has(key)) out.set(key, { key, thread: t.id, change: c.id, checkedAt: c.pr.checkedAt });
    }
  }
  return [...out.values()];
}

/** The cards to read now: not read within READ_GAP_MS (`last` is when this page asked, by key), at most READ_MAX.
 *  `opened`: a card that came on screen is left alone when the host's own read is that fresh. */
export function dueReads(cards: readonly MergeCard[], last: ReadonlyMap<string, number>, now: number, opened = false): MergeCard[] {
  const fresh = (at: number | undefined) => at !== undefined && Number.isFinite(at) && now - at < READ_GAP_MS;
  return cards.filter((c) => !fresh(last.get(c.key)) && !(opened && c.checkedAt && fresh(Date.parse(c.checkedAt)))).slice(0, READ_MAX);
}
