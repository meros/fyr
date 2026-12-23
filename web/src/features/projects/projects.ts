// Projects (SPEC 0.5 V0.23): palette, icons, ordering, filtering; and started-by labels (V0.22). Pure.

import { hostUrl } from "../../api/urls.ts";
import { tildePath } from "./paths.ts";
import { bare } from "../../state/hostid.ts";
import type { NewProjectDraft, Profile, Project, ProjectGroup, ProjectIconSpec, ProjectOverrides, ProviderEntry, ProviderPolicy, QuietHours, SetupField } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { effortsFor } from "../providers/providers.ts";
import { cleanWindow } from "../snooze-quiet/quiet.ts";
import { LINE_ICONS } from "../../ui/lucide.ts";
import type { HostInfo } from "../hosts/hosts.ts";
import { graphemes } from "../../ui/format.ts";
import { newestPlaybook } from "./playbook.ts";

/** Ten hues tuned to the Rail tokens, light and dark. Never amber: the beam marks only what needs the user. */
export const PALETTE: Record<string, { light: string; dark: string }> = {
  slate: { light: "#56616d", dark: "#9aa6b2" },
  blue: { light: "#2f6fb0", dark: "#6fa8e8" },
  sky: { light: "#1f7ea8", dark: "#5cb8e0" },
  teal: { light: "#1d7a74", dark: "#4cc1b6" },
  green: { light: "#2e7d5b", dark: "#5cc49a" },
  olive: { light: "#6b7a1f", dark: "#b3c25a" },
  violet: { light: "#7a4fc0", dark: "#b195ef" },
  indigo: { light: "#4a55b5", dark: "#8f98ee" },
  rose: { light: "#b8406a", dark: "#f08bae" },
  brown: { light: "#8a4f3a", dark: "#d39a86" },
};
export const PALETTE_NAMES = Object.keys(PALETTE);

function hash(s: string): number {
  let h = 2166136261;
  for (const ch of s) h = Math.imul(h ^ ch.codePointAt(0)!, 16777619);
  return h >>> 0;
}

/** The palette name for a project: its own when valid, else one picked from the name (never amber). */
export function colorName(color: string | undefined, name: string): string {
  if (color && color in PALETTE) return color;
  return PALETTE_NAMES[hash(name.toLowerCase()) % PALETTE_NAMES.length];
}

/** The CSS variable a project colour reads (the tokens are in base.css). */
export function colorVar(color: string | undefined, name: string): string {
  return `var(--p-${colorName(color, name)})`;
}

/** 1 or 2 letters: the first letters of the first two words ("acme/web" → AW), else the first letter. */
export function monogram(name: string): string {
  const words = name.split(/[^\p{L}\p{N}]+/u).filter(Boolean);
  if (!words.length) return "?";
  const first = (w: string) => graphemes(w)[0].toLocaleUpperCase();
  return words.length >= 2 ? first(words[0]) + first(words[1]) : first(words[0]);
}

/** Lucide names (PascalCase, kebab, snake) onto the curated set; older lucide names map to new ones. */
const ALIASES: Record<string, string> = {
  home: "house",
  "bar-chart": "chart-column",
  "bar-chart-3": "chart-column",
  "chart-bar": "chart-column",
  "folder-git": "folder-git-2",
  "git-pull-request-arrow": "git-pull-request",
  "message-circle": "message-square",
  building: "building-2",
  flask: "flask-conical",
  beaker: "flask-conical",
  "cog": "settings",
  "settings-2": "settings",
  laptop: "cpu",
  "book": "book-open",
  "notebook": "notebook-pen",
};

export function lineName(v: string): string | null {
  const k = v
    .trim()
    .replace(/([a-z0-9])([A-Z])/g, "$1-$2")
    .replace(/([A-Za-z])([0-9])/g, "$1-$2")
    .replace(/[_\s]+/g, "-")
    .toLowerCase()
    .replace(/-icon$/, "");
  const name = ALIASES[k] ?? k;
  return name in LINE_ICONS ? name : null;
}

