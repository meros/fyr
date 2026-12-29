// The Changes board (SPEC 0.5 V0.64): every change of every thread on one screen, grouped by stage. Pure.

import { currentPress, withPress } from "../../api/press.ts";
import type { HostId } from "../../state/hostid.ts";
import type { Change } from "../../state/types/change.ts";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { afterCondition, changeList, ended, isDone, leftOpen, needsOwner } from "../thread/offers.ts";
import { findProject, projectOf } from "../projects/projects.ts";
import { clickHost, hostKey, type FilterView, type HostChip, type ProjectChip, type WorkspaceChip } from "../inbox/filters.ts";
import { openGoals, type Goal } from "../goals/goals.ts";
import { shortHostNames } from "../hosts/host-load.ts";
import { shortID, type HostInfo } from "../hosts/hosts.ts";

type Column = "needs" | "working" | "review" | "left" | "landed" | "live" | "ended";

const COLUMNS: { key: Column; label: string }[] = [
  { key: "needs", label: "Your move" },
  { key: "working", label: "Working" },
  { key: "review", label: "Review" },
  { key: "left", label: "Left in settled threads" }, // V0.settled-open-changes; only when there is one
  { key: "landed", label: "Landed" },
  { key: "live", label: "Live" },
  { key: "ended", label: "Ended" },
];

export interface BoardItem {
  change: Change;
  thread: Thread;
  project?: Project;
  /** V0.settled-open-changes: open in a settled thread, so nobody works on it now */
  left?: boolean;
}

interface BoardFilter {
  /** null: every project */
  projectId?: string | null;
  /** V0.workspace-ux: null: every workspace */
  workspaceId?: string | null;
  /** V0.workspace-ux: workspaces for resolving workspaceId membership */
  goals?: readonly Goal[];
  /** V0.ux-shell-routing-scope: hosts turned off (shared with inbox filterSel.hostsOff) */
  hostsOff?: readonly string[];
  /** matches the change's title, key, targets and group, and the thread's title */
  q?: string;
  /** show abandoned and reverted changes */
  ended?: boolean;
  /** V0.78 (#54): show the changes of settled and snoozed threads; off, only those that need the owner stay */
  settled?: boolean;
}

/** V0.78 (#54): a thread whose work is put away. Its changes are history unless one needs the owner. */
function putAway(t: Thread): boolean {
  return t.attention.section === "settled" || t.attention.section === "snoozed";
}

/** A change that fails or waits for the owner goes to Needs you, whatever its phase; one the owner parked with Not
 *  now (V0.84) stays in its phase. */
export function columnOf(c: Change): Column {
  if (ended(c.phase)) return "ended";
  if (needsOwner(c)) return "needs";
  return c.phase as Column;
}

/** A card's column on the board: a change left in a settled thread is in no stage of work. */
function columnAt(i: BoardItem): Column {
  const col = columnOf(i.change);
  return i.left && (col === "working" || col === "review") ? "left" : col;
}

/** Every change of every thread that is not archived, filtered. V0.98 (2): a done change is not on the board, unless
 *  it still needs the owner, or "Show ended" asks for the ended ones. */
export function boardItems(threads: Record<string, Thread>, projects: Project[], f: BoardFilter = {}): BoardItem[] {
  return collect(threads, projects, f, (c) => (f.ended && ended(c.phase)) || (!isDone(c) && !ended(c.phase)) || columnOf(c) === "needs");
}

