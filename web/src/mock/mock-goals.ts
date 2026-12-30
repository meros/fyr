// V0.goals-client: the goals of ?goals=1 over the fixture's threads, kept in memory. The host works a goal's state out of
// its threads and their changes (internal/core/goalview.go); this is that rule in short, so a press in the mock moves
// the row, the page and the round as it does on a host. It starts with no goals unless the address asks for them.
import type { ThreadDTO } from "../state/types/thread.ts";
import type { Change } from "../state/types/change.ts";
import { suggestEnvSlug, validEnvSlug } from "../features/projects/stacks.ts";
import { NOT_RUNNING, base } from "./mock-fixtures.ts";

interface Point {
  id: string;
  text: string;
  by: string;
  check?: boolean;
  tickedAt?: string;
  threads: string[];
  /** the fixture's word for a point whose changes have landed */
  landed?: boolean;
  /** V0.goal-progress: how many of the changes behind it landed, and what is missing once nobody works on it */
  part?: [landed: number, work: number];
  missing?: string;
}
interface Rec {
  id: string;
  title: string;
  titleBy?: string;
  projects?: string[];
  stackId?: string;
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
  tryRun?: { kind: "try" | "rollback"; running?: boolean; ok?: boolean; exit?: number; output?: string; error?: string; at: string; endedAt?: string; heads?: Record<string, string> };
}
interface StackRec {
  id: string;
  name: string;
  projects: { projectId: string; envSlug: string }[];
  tryCmd?: string;
  tryAllowed?: boolean;
  rollbackCmd?: string;
  rollbackAllowed?: boolean;
  notes?: string;
  updatedAt: string;
}
interface LiveSlotRec {
  stackId: string;
  workspaceId: string;
  heads?: Record<string, string>;
  at: string;
  movedBranches?: number;
}
type Reply = { ok: boolean; error?: string; threadId?: string; result?: Record<string, unknown> };
type Args = Record<string, unknown>;

const strs = (v: unknown): string[] => (Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : []);