type ResolvedIcon = { kind: "monogram"; value: string } | { kind: "emoji"; value: string } | { kind: "line"; value: string };

/** The icon to draw: emoji (its first grapheme), a known line icon, else the monogram. */
export function resolveIcon(icon: ProjectIconSpec | undefined, name: string): ResolvedIcon {
  // The host omits an empty value, so value may be missing.
  const v = (icon?.value ?? "").trim();
  if (icon?.kind === "emoji" && v) return { kind: "emoji", value: graphemes(v)[0] };
  if (icon?.kind === "line" && v) {
    const n = lineName(v);
    if (n) return { kind: "line", value: n };
  }
  if (icon?.kind === "monogram" && v) return { kind: "monogram", value: graphemes(v).slice(0, 2).join("").toLocaleUpperCase() };
  return { kind: "monogram", value: monogram(name) };
}

interface ProjectIndex {
  byId: Map<string, Project>;
  byRecordId: Map<string, Project>;
  byName: Map<string, Project>;
}

const projectIndexCache = new WeakMap<readonly Project[], ProjectIndex>();

function indexOf(projects: readonly Project[]): ProjectIndex {
  let idx = projectIndexCache.get(projects);
  if (idx) return idx;
  const byId = new Map<string, Project>();
  const byRecordId = new Map<string, Project>();
  const byName = new Map<string, Project>();
  for (let i = 0; i < projects.length; i++) {
    const p = projects[i];
    if (p.id && !byId.has(p.id)) byId.set(p.id, p);
    if (p.name && !byName.has(p.name)) byName.set(p.name, p);
    if (p.members) {
      for (let j = 0; j < p.members.length; j++) {
        const m = p.members[j];
        if (m.id) {
          if (!byId.has(m.id)) byId.set(m.id, p);
          if (!byRecordId.has(m.id)) byRecordId.set(m.id, m);
        }
      }
    } else if (p.id && !byRecordId.has(p.id)) {
      byRecordId.set(p.id, p);
    }
  }
  idx = { byId, byRecordId, byName };
  projectIndexCache.set(projects, idx);
  return idx;
}

/** The name to show for a thread's project; "No project" when it has none. */
export function projectName(t: Pick<Thread, "projectId" | "project">, projects: Project[]): string {
  return projectOf(t, projects)?.name || t.project || "No project";
}

/** The project of a thread: by id, else by its display name. */
export function projectOf(t: Pick<Thread, "projectId" | "project">, projects: readonly Project[]): Project | undefined {
  if (!projects.length) return undefined;
  const idx = indexOf(projects);
  return (t.projectId ? idx.byId.get(t.projectId) : undefined) ?? (t.project ? idx.byName.get(t.project) : undefined);
}

// ---- Decision 0034: linked projects ----
// Each host keeps its own record. The store's `projects` has one entry per project as the owner sees it: an ordinary
// record, or for a link with several members the member shown first, with all of them in `members`. Without links the
// list is the records themselves.

/** One entry per project, in the order of `records`: a linked project takes the place of its earliest member. It shows
 *  its first online member in the owner's host order, and counts the threads of them all. */