function collect(threads: Record<string, Thread>, projects: Project[], f: BoardFilter, keep: (c: Change) => boolean): BoardItem[] {
  const q = (f.q ?? "").trim().toLowerCase();
  const ws = f.workspaceId ? f.goals?.find((g) => g.id === f.workspaceId) : undefined;
  const wsThreads = ws ? new Set(ws.threads) : null;
  const out: BoardItem[] = [];
  for (const t of Object.values(threads)) {
    if (t.archivedAt) continue;
    // V0.cold-threads-client: a cold thread (settled more than COLD_MS ago) is history past the 7-day window the
    // settled filter covers; its changes come trimmed and none needs the owner.
    if (t.cold && f.settled) continue;
    if (f.hostsOff?.length && f.hostsOff.includes(t.hostId)) continue;
    if (wsThreads && !wsThreads.has(t.id)) continue;
    const project = projectOf(t, projects);
    if (f.projectId && project?.id !== (findProject(projects, f.projectId)?.id ?? f.projectId)) continue;
    const away = !f.settled && putAway(t);
    for (const c of changeList(t)) {
      if (!keep(c)) continue;
      if (away && columnOf(c) !== "needs") continue; // before once(): a host record shows under an open thread
      if (q && ![c.title, c.key, c.group ?? "", ...(c.targets ?? []), t.title].join(" ").toLowerCase().includes(q)) continue;
      out.push({ change: c, thread: t, project, ...(leftOpen(c, t, threads) ? { left: true } : {}) });
    }
  }
  return once(out);
}

/** V0.day-chart: every change of every thread that is not archived, done or not, once each (the status screen's day). */
export function allChanges(threads: Record<string, Thread>, projects: Project[]): BoardItem[] {
  return collect(threads, projects, { settled: true }, () => true);
}

/** #35: a host record (an observed branch) is in every thread that shows it, and once on the board. V0.87 (3), #69:
 *  a record that a shown change follows is that change's card; a thread's change is one card per id. */
