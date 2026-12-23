// Decision 0046, V0.provider-policy: pure helpers for project ProviderPolicy
// editing (Primary/Fallback tiers, deduplication, reordering, fail-closed messaging).
import { move } from "../inbox/reorder.ts";
import { effectiveProviders } from "../projects/projects.ts";
import type { Profile, Project, ProjectGroup, ProviderEntry, ProviderPolicy } from "../../state/types/project.ts";

export type ProviderTier = "primary" | "fallback";

export type NormalizedPolicy = ProviderPolicy & { primary: ProviderEntry[]; fallback: ProviderEntry[] };

/** Stable unique key for a (profile, model, effort) tuple. */
export function entryKey(e: ProviderEntry): string {
  return `${e.profile}\0${e.model ?? ""}\0${e.effort ?? ""}`;
}

function cleanEntry(e: ProviderEntry): ProviderEntry {
  const profile = e.profile.trim();
  const model = e.model?.trim() || "";
  const effort = e.effort?.trim() || "";
  return { profile, ...(model ? { model } : {}), ...(effort ? { effort } : {}) };
}

function withLists(pol: ProviderPolicy): NormalizedPolicy {
  return { ...pol, primary: [...(pol.primary ?? [])], fallback: [...(pol.fallback ?? [])] };
}

/** True when the project has more than one provider, any Fallback entry, or any policy flag set. */
/** V0.providers-one-form: pol with its first Primary entry edited by e (the simple Default provider row); an entry
 *  left without a provider is removed. */
export function withFirstEntry(pol: ProviderPolicy, e: Partial<ProviderEntry>): ProviderPolicy {
  const [first, ...rest] = pol.primary ?? [];
  const next: ProviderEntry = { ...first, ...e, profile: e.profile ?? first?.profile ?? "" };
  const primary = next.profile ? [next, ...rest] : rest;
  return { ...pol, primary };
}

export function isPolicyExpanded(pol: ProviderPolicy | undefined): boolean {
  if (!pol) return false;
  return (
    (pol.primary?.length ?? 0) > 1 ||
    (pol.fallback?.length ?? 0) > 0 ||
    !!pol.strict ||
    !!pol.pickMode ||
    !!pol.quotaFallback ||
    !!pol.allowPaidFallback
  );
}

/** Wire payload for project.update `providers`: null when completely empty, else cleaned object. */
export function policyPatch(pol: ProviderPolicy): ProviderPolicy | null {
  const primary = (pol.primary ?? []).map(cleanEntry).filter((e) => e.profile);
  const fallback = (pol.fallback ?? []).map(cleanEntry).filter((e) => e.profile);
  const pickMode = pol.pickMode && pol.pickMode !== "order" ? pol.pickMode : undefined;
  const quotaFallback = pol.quotaFallback && pol.quotaFallback !== "off" ? pol.quotaFallback : undefined;
  const allowPaidFallback = pol.allowPaidFallback || undefined;
  const strict = pol.strict || undefined;
  if (!primary.length && !fallback.length && !pickMode && !quotaFallback && !allowPaidFallback && !strict) return null;
  return {
    ...(primary.length ? { primary } : {}),
    ...(fallback.length ? { fallback } : {}),
    ...(pickMode ? { pickMode } : {}),
    ...(quotaFallback ? { quotaFallback } : {}),
    ...(allowPaidFallback ? { allowPaidFallback } : {}),
    ...(strict ? { strict } : {}),
  };
}

/** Whether candidate already exists across Primary and Fallback (optionally skipping one slot). */
export function hasDuplicateEntry(pol: ProviderPolicy, candidate: ProviderEntry, skip?: { tier: ProviderTier; index: number }): boolean {
  const key = entryKey(cleanEntry(candidate));
  for (const tier of ["primary", "fallback"] as const) {
    const list = pol[tier] ?? [];
    for (let i = 0; i < list.length; i++) {
      if (skip && skip.tier === tier && skip.index === i) continue;
      if (entryKey(cleanEntry(list[i])) === key) return true;
    }
  }
  return false;
}

export function addPolicyEntry(pol: ProviderPolicy, tier: ProviderTier, entry: ProviderEntry): { policy: NormalizedPolicy } | { error: string } {
  const c = cleanEntry(entry);
  if (!c.profile) return { error: "Choose a provider." };
  if (hasDuplicateEntry(pol, c)) return { error: "That provider, model and effort combination is already listed." };
  const next = withLists(pol);
  next[tier] = [...next[tier], c];
  return { policy: next };
}

