// V0.goals-client: the goals of ?goals=1 over the fixture's threads, kept in memory. The host works a goal's state out of
// its threads and their changes (internal/core/goalview.go); this is that rule in short, so a press in the mock moves
// the row, the page and the round as it does on a host. It starts with no goals unless the address asks for them.
import type { ThreadDTO } from "../state/types/thread.ts";

interface Point {
  id: string;
  text: string;
  by: string;
  check?: boolean;
  tickedAt?: string;
  threads: string[];
  /** the fixture's word for a point whose changes have landed */
  landed?: boolean;
}
interface Rec {
  id: string;
  title: string;
  titleBy?: string;
  lead: string;
  threads: string[];
  points: Point[];
  removed: Point[];
  createdAt: string;
  updatedAt: string;
  finishedAt?: string;
  notYet?: string;
  rules?: Record<string, string>;
  acts?: { thread: string; rule: string; at: string }[];
}
type Reply = { ok: boolean; error?: string; threadId?: string; result?: Record<string, unknown> };
type Args = Record<string, unknown>;

const strs = (v: unknown): string[] => (Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : []);

function fixture(now: number): Rec[] {
  const at = (min: number) => new Date(now - min * 60_000).toISOString();
  const pt = (n: number, text: string, threads: string[], more: Partial<Point> = {}): Point => ({ id: `p${n}`, text, by: "claude", threads, ...more });
  return [
    {
      id: "goal_search", title: "The map search is fast on a phone", lead: "t_w1", threads: ["t_w1", "t_w2", "t_w3", "t_ask", "t_effect", "t_s1"], removed: [], createdAt: at(2900), updatedAt: at(5),
      rules: { settle: at(1400) }, acts: [{ thread: "t_s1", rule: "settle", at: at(41) }, { thread: "t_w3", rule: "restart", at: at(190) }],
      points: [
        pt(1, "The lasso polygon is drawn in one frame", ["t_s1"], { landed: true }),
        pt(2, "The lasso works with one finger", ["t_ask"], { by: "owner" }),
        pt(3, "The search runs on the new cluster", ["t_w3"]),
        pt(4, "The labels are in Swedish", ["t_effect"]),
        pt(5, "The old index is removed", []),
        pt(6, "It feels fast on my own phone", [], { by: "owner", check: true }),
      ],
    },
    { id: "goal_swedish", title: "The whole app in Swedish", titleBy: "owner", lead: "t_wait", threads: ["t_wait", "t_w4"], removed: [], createdAt: at(1500), updatedAt: at(40), points: [pt(1, "Every screen is translated", ["t_wait"]), pt(2, "The search finds å, ä and ö", ["t_w4"])] },
    {
      id: "goal_flake", title: "One flake for every machine", lead: "t_s2", threads: ["t_s2", "t_s4"], removed: [], createdAt: at(4000), updatedAt: at(90),
      points: [pt(1, "The inputs are the same everywhere", ["t_s2"], { landed: true }), pt(2, "The old channels are gone", ["t_s4"], { landed: true })],
    },
  ];
}

