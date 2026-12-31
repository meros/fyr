// SPEC 0.5 V0.134, V0.169, V0.192: the inbox filters on the desktop and the phone. Pure.
//
// Row 1, hosts (V0.169, V0.204): a toggle per host; all on is the default and means no host filter; a host turned off
// hides its threads, and a click on the only host still on ends the host filter. Row 2, projects: one project picked at a time (V0.134), counted only over the hosts that are on, so
// the projects of a host turned off fall out of it. A value is active when it matches at least one thread in view: in
// the pinned block or in an unfolded section (a folded section, by default Snoozed and Settled, is not considered).
// A row shows only with more than one value to choose from, or while one of its values is selected (a project
// picked, a host off); a selected value stays until the owner changes it. V0.114: a quiet project's threads do not
// count (V0.quiet-lift: a project whose quiet is lifted is not quiet).
import { shortID, type HostInfo } from "../hosts/hosts.ts";
import { shortHostNames } from "../hosts/host-load.ts";
import { findProject, matchProjects, projectOf } from "../projects/projects.ts";
import { isQuiet } from "../snooze-quiet/quiet.ts";
import { openGoals, workspaceHasProject, type Goal } from "../goals/goals.ts";
import { isOpen, isUnreadPeek, sectionOf, type SectionKey } from "./inbox-order.ts";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";

/** V0.169: the hosts turned off, remembered per device. V0.client-refs: a JSON list of install ids (a name only for a
 *  host that reports no id). */
export const HOSTS_OFF_KEY = "fyr.hostsOff";

export interface FilterSel {
  /** the hosts turned off; none is the default (every host on, no host filter) */
  hostsOff: string[];
  project: string | null;
}

export type Open = Partial<Record<SectionKey, boolean>>;

export interface HostChip {
  /** V0.client-refs: what the filter keeps: the install id, or the name of a host that reports none */
  key: string;
  name: string;
  /** V0.152: the short name the rail uses ("home-laptop", "home-server" → "laptop", "server") */
  short: string;
  /** the host as the front lists it; missing for a host turned off that the front no longer lists */
  info?: HostInfo;
  /** its threads in view, whether it is on or off */
  n: number;
  on: boolean;
  /** V0.204: the only host on in the row: a click on it ends the host filter instead of hiding every thread */
  last: boolean;
}

export interface ProjectChip {
  project: Project;
  n: number;
  selected: boolean;
  /** V0.keeper-now: a thread of it waits for the owner (the chip's dot, on both fronts) */
  waits?: boolean;
}

export interface WorkspaceChip {
  goal: Goal;
  n: number;
  selected: boolean;
  waits?: boolean;
}

/** The filters as the app computed them (V0.134, V0.169, V0.workspace-ux), shared by Inbox and ChangesBoard on desktop and phone. */
export interface FilterView {
  hosts: HostChip[];
  projects: ProjectChip[];
  /** V0.workspace-ux: optional Workspace filter chips (used by ChangesBoard in ScopeFilterBar). */
  workspaces?: WorkspaceChip[];
  sel: FilterSel;
  /** V0.169: turn a host off, or back on; V0.204: on the only host on, turn every host back on */
  /** V0.client-refs: by the chip's key (the host's install id) */
  toggleHost(key: string): void;
  setProject(id: string | null): void;
  setWorkspace?(id: string | null): void;
  /** every host on and no project/workspace picked */
  clear(): void;
  /** filterEmpty: null, or the second line of the empty state */
  empty: string | null;
}

/** V0.169: a host's toggle: off when it is on, on when it is off. */
export function toggleHost(off: readonly string[], key: string): string[] {
  return off.includes(key) ? off.filter((x) => x !== key) : [...off, key];
}

/** V0.204: what a click on a host's toggle leaves off. On the only host still on, nothing: every host comes back. */
export function clickHost(off: readonly string[], hosts: readonly Pick<HostChip, "key" | "last">[], key: string): string[] {
  return hosts.some((h) => h.key === key && h.last) ? [] : toggleHost(off, key);
}

/** The host a thread runs on: the host whose state it came in (decision 0031 2.4); no fallback to the front's own. */
export function threadHost(t: Pick<Thread, "host">): string {
  return t.host ?? "";
}

/** Whether a thread counts toward the active Project and Host filter menus: any active inbox section
 *  (Your move, Workspaces, Stopped, Finished, Moving) or a pinned thread, plus Snoozed/Settled when unfolded.
 *  This keeps projects and hosts with running or finished threads reachable in the filter menu even when those
 *  sections start collapsed by default (V0.calm-5x). */
