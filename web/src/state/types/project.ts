// Projects, project groups, provider policies and profiles as the host sends them (docs/API-v0.md).
import type { HostId } from "../hostid.ts";

export interface Profile {
  id: string;
  name: string;
  color: string;
  models: string[];
  defaultModel?: string;
  /** V0.50: the models with the effort levels each takes */
  modelCaps?: { id: string; name?: string; efforts?: string[] }[];
  defaultEffort?: string;
  cli?: string;
  /** V0.50: why it cannot run now (no token or key yet); not offered in pickers */
  unavailable?: string;
  /** Decision 0046, V0.provider-policy: non-secret auth kind ("cli-login" | "api-key" | "none") */
  authKind?: string;
  /** the project ids (on its host) it is limited to; none or empty is every project */
  projects?: string[];
  /** Decision 0047, V0.project-groups: the group ids it is limited to; combined with projects (OR) */
  groups?: string[];
  /** Decision 0056: the same account's records on other hosts share it */
  link?: string;
  /** Decision 0056: the account of a ready login as a one-way hash; two hosts signed in to one account say the same */
  loginId?: string;
}

/** Decision 0047, V0.project-groups: cross-host replicated project policy group. */
export interface ProjectGroup {
  id: string;
  name: string;
  /** standing schedule only (no quietNow/quietLift on groups) */
  quiet?: QuietHours[];
  priority?: "high" | "low";
  agentSettle?: "auto";
  toolApproval?: "auto";
  /** cross-host fail-closed restriction: unconfigured hosts offer zero providers */
  strictProviders?: boolean;
  updatedAt?: string;
  deletedAt?: string;
}

/** Decision 0047, V0.project-groups: explicit per-project cross-host override flags. */
export interface ProjectOverrides {
  quiet?: boolean;
  priority?: boolean;
  agentSettle?: boolean;
  toolApproval?: boolean;
}

/** Decision 0047, V0.project-groups: resolved policy values for a grouped project. */
export interface ResolvedProject {
  quiet?: QuietHours[];
  quietNow?: string;
  quietLift?: string;
  priority?: "high" | "low";
  agentSettle?: "auto";
  toolApproval?: "auto";
  providers?: ProviderPolicy;
  strictProviders?: boolean;
}

/** Decision 0046, V0.provider-policy: one provider entry in a project's provider policy. */
export interface ProviderEntry {
  profile: string;
  model?: string;
  effort?: string;
}

/** Decision 0046, V0.provider-policy: host-local Primary/Fallback tiers and fail-closed Strict isolation. */
export interface ProviderPolicy {
  primary?: ProviderEntry[];
  fallback?: ProviderEntry[];
  pickMode?: string;
  quotaFallback?: string;
  allowPaidFallback?: boolean;
  strict?: boolean;
}

/** What "New project from this thread" starts with (V0.55): a name and the thread's folder. */
export interface NewProjectDraft {
  name: string;
  folder: string;
}

export interface ProjectIconSpec {
  kind: "monogram" | "emoji" | "line" | string;
  /** Missing when empty: the host omits it. */
  value?: string;
}

/** A project: a name, a colour and one folder on its host (V0.55, decision 0017). Without a folder threads are filed
 *  in it by hand. */