/** V0.goal-progress: ?mock=rail&goals=big: a goal some days old: eleven points, thirty threads, most of them settled. */
const BIG: { point: number; title: string; at: "done" | "said" | "wait" | "ask"; line?: string }[] = [
  ...["Read the old importer", "Column types for the reader", "Quoted fields and line breaks", "A fast path for plain files"].map((title) => ({ point: 1, title, at: "done" as const })),
  ...["Orders move to the new table", "Backfill the orders of last year", "Drop the second index", "Two writes in one transaction", "A check of every shop's totals"].map((title) => ({ point: 2, title, at: "done" as const })),
  { point: 2, title: "Backfill the largest shops one at a time", at: "said", line: "Two of the five large shops are moved; the third runs now." },
  { point: 2, title: "Turn off the old orders table", at: "wait", line: "On hold: waits for the backfill" },
  ...["Currency per shop", "Rounding as the bank does it"].map((title) => ({ point: 3, title, at: "done" as const })),
  { point: 4, title: "The import page on a phone", at: "ask" },
  { point: 5, title: "Errors name the row and the column", at: "wait", line: "Waiting for PR #118 to reach prod" },
  { point: 6, title: "Import a file by mail", at: "done" },
  { point: 7, title: "A log of every import", at: "said", line: "Writing the test for an import that stops halfway." },
  ...["Search in the log", "Remove an import again"].map((title) => ({ point: 8, title, at: "done" as const })),
  ...["A plan for the switch", "Rename the settings", "Fix a flaky upload test"].map((title) => ({ point: 0, title, at: "done" as const })),
];
export function bigGoalThreads(now: number): ThreadDTO[] {
  const at = (min: number) => new Date(now - min * 60_000).toISOString();
  const lead = base("t_big", "Plan the new importer", now, 6, { running: true, runStartedAt: new Date(now - 6 * 60_000).toISOString(), attention: { state: "working", section: "working", reason: "" }, said: "**8 of 11 points are close:** the orders of two large shops are left, and the phone page waits for your choice of layout.", activity: "Reading another thread", projectId: "p_web" });
  const bigChanges: Record<number, { project?: string; projectId?: string; changes: Change[] }> = {
    // Clean unpushed local branch (no PR) + dirty branch on another repo for Ship local changes…
    10: {
      project: "acme/web",
      projectId: "p_web",
      changes: [
        {
          id: "c_big_wm_local",
          key: "acme-wm:feat/style-proto",
          kind: "code",
          title: "Wire style protocol frame",
          branch: "feat/style-proto",
          phase: "working",
          phaseBy: "observed",
          conditions: [{ type: "pushed", status: "pending", reason: "2 commits not pushed", source: "observed", at: at(5) }],
          createdAt: at(40),
          updatedAt: at(5),
        },
        {
          id: "c_big_wm_dirty",
          key: "acme-wm:fix/focus-ring",
          kind: "code",
          title: "Fix focus ring flicker",
          branch: "fix/focus-ring",
          phase: "working",
          phaseBy: "observed",
          conditions: [
            { type: "pushed", status: "pending", reason: "1 commit not pushed", source: "observed", at: at(4) },
            { type: "clean", status: "pending", reason: "2 files changed, not committed", source: "observed", at: at(4) },
          ],
          createdAt: at(30),
          updatedAt: at(4),
        },
      ],
    },
    // Existing PR #42 with unpushed commits AND enforced CondAfter pending badge ("Waiting for acme-wm #108")
    14: {
      project: "acme/ops",
      projectId: "p_ops",
      changes: [
        {
          id: "c_big_bar_pr",
          key: "acme-bar:feat/status-bar",
          kind: "code",
          title: "Consume style frames in status bar",
          branch: "feat/status-bar",
          phase: "review",
          phaseBy: "observed",
          pr: { url: "https://github.com/acme/ops/pull/42", repo: "acme/ops", number: 42, title: "Consume style frames in status bar", state: "OPEN", checks: "pass", review: "APPROVED", conflict: false, head: "4b9e0d1234567890" },
          conditions: [
            { type: "after", status: "pending", reason: "Waiting for acme-wm #108", source: "observed", at: at(6) },
            { type: "pushed", status: "pending", reason: "3 commits not pushed", source: "observed", at: at(6) },
          ],
          createdAt: at(50),
          updatedAt: at(6),
        },
      ],
    },
    // Running thread with local branch (disabled "Still working" in Ship sheet) + failed CondAfter badge
    16: {
      project: "acme/ops",
      projectId: "p_ops",
      changes: [
        {
          id: "c_big_bar_run",
          key: "acme-bar:feat/import-log",
          kind: "code",
          title: "Stream import logs to bar",
          branch: "feat/import-log",
          phase: "working",
          phaseBy: "observed",
          conditions: [
            { type: "pushed", status: "pending", reason: "1 commit not pushed", source: "observed", at: at(3) },
            { type: "after", status: "fail", reason: "Upstream acme-wm #99 was closed/reverted", source: "observed", at: at(3) },
          ],
          createdAt: at(25),
          updatedAt: at(3),
        },
      ],
    },
  };
  return [
    lead,
    ...BIG.map((x, i): ThreadDTO => {
      const ago = x.at === "done" ? 300 + i * 70 : 3 + i;
      const when = new Date(now - ago * 60_000).toISOString();
      const attention: ThreadDTO["attention"] = x.at === "done" ? { state: "settled", section: "settled", reason: "" } : x.at === "said" ? { state: "working", section: "working", reason: "" } : x.at === "wait" ? { state: "waiting", section: "working", reason: x.line! } : { state: "asking", section: "needs", group: "answer", reason: "" };
      const extraChg = bigChanges[i];
      return base(`t_big${i}`, x.title, now, ago, {
        unavailable: { ...NOT_RUNNING }, attention, summary: x.line ?? "Merged and checked.",
        ...(x.at === "done" ? { settledAt: when } : x.at === "said" ? { running: true, runStartedAt: when, said: x.line } : {}),
        ...(x.at === "ask" ? { decisions: [{ id: `d_big${i}`, kind: "ask", createdAt: when, questions: [{ question: "Should the phone show the errors above the file or below it?", header: "Layout", options: [{ label: "Above", recommended: true }, { label: "Below" }] }] }] } : {}),
        ...(extraChg ? { project: extraChg.project, projectId: extraChg.projectId, changes: extraChg.changes } : { projectId: "p_web" }),
      } as Partial<ThreadDTO>);
    }),
  ];
}

