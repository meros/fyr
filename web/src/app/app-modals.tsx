// The modal stack drawn: the overlays both fronts share (overlayModal) and the desktop's dialogs (desktopModal).

import type { Shell } from "./app-shell.tsx";
import type { ModalEntry } from "./dialog-state.ts";
import { failed } from "../api/index.ts";
import { profilesOn } from "../state/store.ts";
import { GoalOverlay } from "../features/goals/goal-ui.tsx";
import { RunsOnOverlay } from "../features/thread/runs-on-ui.tsx";
import { quotaPeers } from "../features/thread/handover.ts";
import { NewThreadDialog, SnoozeOverlay } from "../ui/dialogs.tsx";
import { ConfirmDialog } from "../ui/confirm-ui.tsx";
import { MergeDialog } from "../features/changes/merge-ui.tsx";
import { FolderPicker, type FsApi } from "../features/projects/folder-picker.tsx";
import { hostOfflineNote, multiHost } from "../features/hosts/hosts.ts";
import { AnchoredOverlay } from "../ui/AnchoredOverlay.tsx";
import { ProjectOverlay } from "../features/projects/project-picker.tsx";

/** One overlay of the unified modal stack (Decision 0049 Pillar 2.2), on either front: the folder picker, a confirm
 *  or a merge. */
export function overlayModal(s: Shell, entry: ModalEntry, isTop: boolean) {
  const { api, fullStore, now, phone, modalStack } = s;
  if (entry.kind === "folderPicker") {
    const pickId = entry.options.host;
    const pickHost = fullStore.hostList.find((h) => h.id === pickId)?.name ?? "";
    const noHost = () => Promise.resolve(failed("No host to read folders from"));
    const pickFs: FsApi = pickId
      ? { fsList: (p) => api.fsList(pickId, p), fsRecent: () => api.fsRecent(pickId), fsRepos: () => api.fsRepos(pickId), fsMkdir: (a, b) => api.fsMkdir(pickId, a, b) }
      : { fsList: noHost, fsRecent: noHost, fsRepos: noHost, fsMkdir: noHost };
    const pickTitle = `${entry.options.title ?? "Pick a folder"}${pickHost && multiHost(fullStore.hostList) ? ` on ${pickHost}` : ""}`;
    const pickNote = hostOfflineNote(pickId, fullStore.hostList, now);
    const body = pickNote ? (
      <div class="note fnote" role="alert">
        {pickNote}
      </div>
    ) : (
      <FolderPicker key={pickId ?? ""} fs={pickFs} first={entry.options.first} onPick={(path) => modalStack.resolveFolder(entry.id, path)} autoFocus={!phone} />
    );
    const close = () => modalStack.resolveFolder(entry.id, null);
    // The phone's folder sheet stands 88 % high, so its heading carries a Cancel (there is little scrim left to tap); it is
    // a layer of its own over the screen (Back closes it). The desktop's dialog pads the picker in its body (db).
    const overlay = (
      <AnchoredOverlay
        key={entry.id}
        open
        onClose={close}
        label={pickTitle}
        title={pickTitle}
        sheetHeader={
          <div class="fsh">
            <span class="m-shh">{pickTitle}</span>
            <button class="m-fchg" onClick={close}>
              Cancel
            </button>
          </div>
        }
        sheetClass="fsheet"
        scrimClass={phone ? "fscrim" : undefined}
        dialogClass="wide"
      >
        {phone ? body : <div class="db">{body}</div>}
      </AnchoredOverlay>
    );
    return phone ? overlay : (
      <div key={entry.id} class="fmodal">
        {overlay}
      </div>
    );
  }
  if (entry.kind === "confirm") {
    return <ConfirmDialog key={entry.id} a={entry.ask} isTop={isTop} onDone={(ok) => modalStack.resolveConfirm(entry.id, ok)} />;
  }
  if (entry.kind === "merge") {
    return <MergeDialog key={entry.id} a={entry.ask} isTop={isTop} onDone={(ok) => modalStack.resolveMerge(entry.id, ok)} />;
  }
  return null;
}

