// V0.goals-client, V0.workspace-ux (decisions 0050, 0054): what the owner does to a workspace, for both fronts: make
// one, change its list, take a thread in or out, manage lead and projects, close it and delete it. Every command is
// the owner's press; nothing here runs by itself. A hook of the App in app.tsx; screens read it through GoalsContext.

import { createContext } from "preact";
import { useContext, useEffect, useMemo, useRef } from "preact/hooks";
import { useLatest, useLive } from "./latest.ts";
import { finishPlan, goalOffer, isGoalId, parseTryError, type Goal, type GoalPoint, type GoalRule, type InboxView, type TryProblem } from "../features/goals/goals.ts";
import { commitPrompt } from "../features/goals/ship.ts";
import { hostDisplayName, type HostLiveSlot, type Stack, type StackProject } from "../features/projects/stacks.ts";
import type { HostId } from "../state/hostid.ts";
import type { MenuEntry } from "../ui/menu.ts";
import type { Thread } from "../state/types/thread.ts";
import type { useAppState } from "./app-state.tsx";
import type { useThreadActions } from "./app-actions.tsx";
import type { useNavHistory } from "./app-history.tsx";

export interface GoalsShell {
  /** every workspace of the hosts in view: the open ones and those closed lately */
  goals: readonly Goal[];
  /** V0.workspace-stacks-ui: every host's owner-only stacks and active live slots */
  stacks: readonly Stack[];
  liveSlots: readonly HostLiveSlot[];
  /** the workspace each thread is in */
  of: ReadonlyMap<string, Goal>;
  /** null: no open workspace, so the inbox has no switch */
  view: InboxView | null;
  setView(v: InboxView): void;
  /** V0.workspace-core: whether `hostId` advertises capabilities.workspaces for multi-project / owner-led commands */
  canWorkspaces(hostId: HostId): boolean;
  /** open a workspace's page */
  open(id: string): void;
  /** V0.workspace-stacks-ui: open a Stack editor in Settings → Projects */
  openStack(stackId: string): void;
  /** the sheet that makes a workspace of a thread, or puts it in one */
  make(thread: string): void;
  /** open the Add threads sheet for an existing workspace (works for owner-led workspaces too) */
  addThreads(g: Goal): void;
  /** open NewThreadFormView pre-bound to this workspace (or asLead to start a Lead thread) */
  newThread(g: Goal, asLead?: boolean): void;
  /** a thread from the workspace's page: closing it comes back here */
  openThread(g: Goal, id: string, tab?: string): void;
  /** the open thread came from this workspace's page, so the owner has not left the page for good */
  away(id: string): boolean;
  /** one of `goalMenu` */
  act(act: GoalAct, g: Goal): void;
  /** the new workspace's id, or null */
  create(lead: Thread, threads: readonly string[], title: string): Promise<string | null>;
  /** V0.workspace-ux, V0.workspace-stacks-ui: create an owner-led workspace with 0 threads (requires capabilities.workspaces) */
  createWorkspace(hostId: HostId, title: string, projects: readonly string[], stackId?: string): Promise<string | null>;
  rename(g: Goal, title: string): Promise<boolean>;
  /** V0.workspace-ux: set or step down Lead (null clears Lead; requires capabilities.workspaces) */
  setLead(g: Goal, threadId: string | null): Promise<boolean>;
  /** V0.workspace-ux: update ordered host project IDs in scope (requires capabilities.workspaces) */
  setProjects(g: Goal, projects: readonly string[]): Promise<boolean>;
  /** V0.workspace-stacks-ui: attach or detach a Stack on a workspace */
  setStack(g: Goal, stackId: string): Promise<boolean>;
  /** V0.workspace-stacks-ui: 1-press Save as stack… — creates Stack, optionally allows TryCmd, and attaches it to g */
  saveStack(g: Goal, args: { name: string; projects: StackProject[]; tryCmd: string; allowTry: boolean }): Promise<string | null>;
  /** V0.workspace-stacks-ui: run owner-triggered workspace.try immediately; returns null on launch or structured TryProblem */
  tryWorkspace(g: Goal, allowDirtyHead?: boolean): Promise<TryProblem | null>;
  /** V0.workspace-stacks-ui: run owner-triggered workspace.rollback immediately */
  rollbackWorkspace(g: Goal): Promise<string | null>;
  /** V0.workspace-stacks-ui: run selective per-branch workspace.ship; returns error string or null */
  shipWorkspace(g: Goal, branches: { thread: string; change: string }[], ordered: boolean): Promise<string | null>;
  /** V0.workspace-stacks-ui: 1-tap Ask thread to commit on a dirty branch */
  askCommit(threadId: string, branch: string, purpose: "ship" | "try"): Promise<boolean>;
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
  /** one of the workspace's rules on or off (V0.goal-rules) */
  rule(g: Goal, rule: GoalRule, on: boolean): Promise<boolean>;
  /** brings back a thread that a rule settled */
  unsettle(thread: string): void;
  /** "No" to the offer: this thread is not asked about again */
  noOffer(thread: string): void;
}