function bigGoal(now: number): Rec {
  const at = (min: number) => new Date(now - min * 60_000).toISOString();
  const of = (n: number) => BIG.flatMap((x, i) => (x.point === n ? [`t_big${i}`] : []));
  const pt = (n: number, text: string, more: Partial<Point> = {}): Point => ({ id: `p${n}`, text, by: "claude", threads: of(n), ...more });
  return {
    id: "goal_big", title: "Shops can import their orders without our help", titleBy: "owner", projects: ["p_web", "p_ops"], stackId: "stk_acme_stack", lead: "t_big", threads: ["t_big", ...BIG.map((_, i) => `t_big${i}`)], removed: [], createdAt: at(4200), updatedAt: at(3),
    rules: { settle: at(4000) }, acts: BIG.flatMap((x, i) => (x.at === "done" ? [{ thread: `t_big${i}`, rule: "settle", at: at(300 + i * 70) }] : [])),
    tryRun: {
      kind: "try",
      ok: true,
      exit: 0,
      output: "Assembled acme-wm (8f2a1c4) + acme-bar (4b9e0d2)\nBuilt and switched on host-a in 12.4s\n",
      at: at(18),
      endedAt: at(17),
    },
    points: [
      pt(1, "A file from any of the three old systems is read without changes to it", { landed: true, part: [4, 4] }),
      pt(2, "Every order is in the new table, for the large shops too, and the totals are the same as before", { part: [5, 7] }),
      pt(3, "Prices keep the shop's own currency and rounding", { landed: true, part: [2, 2] }),
      pt(4, "The import page works on a phone", { part: [0, 1] }),
      pt(5, "An error names the row and the column", { part: [1, 1] }),
      pt(6, "A shop can send its file by mail", { missing: "The agent says it landed, but Fyr has seen no merge", part: [0, 1] }),
      pt(7, "The shop sees what an import did", { part: [2, 3] }),
      pt(8, "An import can be searched for and taken back", { landed: true, part: [2, 2] }),
      pt(9, "The old importer is removed", {}),
      pt(10, "The guide for shops is rewritten", {}),
      pt(11, "A shop owner did it alone while we watched", { by: "claude", check: true }),
    ],
  };
}

