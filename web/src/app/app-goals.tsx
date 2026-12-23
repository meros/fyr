// V0.goals-client (decision 0050): what the owner does to a goal, for both fronts: make one, change its list, take a
// thread in or out, finish it and delete it. Every command is the owner's press; nothing here runs by itself. A hook of
// the App in app.tsx; the screens read it through GoalsContext.

import { createContext } from "preact";
import { useContext, useEffect, useMemo, useRef } from "preact/hooks";
import { useLatest, useLive } from "./latest.ts";
import { finishPlan, goalOffer, isGoalId, type Goal, type GoalPoint, type GoalRule, type InboxView } from "../features/goals/goals.ts";
import type { MenuEntry } from "../ui/menu.ts";
import type { Thread } from "../state/types/thread.ts";
import type { useAppState } from "./app-state.tsx";
import type { useThreadActions } from "./app-actions.tsx";
import type { useNavHistory } from "./app-history.tsx";

export interface GoalsShell {
  /** every goal of the hosts in view: the open ones and those finished lately */
  goals: readonly Goal[];
  /** the goal each thread is in */
  of: ReadonlyMap<string, Goal>;
  /** null: no open goal, so the inbox has no switch */
  view: InboxView | null;
  setView(v: InboxView): void;
  /** open a goal's page */
  open(id: string): void;
  /** the sheet that makes a goal of a thread, or puts it in one */
  make(thread: string): void;
  /** a thread from the goal's page: closing it comes back here */
  openThread(g: Goal, id: string, tab?: string): void;
  /** the open thread came from this goal's page, so the owner has not left the page for good */
  away(id: string): boolean;
  /** one of `goalMenu` */
  act(act: GoalAct, g: Goal): void;
  /** the new goal's id, or null */
  create(lead: Thread, threads: readonly string[], title: string): Promise<string | null>;
  rename(g: Goal, title: string): Promise<boolean>;
  addPoint(g: Goal, text: string): Promise<boolean>;
  editPoint(g: Goal, p: GoalPoint, patch: { text?: string; check?: boolean }): Promise<boolean>;
  removePoint(g: Goal, p: GoalPoint): Promise<boolean>;
  /** the owner's word that a point is done, where Fyr saw no merge: it becomes their check, ticked */
  markDone(g: Goal, p: GoalPoint): Promise<boolean>;
  tick(g: Goal, p: GoalPoint, on: boolean): Promise<boolean>;
  join(g: Goal, threads: readonly string[]): Promise<boolean>;
  leave(g: Goal, thread: string): Promise<boolean>;
  finish(g: Goal): Promise<boolean>;
  notYet(g: Goal): Promise<boolean>;
  reopen(g: Goal): Promise<boolean>;
  remove(g: Goal): Promise<boolean>;
  /** one of the goal's rules on or off (V0.goal-rules) */
  rule(g: Goal, rule: GoalRule, on: boolean): Promise<boolean>;
  /** brings back a thread that a rule settled */
  unsettle(thread: string): void;
  /** "No" to the offer: this thread is not asked about again */
  noOffer(thread: string): void;
}

const no = () => Promise.resolve(false);
const NONE: GoalsShell = {
  goals: [], of: new Map(), view: null, setView: () => {}, open: () => {}, make: () => {}, openThread: () => {}, away: () => false, act: () => {}, create: () => Promise.resolve(null), rename: no, addPoint: no, editPoint: no, removePoint: no, markDone: no, tick: no, join: no, leave: no, finish: no, notYet: no, reopen: no, remove: no, rule: no, unsettle: () => {}, noOffer: () => {},
};

export const GoalsContext = createContext<GoalsShell>(NONE);
export const useGoals = () => useContext(GoalsContext);

/** How many threads `t` started, when Fyr offers to follow them as one goal; 0: no offer. */
export function useGoalOffer(t: Thread, threads: Record<string, Thread>): number {
  const { of } = useGoals();
  return useMemo(() => goalOffer(t, threads, of), [t, threads, of]);
}

/** What a goal's row offers in its menu, on both fronts. */
export type GoalAct = "open" | "finish" | "reopen" | "delete";
export function goalMenu(g: Goal, where: "row" | "page"): { id: GoalAct; label: string; hint?: string; key?: string }[] {
  const all: { id: GoalAct; label: string; hint?: string; key?: string }[] = [
    { id: "open", label: "Open" },
    g.finishedAt ? { id: "reopen", label: "Reopen the goal" } : { id: "finish", label: "Finish the goal…", hint: "Settles its threads. You can undo it.", key: "e" },
    { id: "delete", label: "Delete the goal…", hint: "Takes the grouping away. No thread is touched." },
  ];
  return where === "page" ? all.filter((a) => a.id !== "open") : all;
}

/** The same as menu entries, a line before Delete. */
export function goalMenuEntries(g: Goal, where: "row" | "page" = "row"): MenuEntry[] {
  return goalMenu(g, where).flatMap((a): MenuEntry[] => (a.id === "delete" ? [{ sep: true }, a] : [a]));
}

