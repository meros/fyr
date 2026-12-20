// V0.145, V0.ux-shell-routing-scope: the desktop's route history. Every main-pane route (`home | thread | changes |
// settings`) is synced with browser history and URL query parameters, so Back and Forward (mouse side buttons,
// Alt+Left / Alt+Right, browser arrows) move across threads, Changes, Settings pages, and Home. Pure except for the
// browser helpers at the end that touch `history`.

import { HOME_ROUTE, isAppRoute, routesEqual, routeUrl, type AppRoute } from "./route.ts";
import type { Screen } from "./nav.ts";
import type { PageRef } from "./settings/settings-nav.ts";

/** A desktop history entry. Also carries a phone-compatible `screen` / `sheet` so narrowing a desktop window to phone
 *  reads the same entry cleanly (nav.ts `navFromHistory`). */
export interface DeskEntry {
  route: AppRoute;
  screen: Screen;
  sheet: null;
  /** the entry's place in Fyr's stack; tells a pop's direction */
  desk: number;
}

/** Who navigated: the owner (a click, a link, a notification, j/k, g1–g5, rail tap) or Fyr itself (initial load,
 *  back and forward). */
export type OpenCause = "owner" | "auto";

export function screenForRoute(route: AppRoute): Screen {
  switch (route.kind) {
    case "home":
      return { name: "inbox" };
    case "thread":
      return route.tab ? { name: "thread", id: route.id, tab: route.tab } : { name: "thread", id: route.id };
    case "goal":
      return { name: "goal", id: route.id };
    case "changes":
      return { name: "changes" };
    case "round":
      return { name: "round" };
    case "settings":
      return {
        name: "settings",
        page: route.at.page,
        ...(route.at.sub ? { sub: route.at.sub } : {}),
        ...(route.at.host ? { host: route.at.host } : {}),
        ...(route.at.focus ? { focus: route.at.focus } : {}),
      };
  }
}

export function isDeskEntry(s: unknown): s is DeskEntry {
  if (!s || typeof s !== "object") return false;
  const e = s as Partial<DeskEntry>;
  if (typeof e.desk !== "number") return false;
  if (isAppRoute(e.route)) return true;
  // Backward compatibility for history entries created before `route` was added.
  return e.screen?.name === "thread" && typeof e.screen.id === "string";
}

/** Extracts the `AppRoute` from a desktop entry (handling legacy thread-only entries too). */
export function entryRoute(e: DeskEntry): AppRoute {
  if (isAppRoute(e.route)) return e.route;
  if (e.screen.name === "thread") return e.screen.tab ? { kind: "thread", id: e.screen.id, tab: e.screen.tab } : { kind: "thread", id: e.screen.id };
  return HOME_ROUTE;
}

export function routeEntry(route: AppRoute, desk: number): DeskEntry {
  return { route, screen: screenForRoute(route), sheet: null, desk };
}

export function deskEntry(id: string, desk: number, tab?: string): DeskEntry {
  return routeEntry(tab ? { kind: "thread", id, tab } : { kind: "thread", id }, desk);
}

/** The URL of a thread: the current one with `open` (and `tab`) set; every other parameter (the mock's) stays. */
export function deskUrl(search: string, id: string, tab?: string): string {
  return routeUrl(tab ? { kind: "thread", id, tab } : { kind: "thread", id }, search);
}

/** What navigating to `route` does to browser history: the owner moving to another route pushes an entry; the same
 *  route adds none; Fyr navigating (`auto`) adds none. A non-Fyr first entry is replaced so it holds the current route. */
export function routeStep(cur: unknown, route: AppRoute, cause: OpenCause): "push" | "replace" | "none" {
  if (!isDeskEntry(cur)) return "replace";
  const curRoute = entryRoute(cur);
  // Ignore tab differences when comparing same-thread navigation: tab switches use `rememberTab` (replaceState).
  if (curRoute.kind === "thread" && route.kind === "thread" && curRoute.id === route.id) return "none";
  if (routesEqual(curRoute, route)) return "none";
  return cause === "owner" ? "push" : "none";
}

export function openStep(cur: unknown, id: string, cause: OpenCause): "push" | "replace" | "none" {
  return routeStep(cur, { kind: "thread", id }, cause);
}

/** The tab a deep link names for thread `id`, kept in the page's first entry. */
export function seedTab(search: string, id: string): string | undefined {
  const p = new URLSearchParams(search);
  return (p.get("open") === id && p.get("tab")) || undefined;
}

