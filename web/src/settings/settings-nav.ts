// SPEC V0.119, V0.125, V0.157, V0.settings-ia, Decision 0049 (Pillar 5): Settings is six pages behind one nav,
// in two captioned groups (Only on this device / On your hosts). Pure: pages, summaries, unified attention counts,
// 4-tab Host and Project view mappings, and backward-compatible URL parsing/serialization.
import type { PushStatus } from "../pwa/push.ts";
import { updateTrouble, type HostInfo } from "../features/hosts/hosts.ts";
import { setupBadge, type SetupReport } from "../features/hosts/setup.ts";

export type PageId = "device" | "devices" | "hosts" | "providers" | "projects" | "usage";
export interface PageRef {
  page: PageId;
  /** a sub-page: a provider's id or "new" (providers), a project's id, "new", or "group/<id>" (projects), a host's name or "add" (hosts) */
  sub?: string;
  /** V0.127: the host of a provider's page (or Add provider) when the front has several; missing with one.
   *  On Providers without a sub-page, the host tab the page opens on. */
  host?: string;
  /** The tab or section of a host's or project's page a link lands on (HOST_TABS, PROJECT_TABS, or legacy focus ids
   *  such as "leftovers" / "diagnostics"): opens that tab and scrolls into view where applicable. Not a nav level:
   *  Esc and Back treat the host's or project's page as the level. */
  focus?: string;
}

/** Decision 0049 (Pillar 5.1): the four tabs of a host's detail page. */
export const HOST_TABS = [
  { id: "overview", title: "Overview & Setup" },
  { id: "updates", title: "Updates & Automation" },
  { id: "load", title: "Load & Diagnostics" },
  { id: "about", title: "About" },
] as const;
export type HostTab = (typeof HOST_TABS)[number]["id"];

/** Maps a host focus/section/legacy link target to one of the four host detail tabs. */
export function hostTabForFocus(focus?: string): HostTab {
  switch (focus) {
    case "updates":
    case "automation":
    case "freeze":
      return "updates";
    case "load":
    case "diagnostics":
    case "leftovers":
    case "guard":
    case "invariants":
    case "undeclared":
      return "load";
    case "about":
    case "look":
      return "about";
    case "overview":
    case "setup":
    case "more":
    default:
      return "overview";
  }
}

/** Decision 0049 (Pillar 5.1): the four tabs of ProjectEditor (flattened from nine folded sections). */
export const PROJECT_TABS = [
  { id: "general", title: "General" },
  { id: "agents", title: "Agents & Policy" },
  { id: "playbook", title: "Playbook" },
  { id: "lifecycle", title: "Schedule & Lifecycle" },
] as const;
export type ProjectTab = (typeof PROJECT_TABS)[number]["id"];

/** Maps a project focus/tab id to one of the four ProjectEditor tabs. */
export function projectTabForFocus(focus?: string): ProjectTab {
  switch (focus) {
    case "agents":
    case "policy":
    case "providers":
    case "auto":
    case "automerge":
      return "agents";
    case "playbook":
      return "playbook";
    case "lifecycle":
    case "schedule":
    case "quiet":
    case "archive":
      return "lifecycle";
    case "general":
    default:
      return "general";
  }
}

/** Decision 0049 (Pillar 5.1): six Settings pages in two scopes ("Only on this device" and "On your hosts"), the same
 *  on desktop and phone. The page id `devices` is kept for Sign-in deep-links. */
export const NAV_GROUPS: { caption: string; pages: { id: PageId; title: string }[] }[] = [
  {
    caption: "Only on this device",
    pages: [{ id: "device", title: "This device" }],
  },
  {
    caption: "On your hosts",
    pages: [
      { id: "devices", title: "Sign-in" }, // V0.157
      { id: "hosts", title: "Hosts" },
      { id: "providers", title: "Providers" },
      { id: "projects", title: "Projects" },
      { id: "usage", title: "Usage" }, // V0.usage-page
    ],
  },
];

export const PAGES: { id: PageId; title: string }[] = NAV_GROUPS.flatMap((g) => g.pages);

/** The pages with sub-pages. */
const SUBS: Record<PageId, boolean> = { device: false, devices: false, hosts: true, providers: true, projects: true, usage: false };