export function useGoalActions(
  c: Pick<ReturnType<typeof useAppState>, "api" | "store" | "cmds" | "phoneRef" | "modalStack" | "goalOf" | "inboxView" | "setInboxView" | "route" | "nav" | "phone" | "goalFromRef"> &
    Pick<ReturnType<typeof useNavHistory>, "navGo" | "navRef" | "navBack"> &
    Pick<ReturnType<typeof useThreadActions>, "navigateRoute" | "goHome">,
) {
  const { api, store, cmds, phoneRef, modalStack, goalOf, inboxView, setInboxView, route, nav, phone, goalFromRef, navGo, navRef, navBack, navigateRoute, goHome } = c;
  const storeRef = useLive(store);
  const routeRef = useLive(route);
  /** goals with a command on its way: a second press sends nothing */
  const busy = useRef(new Set<string>());
  // Set while the open thread was opened from a goal's page: leaving it goes back there.
  const threadId = phone ? (nav.screen.name === "thread" ? nav.screen.id : null) : route.kind === "thread" ? route.id : null;
  useEffect(() => {
    if (goalFromRef.current && goalFromRef.current.thread !== threadId) goalFromRef.current = null;
  }, [threadId, goalFromRef]);
  const gone = useRef(false);
  useEffect(() => () => void (gone.current = true), []);

  const run = async (g: Pick<Goal, "id" | "hostId">, action: string, args: Record<string, unknown> = {}): Promise<{ ok: boolean; id?: string }> => {
    const key = `${action}:${g.id}:${JSON.stringify(args)}`;
    if (busy.current.has(key)) return { ok: false };
    busy.current.add(key);
    try {
      const r = await api.command(g.hostId, action, undefined, g.id ? { id: g.id, ...args } : args);
      if (!r.ok) cmds.showError(r.error ?? "That did not work");
      return { ok: r.ok, ...(typeof r.result?.id === "string" ? { id: r.result.id } : {}) };
    } finally {
      busy.current.delete(key);
    }
  };
  /** The error of an undo, as the toast wants it. */
  const undoing = async (...steps: (() => Promise<{ ok: boolean; error?: string }>)[]): Promise<string | null> => {
    for (const s of steps) {
      const r = await s();
      if (!r.ok) return r.error ?? "the host refused";
    }
    return null;
  };
  const send = (g: Goal, action: string, args: Record<string, unknown>) => api.command(g.hostId, action, undefined, { id: g.id, ...args });

  const open = (id: string) => {
    if (phoneRef.current) navGo({ screen: { name: "goal", id }, sheet: null });
    else navigateRoute({ kind: "goal", id });
  };
  const make = (thread: string) => {
    if (phoneRef.current) navGo({ ...navRef.current, sheet: { kind: "goal", ids: [thread] } });
    else modalStack.openGoal(thread);
  };

  const join = async (g: Goal, threads: readonly string[]) => {
    const { ok } = await run(g, "goal.threads", { add: threads });
    if (ok) cmds.offerUndo(threads.length === 1 ? `In “${g.title}” now` : `${threads.length} threads are in “${g.title}” now`, () => undoing(() => send(g, "goal.threads", { remove: threads })));
    return ok;
  };

  const finish = async (g: Goal): Promise<boolean> => {
    const plan = finishPlan(g, storeRef.current.threads);
    if (plan.stops.length) {
      const names = plan.stops.slice(0, 4).map((t) => `“${t.title || "Untitled"}”`);
      const more = plan.stops.length - names.length;
      const yes = await modalStack.askConfirm({
        title: `Finish “${g.title}”?`,
        text: `${plan.stops.length === 1 ? "1 thread still works" : `${plan.stops.length} threads still work`} and would stop: ${names.join(", ")}${more ? ` and ${more} more` : ""}. Undo brings the threads back; a run that stopped stays stopped.`,
        confirm: "Finish and stop them",
        danger: true,
      });
      if (!yes) return false;
    }
    const ids = plan.settle.map((t) => t.id);
    // The owner has just confirmed these stop: the plain settle stops a run. The others go as a bulk, which the host
    // refuses for a thread that started to work since.
    const stops = new Set(plan.stops.map((t) => t.id));
    const rest = ids.filter((id) => !stops.has(id));
    const took = rest.length ? await cmds.took("thread.settle", rest, { now: true }) : [];
    if (stops.size) took.push(...(await cmds.took("thread.settle", [...stops])));
    if (!(await run(g, "goal.finish")).ok) {
      if (took.length) cmds.offerUndo(`Settled ${took.length === 1 ? "1 thread" : `${took.length} threads`}, but the goal is still open`, () => undoing(...took.map((id) => () => api.command(g.hostId, "thread.unsettle", id))));
      return false;
    }
    const kept = ids.length - took.length;
    const said = [`Finished “${g.title}”`, took.length ? `settled ${took.length === 1 ? "1 thread" : `${took.length} threads`}` : "", kept ? `${kept} could not settle` : "", plan.kept ? `${plan.kept} pinned kept` : ""].filter(Boolean).join("; ");
    cmds.offerUndo(said, () => undoing(() => send(g, "goal.reopen", {}), ...took.map((id) => () => api.command(g.hostId, "thread.unsettle", id))));
    return true;
  };

  const remove = async (g: Goal): Promise<boolean> => {
    const n = g.threads.length;
    const yes = await modalStack.askConfirm({ title: `Delete “${g.title}”?`, text: `Its list goes. ${n === 1 ? "Its thread stays as it is, on its own in the inbox." : `Its ${n} threads stay as they are, each on its own in the inbox.`}`, confirm: "Delete the goal", danger: true });
    if (!yes) return false;
    const { ok } = await run(g, "goal.delete");
    if (!ok || gone.current) return ok;
    cmds.notify(`Deleted “${g.title}”. Its threads stay.`);
    if (phoneRef.current) {
      if (navRef.current.screen.name === "goal" && navRef.current.screen.id === g.id) navBack();
    } else if (routeRef.current.kind === "goal" && routeRef.current.id === g.id) goHome();
    return ok;
  };

  const openThread = (g: Goal, id: string, tab?: string) => {
    goalFromRef.current = { thread: id, goal: g.id };
    if (phoneRef.current) navGo({ screen: { name: "thread", id, ...(tab ? { tab } : {}) }, sheet: null });
    else navigateRoute({ kind: "thread", id, ...(tab ? { tab } : {}) });
  };
  const runGoalAct = (act: GoalAct, g: Goal) => {
    if (act === "open") open(g.id);
    else if (act === "finish") void finish(g);
    else if (act === "reopen") void run(g, "goal.reopen");
    else void remove(g);
  };

  const acts = {
    setView: useLatest(setInboxView),
    open: useLatest(open),
    make: useLatest(make),
    openThread: useLatest(openThread),
    away: useLatest((id: string) => goalFromRef.current?.goal === id),
    act: useLatest(runGoalAct),
    create: useLatest(async (lead: Thread, threads: readonly string[], title: string) => {
      const r = await run({ id: "", hostId: lead.hostId }, "goal.create", { lead: lead.id, threads: [lead.id, ...threads], ...(title.trim() ? { title: title.trim() } : {}) });
      return r.ok ? (r.id ?? null) : null;
    }),
    rename: useLatest(async (g: Goal, title: string) => (await run(g, "goal.update", { title })).ok),
    addPoint: useLatest(async (g: Goal, text: string) => (await run(g, "goal.points", { points: [{ text }] })).ok),
    editPoint: useLatest(async (g: Goal, p: GoalPoint, patch: { text?: string; check?: boolean }) => (await run(g, "goal.points", { points: [{ id: p.id, ...patch }] })).ok),
    removePoint: useLatest(async (g: Goal, p: GoalPoint) => {
      const { ok } = await run(g, "goal.points", { points: [{ id: p.id, remove: true }] });
      if (ok) cmds.offerUndo(`Removed “${p.text}”`, () => undoing(() => send(g, "goal.points", { points: [{ id: p.id, restore: true }] })));
      return ok;
    }),
    markDone: useLatest(async (g: Goal, p: GoalPoint) => {
      if (!(await run(g, "goal.points", { points: [{ id: p.id, check: true }] })).ok) return false;
      const { ok } = await run(g, "goal.tick", { point: p.id, on: true });
      if (ok) cmds.offerUndo(`Done: “${p.text}”`, () => undoing(() => send(g, "goal.tick", { point: p.id, on: false }), () => send(g, "goal.points", { points: [{ id: p.id, check: false }] })));
      return ok;
    }),
    tick: useLatest(async (g: Goal, p: GoalPoint, on: boolean) => (await run(g, "goal.tick", { point: p.id, on })).ok),
    join: useLatest(join),
    leave: useLatest(async (g: Goal, thread: string) => {
      const { ok } = await run(g, "goal.threads", { remove: [thread] });
      if (ok) cmds.offerUndo(`Out of “${g.title}”`, () => undoing(() => send(g, "goal.threads", { add: [thread] })));
      return ok;
    }),
    finish: useLatest(finish),
    notYet: useLatest(async (g: Goal) => (await run(g, "goal.notYet")).ok),
    reopen: useLatest(async (g: Goal) => (await run(g, "goal.reopen")).ok),
    remove: useLatest(remove),
    rule: useLatest(async (g: Goal, rule: GoalRule, on: boolean) => (await run(g, "goal.rule", { rule, on })).ok),
    unsettle: useLatest((thread: string) => void cmds.run("thread.unsettle", [thread])),
    noOffer: useLatest((thread: string) => void cmds.run("thread.noGoalOffer", [thread])),
  };
  // eslint-disable-next-line react-hooks/exhaustive-deps -- the steps keep their identity (useLatest); a screen draws again when the goals or the view change
  const shell = useMemo<GoalsShell>(() => ({ goals: store.goals, of: goalOf, view: inboxView, ...acts }), [store.goals, goalOf, inboxView]);

  const goalById = (id: string | null | undefined): Goal | undefined => (isGoalId(id) ? store.goals.find((g) => g.id === id) : undefined);
  return { goalsShell: shell, goalById };
}