export function linkProjects(records: readonly Project[], hosts: readonly HostInfo[]): Project[] {
  const byLink = new Map<string, Project[]>();
  for (const r of records) if (r.link) byLink.set(r.link, [...(byLink.get(r.link) ?? []), r]);
  const place = (p: Project) => {
    const i = hosts.findIndex((h) => h.id === p.hostId);
    return i < 0 ? hosts.length : i;
  };
  const down = (p: Project) => (hosts.find((h) => h.id === p.hostId)?.online === false ? 1 : 0);
  const out: Project[] = [];
  const done = new Set<string>();
  for (const r of records) {
    const ms = r.link ? byLink.get(r.link)! : [];
    if (ms.length < 2) {
      out.push(r);
    } else if (!done.has(r.link!)) {
      done.add(r.link!);
      const members = [...ms].sort((a, b) => down(a) - down(b) || place(a) - place(b));
      const lastUsed = members.map((m) => m.lastUsed ?? "").sort().at(-1);
      // The shared values are the newest member's, whichever host is shown.
      const newest = members.reduce((a, b) => (Date.parse(b.sharedAt ?? "") > Date.parse(a.sharedAt ?? "") || (!a.sharedAt && b.sharedAt) ? b : a));
      // Decision 0047: groupId and own are stamped by groupAt (separate from sharedAt).
      const newestGroup = members.reduce((a, b) => (Date.parse(b.groupAt ?? "") > Date.parse(a.groupAt ?? "") || (!a.groupAt && b.groupAt) ? b : a));
      const pic = linkedImage(members, down);
      out.push({
        ...members[0],
        name: newest.name,
        color: newest.color,
        icon: newest.icon,
        quiet: newest.quiet,
        quietNow: newest.quietNow, // V0.quiet-now
        quietLift: newest.quietLift, // V0.quiet-lift
        priority: newest.priority,
        agentSettle: newest.agentSettle, // V0.linked-agent-settle
        toolApproval: newest.toolApproval, // V0.tool-approval-judge
        approvalRules: newest.approvalRules, // V0.approval-rules
        ...(newestGroup.groupId ? { groupId: newestGroup.groupId } : { groupId: undefined }),
        ...(newestGroup.own ? { own: newestGroup.own } : { own: undefined }),
        ...(newestGroup.groupAt ? { groupAt: newestGroup.groupAt } : { groupAt: undefined }),
        ...newestPlaybook(members), // V0.project-playbook
        image: pic?.image,
        ...(pic ? { imageFrom: { id: pic.id!, hostId: pic.hostId! } } : {}),
        members,
        threads: members.reduce((n, m) => n + (m.threads ?? 0), 0),
        ...(lastUsed ? { lastUsed } : {}),
      });
    }
  }
  return out;
}

/** V0.linked-values-sync: the member whose image a linked project shows: of the online members, the one whose image was
 *  set last (imageAt), a removal too; of equals one with an image, then the first in host order (`members` is in it). The
 *  front copies that image to the other members, so this is mostly the shown member's own. */
function linkedImage(members: readonly Project[], down: (p: Project) => number): Project | undefined {
  const on = members.filter((m) => !down(m));
  const at = (m: Project) => Date.parse(m.imageAt ?? "") || 0;
  const best = (on.length ? on : members).reduce<Project | undefined>((a, b) => (!a || at(b) > at(a) || (at(b) === at(a) && !!b.image && !a.image) ? b : a), undefined);
  return best?.image && best.id && best.hostId ? best : undefined;
}

/** The records behind the list: every member of every project. */
export function projectRecords(projects: readonly Project[]): Project[] {
  return projects.flatMap((p) => p.members ?? [p]);
}

/** The project (one list entry) that has this record's id. */
export function findProject(projects: readonly Project[], id: string | null | undefined): Project | undefined {
  return id && projects.length ? indexOf(projects).byId.get(id) : undefined;
}

/** The record with this id, a member or not. */
export function recordOf(projects: readonly Project[], id: string | null | undefined): Project | undefined {
  return id && projects.length ? indexOf(projects).byRecordId.get(id) : undefined;
}

/** The project's record on that host. */
export function memberOn(p: Project | undefined, hostId: string | undefined): Project | undefined {
  return p && hostId ? (p.members ?? [p]).find((m) => m.hostId === hostId) : undefined;
}

/** Decision 0034: what the members of a linked project share, and what stays this host's. */
export function splitSharedPatch<T extends Record<string, unknown>>(patch: T): { shared: Partial<T>; own: Partial<T> } {
  const shared: Partial<T> = {};
  const own: Partial<T> = {};
  for (const k of Object.keys(patch) as (keyof T)[]) (["name", "color", "icon", "quiet", "quietNow", "quietLift", "priority", "agentSettle", "toolApproval", "approvalRules"].includes(String(k)) ? shared : own)[k] = patch[k];
  return { shared, own };
}

