// What the owner does to threads and desktop routes: open, close, navigate AppRoute (home | thread | changes | settings),
// settle, archive, snooze, mark unseen, and where the desktop goes when threads leave the list.
// A hook of the App in app.tsx; it takes and returns plain objects.

import { useRef } from "preact/hooks";
import { useLive } from "./latest.ts";
import type { Thread } from "../state/types/thread.ts";
import { resumeHeld } from "../features/snooze-quiet/hold.ts";
import { bulkSettle, bulkSettleText, sectionOf } from "../features/inbox/inbox-order.ts";
import { afterSettle } from "../features/inbox/selection.ts";
import { leaveAfterHost } from "../features/thread/leave.ts";
import { closeView, markedUnseen, openView } from "../state/seen.ts";
import { snoozeChoices, snoozeCommand, type SnoozeChoice } from "../features/snooze-quiet/snooze.ts";
import { settleRun } from "../features/thread/actions.ts";
import { SETTLE_DONE_TOAST } from "../ui/menu.ts";
import { isDeskEntry, recordRoute, type OpenCause } from "./desk-history.ts";
import { HOME_ROUTE, type AppRoute } from "./route.ts";
import { isGoalId } from "../features/goals/goals.ts";
import type { PageRef } from "../settings/settings-nav.ts";
import type { useAppState } from "./app-state.tsx";

