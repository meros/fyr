// Shared Settings types and pure helpers (split from settings-ui.tsx to break circular dependencies across settings/*).

import type { ComponentChildren } from "preact";
import type { Api } from "../api/contract.ts";
import type { ArchiveInfo } from "../features/inbox/archived.ts";
import type { Hidden } from "../state/hidden.ts";
import type { HostId } from "../state/hostid.ts";
import type { HostInfo, HostProfiles } from "../features/hosts/hosts.ts";
import type { Theme } from "../features/inbox/inbox.tsx";
import type { ProjectPatch } from "../features/projects/project-editor.tsx";
import type { ViewKey } from "../features/projects/project-groups.ts";
import type { ProviderForm } from "../features/providers/providers.ts";
import type { PushPrefs, PushStatus } from "../pwa/push.ts";
import type { StallInfo } from "../features/thread/stall.ts";
import type { SetupReport } from "../features/hosts/setup.ts";
import type { Project, ProjectGroup, ProviderPolicy } from "../state/types/project.ts";
import type { HostLiveSlot, Stack } from "../features/projects/stacks.ts";
import type { SkinId } from "../ui/theme.ts";
import type { PageRef, SettingsCounts } from "./settings-nav.ts";

/** This device: kept in this browser. */
export interface SettingsDevice {
  push: PushStatus;
  pushReason: string | null;
  /** turn notifications on or off; the error, or null */
  setPush(on: boolean): Promise<string | null>;
  testPush(): Promise<string | null>;
  /** V0.notification-polish: what this device is told about */
  pushPrefs: PushPrefs;
  setPushPrefs(p: PushPrefs): void;
  theme: Theme;
  setTheme(t: Theme): void;
  skin: SkinId;
  setSkin(s: SkinId): void;
  canInstall: boolean;
  onInstall(): void;
  /** V0.207: the hosts and projects this device never shows */
  hidden: Hidden;
  setHidden(h: Hidden): void;
}

export interface ProjectActions {
  update(id: string, patch: ProjectPatch): Promise<string | null>;
  setFolder(id: string, path: string): Promise<string | null>;
  delete(id: string): Promise<string | null>;
  /** New project without a thread; the error, or null. V0.132: on `host` (several hosts); Decision 0047: optional `groupId` */
  create(name: string, folder: string, host: HostId, groupId?: string): Promise<string | null>;
  /** V0.121: the owner's project order (front.projectOrder); the error, or null */
  order(ids: string[]): Promise<string | null>;
  /** Decision 0034: linked projects; the error, or null */
  link(id: string, other: string): Promise<string | null>;
  unlink(id: string): Promise<string | null>;
  add(id: string, host: HostId, folder: string): Promise<string | null>;
  /** V0.project-archive: Archive (on) or Unarchive; the error, or null */
  archive(id: string, on: boolean): Promise<string | null>;
  archiveInfo(id: string): ArchiveInfo;
  /** Decision 0047: replicated project groups and host-local group provider policies */
  saveGroup?(args: Record<string, unknown>): Promise<{ error: string | null; id?: string }>;
  deleteGroup?(id: string): Promise<string | null>;
  setGroupProviders?(host: HostId, groupId: string, policy: Record<string, unknown> | null): Promise<string | null>;
}

export interface SettingsProps {
  api: Pick<Api, "providers" | "providersFound" | "command" | "frontCommand"> & Partial<Pick<Api, "autoMerge" | "autoDeploy" | "updates" | "setup" | "systemAgents" | "authState" | "authAct" | "peerState" | "peerAct" | "usage" | "usageOverhead" | "usageQuota">>;
  /** decision 0031 2.6: the name of the front this browser is connected through, for This device only */
  front: string;
  /** V0.51: the front's hosts with their state, the front's own among them */
  hosts?: HostInfo[];
  /** V0.owner-words: each host's last stall, which the banner shows only while it is news */
  stalls?: StallInfo[];
  /** V0.125: the state's user, for How this device gets in */
  user?: string;
  /** the page shown; null is the phone's nav screen (the desktop always shows a page) */
  at: PageRef | null;
  /** open a page (null: the phone's nav) */
  go(r: PageRef | null): void;
  /** replace the current page in history (phone: switching host tab on a host sub-page keeps Back pointing at Hosts) */
  replace?(r: PageRef | null): void;
  /** phone: the screen's header (title, and what sits at its right) */
  header?(title: ComponentChildren, end?: ComponentChildren): ComponentChildren;
  /** no connection to the host: what was last read shows and nothing can be changed */
  offline?: boolean;
  /** the providers changed: reload the state's profiles */
  onChanged?(): void;
  device: SettingsDevice;
  projects: Project[];
  /** Decision 0047: replicated project groups */
  projectGroups?: ProjectGroup[];
  /** Decision 0054, V0.workspace-stacks-ui: host-local owner-only stacks and active live slots */
  stacks?: Stack[];
  liveSlots?: HostLiveSlot[];
  /** Decision 0047: host-local group provider policies by host id -> group id */
  groupProvidersByHost?: Record<string, Record<string, ProviderPolicy>>;
  /** slice 2b: each host's profiles; a project's editor offers its own host's */
  profilesByHost: HostProfiles;
  /** the host's clock */
  now: number;
  /** the first state has arrived, so `now` is the host's clock (V0.120: the page's check on open waits for it) */
  clockKnown?: boolean;
  projectActions: ProjectActions;
  /** Decision 0037: open a newly created first thread from the Setup wizard */
  onOpenThread?(id: string): void;
}

/** V0.multi-project-scope: the Projects page shows the owner's order (and reorders), or the projects under each value of
 *  one setting (V0.project-settings-summary: any of them). Kept per device. */
export type ProjectsView = "order" | ViewKey;

/** The half-filled forms Settings keeps while it is open. */
export interface Drafts {
  project?: { name: string; folder: string; groupId?: string };
  /** by the host's name ("" with one host) */
  provider?: Record<string, ProviderForm>;
}

export interface PageView {
  title: ComponentChildren;
  /** the sub-page's parent, for the desktop crumb */
  parent?: string;
  /** at the end of the title line (desktop); first on the page (phone) */
  end?: ComponentChildren;
  lede?: string;
  body: ComponentChildren;
}

/** Page state the shell keeps, so a page's title line and its body agree. */
export interface PageUi {
  empty: boolean;
  /** V0.121: the Projects page's search and the phone's Reorder mode, kept here because the header holds Reorder */
  q: string;
  setQ(q: string): void;
  reordering: boolean;
  setReordering(b: boolean): void;
  /** V0.multi-project-scope: the Projects page's view, Order or one setting; kept here because the header's Reorder hides with it */
  projView: ProjectsView;
  setProjView(v: ProjectsView): void;
  /** V0.host-tabs: active host tab shared across multi-host Settings pages */
  hostPick: string | null;
  setHostPick(h: string): void;
  /** V0.settings-ia: the one count, for the host tabs' badges */
  counts: SettingsCounts;
  /** each host's setup report, by install id */
  setupReps: Record<string, SetupReport>;
  /** what was typed into a form that was left without Cancel */
  drafts: Drafts;
}

export const subKey = (r: PageRef) => (r.host ? `${r.host}/${r.sub ?? ""}` : (r.sub ?? ""));