/** The owner's order as stored: a linked project's members stay next to each other. */
export function expandOrder(ids: readonly string[], projects: readonly Project[]): string[] {
  return ids.flatMap((id) => findProject(projects, id)?.members?.flatMap((m) => (m.id ? [m.id] : [])) ?? [id]);
}

/** What can join this project: a project on a host it is not on, and not in another link. */
export function linkCandidates(p: Project, projects: readonly Project[]): Project[] {
  const taken = new Set((p.members ?? [p]).map((m) => m.hostId));
  const list = projects.filter((x) => x.id && !x.members && x.hostId && !taken.has(x.hostId) && (!x.link || x.link === p.link));
  return [...list.filter((x) => sameRepo(p, x)), ...list.filter((x) => !sameRepo(p, x))];
}

/** Both folders have this git origin: the two are probably one project. A suggestion only; nothing links by itself. */
export function sameRepo(a: Pick<Project, "repo">, b: Pick<Project, "repo">): boolean {
  return !!a.repo && a.repo === b.repo;
}

/** The hosts this project can be added on: online, with an install id, and without a member. */
export function addHosts(p: Project, hosts: readonly HostInfo[]): HostInfo[] {
  const taken = new Set((p.members ?? [p]).map((m) => m.hostId));
  return hosts.filter((h) => h.online && h.id && !taken.has(h.id));
}

/** Where a project lives, for a subtitle: its folder, else that threads are filed by hand (V0.55). */
export function projectSubtitle(p: Project): string {
  if (p.members) return `On ${p.members.length} hosts`; // decision 0034: each has its own folder
  return p.folder ? tildePath(p.folder) : "No folder: filed by hand";
}

/** V0.121 (amends V0.30's order by last use): the owner's one project order. The projects named in `order` first,
 *  in that order; then the rest by creation time, so a new project lands last; an id that no longer exists is
 *  ignored. Before the owner has set an order (null), by name, as Settings listed them before. The store keeps its
 *  projects in this order, so every list of projects (New thread, the picker, the filter sheet, the chips, Settings)
 *  shows it by keeping the order it is given. */
export function orderProjects(projects: readonly Project[], order: readonly string[] | null | undefined): Project[] {
  if (!order) return [...projects].sort((a, b) => a.name.localeCompare(b.name));
  const at = new Map(order.map((id, i) => [id, i]));
  // The order names projects by ref (decision 0031); one saved before that names the host's own id: it still places it.
  const pos = (p: Project) => (p.id ? (at.get(p.id) ?? (p.rid ? at.get(p.rid) : undefined)) : undefined);
  return [...projects].sort((a, b) => {
    const ia = pos(a);
    const ib = pos(b);
    if (ia !== undefined || ib !== undefined) return (ia ?? Infinity) - (ib ?? Infinity);
    return (a.createdAt ?? "").localeCompare(b.createdAt ?? "") || a.name.localeCompare(b.name);
  });
}

/** Search in the project list (Move to project, the picker): it filters, it does not reorder (V0.121). */
export function matchProjects(projects: Project[], query: string): Project[] {
  const q = query.trim().toLowerCase();
  if (!q) return projects;
  return projects.filter((p) => `${p.name} ${projectSubtitle(p)}`.toLowerCase().includes(q));
}

/** The remembered inbox filter (per device). */
export const FILTER_KEY = "fyr.projectFilter";

/** Decision 0046, V0.provider-policy; Decision 0047, V0.project-groups: resolve a project's effective provider policy.
 *  When grouped and not overriding (`!ownProviders`), uses the host-local group policy + cross-host `StrictProviders`
 *  (or `pr.effective` from the host). A host on an older release may send a project's default only as the top-level
 *  `profile`, `model` and `effort` (V0.providers-one-form): without `providers` they resolve as one Primary entry. */
