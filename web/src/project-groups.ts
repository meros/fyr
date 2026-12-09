// Decision 0047 (PR 5), V0.project-groups-ui: pure helpers for Project Groups decoding,
// two-level policy resolution, compact ProjectEditor inheritance summaries, and confirmations.
import type { Ask } from "./confirm.ts";
import { effectiveProviders, priorityOf, agentSettleOf, toolApprovalOf } from "./projects.ts";
import type { NormalizedPolicy } from "./provider-policy.ts";
import { quietList, windowWords } from "./quiet.ts";
import type { Profile, Project, ProjectGroup, ProviderPolicy, QuietHours } from "./types.ts";

export type InheritableSection = "providers" | "withoutAsking" | "priority" | "quiet";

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
  if (g.strictProviders) parts.push("Strict");
  return parts.length ? parts.join(" · ") : "Default settings";
}

/** Member count label: "4 projects", "1 project", "0 projects". */
export function groupMembersWord(n: number): string {
  return `${n} ${n === 1 ? "project" : "projects"}`;
}

/** Count how many inheritable settings on a grouped project explicitly override the group. */
export function overrideCount(p: Pick<Project, "groupId" | "own" | "ownProviders"> | undefined): number {
  if (!p?.groupId) return 0;
  let n = 0;
  if (p.own?.quiet) n++;
  if (p.own?.priority) n++;
  if (p.own?.agentSettle) n++;
  if (p.own?.toolApproval) n++;
  if (p.ownProviders) n++;
  return n;
}

/** Whether an inheritable UI section on a grouped project is currently overridden. */
export function sectionOverridden(p: Pick<Project, "groupId" | "own" | "ownProviders"> | undefined, section: InheritableSection): boolean {
  if (!p?.groupId) return true;
  switch (section) {
    case "providers":
      return !!p.ownProviders;
    case "withoutAsking":
      return !!p.own?.agentSettle || !!p.own?.toolApproval;
    case "priority":
      return !!p.own?.priority;
    case "quiet":
      return !!p.own?.quiet;
  }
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
  return `From ${group.name}: ${base}${strict ? " · Strict" : ""}`;
}

/** Compact summary for a grouped project's inherited Without asking row. */
export function inheritedWithoutAskingSummary(group: ProjectGroup): string {
  const settle = group.agentSettle === "auto" ? "Settle" : "Ask me";
  const tools = group.toolApproval === "auto" ? "Auto-judge" : "Ask me";
  if (settle === "Ask me" && tools === "Ask me") return `From ${group.name}: Ask me`;
  return `From ${group.name}: ${settle}, ${tools}`;
}

/** Compact summary for a grouped project's inherited Priority row. */
export function inheritedPrioritySummary(group: ProjectGroup): string {
  const p = priorityOf(group);
  return `From ${group.name}: ${capFirst(p)}`;
}

/** Compact summary for a grouped project's inherited standing Quiet hours row. */
export function inheritedQuietSummary(group: ProjectGroup): string {
  const list = quietList(group.quiet);
  if (!list.length) return `From ${group.name}: Off`;
  const words = list.map((w) => capFirst(windowWords(w, false)));
  return `From ${group.name}: ${words.join(", ")}`;
}

/** Confirmation before Delete group (Decision 0047 §4): confirms member count and explains that member projects keep their settings independently. */
export function deleteGroupAsk(g: Pick<ProjectGroup, "name">, memberCount: number): Ask {
  const text =
    memberCount === 0
      ? "No projects are in this group."
      : `Its ${groupMembersWord(memberCount)} ${memberCount === 1 ? "keeps its" : "keep their"} current settings independently, including quiet hours, approvals and provider rules.`;
  return { title: `Delete ${g.name}?`, text, confirm: "Delete group", danger: true };
}