function mockInitialStacks(mode: string | null, now: number): { stacks: StackRec[]; liveSlots: LiveSlotRec[] } {
  const at = (min: number) => new Date(now - min * 60_000).toISOString();
  if (!mode) return { stacks: [], liveSlots: [] };
  const acmeStack: StackRec = {
    id: "stk_acme_stack",
    name: "acme-wm + acme-bar",
    projects: [
      { projectId: "p_web", envSlug: "ACME_WM" },
      { projectId: "p_ops", envSlug: "ACME_BAR" },
    ],
    tryCmd: "cd \"$FYR_WS_DIR_ACME_WM\" && ./scripts/try.sh",
    tryAllowed: true,
    rollbackCmd: "cd \"$FYR_WS_DIR_ACME_WM\" && ./scripts/rollback.sh",
    rollbackAllowed: true,
    notes: "Build acme-wm before acme-bar on host-a.",
    updatedAt: at(60),
  };
  if (mode === "big") {
    return {
      stacks: [acmeStack],
      liveSlots: [{ stackId: acmeStack.id, workspaceId: "goal_big", heads: { p_web: "8f2a1c4", p_ops: "4b9e0d2" }, at: at(17), movedBranches: 2 }],
    };
  }
  return {
    stacks: [acmeStack],
    liveSlots: [],
  };
}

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
  let recs = mode === "big" ? [bigGoal(Date.now())] : mode ? fixture(Date.now()) : [];
  const init = mockInitialStacks(mode, Date.now());
  let stacks: StackRec[] = init.stacks;
  let liveSlots: LiveSlotRec[] = init.liveSlots;
  let next = 1;
  let nextStack = 1;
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
      const [landed, work] = p.part ?? (p.landed ? [1, 1] : [0, 0]);
      const missing = state === "open" && p.threads.length ? (p.missing ?? "Its work ended, but no merged change is linked to it") : undefined;
      return { id: p.id, text: p.text, by: p.by, check: !!p.check, tickedAt: p.tickedAt, changes: [], threads: p.threads, state, landed, work, begun: p.threads.length > 0, ...(missing ? { missing } : {}), ...(open ? { open } : {}) };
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
    const emptyOpen = !g.threads.length && !g.finishedAt;
    const slot = !g.finishedAt ? liveSlots.find((l) => l.workspaceId === g.id && (!g.stackId || l.stackId === g.stackId)) : undefined;
    return {
      id: g.id, title: g.title, titleBy: g.titleBy, projects: g.projects ?? [], ...(g.stackId ? { stackId: g.stackId } : {}), lead: g.lead, threads: g.threads, points, projectId: g.projects?.[0] ?? (g.lead ? all.get(g.lead)?.projectId : undefined), createdAt: g.createdAt, updatedAt: g.updatedAt, finishedAt: g.finishedAt,
      done, section: waits ? "needs" : moving.length || emptyOpen ? "working" : "seen", needs, moving: moving.length, waiting: moving.filter((t) => t.attention.state === "waiting").length, ready, offer, unread: mine.some((t) => t.attention.state === "done"), activityAt: last,
      rules: g.rules ?? {}, acts: (g.acts ?? []).map((a, i, acts) => ({ ...a, ...(a.rule === "settle" && acts.findIndex((x) => x.thread === a.thread) === i && all.get(a.thread)?.settledAt ? { undo: true } : {}) })),
      ...(slot ? { liveSlot: { stackId: slot.stackId, at: slot.at, ...(slot.heads ? { heads: slot.heads } : {}), ...(slot.movedBranches ? { movedBranches: slot.movedBranches } : {}) } } : {}),
      ...(g.tryRun ? { tryRun: g.tryRun } : {}),
    };
  };
  const print = (g: Rec, mine: ThreadDTO[]) => [...mine.map((t) => `${t.id}${t.rev ?? 0}`), ...g.points.map((p) => p.id + p.text)].join();

  const api = {
    /** set by the stream: sends the whole list, as the host does */
    emit: () => {},
    emitStacks: () => {},
    emitLiveSlots: () => {},
    list: () => {
      const all = new Map(threads().map((t) => [t.id, t]));
      return recs.map((g) => view(g, all));
    },
    listStacks: () => stacks.map((s) => ({ ...s, projects: s.projects.map((p) => ({ ...p })) })),
    listLiveSlots: () => liveSlots.map((l) => ({ stackId: l.stackId, workspaceId: l.workspaceId, at: l.at, ...(l.heads ? { heads: { ...l.heads } } : {}) })),
    /** A thread moved, so its goal may have: one frame for a burst of them. */
    moved() {
      if (!recs.length) return;
      timer ??= setTimeout(() => {
        timer = undefined;
        api.emit();
      }, 20);
    },
    after(action: string, args: Args, r: Reply) {
      if (action !== "thread.create" || !r.ok || !r.threadId) return;
      if (typeof args.goalId === "string" && args.goalId) {
        const g = recs.find((x) => x.id === args.goalId);
        if (g && !g.finishedAt) {
          if (!g.threads.includes(r.threadId)) g.threads = [...g.threads, r.threadId];
          if (args.asLead === true) g.lead = r.threadId;
          g.updatedAt = iso();
          setTimeout(() => api.emit(), 0);
        }
        return;
      }
      if (!args.goal) return;
      const m = typeof args.goal === "object" && args.goal !== null ? (args.goal as Args) : null;
      const title = String(m?.title || args.title || args.text || "New workspace").slice(0, 80);
      const projects = m ? strs(m.projects) : strs(args.projects);
      const stackId = m && typeof m.stackId === "string" ? m.stackId : undefined;
      make(r.threadId, [], title, projects, stackId);
    },
    /** A workspace or stack command; null: not one, the fixture server takes it. */
    command(action: string, a: Args): Reply | null {
      if (action.startsWith("stack.")) {
        const parseProjs = (raw: unknown): { ok: true; items: { projectId: string; envSlug: string }[] } | { ok: false; error: string } => {
          if (!Array.isArray(raw) || !raw.length) return { ok: false, error: "a stack needs at least one project" };
          const used = new Set<string>();
          const seen = new Set<string>();
          const items: { projectId: string; envSlug: string }[] = [];
          for (const x of raw) {
            const o = (x && typeof x === "object" ? x : {}) as Record<string, unknown>;
            const projectId = String(o.projectId ?? "").trim();
            if (!projectId) return { ok: false, error: "each stack project needs a projectId" };
            if (seen.has(projectId)) return { ok: false, error: `duplicate projectId ${projectId}` };
            seen.add(projectId);
            const rawSlug = String(o.envSlug ?? "").trim();
            const envSlug = rawSlug || suggestEnvSlug(projectId, used);
            if (!validEnvSlug(envSlug)) return { ok: false, error: `envSlug "${envSlug}" must match ^[A-Z][A-Z0-9_]*$` };
            if (used.has(envSlug)) return { ok: false, error: `duplicate envSlug "${envSlug}"` };
            used.add(envSlug);
            items.push({ projectId, envSlug });
          }
          return { ok: true, items };
        };
        if (action === "stack.create") {
          const name = String(a.name ?? "").trim();
          if (!name) return { ok: false, error: "a stack needs a name" };
          const pr = parseProjs(a.projects);
          if (!pr.ok) return { ok: false, error: pr.error };
          const id = `stk_new${nextStack++}`;
          const rec: StackRec = {
            id,
            name,
            projects: pr.items,
            ...(typeof a.tryCmd === "string" && a.tryCmd.trim() ? { tryCmd: a.tryCmd.trim(), tryAllowed: false } : {}),
            ...(typeof a.rollbackCmd === "string" && a.rollbackCmd.trim() ? { rollbackCmd: a.rollbackCmd.trim(), rollbackAllowed: false } : {}),
            ...(typeof a.notes === "string" && a.notes.trim() ? { notes: a.notes.trim() } : {}),
            updatedAt: iso(),
          };
          stacks = [...stacks, rec];
          setTimeout(() => api.emitStacks(), 0);
          return { ok: true, result: { id } };
        }
        const st = stacks.find((x) => x.id === a.id);
        if (!st) return { ok: false, error: `no stack ${String(a.id)}` };
        if (action === "stack.delete") {
          stacks = stacks.filter((x) => x !== st);
          liveSlots = liveSlots.filter((l) => l.stackId !== st.id);
          for (const g of recs) if (g.stackId === st.id) g.stackId = undefined;
          setTimeout(() => (api.emitStacks(), api.emitLiveSlots(), api.emit()), 0);
          return { ok: true, result: { id: st.id } };
        }
        if (action === "stack.update") {
          if ("name" in a) {
            const name = String(a.name ?? "").trim();
            if (!name) return { ok: false, error: "a stack needs a name" };
            st.name = name;
          }
          if ("projects" in a) {
            const pr = parseProjs(a.projects);
            if (!pr.ok) return { ok: false, error: pr.error };
            st.projects = pr.items;
          }
          let tryEdited = false;
          if ("tryCmd" in a) {
            const nextCmd = String(a.tryCmd ?? "").trim();
            if (nextCmd !== (st.tryCmd ?? "")) {
              st.tryCmd = nextCmd || undefined;
              st.tryAllowed = false;
              tryEdited = true;
            }
          }
          if ("tryAllowed" in a && !tryEdited) {
            if (a.tryAllowed === true && !st.tryCmd) return { ok: false, error: "cannot allow an empty tryCmd" };
            st.tryAllowed = a.tryAllowed === true;
          }
          let rbEdited = false;
          if ("rollbackCmd" in a) {
            const nextCmd = String(a.rollbackCmd ?? "").trim();
            if (nextCmd !== (st.rollbackCmd ?? "")) {
              st.rollbackCmd = nextCmd || undefined;
              st.rollbackAllowed = false;
              rbEdited = true;
            }
          }
          if ("rollbackAllowed" in a && !rbEdited) {
            if (a.rollbackAllowed === true && !st.rollbackCmd) return { ok: false, error: "cannot allow an empty rollbackCmd" };
            st.rollbackAllowed = a.rollbackAllowed === true;
          }
          if ("notes" in a) st.notes = String(a.notes ?? "").trim() || undefined;
          st.updatedAt = iso();
          setTimeout(() => api.emitStacks(), 0);
          return { ok: true, result: { id: st.id } };
        }
        return { ok: false, error: `no action ${action}` };
      }
      if (action === "workspace.try") {
        const g = recs.find((x) => x.id === a.id);
        if (!g) return { ok: false, error: `no workspace ${String(a.id)}` };
        const st = g.stackId ? stacks.find((x) => x.id === g.stackId) : undefined;
        if (!st) return { ok: false, error: "workspace has no stack attached" };
        if (!st.tryCmd || !st.tryAllowed) return { ok: false, error: "stack try command is not allowed; allow it in Settings first" };
        const injected = (globalThis as { __fyrTryError?: Reply }).__fyrTryError;
        if (injected && !a.allowDirtyHead) {
          delete (globalThis as { __fyrTryError?: Reply }).__fyrTryError;
          return injected;
        }
        const nowIso = iso();
        g.tryRun = { kind: "try", ok: true, exit: 0, output: `Built ${st.name} on host\nSwitched live slot.\n`, at: nowIso, endedAt: nowIso };
        liveSlots = [...liveSlots.filter((l) => l.stackId !== st.id), { stackId: st.id, workspaceId: g.id, at: nowIso, movedBranches: 0 }];
        g.updatedAt = nowIso;
        setTimeout(() => (api.emitLiveSlots(), api.emit()), 0);
        return { ok: true, result: { id: g.id, stackId: st.id, running: false } };
      }
      if (action === "workspace.rollback") {
        const g = recs.find((x) => x.id === a.id);
        const sid = typeof a.stackId === "string" && a.stackId ? a.stackId : g?.stackId;
        const st = sid ? stacks.find((x) => x.id === sid) : undefined;
        if (!st) return { ok: false, error: "workspace has no stack attached" };
        if (!st.rollbackCmd || !st.rollbackAllowed) return { ok: false, error: "stack rollback command is not allowed" };
        const nowIso = iso();
        if (g) g.tryRun = { kind: "rollback", ok: true, exit: 0, output: `Rolled back ${st.name}\n`, at: nowIso, endedAt: nowIso };
        liveSlots = liveSlots.filter((l) => l.stackId !== st.id);
        setTimeout(() => (api.emitLiveSlots(), api.emit()), 0);
        return { ok: true, result: { id: g?.id ?? "", stackId: st.id } };
      }
      if (action === "workspace.ship") {
        const g = recs.find((x) => x.id === a.id);
        if (!g) return { ok: false, error: `no workspace ${String(a.id)}` };
        const branches = Array.isArray(a.branches) ? a.branches : [];
        if (!branches.length) return { ok: false, error: "select at least one branch to ship" };
        return { ok: true, result: { id: g.id, shipped: branches, ordered: a.ordered === true } };
      }
      if (!action.startsWith("goal.") && action !== "mock.act") return null;
      if (action === "goal.create") {
        const leadId = typeof a.lead === "string" ? a.lead.trim() : "";
        const lead = leadId ? threads().find((t) => t.id === leadId) : undefined;
        if (leadId && !lead) return { ok: false, error: "no such thread" };
        const title = String(a.title || lead?.title || "New workspace");
        const stackId = typeof a.stackId === "string" && a.stackId ? a.stackId : undefined;
        return { ok: true, result: { id: make(leadId, strs(a.threads), title, strs(a.projects), stackId) } };
      }
      const g = recs.find((x) => x.id === a.id);
      if (!g) return { ok: false, error: `no goal ${String(a.id)}` };
      const mine = threads().filter((t) => g.threads.includes(t.id));
      switch (action) {
        case "goal.update":
          if (a.title) [g.title, g.titleBy] = [String(a.title), "owner"];
          if (a.clearLead === true || a.lead === "") g.lead = "";
          else if (typeof a.lead === "string" && a.lead) g.lead = a.lead;
          if ("projects" in a) g.projects = strs(a.projects);
          if ("stackId" in a) g.stackId = typeof a.stackId === "string" && a.stackId ? a.stackId : undefined;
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
        case "goal.threads": {
          const add = strs(a.add);
          const rem = strs(a.remove);
          for (const x of recs) if (x !== g) x.threads = x.threads.filter((id) => !add.includes(id));
          g.threads = [...new Set([...g.threads, ...add])].filter((id) => !rem.includes(id));
          if (g.lead && !g.threads.includes(g.lead)) g.lead = "";
          break;
        }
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
  function make(lead: string, others: string[], title: string, projects: string[] = [], stackId?: string): string {
    const id = `goal_new${next++}`;
    const threadsOf = lead ? [...new Set([lead, ...others])] : [...new Set(others)];
    for (const x of recs) {
      x.threads = x.threads.filter((t) => !threadsOf.includes(t));
      if (x.lead && !x.threads.includes(x.lead)) x.lead = "";
    }
    recs = [...recs, { id, title, projects, ...(stackId ? { stackId } : {}), lead, threads: threadsOf, points: [], removed: [], createdAt: iso(), updatedAt: iso() }];
    setTimeout(() => api.emit(), 0);
    return id;
  }
  return api;
}
