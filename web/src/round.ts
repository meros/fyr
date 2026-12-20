// V0.round (decision 0050): the Round over Your move, one card at a time. Pure: which card a thread has, the order, what
// an arrival or an answer does to it, and what a key means. app-round.tsx holds it, round-ui.tsx draws it.

import { currentDecision } from "./decode.ts";
import { homeNeeds } from "./home.ts";
import { rowNeed } from "./offers.ts";
import { dockRun } from "./runcard.ts";
import type { Thread } from "./types.ts";

/** What a card asks for. A new kind is one reader here and one body in round-ui.tsx. */
export type RoundKind = "decision" | "failed" | "run" | "merge" | "settle" | "blocked";

/** In the host's order (SPEC 6.2a): the first that has something is the thread's card. Each gives the id of the record
 *  behind the card, so another question, or another head, is another card; null: not this kind. */
const READERS: readonly [RoundKind, (t: Thread) => string | null][] = [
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

/** What a round keeps together, so one context loads once: the project. Goals take its place here. */
export function roundGroup(t: Thread): string {
  return t.projectId || t.project || "";
}

/** What a round asks, in its order: the groups as they first appear in Your move, Your move's order inside each. */
export function roundOrder(threads: Thread[]): Thread[] {
  const groups = new Map<string, Thread[]>();
  for (const t of homeNeeds(threads)) {
    const g = roundGroup(t);
    const list = groups.get(g);
    if (list) list.push(t);
    else groups.set(g, [t]);
  }
  return [...groups.values()].flat();
}

interface RoundItem {
  key: string;
  thread: string;
  done: boolean;
  /** how many times the owner put it off */
  put: number;
  /** done, and the host has let it go since: if it comes back, it is asked again */
  away?: boolean;
}

export interface Round {
  items: RoundItem[];
  /** the key of the card in view; null at the end */
  at: string | null;
  /** answers on their way to the host */
  sent: string[];
}

/** A card put off this often waits at the end. */
const PUT_OFF = 2;

const item = (t: Thread): RoundItem[] => {
  const c = roundCard(t);
  return c ? [{ key: c.key, thread: t.id, done: false, put: 0 }] : [];
};

/** The next card from place `from` on, wrapping; null when every one is done or put off. */
function nextAt(items: RoundItem[], from: number, not?: string): string | null {
  for (let k = 0; k < items.length; k++) {
    const i = items[(from + k) % items.length];
    if (!i.done && i.put < PUT_OFF && i.key !== not) return i.key;
  }
  return null;
}

export function startRound(threads: Thread[]): Round {
  const items = roundOrder(threads).flatMap(item);
  return { items, at: items[0]?.key ?? null, sent: [] };
}

/** How many still wait, the one in view included. */
export function roundLeft(r: Round): number {
  return r.items.filter((i) => !i.done).length;
}

function finish(r: Round, key: string, away?: boolean): Round {
  const i = r.items.findIndex((x) => x.key === key);
  const sent = r.sent.filter((k) => k !== key);
  if (i < 0) return { ...r, sent };
  const items = r.items.map((x) => (x.key === key ? { ...x, done: true, ...(away || x.away ? { away: true } : {}) } : x));
  return { items, sent, at: r.at === key ? nextAt(items, i) : r.at };
}

/**
 * The host's news. `present` are the cards that wait now, `arrivals` those the owner's filters show, in order. A new one
 * goes last. One that is gone is done; the one in view then stays in view unless the owner's own answer took it
 * (`inView`: the owner is looking at it). The same round when nothing changed.
 */
export function syncRound(r: Round, present: ReadonlySet<string>, arrivals: Thread[], inView: boolean): Round {
  let out = r;
  for (const i of r.items) {
    if (present.has(i.key) || i.away) continue;
    if (!i.done && i.key === r.at && inView && !r.sent.includes(i.key)) continue;
    out = finish(out, i.key, true);
  }
  const back = new Set(out.items.filter((i) => i.away && present.has(i.key)).map((i) => i.key));
  const known = new Set(out.items.map((i) => i.key));
  const add = roundOrder(arrivals)
    .flatMap(item)
    .filter((i) => !known.has(i.key) || back.has(i.key));
  if (!add.length) return out;
  const adding = new Set(add.map((i) => i.key));
  return { ...out, items: [...out.items.filter((i) => !adding.has(i.key)), ...add] };
}

/** Not now: last in this round. With nothing else to ask, the end. A card that no longer waits is only left behind. */
export function notNow(r: Round, gone = false): Round {
  const i = r.items.findIndex((x) => x.key === r.at);
  if (i < 0) return r;
  if (gone) return finish(r, r.items[i].key, true);
  const it = { ...r.items[i], put: r.items[i].put + 1 };
  const items = [...r.items.slice(0, i), ...r.items.slice(i + 1), it];
  return { ...r, items, at: nextAt(items, i, it.key) };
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
  return { items: r.items, at, sent: [] };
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