export function effectiveProviders(
  pr: Pick<Project, "providers" | "profile" | "model" | "effort" | "groupId" | "ownProviders" | "effective"> | undefined,
  group?: ProjectGroup,
  groupProvider?: ProviderPolicy,
): ProviderPolicy & { primary: ProviderEntry[]; fallback: ProviderEntry[] } {
  if (!pr) return { primary: [], fallback: [] };
  if (pr.groupId && !pr.ownProviders) {
    const activeGroup = group && group.id === pr.groupId && !group.deletedAt ? group : undefined;
    if (activeGroup || groupProvider) {
      const base = groupProvider ?? {};
      const strict = Boolean(base.strict || activeGroup?.strictProviders);
      return {
        ...base,
        primary: base.primary ?? [],
        fallback: base.fallback ?? [],
        ...(strict ? { strict: true } : {}),
      };
    }
    if (pr.effective) {
      const base = pr.effective.providers ?? {};
      const strict = Boolean(base.strict || pr.effective.strictProviders);
      return {
        ...base,
        primary: base.primary ?? [],
        fallback: base.fallback ?? [],
        ...(strict ? { strict: true } : {}),
      };
    }
  }
  if (pr.providers) {
    return { ...pr.providers, primary: pr.providers.primary ?? [], fallback: pr.providers.fallback ?? [] };
  }
  if (pr.profile) {
    return {
      primary: [{ profile: pr.profile, ...(pr.model ? { model: pr.model } : {}), ...(pr.effort ? { effort: pr.effort } : {}) }],
      fallback: [],
    };
  }
  return { primary: [], fallback: [] };
}

/** Picking a project fills the folder with its folder here and its default profile and model (V0.23, decision 0046, 0047). */
export function projectDefaults(pr: Project, profiles: Profile[], group?: ProjectGroup, groupProvider?: ProviderPolicy): { cwd?: string; profile?: string; model?: string; effort?: string } {
  const pol = effectiveProviders(pr, group, groupProvider);
  const all = [...pol.primary, ...pol.fallback];
  const pick = (requireReady: boolean) => {
    for (const entry of all) {
      const prof = profiles.find((x) => x.id === entry.profile);
      if (!prof) continue;
      if (requireReady && prof.unavailable) continue;
      const model = entry.model && prof.models.includes(entry.model) ? entry.model : (prof.defaultModel ?? prof.models[0]);
      // V0.model-choice: the project's effort, when its model takes it
      const effort = model && entry.effort && effortsFor(prof, model).includes(entry.effort) ? entry.effort : undefined;
      return { cwd: pr.folder || undefined, profile: prof.id, model, ...(effort ? { effort } : {}) };
    }
    return null;
  };
  return pick(true) ?? pick(false) ?? { cwd: pr.folder || undefined, profile: undefined, model: undefined };
}

// ---- V0.30: one picker, one create step ----

/** What "New project from this thread" starts with (V0.30, V0.55): the host's prefill, else a name only. */
export function newProjectDraft(t: Pick<Thread, "newProject">): NewProjectDraft {
  return { name: t.newProject?.name ?? "", folder: t.newProject?.folder ?? "" };
}

// ---- V0.55: one folder (decision 0017) ----

/** A project with no folder: the words for it. */
export const NO_FOLDER_LINE = "No folder: you file threads here by hand";
export const FOLDER_LINE = "Threads started in this folder or below land here.";

/** The new thread's folder (V0.42): the picked one, else the project's folder, else a fresh scratch folder. */
export function newThreadFolder(picked: string, project: Pick<Project, "folder"> | undefined): { cwd?: string; label: string; scratch: boolean } {
  const cwd = picked.trim() || project?.folder || "";
  return cwd ? { cwd, label: tildePath(cwd), scratch: false } : { label: SCRATCH_LABEL, scratch: true };
}

/** The picker's New project row: from a thread "New project from this thread"; typed text names it. */
export function newRowLabel(q: string, exact: boolean, fromThread: boolean): string {
  const t = q.trim();
  if (t && !exact) return `New project “${t}”`; // V0.61: typed text names the new project, matches or not
  return fromThread ? "New project from this thread" : "New project";
}

