// The slices of the app shell both fronts read: the store as the screens see it (view), where the owner is and how to
// move (nav), the thread commands (commands), the inbox's sections, search and selection (inbox), and the thread on
// screen (open). App (app.tsx) builds them from useShell() and provides them once with ShellProvider; the phone's
// screens and the desktop's shell read each one with its hook (useView, useNav, useCommands, useInbox, useOpen).

import { createContext, type ComponentChildren } from "preact";
import { useContext } from "preact/hooks";
import type { Decision, Thread } from "../state/types/thread.ts";
import type { FyrEvent } from "../state/types/events.ts";
import type { Project } from "../state/types/project.ts";
import type { HostId } from "../state/hostid.ts";
import type { SectionKey, Sections } from "../features/inbox/inbox-order.ts";
import type { View } from "../state/store.ts";
import type { ThreadCommands } from "../state/commands.ts";
import type { SnoozeCmd } from "../features/snooze-quiet/snooze.ts";
import type { NewThreadArgs } from "../features/new-thread/new-thread.ts";
import type { CardState } from "../features/thread/question.ts";
import type { Nav } from "./nav.ts";
import type { FilterView } from "../features/inbox/filters.ts";
import type { Guest } from "../features/inbox/selection.ts";
import type { PushStatus } from "../pwa/push.ts";
import type { AnswerMove } from "../features/inbox/arrived.ts";
import type { HostInfo, HostProfiles } from "../features/hosts/hosts.ts";
import type { ProjectPatch } from "../features/projects/project-editor.tsx";
import type { Hidden } from "../state/hidden.ts";
import type { ArchiveInfo } from "../features/inbox/archived.ts";
import type { RoundView } from "./app-round.tsx";

/** The phone's place (design/mobile: screens and sheets are history entries) and how to move. */
export interface ShellNav {
  at: Nav;
  go(n: Nav): void;
  replace(n: Nav): void;
  back(): void;
}

/** The thread on screen: its timeline, the question card's state, and the answers (they need the card). */
export interface OpenThread {
  thread: Thread | undefined;
  /** V0.114: the quiet thread the screen asked for, held behind the gate until the 30 s hold */
  gated?: Thread;
  events: FyrEvent[] | undefined;
  onEarlier?: () => void;
  onAtEnd(atEnd: boolean): void;
  card: CardState | null;
  onCard(fn: (cs: CardState) => CardState): void;
  submitAsk(d: Decision): Promise<boolean>;
  /** V0.ask-cancel: close the question card without an answer */
  cancelAsk(d: Decision): Promise<boolean>;
  /** V0.round: the thread was opened from the round, where an answer goes back to */
  fromRound(): boolean;
  allow(d: Decision, ok: boolean, change?: string): Promise<boolean>;
  /** V0.arrived-from: the answer that moved the owner to this thread */
  arrival: AnswerMove | null;
  setArrival(a: AnswerMove | null): void;
}

/** The app's one search (app-state.tsx), as the desktop's search box reads it. */
export interface ShellSearch {
  query: string;
  setQuery(q: string): void;
  /** what search may reach, in the list's order: the filters' threads, no quiet ones (V0.114) */
  list: Thread[];
  /** the hits the quiet lock leaves out, so the search says why and offers the hold */
  quietHits: number;
}

/** The inbox list's own state: open and expanded sections, selection mode and the picked rows. */
export interface ListState {
  sectionOpen: Partial<Record<SectionKey, boolean>>;
  /** A header's tap. */
  toggleSection(k: SectionKey): void;
  /** V0.186: the section named in the strip: it opens and stays open. */
  nameSection(k: SectionKey): void;
  expanded: Partial<Record<SectionKey, boolean>>;
  onExpand(k: SectionKey): void;
  /** V0.workspace-section: the workspaces the owner unfolded, and the press that folds or unfolds one */
  unfolded: ReadonlySet<string>;
  onFold(key: string): void;
  picked: Set<string>;
  setPicked(s: Set<string>): void;
  selecting: boolean;
  setSelecting(b: boolean): void;
}

/** This device: push and install (V0.119: the theme is in Settings → This device). */
export interface DeviceState {
  push: PushStatus;
  pushReason: string | null;
  ios: boolean;
  standalone: boolean;
  canInstall: boolean;
  onInstall(): void;
}

/** The thread commands that leave the open thread once the host took them (U8: settle, archive, snooze), Mark unseen,
 *  which restarts the seen timer, and New, which starts a thread. Every other command is `commands.run`. */
export interface LeavingActions {
  /** `unreadKept`: the unread threads a Select all left out, for the toast (V0.189); `sweep`: exclude unread rows (Finished Settle all) */
  settle(ids: string[], bulk?: boolean, unreadKept?: number, sweep?: boolean): unknown;
  /** V0.203: arms "settle when done", or cancels it when armed */
  settleWhenDone(id: string): void;
  archive(ids: string[]): void;
  /** a snooze choice's command (`snoozeCommand`) */
  snooze(c: SnoozeCmd): void;
  markUnseen(id: string): void;
  create(a: NewThreadArgs): Promise<string | null>;
}

