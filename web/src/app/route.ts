// Decision 0049 (Pillar 2): the top-level routes of the app shell (`home | thread | goal | changes | round | settings`),
// synced with URL query parameters and browser history on both desktop and phone. Pure.

import { pageUrl, parsePage, type PageRef } from "../settings/settings-nav.ts";

export type AppRoute =
  | { kind: "home" }
  | { kind: "thread"; id: string; tab?: string }
  | { kind: "goal"; id: string } // V0.goals-client
  | { kind: "changes" }
  | { kind: "round" } // V0.round
  | { kind: "settings"; at: PageRef };

export const HOME_ROUTE: AppRoute = { kind: "home" };

/** Parameters owned by routing (stripped when building a new route URL; all others such as `mock` stay). */
const ROUTE_PARAMS = ["open", "tab", "dialog", "page", "settings", "project", "changes", "status", "round", "goal", "ws"] as const;

export function parseRoute(search: string): AppRoute {
  const p = new URLSearchParams(search);
  const open = p.get("open");
  if (open) {
    const tab = p.get("tab") ?? undefined;
    return tab ? { kind: "thread", id: open, tab } : { kind: "thread", id: open };
  }
  const goal = p.get("ws") || p.get("goal");
  if (goal) return { kind: "goal", id: goal };
  const project = p.get("project");
  if (project) return { kind: "settings", at: { page: "projects", sub: project } };
  if (p.has("settings")) {
    const v = p.get("settings") ?? "";
    return { kind: "settings", at: v ? parsePage(v) : { page: "providers" } };
  }
  const dlg = p.get("dialog");
  if (dlg === "settings") return { kind: "settings", at: parsePage(p.get("page")) };
  if (p.has("changes") || dlg === "changes") return { kind: "changes" };
  if (p.has("round")) return { kind: "round" };
  return HOME_ROUTE;
}

/** Build the URL for `route`, preserving every non-route query parameter (such as `mock`, `hosts`, `quiet`). */
export function routeUrl(route: AppRoute, currentSearch = ""): string {
  const p = new URLSearchParams(currentSearch);
  for (const k of ROUTE_PARAMS) p.delete(k);
  if (route.kind === "thread") {
    p.set("open", route.id);
    if (route.tab) p.set("tab", route.tab);
  } else if (route.kind === "goal") {
    p.set("goal", route.id);
  } else if (route.kind === "changes") {
    p.set("changes", "");
  } else if (route.kind === "round") {
    p.set("round", "");
  } else if (route.kind === "settings") {
    p.set("settings", pageUrl(route.at));
  }
  const q = p
    .toString()
    .replace(/=(&|$)/g, "$1")
    .replace(/(settings=[^&]*)/, (m) => m.replace(/%2F/g, "/"));
  return q ? `/?${q}` : "/";
}

export function pageRefsEqual(a: PageRef, b: PageRef): boolean {
  return a.page === b.page && (a.sub ?? undefined) === (b.sub ?? undefined) && (a.host ?? undefined) === (b.host ?? undefined) && (a.focus ?? undefined) === (b.focus ?? undefined);
}

export function routesEqual(a: AppRoute, b: AppRoute): boolean {
  if (a.kind !== b.kind) return false;
  if (a.kind === "thread" && b.kind === "thread") return a.id === b.id && (a.tab ?? undefined) === (b.tab ?? undefined);
  if (a.kind === "goal" && b.kind === "goal") return a.id === b.id;
  if (a.kind === "settings" && b.kind === "settings") return pageRefsEqual(a.at, b.at);
  return true;
}

export function isAppRoute(v: unknown): v is AppRoute {
  if (!v || typeof v !== "object") return false;
  const r = v as Partial<AppRoute>;
  if (r.kind === "home" || r.kind === "changes" || r.kind === "round") return true;
  if (r.kind === "thread" || r.kind === "goal") return typeof (r as { id?: unknown }).id === "string";
  if (r.kind === "settings") {
    const at = (r as { at?: unknown }).at as Partial<PageRef> | undefined;
    return !!at && typeof at === "object" && typeof at.page === "string";
  }
  return false;
}
