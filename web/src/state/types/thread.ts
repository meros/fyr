// The thread as the host sends it (docs/API-v0.md): its attention, questions, decisions, PR, tasks and wake-ups,
// and the decoded Thread the client works on. The client renders these; it never computes status.
import type { Usage } from "../../features/providers/usage.ts";
import type { HostId } from "../hostid.ts";
import type { NewProjectDraft } from "./project.ts";
import type { Change, Offer, OfferRun } from "./change.ts";

export type AttentionState =
  | "asking"
  | "failed"
  | "blocked"
  | "done"
  | "working"
  | "waiting"
  | "seen"
  | "snoozed"
  | "settled"
  | "archived";

export type Section = "needs" | "working" | "seen" | "snoozed" | "settled" | "archived";

/** V0.row-group-code, V0.settle-subgroup: the owner's move in Needs you, the host's code; the groups of Your move. */
export type NeedsCode = "answer" | "approve" | "unblock" | "settle";

export interface Attention {
  state: AttentionState;
  section: Section;
  reason?: string;
  /** V0.row-group-code: the group in Your move. V0.hold-and-stopped: "hold" in Moving without you, and "stopped" in
   *  section "seen" (the client's Stopped). Absent from a host before it (see rows.ts). */
  group?: NeedsCode | "hold" | "stopped";
  /** V0.row-group-code: the two parts of a reason "<word>: <subject>" or "<change title>: <need>" a row splits: the
   *  word goes in the state's place ("Run", "Settle", "Merge"), the subject on the line under it. */
  word?: string;
  subject?: string;
  /** V0.state-glyphs: the claim the attention comes from (run, quota, ci, watch, tasks, …); absent from an older host */
  kind?: string;
}

export interface Failure {
  class: string;
  message: string;
  at?: string;
}

export interface QuestionOption {
  label: string;
  description?: string;
  /** V0.one-decision: the option the agent suggests (the ask tool's `recommended`) */
  recommended?: boolean;
}

export interface Question {
  question: string;
  header?: string;
  multiSelect?: boolean;
  options: QuestionOption[];
}

interface Effect {
  action: string;
  args?: Record<string, unknown>;
  reason?: string;
  /** V0.merge-brief: on a merge ask, what the agent says of it */
  brief?: MergeBrief;
  /** V0.merge-brief: on a merge ask, what Fyr read of the PR when it was asked */
  facts?: MergeFacts;
}

/** V0.merge-brief: the agent's brief on a merge ask (internal/core/mergebrief.go). */
export interface MergeBrief {
  what?: string;
  risk?: "low" | "medium" | "high";
  riskWhy?: string;
  lookAt?: { file: string; lines?: string; why?: string; hunk?: string }[];
  verified?: string[];
  evidence?: BriefShot[];
}

export interface BriefShot {
  attachment?: string;
  url?: string;
  label?: string;
  pair?: string;
  title?: string;
  /** who made it: "agent" now; Fyr's own shots are a later phase */
  source?: string;
}

/** V0.merge-brief: what Fyr read of the PR at the ask. */
export interface MergeFacts {
  head?: string;
  files: number;
  additions: number;
  deletions: number;
  kinds?: string[];
  sensitive?: string[];
  more?: boolean;
}

export interface Decision {
  id: string;
  kind: "ask" | "approval" | "effect";
  createdAt?: string;
  agent?: string;
  questions?: Question[];
  tool?: string;
  input?: Record<string, unknown>;
  /** V0.tool-approval-judge: the judge's short reason when it escalated a tool call to the owner. */
  judgeNote?: string;
  /** V0.approval-rule-suggest: the command shape of an approval the judge escalated, and the approval-rule line for it. */
  shape?: { key: string; rule: string };
  effect?: Effect;
  /** V0.ask-tool: asked with Fyr's ask tool; the agent is not waiting in a tool call. */
  async?: boolean;
}

/** V0.thread-issues: a GitHub issue a thread links, and how it joined. */
export interface Issue {
  url: string;
  repo: string;
  number: number;
  title?: string;
  /** OPEN or CLOSED; absent until Fyr read it */
  state?: string;
  via: "pr" | "created" | "owner" | "agent";
  /** the thread's PR that closes it (via "pr") */
  pr?: string;
  at: string;
}

export interface PullRequest {
  url: string;
  repo?: string;
  number: number;
  title?: string;
  state?: string; // OPEN | MERGED | CLOSED | MISSING (V0.72: GitHub says it does not exist)
  checks?: "pass" | "fail" | "pending" | "none" | string;
  review?: string;
  conflict?: boolean;
  /** V0.mergeable-unknown: GitHub had not computed mergeable; conflict is the last known answer */
  mergeUnknown?: boolean;
  /** V0.97: the head commit Fyr last read, and what the Ready rule reads */
  head?: string;
  draft?: boolean;
  mergeState?: string;
  autoMerge?: boolean;
  /** V0.101: when Fyr last read the PR, for "checked N s ago" */
  checkedAt?: string;
  /** V0.workflow-scope: the scope Fyr's gh login lacks to merge it ("workflow"); the card links GitHub instead of Merge */
  missingScope?: string;
  /** when GitHub merged it (RFC 3339) */
  mergedAt?: string;
}

