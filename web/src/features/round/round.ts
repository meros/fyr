// V0.round (decision 0050): the Round over Your move, one card at a time. Pure: which card a thread has, the order, what
// an arrival or an answer does to it, and what a key means. app-round.tsx holds it, round-ui.tsx draws it.

import { currentDecision } from "../../api/decode.ts";
import { briefView } from "../thread/decision.ts";
import { goalAsk, type Goal } from "../goals/goals.ts";
import { homeNeeds } from "../inbox/home.ts";
import { rowNeed } from "../thread/offers.ts";
import { dockRun } from "../thread/runcard.ts";
import { decisionSensitive } from "../changes/sensitive.ts";
import type { Thread } from "../../state/types/thread.ts";
import { decisionGitHubMerge } from "../changes/workflow-scope.ts";

/** What a card asks for. A new kind is one reader here and one body in round-ui.tsx. "merges" has no reader: it is
 *  several merge decisions on one card (V0.round-merges). */
export type RoundKind = "finish" | "check" | "merges" | "decision" | "failed" | "run" | "merge" | "settle" | "blocked";

/** In the host's order (SPEC 6.2a): the first that has something is the thread's card. Each gives the id of the record
 *  behind the card, so another question, or another head, is another card; null: not this kind. */
const READERS: readonly [RoundKind, (t: Thread) => string | null][] = [
  // V0.goals-client: what a goal asks itself (goals.ts goalAskRows): to finish it, or a check only the owner can tell.
  ["finish", (t) => (t.goal && goalAsk(t.goal)?.kind === "finish" ? "" : null)],
  ["check", (t) => (t.goal ? (goalAsk(t.goal)?.point?.id ?? null) : null)],
  ["decision", (t) => (t.attention.state === "asking" ? (currentDecision(t)?.id ?? null) : null)],
  ["failed", (t) => (t.attention.state === "failed" ? (t.failure?.at ?? "") : null)],
  ["run", (t) => (t.attention.word === "Run" ? (dockRun(t)?.o.id ?? null) : null)],
  ["settle", (t) => (t.attention.group === "settle" && t.settleAsk ? t.settleAsk.at : null)],
  [
    "merge",
    (t) => {
      const n = t.attention.group === "approve" ? rowNeed(t) : null;
      return n?.need.cause === "ready" && n.need.head ? `${n.change.id}@${n.need.head}` : null;
    },
  ],
  ["blocked", () => ""],
];

export interface RoundCard {
  kind: RoundKind;
  key: string;
}

/** The card of a thread in Your move, or null when it needs nothing. */
export function roundCard(t: Thread): RoundCard | null {
  if (t.attention.section !== "needs") return null;
  for (const [kind, read] of READERS) {
    const id = read(t);
    if (id !== null) return { kind, key: `${kind}:${t.id}:${id}` };
  }
  return null;
}

/** The goal each thread is in. */
export type GoalOf = ReadonlyMap<string, Goal>;
const NO_GOALS: GoalOf = new Map();

/** What a round keeps together, so one context loads once: the open goal (V0.goals-client), else the project. */
export function roundGroup(t: Thread, goalOf: GoalOf = NO_GOALS): string {
  const g = t.goal ?? goalOf.get(t.id);
  return g && !g.finishedAt ? g.id : t.projectId || t.project || "";
}

/** The goals whose Finish card is among `rows`. */
export const finishing = (rows: readonly Thread[]): ReadonlySet<string> => new Set(rows.flatMap((t) => (t.goal && roundCard(t)?.kind === "finish" ? [t.goal.id] : [])));

/** V0.goals-client: a goal's Finish card stands for its threads' settle offers; without that card (Not yet, or the All
 *  threads view) they stand for themselves. */
export function finishCovers(t: Thread, goalOf: GoalOf, finish: ReadonlySet<string>): boolean {
  const g = t.goal ? undefined : goalOf.get(t.id);
  return !!g && finish.has(g.id) && roundCard(t)?.kind === "settle";
}