function inFilterScope(t: Thread, open: Open): boolean {
  const k = sectionOf(t);
  if (!k) return false;
  if (t.pinnedAt) return true;
  if (k === "snoozed" || k === "settled") return isOpen(k, open);
  return open[k] !== false;
}

/** V0.client-refs: the key the host filter knows a host by: its install id, else its name (a host older than V0.124). */
export function hostKey(h: Pick<HostInfo, "id" | "name">): string {
  return h.id || h.name;
}

/** The key of the host a thread runs on (hostKey): its install id, which every thread in the store has (V0.client-per-host). */
function threadHostKey(t: Pick<Thread, "hostId">): string {
  return t.hostId;
}

function projectOk(t: Thread, project: string | null, projects: Project[]): boolean {
  return !project || projectOf(t, projects)?.id === project;
}

/** The project filter's id when that project still exists, else null (V0.23: a removed project filters nothing). */
export function liveProject(sel: FilterSel, projects: Project[]): string | null {
  return findProject(projects, sel.project)?.id ?? null; // decision 0034: any member's id names its project
}

/** The threads both rows let through: on a host that is on, and in the picked project (or leading an open workspace
 *  whose `projects[]` includes the picked project via Link, decision 0034 + 0054). */
export function applyFilters(threads: Record<string, Thread>, sel: FilterSel, projects: Project[], goals?: readonly Goal[]): Record<string, Thread> {
  const project = liveProject(sel, projects);
  if (!sel.hostsOff.length && !project) return threads;
  const off = sel.hostsOff.length ? new Set(sel.hostsOff) : null;
  const leadForProject = new Set<string>();
  if (project && goals?.length) {
    for (const g of openGoals(goals)) {
      if (g.lead && workspaceHasProject(g, project, projects)) leadForProject.add(g.lead);
    }
  }
  const out: Record<string, Thread> = {};
  for (const id in threads) {
    const t = threads[id];
    if ((!off || !off.has(threadHostKey(t))) && (projectOk(t, project, projects) || leadForProject.has(t.id))) out[t.id] = t;
  }
  return out;
}

interface FilterInput {
  threads: Record<string, Thread>;
  projects: Project[];
  /** the front's hosts, in the owner's order (V0.132) */
  hosts: HostInfo[];
  sel: FilterSel;
  open: Open;
  now: number;
  /** V0.workspace-ux: open workspaces whose `projects[]` also keep linked project chips active */
  goals?: readonly Goal[];
}

/** Whether the list shows the thread: pinned (always open), in an open section, or an unread Finished row peeking above the fold. */
export function inView(t: Thread, open: Open): boolean {
  const k = sectionOf(t);
  if (!k) return false;
  return !!t.pinnedAt || isOpen(k, open) || isUnreadPeek(t, open);
}

