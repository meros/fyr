// Decision 0047 (PR 5), V0.project-groups-ui: pure helpers for Project Groups decoding,
// two-level policy resolution, compact ProjectEditor inheritance summaries, and confirmations.
import type { Ask } from "../../ui/confirm.ts";
import { effectiveProviders, priorityOf, agentSettleOf, toolApprovalOf } from "./projects.ts";
import { playbookSummary } from "./playbook.ts";
import type { NormalizedPolicy } from "../providers/provider-policy.ts";
import { quietList, windowWords } from "../snooze-quiet/quiet.ts";
import type { Profile, Project, ProjectGroup, ProviderPolicy, QuietHours } from "../../state/types/project.ts";

/** Decode replicated ProjectGroups, dropping tombstones and sorting by name (then id). */
export function decodeProjectGroups(raw: unknown): ProjectGroup[] {
  if (!Array.isArray(raw)) return [];
  const out: ProjectGroup[] = [];
  const seen = new Set<string>();
  for (const item of raw) {
    if (!item || typeof item !== "object" || Array.isArray(item)) continue;
    const g = item as Record<string, unknown>;
    const id = typeof g.id === "string" ? g.id.trim() : "";
    if (!id || seen.has(id)) continue;
    if (g.deletedAt) continue;
    const name = typeof g.name === "string" ? g.name.trim() : "";
    if (!name) continue;
    seen.add(id);
    const quiet = quietList(g.quiet);
    out.push({
      id,
      name,
      ...(quiet.length ? { quiet } : {}),
      ...(g.priority === "high" || g.priority === "low" ? { priority: g.priority } : {}),
      ...(g.agentSettle === "auto" ? { agentSettle: "auto" } : {}),
      ...(g.toolApproval === "auto" ? { toolApproval: "auto" } : {}),
      ...(g.strictProviders === true ? { strictProviders: true } : {}),
      ...(typeof g.updatedAt === "string" && g.updatedAt ? { updatedAt: g.updatedAt } : {}),
    });
  }
  return out.sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" }) || a.id.localeCompare(b.id));
}

/** Decode host-local group provider policies keyed by group id. */
export function decodeGroupProviders(raw: unknown): Record<string, ProviderPolicy> {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
  const out: Record<string, ProviderPolicy> = {};
  for (const [id, v] of Object.entries(raw as Record<string, unknown>)) {
    if (!id || !v || typeof v !== "object" || Array.isArray(v)) continue;
    const pol = v as ProviderPolicy;
    out[id] = {
      ...(Array.isArray(pol.primary) && pol.primary.length ? { primary: pol.primary } : {}),
      ...(Array.isArray(pol.fallback) && pol.fallback.length ? { fallback: pol.fallback } : {}),
      ...(typeof pol.pickMode === "string" && pol.pickMode ? { pickMode: pol.pickMode } : {}),
      ...(typeof pol.quotaFallback === "string" && pol.quotaFallback ? { quotaFallback: pol.quotaFallback } : {}),
      ...(pol.allowPaidFallback === true ? { allowPaidFallback: true } : {}),
      ...(pol.strict === true ? { strict: true } : {}),
    };
  }
  return out;
}

export function findGroup(groups: readonly ProjectGroup[] | undefined, id: string | null | undefined): ProjectGroup | undefined {
  return id && groups ? groups.find((g) => g.id === id && !g.deletedAt) : undefined;
}

/** Projects currently belonging to `groupId` (top-level logical projects). */
export function groupMembers(groupId: string, projects: readonly Project[]): Project[] {
  return projects.filter((p) => p.id && p.groupId === groupId);
}

export function groupNameError(name: string): string | null {
  return name.trim() ? null : "A group needs a name.";
}

/** 1-line policy summary for the Settings → Projects Groups card. */
export function groupPolicySummary(g: ProjectGroup): string {
  const parts: string[] = [];
  if (g.agentSettle === "auto") parts.push("Settle");
  if (g.toolApproval === "auto") parts.push("Auto-judge");
  if (g.priority === "high") parts.push("High");
  else if (g.priority === "low") parts.push("Low");
  if (quietList(g.quiet).length > 0) parts.push("Quiet hours");
  if (g.strictProviders) parts.push("Listed providers only"); // V0.multi-project-scope: "Strict" did not say what
  return parts.length ? parts.join(" · ") : "Nothing set";
}

/** Member count label: "4 projects", "1 project", "0 projects". */
export function groupMembersWord(n: number): string {
  return `${n} ${n === 1 ? "project" : "projects"}`;
}

/** Count how many inheritable settings on a grouped project explicitly override the group. A linked project counts
 *  Providers when any member sets its own: providers are each host's, and the list entry carries the first member's flag. */