/** The project whose name is exactly the typed text (any case), or undefined. */
export function exactProject(projects: Project[], q: string): Project | undefined {
  const t = q.trim().toLowerCase();
  return t ? projects.find((p) => p.name.trim().toLowerCase() === t) : undefined;
}

/** How well a project's name answers typed text, best first: 0 the name exactly, 1 the name starts with it, 2 a word
 *  of the name is it ("infra" in "acme/infra"), 3 a word of the name starts with it ("infra" in
 *  "acme-infrastructure"), 4 the name contains it, 5 only its second line does (the folder); -1 no match. Case does
 *  not count. */
export function matchRank(p: Project, query: string): number {
  const q = query.trim().toLowerCase();
  const name = p.name.trim().toLowerCase();
  if (!q) return -1;
  if (name === q) return 0;
  if (name.startsWith(q)) return 1;
  const words = name.split(/[^\p{L}\p{N}]+/u);
  if (words.includes(q)) return 2;
  if (words.some((w) => w.startsWith(q))) return 3;
  if (name.includes(q)) return 4;
  return `${p.name} ${projectSubtitle(p)}`.toLowerCase().includes(q) ? 5 : -1;
}

/** What Enter in the picker's search does. V0.dialogs-review (2), amending V0.61: it takes a project of the list
 *  shown, the one whose name answers the typed text best (`matchRank`: the exact name, else a name that starts with
 *  it, else a word of the name (the whole word before the start of one), else a name that contains it), the earlier one in the owner's order when
 *  two answer alike. The list keeps its order (V0.121); the row Enter takes is marked in it. A project is made by
 *  Enter only when nothing matches (the New project row is then the only row), and otherwise by its own row, which
 *  stands after the matches. Enter never takes a project that is not in the list (another host's). */
export function enterAction(matches: Project[], q: string, canCreate: boolean): { pick: Project } | { create: string } | null {
  if (!q.trim()) return null;
  let hit: Project | undefined;
  let best = Infinity;
  for (const p of matches) {
    const r = matchRank(p, q);
    if (r >= 0 && r < best) [hit, best] = [p, r];
  }
  if (hit) return { pick: hit };
  return canCreate ? { create: q.trim() } : null;
}

/** The words for a thread that starts in no folder of the owner's, one spelling for New thread and Hand over. */
export const SCRATCH_LABEL = "A fresh scratch folder";

/** The project a new thread starts on: the inbox filter, else the last one used on this device, else the first in
 *  the owner's order (V0.121). */
export function startProject(projects: Project[], filterId: string | null | undefined, lastId: string | null | undefined): string | undefined {
  if (filterId && projects.some((p) => p.id === filterId)) return filterId;
  if (lastId && projects.some((p) => p.id === lastId)) return lastId;
  return projects[0]?.id;
}


/** A project the client just made, until the host's copy arrives (V0.30, V0.55). */
/** V0.63: what the new-thread project chip shows. While the New project step is open it shows the project being
 *  made, never the one picked before. */
export function projectChip(cur: Project | undefined, draft: { name: string; folder: string } | null): { name: string; sub: string; isNew: boolean } {
  if (draft) return { name: draft.name.trim() || "New project", sub: draft.folder ? `New · ${tildePath(draft.folder)}` : "New · no folder", isNew: true };
  return cur ? { name: cur.name, sub: projectSubtitle(cur), isNew: false } : { name: "No project", sub: "Not filed", isNew: false };
}

export function localProject(id: string, name: string, folder: string, groupId?: string): Project {
  return { id, name, folder: folder || undefined, ...(groupId ? { groupId } : {}), threads: 0, lastUsed: new Date().toISOString() };
}

/** The toast after filing `n` threads in `where` (null: No project), or the host's error (review 2026-11-15). */
export function moveToast(n: number, where: string | null, error: string | null): { text: string; error: boolean } {
  if (error) return { text: error, error: true };
  const text = n === 1 ? (where ? `Filed in ${where}` : "No project now") : where ? `Filed ${n} threads in ${where}` : `${n} threads have no project now`;
  return { text, error: false };
}