/** The chips to show, group by group; a group with nothing to show is empty. */
export function activeFilters(o: FilterInput): { hosts: HostChip[]; projects: ProjectChip[] } {
  const project = liveProject(o.sel, o.projects);
  const off = o.sel.hostsOff.length ? new Set(o.sel.hostsOff) : null;

  // V0.114: quiet threads do not count in either row; count hosts and projects in a single pass over active threads.
  const perHost = new Map<string, number>();
  const nameOf = new Map<string, string>();
  const perProject = new Map<string, number>();
  const waits = new Set<string>();
  const seenThreadProjects = new Map<string, Set<string>>();
  for (const id in o.threads) {
    const t = o.threads[id];
    if (isQuiet(t, o.now) || !inFilterScope(t, o.open)) continue;
    const k = threadHostKey(t);
    perHost.set(k, (perHost.get(k) ?? 0) + 1);
    if (!nameOf.has(k)) nameOf.set(k, threadHost(t));
    if (!off || !off.has(k)) {
      const pid = projectOf(t, o.projects)?.id;
      if (pid) {
        perProject.set(pid, (perProject.get(pid) ?? 0) + 1);
        if (t.attention.section === "needs") waits.add(pid);
        let set = seenThreadProjects.get(t.id);
        if (!set) seenThreadProjects.set(t.id, (set = new Set()));
        set.add(pid);
      }
    }
  }

  // V0.workspace-ux (decision 0034 + 0054): a project is also active if any open workspace's `projects[]`
  // (matched via Link) includes it on an active host.
  if (o.goals?.length) {
    for (const g of openGoals(o.goals)) {
      const host = g.hostId;
      const hasInViewMember = g.threads.some((tid) => o.threads[tid] && !isQuiet(o.threads[tid], o.now) && inFilterScope(o.threads[tid], o.open));
      if (!g.threads.length && !perHost.has(host)) {
        perHost.set(host, 1);
      }
      if (off && off.has(host)) continue;
      const memberPids = new Set<string>();
      for (const tid of g.threads) {
        for (const pid of seenThreadProjects.get(tid) ?? []) memberPids.add(pid);
      }
      const wsPids = g.projects.length ? g.projects : g.projectId ? [g.projectId] : [];
      const seenWsCanon = new Set<string>();
      for (const rawPid of wsPids) {
        const canon = findProject(o.projects, rawPid);
        if (!canon?.id || seenWsCanon.has(canon.id) || isQuiet(canon, o.now)) continue;
        seenWsCanon.add(canon.id);
        if (!memberPids.has(canon.id) && (hasInViewMember || !g.threads.length || g.section !== "seen")) {
          perProject.set(canon.id, (perProject.get(canon.id) ?? 0) + 1);
        }
        if (g.section === "needs") waits.add(canon.id);
      }
    }
  }

  // Hosts in the owner's order; a host the front does not list (yet, or any more) after them, by name. A host that is
  // off stays, as a selected value does.
  const offSet = off ?? new Set<string>();
  const listed = new Set(o.hosts.map(hostKey));
  const extra = [...new Set([...perHost.keys(), ...offSet])]
    .filter((k) => !listed.has(k))
    // A host turned off that the front no longer lists and that has no thread in view: only its id is left; it says so.
    .map((key) => ({ key, name: nameOf.get(key) ?? (/^[A-Z0-9]{4}(-[A-Z0-9]{4}){3}$/.test(key) ? `id ${shortID(key)}` : key), info: undefined as HostInfo | undefined }))
    .sort((a, b) => a.name.localeCompare(b.name));
  const shownHosts = [...o.hosts.map((h) => ({ key: hostKey(h), name: h.name, info: h as HostInfo | undefined })), ...extra]
    .map((h) => ({ ...h, n: perHost.get(h.key) ?? 0, on: !offSet.has(h.key) }))
    .filter((h) => h.n > 0 || !h.on);
  const short = shortHostNames(shownHosts.map((h) => h.name));
  const onCount = shownHosts.filter((h) => h.on).length;
  const hosts: HostChip[] = shownHosts.map((h) => ({ key: h.key, name: h.name, short: short.get(h.name) ?? h.name, ...(h.info ? { info: h.info } : {}), n: h.n, on: h.on, last: h.on && onCount === 1 }));

  // Projects in the owner's order (the store keeps it, V0.121). A locked quiet project is not offered unless picked.
  const projects: ProjectChip[] = o.projects
    .map((p) => ({ project: p, n: (p.id && perProject.get(p.id)) || 0, selected: !!p.id && p.id === project, ...(p.id && waits.has(p.id) ? { waits: true } : {}) }))
    .filter((c) => c.selected || (c.n > 0 && !isQuiet(c.project, o.now)));

  return { hosts: hosts.length > 1 || hosts.some((h) => !h.on) ? hosts : [], projects: projects.length > 1 || projects.some((c) => c.selected) ? projects : [] };
}

/** The empty state under the chips: null while no filter is on or a thread it lets through is in view; else the
 *  second line ("2 more in folded sections." or ""). `threads` are the filtered threads the inbox would list. */
export function filterEmpty(threads: Record<string, Thread>, sel: FilterSel, open: Open): string | null {
  if (!sel.hostsOff.length && !sel.project) return null;
  let folded = 0;
  for (const t of Object.values(threads)) {
    if (inView(t, open)) return null;
    if (sectionOf(t)) folded++;
  }
  return folded ? `${folded.toLocaleString()} more in folded section${folded === 1 ? "" : "s"}.` : "";
}

/** Decision 0049 (Pillar 2.3): ProjectFilter shows inline search when this many or more projects are offered. */
export const PROJECT_FILTER_SEARCH_THRESHOLD = 9;

/** Pure helper: filter project chips using `matchProjects`, preserving chip metadata. */
export function filterProjectChips(chips: readonly ProjectChip[], query: string): ProjectChip[] {
  const q = query.trim();
  if (!q) return [...chips];
  const matched = new Set(matchProjects(chips.map((c) => c.project), q));
  return chips.filter((c) => matched.has(c.project));
}
