// Decision 0044 (Keeper): the pure parts of Keeper on both fronts: the return card's lines and its decision on a row,
// the context a Your move row belongs to (V0.keeper-return-cards (3)), what an evidence chip opens, and the commands a
// lane proposal runs when the owner accepts it. Facts come from the host's records; the client only reads them.

import { ref } from "./hostfeed.ts";
import type { HostId } from "./hostid.ts";
import type { KeeperCard, KeeperDecision, KeeperLine, KeeperRef, Thread } from "./types.ts";

/** GET /api/keeper: a host's tracks, loose ends, brief and lane; V0.keeper-now: the Now card's exceptions, overview per
 *  project and ready to settle, counted from `anchor` (optional: an older host has none). */
export interface KeeperView {
  tracks: Track[];
  looseEnds: LooseEnd[];
  brief?: KeeperBrief | null;
  lane: KeeperMsg[];
  grants: Record<string, Grant>;
  seenAt?: string;
  seenFront?: string;
  anchor?: string;
  exceptions?: KeeperException[];
  projects?: KeeperProject[];
  settle?: KeeperSettle[];
  budget: { day: string; used: Record<string, number>; max: Record<string, number> };
}

/** V0.keeper-now: trouble a single row cannot show. Its button only opens a thread. */
export interface KeeperException {
  key: string;
  kind: "stack-fails" | "settled-conflict" | "settled-ci" | "settled-open" | "not-live" | string;
  title: string;
  text: string;
  small?: string;
  bad?: boolean;
  thread: string;
  button: string;
  threads: string[];
  project?: string;
  projectName?: string;
  inferred?: { text: string; at: string } | null;
}

export interface KeeperSettle {
  thread: string;
  title: string;
  project?: string;
  projectName?: string;
  reason: string;
  ready: boolean;
}

export interface KeeperItem {
  thread: string;
  title: string;
  pr?: string;
  url?: string;
  at: string;
}

export interface KeeperGoal {
  track: string;
  title: string;
  stage: Stage;
  threads: string[];
  titles: Record<string, string>;
  working?: string;
  activity?: string;
}

export interface KeeperProject {
  id: string;
  name: string;
  merged: KeeperItem[];
  notLive: KeeperItem[];
  goals: KeeperGoal[];
}

export type Grant = "watch" | "tidy" | "steer";
export const GRANTS: { id: Grant; label: string; hint: string }[] = [
  { id: "watch", label: "Watch only", hint: "Keeper only says where things stand" },
  { id: "tidy", label: "Tidy", hint: "Keeper may propose settle, snooze, pin, nudges and merges; you accept each" },
  { id: "steer", label: "Steer", hint: "Tidy, and Keeper may propose a plan of new threads for a goal" },
];

export type Stage = "exploring" | "building" | "review" | "landed" | "live" | "settled";

export interface Track {
  id: string;
  title: string;
  named?: boolean;
  stage: Stage;
  /** the host's own thread ids */
  threads: string[];
  changes?: { thread: string; id: string; title: string; phase: string; pr?: number; url?: string; checks?: string; after?: string }[];
  repos?: string[];
  facts?: KeeperLine[];
  line?: KeeperLine | null;
  startedAt: string;
  changedAt: string;
  picture?: string;
}

export interface LooseEnd {
  kind: "settled-open" | "stack-fails" | "not-live" | string;
  thread: string;
  track?: string;
  line: KeeperLine;
}

export interface KeeperBrief {
  kind: "return" | "morning" | "wrap";
  since: string;
  at: string;
  lines: KeeperLine[];
  more?: number;
  error?: string;
}

export interface KeeperStep {
  title: string;
  prompt: string;
  cwd: string;
}

export interface KeeperProposal {
  id: string;
  action: "settle" | "snooze" | "pin" | "nudge" | "merge" | "plan" | "join" | string;
  threads?: string[];
  /** V0.keeper-now: the titles of `threads`, in their order */
  titles?: string[];
  why: string;
  text?: string;
  plan?: KeeperStep[];
  track?: string;
  state?: "" | "accepted" | "declined";
}

export interface KeeperMsg {
  id: string;
  from: "owner" | "keeper";
  text?: string;
  track?: string;
  lines?: KeeperLine[];
  tracks?: string[];
  proposals?: KeeperProposal[];
  trackTitles?: string[];
  at: string;
  error?: string;
}

export const STAGE_LABEL: Record<Stage, string> = {
  exploring: "Exploring",
  building: "Building",
  review: "In review",
  landed: "Merged",
  live: "Live",
  settled: "Settled",
};

