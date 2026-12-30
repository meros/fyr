// The desktop front: the rail, the inbox, the main pane (a thread, a goal, Changes, Settings, the round or the status
// screen), the key hints, the toast and the desktop's dialogs. It reads the slices both fronts share from
// shell-context.tsx and the rest (the route, the zone, the key hints' state) from the shell.

import type { ComponentChildren } from "preact";
import { useMemo } from "preact/hooks";
import { type Zone } from "./app-util.tsx";
import { useLatest } from "./latest.ts";
import type { Shell } from "./app-shell.tsx";
import { desktopModal } from "./app-modals.tsx";
import { useCommands, useInbox, useOpen, useView } from "./shell-context.tsx";
import { GoalPane } from "../features/goals/goal-ui.tsx";
import type { Thread } from "../state/types/thread.ts";
import { MOCK_OK_HOLD } from "../api/index.ts";
import { sectionOf, type SectionKey } from "../features/inbox/inbox-order.ts";
import { bannerDeploy, stillLoading, type View } from "../state/store.ts";
import { setAtEnd } from "../state/seen.ts";
import { keyHints } from "./keys.ts";
import { SetupInboxCard } from "../features/hosts/setup-ui.tsx";
import { ChangesBoard } from "../features/changes/board-ui.tsx";
import { Inbox, Rail } from "../features/inbox/inbox.tsx";
import { useInboxHead } from "../features/inbox/inbox-head.ts";
import { ThreadPane } from "../features/thread/thread.tsx";
import { quotaPeers } from "../features/thread/handover.ts";
import { ListResizer } from "../features/inbox/list-resize-ui.tsx";
import { PreviewViewer } from "../features/thread/preview-ui.tsx";
import { CompareViewer } from "../features/thread/compare-ui.tsx";
import { FileViewer } from "../features/thread/file-view-ui.tsx";
import { snoozeKeyCount } from "../features/snooze-quiet/snooze.ts";
import { recordOf } from "../features/projects/projects.ts";
import { DeployMark } from "../features/hosts/deploy-ui.tsx";
import { LockMark } from "../features/hosts/lock-mark-ui.tsx";
import { Pop } from "../ui/motion-ui.tsx";
import { placeToast, toastPlaceKey } from "./toast-spot.ts";
import { Boundary } from "./boundary.tsx";
import { HomeScreen } from "../features/inbox/home-ui.tsx";
import { RoundPane } from "../features/round/round-ui.tsx";
import { Button } from "../ui/index.ts";
import { QuietGate } from "../features/snooze-quiet/quiet-ui.tsx";
import { paneTransition } from "./pane-transition.ts";
import { mod } from "./modkey.ts";
import type { AppRoute } from "./route.ts";
import { CloseIcon } from "../ui/Glyphs.tsx";

/** V0.status-home: the keys the status screen names at its foot. */
const HOME_KEYS: [string, string][] = [
  ["j/k", "pick"],
  ["Enter", "open"],
  ["a", "start round"],
  ["c", "new thread"],
  ["?", "keys"],
];

