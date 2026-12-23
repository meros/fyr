// V0.workflow-scope: GitHub refuses a merge of a PR that edits .github/workflows/ by a gh login without the workflow
// scope. The host marks such a PR (`pr.missingScope`) and refuses every way to Fyr's merge; the card keeps the
// owner's decision: Merge on GitHub (a link to the PR) or Not yet, never a Merge button whose press cannot work.
// V0.github-merge-recheck: clicking Merge on GitHub arms a bounded, debounced change.refresh on return to Fyr
// (focus / visibilitychange), and Check now fires change.refresh immediately without declining or marking merged on
// trust. Desktop and phone read it here and show the same words.

import type { Change } from "../../state/types/change.ts";
import type { Decision, PullRequest, Thread } from "../../state/types/thread.ts";

export interface GitHubMerge {
  /** the PR on GitHub */
  url: string;
  /** why Fyr cannot merge it, one sentence */
  why: string;
  /** V0.github-merge-recheck: the change id to refresh (`change.refresh { change }`), when known */
  change?: string;
  /** V0.github-merge-recheck: the PR's last checkedAt ISO timestamp, to clear the checking state on arrival */
  checkedAt?: string;
}

/** The label of the link that stands where Merge stood. */
export const GITHUB_MERGE = "Merge on GitHub";

/** V0.github-merge-recheck: the non-destructive re-check button beside Merge on GitHub. */
export const GITHUB_CHECK = "Check now";
export const GITHUB_CHECKING = "Checking…";
export const GITHUB_CHECK_DESC = "Ask GitHub whether the PR merged.";

/** Minimum delay after clicking Merge on GitHub before a focus event without an intervening blur/hide triggers a refresh. */
export const RETURN_MIN_MS = 500;
/** Cooldown between refreshes so paired visibilitychange + focus events or rapid tab switches only poll once. */
export const RETURN_COOLDOWN_MS = 3_000;
/** How long a Merge on GitHub click stays armed for automatic return-to-Fyr refreshes. */
export const RETURN_WINDOW_MS = 10 * 60_000;
/** Maximum automatic return-to-Fyr refreshes per Merge on GitHub click. */
export const RETURN_MAX_CHECKS = 3;
/** Fallback duration for the Check now loading spinner if checkedAt does not advance. */
export const CHECK_FEEDBACK_MS = 4_000;

/** Why Fyr cannot merge a PR whose merge needs `scope`. */
export const scopeWhy = (scope: string) => `Fyr's gh login lacks the ${scope} scope, which GitHub needs to merge a PR that edits .github/workflows/.`;

/** The GitHub merge of a PR Fyr cannot merge, or null. */
export function prGitHubMerge(pr: Pick<PullRequest, "url" | "missingScope" | "checkedAt"> | null | undefined, change?: string): GitHubMerge | null {
  if (!pr?.url || !pr.missingScope) return null;
  return {
    url: pr.url,
    why: scopeWhy(pr.missingScope),
    ...(change ? { change } : {}),
    ...(pr.checkedAt ? { checkedAt: pr.checkedAt } : {}),
  };
}

/** The change's GitHub merge, or null. */
export const changeGitHubMerge = (c: (Pick<Change, "pr"> & { id?: string }) | null | undefined) => prGitHubMerge(c?.pr, c?.id);

/** The GitHub merge of the merge decision d of thread t, or null: its change's PR. */
export function decisionGitHubMerge(t: Pick<Thread, "changes"> | null | undefined, d: Decision): GitHubMerge | null {
  if (d.kind !== "effect" || d.effect?.action !== "pr.merge") return null;
  const args = (d.effect.args ?? {}) as Record<string, unknown>;
  const c = t?.changes?.find((x) => x.id === args.change || (!!x.pr?.url && x.pr.url === args.pr));
  return changeGitHubMerge(c);
}

/** State of the bounded, debounced return-to-Fyr refresh triggered after clicking Merge on GitHub. */
export interface ReturnRefreshState {
  armedAt: number | null;
  left: boolean;
  remaining: number;
  lastRefreshAt: number;
}

export function initReturnRefresh(): ReturnRefreshState {
  return { armedAt: null, left: false, remaining: 0, lastRefreshAt: -Infinity };
}

/** Arm return-to-Fyr refresh when the owner clicks Merge on GitHub. */
export function armReturnRefresh(s: ReturnRefreshState, now: number): ReturnRefreshState {
  return { ...s, armedAt: now, left: false, remaining: RETURN_MAX_CHECKS };
}

/** Record that Fyr lost focus or visibility while armed. */
export function noteReturnLeave(s: ReturnRefreshState): ReturnRefreshState {
  return s.armedAt !== null ? { ...s, left: true } : s;
}

/** Record a manual Check now press so a trailing focus/visibilitychange event does not double-fire. */
export function noteManualCheck(s: ReturnRefreshState, now: number): ReturnRefreshState {
  return { ...s, lastRefreshAt: now };
}

/** Decide whether returning to Fyr (focus or visibilitychange to visible) at `now` should dispatch `change.refresh`. */
export function onReturnToFyr(s: ReturnRefreshState, now: number): { state: ReturnRefreshState; refresh: boolean } {
  if (s.armedAt === null || s.remaining <= 0) return { state: s, refresh: false };
  if (now - s.armedAt > RETURN_WINDOW_MS) {
    return { state: { ...s, armedAt: null, left: false, remaining: 0 }, refresh: false };
  }
  // After the first return refresh, another automatic refresh requires actually leaving Fyr again (blur / hidden).
  if (s.remaining < RETURN_MAX_CHECKS && !s.left) return { state: s, refresh: false };
  if (!s.left && now - s.armedAt < RETURN_MIN_MS) return { state: s, refresh: false };
  if (now - s.lastRefreshAt < RETURN_COOLDOWN_MS) return { state: s, refresh: false };
  const remaining = s.remaining - 1;
  return {
    state: {
      armedAt: remaining > 0 ? s.armedAt : null,
      left: false,
      remaining,
      lastRefreshAt: now,
    },
    refresh: true,
  };
}