/** V0.one-needs-count: what waits for the owner, in Your move's order: one entry per card a round started now would hold.
 *  Every number of Your move (the header, the rail, the badges, the window title, the status screen) is its length. */
export function yourMoves(threads: Thread[], goalOf: GoalOf = NO_GOALS): Thread[] {
  const finish = finishing(threads);
  return homeNeeds(threads).filter((t) => !finishCovers(t, goalOf, finish));
}

/** What a round asks, in its order: the groups as they first appear in Your move, Your move's order inside each. */
export function roundOrder(threads: Thread[], goalOf?: GoalOf): Thread[] {
  const groups = new Map<string, Thread[]>();
  for (const t of yourMoves(threads, goalOf)) {
    const g = roundGroup(t, goalOf);
    const list = groups.get(g);
    if (list) list.push(t);
    else groups.set(g, [t]);
  }
  return [...groups.values()].flat();
}

/** V0.round-merges: a merge that may stand on one card with others: the agent calls it low risk, and Fyr knows nothing
 *  that asks for a press of its own (a sensitive merge or path, another decision on the thread, a merge only GitHub can do). */
function mergesTogether(t: Thread): boolean {
  const d = roundCard(t)?.kind === "decision" ? currentDecision(t) : null;
  const v = d && t.decisions.length === 1 ? briefView(d) : null;
  return !!d && v?.says?.risk === "low" && !!v.says.what && !v.sensitive.length && !decisionSensitive(t, d) && !decisionGitHubMerge(t, d);
}

export interface RoundItem {
  key: string;
  thread: string;
  done: boolean;
  /** how many times the owner put it off */
  put: number;
  /** done, and the host has let it go since: if it comes back, it is asked again */
  away?: boolean;
  /** V0.round-merges: the card it shares with the others of this name */
  batch?: string;
  /** the owner left it out of the shared card's merge */
  out?: boolean;
  /** the owner's answer took it, so the shared card lists it as on its way */
  went?: boolean;
}

export interface Round {
  items: RoundItem[];
  /** the key of the card in view; null at the end */
  at: string | null;
  /** answers on their way to the host */
  sent: string[];
  /** V0.workspace-ux: when set, this round is scoped to a single workspace id */
  scope?: string;
}

/** A card put off this often waits at the end. */
const PUT_OFF = 2;

const item = (t: Thread): RoundItem[] => {
  const c = roundCard(t);
  return c ? [{ key: c.key, thread: t.id, done: false, put: 0 }] : [];
};

/** The next card from place `from` on, wrapping; null when every one is done or put off. */
function nextAt(items: RoundItem[], from: number, not?: ReadonlySet<string>): string | null {
  for (let k = 0; k < items.length; k++) {
    const i = items[(from + k) % items.length];
    if (!i.done && i.put < PUT_OFF && !not?.has(i.key)) return i.key;
  }
  return null;
}

/** V0.round-merges: the low-risk merges of one project (and one group) on one card, where the first of them was. Only a
 *  round's start does this: an arrival never joins a card. */
function withBatches(threads: Thread[], goalOf?: GoalOf): RoundItem[] {
  const name = (t: Thread) => JSON.stringify([roundGroup(t, goalOf), t.projectId || t.project || ""]);
  const sets = new Map<string, Thread[]>();
  for (const t of threads.filter(mergesTogether)) sets.set(name(t), [...(sets.get(name(t)) ?? []), t]);
  const placed = new Set<string>();
  return threads.flatMap((t) => {
    if (placed.has(t.id)) return [];
    const set = mergesTogether(t) ? sets.get(name(t))! : [];
    if (set.length < 2) return item(t);
    for (const x of set) placed.add(x.id);
    const items = set.flatMap(item);
    return items.map((i) => ({ ...i, batch: `merges:${items[0].key}` }));
  });
}