export function overrideCount(p: Pick<Project, "groupId" | "own" | "ownProviders" | "members"> | undefined): number {
  if (!p?.groupId) return 0;
  let n = 0;
  if (p.own?.quiet) n++;
  if (p.own?.priority) n++;
  if (p.own?.agentSettle) n++;
  if (p.own?.toolApproval) n++;
  if (providersSetHere(p).length || (!p.members && p.ownProviders)) n++;
  return n;
}

/** The records of a project that set their own providers: the members of a linked project that do, else the record. */
export function providersSetHere(p: Pick<Project, "ownProviders" | "members">): Pick<Project, "id" | "host" | "hostId" | "ownProviders">[] {
  return (p.members ?? [p]).filter((m) => m.ownProviders);
}


export interface ResolvedProjectPolicy {
  quiet: QuietHours[];
  priority: "high" | "normal" | "low";
  agentSettle: "ask" | "auto";
  toolApproval: "ask" | "auto";
  providers: NormalizedPolicy;
}

/** Pure client-side two-level resolution (matching core.ResolveProject): explicit project override -> active group -> system default. */
export function resolveProjectPolicy(p: Project, group?: ProjectGroup, groupProvider?: ProviderPolicy): ResolvedProjectPolicy {
  const g = group && group.id === p.groupId && !group.deletedAt ? group : undefined;
  const grouped = !!p.groupId && !!g;
  const eff = p.effective;
  const quiet = grouped ? (p.own?.quiet ? quietList(p.quiet) : quietList(g.quiet)) : quietList(eff?.quiet ?? p.quiet);
  const priority = grouped ? (p.own?.priority ? priorityOf(p) : priorityOf(g)) : priorityOf(eff ?? p);
  const agentSettle = grouped ? (p.own?.agentSettle ? agentSettleOf(p) : agentSettleOf(g)) : agentSettleOf(eff ?? p);
  const toolApproval = grouped ? (p.own?.toolApproval ? toolApprovalOf(p) : toolApprovalOf(g)) : toolApprovalOf(eff ?? p);
  const providers = effectiveProviders(p, g, groupProvider);
  return { quiet, priority, agentSettle, toolApproval, providers };
}

function capFirst(s: string): string {
  return s ? s[0].toUpperCase() + s.slice(1) : s;
}

/** Compact summary for a grouped project's inherited Providers row. */
export function inheritedProvidersSummary(group: ProjectGroup, policy: ProviderPolicy | undefined, profiles: readonly Profile[]): string {
  const primary = policy?.primary ?? [];
  const fallback = policy?.fallback ?? [];
  const strict = Boolean(policy?.strict || group.strictProviders);
  const names: string[] = [];
  for (const e of [...primary, ...fallback]) {
    const label = profiles.find((p) => p.id === e.profile)?.name ?? e.profile;
    if (label && !names.includes(label)) names.push(label);
  }
  const base = names.length ? names.join(", ") : strict ? "None on this host" : "None";
  return `From ${group.name}: ${base}${strict ? " · listed providers only" : ""}`;
}




/** Confirmation before Delete group (Decision 0047 §4): confirms member count and explains that member projects keep their settings independently. */
export function deleteGroupAsk(g: Pick<ProjectGroup, "name">, memberCount: number): Ask {
  const text =
    memberCount === 0
      ? "No projects are in this group."
      : `Its ${groupMembersWord(memberCount)} ${memberCount === 1 ? "keeps its" : "keep their"} current settings independently, including quiet hours, approvals and provider rules.`;
  return { title: `Delete ${g.name}?`, text, confirm: "Delete group", danger: true };
}

// ---- V0.multi-project-scope: where each setting of a project comes from, across projects ----

/** The settings a group shares that the By setting view and the "differs" lines name, in the project page's order. */
export type SettingKey = "agentSettle" | "toolApproval" | "priority" | "quiet";
export const SETTING_KEYS: readonly { key: SettingKey; label: string }[] = [
  { key: "agentSettle", label: "Agent says done" },
  { key: "toolApproval", label: "Tool approvals" },
  { key: "priority", label: "Priority" },
  { key: "quiet", label: "Quiet hours" },
];

/** Where a value comes from: its group, the project itself over its group, or the project with no group. */
export type SettingSource = "group" | "here" | "alone";

export interface SettingValue {
  /** a line for the row instead of the source words (Group: what differs; Approval rules: the first rule; Playbook) */
  note?: string;
  /** the bucket: one value of the setting */
  value: string;
  /** the value in the words of the project page's controls */
  label: string;
  source: SettingSource;
  group?: ProjectGroup;
}

/** The words of a quiet schedule: "Off", or its windows ("Weeknights 18:00–08:00"). */
export function quietWords(list: readonly QuietHours[]): string {
  return list.length ? list.map((w) => capFirst(windowWords(w, false))).join(", ") : "Off";
}

