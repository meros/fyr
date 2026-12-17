// The app shell: the App component wires the app-*.tsx hooks (state, connection, answers, actions, the keyboard,
// navigation) together and draws the phone (PhoneApp) or the desktop, both inside the same providers (AppProviders).

import { type Zone } from "./app-util.tsx";
import { render, type ComponentChildren, type ComponentProps } from "preact";
import { useEffect, useMemo, useRef } from "preact/hooks";
import { useAppState } from "./app-state.tsx";
import { useNavHistory } from "./app-history.tsx";
import { useConnection } from "./app-connection.tsx";
import { useAnswers, useDecisionCards } from "./app-cards.tsx";
import { useThreadActions } from "./app-actions.tsx";
import { useContextMenu } from "./app-menu.tsx";
import { useThreadList } from "./app-list.tsx";
import { useProjectActions } from "./app-projects.tsx";
import { useKeyboard } from "./app-keyboard.tsx";
import { useHostActions } from "./app-hosts.tsx";
import { usePhoneNav } from "./app-nav.tsx";
import type { Thread } from "./types.ts";
import { createApi, MOCK_OK_HOLD } from "./api.ts";
import { ApiContext } from "./api-context.ts";
import {
  sectionOf,
  type SectionKey,
  bannerDeploy,
  profilesOn,
  type View,
} from "./store.ts";
import { setAtEnd } from "./seen.ts";
import { keyHints } from "./keys.ts";
import { SetupInboxCard } from "./setup-ui.tsx";
import { ChangesBoard } from "./board-ui.tsx";
import { needsCount } from "./board.ts";
import { Inbox, Rail } from "./inbox.tsx";
import { UndContext } from "./undeclared-ctx.tsx";
import { ThreadPane } from "./thread.tsx";
import { useWholeThread } from "./cold.ts";
import { HandoverDialog } from "./handover-ui.tsx";
import { quotaPeers } from "./handover.ts";
import { setToolDetails } from "./prefs.ts";
import { ListResizer } from "./list-resize-ui.tsx";
import { PreviewViewer } from "./preview-ui.tsx";
import { CompareViewer } from "./compare-ui.tsx";
import { FileViewer } from "./file-view-ui.tsx";
import { Modal, NewThreadDialog, SnoozeMenu } from "./dialogs.tsx";
import { snoozeKeyCount } from "./snooze.ts";
import { isStandalone, promptInstall } from "./pwa.ts";
import { PhoneApp } from "./phone.tsx";
import { ConfirmProvider } from "./confirm-ui.tsx";
import { MergeProvider } from "./merge-ui.tsx";
import { DirectoryContext, ThreadsContext } from "./project-ui.tsx";
import { recordOf } from "./projects.ts";
import { FolderPickContext } from "./folder-picker.tsx";
import { HostsContext, ProfilesContext, UsualContext } from "./host-pick-ui.tsx";
import { usualProviders } from "./usual.ts";
import { HostMarksContext } from "./host-mark-ui.tsx";
import { DeployBanner, DeployMark } from "./deploy-ui.tsx";
import { StallBanner } from "./stall-ui.tsx";
import { FreezeBanner } from "./freeze-ui.tsx";
import type { HostId } from "./hostid.ts";
import { liveTrain, trainMark } from "./train.ts";
import { installPress, Pop } from "./motion-ui.tsx";
import { BusyCommandsContext } from "./commands.ts";
import { DecisionPendingContext } from "./decision-ui.tsx";
import { placeToast, toastPlaceKey } from "./toast-spot.ts";
import { installTooltips } from "./tooltip-ui.ts";
import { Boundary } from "./boundary.tsx";
import { HomeScreen } from "./home-ui.tsx";
import { ProjectPicker } from "./project-picker.tsx";
import { QuietGate } from "./quiet-ui.tsx";
import { markListFilter } from "./still-list-ui.ts";
import { installAway } from "./away.ts";
import { paneTransition } from "./pane-transition.ts";
import { mod } from "./modkey.ts";

