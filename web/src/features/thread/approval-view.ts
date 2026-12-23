// The words of an approval or effect card, built once for both fronts (desktop DecisionCard,
// phone MAllow). Markup stays per front; what the card says does not.

import { declinesWithReason, NOT_YET_DESC } from "./decline.ts";
import { describeApproval, type ApprovalText } from "./approvals.ts";
import { decisionCIStale, describeEffect, type EffectText } from "../../app/effects.ts";
import type { Change } from "../../state/types/change.ts";
import type { Decision, PullRequest } from "../../state/types/thread.ts";
import { decisionGitHubMerge, type GitHubMerge } from "../changes/workflow-scope.ts";

export interface ApprovalView {
  /** card header word */
  label: string;
  /** the question the card asks */
  title: string;
  /** set for a tool approval: the body is the readable approval */
  approval: ApprovalText | null;
  /** set for an effect decision (merge, deploy, run): the body is the effect text */
  effect: EffectText | null;
  /** the host the thread runs on; both fronts show it in the body ("in cwd · on host") */
  host: string | undefined;
  yes: string;
  no: string;
  /** the line under each choice, "" for none */
  yesDesc: string;
  noDesc: string;
  /** V0.decline-reason: a merge ask's decline also offers Change… with one line of text */
  change: boolean;
  /** V0.workflow-scope: Fyr cannot merge it; the yes is a link to the PR on GitHub, with why */
  github: GitHubMerge | null;
}

/** Both fronts show the working folder and the host (the more informative of the two older behaviours). */
export function approvalView(d: Decision, thread: { cwd?: string; host?: string | null; changes?: Change[] }, pr?: Pick<PullRequest, "url" | "number" | "title"> | null): ApprovalView {
  const isApproval = d.kind === "approval";
  const approval = isApproval ? describeApproval(d, thread.cwd ?? "") : null;
  const stale = decisionCIStale({ changes: thread.changes ?? [] }, d); // V0.fresh-ci
  const change = !isApproval && declinesWithReason(d.effect?.action);
  const effect = isApproval ? null : { ...describeEffect(d, pr), ...(stale ? { ciStale: stale } : {}) };
  return {
    label: effect ? effect.label : "Approval",
    title: effect ? effect.title : approval!.title,
    approval,
    effect,
    host: thread.host || undefined,
    yes: effect ? effect.yes : "Allow",
    no: effect ? effect.no : "Deny",
    yesDesc: isApproval ? "Run it once." : "",
    noDesc: isApproval ? "The agent is told no and continues." : change ? NOT_YET_DESC : "Nothing happens; the agent is told.",
    change,
    github: decisionGitHubMerge({ changes: thread.changes ?? [] }, d),
  };
}
