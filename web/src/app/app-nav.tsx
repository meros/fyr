// History on both fronts (the phone's screens; the desktop's Back and Forward over AppRoute), seen tracking on phone,
// the phone's thread actions, and the way Settings and undeclared work navigate on either front.

import { useEffect, useMemo, useRef } from "preact/hooks";
import { type PageRef } from "../settings/settings-nav.ts";
import { lookupThread } from "../features/hosts/host-load.ts";
import { type UndNav } from "../features/hosts/undeclared-ctx.tsx";
import type { LeavingActions } from "./shell-context.tsx";
import { backTarget, listenPopState, phoneSettingsScreen, routeOfPhoneScreen } from "./nav.ts";
import { seedPhoneHistory } from "./back-layer.ts";
import { navTransition } from "./native.ts";
import { settleRun } from "../features/thread/actions.ts";
import { leaveAfterHost } from "../features/thread/leave.ts";
import { isDeskEntry, popRouteStep } from "./desk-history.ts";
import { parseRoute, routesEqual } from "./route.ts";
import { closeView, openView } from "../state/seen.ts";
import type { useAppState } from "./app-state.tsx";
import type { useThreadActions } from "./app-actions.tsx";
import type { useProjectActions } from "./app-projects.tsx";
import type { useNavHistory } from "./app-history.tsx";

export function usePhoneNav(
  c: Pick<ReturnType<typeof useAppState>, "store" | "fullStore" | "threadsRef" | "route" | "phone" | "phoneRef" | "cmds" | "nav" | "setNav" | "setTracker"> &
    Pick<ReturnType<typeof useThreadActions>, "deskAtRef" | "navigateRoute" | "openSettings" | "settleWhenDone" | "settleBulk" | "markUnseen"> &
    Pick<ReturnType<typeof useProjectActions>, "directory" | "create"> &
    Pick<ReturnType<typeof useNavHistory>, "navGo" | "navRef" | "leaveOpenThread" | "navReplace" | "navBack">,
) {
  const { store, fullStore, threadsRef, route, phone, phoneRef, cmds, nav, setNav, setTracker, deskAtRef, navigateRoute, openSettings, settleWhenDone, settleBulk, markUnseen, directory, create, navGo, navRef, leaveOpenThread, navReplace, navBack } = c;

  // Build the phone history once; the listener attaches whenever the phone layout is active.
  const navInit = useRef(false);
  useEffect(() => {
    if (!phone) return;
    if (!navInit.current) {
      navInit.current = true;
      setNav(seedPhoneHistory());
    }
    return listenPopState(window, { search: () => location.search, current: () => navRef.current, set: setNav, slide: (apply) => navTransition("back", apply) });
  }, [phone, navRef, setNav]);

  // V0.145, V0.ux-shell-routing-scope: Back and Forward on desktop navigate across all AppRoute variants
  // (`home | thread | changes | settings`). Archived/deleted threads are skipped in the direction of travel.
  const routeRef = useRef(route);
  routeRef.current = route;
  const wasPhoneRef = useRef(phone);
  /* eslint-disable react-hooks/exhaustive-deps -- the desktop popstate listener is set once per front; navigateRoute reads live refs */
  useEffect(() => {
    const cameFromPhone = wasPhoneRef.current && !phone;
    wasPhoneRef.current = phone;
    if (phone) return;
    if (cameFromPhone) {
      const fromPhone = routeOfPhoneScreen(navRef.current.screen);
      if (!routesEqual(fromPhone, routeRef.current)) navigateRoute(fromPhone, "auto", "replace");
    } else if (routeRef.current.kind === "goal" && new URLSearchParams(location.search).has("goal")) {
      // V0.workspace-ux: legacy ?goal=<hostId>/<id> URLs redirect cleanly to ?ws=<hostId>/<id>.
      navigateRoute(routeRef.current, "auto", "replace");
    }
    if (isDeskEntry(history.state)) deskAtRef.current = history.state.desk;
    const onPop = (e: PopStateEvent) => {
      const gone = (id: string) => {
        const t = threadsRef.current[id];
        return !t || t.attention.state === "archived";
      };
      const step = popRouteStep(e.state, deskAtRef.current, routeRef.current, gone);
      if (isDeskEntry(e.state)) deskAtRef.current = e.state.desk;
      if (!step) {
        const fromUrl = parseRoute(location.search);
        if (!routesEqual(fromUrl, routeRef.current)) navigateRoute(fromUrl, "auto");
        return;
      }
      if ("skip" in step) history.go(step.skip);
      else navigateRoute(step.route, "auto");
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, [phone]);
  /* eslint-enable react-hooks/exhaustive-deps */

  // On phone, keep SeenTracker in sync with the active thread screen.
  const phoneThreadId = phone && nav.screen.name === "thread" ? nav.screen.id : null;
  useEffect(() => {
    if (!phone) return;
    if (phoneThreadId) setTracker((tr) => openView(tr, phoneThreadId, Date.now(), document.hasFocus()));
    else setTracker((tr) => closeView(tr));
  }, [phone, phoneThreadId, setTracker]);

  // V0.app-shell-tidy: settle, archive and snooze leave the open thread once the host took them, as on the desktop.
  const phoneActions: LeavingActions = {
    settle: (ids, bulk, unreadKept, sweep) =>
      leaveAfterHost(bulk ? settleBulk(ids, { sweep, unreadKept }) : cmds.took("thread.settle", ids, undefined, ids.length === 1 ? settleRun(store.threads[ids[0]]) : undefined), leaveOpenThread),
    settleWhenDone,
    archive: (ids) => void leaveAfterHost(cmds.took("thread.archive", ids), leaveOpenThread),
    snooze: (c) => void leaveAfterHost(cmds.took(c.action, c.ids, c.args), leaveOpenThread),
    markUnseen: (id) => markUnseen(id),
    create,
  };

  const phoneSettingsGo = (r: PageRef | null) => {
    const screen = phoneSettingsScreen(r);
    const up = backTarget(navRef.current);
    if (up && JSON.stringify(up.screen) === JSON.stringify(screen)) navBack();
    else navGo({ screen, sheet: null });
  };
  const phoneSettingsReplace = (r: PageRef | null) => navReplace({ screen: phoneSettingsScreen(r), sheet: null });

  // V0.164: undeclared work's components find a thread's title and go to a thread or to Settings through this, on both fronts.
  const undRefs = useRef({ store, fullStore, directory, openSettings, phoneSettingsGo, phoneSettingsReplace });
  undRefs.current = { store, fullStore, directory, openSettings, phoneSettingsGo, phoneSettingsReplace };
  const undNav = useMemo<UndNav>(
    () => ({
      lookup: (id) => lookupThread(id, undRefs.current.store.threads, undRefs.current.fullStore.threads),
      now: () => Date.now() + undRefs.current.store.clockOffset,
      openThread: (id) => {
        undRefs.current.directory.openThread(id);
      },
      // From an open sheet (the load sheet's "End or keep them") Settings takes the sheet's place in the history.
      openSettings: (at) =>
        phoneRef.current
          ? navRef.current.sheet
            ? undRefs.current.phoneSettingsReplace(at)
            : undRefs.current.phoneSettingsGo(at)
          : undRefs.current.openSettings(at),
    }),
    [navRef, phoneRef],
  );

  return { phoneActions, phoneSettingsGo, phoneSettingsReplace, undNav };
}
