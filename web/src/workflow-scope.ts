// V0.workflow-scope: GitHub refuses a merge of a PR that edits .github/workflows/ by a gh login without the workflow
// scope. The host marks such a PR (`pr.missingScope`) and refuses every way to Fyr's merge; the card keeps the
// owner's decision: Merge on GitHub (a link to the PR) or Not yet, never a Merge button whose press cannot work.
// Desktop and phone read it here and show the same words.

import type { Change, Decision, PullRequest, Thread } from "./types.ts";

export interface GitHubMerge {
  /** the PR on GitHub */
  url: string;
  /** why Fyr cannot merge it, one sentence */
  why: string;
}

/** The label of the link that stands where Merge stood. */
export const GITHUB_MERGE = "Merge on GitHub";

/** Why Fyr cannot merge a PR whose merge needs `scope`. */
export const scopeWhy = (scope: string) => `Fyr's gh login lacks the ${scope} scope, which GitHub needs to merge a PR that edits .github/workflows/.`;

/** The GitHub merge of a PR Fyr cannot merge, or null. */
export function prGitHubMerge(pr: Pick<PullRequest, "url" | "missingScope"> | null | undefined): GitHubMerge | null {
  return pr?.url && pr.missingScope ? { url: pr.url, why: scopeWhy(pr.missingScope) } : null;
}

/** The change's GitHub merge, or null. */
export const changeGitHubMerge = (c: Pick<Change, "pr"> | null | undefined) => prGitHubMerge(c?.pr);

/** The GitHub merge of the merge decision d of thread t, or null: its change's PR. */
export function decisionGitHubMerge(t: Pick<Thread, "changes"> | null | undefined, d: Decision): GitHubMerge | null {
  if (d.kind !== "effect" || d.effect?.action !== "pr.merge") return null;
  const args = (d.effect.args ?? {}) as Record<string, unknown>;
  const c = t?.changes?.find((x) => x.id === args.change || (!!x.pr?.url && x.pr.url === args.pr));
  return changeGitHubMerge(c);
}