export interface Project {
  id?: string;
  /** V0.approval-rule-suggest: this host's count of the owner's allows in a row per command shape; closed once added or dismissed */
  ruleTally?: Record<string, { allows: number; closed?: "added" | "dismissed" }>;
  /** #42: when the host built this copy; the client keeps the higher of a snapshot's and a frame's */
  rev?: number;
  /** V0.51: the host the project lives on (a front stamps it) */
  host?: string;
  /** Decision 0031: the install id of the host the project came from; the client stamps it */
  hostId?: HostId;
  /** Decision 0031: the host's own id of the project; `id` is the ref */
  rid?: string;
  name: string;
  /** a palette name: slate blue sky teal green olive violet indigo rose brown */
  color?: string;
  icon?: ProjectIconSpec;
  /** the one folder on the project's host; threads there or below land in it (V0.55) */
  folder?: string;
  /** Decision 0034: records on several hosts with one link are one project */
  link?: string;
  /** Decision 0034: the folder's git origin, as the host read it */
  repo?: string;
  /** Decision 0034: when the values the members share were set; the newest wins */
  sharedAt?: string;
  /** V0.project-archive: when the owner archived it; absent is active. A linked project is archived when every member is */
  archivedAt?: string;
  /** Decision 0034: the client's: the member whose image a linked project shows */
  imageFrom?: { id: string; hostId: HostId };
  /** Decision 0034: the client's: every record of a linked project, the one shown first; absent on any other project */
  members?: Project[];
  profile?: string;
  model?: string;
  /** V0.model-choice: the default effort of a new thread here, when its model takes it */
  effort?: string;
  /** Decision 0046, V0.provider-policy: host-local provider policy (Primary/Fallback tiers and Strict isolation) */
  providers?: ProviderPolicy;
  threads?: number;
  lastUsed?: string;
  /** when the host made it; V0.121: projects the owner has not placed follow by this */
  createdAt?: string;
  /** V0.46: quiet hours, in the host's time zone: a list of windows (decision 0014 addendum); absent is off. */
  quiet?: QuietHours[];
  /** V0.project-priority: how much of the host its threads get (the slot queue, CPU); absent is normal */
  priority?: "high" | "low";
  /** V0.settle-request: what an agent's settle_request does; absent is ask (a Settle chip) */
  agentSettle?: "auto";
  /** V0.tool-approval-judge: how agent tool approvals run; absent is ask (always ask the owner) */
  toolApproval?: "auto";
  /** V0.approval-rules: the owner's rules for the approval judge on this project; absent is none. Only the owner sets them */
  approvalRules?: string;
  /** V0.46: the end of the quiet hours the project is in now (RFC 3339); absent when not quiet */
  quietUntil?: string;
  /** V0.quiet-now: the end of a quiet stretch the owner started by hand (RFC 3339); a time passed is off */
  quietNow?: string;
  /** V0.quiet-lift: the end of a lift of the quiet the owner held for (RFC 3339): not quiet until then; a time passed is off */
  quietLift?: string;
  /** V0.58: only on the stream, `{id, deleted: true}` after project.delete */
  deleted?: boolean;
  /** V0.116: the version of the project's image icon (served at /api/projects/<id>/icon); absent draws the glyph */
  image?: string;
  /** V0.project-icons-on-demand: when the image was set; a linked project shows its newest member's */
  imageAt?: string;
  /** V0.116: who set name, color and image: "owner", "agent", or "" for a placeholder; a key may be missing */
  by?: Partial<Record<SetupField, string>>;
  /** V0.116: the last project setup run: its thread, when, or why it could not start */
  setup?: { thread?: string; at: string; error?: string };
  /** V0.project-playbook: what the project does around and after a change lands (a PR merges, a branch is pushed) (playbook.ts) */
  playbook?: PlaybookEntry[];
  /** V0.project-playbook: when the playbook was last written; a linked project shows its newest member's */
  playbookAt?: string;
  /** Decision 0047, V0.project-groups: replicated group id; absent is ungrouped */
  groupId?: string;
  /** Decision 0047, V0.project-groups: explicit per-project cross-host override flags */
  own?: ProjectOverrides;
  /** Decision 0047, V0.project-groups: stamps groupId and own for linked projects (separate from sharedAt) */
  groupAt?: string;
  /** Decision 0047, V0.project-groups: host-local override flag for project.providers */
  ownProviders?: boolean;
  /** Decision 0047, V0.project-groups: resolved policy values when grouped */
  effective?: ResolvedProject;
}

/** V0.project-playbook: one entry of a project's playbook: a stage a merged change reaches, or one of the notes. */
export interface PlaybookEntry {
  slot: "stage" | "verify" | "promote" | "issue" | "run" | "rollback" | "lesson";
  /** a stage's environment: dev, prod; a lesson's short name (V0.playbook-lessons) */
  name?: string;
  how?: string;
  /** a stage: where it is looked at */
  url?: string;
  /** a stage: the shell command Fyr runs after a merge ({sha} is the merge commit; exit 0: the stage holds it) */
  probe?: string;
  /** the owner allowed the probe */
  probeOk?: boolean;
  /** a stage: reaching it makes a change live */
  live?: boolean;
  /** V0.playbook-moments, a stage: Fyr asks the owner to look at each change that gets here */
  ownerChecks?: boolean;
  /** V0.playbook-moments, a stage: the command that puts a change here by hand; Fyr shows it on a Run card */
  deployCmd?: string;
  /** V0.playbook-moments: the merges in a row the probe did not see here within a day */
  missed?: number;
  /** V0.playbook-probe-health: what the probe last answered on its host, and since when: it holds the commit
   *  (reached), not yet (waiting), it was stopped at the 30 s limit (timeout), or it cannot run (error) */
  last?: { state: "reached" | "waiting" | "timeout" | "error"; exit?: number; note?: string; at?: string };
  /** V0.playbook-moments: what an agent found that differs from the owner's entry (or remove: true to retire it) */
  suggest?: Pick<PlaybookEntry, "how" | "url" | "probe" | "deployCmd" | "live" | "ownerChecks" | "evidence" | "thread" | "at"> & { remove?: boolean };
  by: string;
  /** the thread it was learned in */
  thread?: string;
  evidence?: string;
  at?: string;
}

/** V0.116: the fields the setup agent fills. */
export type SetupField = "name" | "color" | "image";

/** One window of a project's quiet hours (V0.46): HH:MM; to not after from crosses midnight, from equal to to is
 *  all day; days are the start days, absent = every day. */
export interface QuietHours {
  from: string;
  to: string;
  days?: string[];
}