// ---- V0.116: image icons and project setup ----

/** The URL of a project's image icon at a size that is sharp at `px` CSS pixels, or null when it has none. The
 *  version in the URL lets the browser keep it; the front sends the request to the project's host, which knows the
 *  project by its own id and not by the client's ref (V0.project-icons-on-demand). */
export function projectIconUrl(p: Pick<Project, "id" | "image" | "hostId" | "imageFrom"> | undefined, px: number): string | null {
  const id = p?.imageFrom?.id ?? p?.id;
  const hostId = p?.imageFrom?.hostId ?? p?.hostId;
  if (!id || !p?.image || !hostId) return null;
  return hostUrl(hostId, `/projects/${encodeURIComponent(bare(hostId, id))}/icon?size=${px > 32 ? 128 : 64}&v=${encodeURIComponent(p.image)}`);
}

/** Whether the setup agent set this field (the project screen marks it "Set by agent"). */
export function setByAgent(p: Pick<Project, "by">, f: SetupField): boolean {
  return p.by?.[f] === "agent";
}

/** The setup line of the project screen: what the last run did, or why it could not start; null before any. */
export function setupLine(p: Pick<Project, "setup" | "folder">): { text: string; error: boolean } | null {
  if (!p.setup) return null;
  if (p.setup.error) return { text: `The automatic fill-in could not start: ${p.setup.error}`, error: true };
  return { text: "Done once: an agent filled in what you had not set.", error: false }; // V0.settings-ia: the row is "Fill in automatically"; "Setup" is the page of host checks
}

/** The owner's upload is checked before it is sent: an image, at most 2 MB (the host checks it again). */
const ICON_MAX_BYTES = 2 * 1024 * 1024;
export function iconFileError(f: { type: string; size: number }): string | null {
  if (!/^image\/(png|jpeg|gif)$/.test(f.type)) return "Choose a PNG, JPEG or GIF image.";
  if (f.size > ICON_MAX_BYTES) return "The image is over 2 MB.";
  return null;
}

// ---- V0.119: Settings → Projects and the project page ----

/** The fields of project.update the project page saves, one at a time. */
interface ProjectFields {
  name: string;
  color: string;
  icon: { kind: string; value: string };
  /** Decision 0046, V0.provider-policy: also the default provider, model and effort, its first Primary entry */
  providers: ProviderPolicy | null;
  quiet: QuietHours[];
  /** V0.quiet-now: the end of the quiet stretch started by hand, or null to end it */
  quietNow: string | null;
  /** V0.quiet-lift: the end of a lift of the quiet, or null to end it */
  quietLift: string | null;
  priority: ProjectPriority;
  agentSettle: AgentSettle;
  toolApproval: ToolApproval;
  /** V0.approval-rules: "" clears them */
  approvalRules: string;
  groupId: string | null;
  own: Partial<ProjectOverrides> | null;
  ownProviders: boolean;
  reset: string | string[];
}
type ProjectFieldPatch = { toolApproval?: "auto" | null; approvalRules?: string | null; agentSettle?: "auto" | null; name?: string; color?: string; icon?: { kind: string; value: string }; providers?: ProviderPolicy | null; quiet?: QuietHours[] | null; quietNow?: string | null; quietLift?: string | null; priority?: "high" | "low" | null; groupId?: string | null; own?: Partial<ProjectOverrides> | null; ownProviders?: boolean; reset?: string | string[] };

/** V0.project-priority: a project's priority as the page shows it; normal is stored as none. */
export type ProjectPriority = "high" | "normal" | "low";
export function priorityOf(p: { priority?: string } | undefined): ProjectPriority {
  return p?.priority === "high" || p?.priority === "low" ? p.priority : "normal";
}
/** V0.project-priority: what the Priority row says the choice does. */
export function priorityLine(v: ProjectPriority): string {
  if (v === "high") return "Its threads get a free slot for a test or build before normal and low projects, and more CPU.";
  if (v === "low") return "Normal and high projects' tests and builds go ahead of its threads' for up to 20 minutes, and it gets less CPU.";
  return "When threads from several projects need the host, high goes first and low last.";
}

