// The app shell: the App component wires the app-*.tsx hooks (state, connection, answers, actions, the keyboard,
// navigation) together and draws the phone (PhoneApp) or the desktop, both inside the same providers (AppProviders),
// under the front it picked (FrontContext: PHONE or DESKTOP), which every component reads with useFront().

import { type Zone } from "./app-util.tsx";
import { render, type ComponentChildren, type ComponentProps } from "preact";
import { useMemo, useRef } from "preact/hooks";
import { useLatest } from "./latest.ts";
import { useAppState } from "./app-state.tsx";
import { useNavHistory } from "./app-history.tsx";
import { useRoundActions, useRoundState } from "./app-round.tsx";
import { GoalsContext, useGoalActions } from "./app-goals.tsx";
import { GoalPane, GoalPicker } from "./goal-ui.tsx";
import { useConnection } from "./app-connection.tsx";
import { useAnswers, useDecisionCards } from "./app-cards.tsx";
import { useThreadActions } from "./app-actions.tsx";
import { useContextMenu } from "./app-menu.tsx";
import { useThreadList } from "./app-list.tsx";
import { useProjectActions } from "./app-projects.tsx";
import { useKeyboard } from "./app-keyboard.tsx";
import { useHostActions } from "./app-hosts.tsx";
import { usePhoneNav } from "./app-nav.tsx";
import type { Thread } from "./types/thread.ts";
import { createApi, failed, MOCK_OK_HOLD } from "./api.ts";
import { ApiContext } from "./api-context.ts";
import { sectionOf, type SectionKey } from "./inbox-order.ts";
import { bannerDeploy, profilesOn, type View } from "./store.ts";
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
import { ListResizer } from "./list-resize-ui.tsx";
import { PreviewViewer } from "./preview-ui.tsx";
import { CompareViewer } from "./compare-ui.tsx";
import { FileViewer } from "./file-view-ui.tsx";
import { Modal, NewThreadDialog, SnoozeMenu } from "./dialogs.tsx";
import { snoozeKeyCount } from "./snooze.ts";
import { isStandalone, promptInstall } from "./pwa.ts";
import { PhoneApp } from "./phone.tsx";
import { ConfirmDialog, ConfirmProvider } from "./confirm-ui.tsx";
import { MergeDialog, MergeProvider } from "./merge-ui.tsx";
import { DirectoryContext, ThreadsContext, ThreadTitlesContext } from "./project-ui.tsx";
import { recordOf } from "./projects.ts";
import { FolderPickContext, FolderPicker, type FsApi } from "./folder-picker.tsx";
import { HostsContext, ProfilesContext, UsualContext } from "./host-pick-ui.tsx";
import { hostOfflineNote, multiHost } from "./hosts.ts";
import { usualProviders } from "./usual.ts";
import { HostMarksContext } from "./host-mark-ui.tsx";
import { DeployMark } from "./deploy-ui.tsx";
import { SystemBanner } from "./system-banner-ui.tsx";
import { LockMark } from "./lock-mark-ui.tsx";
import { RootKeysContext } from "./runcard-ui.tsx";
import type { HostId } from "./hostid.ts";
import { liveTrain, trainMark } from "./train.ts";
import { BottomSheet, installPress, Pop } from "./motion-ui.tsx";
import { BusyCommandsContext } from "./commands.ts";
import { DecisionPendingContext } from "./decision-ui.tsx";
import { placeToast, toastPlaceKey } from "./toast-spot.ts";
import { installTooltips } from "./tooltip-ui.ts";
import { Boundary } from "./boundary.tsx";
import { HomeScreen } from "./home-ui.tsx";
import { RoundPane } from "./round-ui.tsx";
import { Button } from "./ui/index.ts";
import { ProjectPicker } from "./project-picker.tsx";
import { QuietGate } from "./quiet-ui.tsx";
import { markListFilter } from "./still-list-ui.ts";
import { installAway } from "./away.ts";
import { paneTransition } from "./pane-transition.ts";
import { mod } from "./modkey.ts";
import type { AppRoute } from "./route.ts";
import type { ModalEntry } from "./dialog-state.ts";
import { DESKTOP, FrontContext, PHONE } from "./front.ts";
import { CloseIcon } from "./ui/Glyphs.tsx";

/** V0.status-home: the keys the status screen names at its foot. */
const HOME_KEYS: [string, string][] = [
  ["j/k", "pick"],
  ["Enter", "open"],
  ["a", "start round"],
  ["c", "new thread"],
  ["?", "keys"],
];

