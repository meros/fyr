// Phone navigation as history entries (design/mobile/README.md, Layout and navigation). Pure.
// Each screen has a URL; a sheet adds an entry without changing the URL, so Back closes the sheet,
// then the thread. A thread opened from a deep link (a push) gets an inbox entry under it.

import { parsePage, pageUrl, type PageId, type PageRef } from "../settings/settings-nav.ts";
import { HOME_ROUTE, type AppRoute } from "./route.ts";
import type { RunsOnStart } from "../features/thread/runs-on.ts";
import { isGoalId } from "../features/goals/goals.ts";

/** V0.119, Decision 0049 (Pillar 5.1): Settings is the nav screen (no page), a page, or a page's sub-page
 *  (a provider, Add provider, a project `projects/<id>`, a project group, a host, or `hosts/add`). */
export type Screen = { name: "inbox" } | { name: "thread"; id: string; tab?: string; /** V0.quiet-header: the PR the PR tab opens on, from a PR row in Details (not in the URL) */ pr?: string } | { name: "goal"; id: string } | { name: "new"; goalId?: string; asLead?: boolean } | { name: "search" } | { name: "settings"; page?: PageId; sub?: string; host?: string; /** V0.settings-ia, Decision 0049: the tab or section of a host's or project's page a link lands on */ focus?: string } | { name: "changes" } | { name: "status" } | { name: "round" };

export type SheetKind = "actions" | "snooze" | "thread-menu" | "details" | "menu" | "project" | "handover" | "load" | "goal";

export interface Sheet {
  kind: SheetKind;
  /** the thread(s) the sheet acts on */
  ids?: string[];
  /** V0.workspace-ux: target workspace when adding threads to an owner-led workspace */
  goalId?: string;
  /** V0.runs-on-sheet: where the sheet of what runs a thread starts; "own" when absent */
  start?: RunsOnStart;
}

export interface Nav {
  screen: Screen;
  sheet: Sheet | null;
}

export const INBOX: Nav = { screen: { name: "inbox" }, sheet: null };

/** Parameters that survive navigation (the mock switch). */
const KEEP = ["mock"];

export function urlFor(n: Nav, currentSearch = ""): string {
  const cur = new URLSearchParams(currentSearch);
  const p = new URLSearchParams();
  for (const k of KEEP) {
    const v = cur.get(k);
    if (v !== null) p.set(k, v);
  }
  const s = n.screen;
  if (s.name === "thread") {
    p.set("open", s.id);
    if (s.tab) p.set("tab", s.tab);
  } else if (s.name === "goal") p.set("ws", s.id); // V0.workspace-ux (decision 0054)
  else if (s.name === "new") p.set("new", "");
  else if (s.name === "search") p.set("search", "");
  else if (s.name === "settings") p.set("settings", s.page ? pageUrl({ page: s.page, sub: s.sub, host: s.host, focus: s.focus }) : "");
  else if (s.name === "changes") p.set("changes", ""); // V0.64
  else if (s.name === "status") p.set("status", ""); // V0.status-home
  else if (s.name === "round") p.set("round", ""); // V0.round
  const q = p.toString().replace(/=(&|$)/g, "$1").replace(/(settings=[^&]*)/, (m) => m.replace(/%2F/g, "/"));
  return q ? `/?${q}` : "/";
}

export function parseUrl(search: string): Nav {
  const p = new URLSearchParams(search);
  const open = p.get("open");
  if (open) return { screen: { name: "thread", id: open, tab: p.get("tab") ?? undefined }, sheet: null };
  const goal = p.get("ws") || p.get("goal");
  if (goal) return { screen: { name: "goal", id: goal }, sheet: null };
  const project = p.get("project");
  if (project) return { screen: { name: "settings", page: "projects", sub: project }, sheet: null };
  if (p.has("new")) return { screen: { name: "new" }, sheet: null };
  if (p.has("search")) return { screen: { name: "search" }, sheet: null };
  if (p.has("settings")) {
    const v = p.get("settings") ?? "";
    if (!v) return { screen: { name: "settings" }, sheet: null };
    const r = parsePage(v);
    return { screen: { name: "settings", page: r.page, ...(r.sub ? { sub: r.sub } : {}), ...(r.host ? { host: r.host } : {}), ...(r.focus ? { focus: r.focus } : {}) }, sheet: null };
  }
  if (p.has("changes")) return { screen: { name: "changes" }, sheet: null };
  if (p.has("status")) return { screen: { name: "status" }, sheet: null };
  if (p.has("round")) return { screen: { name: "round" }, sheet: null };
  return INBOX;
}

/** V0.goals-client: opening a goal's row opens the goal's page, whichever list, card or link the press came from. */
export function goalScreen(n: Nav): Nav {
  return n.screen.name === "thread" && isGoalId(n.screen.id) ? { ...n, screen: { name: "goal", id: n.screen.id } } : n;
}

/** The history to build on load: a deep link to anything but the inbox gets the inbox under it; a settings page gets
 *  every level above it too (V0.119), so Back goes one level up. */
export function initialEntries(search: string): Nav[] {
  const n = parseUrl(search);
  if (n.screen.name === "inbox") return [n];
  const up: Nav[] = [];
  for (let x = backTarget(n); x && x.screen.name !== "inbox"; x = backTarget(x)) up.unshift(x);
  return [INBOX, ...up, n];
}

/** What Back does from here: close the sheet, else one settings level up, else leave the screen for the inbox, else
 *  nothing (the app stays). */