/** The value of one setting on project p and where it comes from (the client side of core.ResolveProject). */
export function settingOf(p: Project, groups: readonly ProjectGroup[] | undefined, key: SettingKey): SettingValue {
  const group = findGroup(groups, p.groupId);
  const r = resolveProjectPolicy(p, group);
  const source: SettingSource = !group ? "alone" : p.own?.[key] ? "here" : "group";
  const g = group ? { group } : {};
  switch (key) {
    case "agentSettle":
      return { value: r.agentSettle, label: r.agentSettle === "auto" ? "Settle" : "Ask me", source, ...g };
    case "toolApproval":
      return { value: r.toolApproval, label: r.toolApproval === "auto" ? "Auto-judge" : "Ask me", source, ...g };
    case "priority":
      return { value: r.priority, label: capFirst(r.priority), source, ...g };
    case "quiet": {
      const w = quietWords(r.quiet);
      return { value: w, label: w, source, ...g };
    }
  }
}

/** V0.project-settings-summary: every setting of a project the By views can show, in the project page's order. The
 *  ones a group shares are SettingKey; the rest are the project's alone or each host's (Providers). */
export type ViewKey = "group" | "providers" | "agentSettle" | "toolApproval" | "approvalRules" | "playbook" | "priority" | "quiet";
export const VIEW_KEYS: readonly { key: ViewKey; label: string }[] = [
  { key: "group", label: "Group" },
  { key: "providers", label: "Providers" },
  { key: "agentSettle", label: "Agent says done" },
  { key: "toolApproval", label: "Tool approvals" },
  { key: "approvalRules", label: "Approval rules" },
  { key: "playbook", label: "Playbook" },
  { key: "priority", label: "Priority" },
  { key: "quiet", label: "Quiet hours" },
];

/** What a By view needs beyond the projects and groups: each host's providers and group provider policies. */
export interface ViewCtx {
  profilesByHost?: Record<string, readonly Profile[]>;
  groupProvidersByHost?: Record<string, Record<string, ProviderPolicy>>;
}

/** The providers a project's new threads use on its host (the first member's, for a linked project), in words. */
export function providersWords(p: Project, group: ProjectGroup | undefined, ctx: ViewCtx): string {
  const pol = effectiveProviders(p, group, group && p.hostId ? ctx.groupProvidersByHost?.[p.hostId]?.[group.id] : undefined);
  const profiles = (p.hostId && ctx.profilesByHost?.[p.hostId]) || [];
  const names: string[] = [];
  for (const e of [...pol.primary, ...pol.fallback]) {
    const n = profiles.find((x) => x.id === e.profile)?.name ?? e.profile;
    if (n && !names.includes(n)) names.push(n);
  }
  return names.length ? names.join(", ") : "The host's default";
}

/** The value of any setting a By view shows, with where it comes from. */
export function viewValueOf(p: Project, groups: readonly ProjectGroup[] | undefined, key: ViewKey, ctx: ViewCtx = {}): SettingValue {
  const group = findGroup(groups, p.groupId);
  switch (key) {
    case "group": {
      const n = group ? overrideCount(p) : 0;
      return { value: group?.id ?? "", label: group?.name ?? "No group", source: "alone", note: group ? (n ? differWords(n) : "Follows the group") : "Its own settings" };
    }
    case "providers": {
      const own = !group || providersSetHere(p).length > 0 || (!p.members && !!p.ownProviders);
      const w = providersWords(p, group, ctx);
      return { value: w, label: w, source: !group ? "alone" : own ? "here" : "group", ...(group ? { group } : {}) };
    }
    case "approvalRules": {
      const first = (p.approvalRules ?? "").split("\n").map((l) => l.trim()).find(Boolean);
      return { value: first ? "set" : "none", label: first ? "Rules set" : "No rules", source: "alone", note: first ?? "The judge decides alone" };
    }
    case "playbook": {
      const n = p.playbook?.length ?? 0;
      return { value: n ? "learned" : "none", label: n ? "Learned" : "Nothing learned yet", source: "alone", note: playbookSummary(p) };
    }
    default:
      return settingOf(p, groups, key);
  }
}

/** Where a value comes from, in a few words: "from Personal", "set here", or nothing for a project with no group. */
export function sourceWords(v: Pick<SettingValue, "source" | "group">): string {
  return v.source === "group" ? `from ${v.group!.name}` : v.source === "here" ? "set here" : "";
}

/** The fixed order of a setting's values: the order of its control on the project page, then quiet schedules by name. */
const VALUE_ORDER: Record<ViewKey, readonly string[]> = { agentSettle: ["ask", "auto"], toolApproval: ["ask", "auto"], priority: ["low", "normal", "high"], quiet: ["Off"], group: [], providers: [], approvalRules: ["none", "set"], playbook: ["none", "learned"] };