/** The card the thread view docks: a card the owner did not dismiss. A stale one still shows, marked, until the next. */
export function dockedCard(t: Pick<Thread, "keeper">): KeeperCard | null {
  const k = t.keeper;
  return k && !k.dismissed ? k : null;
}

/** A card's identity: a new return writes a new one. */
export function cardKey(k: KeeperCard): string {
  return `${k.run}:${k.for}:${k.at}`;
}

/** V0.keeper-return-cards (2): the card's one-line decision on the Your move row's second line, on both fronts: only a
 *  fresh card's, and never for a question (its own card says it). */
export function rowDecision(t: Pick<Thread, "keeper" | "attention">): string {
  const k = t.keeper;
  if (!k || k.stale || k.dismissed || !k.decision?.text) return "";
  if (t.attention.section !== "needs" || t.attention.group === "answer") return "";
  return k.decision.text;
}

/** What an evidence chip opens: a page (a PR, a check run), a file line in the thread's folder, a thread, a track. */
export type RefTarget = { kind: "url"; url: string } | { kind: "file"; path: string; line?: number } | { kind: "thread"; id: string } | { kind: "track"; id: string } | null;

export function refTarget(r: KeeperRef, host: string): RefTarget {
  switch (r.kind) {
    case "pr":
    case "check":
      return r.url ? { kind: "url", url: r.url } : null;
    case "diff":
    case "file":
      return r.path ? { kind: "file", path: r.path, line: r.line } : null;
    case "thread":
      return r.thread ? { kind: "thread", id: ref(host, r.thread) } : null;
    case "track":
      return r.id ? { kind: "track", id: r.id } : null;
  }
  return null;
}

/** A chip's words: the PR number, the check's name, `file.go:42`, the thread's title. */
export function refLabel(r: KeeperRef): string {
  if (r.kind === "diff" || r.kind === "file") {
    const base = (r.path ?? r.label).split("/").pop() ?? r.label;
    return r.line ? `${base}:${r.line}` : base;
  }
  return r.label;
}

/** The parts of a card in the order the design draws them, each with its heading; empty parts are left out. */
export function cardParts(k: KeeperCard): { key: string; head: string; lines: KeeperLine[] }[] {
  const out = [
    { key: "why", head: "Why it exists", lines: k.why ?? [] },
    { key: "did", head: "What it did", lines: k.did ?? [] },
    { key: "means", head: "What it means for the rest", lines: k.means ?? [] },
    { key: "look", head: "Worth your eyes", lines: k.look ? [k.look] : [] },
  ];
  return out.filter((p) => p.lines.length > 0);
}

/** The decision's button: its label, or the action's word. */
export function decisionLabel(d: KeeperDecision): string {
  if (d.label) return d.label;
  switch (d.action) {
    case "merge":
    case "decision":
      return "Merge";
    case "retry":
      return "Retry";
    case "settle":
      return "Settle";
    case "pr":
      return "Open PR";
  }
  return "Open";
}

/** V0.keeper-return-cards (3): the context of each thread: threads joined by a change group, a stack (a change's
 *  `after` naming another's id or key) or a change record they share sit in one, keyed by its oldest thread's id. The
 *  ↳ parent joins none: an agent starts a thread for a separate topic (V0.keeper-track-title (2)), as in the host's
 *  track builder. Read from the rows' own facts; a thread with none is its own context. */
export function contextKeys(threads: readonly Thread[]): Record<string, string> {
  const list = [...threads].sort((a, b) => a.createdAt.localeCompare(b.createdAt) || a.id.localeCompare(b.id));
  const idx = new Map(list.map((t, i) => [t.id, i]));
  const parent = list.map((_, i) => i);
  const find = (i: number): number => {
    while (parent[i] !== i) i = parent[i] = parent[parent[i]];
    return i;
  };
  const union = (a: string, b: string) => {
    const ia = idx.get(a);
    const ib = idx.get(b);
    if (ia === undefined || ib === undefined) return;
    const ra = find(ia);
    const rb = find(ib);
    if (ra !== rb) parent[Math.max(ra, rb)] = Math.min(ra, rb);
  };
  const byGroup = new Map<string, string>();
  const byChange = new Map<string, string>();
  for (const t of list) {
    for (const c of t.changes ?? []) {
      if (c.dismissed) continue;
      for (const k of [c.id, c.key].filter(Boolean)) {
        const key = `${t.hostId}\u0000${k}`;
        const o = byChange.get(key);
        if (o) union(o, t.id);
        else byChange.set(key, t.id);
      }
      const g = c.group?.trim();
      if (g) {
        const key = `${t.hostId}\u0000${g}`;
        const o = byGroup.get(key);
        if (o) union(o, t.id);
        else byGroup.set(key, t.id);
      }
    }
  }
  for (const t of list) {
    for (const c of t.changes ?? []) {
      for (const a of c.after ?? []) {
        const o = byChange.get(`${t.hostId}\u0000${a}`);
        if (o) union(o, t.id);
      }
    }
  }
  const out: Record<string, string> = {};
  list.forEach((t, i) => (out[t.id] = list[find(i)].id));
  return out;
}