/** One entry of the modal stack on the desktop: its own dialogs, else the overlays both fronts share. */
export function desktopModal(s: Shell, entry: ModalEntry, isTop: boolean) {
  const { store, rawStore, byHost, modalStack, projectActions, filterId, create, picked, setPicked, openProjectScreen, cmds, openThread, goalsShell, snoozeList, snooze } = s;
  switch (entry.kind) {
    case "new": {
      const wsGoal = entry.workspace ? store.goals.find((g) => g.id === entry.workspace!.goalId) : undefined;
      const capabilities = Object.fromEntries(Object.entries(store.hosts).map(([h, hs]) => [h, hs.capabilities]));
      return (
        <NewThreadDialog
          key={entry.id}
          onAddProject={projectActions.add}
          profiles={byHost}
          hosts={store.hostList}
          projects={store.projects}
          threads={Object.values(store.threads)}
          goals={store.goals}
          stacks={store.stacks}
          capabilities={capabilities}
          projectGroups={store.projectGroups}
          groupProviders={store.groupProvidersByHost}
          projectFilter={filterId}
          clockOffset={store.clockOffset}
          workspace={wsGoal ? { goal: wsGoal, asLead: entry.workspace?.asLead } : undefined}
          onClose={() => modalStack.closeModal(entry.id)}
          onCreate={create}
          onCreateWorkspace={async (host, title, projects, stackId) => {
            const id = await goalsShell.createWorkspace(host, title, projects, stackId);
            if (!id) return "Could not create the workspace";
            modalStack.closeModal(entry.id);
            goalsShell.open(id);
            return null;
          }}
          onNewProject={(name, folder, host, groupId) => projectActions.create(name, folder, [], host, groupId)}
        />
      );
    }
    case "picker":
      return (
        <ProjectOverlay
          key={entry.id}
          ids={entry.ids}
          threads={store.threads}
          projects={store.projects}
          onClose={() => modalStack.closeModal(entry.id)}
          onPick={async (p) => {
            const e = await projectActions.move(entry.ids, p?.id ?? null);
            if (!e) {
              modalStack.closeModal(entry.id);
              if (picked.size) setPicked(new Set());
            }
          }}
          onCreate={async (name, folder, groupId) => {
            const r = await projectActions.create(name, folder, entry.ids, undefined, groupId);
            if (!r.error) {
              modalStack.closeModal(entry.id);
              if (picked.size) setPicked(new Set());
            }
            return r.error;
          }}
          onEdit={(p) => p.id && openProjectScreen(p.id)}
        />
      );
    case "handover": {
      const t = store.threads[entry.threadId];
      if (!t) return null;
      return (
        <RunsOnOverlay
          key={entry.id}
          t={t}
          profiles={profilesOn(rawStore, t.hostId)}
          projects={store.projects}
          onClose={() => modalStack.closeModal(entry.id)}
          onModel={(a) => cmds.setModel(entry.threadId, a)}
          onConfirm={(pr, m, e) => cmds.handover(entry.threadId, pr, m, e)}
          also={quotaPeers(t, store.threads)}
          start={entry.start}
          onConfirmMany={(pr, moves) => cmds.handoverMany(pr, moves)}
          onConfirmHost={async (args) => {
            const r = await cmds.handoverHost(entry.threadId, args);
            if (r.error) return r.error;
            if (r.threadId) openThread(r.threadId);
            return null;
          }}
        />
      );
    }
    case "goal": {
      const t = entry.threadId ? store.threads[entry.threadId] : undefined;
      const g = entry.goalId ? store.goals.find((x) => x.id === entry.goalId) : undefined;
      if (!t && !g) return null;
      return (
        <GoalOverlay
          key={entry.id}
          lead={t}
          goal={g}
          threads={store.threads}
          onClose={() => modalStack.closeModal(entry.id)}
          onDone={(goal) => {
            modalStack.closeModal(entry.id);
            if (goal) goalsShell.open(goal);
          }}
        />
      );
    }
    case "snooze":
      return (
        <SnoozeOverlay
          key={entry.id}
          presets={snoozeList(entry.ids)}
          count={entry.ids.length}
          title={entry.ids.length === 1 ? store.threads[entry.ids[0]]?.title : undefined}
          onPick={(pick) => snooze(pick, entry.ids)}
          onClose={() => modalStack.closeModal(entry.id)}
        />
      );
    default:
      return overlayModal(s, entry, isTop);
  }
}