const hostApi = await createApi(); // #42: the mock Api is a chunk loaded only in mock mode

function App() {
  const A = useAppState();
  const N = useNavHistory({ ...A });
  const B = useConnection({ ...A, ...N });
  const R = useRoundState({ ...A });
  const C = useDecisionCards({ ...A, ...N, ...B, ...R });
  const D = useThreadActions({ ...A, ...N, ...B, ...C });
  const L = useGoalActions({ ...A, ...N, ...D });
  const C2 = useAnswers({ ...A, ...N, ...R, ...C, ...D });
  const R2 = useRoundActions({ ...A, ...N, ...R, ...C, ...C2, ...D, ...L });
  const E = useContextMenu({ ...A, ...N, ...B, ...C, ...D, ...L });
  const F = useThreadList({ ...A, ...N, ...B, ...C, ...D, ...E });
  const G = useProjectActions({ ...A, ...N, ...B, ...C, ...D, ...E, ...F });
  useKeyboard({ ...A, ...N, ...B, ...C, ...C2, ...R2, ...D, ...E, ...F, ...G, ...L });
  const I = useHostActions({ ...A, ...N, ...B, ...C, ...D, ...E, ...F, ...G });
  const J = usePhoneNav({ ...A, ...N, ...B, ...C, ...D, ...E, ...F, ...G, ...I });
  const {
    api,
    rawStore,
    fullStore,
    store,
    byHost,
    route,
    sel,
    zone,
    setZone,
    picked,
    setPicked,
    modalStack,
    setTracker,
    sectionOpen,
    query,
    setQuery,
    help,
    searchRef,
    expanded,
    setExpanded,
    inText,
    phone,
    cmds,
    toast,
    nav,
    selecting,
    setSelecting,
    pushSt,
    canInstall,
    setCanInstall,
    env,
    pushReason,
    now,
    filterId,
    searchList,
    quietHits,
    sec,
    filterView,
    gatedThread,
    setArrival,
    arrivedHere,
    rows,
    guest,
    openThreadId,
    viewThread,
    navGo,
    navReplace,
    navBack,
    earlier,
    loadEarlier,
    decision,
    card,
    answers,
    decisionBusy,
    onCard,
    openThread,
    goHome,
    closeThread,
    openBoard,
    openSettings,
    settle,
    settleGroup,
    resumeAll,
    settleAll,
    archive,
    openSnooze,
    snoozeList,
    snooze,
    snoozeUntilWait,
    runDeskAction,
    ctxMenu,
    submitAsk,
    thenRound,
    roundView,
    openRound,
    roundFromRef,
    answerField,
    winW,
    listOn,
    toggleList,
    toggleSection,
    nameSection,
    jump,
    send,
    projectActions,
    folderPicker,
    hostsCtx,
    openProjectScreen,
    directory,
    create,
    restartNow,
    pwaControls,
    settingsFor,
    phoneActions,
    phoneSettingsGo,
    phoneSettingsReplace,
    undNav,
    selRow,
    secThreads,
    moves,
    goalsShell,
    goalById,
  } = { ...L, ...A, ...N, ...B, ...C, ...C2, ...R2, ...D, ...E, ...F, ...G, ...I, ...J };

  // V0.cold-threads-client: the thread the owner opened, read whole when its host sent it cold (its row only).
  const opened = useWholeThread(api, viewThread);
  // Stabilize Rail callbacks so memo(Rail) skips re-renders on conversation streaming / typing / focus changes.
  const railHome = useLatest(() => goHome());
  const railJump = useLatest(jump);
  const railToggleList = useLatest(toggleList);
  const railSettings = useLatest(() => openSettings());
  const railChanges = useLatest(openBoard);
  const railRetryFn = useLatest(() => api.reconnect?.());
  const railRetry = api.reconnect ? railRetryFn : undefined;
  const deploy = bannerDeploy(store);
  const railUpdate = useMemo(
    () => (
      <>
        <LockMark on={store.readOnly} lock={store.lock} skew={store.clockOffset} />
        <DeployMark p={deploy} threads={store.threads} conn={store.conn} holdOk={MOCK_OK_HOLD} />
      </>
    ),
    [deploy, store.threads, store.conn, store.readOnly, store.lock, store.clockOffset],
  );

  /** V0.freeze-all: the banner's Unfreeze, the owner's press. */
  const thawHost = async (id: HostId): Promise<string | null> => {
    const r = await api.command(id, "host.freezeAll", undefined, { on: false });
    return r.ok ? null : (r.error ?? "That did not work");
  };

  /** Render one overlay/modal from the unified modal stack (Decision 0049 Pillar 2.2). */
  const renderOverlayModal = (entry: ModalEntry, isTop: boolean) => {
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
  };

  const renderDesktopModal = (entry: ModalEntry, isTop: boolean) => {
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
        return renderOverlayModal(entry, isTop);
    }
  };

  // V0.root-run: one array while the keys stay the same, so a front state that changes nothing else re-renders no card
  const rootKeysKey = (store.lock.rootKeys ?? []).join(",");
  const rootKeys = useMemo(() => (rootKeysKey ? rootKeysKey.split(",") : []), [rootKeysKey]);
  const providers: Omit<AppProvidersProps, "children"> = {
    directory,
    threads: store.threads,
    folderPicker,
    undNav,
    hostsCtx,
    hostMarks: store.hostMarks,
    confirm: modalStack.askConfirm,
    merge: modalStack.askMerge,
    profiles: byHost,
    busyCommands: cmds.busyKeys,
    decisionBusy,
    goals: goalsShell,
    rootKeys,
  };

  if (phone) {
    return (
      <FrontContext.Provider value={PHONE}>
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
              inbox={{ sec, threads: secThreads, moves, rows, guest, search: { query, setQuery, list: searchList, quietHits }, openProject: openProjectScreen }}
              now={now}
              commands={cmds}
              open={{
                thread: opened,
                gated: gatedThread,
                events: nav.screen.name === "thread" ? store.events[nav.screen.id] : undefined,
                onEarlier: openThreadId && earlier[openThreadId] ? () => loadEarlier(openThreadId) : undefined,
                onAtEnd: (b) => setTracker((tr) => setAtEnd(tr, b)),
                card,
                onCard,
                submitAsk: (d) => thenRound(() => answers.submit(d)),
                cancelAsk: (d) => thenRound(() => answers.cancel(d)),
                allow: (d, ok, change) => thenRound(() => answers.allow(d, ok, change)),
                fromRound: () => roundFromRef.current === openThreadId,
                arrival: arrivedHere,
                setArrival,
              }}
              round={{ view: roundView, start: openRound }}
              list={{
                sectionOpen,
                toggleSection,
                nameSection,
                expanded,
                onExpand: (k) => (markListFilter(), setExpanded((x) => ({ ...x, [k]: true }))),
                picked,
                setPicked,
                selecting,
                setSelecting,
              }}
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
              filters={filterView}
              projectActions={projectActions}
              status={
                <SystemBanner hosts={store.hostList} stalls={store.stalls} deploy={bannerDeploy(store)} threads={store.threads} conn={store.conn} now={now} onThaw={thawHost} onRestartNow={() => void restartNow()} holdOk={MOCK_OK_HOLD} />
              }
              overlay={<>{modalStack.modals.map((m, idx) => renderOverlayModal(m, idx === modalStack.modals.length - 1))}</>}
            />
          </Boundary>
        </AppProviders>
      </FrontContext.Provider>
    );
  }

  const activeSection: SectionKey | null = selRow ? sectionOf(selRow) : null;
  const top = modalStack.top;
  const hints = help
    ? keyHints({
        dialog: top?.kind ?? null,
        snoozeCount: top?.kind === "snooze" ? snoozeKeyCount(snoozeList(top.ids)) : undefined,
        zone,
        hasSelection: !!sel,
        picked: picked.size,
        view: route.kind === "thread" ? "open" : null,
        goal: !!selRow?.goal && !picked.size && !(zone === "thread" && route.kind === "thread"),
        round: route.kind === "round" ? (decision?.kind === "ask" ? "ask" : roundView.kind === "merges" ? "merges" : roundView.thread ? "card" : "end") : undefined,
        card: decision?.kind ?? null,
        cardMulti: !!(decision?.kind === "ask" && card && decision.questions?.[card.index]?.multiSelect),
        running: !!viewThread?.running,
        failed: (tgtThread(store, zone, route, sel)?.attention.state ?? "") === "failed",
        undo: !!toast?.undo && cmds.canUndo(),
        inText,
      })
    : [];

  const renderMainPane = () => {
    if (route.kind === "settings") {
      // Decision 0049 (Pillar 2.1): Desktop Settings lives in the main pane (like Changes and Thread), eliminating
      // stacked modals and giving Usage charts, Host diagnostics, and Playbook editors full viewport space.
      return (
        <section class="th setpane" aria-label="Settings" data-fyr-busy="">
          <Boundary name="Settings">
            <header class="setph">
              <h1>Settings</h1>
              <button type="button" class="x" onClick={() => goHome()} aria-label="Close Settings" title="Close Settings (Esc)">
                <CloseIcon />
              </button>
            </header>
            {settingsFor(
              route.at,
              (r) => openSettings(r ?? { page: "providers" }),
              undefined,
              (r) => openSettings(r ?? { page: "providers" }, "replace"),
            )}
          </Boundary>
        </section>
      );
    }
    if (route.kind === "thread") {
      if (opened) {
        return (
          <Boundary name="This thread" resetKey={route.id}>
            <ThreadPane
              thread={opened}
              events={store.events[route.id]}
              now={now}
              onEarlier={earlier[route.id] ? () => loadEarlier(route.id) : undefined}
              onBack={closeThread}
              profiles={byHost}
              card={card}
              answerField={answerField}
              onCard={onCard}
              onAllow={(d, ok, change) => void thenRound(() => answers.allow(d, ok, change))}
              onSubmitAsk={submitAsk}
              onCancelAsk={(d) => void thenRound(() => answers.cancel(d))}
              arrived={arrivedHere ? { a: arrivedHere, onBack: () => (setArrival(null), openThread(arrivedHere.from)), onDismiss: () => setArrival(null) } : undefined}
              onRun={(a, args) => {
                if (a === "thread.settle") return settle(route.id);
                if (a === "thread.archive") return archive([route.id]);
                if (a === "thread.snoozeUntilWait") return snoozeUntilWait([route.id], String(args?.rule));
                return cmds.run(a, [route.id], args);
              }}
              onSnooze={() => openSnooze([route.id])}
              onAction={(a) => runDeskAction(a, route.id)}
              quotaPeers={quotaPeers(opened, store.threads).length}
              onHandover={(all) => modalStack.openHandover(route.id, all)}
              onSend={send}
              onAtEnd={(b) => setTracker((tr) => setAtEnd(tr, b))}
              onFocusZone={() => setZone("thread")}
            />
          </Boundary>
        );
      }
      if (gatedThread) {
        return (
          <section class="th empty-th">
            <QuietGate project={recordOf(store.projects, gatedThread.projectId)} now={Date.now() + store.clockOffset} what="thread" onProject={openProjectScreen} />
          </section>
        );
      }
      return (
        <section class="th empty-th">
          <div class="sys">{store.loaded ? "This thread is not here anymore." : store.connShown === "offline" ? "Fyr is not reachable. Retrying…" : "Connecting…"}</div>
        </section>
      );
    }
    if (route.kind === "goal") {
      const g = goalById(route.id);
      if (g)
        return (
          <Boundary name="This goal" resetKey={g.id}>
            <GoalPane key={g.id} g={g} threads={store.threads} projects={store.projects} now={now} commands={cmds} onClose={closeThread} />
          </Boundary>
        );
      return (
        <section class="th empty-th">
          <div class="sys">{store.loaded ? "This goal is not here anymore." : store.connShown === "offline" ? "Fyr is not reachable. Retrying…" : "Connecting…"}</div>
        </section>
      );
    }
    if (route.kind === "changes" && store.loaded) {
      return (
        <section class="th bdpane" aria-label="Changes">
          <Boundary name="Changes">
            <header class="bdph">
              <h1>Changes</h1>
            </header>
            <div class="bdpb">
              <ChangesBoard
                threads={store.threads}
                projects={store.projects}
                filter={filterView}
                trains={store.trains}
                onRun={(id, a, args) => void cmds.run(a, [id], args)}
                visit={api.boardVisit ? () => api.boardVisit!() : undefined}
                onOpenThread={(id) => openThread(id)}
              />
            </div>
          </Boundary>
        </section>
      );
    }
    if (route.kind === "round" && store.loaded) {
      return (
        <Boundary name="Your round">
          <RoundPane v={roundView} sec={secThreads} projects={store.projects} hosts={store.hostList} conn={store.connShown} now={now} />
        </Boundary>
      );
    }
    if (store.loaded) {
      return (
        <section class="th">
          <Boundary name="Status">
            <HomeScreen sec={secThreads} needs={moves} projects={store.projects} profiles={byHost} hosts={store.hostList} now={now} loaded={store.loaded} conn={store.connShown} listOn={listOn} onOpen={(id) => openThread(id)} onAllNeeds={() => jump("needs")} onRound={openRound} keys={HOME_KEYS} />
          </Boundary>
        </section>
      );
    }
    return (
      <section class="th empty-th">
        <div class="sys">{store.connShown === "offline" ? "Fyr is not reachable. Retrying…" : "Connecting…"}</div>
      </section>
    );
  };

  return (
    <FrontContext.Provider value={DESKTOP}>
      <AppProviders {...providers}>
        <div class="shell">
          <SystemBanner hosts={store.hostList} stalls={store.stalls} deploy={bannerDeploy(store)} threads={store.threads} conn={store.conn} now={now} onThaw={thawHost} onRestartNow={() => void restartNow()} holdOk={MOCK_OK_HOLD} />
          {ctxMenu}
          <PreviewViewer />
          <CompareViewer />
          <FileViewer />
          <div class={`${route.kind === "thread" || route.kind === "goal" ? "app open" : "app"}${listOn ? "" : " nolist"}`}>
            <Rail
              sec={sec}
              yours={moves.length}
              active={activeSection}
              profiles={byHost}
              conn={store.connShown}
              onHome={railHome}
              homeOn={route.kind === "home"}
              onRetry={railRetry}
              onJump={railJump}
              extra={pwaControls}
              listOn={listOn}
              onToggleList={railToggleList}
              onSettings={railSettings}
              settingsOn={route.kind === "settings"}
              onChanges={railChanges}
              changesOn={route.kind === "changes"}
              changesNeeds={needsCount(store.threads)}
              changesTrain={((t) => (t ? trainMark(t, store.hostList.length > 1) : undefined))(liveTrain(store.trains))}
              update={railUpdate}
            />
            <Boundary name="The inbox">
              <Inbox
                sec={sec}
                yours={moves.length}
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
                onResumeAll={resumeAll}
                onRound={openRound}
                onClick={(id) => (route.kind === "thread" && id === route.id ? openThread(id) : paneTransition(() => openThread(id)))}
                onBackground={closeThread}
                onExpand={(k) => (markListFilter(), setExpanded((x) => ({ ...x, [k]: true })))}
                onNew={() => modalStack.openNew()}
                onBulkSettle={() => void settleGroup()}
                onBulkSnooze={() => openSnooze([...picked])}
                onBulkProject={() => modalStack.openPicker([...picked])}
                onBulkArchive={() => void archive([...picked])}
                onBulkClear={() => setPicked(new Set())}
                filter={filterView}
                openProject={openProjectScreen}
                quietHits={quietHits}
                setup={<SetupInboxCard hosts={fullStore.hostList} projectCount={fullStore.projects.length} onOpen={() => openSettings({ page: "hosts", focus: "overview" })} />}
                onFocusZone={() => setZone("list")}
                // V0.184: desktop only. The phone shows the list full screen with no pane beside it, so it has no edge to drag.
                resizer={<ListResizer win={winW} />}
              />
            </Boundary>
            {renderMainPane()}
          </div>
          {help && (
            <footer class="keys" aria-label="Keys">
              {hints.map(([key, label]) => (
                <span class="kh">
                  <kbd>{key}</kbd>
                  {label}
                </span>
              ))}
              <span class="kh">
                <kbd>?</kbd>close
              </span>
            </footer>
          )}
          {toast && (
            // V0.toast-spot: with a thread open the toast hangs under its header, off the chips and the composer
            <Pop key={toast.at} kind="toast" class={`toast${toast.error ? " err" : ""}`} role="status" place={(el) => placeToast(el, false)} placeKey={toastPlaceKey(route, listOn)}>
              <span class="ell">{toast.text}</span>
              {toast.undo && cmds.canUndo() && (
                <Button size="sm" class="btn sm" kbd={mod("Z")} onClick={() => void cmds.doUndo()}>
                  Undo
                </Button>
              )}
            </Pop>
          )}
          {modalStack.modals.map((entry, idx) => renderDesktopModal(entry, idx === modalStack.modals.length - 1))}
        </div>
      </AppProviders>
    </FrontContext.Provider>
  );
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
function AppProviders(p: AppProvidersProps) {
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

function tgtThread(s: View, zone: Zone, route: AppRoute, sel: string | null): Thread | undefined {
  const id = zone === "thread" && route.kind === "thread" ? route.id : sel;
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