const no = () => Promise.resolve(false);
const NONE: GoalsShell = {
  goals: [],
  stacks: [],
  liveSlots: [],
  of: new Map(),
  view: null,
  setView: () => {},
  canWorkspaces: () => false,
  open: () => {},
  openStack: () => {},
  make: () => {},
  addThreads: () => {},
  newThread: () => {},
  openThread: () => {},
  away: () => false,
  act: () => {},
  create: () => Promise.resolve(null),
  createWorkspace: () => Promise.resolve(null),
  rename: no,
  setLead: no,
  setProjects: no,
  setStack: no,
  saveStack: () => Promise.resolve("Unavailable"),
  tryWorkspace: () => Promise.resolve({ kind: "error", message: "Unavailable" }),
  rollbackWorkspace: () => Promise.resolve("Unavailable"),
  shipWorkspace: () => Promise.resolve("Unavailable"),
  askCommit: no,
  addPoint: no,
  editPoint: no,
  removePoint: no,
  markDone: no,
  tick: no,
  join: no,
  leave: no,
  finish: no,
  notYet: no,
  reopen: no,
  remove: no,
  rule: no,
  unsettle: () => {},
  noOffer: () => {},
};

export const GoalsContext = createContext<GoalsShell>(NONE);
export const useGoals = () => useContext(GoalsContext);

/** How many threads `t` started, when Fyr offers to follow them as one workspace; 0: no offer. */
export function useGoalOffer(t: Thread, threads: Record<string, Thread>): number {
  const { of } = useGoals();
  return useMemo(() => goalOffer(t, threads, of), [t, threads, of]);
}

/** What a workspace's row offers in its menu, on both fronts. */
export type GoalAct = "open" | "finish" | "reopen" | "delete";
export function goalMenu(g: Goal, where: "row" | "page"): { id: GoalAct; label: string; hint?: string; key?: string }[] {
  const all: { id: GoalAct; label: string; hint?: string; key?: string }[] = [
    { id: "open", label: "Open" },
    g.finishedAt ? { id: "reopen", label: "Reopen workspace" } : { id: "finish", label: "Close workspace…", hint: "Settles its threads. You can undo it.", key: "e" },
    { id: "delete", label: "Delete workspace…", hint: "Takes the grouping away. No thread is touched." },
  ];
  return where === "page" ? all.filter((a) => a.id !== "open") : all;
}

/** The same as menu entries, a line before Delete. */
export function goalMenuEntries(g: Goal, where: "row" | "page" = "row"): MenuEntry[] {
  return goalMenu(g, where).flatMap((a): MenuEntry[] => (a.id === "delete" ? [{ sep: true }, a] : [a]));
}