function isPage(s: string | null | undefined): s is PageId {
  return !!s && PAGES.some((p) => p.id === s);
}

const dec = (s: string) => {
  try {
    return decodeURIComponent(s); // a host's name is URL-encoded
  } catch {
    return s;
  }
};

/** Legacy section names after "automation/" before V0.settings-ia and Decision 0049. */
const WAS_ON_AUTOMATION = new Set(["leftovers", "updates", "load", "diagnostics"]);

/** Parses a Settings page string into a canonical `PageRef`, transparently redirecting legacy URLs:
 *  - `setup` / `setup/<host>` / `hosts/<host>/setup` -> Hosts `overview` (Overview & Setup tab)
 *  - `automation` / `automation/<host>` -> Hosts `updates` (Updates & Automation tab)
 *  - `automation/<host>/<sec>` / `automation/<sec>` -> Hosts `<sec>` (e.g. `leftovers` -> Load & Diagnostics tab)
 *  - `hosts/add` -> Add a host sub-page
 *  - `hosts/<host>/<focus>` -> Host detail view focused on tab/section (`leftovers`, `updates`, `load`, `about`, etc.)
 *  - `projects/group/<id>` -> Project group sub-page
 *  - `projects/<id>/<tab>` -> Project editor opened to a tab
 *  - Unknown page falls back to `providers`. */
export function parsePage(s: string | null | undefined): PageRef {
  const raw = (s ?? "").trim();
  const i = raw.indexOf("/");
  const page = i < 0 ? raw : raw.slice(0, i);
  const sub = i < 0 ? "" : raw.slice(i + 1);
  const j = sub.indexOf("/");
  const two = j > 0 && j < sub.length - 1;

  // Backward-compatible redirects for retired top-level Setup and Automation pages.
  if (page === "setup") {
    const host = dec(two ? sub.slice(0, j) : sub);
    return host ? { page: "hosts", sub: host, focus: "overview" } : { page: "hosts", focus: "overview" };
  }
  if (page === "automation") {
    if (two) return { page: "hosts", sub: dec(sub.slice(0, j)), focus: dec(sub.slice(j + 1)) };
    const one = dec(sub);
    if (!one) return { page: "hosts", focus: "updates" };
    if (WAS_ON_AUTOMATION.has(one)) return { page: "hosts", focus: one };
    return { page: "hosts", sub: one, focus: "updates" };
  }

  if (!isPage(page)) return { page: "providers" };
  if (page === "providers" && two) return { page, host: dec(sub.slice(0, j)), sub: dec(sub.slice(j + 1)) };
  if (page === "projects" && two) {
    const first = dec(sub.slice(0, j));
    const rest = sub.slice(j + 1);
    const second = dec(rest);
    if (first === "group" && second) return { page, sub: `group/${second}` };
    if (first === "stack" && rest) {
      const k = rest.indexOf("/");
      if (k > 0 && k < rest.length - 1) {
        const a = dec(rest.slice(0, k));
        const b = dec(rest.slice(k + 1));
        if (b === "new") return { page, sub: "stack/new", host: a };
        return { page, sub: `stack/${a}/${b}`, host: a };
      }
      return { page, sub: `stack/${second}` };
    }
    if (first && first !== "new" && second) return { page, sub: first, focus: second };
  }
  if (page === "hosts" && two) {
    const host = dec(sub.slice(0, j));
    const focus = dec(sub.slice(j + 1));
    return { page, sub: host, focus: focus === "setup" ? "overview" : focus };
  }
  const one = dec(sub);
  return one && SUBS[page] ? { page, sub: one } : { page };
}

export function pageUrl(r: PageRef): string {
  if (!r.sub) return r.page;
  if (r.page === "projects" && r.sub.startsWith("group/")) return `projects/group/${encodeURIComponent(r.sub.slice("group/".length))}`;
  if (r.page === "projects" && r.sub.startsWith("stack/")) {
    const tail = r.sub.slice("stack/".length);
    if (tail === "new" && r.host) return `projects/stack/${encodeURIComponent(r.host)}/new`;
    return `projects/stack/${tail.split("/").map(encodeURIComponent).join("/")}`;
  }
  if ((r.page === "hosts" || r.page === "projects") && r.focus) return `${r.page}/${encodeURIComponent(r.sub)}/${encodeURIComponent(r.focus)}`;
  return r.host ? `${r.page}/${encodeURIComponent(r.host)}/${encodeURIComponent(r.sub)}` : `${r.page}/${encodeURIComponent(r.sub)}`;
}

