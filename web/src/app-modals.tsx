// The modal stack drawn: the overlays both fronts share (overlayModal) and the desktop's dialogs (desktopModal).

import type { Shell } from "./app-shell.tsx";
import type { ModalEntry } from "./dialog-state.ts";
import { failed } from "./api.ts";
import { profilesOn } from "./store.ts";
import { GoalPicker } from "./goal-ui.tsx";
import { HandoverDialog } from "./handover-ui.tsx";
import { quotaPeers } from "./handover.ts";
import { Modal, NewThreadDialog, SnoozeMenu } from "./dialogs.tsx";
import { ConfirmDialog } from "./confirm-ui.tsx";
import { MergeDialog } from "./merge-ui.tsx";
import { FolderPicker, type FsApi } from "./folder-picker.tsx";
import { hostOfflineNote, multiHost } from "./hosts.ts";
import { BottomSheet } from "./motion-ui.tsx";
import { ProjectPicker } from "./project-picker.tsx";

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
    return phone ? (
      <BottomSheet key={entry.id} onClose={() => modalStack.resolveFolder(entry.id, null)} label={pickTitle} cls="fsheet" scrimCls="fscrim" layer>
        <div class="fsh">
          <span class="m-shh">{pickTitle}</span>
          <button class="m-fchg" onClick={() => modalStack.resolveFolder(entry.id, null)}>
            Cancel
          </button>
        </div>
        {body}
      </BottomSheet>
    ) : (
      <div key={entry.id} class="fmodal">
        <Modal title={pickTitle} onClose={() => modalStack.resolveFolder(entry.id, null)} wide>
          <div class="db">{body}</div>
        </Modal>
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
    case "new":
      return (
        <NewThreadDialog
          key={entry.id}
          onAddProject={projectActions.add}
          profiles={byHost}
          hosts={store.hostList}
          projects={store.projects}
          threads={Object.values(store.threads)}
          projectGroups={store.projectGroups}
          groupProviders={store.groupProvidersByHost}
          projectFilter={filterId}
          clockOffset={store.clockOffset}
          onClose={() => modalStack.closeModal(entry.id)}
          onCreate={create}
          onNewProject={(name, folder, host, groupId) => projectActions.create(name, folder, [], host, groupId)}
        />
      );
    case "picker":
      return (
        <Modal key={entry.id} title={entry.ids.length > 1 ? `Project for ${entry.ids.length} threads` : "Project"} onClose={() => modalStack.closeModal(entry.id)} wide>
          {entry.ids.length === 1 && store.threads[entry.ids[0]]?.title && <div class="dsub ell">{store.threads[entry.ids[0]].title}</div>}
          <div class="db">
            <ProjectPicker
              projects={store.projects}
              threads={entry.ids.map((id) => store.threads[id]).filter(Boolean)}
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
          </div>
        </Modal>
      );
    case "handover": {
      const t = store.threads[entry.threadId];
      if (!t) return null;
      return (
        <HandoverDialog
          key={entry.id}
          t={t}
          profiles={profilesOn(rawStore, t.hostId)}
          projects={store.projects}
          onClose={() => modalStack.closeModal(entry.id)}
          onConfirm={(pr, m, e) => cmds.handover(entry.threadId, pr, m, e)}
          also={quotaPeers(t, store.threads)}
          all={entry.all}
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
      const t = store.threads[entry.threadId];
      if (!t) return null;
      const at = goalsShell.of.get(t.id);
      return (
        <Modal key={entry.id} title={at && !at.finishedAt ? "Add threads" : "Make it a goal"} onClose={() => modalStack.closeModal(entry.id)} wide>
          <div class="db">
            <GoalPicker
              lead={t}
              threads={store.threads}
              onDone={(goal) => {
                modalStack.closeModal(entry.id);
                if (goal) goalsShell.open(goal);
              }}
            />
          </div>
        </Modal>
      );
    }
    case "snooze":
      return (
        <SnoozeMenu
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
