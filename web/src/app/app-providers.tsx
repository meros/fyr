// The contexts every screen of both fronts reads (AppProviders), and the values the shell gives them (useProviders).

import type { ComponentChildren, ComponentProps } from "preact";
import { useMemo, useRef } from "preact/hooks";
import type { Shell } from "./app-shell.tsx";
import { GoalsContext } from "./app-goals.tsx";
import { UndContext } from "../features/hosts/undeclared-ctx.tsx";
import { ConfirmProvider } from "../ui/confirm-ui.tsx";
import { MergeProvider } from "../features/changes/merge-ui.tsx";
import { DirectoryContext, ThreadsContext, ThreadTitlesContext } from "../features/projects/project-ui.tsx";
import { FolderPickContext } from "../features/projects/folder-picker.tsx";
import { HostsContext, ProfilesContext, UsualContext } from "../features/hosts/host-pick-ui.tsx";
import { usualProviders } from "../features/projects/usual.ts";
import { HostMarksContext } from "../features/hosts/host-mark-ui.tsx";
import { RootKeysContext } from "../features/hosts/root-host.ts";
import { BusyCommandsContext } from "../state/commands.ts";
import { DecisionPendingContext } from "../features/thread/decision-ui.tsx";

/** AppProviders' values from the shell. */
export function useProviders(s: Shell): Omit<AppProvidersProps, "children"> {
  const { store, modalStack, cmds } = s;
  // V0.root-run: one array while the keys stay the same, so a front state that changes nothing else re-renders no card
  const rootKeysKey = (store.lock?.rootKeys ?? []).join(",");
  const rootKeys = useMemo(() => (rootKeysKey ? rootKeysKey.split(",") : []), [rootKeysKey]);
  return {
    directory: s.directory,
    threads: store.threads,
    folderPicker: s.folderPicker,
    undNav: s.undNav,
    hostsCtx: s.hostsCtx,
    hostMarks: store.hostMarks,
    confirm: modalStack.askConfirm,
    merge: modalStack.askMerge,
    profiles: s.byHost,
    busyCommands: cmds.busyKeys,
    decisionBusy: s.decisionBusy,
    goals: s.goalsShell,
    rootKeys,
  };
}

/** V0.rows-quiet: each project's usual provider; the same object while the names stay the same, so a thread's update
 *  re-renders no row through it (V0.app-state-renders). V0.ui-responsiveness: skips recomputing across all threads when
 *  no thread's project, profile, or host changed. */
function useUsual(threads: AppProvidersProps["threads"], projects: AppProvidersProps["directory"]["projects"], byHost: AppProvidersProps["profiles"]) {
  const prevRef = useRef<{
    threads: AppProvidersProps["threads"];
    projects: AppProvidersProps["directory"]["projects"];
    byHost: AppProvidersProps["profiles"];
    count: number;
    result: Record<string, string>;
  } | null>(null);
  return useMemo(() => {
    const prev = prevRef.current;
    if (prev && prev.projects === projects && prev.byHost === byHost) {
      let count = 0;
      let same = true;
      for (const id in threads) {
        count++;
        const a = prev.threads[id];
        const b = threads[id];
        if (!a || (a !== b && (a.projectId !== b.projectId || a.project !== b.project || a.profile !== b.profile || a.hostId !== b.hostId))) {
          same = false;
          break;
        }
      }
      if (same && count === prev.count) {
        prev.threads = threads;
        return prev.result;
      }
    }
    const next = usualProviders(threads, projects, byHost);
    let count = 0;
    for (const _ in threads) count++;
    let result = next;
    if (prev) {
      const prevKeys = Object.keys(prev.result);
      const nextKeys = Object.keys(next);
      if (prevKeys.length === nextKeys.length && prevKeys.every((k) => prev.result[k] === next[k])) result = prev.result;
    }
    prevRef.current = { threads, projects, byHost, count, result };
    return result;
  }, [threads, projects, byHost]);
}

export type AppProvidersProps = {
  directory: ComponentProps<typeof DirectoryContext.Provider>["value"];
  threads: ComponentProps<typeof ThreadsContext.Provider>["value"];
  folderPicker: ComponentProps<typeof FolderPickContext.Provider>["value"];
  undNav: ComponentProps<typeof UndContext.Provider>["value"];
  hostsCtx: ComponentProps<typeof HostsContext.Provider>["value"];
  hostMarks: ComponentProps<typeof HostMarksContext.Provider>["value"];
  confirm: ComponentProps<typeof ConfirmProvider>["value"];
  merge: ComponentProps<typeof MergeProvider>["value"];
  profiles: ComponentProps<typeof ProfilesContext.Provider>["value"];
  busyCommands: ComponentProps<typeof BusyCommandsContext.Provider>["value"];
  decisionBusy: boolean;
  goals: ComponentProps<typeof GoalsContext.Provider>["value"];
  /** V0.root-run: this device's Run as root keys, for a root card's passkey */
  rootKeys: readonly string[];
  children: ComponentChildren;
};

/** Keeps a stable `id -> title` map while thread titles do not change, so StartedBy in rows skips SSE re-renders. */
function useThreadTitles(threads: AppProvidersProps["threads"]): Record<string, string> {
  const kept = useRef<{ map: Record<string, string>; count: number }>({ map: {}, count: 0 });
  return useMemo(() => {
    const prev = kept.current.map;
    let same = true;
    let count = 0;
    for (const id in threads) {
      count++;
      if (prev[id] !== (threads[id].title ?? "")) {
        same = false;
        break;
      }
    }
    if (same && count === kept.current.count) return prev;
    const next: Record<string, string> = {};
    let nextCount = 0;
    for (const id in threads) {
      next[id] = threads[id].title ?? "";
      nextCount++;
    }
    kept.current = { map: next, count: nextCount };
    return next;
  }, [threads]);
}

/** The contexts every screen of both fronts reads: projects, the threads by id, the folder picker, undeclared work's navigation, the
 *  hosts and their marks, the confirm dialog and each host's profiles. One nesting, so the fronts cannot differ. */
export function AppProviders(p: AppProvidersProps) {
  const usual = useUsual(p.threads, p.directory.projects, p.profiles);
  const titles = useThreadTitles(p.threads);
  return (
    <DirectoryContext.Provider value={p.directory}>
      <ThreadsContext.Provider value={p.threads}>
        <ThreadTitlesContext.Provider value={titles}>
        <FolderPickContext.Provider value={p.folderPicker}>
          <UndContext.Provider value={p.undNav}>
            <HostsContext.Provider value={p.hostsCtx}>
              <HostMarksContext.Provider value={p.hostMarks}>
                <ConfirmProvider value={p.confirm}>
                  <MergeProvider value={p.merge}>
                    <ProfilesContext.Provider value={p.profiles}>
                      <BusyCommandsContext.Provider value={p.busyCommands}>
                        <DecisionPendingContext.Provider value={p.decisionBusy}>
                          <UsualContext.Provider value={usual}>
                            <GoalsContext.Provider value={p.goals}>
                              <RootKeysContext.Provider value={p.rootKeys}>{p.children}</RootKeysContext.Provider>
                            </GoalsContext.Provider>
                          </UsualContext.Provider>
                        </DecisionPendingContext.Provider>
                      </BusyCommandsContext.Provider>
                    </ProfilesContext.Provider>
                  </MergeProvider>
                </ConfirmProvider>
              </HostMarksContext.Provider>
            </HostsContext.Provider>
          </UndContext.Provider>
        </FolderPickContext.Provider>
        </ThreadTitlesContext.Provider>
      </ThreadsContext.Provider>
    </DirectoryContext.Provider>
  );
}