/** V0.status-home: the keys the status screen names at its foot. */
const HOME_KEYS: [string, string][] = [
  ["j/k", "pick"],
  ["Enter", "open"],
  ["c", "new thread"],
  ["?", "keys"],
];

const hostApi = await createApi(); // #42: the mock Api is a chunk loaded only in mock mode

function App() {
  const A = useAppState();
  const N = useNavHistory({ ...A });
  const B = useConnection({ ...A, ...N });
  const C = useDecisionCards({ ...A, ...N, ...B });
  const D = useThreadActions({ ...A, ...N, ...B, ...C });
  const C2 = useAnswers({ ...A, ...C, ...D });
  const E = useContextMenu({ ...A, ...N, ...B, ...C, ...D });
  const F = useThreadList({ ...A, ...N, ...B, ...C, ...D, ...E });
  const G = useProjectActions({ ...A, ...N, ...B, ...C, ...D, ...E, ...F });
  useKeyboard({ ...A, ...N, ...B, ...C, ...C2, ...D, ...E, ...F, ...G });
  const I = useHostActions({ ...A, ...N, ...B, ...C, ...D, ...E, ...F, ...G });
  const J = usePhoneNav({ ...A, ...N, ...B, ...C, ...D, ...E, ...F, ...G, ...I });
  const { api, rawStore, fullStore, store, byHost, view, sel, zone, setZone, picked, setPicked, dialog, setDialog, snoozeTargets, handoverId, handoverAll, openHandover, openSettings, setTracker, sectionOpen, query, setQuery, help, searchRef, expanded, setExpanded, theme, inText, toolDetailsOn, phone, cmds, toast, nav, selecting, setSelecting, pushSt, canInstall, setCanInstall, env, pushReason, now, setProjectFilter, settingsAt, setSettingsAt, pickIds, filterId, searchList, quietHits, sec, filterView, gate, gatedThread, setArrival, arrivedHere, rows, guest, viewThread, navGo, navReplace, navBack, earlier, loadEarlier, decision, card, answers, decisionBusy, onCard, openThread, closePeek, closeThread, settle, settleAll, archive, openSnooze, snoozeList, snooze, snoozeUntilWait, runDeskAction, ctxMenu, submitAsk, answerField, winW, listOn, toggleList, toggleSection, nameSection, sectionUsed, hideShown, jump, send, projectActions, folderPicker, confirmHost, mergeHost, hostsCtx, folderPickView, openProjectScreen, directory, create, restartNow, cycleTheme, pwaControls, settingsFor, phoneActions, phoneSettingsGo, phoneSettingsReplace, undNav } = { ...A, ...N, ...B, ...C, ...C2, ...D, ...E, ...F, ...G, ...I, ...J };

  // V0.cold-threads-client: the thread the owner opened, read whole when its host sent it cold (its row only). The phone
  // opens it from its nav, the desktop from its view; one hook, so both fronts draw the same whole thread.
  const opened = useWholeThread(api, phone ? (nav.screen.name === "thread" && !gate.gated ? store.threads[nav.screen.id] : undefined) : viewThread);

  /** V0.freeze-all: the banner's Unfreeze, the owner's press. */
  const thawHost = async (id: HostId): Promise<string | null> => {
    const r = await api.command(id, "host.freezeAll", undefined, { on: false });
    return r.ok ? null : (r.error ?? "That did not work");
  };

  // V0.board-view: a thread that opens takes the main pane from the board (its URL already names the thread).
  const { board, setBoard, setBoardState } = A;
  useEffect(() => {
    if (view) setBoardState(false);
  }, [view, setBoardState]);
  const openBoard = () => {
    if (board && !view) return setBoard(false); // a second press on Changes goes back to the status screen
    if (view) closeThread();
    setBoard(true);
  };

  const providers: Omit<AppProvidersProps, "children"> = { directory, threads: store.threads, folderPicker, undNav, hostsCtx, hostMarks: store.hostMarks, confirm: confirmHost.ask, merge: mergeHost.ask, profiles: byHost, busyCommands: cmds.busyKeys, decisionBusy };

  if (phone) {
    return (
      <AppProviders {...providers}>
        <Boundary name="Fyr">
        <PreviewViewer />
        <CompareViewer />
        <FileViewer />
        <PhoneApp
          nav={{ at: nav, go: navGo, replace: navReplace, back: navBack }}
          store={store}
          profiles={byHost}
          onRetry={api.reconnect ? () => api.reconnect!() : undefined}
          allProjects={fullStore.projects}
          allHosts={fullStore.hostList}
          shownHere={{ hidden: A.deviceHidden, set: A.setHidden }}
          inbox={{ sec, rows, guest, search: { query, setQuery, list: searchList, quietHits }, openProject: openProjectScreen }}
          now={now}
          commands={cmds}
          open={{
            thread: opened,
            gated: gatedThread,
            events: nav.screen.name === "thread" ? store.events[nav.screen.id] : undefined,
            onEarlier: view && earlier[view.id] ? () => loadEarlier(view.id) : undefined,
            onAtEnd: (b) => setTracker((tr) => setAtEnd(tr, b)),
            card,
            onCard,
            submitAsk: answers.submit,
            cancelAsk: answers.cancel,
            allow: answers.allow,
            arrival: arrivedHere,
            setArrival,
          }}
          list={{ sectionOpen, toggleSection, nameSection, hideAt: hideShown, sectionUsed, expanded, onExpand: (k) => (markListFilter(), setExpanded((x) => ({ ...x, [k]: true }))), picked, setPicked, selecting, setSelecting }}
          device={{
            push: pushSt,
            pushReason,
            ios: env.ios,
            standalone: env.standalone,
            canInstall: canInstall && !isStandalone(),
            onInstall: () => void promptInstall().then((ok) => ok && setCanInstall(false)),
          }}
          settings={(at, header) => settingsFor(at, phoneSettingsGo, header, phoneSettingsReplace)}
          actions={phoneActions}
          filter={{ id: filterId, set: setProjectFilter }}
          filters={filterView}
          projectActions={projectActions}
          status={
            <>
              <FreezeBanner hosts={store.hostList} now={now} phone onThaw={thawHost} />
              <StallBanner stalls={store.stalls} multiHost={store.hostList.length > 1} phone />
              <DeployBanner p={bannerDeploy(store)} threads={store.threads} conn={store.conn} phone onRestartNow={() => void restartNow()} holdOk={MOCK_OK_HOLD} />
            </>
          }
          overlay={
            <>
              {folderPickView}
              {confirmHost.view}
              {mergeHost.view}
            </>
          }
        />
        </Boundary>
      </AppProviders>
    );
  }

  const activeSection: SectionKey | null = sel && store.threads[sel] ? sectionOf(store.threads[sel]) : null;
  const hints = keyHints({
    dialog,
    snoozeCount: dialog === "snooze" ? snoozeKeyCount(snoozeList()) : undefined,
    zone,
    hasSelection: !!sel,
    picked: picked.size,
    view: view?.mode ?? null,
    card: decision?.kind ?? null,
    cardMulti: !!(decision?.kind === "ask" && card && decision.questions?.[card.index]?.multiSelect),
    running: !!viewThread?.running,
    failed: (tgtThread(store, zone, view, sel)?.attention.state ?? "") === "failed",
    undo: !!toast?.undo && cmds.canUndo(),
    inText,
  });

  return (
    <AppProviders {...providers}>
    <div class="shell">
      <FreezeBanner hosts={store.hostList} now={now} onThaw={thawHost} />
      <StallBanner stalls={store.stalls} multiHost={store.hostList.length > 1} />
      <DeployBanner p={bannerDeploy(store)} threads={store.threads} conn={store.conn} onRestartNow={() => void restartNow()} holdOk={MOCK_OK_HOLD} />
      {ctxMenu}
      <PreviewViewer />
      <CompareViewer />
      <FileViewer />
      <div class={`${view ? "app open" : "app"}${listOn ? "" : " nolist"}`}>
        <Rail sec={sec} active={activeSection} profiles={byHost} conn={store.connShown} onRetry={api.reconnect ? () => api.reconnect!() : undefined} onJump={jump} extra={pwaControls} listOn={listOn} onToggleList={toggleList} onSettings={() => setDialog("settings")} onChanges={openBoard} changesOn={board && !view} changesNeeds={needsCount(store.threads)} changesTrain={((t) => (t ? trainMark(t, store.hostList.length > 1) : undefined))(liveTrain(store.trains))} update={<DeployMark p={bannerDeploy(store)} threads={store.threads} conn={store.conn} holdOk={MOCK_OK_HOLD} />} />
        <Boundary name="The inbox">
        <Inbox
          sec={sec}
          rows={rows}
          guest={guest}
          now={now}
          selected={sel}
          picked={picked}
          open={sectionOpen}
          expanded={expanded}
          query={query}
          searchRef={searchRef}
          searchable={searchList}
          onQuery={setQuery}
          onToggle={toggleSection}
          onSettleAll={settleAll}
          autoHideAt={hideShown}
          onSectionActivity={sectionUsed}
          // V0.refresh-2026: the pane fades to the thread the owner picked; the one already open does not fade again
          onClick={(id) => (id === view?.id ? openThread(id, "open") : paneTransition(() => openThread(id, "open")))}
          onBackground={closeThread}
          onExpand={(k) => (markListFilter(), setExpanded((x) => ({ ...x, [k]: true })))}
          onNew={() => setDialog("new")}
          filter={filterView}
          openProject={openProjectScreen}
          quietHits={quietHits}
          extra={pwaControls}
          setup={
            <SetupInboxCard
              hosts={fullStore.hostList}
              projectCount={fullStore.projects.length}
              onOpen={() => openSettings({ page: "setup" })}
            />
          }
          onFocusZone={() => setZone("list")}
          // V0.184: desktop only. The phone shows the list full screen with no pane beside it, so it has no edge to drag.
          resizer={<ListResizer win={winW} />}
        />
        </Boundary>
        {opened && view ? (
          <Boundary name="This thread" resetKey={view.id}>
          <ThreadPane
            thread={opened}
            mode={view.mode}
            events={store.events[view.id]}
            now={now}
            onEarlier={earlier[view.id] ? () => loadEarlier(view.id) : undefined}
            onBack={closePeek}
            profiles={byHost}
            card={card}
            answerField={answerField}
            onCard={onCard}
            onAllow={answers.allow}
            onSubmitAsk={submitAsk}
            onCancelAsk={answers.cancel}
            arrived={arrivedHere ? { a: arrivedHere, onBack: () => (setArrival(null), openThread(arrivedHere.from, "open")), onDismiss: () => setArrival(null) } : undefined}
            onRun={(a, args) => {
              if (a === "thread.settle") return settle(view.id);
              if (a === "thread.archive") return archive([view.id]);
              if (a === "thread.snoozeUntilWait") return snoozeUntilWait([view.id], String(args?.rule)); // V0.snooze-every-wait: leaves as the dialog's snooze
              return cmds.run(a, [view.id], args);
            }}
            onSnooze={() => openSnooze([view.id])}
            onAction={(a) => runDeskAction(a, view.id)}
            quotaPeers={quotaPeers(opened, store.threads).length}
            onHandover={(all) => openHandover(view.id, all)}
            onSend={send}
            onAtEnd={(b) => setTracker((tr) => setAtEnd(tr, b))}
            onFocusZone={() => {
              setZone("thread");
              if (view.mode === "peek") openThread(view.id, "open");
            }}
          />
          </Boundary>
        ) : gatedThread ? (
          <section class="th empty-th">
            <QuietGate project={recordOf(store.projects, gatedThread.projectId)} now={Date.now() + store.clockOffset} what="thread" onProject={openProjectScreen} />
          </section>
        ) : board && store.loaded ? (
          // V0.board-view: the Changes board in the main pane, like a thread: the same view the phone shows as a screen.
          <section class="th bdpane" aria-label="Changes">
            <Boundary name="Changes">
              <header class="bdph">
                <h1>Changes</h1>
              </header>
              <div class="bdpb">
                <ChangesBoard
                  threads={store.threads}
                  projects={store.projects}
                  trains={store.trains}
                  onRun={(id, a, args) => void cmds.run(a, [id], args)}
                  visit={api.boardVisit ? () => api.boardVisit!() : undefined}
                  onOpenThread={(id) => openThread(id, "open")}
                />
              </div>
            </Boundary>
          </section>
        ) : store.loaded ? (
          // V0.status-home: no thread open: the status screen.
          <section class="th">
            <Boundary name="Status">
              <HomeScreen sec={sec} projects={store.projects} profiles={byHost} hosts={store.hostList} now={now} loaded={store.loaded} conn={store.connShown} onOpen={(id) => openThread(id, "open")} onAllNeeds={() => jump("needs")} keys={HOME_KEYS} />
            </Boundary>
          </section>
        ) : (
          <section class="th empty-th">
            <div class="sys">{store.connShown === "offline" ? "Fyr is not reachable. Retrying…" : "Connecting…"}</div>
          </section>
        )}
      </div>
      {help && (
        <footer class="keys" aria-label="Keys">
          {hints.map(([key, label]) => (
            <span class="kh">
              <kbd>{key}</kbd>
              {label}
            </span>
          ))}
          <button class="kh theme" onClick={cycleTheme} title="Theme">
            theme: {theme === "system" ? "auto" : theme}
          </button>
          <button class="kh details" onClick={() => setToolDetails(!toolDetailsOn)} aria-pressed={toolDetailsOn} title="Show tool details: every tool group open, every machine line in full">
            tool details: {toolDetailsOn ? "on" : "off"}
          </button>
          <span class="kh">
            <kbd>?</kbd>close
          </span>
        </footer>
      )}
      {toast && (
        // V0.toast-spot: with a thread open the toast hangs under its header, off the chips and the composer
        <Pop key={toast.at} kind="toast" class={`toast${toast.error ? " err" : ""}`} role="status" place={(el) => placeToast(el, false)} placeKey={toastPlaceKey(view, listOn)}>
          <span class="ell">{toast.text}</span>
          {toast.undo && cmds.canUndo() && (
            <button class="btn sm" onClick={() => void cmds.doUndo()}>
              Undo <kbd>{mod("Z")}</kbd>
            </button>
          )}
        </Pop>
      )}
      {dialog === "new" && <NewThreadDialog onAddProject={projectActions.add} profiles={byHost} hosts={store.hostList} projects={store.projects} threads={Object.values(store.threads)} projectGroups={store.projectGroups} groupProviders={store.groupProvidersByHost} projectFilter={filterId} clockOffset={store.clockOffset} onClose={() => setDialog(null)} onCreate={create} onNewProject={(name, folder, host, groupId) => projectActions.create(name, folder, [], host, groupId)} />}
      {dialog === "picker" && (
        <Modal title={pickIds.length > 1 ? `Project for ${pickIds.length} threads` : "Project"} onClose={() => setDialog(null)} wide>
          {pickIds.length === 1 && store.threads[pickIds[0]]?.title && <div class="dsub ell">{store.threads[pickIds[0]].title}</div>}
          <div class="db">
            <ProjectPicker
              projects={store.projects}
              threads={pickIds.map((id) => store.threads[id]).filter(Boolean)}
              onPick={async (p) => {
                const e = await projectActions.move(pickIds, p?.id ?? null);
                if (!e) setDialog(null);
              }}
              onCreate={async (name, folder, groupId) => {
                const r = await projectActions.create(name, folder, pickIds, undefined, groupId);
                if (!r.error) setDialog(null);
                return r.error;
              }}
              onEdit={(p) => p.id && openProjectScreen(p.id)}
            />
          </div>
        </Modal>
      )}
      {dialog === "handover" && handoverId && store.threads[handoverId] && (
        <HandoverDialog
          t={store.threads[handoverId]}
          profiles={profilesOn(rawStore, store.threads[handoverId].hostId)}
          projects={store.projects}
          onClose={() => setDialog(null)}
          onConfirm={(pr, m, e) => cmds.handover(handoverId, pr, m, e)}
          also={quotaPeers(store.threads[handoverId], store.threads)}
          all={handoverAll}
          onConfirmMany={(pr, moves) => cmds.handoverMany(pr, moves)}
          onConfirmHost={async (args) => {
            const r = await cmds.handoverHost(handoverId, args);
            if (r.error) return r.error;
            if (r.threadId) openThread(r.threadId, "open");
            return null;
          }}
        />
      )}
      {dialog === "settings" && (
        <Modal title="Settings" wide cls="settings" onClose={() => setDialog(null)}>
          {settingsFor(settingsAt, (r) => setSettingsAt(r ?? { page: "providers" }))}
        </Modal>
      )}
      {dialog === "snooze" && <SnoozeMenu presets={snoozeList()} count={snoozeTargets.length} title={snoozeTargets.length === 1 ? store.threads[snoozeTargets[0]]?.title : undefined} onPick={snooze} onClose={() => setDialog(null)} />}
      {folderPickView}
      {mergeHost.view}
      {confirmHost.view}
    </div>
    </AppProviders>
  );
}

