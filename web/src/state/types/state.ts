// GET /api/state and the small replies of the v0 HTTP API (docs/API-v0.md): commands and folder listings.
import type { ThreadDTO } from "./thread.ts";
import type { Profile, Project, ProjectGroup, ProviderPolicy } from "./project.ts";

export interface ActionInfo {
  name: string;
  label: string;
  key?: string;
  bulk?: boolean;
}

/** A folder in the host folder picker (V0.42). */
export interface FsDir {
  name: string;
  path: string;
  repo?: boolean;
}

/** GET /api/fs/list (V0.42): a folder and its subfolders; parent is "" at the home folder. */
export interface FsListing {
  path: string;
  parent: string;
  dirs: FsDir[];
}

export interface StateDTO {
  now: string;
  /** SPEC V0.13: a different buildId after a reconnect reloads the page */
  buildId?: string;
  /** V0.171: the owner's host marks by install id ({id: {icon, color}}); a front's, missing when none is set */
  hostMarks?: Record<string, { icon?: string; color?: string }>;
  user: string;
  threads: ThreadDTO[];
  actions: ActionInfo[];
  profiles: Profile[];
  projects: Project[];
  /** V0.39: where an update of Fyr is, while one runs or just ended */
  deploy?: import("../../features/hosts/deploy.ts").DeployProgress | null;
  /** V0.51: the front's hosts; missing from a host older than the split */
  hosts?: import("../../features/hosts/hosts.ts").HostInfo[];
  /** V0.121: the owner's project order, one list across a front's hosts; absent until set */
  projectOrder?: string[];
  /** V0.147: a host's newest stall of the last 24 h */
  stall?: unknown;
  /** V0.merge-train: a host's merge trains */
  trains?: unknown;
  /** V0.goals-record: the host's goals; absent without one */
  goals?: unknown;
  /** Decision 0054, V0.workspace-stacks-try-ship: owner-only stacks and active live slots */
  stacks?: unknown;
  liveSlots?: unknown;
  /** Decision 0047, V0.project-groups: replicated project groups */
  projectGroups?: ProjectGroup[];
  /** Decision 0047, V0.project-groups: this host's host-local group provider policies keyed by group id */
  groupProviders?: Record<string, ProviderPolicy>;
  /** Decision 0054, V0.workspace-core: optional host feature flags for rolling upgrades */
  capabilities?: { workspaces?: boolean };
}

export interface CommandReply {
  ok: boolean;
  threadId?: string;
  error?: string;
  /** project.create: the new project's id; thread.send and thread.create: { messageId } (V0.33) */
  result?: { id?: string; messageId?: string; [k: string]: unknown };
}