function once<T extends { change: Change; thread: Thread }>(items: T[]): T[] {
  const followed = new Set(items.map((i) => i.change.observed).filter((id): id is string => !!id));
  const seen = new Set<string>();
  return items.filter(({ change: c, thread: t }) => {
    if (c.threads && followed.has(c.id)) return false;
    const key = c.threads ? c.id : `${t.id}/${c.id}`;
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

/** A column's entries: changes of one group together under the group's name (a cross-repo set), a stack in the
 *  order it builds (base first), the rest newest first. */
export type Entry = { kind: "one"; item: BoardItem } | { kind: "group"; group: string; items: BoardItem[] };

export function columns(items: BoardItem[], showEnded = false, now?: number): { key: Column; label: string; entries: Entry[]; count: number }[] {
  // V0.98 (4): with the time, an untouched change is in its own group, not in a column.
  const shown = now === undefined ? items : items.filter((i) => !untouched(i.change, now));
  return COLUMNS.filter((c) => (c.key !== "ended" || showEnded) && (c.key !== "left" || shown.some((i) => columnAt(i) === "left"))).map((col) => {
    const mine = shown.filter((i) => columnAt(i) === col.key).sort((a, b) => b.change.updatedAt.localeCompare(a.change.updatedAt));
    const groups = new Map<string, BoardItem[]>();
    const entries: Entry[] = [];
    for (const i of mine) {
      const g = i.change.group;
      if (!g) {
        entries.push({ kind: "one", item: i });
        continue;
      }
      if (!groups.has(g)) {
        groups.set(g, []);
        entries.push({ kind: "group", group: g, items: groups.get(g)! });
      }
      groups.get(g)!.push(i);
    }
    for (const e of entries) if (e.kind === "group") e.items.splice(0, e.items.length, ...stackOrder(e.items));
    return { key: col.key, label: col.label, entries, count: mine.length };
  });
}

/** V0.98 (4): an open change goes to "Untouched for 3 days" after 3 days without a push, PR event, report or owner
 *  action. One that needs the owner stays in Needs you. */
export const UNTOUCHED_MS = 3 * 24 * 3600 * 1000;

export function untouched(c: Change, now: number): boolean {
  if (isDone(c) || ended(c.phase) || columnOf(c) === "needs") return false;
  const at = Date.parse(c.touchedAt ?? c.updatedAt);
  return !Number.isNaN(at) && now - at >= UNTOUCHED_MS;
}

/** V0.98 (4): the board's Untouched group, the longest untouched first. */
export function untouchedItems(items: BoardItem[], now: number): BoardItem[] {
  const at = (i: BoardItem) => i.change.touchedAt ?? i.change.updatedAt;
  return items.filter((i) => untouched(i.change, now)).sort((a, b) => Date.parse(at(a)) - Date.parse(at(b)));
}

/** V0.cold-threads-client: how far back the board's Finished and the home log reach. A thread settled longer ago is
 *  cold: the host sends it as its row only, so nothing older could be listed whole. */
export const COLD_MS = 7 * 24 * 3600_000;

/** V0.98 (3): Finished since your last visit: the changes done after seenAt, newest first, with the board's project
 *  and text filter. V0.cold-threads-client: never more than COLD_MS back; a first visit (seenAt null) covers COLD_MS. */
export function finishedSince(threads: Record<string, Thread>, projects: Project[], seenAt: string | null, f: BoardFilter = {}, now: number = Date.now()): BoardItem[] {
  const seen = seenAt ? Date.parse(seenAt) : NaN;
  const from = Math.max(Number.isNaN(seen) ? -Infinity : seen, now - COLD_MS);
  const items = collect(threads, projects, { ...f, settled: true }, (c) => isDone(c) && Date.parse(c.done!.at) > from);
  return items.sort((a, b) => Date.parse(b.change.done!.at) - Date.parse(a.change.done!.at));
}

/** Base first: a change comes after the changes it builds on (`after`, by id or key). */
export function stackOrder(items: BoardItem[]): BoardItem[] {
  const ref = (i: BoardItem) => [i.change.id, i.change.key];
  const done: BoardItem[] = [];
  const left = [...items];
  while (left.length) {
    const k = left.findIndex((i) => !(i.change.after ?? []).some((a) => left.some((o) => o !== i && ref(o).includes(a))));
    done.push(...left.splice(k < 0 ? 0 : k, 1));
  }
  return done;
}

const needsCounted = new WeakMap<Record<string, Thread>, number>();

/** The rail and menu badge: how many changes need the owner. V0.fast-thread-switch: counted once per threads object;
 *  the shell renders it on every render (a switch, a key), which counted every thread's changes again each time. */
export function needsCount(threads: Record<string, Thread>): number {
  const had = needsCounted.get(threads);
  if (had !== undefined) return had;
  let items: { change: Change; thread: Thread }[] | null = null;
  for (const id in threads) {
    const t = threads[id];
    if (t.archivedAt || !t.changes.length) continue;
    const ns = needsOf(t);
    for (let i = 0; i < ns.length; i++) (items ??= []).push({ change: ns[i], thread: t });
  }
  const n = items ? once(items).length : 0;
  needsCounted.set(threads, n);
  return n;
}

/** V0.idle-cpu-away: a thread's changes that need the owner, kept per thread object. The rail draws the count on every
 *  update, and a stream update replaces only the threads it changed, so the rest are not sorted again. */
const needsMemo = new WeakMap<Thread, Change[]>();
function needsOf(t: Thread): Change[] {
  let n = needsMemo.get(t);
  if (!n) {
    n = t.changes.length ? changeList(t).filter((c) => columnOf(c) === "needs") : [];
    needsMemo.set(t, n);
  }
  return n;
}

/** The projects that have changes, for the filter chips, in the owner's order (V0.121). */
export function boardProjects(threads: Record<string, Thread>, projects: Project[]): Project[] {
  const ids = new Set<string>();
  for (const t of Object.values(threads)) if (!t.archivedAt && t.changes.length) {
    const p = projectOf(t, projects);
    if (p?.id) ids.add(p.id);
  }
  return projects.filter((p) => p.id && ids.has(p.id));
}

/** V0.97: one merge of Merge all green: the press of a change's Merge, bound to the head the board showed. */
export interface GreenMerge {
  /** the install id of the thread's host */
  host: HostId;
  thread: string;
  change: string;
  pr: string;
  args: { on: string; action: string; digest: string; head: string };
}

/** The PR of a URL without its tail (/files, #x) and case, so one PR is one merge. */
const prKey = (url: string) => (/^(.*?\/pull\/\d+)/i.exec(url)?.[1] ?? url).toLowerCase();

/** V0.97: the changes whose PR is ready to merge (the host's Ready is "Merge"), one per PR, in board order; a sensitive
 *  PR is left out (V0.sensitive-pr). */
export function greenMerges(items: BoardItem[]): GreenMerge[] {
  const seen = new Set<string>();
  const out: GreenMerge[] = [];
  for (const { change: c, thread: t } of items) {
    const head = c.pr?.head;
    const offer = c.offers?.find((o) => o.run === "fyr" && o.effect === "pr.merge");
    if (c.ready !== "Merge" || !c.pr?.url || !head || !offer || c.sensitive || afterCondition(c)) continue; // V0.sensitive-pr & V0.workspace-deps-watch: gate on CondAfter too
    const k = prKey(c.pr.url);
    if (seen.has(k)) continue;
    seen.add(k);
    out.push({ host: t.hostId, thread: t.id, change: c.id, pr: c.pr.url, args: { on: c.id, action: offer.id, digest: offer.digest, head } });
  }
  return out;
}

/** V0.97: sends the merges one after another; a refusal is kept for its row (by thread/change) and the rest go on.
 *  V0.unlock-every-screen: each is the press's that started the batch, however long the ones before it took. */
export async function mergeAllGreen(list: GreenMerge[], send: (m: GreenMerge) => Promise<{ ok: boolean; error?: string }>): Promise<Record<string, string>> {
  const errs: Record<string, string> = {};
  const press = currentPress();
  for (const m of list) {
    let r: { ok: boolean; error?: string };
    try {
      r = await withPress(press, () => send(m));
    } catch (e) {
      r = { ok: false, error: e instanceof Error ? e.message : String(e) };
    }
    if (!r.ok) errs[`${m.thread}/${m.change}`] = r.error ?? "Not merged";
  }
  return errs;
}

/** V0.140: the host a change card names: its thread's, with several hosts; "" with one. */
export function cardHost(i: { thread: { host?: string } }, hosts: { name: string }[] | undefined): string {
  return (hosts?.length ?? 0) > 1 && i.thread.host ? i.thread.host : "";
}

/** V0.ux-shell-routing-scope: build the ScopeFilterBar FilterView for ChangesBoard, sharing the app's host and project
 *  filter selection (`base`) while counting visible changes per host and per project (so a host or project with changes
 *  — including settled/ended when toggled on — is always filterable identically to the inbox). */
export function boardFilterView(
  threads: Record<string, Thread>,
  projects: Project[],
  hostList: HostInfo[],
  base: FilterView,
  opts: { ended?: boolean; settled?: boolean; goals?: readonly Goal[]; workspaceId?: string | null; setWorkspace?: (id: string | null) => void } = {},
): FilterView {
  const allUnfiltered = boardItems(threads, projects, { ended: opts.ended, settled: opts.settled });
  const perHost = new Map<string, number>();
  const nameOf = new Map<string, string>();
  for (const i of allUnfiltered) {
    const k = i.thread.hostId;
    perHost.set(k, (perHost.get(k) ?? 0) + 1);
    if (i.thread.host) nameOf.set(k, i.thread.host);
  }
  const off = new Set(base.sel.hostsOff);
  const hostMap = new Map<string, { key: string; name: string; info?: HostInfo }>();
  for (const h of hostList) hostMap.set(hostKey(h), { key: hostKey(h), name: h.name, info: h });
  for (const h of base.hosts) if (!hostMap.has(h.key)) hostMap.set(h.key, { key: h.key, name: h.name, info: h.info });
  for (const k of [...perHost.keys(), ...off]) {
    if (!hostMap.has(k)) {
      const name = nameOf.get(k) ?? (/^[A-Z0-9]{4}(-[A-Z0-9]{4}){3}$/.test(k) ? `id ${shortID(k)}` : k);
      hostMap.set(k, { key: k, name });
    }
  }
  const baseHostKeys = new Set(base.hosts.map((h) => h.key));
  const rawHosts = [...hostMap.values()]
    .map((h) => ({ ...h, n: perHost.get(h.key) ?? 0, on: !off.has(h.key) }))
    .filter((h) => h.n > 0 || !h.on || baseHostKeys.has(h.key));
  const short = shortHostNames(rawHosts.map((h) => h.name));
  const onCount = rawHosts.filter((h) => h.on).length;
  const hosts: HostChip[] =
    rawHosts.length > 1 || rawHosts.some((h) => !h.on)
      ? rawHosts.map((h) => ({
          key: h.key,
          name: h.name,
          short: short.get(h.name) ?? h.name,
          ...(h.info ? { info: h.info } : {}),
          n: h.n,
          on: h.on,
          last: h.on && onCount === 1,
        }))
      : [];

  const hostFiltered = boardItems(threads, projects, { hostsOff: base.sel.hostsOff, ended: opts.ended, settled: opts.settled });
  const perProject = new Map<string, number>();
  const waits = new Set<string>();
  for (const i of hostFiltered) {
    const id = i.project?.id;
    if (!id) continue;
    perProject.set(id, (perProject.get(id) ?? 0) + 1);
    if (columnOf(i.change) === "needs") waits.add(id);
  }
  const selProjId = findProject(projects, base.sel.project)?.id ?? null;
  const baseProjIds = new Set(base.projects.map((c) => c.project.id).filter(Boolean));
  const projectChips: ProjectChip[] = projects
    .filter((p) => p.id && (p.id === selProjId || (perProject.get(p.id) ?? 0) > 0 || baseProjIds.has(p.id)))
    .map((p) => ({
      project: p,
      n: (p.id && perProject.get(p.id)) || 0,
      selected: !!p.id && p.id === selProjId,
      ...(p.id && waits.has(p.id) ? { waits: true } : {}),
    }));
  const shownProjects = projectChips.length > 1 || projectChips.some((c) => c.selected) ? projectChips : [];

  // V0.workspace-ux: Workspace filter chips for ChangesBoard ScopeFilterBar.
  const openWs = openGoals(opts.goals ?? []);
  const wsChips: WorkspaceChip[] = openWs
    .filter((g) => !off.has(g.hostId) || g.id === opts.workspaceId)
    .map((g) => {
      const set = new Set(g.threads);
      const mine = hostFiltered.filter((i) => set.has(i.thread.id));
      return {
        goal: g,
        n: mine.length,
        selected: g.id === opts.workspaceId,
        ...(mine.some((i) => columnOf(i.change) === "needs") ? { waits: true } : {}),
      };
    })
    .filter((c) => c.selected || c.n > 0);

  return {
    hosts,
    projects: shownProjects,
    ...(wsChips.length && opts.setWorkspace ? { workspaces: wsChips, setWorkspace: opts.setWorkspace } : {}),
    sel: base.sel,
    toggleHost: (key) => {
      // Delegate to base when host is in base.hosts; if only on board, still toggle via base.toggleHost.
      const next = clickHost(base.sel.hostsOff, hosts, key);
      if (next.length === 0 && base.sel.hostsOff.length > 0 && base.hosts.every((h) => !h.last || h.key !== key)) {
        // Re-enable all hidden hosts cleanly through clear or toggling remaining off hosts.
        for (const k of base.sel.hostsOff) base.toggleHost(k);
        return;
      }
      base.toggleHost(key);
    },
    setProject: base.setProject,
    clear: () => {
      opts.setWorkspace?.(null);
      base.clear();
    },
    empty: null,
  };
}