/** V0.rows-quiet: each project's usual provider; the same object while the names stay the same, so a thread's update
 *  re-renders no row through it (V0.app-state-renders). */
function useUsual(threads: AppProvidersProps["threads"], projects: AppProvidersProps["directory"]["projects"], byHost: AppProvidersProps["profiles"]) {
  const now = useMemo(() => usualProviders(Object.values(threads), projects, byHost), [threads, projects, byHost]);
  const kept = useRef(now);
  if (kept.current !== now) {
    const prev = kept.current;
    const prevKeys = Object.keys(prev);
    const nextKeys = Object.keys(now);
    const same = prevKeys.length === nextKeys.length && prevKeys.every((k) => prev[k] === now[k]);
    if (!same) kept.current = now;
  }
  return kept.current;
}

type AppProvidersProps = {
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
  children: ComponentChildren;
};

/** The contexts every screen of both fronts reads: projects, the threads by id, the folder picker, undeclared work's navigation, the
 *  hosts and their marks, the confirm dialog and each host's profiles. One nesting, so the fronts cannot differ. */
function AppProviders(p: AppProvidersProps) {
  const usual = useUsual(p.threads, p.directory.projects, p.profiles);
  return (
    <DirectoryContext.Provider value={p.directory}>
      <ThreadsContext.Provider value={p.threads}>
      <FolderPickContext.Provider value={p.folderPicker}>
        <UndContext.Provider value={p.undNav}>
          <HostsContext.Provider value={p.hostsCtx}>
            <HostMarksContext.Provider value={p.hostMarks}>
              <ConfirmProvider value={p.confirm}>
                <MergeProvider value={p.merge}>
                  <ProfilesContext.Provider value={p.profiles}>
                    <BusyCommandsContext.Provider value={p.busyCommands}>
                      <DecisionPendingContext.Provider value={p.decisionBusy}>
                        <UsualContext.Provider value={usual}>{p.children}</UsualContext.Provider>
                      </DecisionPendingContext.Provider>
                    </BusyCommandsContext.Provider>
                  </ProfilesContext.Provider>
                </MergeProvider>
              </ConfirmProvider>
            </HostMarksContext.Provider>
          </HostsContext.Provider>
        </UndContext.Provider>
      </FolderPickContext.Provider>
      </ThreadsContext.Provider>
    </DirectoryContext.Provider>
  );
}

function tgtThread(s: View, zone: Zone, view: { id: string } | null, sel: string | null): Thread | undefined {
  const id = zone === "thread" && view ? view.id : sel;
  return id ? s.threads[id] : undefined;
}

installPress();
installTooltips();
installAway();
render(
  <ApiContext.Provider value={hostApi}>
    <App />
  </ApiContext.Provider>,
  document.getElementById("app")!,
);