type Status = { status: "ready" | "needs-login" | "needs-key" };

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** "1 needs you", "3 need you"; "" for none. */
export function needWords(n: number): string {
  return n <= 0 ? "" : n === 1 ? "1 needs you" : `${n} need you`;
}

/** What needs the owner on the Providers page: "1 needs a login", "2 need you", or "". blocked: Fyr's own calls that
 *  cannot run. */
export function providersNeed(list: Status[] | null, blocked: number): string {
  if (!list) return "";
  const login = list.filter((p) => p.status === "needs-login").length;
  const key = list.filter((p) => p.status === "needs-key").length;
  const n = login + key + blocked;
  if (n === 1 && login === 1) return "1 needs a login";
  if (n === 1 && key === 1) return "1 needs a key";
  return needWords(n);
}

/** V0.settings-ia: a nav line whose read failed says so (an empty line would mean "nothing to say"). */
export const COULD_NOT_READ = "Could not read";

/** "3 providers", "3 providers · 1 needs a login"; "" until the list is read; "Could not read" when the read failed.
 *  `count`: fewer than the list when an account is linked across hosts (V0.provider-link-settings); each login that is
 *  missing still counts. */
export function providersSummary(list: Status[] | null, blocked: number, failed = false, count = list?.length ?? 0): string {
  if (!list) return failed ? COULD_NOT_READ : "";
  if (!list.length) return "No providers";
  const need = providersNeed(list, blocked);
  const n = plural(count, "provider", "providers");
  return need ? `${n} · ${need}` : n;
}

/** "10 projects", "10 projects · 2 need you", "No projects" (V0.125: the hosts have their own page). */
export function projectsSummary(projects: number, need = 0): string {
  const base = projects ? plural(projects, "project", "projects") : "No projects";
  return need > 0 ? `${base} · ${needWords(need)}` : base;
}

/** V0.125: "3 hosts", "3 hosts · 1 offline", "3 hosts · 1 needs you"; one host is "One host" (decision 0031 2.6: the same
 *  through every front), "One host · 1 needs you" when it holds a release back or has required setup checks. `need` is
 *  the Hosts badge (settingsCounts). */
export function hostsSummary(hosts: Pick<HostInfo, "online">[] | undefined, need: number): string {
  const hs = hosts ?? [];
  if (hs.length <= 1) return need ? `One host · ${needWords(need)}` : "One host";
  const off = hs.filter((h) => !h.online).length;
  const tail = need ? ` · ${needWords(need)}` : off ? ` · ${off} offline` : "";
  return `${plural(hs.length, "host", "hosts")}${tail}`;
}

// ---- V0.settings-ia & Decision 0049: the one count of what needs the owner ----

/** What one host holds that waits for the owner. `key` is the host's name ("" for the one part of a front with one
 *  host, as the per-host pages key their parts). */
export interface HostNeeds {
  key: string;
  /** the host can be reached now. While it cannot, nothing on it can be pressed, so what it holds does not count
   *  (its changed id still does: Trust goes to the front, not to the host). */
  online: boolean;
  /** its providers; null while unread (they count nothing) */
  providers: Status[] | null;
  /** Fyr's own calls that cannot run on it */
  blocked: number;
  /** another host answers under its name */
  idChanged: boolean;
  /** it holds a release back, or its last update failed and it is still behind (hosts.ts updateTrouble) */
  update: boolean;
  /** required setup steps that are not ready, once Settings has read them */
  setup: number;
}

/** One host's needs from what was read of it: its part (settingsHosts), its row in the host list, its providers and
 *  Fyr's own calls that cannot run, its setup report, and its updates view. A host with no install id cannot be asked
 *  or pressed on: it counts as offline. */