/** V0.settle-request: what an agent's settle_request does on the project; ask is stored as none. */
export type AgentSettle = "ask" | "auto";
export const agentSettleOf = (p: { agentSettle?: string } | undefined): AgentSettle => (p?.agentSettle === "auto" ? "auto" : "ask");
/** V0.settle-request: what the "Agent says done" row says the choice does. */
export function agentSettleLine(v: AgentSettle): string {
  return v === "auto"
    ? "When the agent says its work is delivered (merged, pushed, a command run, a file written, handed off, an answer), Fyr settles the thread once the run ends and nothing waits for you; an answer once you have read it. Open-ended threads stay."
    : "When the agent says its work is done, a Settle chip shows under its newest message.";
}

/** V0.tool-approval-judge: how agent tool approvals run on the project; ask is stored as none. */
export type ToolApproval = "ask" | "auto";
export const toolApprovalOf = (p: { toolApproval?: string } | undefined): ToolApproval => (p?.toolApproval === "auto" ? "auto" : "ask");
/** V0.tool-approval-judge: what the "Tool approvals" row says the choice does. */
export function toolApprovalLine(v: ToolApproval): string {
  return v === "auto"
    ? "A fast judge auto-approves routine tool calls and escalates anything risky or unclear to you."
    : "Every agent tool permission prompt asks you directly.";
}

/** V0.approval-rules: the most the owner's approval rules may hold (core.MaxApprovalRules). */
export const MAX_APPROVAL_RULES = 4000;
/** V0.approval-rules: what the "Approval rules" row says. */
export const APPROVAL_RULES_LINE = "The judge allows what these rules clearly cover, such as a project script you trust, and still asks about anything beyond them. Only you can change them.";
/** V0.approval-rules: the rules field's refusal, shown on its row. */
export function approvalRulesError(v: string): string | null {
  return [...v.trim()].length > MAX_APPROVAL_RULES ? `At most ${MAX_APPROVAL_RULES} characters.` : null;
}

/** project.update's args for one field, and only that field, so an untouched field never becomes the owner's
 *  (V0.116 (2)).  no quiet windows turns quiet hours off. */
export function patchFor<K extends keyof ProjectFields>(field: K, value: ProjectFields[K]): ProjectFieldPatch {
  switch (field) {
    case "name":
      return { name: (value as string).trim() };
    case "providers":
      return { providers: (value as ProviderPolicy | null) ?? null };
    case "quiet": {
      const q = value as QuietHours[];
      return { quiet: q.length ? q.map(cleanWindow) : null };
    }
    case "quietNow":
      return { quietNow: (value as string | null) || null };
    case "quietLift":
      return { quietLift: (value as string | null) || null };
    case "priority":
      return { priority: value === "normal" ? null : (value as "high" | "low") };
    case "agentSettle":
      return { agentSettle: value === "auto" ? "auto" : null };
    case "toolApproval":
      return { toolApproval: value === "auto" ? "auto" : null };
    case "approvalRules":
      return { approvalRules: (value as string).trim() || null };
  }
  return { [field]: value } as ProjectFieldPatch;
}

/** The name field's refusal, shown on its row. */
export function nameError(name: string): string | null {
  return name.trim() ? null : "A project needs a name.";
}

/** Settings → Projects: the saved projects, in the owner's order (V0.121; the store keeps it). */
export function settingsProjects(projects: Project[]): Project[] {
  return projects.filter((p) => p.id);
}

/** The search over Settings → Projects: the name or the folder. */
export function searchProjects(projects: Project[], q: string): Project[] {
  const s = q.trim().toLowerCase();
  if (!s) return projects;
  return projects.filter((p) => p.name.toLowerCase().includes(s) || (p.folder ?? "").toLowerCase().includes(s));
}

export function projectSearchLine(n: number, total: number): string {
  return `${n ? n : "None"} of ${total} match.`;
}