/** What a project screen, picker or New thread does to projects (app-projects.tsx). */
export interface ProjectActions {
  update(id: string, patch: ProjectPatch): Promise<string | null>;
  setFolder(id: string, path: string): Promise<string | null>;
  /** V0.132: on `host`, else the threads' host; Decision 0047: optional `groupId` */
  create(name: string, folder: string, threadIds?: string[], host?: HostId, groupId?: string): Promise<{ error: string | null; id?: string }>;
  /** null: No project */
  move(ids: string[], projectId: string | null): Promise<string | null>;
  /** V0.58 */
  delete(id: string): Promise<string | null>;
  /** Decision 0034 */
  link(id: string, other: string): Promise<string | null>;
  unlink(id: string): Promise<string | null>;
  add(id: string, host: HostId, folder: string): Promise<{ error: string | null; id?: string }>;
  /** V0.project-archive */
  archive(id: string, on: boolean): Promise<string | null>;
  archiveInfo(id: string): ArchiveInfo;
}

/** The store as the screens read it, the clock, and this device. */
export interface ViewSlice {
  /** threads, projects, hosts and the connection, without what this device hides (store.ts viewOf) */
  store: View;
  /** slice 2b: each host's profiles by install id; a thread's and a project's are its own host's */
  profiles: HostProfiles;
  now: number;
  /** V0.207: every project, also those this device hides (`store` leaves them out) */
  allProjects: Project[];
  /** V0.207: every host, also those this device hides (`store` leaves them out); the setup card counts them */
  allHosts?: HostInfo[];
  /** V0.207, V0.settings-ia: what this device hides, for the project screen's Show on this device */
  shownHere?: { hidden: Hidden; set(h: Hidden): void };
  /** V0.134, Decision 0049 (Pillar 2.3): the shared host & project filter view (Inbox, ChangesBoard, New thread) */
  filters: FilterView;
  device: DeviceState;
  /** V0.stream-liveness: try the connection now, skipping the backoff wait (Retry now) */
  onRetry?(): void;
}

/** #41: the same thread commands, undo and toasts on both fronts, and what acts on projects. */
export interface CommandsSlice {
  commands: ThreadCommands;
  actions: LeavingActions;
  projectActions: ProjectActions;
  /** V0.83: Restart now, after its confirmation */
  restartNow: () => void;
}

/** The inbox: its sections and rows, the search, the list's own state, and the round. */
export interface InboxSlice {
  /** the inbox's sections; the search; where a quiet project is lifted (V0.quiet-lift, its page); V0.192: rows is what
   *  the list draws (sec, with the current thread when the filters hide it), guest that row */
  inbox: {
    sec: Sections;
    /** V0.goals-client: the same as threads, where `sec` may have goals' rows: the status screen and the round */
    threads: Sections;
    /** V0.one-needs-count: what waits for the owner */
    moves: Thread[];
    rows: Sections;
    guest: Guest | null;
    search: ShellSearch;
    openProject(id: string, focus?: string): void;
  };
  list: ListState;
  /** V0.round, V0.workspace-ux: the round, and starting one (optionally scoped to one workspace) */
  round: { view: RoundView; start(workspaceId?: string): void };
}

/** Every slice in one object: what ShellProvider takes. */
export type ShellSlices = ViewSlice & CommandsSlice & InboxSlice & { nav: ShellNav; open: OpenThread };

const ViewContext = createContext<ViewSlice | null>(null);
const NavContext = createContext<ShellNav | null>(null);
const CommandsContext = createContext<CommandsSlice | null>(null);
const InboxContext = createContext<InboxSlice | null>(null);
const OpenContext = createContext<OpenThread | null>(null);

function need<T>(v: T | null, name: string): T {
  if (!v) throw new Error(`${name} is read outside ShellProvider`);
  return v;
}

export const useView = (): ViewSlice => need(useContext(ViewContext), "useView");
export const useNav = (): ShellNav => need(useContext(NavContext), "useNav");
export const useCommands = (): CommandsSlice => need(useContext(CommandsContext), "useCommands");
export const useInbox = (): InboxSlice => need(useContext(InboxContext), "useInbox");
export const useOpen = (): OpenThread => need(useContext(OpenContext), "useOpen");

/** Provides each slice of `value` under its own context. */
export function ShellProvider({ value: v, children }: { value: ShellSlices; children?: ComponentChildren }) {
  const view: ViewSlice = { store: v.store, profiles: v.profiles, now: v.now, allProjects: v.allProjects, allHosts: v.allHosts, shownHere: v.shownHere, filters: v.filters, device: v.device, onRetry: v.onRetry };
  const commands: CommandsSlice = { commands: v.commands, actions: v.actions, projectActions: v.projectActions, restartNow: v.restartNow };
  const inbox: InboxSlice = { inbox: v.inbox, list: v.list, round: v.round };
  return (
    <ViewContext.Provider value={view}>
      <NavContext.Provider value={v.nav}>
        <CommandsContext.Provider value={commands}>
          <InboxContext.Provider value={inbox}>
            <OpenContext.Provider value={v.open}>{children}</OpenContext.Provider>
          </InboxContext.Provider>
        </CommandsContext.Provider>
      </NavContext.Provider>
    </ViewContext.Provider>
  );
}