export function backTarget(n: Nav): Nav | null {
  if (n.sheet) return { ...n, sheet: null };
  const s = n.screen;
  if (s.name === "settings" && s.sub && s.page) return { screen: { name: "settings", page: s.page }, sheet: null };
  if (s.name === "settings" && s.page) return { screen: { name: "settings" }, sheet: null };
  if (s.name !== "inbox") return INBOX;
  return null;
}

/**
 * U8 (phone): settling or archiving the open thread returns to the inbox, through Back so the thread entry
 * is popped. V0.203: Settle always settles, so both always leave.
 */
export function leavesThread(t: unknown): boolean {
  return !!t;
}

/** The bottom bar shows on Inbox and Search only. */
export function showsBottomBar(n: Nav, selecting: boolean): boolean {
  return !selecting && (n.screen.name === "inbox" || n.screen.name === "search");
}

/** A history entry's state, or the URL's when the entry has none (first load, external link). */
export function navFromHistory(state: unknown, search: string): Nav {
  if (!state || typeof state !== "object" || !("screen" in state)) return parseUrl(search);
  // A layer's entry (back-layer.ts) is its screen's state with a mark: the mark is the entry's, not the screen's.
  const { screen, sheet } = state as Nav;
  return { screen, sheet: sheet ?? null };
}

/** The browser's history as far as the phone's navigation uses it. */
interface HistoryLike {
  replaceState(state: unknown, title: string, url: string): void;
  pushState(state: unknown, title: string, url: string): void;
}

/** Build the history once: the entries of a deep link (a push) get the inbox under it, so Back never leaves the
 *  app. Returns the entry the page is on. `state` is the entry's state as the page loads: a reload over a layer
 *  (V0.dialogs-review (4), back-layer.ts: the folder picker, a confirmation) is on that layer's entry, whose screen
 *  already has its entries under it, so only the layer's mark goes and nothing is pushed on top of them. The caller
 *  then steps back off that entry, which is now a second one of the screen (back-layer.ts `seedPhoneHistory`). */
export function seedHistory(h: HistoryLike, search: string, state?: unknown): Nav {
  const entries = initialEntries(search);
  const last = entries[entries.length - 1];
  if (state && typeof state === "object" && "backLayer" in state && "screen" in state) {
    h.replaceState(last, "", urlFor(last, search));
    return last;
  }
  h.replaceState(entries[0], "", urlFor(entries[0], search));
  for (const e of entries.slice(1)) h.pushState(e, "", urlFor(e, search));
  return last;
}

/** Back and Forward on the phone: the entry the browser went to is the screen. `slide` plays the back slide when the
 *  screen changes, unless the system's own swipe back already did (V0.native-feel: a second slide would replay it).
 *  Returns the listener's remover: the listener is added on every call, so a front that left the phone layout and came
 *  back has one again. */
export function listenPopState(
  target: Pick<Window, "addEventListener" | "removeEventListener">,
  io: { search(): string; current(): Nav; set(n: Nav): void; slide(apply: () => void): void },
): () => void {
  const onPop = (e: Event) => {
    const ev = e as PopStateEvent & { hasUAVisualTransition?: boolean };
    const n = navFromHistory(ev.state, io.search());
    if (!ev.hasUAVisualTransition && JSON.stringify(n.screen) !== JSON.stringify(io.current().screen)) io.slide(() => io.set(n));
    else io.set(n);
  };
  target.addEventListener("popstate", onPop);
  return () => target.removeEventListener("popstate", onPop);
}

/** Decision 0049 (Pillar 5.1): every Settings page and sub-page (including `projects/<id>`) routes inside Settings
 *  on Phone, eliminating the duplicated MProject wrapper and fixing missing allHostsCtx. */
export function phoneSettingsScreen(r: PageRef | null): Screen {
  if (!r) return { name: "settings" };
  return { name: "settings", page: r.page, ...(r.sub ? { sub: r.sub } : {}), ...(r.host ? { host: r.host } : {}), ...(r.focus ? { focus: r.focus } : {}) };
}

/** Desktop deep-link for `?settings=...` and `?project=...`, matching `parseUrl` on the phone: returns the `PageRef` to
 *  open in desktop main-pane Settings, or `null` when the URL does not target Settings or a project. */
export function desktopDeepLink(search: string): PageRef | null {
  const s = parseUrl(search).screen;
  if (s.name === "settings") {
    if (!s.page) return { page: "providers" };
    return { page: s.page, ...(s.sub ? { sub: s.sub } : {}), ...(s.host ? { host: s.host } : {}), ...(s.focus ? { focus: s.focus } : {}) };
  }
  return null;
}

/** Maps a phone `Screen` to its unified `AppRoute` when the viewport widens from phone to desktop. */
export function routeOfPhoneScreen(s: Screen): AppRoute {
  if (s.name === "thread") return s.tab ? { kind: "thread", id: s.id, tab: s.tab } : { kind: "thread", id: s.id };
  if (s.name === "goal") return { kind: "goal", id: s.id };
  if (s.name === "changes") return { kind: "changes" };
  if (s.name === "round") return { kind: "round" };
  if (s.name === "settings") {
    const at: PageRef = s.page
      ? { page: s.page, ...(s.sub ? { sub: s.sub } : {}), ...(s.host ? { host: s.host } : {}), ...(s.focus ? { focus: s.focus } : {}) }
      : { page: "providers" };
    return { kind: "settings", at };
  }
  return HOME_ROUTE;
}
