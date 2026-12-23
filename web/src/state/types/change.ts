// Changes (decision 0018), their needs, offers and CI annotations as the host sends them (docs/API-v0.md).
import type { PullRequest } from "./thread.ts";

/** V0.59 (decision 0018): one change a thread makes or asks for. */
export type ChangePhase = "working" | "review" | "landed" | "live" | "abandoned" | "reverted";

/** V0.101 (decision 0024 section 5): why a change waits on the owner, as the host computed it. head is the commit the
 *  cause is about (a Merge button is bound to it); ask and action name an open ask. */
export interface ChangeNeed {
  cause: "ask" | "ready" | "failure" | "fixing" | "waiting" | "automerge" | "merging"; // V0.205: automerge is muted, Fyr merges it itself; V0.merge-in-flight: so is a merge that was started
  head?: string;
  text?: string;
  ask?: string;
  action?: string;
  muted?: boolean;
}

export interface Change {
  id: string;
  key: string;
  kind: string;
  title: string;
  targets?: string[];
  branch?: string;
  revisions?: { id: string; summary?: string; url?: string; by: string; at: string }[];
  phase: ChangePhase;
  label?: string;
  conditions?: ChangeCondition[];
  evidence?: { kind: string; url?: string; attachment?: string; title?: string }[];
  group?: string;
  after?: string[];
  /** V0.101: why it waits on the owner, computed on the host; the client only reads it. cause: ask, ready, failure,
   *  fixing (muted: a failure while the agent runs) or waiting (V0.136, muted: a merge ask that waits for CI) */
  need?: ChangeNeed;
  /** V0.97: the change's PR as Fyr last read it, and what it waits for from the owner (the host's Ready rule) */
  pr?: PullRequest;
  /** V0.36: the owner dismissed this merged or closed PR */
  dismissed?: boolean;
  ready?: "Merge" | "Review and merge";
  phaseBy: "agent" | "observed" | "owner";
  /** V0.60, #31: the change's actions and their last runs */
  offers?: Offer[];
  runs?: OfferRun[];
  /** V0.66: the failed checks' annotations while the PR is open. The deploy watch is a Rule of the thread (#46). */
  annotations?: CiAnnotation[];
  /** #35, decision 0019: where its git facts are read */
  workspace?: { repo?: string; path?: string; branch?: string; base?: string; madeByFyr?: boolean };
  /** #35: the host record of the same branch this thread's change follows */
  observed?: string;
  /** #35: set on a host record (an observed branch): the threads that show it. It is one change on the board. */
  threads?: string[];
  /** V0.84: the owner's Not now and a fingerprint of what they saw; the host clears it when the change moves */
  parked?: { at: string; seen: string };
  /** V0.98: the change is finished and off the board; reason is the phase, "merged", "done" (the owner's Done) or
   *  "landed before v2" */
  done?: { at: string; by: "agent" | "observed" | "owner"; reason: string };
  /** V0.98 (4): when a fact of the change last moved */
  touchedAt?: string;
  /** V0.102: Fyr approved its merge by the repo's auto-merge setting, with no press */
  /** V0.sensitive-pr: why its merge is sensitive (the agent's reason, or the GitHub label "sensitive"); never auto-merged. */
  sensitive?: string;
  /** V0.fresh-ci: set while its green ran on an older main ("CI ran on an older main"); auto-merge waits for a green
   *  on current main, the owner's press does not. */
  ciStale?: string;
  autoApproved?: { repo?: string; deploy?: boolean; head: string; at: string };
  createdAt: string;
  updatedAt: string;
}

/** V0.66 (7): a check run's annotation on the PR's head commit. */
export interface CiAnnotation {
  path: string;
  line: number;
  endLine?: number;
  level: "failure" | "warning" | "notice";
  message: string;
  title?: string;
  check: string;
}

interface ChangeCondition {
  type: string;
  status: "ok" | "fail" | "pending";
  reason?: string;
  source: "agent" | "observed" | "owner";
  at: string;
}

/** V0.60: a button the owner presses, on a change, the thread or its live view. */
export interface Offer {
  id: string;
  on?: "thread" | "view";
  label: string;
  run: "fyr" | "script" | "agent";
  effect?: string;
  argv?: string[];
  cwd?: string;
  timeoutSec?: number;
  prompt?: string;
  in?: "this" | "new";
  when?: ChangePhase[];
  revision?: string;
  onOk?: ChangePhase;
  primary?: boolean;
  /** V0.149: a run request: the shell text the owner runs, why, and whether it runs as root through pkexec */
  request?: boolean;
  command?: string;
  why?: string;
  root?: boolean;
  /** V0.next-step-chips: a run request nothing waits on: a chip under the newest message, never in the dock */
  optional?: boolean;
  /** V0.run-card-surfaces: when a run request was asked; one newer than a snooze ends it (the host reads it) */
  askedAt?: string;
  by: "agent" | "observed";
  digest: string;
}

export interface OfferRun {
  action: string;
  label: string;
  by: string;
  at: string;
  running?: boolean;
  ok: boolean;
  exit?: number;
  output?: string;
  endedAt?: string;
}