/** The desktop; `banner` is the system banner the app builds for both fronts. */
export function DesktopApp({ s, banner }: { s: Shell; banner: ComponentChildren }) {
  const { store, now, profiles: byHost, filters: filterView } = useView();
  const { commands: cmds, restartNow } = useCommands();
  const {
    inbox: { sec, threads: secThreads, moves, rows, guest, search },
    list: { sectionOpen, toggleSection, expanded, onExpand, unfolded, onFold, picked, setPicked },
    round: { view: roundView, start: openRound },
  } = useInbox();
  const { thread: opened, gated: gatedThread, arrival: arrivedHere, setArrival, card, onCard } = useOpen();
  const { api, route, sel, zone, setZone, modalStack, setTracker, help, searchRef, inText, toast, earlier, loadEarlier, decision, answers, openThread, goHome, closeThread, openBoard, openSettings, settle, settleGroup, resumeAll, settleAll, archive, openSnooze, snoozeList, snoozeUntilWait, runDeskAction, ctxMenu, submitAsk, thenRound, answerField, winW, listOn, toggleList, jump, send, openProjectScreen, fullStore, pwaControls, settingsFor, selRow, goalById, viewThread } = s;

  const head = useInboxHead();
  // Stabilize Rail callbacks so memo(Rail) skips re-renders on conversation streaming / typing / focus changes.
  const railHome = useLatest(() => goHome());
  const railJump = useLatest(jump);
  const railToggleList = useLatest(toggleList);
  const railSettings = useLatest(() => openSettings());
  const railChanges = useLatest(openBoard);
  const railRetryFn = useLatest(() => api.reconnect?.());
  const railRetry = api.reconnect ? railRetryFn : undefined;
  const deploy = bannerDeploy(store);
  const railRestart = useLatest(restartNow);
  const railUpdate = useMemo(
    () => (
      <>
        <LockMark on={store.readOnly} lock={store.lock} skew={store.clockOffset} />
        <DeployMark p={deploy} threads={store.threads} conn={store.conn} holdOk={MOCK_OK_HOLD} onRestartNow={railRestart} />
      </>
    ),
    [deploy, store.threads, store.conn, store.readOnly, store.lock, store.clockOffset, railRestart],
  );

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
              onHandover={(all) => modalStack.openHandover(route.id, all ? "all" : "away")}
              onAgent={() => modalStack.openHandover(route.id)}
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
          <div class="sys">{store.loaded && stillLoading(store) ? "Loading the thread…" : store.loaded ? "This thread is not here anymore." : store.connShown === "offline" ? "Fyr is not reachable. Retrying…" : "Connecting…"}</div>
        </section>
      );
    }
    if (route.kind === "goal") {
      const g = goalById(route.id);
      if (g)
        return (
          <Boundary name="This workspace" resetKey={g.id}>
            <GoalPane key={g.id} g={g} threads={store.threads} projects={store.projects} now={now} commands={cmds} onClose={closeThread} />
          </Boundary>
        );
      return (
        <section class="th empty-th">
          <div class="sys">{store.loaded ? "This workspace is not here anymore." : store.connShown === "offline" ? "Fyr is not reachable. Retrying…" : "Connecting…"}</div>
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
                goals={store.goals}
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
            <HomeScreen sec={secThreads} needs={moves} projects={store.projects} profiles={byHost} hosts={store.hostList} now={now} loaded={store.loaded} conn={store.connShown} listOn={listOn} onOpen={(id) => openThread(id)} onAllNeeds={() => jump("needs")} onRound={openRound} onOpenPlaybook={(id) => openProjectScreen(id, "playbook")} keys={HOME_KEYS} />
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
    <div class="shell">
      {banner}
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
          conn={head.conn}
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
          changesNeeds={head.changesNeeds}
          changesTrain={head.train}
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
            unfolded={unfolded}
            onFold={onFold}
            query={search.query}
            searchRef={searchRef}
            searchable={search.list}
            onQuery={search.setQuery}
            onToggle={toggleSection}
            onSettleAll={settleAll}
            onResumeAll={resumeAll}
            onRound={openRound}
            onClick={(id) => (route.kind === "thread" && id === route.id ? openThread(id) : paneTransition(() => openThread(id)))}
            onBackground={closeThread}
            onExpand={onExpand}
            onNew={() => modalStack.openNew()}
            onBulkSettle={() => void settleGroup()}
            onBulkSnooze={() => openSnooze([...picked])}
            onBulkProject={() => modalStack.openPicker([...picked])}
            onBulkArchive={() => void archive([...picked])}
            onBulkClear={() => setPicked(new Set())}
            filter={filterView}
            openProject={openProjectScreen}
            quietHits={search.quietHits}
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
      {modalStack.modals.map((entry, idx) => desktopModal(s, entry, idx === modalStack.modals.length - 1))}
    </div>
  );
}

function tgtThread(s: View, zone: Zone, route: AppRoute, sel: string | null): Thread | undefined {
  const id = zone === "thread" && route.kind === "thread" ? route.id : sel;
  return id ? s.threads[id] : undefined;
}
