// Shared Preact contexts for thread identity, titles, directory navigation, and the open thread's host.
// Leaf module (no runtime imports from sibling UI files) so thread links, tool calls, and project UI stay acyclic.

import { createContext } from "preact";
import { useContext } from "preact/hooks";
import type { HostId } from "../../state/hostid.ts";
import type { Project, ProjectGroup, ProviderPolicy } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";

/** Threads and projects for labels deep in the tree, and a way to open a thread or a project. */
export interface Directory {
  projects: Project[];
  /** Every project Settings lists (including hidden-on-this-device ones), so door badges match Settings nav badges. */
  allProjects?: Project[];
  openThread(id: string): void;
  openProject(id: string, focus?: string): void;
  /** Open the project picker for a thread (V0.30). */
  pickProject(threadId: string): void;
  /** the project filter on the inbox (V0.135: then a row does not name its project) */
  projectFilter?: string | null;
  /** Decision 0047: replicated project groups */
  projectGroups?: ProjectGroup[];
  /** Decision 0047: host-local group provider policies by host id -> group id */
  groupProvidersByHost?: Record<string, Record<string, ProviderPolicy>>;
}

export const DirectoryContext = createContext<Directory>({ projects: [], openThread: () => {}, openProject: () => {}, pickProject: () => {} });
export const useDirectory = () => useContext(DirectoryContext);

/** V0.app-state-renders: every thread by id, for a link that names another thread by its title. Apart from the
 *  Directory, which changes only with the projects or the filter, so a thread's update re-renders only these links and
 *  not every row's project. */
export const ThreadsContext = createContext<Record<string, Thread>>({});

/** Thread titles only (`id -> title`), keeping object identity while titles stay unchanged so `StartedBy` in inbox
 *  rows and thread links in messages do not re-render on every SSE status/activity update. */
export const ThreadTitlesContext = createContext<Record<string, string>>({});

/** V0.54: the thread's host: its attachments, previews, and bare thread ids resolve against it. */
export const HostContext = createContext<HostId | undefined>(undefined);