export function mockGoals(mode: string | null, threads: () => ThreadDTO[], settle: (thread: string) => void) {
  let recs = mode ? fixture(Date.now()) : [];
  let next = 1;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const iso = () => new Date().toISOString();

  const view = (g: Rec, all: Map<string, ThreadDTO>) => {
    const mine = g.threads.flatMap((id) => all.get(id) ?? []);
    const section = (id: string) => all.get(id)?.attention.section;
    const moving = mine.filter((t) => t.attention.section === "working");
    const points = g.points.map((p) => {
      const of = (s: string) => p.threads.find((id) => g.threads.includes(id) && section(id) === s);
      const [yours, moves] = [of("needs"), of("working")];
      const state = p.tickedAt || (p.landed && !p.check && !moves) ? "done" : yours ? "yours" : moves ? "moving" : "open";
      const open = yours ?? moves ?? p.threads[0];
      return { id: p.id, text: p.text, by: p.by, check: !!p.check, tickedAt: p.tickedAt, changes: [], threads: p.threads, state, ...(open ? { open } : {}) };
    });
    if (!moving.length && points.every((p) => p.check || p.state === "done")) for (const p of points) if (p.check && p.state === "open" && !p.threads.length) p.state = "yours";
    const needs = { answer: 0, merge: 0, run: 0, allow: 0, unblock: 0, settle: 0, check: points.filter((p) => p.check && p.state === "yours").length };
    for (const t of mine) {
      if (t.attention.section !== "needs") continue;
      const k = t.attention.group ?? "unblock";
      needs[k === "approve" ? ((t.decisions ?? []).some((d) => d.effect) ? "merge" : "allow") : (k as "answer" | "unblock" | "settle")]++;
    }
    const done = points.filter((p) => p.state === "done").length;
    const ready = !g.finishedAt && points.length > 0 && done === points.length && !moving.length && !mine.some((t) => t.attention.section === "needs" && t.attention.group !== "settle");
    const offer = ready && g.notYet !== print(g, mine);
    const waits = Object.values(needs).some((n) => n > 0) || offer;
    const last = mine.map((t) => t.activityAt ?? t.updatedAt).sort().at(-1) ?? g.createdAt;
    return {
      id: g.id, title: g.title, titleBy: g.titleBy, lead: g.lead, threads: g.threads, points, projectId: all.get(g.lead)?.projectId, createdAt: g.createdAt, updatedAt: g.updatedAt, finishedAt: g.finishedAt,
      done, section: waits ? "needs" : moving.length ? "working" : "seen", needs, moving: moving.length, ready, offer, unread: mine.some((t) => t.attention.state === "done"), activityAt: last,
      rules: g.rules ?? {}, acts: (g.acts ?? []).map((a, i, acts) => ({ ...a, ...(a.rule === "settle" && acts.findIndex((x) => x.thread === a.thread) === i && all.get(a.thread)?.settledAt ? { undo: true } : {}) })),
    };
  };
  const print = (g: Rec, mine: ThreadDTO[]) => [...mine.map((t) => `${t.id}${t.rev ?? 0}`), ...g.points.map((p) => p.id + p.text)].join();

  const api = {
    /** set by the stream: sends the whole list, as the host does */
    emit: () => {},
    list: () => {
      const all = new Map(threads().map((t) => [t.id, t]));
      return recs.map((g) => view(g, all));
    },
    /** A thread moved, so its goal may have: one frame for a burst of them. */
    moved() {
      if (!recs.length) return;
      timer ??= setTimeout(() => {
        timer = undefined;
        api.emit();
      }, 20);
    },
    after(action: string, args: Args, r: Reply) {
      if (action !== "thread.create" || !args.goal || !r.ok || !r.threadId) return;
      make(r.threadId, [], String(args.title || args.text || "New goal").slice(0, 80));
    },
    /** A goal's command; null: not one, the fixture server takes it. */
    command(action: string, a: Args): Reply | null {
      if (!action.startsWith("goal.") && action !== "mock.act") return null;
      if (action === "goal.create") {
        const lead = threads().find((t) => t.id === a.lead);
        if (!lead) return { ok: false, error: "no such thread" };
        return { ok: true, result: { id: make(lead.id, strs(a.threads), String(a.title || lead.title)) } };
      }
      const g = recs.find((x) => x.id === a.id);
      if (!g) return { ok: false, error: `no goal ${String(a.id)}` };
      const mine = threads().filter((t) => g.threads.includes(t.id));
      switch (action) {
        case "goal.update":
          if (a.title) [g.title, g.titleBy] = [String(a.title), "owner"];
          if (a.lead) g.lead = String(a.lead);
          break;
        case "goal.points":
          for (const x of Array.isArray(a.points) ? (a.points as Args[]) : []) {
            if (!x.id) {
              g.points.push({ id: `p${[...g.points, ...g.removed].length + 1}`, text: String(x.text), by: "owner", check: x.check === true, threads: [] });
              continue;
            }
            const from = x.restore ? g.removed : g.points;
            const p = from.find((y) => y.id === x.id);
            if (!p) return { ok: false, error: `no point ${String(x.id)}` };
            if (x.remove || x.restore) {
              from.splice(from.indexOf(p), 1);
              (x.restore ? g.points : g.removed).push(p);
              g.points.sort((m, n) => Number(m.id.slice(1)) - Number(n.id.slice(1)));
              continue;
            }
            if (typeof x.text === "string") p.text = x.text;
            if (typeof x.check === "boolean") p.check = x.check;
            p.by = "owner";
          }
          break;
        case "goal.tick": {
          const p = g.points.find((y) => y.id === a.point);
          if (!p?.check) return { ok: false, error: "only a check is ticked" };
          p.tickedAt = a.on ? iso() : undefined;
          break;
        }
        case "goal.threads":
          for (const x of recs) if (x !== g) x.threads = x.threads.filter((id) => !strs(a.add).includes(id));
          g.threads = [...new Set([...g.threads, ...strs(a.add)])].filter((id) => id === g.lead || !strs(a.remove).includes(id));
          break;
        case "goal.rule": {
          const { [String(a.rule)]: since, ...rest } = g.rules ?? {};
          g.rules = a.on ? { ...rest, [String(a.rule)]: since ?? iso() } : rest;
          break;
        }
        case "mock.act": // the layout test's: the host did something under a rule
          if (a.rule === "settle") settle(String(a.thread));
          g.acts = [{ thread: String(a.thread), rule: String(a.rule), at: iso() }, ...(g.acts ?? [])];
          break;
        case "goal.finish":
          g.rules = {};
          g.finishedAt = iso();
          break;
        case "goal.reopen":
          g.finishedAt = undefined;
          break;
        case "goal.notYet":
          g.notYet = print(g, mine);
          break;
        case "goal.delete":
          recs = recs.filter((x) => x !== g);
          break;
        default:
          return { ok: false, error: `no action ${action}` };
      }
      g.updatedAt = iso();
      setTimeout(() => api.emit(), 0);
      return { ok: true, result: { id: g.id } };
    },
  };
  function make(lead: string, others: string[], title: string): string {
    const id = `goal_new${next++}`;
    const threadsOf = [...new Set([lead, ...others])];
    for (const x of recs) x.threads = x.threads.filter((t) => !threadsOf.includes(t));
    recs = [...recs, { id, title, lead, threads: threadsOf, points: [], removed: [], createdAt: iso(), updatedAt: iso() }];
    setTimeout(() => api.emit(), 0);
    return id;
  }
  return api;
}