export function startRound(threads: Thread[], goalOf?: GoalOf, scope?: string): Round {
  const items = withBatches(roundOrder(threads, goalOf), goalOf);
  return { items, at: items[0]?.key ?? null, sent: [], ...(scope ? { scope } : {}) };
}

/** How many still wait, the one in view included. */
export function roundLeft(r: Round): number {
  return r.items.filter((i) => !i.done).length;
}

/** V0.round-merges: what the card in view lists when it holds several merges; empty for a card of one. */
export function roundBatch(r: Round): RoundItem[] {
  const b = r.items.find((i) => i.key === r.at)?.batch;
  const list = b ? r.items.filter((i) => i.batch === b && (!i.done || i.went)) : [];
  return list.length > 1 ? list : [];
}

function finish(r: Round, key: string, away?: boolean): Round {
  const i = r.items.findIndex((x) => x.key === key);
  const sent = r.sent.filter((k) => k !== key);
  if (i < 0) return { ...r, sent };
  const items = r.items.map((x) => (x.key === key ? { ...x, done: true, ...(away || x.away ? { away: true } : {}), ...(x.batch && r.sent.includes(key) ? { went: true } : {}) } : x));
  return { ...r, items, sent, at: r.at === key ? nextAt(items, i) : r.at };
}

/**
 * The host's news. `present` are the cards that wait now, `arrivals` those the owner's filters show, in order. A new one
 * goes last. One that is gone is done; the one in view then stays in view unless the owner's own answer took it
 * (`inView`: the owner is looking at it). The same round when nothing changed.
 */
export function syncRound(r: Round, present: ReadonlySet<string>, arrivals: Thread[], inView: boolean, goalOf?: GoalOf): Round {
  let out = r;
  const shown = new Set([r.at, ...roundBatch(r).map((i) => i.key)]);
  for (const i of r.items) {
    if (present.has(i.key) || i.away) continue;
    if (!i.done && shown.has(i.key) && inView && !r.sent.includes(i.key)) continue;
    out = finish(out, i.key, true);
  }
  const back = new Set(out.items.filter((i) => i.away && present.has(i.key)).map((i) => i.key));
  const known = new Set(out.items.map((i) => i.key));
  const add = roundOrder(arrivals, goalOf)
    .flatMap(item)
    .filter((i) => !known.has(i.key) || back.has(i.key));
  if (!add.length) return out;
  const adding = new Set(add.map((i) => i.key));
  return { ...out, items: [...out.items.filter((i) => !adding.has(i.key)), ...add] };
}

/** Not now: last in this round. With nothing else to ask, the end. What no longer waits (`gone`) is only left behind. */
export function notNow(r: Round, gone: ReadonlySet<string> = new Set()): Round {
  const place = r.items.findIndex((x) => x.key === r.at);
  if (place < 0) return r;
  const list = roundBatch(r);
  const keys = new Set(list.length ? list.filter((i) => !i.done).map((i) => i.key) : [r.items[place].key]);
  const rest = r.items.filter((i) => !keys.has(i.key));
  const from = r.items.slice(0, place).filter((i) => !keys.has(i.key)).length;
  const put = r.items.filter((i) => keys.has(i.key)).map((i) => (gone.has(i.key) ? { ...i, done: true, away: true } : { ...i, put: i.put + 1 }));
  const items = [...rest, ...put];
  return { ...r, sent: r.sent.filter((k) => !gone.has(k)), items, at: nextAt(items, from, keys) };
}

/** V0.round-merges: the owner leaves one merge of the shared card out, or takes it in again. */
export const leftOut = (r: Round, key: string, out: boolean): Round => ({ ...r, items: r.items.map((i) => (i.key === key ? { ...i, out } : i)) });

/** V0.round-merges: the shared card in view ends. What the host took, and what no longer waits (`gone`), is done; the
 *  rest are cards of their own from here, the first of them next. With nothing taken it is One at a time. */