export function hostNeeds(
  part: { name: string; online: boolean; noId?: true },
  row: Pick<HostInfo, "idWas" | "update"> | undefined,
  a: { providers: HostNeeds["providers"]; blocked: number; setup: SetupReport | null; view?: { bad?: { commit: string; why: string } } | null },
): HostNeeds {
  return { key: part.name, online: part.online && !part.noId, providers: a.providers, blocked: a.blocked, idChanged: !!row?.idWas, update: !!updateTrouble(row, a.view), setup: setupBadge(a.setup) };
}

type Counted = "providers" | "hosts" | "devices" | "projects";
export interface SettingsCounts {
  /** the nav's badges (Hosts absorbs Setup's required checks; Projects counts waiting playbook items) */
  pages: Record<Counted, number>;
  /** the host tabs' badges on Providers and Hosts, plus per-host setup count for the Overview & Setup detail tab */
  tabs: Record<"providers" | "hosts" | "setup", Record<string, number>>;
  /** the gear's and the More row's count: the sum of the nav's badges */
  total: number;
}

/** The one count (V0.settings-ia, Decision 0049 Pillar 5.1): the desktop gear, the phone's More row, the nav's badges
 *  and the host tabs all read this, so a number on the way in equals the numbers on the way through.
 *  Hosts absorbs Setup's required setup checks so `pages.hosts` = changed id + update trouble + required setup steps
 *  on online hosts. `projectsWaiting` is the sum of waiting playbook items (suggestions, unallowed or broken probes)
 *  across active projects on reachable hosts. */
export function settingsCounts(hosts: HostNeeds[], devicesWaiting: number, offline = false, projectsWaiting = 0): SettingsCounts {
  const tabs: SettingsCounts["tabs"] = { providers: {}, hosts: {}, setup: {} };
  for (const h of hosts) {
    tabs.providers[h.key] = h.online && !offline ? (h.providers?.filter((p) => p.status !== "ready").length ?? 0) + h.blocked : 0;
    const setup = h.online && !offline ? h.setup : 0;
    tabs.setup[h.key] = setup;
    tabs.hosts[h.key] = offline ? 0 : (h.idChanged ? 1 : 0) + (h.online && h.update ? 1 : 0) + setup;
  }
  const sum = (m: Record<string, number>) => Object.values(m).reduce((a, b) => a + b, 0);
  const pages = {
    providers: sum(tabs.providers),
    hosts: sum(tabs.hosts),
    devices: offline ? 0 : Math.max(0, devicesWaiting),
    projects: offline ? 0 : Math.max(0, projectsWaiting),
  };
  return { pages, tabs, total: pages.providers + pages.hosts + pages.devices + pages.projects };
}

/** The pages that hold what is counted, by their nav titles and in the nav's order: "Sign-in 1 · Hosts 2 · Providers 1"; "" for
 *  none. The gear's tooltip and the More row's line show it, so the owner knows where to go before opening Settings. */
export function needLine(c: SettingsCounts): string {
  return PAGES.flatMap((p) => {
    const n = (c.pages as Partial<Record<PageId, number>>)[p.id] ?? 0;
    return n > 0 ? [`${p.title} ${n}`] : [];
  }).join(" · ");
}

/** What Settings holds, for the gear's tooltip and the More row while nothing needs the owner: the nav's titles. */
export const SETTINGS_HOLDS = PAGES.map((p, i) => (i ? p.title.toLowerCase() : p.title)).join(", ");

const PUSH_WORD: Record<PushStatus, string> = { on: "Notifications on", off: "Notifications off", denied: "Notifications blocked", unsupported: "No notifications here" };

/** "Notifications off · theme auto" */
export function deviceSummary(push: PushStatus, theme: "system" | "light" | "dark", hidden = 0): string {
  return `${PUSH_WORD[push]} · theme ${theme === "system" ? "auto" : theme}${hidden ? ` · ${hidden} hidden` : ""}`;
}

/** Esc in the desktop Settings pane (outside a changed text field): a sub-page goes to its list (`projects/new`,
 *  `providers/new`, `hosts/add`, `hosts/<name>`, `projects/<id>`, etc.); a top-level page closes Settings (null). */
export function escapeTarget(r: PageRef): PageRef | null {
  return r.sub ? { page: r.page } : null;
}