/** V0.keeper-return-cards (3): Your move inside one group: the rows of one context together, the contexts in the order
 *  their first row arrived, and arrival inside each. `at` is each row's arrival (V0.stable-groups). A row that joins a
 *  context already listed goes after its siblings; while the owner is in the section (`held`), the order is arrival
 *  alone, so nothing moves under them, and the rows regroup when they leave it. */
export function byContext(rows: readonly Thread[], at: (t: Thread) => number, ctx: Readonly<Record<string, string>>, held: boolean): Thread[] {
  const byAt = (a: Thread, b: Thread) => at(a) - at(b) || a.id.localeCompare(b.id);
  const sorted = [...rows].sort(byAt);
  if (held) return sorted;
  const first = new Map<string, number>();
  for (const t of sorted) {
    const k = ctx[t.id] ?? t.id;
    if (!first.has(k)) first.set(k, at(t));
  }
  const key = (t: Thread) => ctx[t.id] ?? t.id;
  return sorted.sort((a, b) => {
    const ka = key(a);
    const kb = key(b);
    if (ka === kb) return byAt(a, b);
    return first.get(ka)! - first.get(kb)! || ka.localeCompare(kb);
  });
}

/** One command the front runs for an accepted proposal: a thread command (by ref), a new thread, or a host command. */
export type ProposalStep = { kind: "thread"; action: string; id: string; args?: Record<string, unknown> } | { kind: "create"; args: Record<string, unknown> } | { kind: "host"; action: string; args: Record<string, unknown> } | { kind: "open"; id: string };

/** V0.keeper-lane: what Accept runs, as the owner's own commands. Settle, snooze and pin go with the usual undo toast; a
 *  nudge is a message to the thread; merge opens the thread, where the owner merges with the PR's own press (Keeper
 *  never merges); a plan starts its threads; a join is the owner's track edit. `now` is the clock for a snooze. */
export function proposalSteps(p: KeeperProposal, host: string, now: number): ProposalStep[] {
  const ids = (p.threads ?? []).map((id) => ref(host, id));
  switch (p.action) {
    case "settle":
      return ids.map((id) => ({ kind: "thread", action: "thread.settle", id }));
    case "pin":
      return ids.map((id) => ({ kind: "thread", action: "thread.pin", id }));
    case "snooze": {
      const until = new Date(now + 4 * 3600_000).toISOString().replace(/\.\d{3}Z$/, "Z");
      return ids.map((id) => ({ kind: "thread", action: "thread.snooze", id, args: { until } }));
    }
    case "nudge":
      return ids.length === 1 && p.text ? [{ kind: "thread", action: "thread.send", id: ids[0], args: { text: p.text } }] : [];
    case "merge":
      return ids.slice(0, 1).map((id) => ({ kind: "open", id }));
    case "plan":
      return (p.plan ?? []).map((s) => ({ kind: "create", args: { cwd: s.cwd, text: s.prompt, title: s.title } }));
    case "join":
      return ids.length === 2 ? [{ kind: "host", action: "host.keeper", args: { op: "join", thread: p.threads![1], to: p.threads![0] } }] : [];
  }
  return [];
}

/** The proposal's button word. */
export function proposalLabel(p: KeeperProposal): string {
  const n = p.threads?.length ?? 0;
  switch (p.action) {
    case "settle":
      return n > 1 ? `Settle ${n}` : "Settle";
    case "snooze":
      return n > 1 ? `Snooze ${n}` : "Snooze 4 h";
    case "pin":
      return "Pin";
    case "nudge":
      return "Send";
    case "merge":
      return "Open to merge";
    case "plan":
      return `Start ${p.plan?.length ?? 0} thread${(p.plan?.length ?? 0) === 1 ? "" : "s"}`;
    case "join":
      return "Join tracks";
  }
  return "Accept";
}

/** V0.keeper-brief: the brief is due when the owner comes back after 30 minutes or more, on the first visit of a day
 *  (morning), or at the end of their day (wrap, from 18:00 local, once). `seenAt` is the host's last look. */