/** A subagent or background task of a thread (SPEC V0.16). */
/** V0.agent-plan: one step of the agent's own plan */
export interface PlanStepDTO {
  text: string;
  status: "pending" | "active" | "done";
}

export interface TaskDTO {
  id: string;
  description: string;
  type?: string;
  status: "running" | "completed" | "failed" | "stopped";
  activity?: string;
  summary?: string;
  toolUses?: number;
  tokens?: number;
  startedAt?: string;
  updatedAt?: string;
  /** V0.195: a command the agent left running, and since when the thread has used almost no CPU beside it. */
  background?: boolean;
  tool?: string;
  /** V0.subagent-timeline: the Task/Agent call that started it */
  toolUseId?: string;
  quietSince?: string;
  /** V0.stall-on-row (2): the subagent ended saying its report comes later; reportLost: it will not come. */
  reportDue?: string;
  reportLost?: boolean;
}

/** V0.wakeups-via-watch, V0.quota-reset-wake: one armed wake-up on a thread. */
export interface WakeUp {
  rule: string;
  at: string;
  note?: string;
  provider?: string;
  window?: string;
  by?: string;
}

/** Decision 0039, V0.trans-host-handover: link to the counterpart thread on another host. */
interface HandoverLink {
  hostId: string;
  hostName?: string;
  threadId: string;
}

/** decision 0048: a message sent during a turn reaches the agent at its next step, or once the turn ended */
export type Reads = "step" | "turn";