export function updatePolicyEntry(pol: ProviderPolicy, tier: ProviderTier, index: number, entry: ProviderEntry): { policy: NormalizedPolicy } | { error: string } {
  const c = cleanEntry(entry);
  if (!c.profile) return { error: "Choose a provider." };
  if (hasDuplicateEntry(pol, c, { tier, index })) return { error: "That provider, model and effort combination is already listed." };
  const next = withLists(pol);
  if (index < 0 || index >= next[tier].length) return { error: "Provider entry no longer exists." };
  next[tier] = next[tier].map((item, i) => (i === index ? c : item));
  return { policy: next };
}

export function removePolicyEntry(pol: ProviderPolicy, tier: ProviderTier, index: number): NormalizedPolicy {
  const next = withLists(pol);
  next[tier] = next[tier].filter((_, i) => i !== index);
  return next;
}

export function movePolicyEntry(pol: ProviderPolicy, fromTier: ProviderTier, index: number, toTier: ProviderTier): NormalizedPolicy {
  const next = withLists(pol);
  if (fromTier === toTier || index < 0 || index >= next[fromTier].length) return next;
  const item = next[fromTier][index];
  next[fromTier] = next[fromTier].filter((_, i) => i !== index);
  next[toTier] = [...next[toTier], item];
  return next;
}

export function reorderPolicyTier(pol: ProviderPolicy, tier: ProviderTier, from: number, to: number): NormalizedPolicy {
  const next = withLists(pol);
  if (from < 0 || to < 0 || from >= next[tier].length || to >= next[tier].length) return next;
  next[tier] = move(next[tier], from, to);
  return next;
}

export function reorderPolicyTierByKeys(pol: ProviderPolicy, tier: ProviderTier, nextKeys: string[]): NormalizedPolicy {
  const next = withLists(pol);
  const byKey = new Map(next[tier].map((e) => [entryKey(e), e]));
  const reordered = nextKeys.map((k) => byKey.get(k)).filter((e): e is ProviderEntry => !!e);
  if (reordered.length === next[tier].length) next[tier] = reordered;
  return next;
}

/** First host profile not yet in Primary or Fallback (else the first profile). */
export function suggestNextProfile(pol: ProviderPolicy, profiles: readonly Profile[]): string {
  const used = new Set([...(pol.primary ?? []), ...(pol.fallback ?? [])].map((e) => e.profile));
  return profiles.find((p) => !used.has(p.id))?.id ?? profiles[0]?.id ?? "";
}

/** Fail-closed error when a project (or its group) has Strict enabled and zero configured providers; "" otherwise. */
export function strictEmptyError(
  pr: Pick<Project, "name" | "providers" | "profile" | "model" | "effort" | "groupId" | "ownProviders" | "effective"> | undefined,
  group?: ProjectGroup,
  groupProvider?: ProviderPolicy,
): string {
  if (!pr) return "";
  const pol = effectiveProviders(pr, group, groupProvider);
  if (pol.strict && !pol.primary.length && !pol.fallback.length) {
    const activeGroup = !pr.ownProviders && group && group.id === pr.groupId && !group.deletedAt && group.name ? group : undefined;
    const strictName = activeGroup ? activeGroup.name : pr.name;
    return `No providers configured for ${strictName} on this host`;
  }
  return "";
}

/** True for pay-per-token API key providers (Decision 0046). */
export function isPayPerToken(p: Pick<Profile, "authKind"> | undefined): boolean {
  return p?.authKind === "api-key";
}

/** True when at least one listed Primary or Fallback entry uses a pay-per-token API key (Decision 0046 §6). */
export function policyHasPaidEntry(pol: ProviderPolicy, profiles: readonly Profile[]): boolean {
  const byId = new Map(profiles.map((p) => [p.id, p]));
  for (const e of [...(pol.primary ?? []), ...(pol.fallback ?? [])]) {
    if (isPayPerToken(byId.get(e.profile))) return true;
  }
  return false;
}

/** True when listed Primary and Fallback entries span more than one CLI family (Decision 0046 §6). */
export function policyMixesCLIs(pol: ProviderPolicy, profiles: readonly Profile[]): boolean {
  const byId = new Map(profiles.map((p) => [p.id, p]));
  const clis = new Set<string>();
  for (const e of [...(pol.primary ?? []), ...(pol.fallback ?? [])]) {
    const p = byId.get(e.profile);
    if (!p) continue;
    clis.add(p.cli || "claude");
    if (clis.size > 1) return true;
  }
  return false;
}