/** A tab picked in the open thread is written into its entry (no new entry), so Back to it shows that tab. */
export function tabStep(cur: unknown, id: string, tab: string): DeskEntry | null {
  if (!isDeskEntry(cur)) return null;
  const r = entryRoute(cur);
  if (r.kind !== "thread" || r.id !== id || r.tab === tab) return null;
  return deskEntry(id, cur.desk, tab);
}

/**
 * What a pop (Back or Forward) does on the desktop. `at` is the entry Fyr was on, `gone` says whether a thread is
 * closed (archived) or deleted. Any route opens; a gone thread is skipped in the same direction, except below the
 * first entry, which would leave Fyr: there the current route stays. An entry that is not ours does nothing.
 */
export function popRouteStep(state: unknown, at: number, current: AppRoute, gone: (id: string) => boolean): { route: AppRoute } | { skip: -1 | 1 } | null {
  if (!isDeskEntry(state)) return null;
  const r = entryRoute(state);
  if (r.kind === "thread" && gone(r.id)) {
    const dir = state.desk < at ? -1 : 1;
    if (dir === -1 && state.desk === 0) return null;
    return { skip: dir };
  }
  if (r.kind === "thread" && current.kind === "thread" && r.id === current.id) return null;
  if (routesEqual(r, current)) return null;
  return { route: r };
}

/** Legacy thread-only wrapper kept for callers/tests inspecting thread pops. */
export function popStep(state: unknown, at: number, onScreen: string | null, gone: (id: string) => boolean): { open: string } | { skip: -1 | 1 } | null {
  if (!isDeskEntry(state)) return null;
  const r = entryRoute(state);
  if (r.kind !== "thread") return null;
  const cur: AppRoute = onScreen ? { kind: "thread", id: onScreen } : HOME_ROUTE;
  const step = popRouteStep(state, at, cur, gone);
  if (!step) return null;
  if ("skip" in step) return step;
  return step.route.kind === "thread" ? { open: step.route.id } : null;
}

// ---- helpers that touch browser history ----

/** Record a desktop route change in browser history (`push` or `replace`). Returns the desk index now active. */
export function recordRoute(route: AppRoute, cause: OpenCause = "owner", mode?: "push" | "replace"): number {
  if (typeof history === "undefined") return 0;
  const cur: unknown = history.state;
  const curDesk = isDeskEntry(cur) ? cur.desk : 0;
  if (mode === "replace") {
    const entry = routeEntry(route, curDesk);
    history.replaceState(entry, "", routeUrl(route, location.search));
    return entry.desk;
  }
  const step = mode === "push" ? "push" : routeStep(cur, route, cause);
  if (step === "none") {
    // Ensure URL stays in sync (e.g. reopening the thread whose entry was already on top).
    const wantUrl = routeUrl(isDeskEntry(cur) ? entryRoute(cur) : route, location.search);
    if (`/${location.search}`.replace(/\/$/, "/") !== wantUrl) history.replaceState(cur, "", wantUrl);
    return curDesk;
  }
  if (step === "push") {
    const next = routeEntry(route, isDeskEntry(cur) ? cur.desk + 1 : 0);
    history.pushState(next, "", routeUrl(route, location.search));
    return next.desk;
  }
  const seeded = route.kind === "thread" ? (() => {
    const tab = route.tab ?? seedTab(location.search, route.id);
    return tab ? { kind: "thread" as const, id: route.id, tab } : route;
  })() : route;
  const first = routeEntry(seeded, 0);
  history.replaceState(first, "", routeUrl(seeded, location.search));
  return first.desk;
}

/** Record that thread `id` opened on the desktop (openStep says how). */
export function recordOpen(id: string, cause: OpenCause): void {
  recordRoute({ kind: "thread", id }, cause);
}

/** Write the open thread's tab into its entry (desktop only: the phone's tab is in its own Nav). */
export function rememberTab(id: string, tab: string): void {
  if (typeof history === "undefined") return;
  const e = tabStep(history.state, id, tab);
  if (e) history.replaceState(e, "", deskUrl(location.search, id, tab));
}

/** V0.status-home: the URL with no thread open: `open` and `tab` gone, every other parameter (the mock's) kept. */
export function homeUrl(search: string): string {
  return routeUrl(HOME_ROUTE, search);
}

/** V0.board-view: the URL with the Changes board in the main pane (no thread open), so a reload lands on it. */
export function boardUrl(search: string): string {
  return routeUrl({ kind: "changes" }, search);
}

/** V0.ux-shell-routing-scope: the URL with Settings in the main pane on desktop. */
export function settingsUrl(search: string, at: PageRef): string {
  return routeUrl({ kind: "settings", at }, search);
}