export interface ThreadDTO {
  /** Increases on every change, also across host restarts: keep the higher (API v0). */
  rev?: number;
  /** V0.51: the name of the host that runs the thread */
  host?: string;
  /** Decision 0031: the install id of the host whose state or frame the thread came in; the client stamps it */
  hostId?: HostId;
  /** Decision 0031: the host's own id of the thread; `id` is the ref (`<hostId>/<rid>`) the client keys by */
  rid?: string;
  /** V0.51: the host is unreachable since then (RFC 3339): the front shows its cached copy, read-only */
  hostOffline?: string;
  /** V0.149 (4): why a root run request cannot ask for the password on the thread's host; absent when it can */
  rootPrompt?: string;
  /** V0.usage-ledger: the thread's tokens so far, from the host's usage ledger; absent before its first counted result */
  usage?: Usage;
  id: string;
  title: string;
  cwd: string;
  project: string;
  profile: string;
  model: string;
  /** V0.50: "" or missing is the provider's default */
  effort?: string;
  sessionId?: string;
  createdAt: string;
  updatedAt: string;
  running: boolean;
  /** Decision 0046, V0.starting-moves: set while Fyr starts the agent for a message and the run has not begun yet */
  starting?: string | null;
  runStartedAt?: string | null;
  /** Decision 0046, V0.101: when the last run ended */
  runEndedAt?: string | null;
  activity?: string;
  /** V0.owner-words: the first line the agent last wrote in the live run; absent before it wrote and when the run ends */
  said?: string;
  /** V0.state-glyphs: what the run does now, as a code (thinking, command, edit, read, search, web, agent, tool, approval, starting) */
  activityKind?: string;
  subagents?: number;
  activityAt?: string | null;
  summary?: string;
  failure?: Failure | null;
  decisions?: Decision[] | null;
  pr?: PullRequest | null;
  /** V0.thread-issues: the GitHub issues the thread links */
  issues?: Issue[];
  /** V0.59: the thread's change records */
  changes?: Change[];
  /** V0.60, #31: the thread's own actions and their last runs; a change and the live view hold their own */
  offers?: Offer[];
  runs?: OfferRun[];
  settledAt?: string | null;
  /** V0.104: when the owner pinned the thread; a pinned thread sorts above every other */
  pinnedAt?: string | null;
  archivedAt?: string | null;
  /** V0.project-archive: put away with its archived project; out of the inbox until new work brings it back */
  shelvedAt?: string | null;
  /** V0.hold-and-stopped: the thread was told to wait: by the owner, or by the agent of thread `from`; Resume ends it */
  hold?: { at: string; by: string; from?: string; fromTitle?: string; why?: string } | null;
  settleWhenDone?: boolean;
  settleWhenMerged?: boolean;
  /** V0.delivered: what the agent delivered when the thread settled on its word */
  settle?: { delivery?: Delivery; why?: string };
  /** V0.settle-request: the agent said its work is done; a Settle chip shows. V0.delivered: delivery says what it
   *  delivered and where; auto means Fyr settles it itself once nothing waits, so no chip shows */
  settleAsk?: { at: string; why?: string; delivery?: Delivery; auto?: boolean } | null;
  /** V0.59 (7): settles when the change (an id or a key) reaches the phase */
  settleWhen?: { change: string; phase: string };
  /** V0.wakeups-via-watch, V0.quota-reset-wake: armed wake-ups (timed or quota reset), soonest first; note is the prompt it runs then */
  wakes?: WakeUp[];
  /** V0.waits-strip: every armed watch of the agent's (a time, a change's phase, a check, the run's end), soonest wake-up first */
  waits?: { rule: string; text: string; by?: string; /** V0.snooze-until-wake: when a wait on a time wakes */ at?: string }[];
  /** the project this thread belongs to (V0.23); `project` stays the display name */
  projectId?: string;
  /** what "New project from this thread" starts with (V0.30, V0.55): the thread's folder; absent: a name only */
  newProject?: NewProjectDraft;
  /** V0.46: the end of the quiet hours of the thread's project, while they hold (RFC 3339) */
  quietUntil?: string;
  /** the thread whose agent started this one (V0.22) */
  parent?: string | null;
  /** V0.goals-record: the owner said No to making a goal of this thread */
  noGoalOffer?: boolean;
  /** The checkout branch, read after each run; empty when not a git checkout. */
  branch?: string | null;
  tasks?: TaskDTO[] | null;
  /** V0.agent-plan: the agent's own list of steps as it last reported it */
  plan?: PlanStepDTO[] | null;
  /** V0.37: the agent keeps a live view */
  liveView?: boolean;
  /** V0.45: a handover to another profile is going on */
  handover?: { to: string; model?: string; at: string } | null;
  /** V0.quota-account-out: the account the thread runs on is out of quota until `until` (RFC 3339), as a thread on it found */
  quotaOut?: { account?: string; profile: string; until: string; from?: string } | null;
  /** V0.quota-account-out: the owner's messages kept for the reset instead of starting a run the provider refuses */
  held?: { id: string; text: string; at: string }[] | null;
  /** V0.quota-account-out: the account the thread waits on for quota; threads with one key are handed over together */
  quotaAccount?: string;
  /** Decision 0039, V0.trans-host-handover: cross-host handover links */
  handedOverFrom?: HandoverLink | null;
  handedOverTo?: HandoverLink | null;
  /** V0.37: the live view; read it through liveViewOf (view.ts) */
  live?: { pageId?: string; state?: Record<string, unknown>; updatedAt?: string; checkedAt?: string; headline?: string; offers?: Offer[]; runs?: OfferRun[] } | null;
  /** V0.33: messages the host still holds (sent, queued or accepted, not yet read) */
  outbox?: { id: string; state: string }[] | null;
  /** decision 0048: how the thread's session takes the owner's actions; reads: when a message sent during a turn reaches the agent */
  conduct?: { reads?: Reads } | null;
  /** V0.143: the live agent process takes nothing Fyr writes; since its last output, and why */
  unresponsive?: { since: string; at: string; reason: string } | null;
  /** V0.153: Fyr waits for a thrashing host instead of killing a slow agent */
  machineWait?: { since: string; why: string } | null;
  /** V0.210: a question Fyr read in the agent's text; the owner's message, Not a question or a settle clears it */
  attention: Attention;
  /** V0.185: snoozeWhenDone: the snooze lasts until work is done; snoozeUntil is then its maximum time */
  /** V0.snooze-every-wait: snoozeWait: the snooze lasts until this wait (its words) ends; snoozeUntil is then its maximum time */
  view?: { seenAt?: string | null; snoozeUntil?: string | null; snoozeWhenDone?: boolean; snoozeWait?: string } | null;
  unavailable?: Record<string, string> | null;
  /** V0.cold-threads-client: settled more than 7 days ago, sent as its row only (title, project, attention, pr, settle,
   *  trimmed changes); its lists may be missing. The opened thread reads it whole (cold.ts); never stored whole. */
  cold?: boolean;
}

/**
 * #41: the client's thread, a ThreadDTO as decode.ts leaves it. Every list is present (the host omits empty
 * ones), so no screen needs `?? []`. The wire type stays ThreadDTO.
 */
export interface Thread extends ThreadDTO {
  /** Slice 2b: the host whose state the thread is kept in; every thread the store holds has one */
  hostId: HostId;
  decisions: Decision[];
  tasks: TaskDTO[];
  plan: PlanStepDTO[];
  changes: Change[];
  offers: Offer[];
  runs: OfferRun[];
  outbox: { id: string; state: string }[];
  conduct: { reads?: Reads };
  unavailable: Record<string, string>;
  /** V0.goals-client: set on the row that stands in for a goal, and on no real thread (goals.ts `goalRow`) */
  goal?: import("../../features/goals/goals.ts").Goal;
  /** V0.workspace-section: this stand-in is what the workspace itself asks (Close, a check), a row of Your move beside its
   *  fixed row in Workspaces (goals.ts `goalAskRows`) */
  goalAsk?: true;
}

/** V0.delivered: what a thread delivered and where (core.Delivery). */
export type Delivery = {
  kind: "merged" | "pushed" | "ran" | "wrote" | "handoff" | "sent" | "answered" | "cancelled";
  ref?: string;
  proof?: string;
};