export function briefDue(seenAt: string | undefined, briefAt: string | undefined, now: number): "return" | "morning" | "wrap" | null {
  const seen = seenAt ? Date.parse(seenAt) : 0;
  const brief = briefAt ? Date.parse(briefAt) : 0;
  const d = new Date(now);
  const today = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  if (d.getHours() >= 18 && brief < new Date(d.getFullYear(), d.getMonth(), d.getDate(), 18).getTime()) return "wrap";
  if (brief >= now - 30 * 60_000 && brief > seen) return null;
  if (seen && seen < today && brief < today) return "morning";
  if (seen && now - seen >= 30 * 60_000) return "return";
  return null;
}

/** Tracks that changed since the owner looked carry a dot. */
export function trackChanged(tr: Track, seenAt: string | undefined): boolean {
  return !!seenAt && Date.parse(tr.changedAt) > Date.parse(seenAt);
}

// ---------------------------------------------------------------------------------------------------------------------
// V0.keeper-now: the Now card, merged over every online host on the front. Threads are refs (`<host>/<id>`), projects
// are keyed by name (a project linked across hosts has one name), and the anchor is the newest Mark seen of any host.

/** A thread ref and its title, as the card names it. */
export interface NowItem {
  id: string;
  title: string;
  pr?: string;
  url?: string;
  at?: string;
}

export interface NowGoal {
  key: string;
  title: string;
  stage: Stage;
  threads: NowItem[];
  /** the ref of the thread an agent works in, and its last summary */
  working?: string;
  activity?: string;
}

export interface NowProject {
  key: string;
  name: string;
  merged: NowItem[];
  notLive: NowItem[];
  goals: NowGoal[];
}

export interface NowException extends Omit<KeeperException, "thread" | "threads"> {
  host: HostId;
  thread: string;
  threads: string[];
}

export interface NowSettle extends Omit<KeeperSettle, "thread"> {
  host: HostId;
  thread: string;
}

export interface NowModel {
  anchor: string | null;
  front: string | null;
  exceptions: NowException[];
  projects: NowProject[];
  settle: NowSettle[];
}

/** The project key: its name, folded; a thread with no project is in "". */
export const projectKey = (name: string | undefined) => (name ?? "").trim().toLowerCase();

/** The anchor of the front: the newest Mark seen of its hosts, and the front that set it. */
export function newestAnchor(views: readonly { view: KeeperView }[]): { at: string | null; front: string | null } {
  let at: string | null = null;
  let front: string | null = null;
  for (const { view } of views) {
    const a = view.anchor || view.seenAt;
    if (a && (!at || Date.parse(a) > Date.parse(at))) (at = a), (front = view.seenFront ?? null);
  }
  return { at, front };
}

/** Every host's view as one card: exceptions and ready to settle in the hosts' order, project blocks merged by name. */
export function mergeNow(parts: readonly { host: HostId; view: KeeperView }[]): NowModel {
  const { at, front } = newestAnchor(parts);
  const out: NowModel = { anchor: at, front, exceptions: [], projects: [], settle: [] };
  const byKey = new Map<string, NowProject>();
  for (const { host, view } of parts) {
    const r = (id: string) => ref(host, id);
    for (const x of view.exceptions ?? []) out.exceptions.push({ ...x, host, thread: r(x.thread), threads: (x.threads ?? []).map(r) });
    for (const x of view.settle ?? []) out.settle.push({ ...x, host, thread: r(x.thread) });
    for (const p of view.projects ?? []) {
      const key = projectKey(p.name);
      let q = byKey.get(key);
      if (!q) {
        q = { key, name: p.name, merged: [], notLive: [], goals: [] };
        byKey.set(key, q);
        out.projects.push(q);
      }
      const item = (i: KeeperItem): NowItem => ({ id: r(i.thread), title: i.title, ...(i.pr ? { pr: i.pr } : {}), ...(i.url ? { url: i.url } : {}), at: i.at });
      q.merged.push(...(p.merged ?? []).map(item));
      q.notLive.push(...(p.notLive ?? []).map(item));
      for (const g of p.goals ?? [])
        q.goals.push({ key: r(g.track), title: g.title, stage: g.stage, threads: g.threads.map((id) => ({ id: r(id), title: g.titles?.[id] ?? "" })), ...(g.working ? { working: r(g.working) } : {}), ...(g.activity ? { activity: g.activity } : {}) });
    }
  }
  return out;
}