export function useGoalActions(
  c: Pick<ReturnType<typeof useAppState>, "api" | "store" | "fullStore" | "cmds" | "phoneRef" | "modalStack" | "goalOf" | "inboxView" | "setInboxView" | "route" | "nav" | "phone" | "goalFromRef"> &
    Pick<ReturnType<typeof useNavHistory>, "navGo" | "navRef" | "navBack"> &
    Pick<ReturnType<typeof useThreadActions>, "navigateRoute" | "goHome" | "openSettings">,
) {
  const { api, store, fullStore, cmds, phoneRef, modalStack, goalOf, inboxView, setInboxView, route, nav, phone, goalFromRef, navGo, navRef, navBack, navigateRoute, goHome, openSettings } = c;
  const storeRef = useLive(store);
  const fullRef = useLive(fullStore);
  const routeRef = useLive(route);
  /** workspaces with a command on its way: a second press sends nothing */
  const busy = useRef(new Set<string>());
  // Set while the open thread was opened from a workspace's page: leaving it goes back there.
  const threadId = phone ? (nav.screen.name === "thread" ? nav.screen.id : null) : route.kind === "thread" ? route.id : null;
  useEffect(() => {
    if (goalFromRef.current && goalFromRef.current.thread !== threadId) goalFromRef.current = null;
  }, [threadId, goalFromRef]);
  const gone = useRef(false);
  useEffect(() => () => void (gone.current = true), []);

  const canWorkspaces = (hostId: HostId): boolean => storeRef.current.hosts[hostId]?.capabilities?.workspaces === true;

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
  const openStack = (stackId: string) => {
    if (phoneRef.current) navGo({ screen: { name: "settings", page: "projects", sub: `stack/${stackId}` }, sheet: null });
    else openSettings({ page: "projects", sub: `stack/${stackId}` });
  };
  const make = (thread: string) => {
    if (phoneRef.current) navGo({ ...navRef.current, sheet: { kind: "goal", ids: [thread] } });
    else modalStack.openGoal(thread);
  };
  const addThreads = (g: Goal) => {
    if (phoneRef.current) navGo({ ...navRef.current, sheet: { kind: "goal", goalId: g.id, ...(g.lead ? { ids: [g.lead] } : {}) } });
    else modalStack.openGoalAdd(g.id);
  };
  const newThread = (g: Goal, asLead = false) => {
    if (phoneRef.current) navGo({ screen: { name: "new", goalId: g.id, ...(asLead ? { asLead: true } : {}) }, sheet: null });
    else modalStack.openNew({ goalId: g.id, ...(asLead ? { asLead: true } : {}) });
  };

  const join = async (g: Goal, threads: readonly string[]) => {
    const { ok } = await run(g, "goal.threads", { add: threads });
    if (ok) cmds.offerUndo(threads.length === 1 ? `In “${g.title}” now` : `${threads.length} threads are in “${g.title}” now`, () => undoing(() => send(g, "goal.threads", { remove: threads })));
    return ok;
  };

  const finish = async (g: Goal): Promise<boolean> => {
    const plan = finishPlan(g, storeRef.current.threads);
    const hasBranchWarn = plan.unpushed.length > 0 || plan.openPrs.length > 0;
    const isLive = !!g.liveSlot;
    const hostName = hostDisplayName(g.hostId, fullRef.current.hostList);
    const stack = g.stackId ? fullRef.current.stacks.find((s) => s.id === g.stackId) : undefined;
    const canRollback = isLive && !!(stack?.rollbackCmd && stack.rollbackAllowed);
    let rollbackCheck: { label: string; checked: boolean } | undefined;
    if (plan.stops.length || hasBranchWarn || isLive) {
      const parts: string[] = [];
      if (isLive) {
        parts.push(`This workspace is currently live on ${hostName}.`);
      }
      if (plan.stops.length) {
        const names = plan.stops.slice(0, 4).map((t) => `“${t.title || "Untitled"}”`);
        const more = plan.stops.length - names.length;
        parts.push(`${plan.stops.length === 1 ? "1 thread still works" : `${plan.stops.length} threads still work`} and would stop: ${names.join(", ")}${more ? ` and ${more} more` : ""}.`);
      }
      if (hasBranchWarn) {
        const bParts = [
          plan.unpushed.length ? (plan.unpushed.length === 1 ? "1 local branch has unpushed commits" : `${plan.unpushed.length} local branches have unpushed commits`) : "",
          plan.openPrs.length ? (plan.openPrs.length === 1 ? "1 pull request is still open" : `${plan.openPrs.length} pull requests are still open`) : "",
        ].filter(Boolean);
        parts.push(`${bParts.join(" and ")}. Their branches stay as they are.`);
      }
      parts.push(plan.stops.length ? "Undo brings the threads back; a run that stopped stays stopped." : "You can undo closing the workspace.");
      if (canRollback) rollbackCheck = { label: `Also roll back ${hostName}`, checked: false };
      const yes = await modalStack.askConfirm({
        title: `Close “${g.title}”?`,
        text: parts.join(" "),
        ...(rollbackCheck ? { check: rollbackCheck } : {}),
        confirm: plan.stops.length ? "Close and stop them" : "Close workspace",
        danger: true,
      });
      if (!yes) return false;
    }
    if (rollbackCheck?.checked) {
      const rb = await api.command(g.hostId, "workspace.rollback", undefined, { id: g.id });
      if (!rb.ok) {
        cmds.showError(rb.error ?? `Could not start rollback on ${hostName}`);
        return false;
      }
    }
    const ids = plan.settle.map((t) => t.id);
    // The owner has just confirmed these stop: the plain settle stops a run. The others go as a bulk, which the host
    // refuses for a thread that started to work since.
    const stops = new Set(plan.stops.map((t) => t.id));
    const rest = ids.filter((id) => !stops.has(id));
    const took = rest.length ? await cmds.took("thread.settle", rest, { now: true }) : [];
    if (stops.size) took.push(...(await cmds.took("thread.settle", [...stops])));
    if (!(await run(g, "goal.finish")).ok) {
      if (took.length) cmds.offerUndo(`Settled ${took.length === 1 ? "1 thread" : `${took.length} threads`}, but the workspace is still open`, () => undoing(...took.map((id) => () => api.command(g.hostId, "thread.unsettle", id))));
      return false;
    }
    const kept = ids.length - took.length;
    const said = [`Closed “${g.title}”`, took.length ? `settled ${took.length === 1 ? "1 thread" : `${took.length} threads`}` : "", kept ? `${kept} could not settle` : "", plan.kept ? `${plan.kept} pinned kept` : ""].filter(Boolean).join("; ");
    cmds.offerUndo(said, () => undoing(() => send(g, "goal.reopen", {}), ...took.map((id) => () => api.command(g.hostId, "thread.unsettle", id))));
    return true;
  };

  const remove = async (g: Goal): Promise<boolean> => {
    const n = g.threads.length;
    const yes = await modalStack.askConfirm({ title: `Delete “${g.title}”?`, text: `Its list goes. ${n === 0 ? "No thread is affected." : n === 1 ? "Its thread stays as it is, on its own in the inbox." : `Its ${n} threads stay as they are, each on its own in the inbox.`}`, confirm: "Delete workspace", danger: true });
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
    canWorkspaces: useLatest(canWorkspaces),
    open: useLatest(open),
    openStack: useLatest(openStack),
    make: useLatest(make),
    addThreads: useLatest(addThreads),
    newThread: useLatest(newThread),
    openThread: useLatest(openThread),
    away: useLatest((id: string) => goalFromRef.current?.goal === id),
    act: useLatest(runGoalAct),
    create: useLatest(async (lead: Thread, threads: readonly string[], title: string) => {
      const r = await run({ id: "", hostId: lead.hostId }, "goal.create", { lead: lead.id, threads: [lead.id, ...threads], ...(title.trim() ? { title: title.trim() } : {}) });
      return r.ok ? (r.id ?? null) : null;
    }),
    createWorkspace: useLatest(async (hostId: HostId, title: string, projects: readonly string[], stackId?: string) => {
      if (!canWorkspaces(hostId)) {
        cmds.showError("Update this host to create owner-led workspaces.");
        return null;
      }
      const r = await run({ id: "", hostId }, "goal.create", {
        ...(title.trim() ? { title: title.trim() } : {}),
        ...(projects.length ? { projects: [...projects] } : {}),
        ...(stackId ? { stackId } : {}),
      });
      return r.ok ? (r.id ?? null) : null;
    }),
    rename: useLatest(async (g: Goal, title: string) => (await run(g, "goal.update", { title })).ok),
    setLead: useLatest(async (g: Goal, threadId: string | null) => {
      if (!canWorkspaces(g.hostId)) {
        cmds.showError("Update this host to change the workspace lead.");
        return false;
      }
      const args = threadId ? { lead: threadId } : { clearLead: true, lead: "" };
      return (await run(g, "goal.update", args)).ok;
    }),
    setProjects: useLatest(async (g: Goal, projects: readonly string[]) => {
      if (!canWorkspaces(g.hostId)) {
        cmds.showError("Update this host to edit workspace projects.");
        return false;
      }
      return (await run(g, "goal.update", { projects: [...projects] })).ok;
    }),
    setStack: useLatest(async (g: Goal, stackId: string) => {
      if (!canWorkspaces(g.hostId)) {
        cmds.showError("Update this host to attach a stack.");
        return false;
      }
      return (await run(g, "goal.update", { stackId })).ok;
    }),
    saveStack: useLatest(async (g: Goal, a: { name: string; projects: StackProject[]; tryCmd: string; allowTry: boolean }): Promise<string | null> => {
      const created = await api.command(g.hostId, "stack.create", undefined, {
        name: a.name,
        projects: a.projects,
        ...(a.tryCmd ? { tryCmd: a.tryCmd } : {}),
      });
      if (!created.ok || typeof created.result?.id !== "string") return created.error ?? "Could not create the stack.";
      const sid = created.result.id;
      if (a.tryCmd && a.allowTry) {
        const allowed = await api.command(g.hostId, "stack.update", undefined, { id: sid, tryAllowed: true });
        if (!allowed.ok) return allowed.error ?? "Stack saved, but could not allow try command.";
      }
      const attached = await api.command(g.hostId, "goal.update", undefined, { id: g.id, stackId: sid });
      if (!attached.ok) return attached.error ?? "Stack saved, but could not attach it to this workspace.";
      cmds.notify(`Saved and attached stack “${a.name}”`);
      return null;
    }),
    tryWorkspace: useLatest(async (g: Goal, allowDirtyHead = false): Promise<TryProblem | null> => {
      const r = await api.command(g.hostId, "workspace.try", undefined, { id: g.id, ...(allowDirtyHead ? { allowDirtyHead: true } : {}) });
      if (r.ok) return null;
      return parseTryError(r, g.hostId, storeRef.current.threads);
    }),
    rollbackWorkspace: useLatest(async (g: Goal): Promise<string | null> => {
      const r = await api.command(g.hostId, "workspace.rollback", undefined, { id: g.id });
      if (r.ok) return null;
      const err = r.error ?? "Rollback could not start.";
      cmds.showError(err);
      return err;
    }),
    shipWorkspace: useLatest(async (g: Goal, branches: { thread: string; change: string }[], ordered: boolean): Promise<string | null> => {
      const r = await api.command(g.hostId, "workspace.ship", undefined, { id: g.id, branches, ordered });
      if (!r.ok) return r.error ?? "Could not ship the selected branches.";
      cmds.notify(branches.length === 1 ? "Sent ship instruction to 1 branch" : `Sent ship instructions to ${branches.length} branches`);
      return null;
    }),
    askCommit: useLatest(async (threadId: string, branch: string, purpose: "ship" | "try"): Promise<boolean> => {
      const text = commitPrompt(branch, purpose);
      const ok = await cmds.send(threadId, { text });
      if (ok) cmds.notify(`Asked thread to commit ${branch}`);
      return ok;
    }),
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
  // eslint-disable-next-line react-hooks/exhaustive-deps -- the steps keep their identity (useLatest); a screen draws again when the goals, stacks, liveSlots or view change
  const shell = useMemo<GoalsShell>(() => ({ goals: store.goals, stacks: fullStore.stacks, liveSlots: fullStore.liveSlots, of: goalOf, view: inboxView, ...acts }), [store.goals, fullStore.stacks, fullStore.liveSlots, goalOf, inboxView]);

  const goalById = (id: string | null | undefined): Goal | undefined => (isGoalId(id) ? store.goals.find((g) => g.id === id) : undefined);
  return { goalsShell: shell, goalById };
}