export interface SettingBucket {
  value: string;
  label: string;
  rows: { project: Project; v: SettingValue }[];
}

/** The By setting view of Settings → Projects: the projects under each value of one setting, in the control's order;
 *  inside a value, in the order given (the owner's project order). */
export function bySetting(projects: readonly Project[], groups: readonly ProjectGroup[] | undefined, key: ViewKey, ctx: ViewCtx = {}): SettingBucket[] {
  const byValue = new Map<string, SettingBucket>();
  for (const project of projects) {
    const v = viewValueOf(project, groups, key, ctx);
    const b = byValue.get(v.value) ?? { value: v.value, label: v.label, rows: [] };
    b.rows.push({ project, v });
    byValue.set(v.value, b);
  }
  const order = VALUE_ORDER[key];
  const rank = (b: SettingBucket) => {
    const i = order.indexOf(b.value);
    return i < 0 ? order.length : i;
  };
  const last = (b: SettingBucket) => (key === "group" && !b.value ? 1 : 0); // No group after the groups
  return [...byValue.values()].sort((a, b) => last(a) - last(b) || rank(a) - rank(b) || a.label.localeCompare(b.label));
}

/** What a grouped project sets itself, in words for its group's member row: "Priority (High)", "Quiet hours (Off)",
 *  "Providers" (or "Providers on host-a" for a linked project). Empty when it follows its group in everything. */
export function differences(p: Project, groups: readonly ProjectGroup[] | undefined, multiHost = false): string[] {
  const group = findGroup(groups, p.groupId);
  if (!group) return [];
  const out: string[] = [];
  for (const { key, label } of SETTING_KEYS) if (p.own?.[key]) out.push(`${label} (${settingOf(p, groups, key).label})`);
  const prov = p.members ? providersSetHere(p) : p.ownProviders ? [p] : [];
  if (prov.length) out.push(p.members || multiHost ? `Providers on ${prov.map((m) => m.host ?? "a host").join(", ")}` : "Providers");
  return out;
}

/** "1 setting differs", "3 settings differ". */
export function differWords(n: number): string {
  return n === 1 ? "1 setting differs" : `${n} settings differ`;
}

/** Settings → Projects: what a project's row says before its folder, so the folder is what a narrow row cuts:
 *  its group, its host (with several hosts) or how many hosts a linked one is on, and how many settings differ. */
export function scopeParts(p: Project, groups: readonly ProjectGroup[] | undefined, multiHost: boolean): string[] {
  const parts: string[] = [];
  const group = findGroup(groups, p.groupId);
  if (group) parts.push(group.name);
  if (p.members) parts.push(`${p.members.length} hosts`);
  else if (multiHost && p.host) parts.push(p.host);
  const n = group ? overrideCount(p) : 0;
  if (n) parts.push(differWords(n));
  return parts;
}

/** The Groups card: who is in a group, "Fyr, dotfiles and 3 more", or "No projects yet". */
export function membersLine(members: readonly Pick<Project, "name">[]): string {
  if (!members.length) return "No projects yet";
  const names = members.slice(0, 2).map((m) => m.name);
  const more = members.length - names.length;
  return more ? `${names.join(", ")} and ${more} more` : names.join(", ");
}

/** The records a "Use <group>'s" press sends its reset to (V0.multi-project-scope). A reset of shared settings goes to one
 *  record: for a linked project the member whose group values the list shows (newest groupAt), so the own marks spread
 *  from it and cannot race a group move made on another host. Providers are each host's, and their reset leaves the own
 *  marks (and their stamp) alone, so it goes to every online member that sets its own. While the lead is offline nothing
 *  is sent; another offline member is left as it is, and its providers show as set there again once it is back. */
export function resetTargets(p: Project, online: (m: Project) => boolean, reset: "all" | "providers" | SettingKey[]): { id: string; reset: "all" | "providers" | SettingKey[] }[] {
  const all = (p.members ?? [p]).filter((m) => m.id);
  const ms = all.filter(online);
  const prov = (skip?: Project) => ms.filter((m) => m !== skip && m.ownProviders).map((m) => ({ id: m.id!, reset: "providers" as const }));
  if (reset === "providers") return prov();
  // The lead is chosen among all members, as linkProjects does: when it is offline, a reset on another member would
  // change marks that do not apply and report success, so nothing is sent.
  const at = (m: Project) => Date.parse(m.groupAt ?? "") || 0;
  const lead = all.reduce<Project | undefined>((a, b) => (!a || at(b) > at(a) ? b : a), undefined);
  if (!lead || !online(lead)) return [];
  return [{ id: lead.id!, reset }, ...(reset === "all" ? prov(lead) : [])];
}