export function useThreadActions(
  c: Pick<
    ReturnType<typeof useAppState>,
    | "store"
    | "route"
    | "setRoute"
    | "lastSettingsAtRef"
    | "setLastOpen"
    | "sel"
    | "selRow"
    | "zone"
    | "setZone"
    | "picked"
    | "setPicked"
    | "modalStack"
    | "setTracker"
    | "phoneRef"
    | "cmds"
    | "sec"
    | "order"
    | "walkRows"
    | "roundFromRef"
    | "goalFromRef"
  >,
) {
  const { store, route, setRoute, lastSettingsAtRef, setLastOpen, sel, selRow, zone, setZone, picked, setPicked, modalStack, setTracker, phoneRef, cmds, sec, order, walkRows, roundFromRef, goalFromRef } = c;
  // ---- navigation & actions (#41: run, undo, toasts and errors live in useThreadCommands) ----

  /** V0.145, V0.ux-shell-routing-scope: on desktop every route (`home | thread | changes | settings`) is synced with
   *  browser history and URL params. The phone keeps its own history (nav.ts). */
  const deskAtRef = useRef(0);
  const routeRef = useLive(route);
  const selRef = useLive(sel);
  const zoneRef = useLive(zone);
  const orderRef = useLive(order);
  const walkRowsRef = useLive(walkRows);

  const navigateRoute = (to: AppRoute, cause: OpenCause = "owner", mode?: "push" | "replace") => {
    // V0.goals-client: opening a goal's row opens the goal's page, whichever list, card or key the press came from.
    const next: AppRoute = to.kind === "thread" && isGoalId(to.id) ? { kind: "goal", id: to.id } : to;
    if (!phoneRef.current) deskAtRef.current = recordRoute(next, cause, mode);
    if (next.kind === "settings") lastSettingsAtRef.current = next.at;
    setRoute(next);
    if (next.kind === "thread") {
      setLastOpen(next.id);
      setTracker((tr) => openView(tr, next.id, Date.now(), document.hasFocus()));
      setZone("thread");
    } else {
      setTracker((tr) => closeView(tr));
      if (next.kind === "home") setLastOpen(null);
      if (next.kind === "goal") setLastOpen(next.id);
      setZone("list");
    }
  };

  const openThread = (id: string, cause: OpenCause = "owner") => navigateRoute({ kind: "thread", id }, cause);

  const goHome = (cause: OpenCause = "owner") => navigateRoute(HOME_ROUTE, cause);

  /** V0.status-home: the owner closes the open thread (Esc in list, a click on empty space): returns to home. */
  const closeThread = () => {
    const cur = routeRef.current;
    if (cur.kind !== "thread" && cur.kind !== "goal") return;
    // V0.round: a thread (or a goal's page) opened from the round goes back to it, over the entry it came from.
    if (roundFromRef.current === cur.id) {
      if (isDeskEntry(history.state) && history.state.desk > 0) history.back();
      else navigateRoute({ kind: "round" });
      return;
    }
    // V0.goals-client: the same for a thread opened from a goal's page.
    if (goalFromRef.current?.thread === cur.id) {
      if (isDeskEntry(history.state) && history.state.desk > 0) history.back();
      else navigateRoute({ kind: "goal", id: goalFromRef.current.goal });
      return;
    }
    goHome();
  };

  /** V0.board-view: toggle or navigate to Changes in the main pane. */
  const openBoard = () => {
    navigateRoute(routeRef.current.kind === "changes" ? HOME_ROUTE : { kind: "changes" }, "owner");
  };

  /** Decision 0049 (Pillar 2): open desktop Settings in the main pane (or toggle back to home when gear is clicked
   *  without a specific target while already on Settings). */
  const openSettings = (at?: PageRef, mode?: "push" | "replace") => {
    if (at) return navigateRoute({ kind: "settings", at }, "owner", mode);
    if (routeRef.current.kind === "settings") return goHome();
    navigateRoute({ kind: "settings", at: lastSettingsAtRef.current }, "owner", mode);
  };

  /** The thread an action applies to: the open thread when the thread pane has focus, else the selected row. */
  const target = (): string | null => (zone === "thread" && route.kind === "thread" ? route.id : sel);

  /** V0.settle-leaves, V0.app-shell-tidy: threads that left the list (settled, archived, snoozed) are let go, from the
   *  list and from the thread pane alike: the next row opens, else the status screen. */
  const leaveGone = (ids: string[]) => {
    if (phoneRef.current) return;
    const cur = routeRef.current;
    if (cur.kind === "thread" && (roundFromRef.current === cur.id || goalFromRef.current?.thread === cur.id) && ids.includes(cur.id)) return closeThread();
    // V0.goals-client: a goal's row stays when one of its threads leaves; the goal's page is the place to go on from.
    if (cur.kind === "thread" && ids.includes(cur.id) && isGoalId(selRef.current)) return navigateRoute({ kind: "goal", id: selRef.current! });
    const to = afterSettle(orderRef.current, selRef.current, ids, walkRowsRef.current);
    if (to === "stay") return;
    if (to === "home") return cur.kind === "thread" ? closeThread() : setLastOpen(null);
    const z = zoneRef.current;
    if (cur.kind === "thread") openThread(to);
    else setLastOpen(to);
    setZone(z);
  };

  /** V0.203: settles now; on a running thread the host stops the run, and the toast says so. */
  const settle = (id: string) => {
    if (cmds.isBusy("thread.settle", id)) return Promise.resolve();
    return leaveAfterHost(cmds.took("thread.settle", [id], undefined, settleRun(store.threads[id])), leaveGone);
  };

  /** V0.203: the explicit wait, or its cancel when it is armed. The thread stays where it is. */
  const settleWhenDone = (id: string) => {
    const act = store.threads[id]?.settleWhenDone ? "thread.unsettle" : "thread.settleWhenDone";
    if (cmds.isBusy(act, id)) return Promise.resolve(0);
    return store.threads[id]?.settleWhenDone ? cmds.run("thread.unsettle", [id]) : cmds.run("thread.settleWhenDone", [id], undefined, { label: () => SETTLE_DONE_TOAST });
  };

  /** V0.162: every bulk settle, desktop and phone, goes through here: pinned threads are left out and counted. */
  const settleBulk = (ids: string[], o: { sweep?: boolean; unreadKept?: number } = {}): Promise<string[]> => {
    const r = bulkSettle(
      ids.map((id) => store.threads[id]).filter((t): t is Thread => !!t),
      o.sweep,
    );
    const { ids: take, kept, running, held, stopped } = r;
    const unread = r.unread + (o.unreadKept ?? 0); // V0.189: what the phone's Select all left out
    if (!take.length) {
      if (kept || unread || running || held || stopped) cmds.notify(bulkSettleText(0, kept, unread, running, held, stopped));
      else cmds.showError("Nothing here can be settled");
      return Promise.resolve([]);
    }
    return cmds.took("thread.settle", take, { now: true }, { label: (n) => bulkSettleText(n, kept, unread, running, held, stopped) });
  };

  const settleGroup = () => {
    let ids = [...picked];
    const sweep = !ids.length; // V0.189: the marked row's whole section; picked rows are the owner's explicit choice
    if (sweep && sel) {
      const k = sectionOf(store.threads[sel] ?? selRow);
      if (k) ids = sec[k].map((t) => t.id);
    }
    setPicked(new Set());
    return leaveAfterHost(settleBulk(ids, { sweep }), leaveGone);
  };

  /** V0.settle-subgroup, V0.ux-inbox-vocabulary-queue: "Settle all" on Your move -> Settle (sweep=false) and Finished (sweep=true). */
  const settleAll = (ids: string[], sweep = false) => leaveAfterHost(settleBulk(ids, { sweep }), leaveGone);

  /** V0.hold-and-stopped: "Resume all" on one holder's threads. */
  const resumeAll = (ids: string[]) => resumeHeld(cmds, ids);

  const archive = (ids: string[]) => {
    setPicked(new Set());
    return leaveAfterHost(cmds.took("thread.archive", ids), leaveGone);
  };

  const openSnooze = (ids: string[]) => {
    if (!ids.length) return;
    modalStack.openSnoozeDialog(ids);
  };

  const snoozeList = (ids: string[]) => snoozeChoices(new Date(), ids.flatMap((id) => store.threads[id] ?? []));

  const snooze = (p: Pick<SnoozeChoice, "until" | "done" | "ids">, ids: string[]) => {
    const c = snoozeCommand(p, ids);
    modalStack.closeKind("snooze");
    setPicked(new Set());
    return leaveAfterHost(cmds.took(c.action, c.ids, c.args), leaveGone);
  };

  /** V0.snooze-until-wake, V0.snooze-every-wait: a snooze until one of the thread's waits ends, with no dialog. */
  const snoozeUntilWait = (ids: string[], rule: string) => {
    return leaveAfterHost(cmds.took("thread.snoozeUntilWait", ids, { rule }), leaveGone);
  };

  const markUnseen = (id: string) => {
    if (cmds.isBusy("thread.markUnseen", id)) return Promise.resolve(0);
    if (route.kind === "thread" && route.id === id) setTracker((tr) => markedUnseen(tr));
    return cmds.run("thread.markUnseen", [id]);
  };

  return {
    deskAtRef,
    navigateRoute,
    openThread,
    goHome,
    closeThread,
    openBoard,
    openSettings,
    target,
    settle,
    settleWhenDone,
    settleBulk,
    settleGroup,
    resumeAll,
    settleAll,
    archive,
    openSnooze,
    snoozeList,
    snooze,
    snoozeUntilWait,
    markUnseen,
  };
}