/** The card for a picked project (the inbox's project filter): its block, its exceptions and its threads to settle. */
export function filterNow(m: NowModel, projectName: string | null): NowModel {
  if (!projectName) return m;
  const k = projectKey(projectName);
  return { ...m, exceptions: m.exceptions.filter((x) => projectKey(x.projectName) === k), projects: m.projects.filter((p) => p.key === k), settle: m.settle.filter((x) => projectKey(x.projectName) === k) };
}

/** The blocks in the owner's project order (the store's), the others after them by name; "No project" last. */
export function orderProjects(ps: readonly NowProject[], order: readonly string[]): NowProject[] {
  const rank = new Map(order.map((n, i) => [projectKey(n), i]));
  const r = (p: NowProject) => (p.key === "" ? Infinity : rank.get(p.key) ?? order.length);
  return [...ps].sort((a, b) => r(a) - r(b) || a.name.localeCompare(b.name));
}

/** What a reader sees of the card, item by item: the count of changes held while the owner is here compares these. */
export function nowItems(m: NowModel): Map<string, string> {
  const out = new Map<string, string>();
  for (const x of m.exceptions) out.set(`x:${x.host}:${x.key}`, `${x.title}|${x.text}|${x.inferred?.text ?? ""}`);
  for (const p of m.projects) {
    out.set(`p:${p.key}`, `${p.merged.length}|${p.notLive.length}`);
    for (const g of p.goals) out.set(`g:${g.key}`, `${g.title}|${g.stage}|${g.threads.length}`);
  }
  for (const s of m.settle) out.set(`s:${s.thread}`, `${s.reason}|${s.ready}`);
  return out;
}

/** How many items differ between what is shown and what came: added, gone or changed. */
export function nowChanges(shown: NowModel, next: NowModel): number {
  const a = nowItems(shown);
  const b = nowItems(next);
  let n = 0;
  for (const [k, v] of b) if (a.get(k) !== v) n++;
  for (const k of a.keys()) if (!b.has(k)) n++;
  return n;
}

/** The stage in plain words. */
export function stageWord(s: Stage): string {
  return s === "review" ? "in review" : s === "landed" ? "merged" : s;
}

/** The front that set the anchor, as the header says it: "on this phone", "on the computer". `front` is `kind:id`. */
export function frontWords(front: string | null, mine: string): string {
  if (!front) return "";
  const kind = front.split(":")[0] === "phone" ? "phone" : "computer";
  return front === mine ? `on this ${kind}` : `on the ${kind}`;
}

/** "since you looked 22:10 on this phone" (a day back: "yesterday 22:10"; older: the weekday), or "the last day". */
export function sinceWords(anchor: string | null, front: string | null, mine: string, now: number): string {
  if (!anchor) return "the last day";
  const d = new Date(anchor);
  const hm = `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
  const day0 = new Date(now);
  day0.setHours(0, 0, 0, 0);
  const t = d.getTime();
  const when = t >= day0.getTime() ? hm : t >= day0.getTime() - 86_400_000 ? `yesterday ${hm}` : `${d.toLocaleDateString(undefined, { weekday: "short" })} ${hm}`;
  const f = frontWords(front, mine);
  return `since you looked ${when}${f ? " " + f : ""}`;
}

/** The phone's folded line: "3 goals moving · 9 merged since 19:30". */
export function foldedLine(m: NowModel): string {
  const goals = m.projects.reduce((n, p) => n + p.goals.length, 0);
  const merged = m.projects.reduce((n, p) => n + p.merged.length, 0);
  const parts: string[] = [];
  if (m.exceptions.length) parts.push(`${m.exceptions.length} need${m.exceptions.length === 1 ? "s" : ""} a look`);
  if (goals) parts.push(`${goals} goal${goals === 1 ? "" : "s"} moving`);
  if (merged) {
    const at = m.anchor ? new Date(m.anchor) : null;
    parts.push(`${merged} merged ${at ? `since ${String(at.getHours()).padStart(2, "0")}:${String(at.getMinutes()).padStart(2, "0")}` : "in the last day"}`);
  }
  return parts.join(" · ") || "Nothing open";
}

/** Whether the card has anything to show. */
export function nowEmpty(m: NowModel): boolean {
  return !m.exceptions.length && !m.projects.length && !m.settle.length;
}

/** The host's lane as questions and their answers, oldest first. */
export function lanePairs(lane: readonly KeeperMsg[]): { q: KeeperMsg; a?: KeeperMsg }[] {
  const out: { q: KeeperMsg; a?: KeeperMsg }[] = [];
  for (const m of lane) {
    if (m.from === "owner") out.push({ q: m });
    else if (out.length && !out[out.length - 1].a) out[out.length - 1].a = m;
  }
  return out;
}