export function leaveBatch(r: Round, took: readonly string[], gone: ReadonlySet<string> = new Set()): Round {
  const list = roundBatch(r);
  const names = new Set([...list, ...r.items.filter((i) => took.includes(i.key))].map((i) => i.batch).filter(Boolean));
  const ended = (i: RoundItem) => names.has(i.batch);
  const place = r.items.findIndex((i) => i.key === r.at);
  const items = r.items.map((i) => {
    if (!ended(i)) return i;
    const { batch: _b, out: _o, went: _w, ...x } = i;
    return took.includes(i.key) ? { ...x, done: true } : gone.has(i.key) ? { ...x, done: true, away: true } : x;
  });
  const left = r.items.find((i) => ended(i) && !i.done && !took.includes(i.key) && !gone.has(i.key));
  const inView = list.length > 0 || (place >= 0 && ended(r.items[place]));
  const at = inView ? (left?.key ?? nextAt(items, place)) : r.at;
  return { ...r, items, at, sent: r.sent.filter((k) => !r.items.some((i) => i.key === k && ended(i))) };
}

/** Go on from the end with what was put off or came since. */
export function goOn(r: Round): Round {
  const items = r.items.map((i) => (i.put ? { ...i, put: 0 } : i));
  return { ...r, items, at: r.at ?? nextAt(items, 0) };
}

/** The owner's answer leaves; `roundAnswered` when the host took it, `roundRefused` when it did not. */
export const roundSent = (r: Round, key: string): Round => (r.sent.includes(key) ? r : { ...r, sent: [...r.sent, key] });
export const roundAnswered = (r: Round, key: string): Round => finish(r, key);
export const roundRefused = (r: Round, key: string): Round => (r.sent.includes(key) ? { ...r, sent: r.sent.filter((k) => k !== key) } : r);

/** A stored round, or undefined for anything else. What was on its way is not known after a reload. */
export function decodeRound(v: unknown): Round | undefined {
  const r = v as Partial<Round> | null;
  if (!r || typeof r !== "object" || !Array.isArray(r.items)) return undefined;
  const ok = r.items.every((i) => i && typeof i.key === "string" && typeof i.thread === "string" && typeof i.done === "boolean" && typeof i.put === "number");
  if (!ok) return undefined;
  const at = r.items.some((i) => i.key === r.at) ? (r.at as string) : null;
  const scope = typeof r.scope === "string" && r.scope ? r.scope : undefined;
  return { items: r.items, at, sent: [], ...(scope ? { scope } : {}) };
}

/** A press this soon after a card appeared was meant for the one before it (a double click on Merge). */
export const PRESS_GRACE_MS = 500;

/** What a key does in a round: `press` clicks the card's button with that number, `ask` goes to the question card,
 *  `pass` is the app's, `none` does nothing (the list's keys must not act on a thread that is not in view). */
export type RoundKey = { do: "press"; n: string } | { do: "later" | "thread" | "back" | "ask" | "pass" | "none" };

const PASS = new Set(["c", "g", "/", "?", "\\"]);

export function roundKey(
  e: { key: string; shift?: boolean; repeat?: boolean },
  /** `card`: one is in view; `ready`: it has shown long enough and still waits; `questions`: how many, 0 for no question */
  s: { card: boolean; ready: boolean; questions: number },
): RoundKey {
  const k = e.key;
  if (k === "Escape" && !e.shift) return { do: "back" };
  if (PASS.has(k)) return { do: "pass" };
  if (!s.card) return k === "Tab" ? { do: "pass" } : { do: "none" };
  if (!e.repeat) {
    if (k === "s") return { do: "later" };
    if (k === "t") return { do: "thread" };
    if (s.ready) {
      if (/^[0-9]$/.test(k)) return { do: "press", n: k };
      if (s.questions && (k === "Enter" || (e.shift && (k === "S" || k === "Escape")))) return { do: "ask" };
      if (s.questions > 1 && (k === "Tab" || k === "ArrowLeft" || k === "ArrowRight")) return { do: "ask" };
    }
  }
  return k === "Tab" ? { do: "pass" } : { do: "none" };
}
