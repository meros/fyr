// The phone layout (760 px or less), from design/mobile (README and mobile.html).
// Screens: Inbox, Thread, New, Search; sheets slide up over a screen and are history entries.
// Desktop components are reused where the README says they carry over (the thread tab body, AgentsStrip,
// image paste); thread commands, undo and toasts are the desktop's too (#41);
// everything else here uses its own m- classes so the desktop CSS never applies.

import { storedGet, storedSet } from "../state/prefs.ts";
import type { ComponentChildren } from "preact";
import type { PageRef } from "../settings/settings-nav.ts";
import { MSheets } from "./phone-sheets.tsx";
import { MNew } from "./phone-new.tsx";
import { MAsk, MAllow } from "./phone-cards.tsx";
import { I } from "./phone-icons.tsx";
import { Pop, SlideMark, reducedMotion } from "../ui/motion-ui.tsx";
import { placeToast } from "../app/toast-spot.ts";
import { useApi } from "../api/api-context.ts";
import { useEffect, useRef, useState } from "preact/hooks";
import type { Thread } from "../state/types/thread.ts";
import { Boundary } from "../app/boundary.tsx";
import { LoadStrip, useLoad } from "../features/hosts/load-ui.tsx";
import { HomeScreen } from "../features/inbox/home-ui.tsx";
import { RoundScreen, RoundTools } from "../features/round/round-ui.tsx";
import { LeadChip } from "../features/goals/lead-ui.tsx";
import { useGoals } from "../app/app-goals.tsx";
import { GoalBody, GoalMenu, goalKicker } from "../features/goals/goal-ui.tsx";
import { stripHosts, stripNews } from "../features/hosts/host-load.ts";
import { resumeHeld } from "../features/snooze-quiet/hold.ts";
import { SECTIONS, matchesQuery, selectAllIds, sweptUnread, type SectionKey } from "../features/inbox/inbox-order.ts";
import { bannerDeploy, stillLoading } from "../state/store.ts";
import { undoVerb } from "../state/undo.ts";
import { DeployMark } from "../features/hosts/deploy-ui.tsx";
import { LockMark } from "../features/hosts/lock-mark-ui.tsx";
import { MHeader } from "./phone-header.tsx";
import { useCommands, useInbox, useNav, useOpen, useView } from "../app/shell-context.tsx";
import { MOCK_OK_HOLD } from "../api/contract.ts";
import { BrandMark } from "../ui/icons.tsx";
import { StateChip } from "../features/thread/state-chip.tsx";
import { ThreadHeavyChip, ThreadMeters } from "../features/thread/thread-load-ui.tsx";
import { ThreadTabBody } from "../features/thread/thread.tsx";
import { ThreadNoticeSlot } from "../features/thread/thread-notice-ui.tsx";
import { AiSearchPanel, useAiSearch } from "../features/inbox/ai-search-ui.tsx";
import { AttentionChip, PHONE_CHIPS } from "../features/thread/thread-chips.tsx";
import { DeskDetails } from "../features/thread/thread-details.tsx";
import { MergedElsewhereCard, useMergedElsewhere } from "../features/changes/merged-elsewhere-ui.tsx";
import { ChangesBoard } from "../features/changes/board-ui.tsx";
import { tabLabel, defaultTab, showsDecision } from "../features/thread/view.ts";
import { DockRun, showCard } from "../features/thread/runcard-ui.tsx";
import { waitingRuns } from "../features/thread/runcard.ts";
import { quotaPeers } from "../features/thread/handover.ts";
import { StartedBy } from "../features/projects/project-ui.tsx";
import { recordOf } from "../features/projects/projects.ts";
import { ruleOffer, RULE_SUGGEST_ACTION } from "../features/thread/approval.ts";
import { activeSection, stripCount } from "../app/mobile.ts";
import { showsBottomBar } from "../app/nav.ts";
import { SetupInboxCard } from "../features/hosts/setup-ui.tsx";
import { useSettingsEntry } from "../settings/settings-entry.tsx";
import { FilterEmpty, ScopeFilterBar } from "../features/inbox/scope-filter-ui.tsx";
import { InboxSections } from "../features/inbox/inbox-sections.tsx";
import { SectionLens } from "../features/inbox/lens-ui.tsx";
import { PwaControls } from "../pwa/pwa-ui.tsx";
import { arrive } from "../features/inbox/arrived.ts";
import { offlineLine } from "../features/hosts/hosts.ts";
import { Badge, Button } from "../ui/index.ts";
import { QuietGate } from "../features/snooze-quiet/quiet-ui.tsx";
import { ActivityBar } from "../features/thread/activity-bar-ui.tsx";
import { PhoneComposer, sendFrom } from "../features/thread/composer.tsx";
import { writingIn } from "../state/drafts.ts";
import { MRow, mrowProps, type RowLive } from "./phone-row.tsx";
import { useThreadView } from "../features/thread/thread-view.ts";
import { useInboxHead } from "../features/inbox/inbox-head.ts";
import { useLive } from "../app/latest.ts";
import { useOpenedWithView } from "../features/thread/view-ui.tsx";


/** What the app shell builds for the phone beside the slices it reads from shell-context.tsx. */
export interface PhoneSlots {
  /** V0.119: a Settings screen (the app builds it with its Api): the nav (null) or a page, under this header */
  settings?(at: PageRef | null, header: (title: ComponentChildren, end?: ComponentChildren) => ComponentChildren): ComponentChildren;
  /** V0.42: the folder picker sheet, over everything */
  overlay?: ComponentChildren;
  /** V0.118: the update status, the first line of the screen below the safe area, in the layout (never over a control) */
  status?: ComponentChildren;
}

const STORAGE_IOS = "fyr.iosRowDismissed";


// ---- shell ----

export function PhoneApp(p: PhoneSlots) {
  const { store, profiles, now, filters } = useView();
  const nav = useNav();
  const { commands } = useCommands();
  const { inbox, list, round } = useInbox();
  const open = useOpen();
  const s = nav.at.screen;
  const sheetThread = nav.at.sheet?.ids?.length === 1 ? store.threads[nav.at.sheet.ids[0]] : undefined;
  const bottomBar = showsBottomBar(nav.at, list.selecting);
  const api = useApi(); // V0.98 (3): the board visit
  const openedWithView = useOpenedWithView(s.name === "thread" ? open.thread : null); // V0.no-interrupt-rest (1)
  return (
    <div class={`m-app ui-touch${bottomBar ? " has-bar" : ""}`}>
      {p.status}
      {s.name === "inbox" && (
        <Boundary name="The inbox">
          <MInbox />
        </Boundary>
      )}
      {s.name === "search" && (
        <Boundary name="Search">
          <MSearch />
        </Boundary>
      )}
      {s.name === "thread" && (
        <Boundary name="This thread" resetKey={s.id}>
          {open.thread ? (
            <MThread t={open.thread} tab={defaultTab(open.thread, s.tab, openedWithView)} pr={s.pr} />
          ) : open.gated ? (
            <div class="m-screen">
              <MHeader onBack={nav.back} title="Quiet hours" />
              <QuietGate project={recordOf(store.projects, open.gated.projectId)} now={now} what="thread" onProject={inbox.openProject} />
            </div>
          ) : (
            <div class="m-screen">
              <MHeader onBack={nav.back} title="Thread" />
              <div class="m-empty">{store.loaded && !stillLoading(store) ? "This thread is not here anymore." : "Loading…"}</div>
            </div>
          )}
        </Boundary>
      )}
      {s.name === "goal" && (
        <Boundary name="This workspace" resetKey={s.id}>
          <MGoal key={s.id} id={s.id} />
        </Boundary>
      )}
      {s.name === "new" && (
        <Boundary name="New thread">
          <MNew goalId={s.goalId} asLead={s.asLead} />
        </Boundary>
      )}
      {s.name === "changes" && (
        <div class="m-screen m-changes">
          <MHeader onBack={nav.back} title="Changes" />
          <Boundary name="Changes">
            <div class="m-nbody">
              <ChangesBoard threads={store.threads} projects={store.projects} goals={store.goals} filter={filters} trains={store.trains} visit={api.boardVisit ? () => api.boardVisit!() : undefined} onRun={(id, a, args) => void commands.run(a, [id], args)} onOpenThread={(id) => nav.go({ screen: { name: "thread", id }, sheet: null })} />
            </div>
          </Boundary>
        </div>
      )}
      {s.name === "status" && (
        // V0.status-home: the status screen, the same component the desktop shows with no thread open.
        <div class="m-screen m-statusp">
          <MHeader onBack={nav.back} title="Status" />
          <Boundary name="Status">
            <div class="m-nbody">
              <HomeScreen sec={inbox.threads} needs={inbox.moves} projects={store.projects} profiles={profiles} hosts={store.hostList} now={now} loaded={store.loaded} conn={store.connShown} onOpen={(id) => nav.go({ screen: { name: "thread", id }, sheet: null })} onAllNeeds={nav.back} onRound={round.start} onOpenPlaybook={(id) => nav.go({ screen: { name: "settings", page: "projects", sub: id, focus: "playbook" }, sheet: null })} />
            </div>
          </Boundary>
        </div>
      )}
      {s.name === "round" && (
        // V0.round: Your move one card at a time, the same component as the desktop's pane.
        <div class="m-screen m-round">
          <MHeader onBack={nav.back} title="Your round" right={<RoundTools v={round.view} />} />
          <Boundary name="Your round">
            <RoundScreen v={round.view} sec={inbox.threads} projects={store.projects} hosts={store.hostList} conn={store.connShown} now={now} />
          </Boundary>
        </div>
      )}
      {s.name === "settings" && (
        <Boundary name="Settings">
          <div class="m-screen m-settings" data-fyr-busy="">{p.settings?.(s.page ? { page: s.page, ...(s.sub ? { sub: s.sub } : {}), ...(s.host ? { host: s.host } : {}), ...(s.focus ? { focus: s.focus } : {}) } : null, (title, end) => <MHeader onBack={nav.back} title={title} right={end} />)}</div>
        </Boundary>
      )}
      {bottomBar && <MBottomBar />}
      <MToast bottomBar={bottomBar} />
      {nav.at.sheet && <MSheets sheet={nav.at.sheet} t={sheetThread} />}
      {p.overlay}
    </div>
  );
}

/** V0.goals-client, V0.workspace-ux, V0.workspace-stacks-ui: a workspace's 3-tab page, the same component as desktop under the phone header. */
function MGoal(p: { id: string }) {
  const { store, now } = useView();
  const nav = useNav();
  const { commands } = useCommands();
  const [renaming, setRenaming] = useState(false);
  const [addingPoint, setAddingPoint] = useState(false);
  const [savingStack, setSavingStack] = useState(false);
  const g = useGoals().goals.find((x) => x.id === p.id);
  return (
    <div class="m-screen m-goal">
      <MHeader
        onBack={nav.back}
        title={g ? goalKicker(g, store.threads, store.projects, store.hostList) : "Workspace"}
        right={g && <GoalMenu g={g} onRename={() => setRenaming(true)} onAddPoint={() => setAddingPoint(true)} onSaveStack={() => setSavingStack(true)} />}
      />
      {g ? (
        <GoalBody
          g={g}
          threads={store.threads}
          projects={store.projects}
          now={now}
          commands={commands}
          renaming={renaming}
          onRenamed={() => setRenaming(false)}
          addingPoint={addingPoint}
          onDoneAddingPoint={() => setAddingPoint(false)}
          savingStack={savingStack}
          onOpenSaveStack={() => setSavingStack(true)}
          onDoneSavingStack={() => setSavingStack(false)}
        />
      ) : (
        <div class="m-empty">{store.loaded ? "This workspace is not here anymore." : "Loading…"}</div>
      )}
    </div>
  );
}

function MToast(p: { bottomBar: boolean }) {
  const { store } = useView();
  const nav = useNav();
  const { commands } = useCommands();
  const { toast, undo } = commands;
  if (!toast) return null;
  let text = toast.text;
  if (toast.undo && undo && undo.threadIds.length === 1) {
    const verb = undoVerb(undo.kind);
    const title = store.threads[undo.threadIds[0]]?.title;
    if (title) text = `${verb} “${title}”`;
  }
  return (
    // V0.toast-spot: on a thread screen the toast hangs under the header, as on the desktop, off the chips and composer
    <Pop key={`${toast.at}:${toast.text}`} kind="toast" class={`m-toast${toast.error ? " err" : ""}${p.bottomBar ? " over-bar" : ""}`} role="status" place={(el) => placeToast(el, true)} placeKey={nav.at.screen.name === "thread" ? nav.at.screen.id : nav.at.screen.name}>
      <span class="ell">{text}</span>
      {toast.undo && commands.canUndo() && (
        <button class="tb" onClick={() => void commands.doUndo()}>
          {I.undo}
          Undo
        </button>
      )}
    </Pop>
  );
}

function MBottomBar() {
  const nav = useNav();
  const { inbox } = useInbox();
  const n = inbox.moves.length;
  const s = nav.at.screen.name;
  return (
    <nav class="m-bn" aria-label="Main">
      <button class={`m-bi${s === "inbox" ? " on" : ""}`} onClick={() => (s === "inbox" ? document.querySelector(".m-list")?.scrollTo({ top: 0, behavior: reducedMotion() ? "auto" : "smooth" }) : nav.replace({ screen: { name: "inbox" }, sheet: null }))}>
        {I.inbox}
        {n > 0 && <i class="m-bdg">{stripCount(n)}</i>}
        Inbox
      </button>
      <button class="m-bnew" onClick={() => nav.go({ screen: { name: "new" }, sheet: null })}>
        {I.plus}
        New
      </button>
      <button class={`m-bi${s === "search" ? " on" : ""}`} onClick={() => s !== "search" && nav.go({ screen: { name: "search" }, sheet: null })}>
        {I.search}
        Search
      </button>
    </nav>
  );
}

// ---- inbox ----

function MInbox() {
  const { store, now, allProjects, allHosts, filters, device, onRetry } = useView();
  const nav = useNav();
  const { commands, actions, restartNow } = useCommands();
  const { inbox, list, round } = useInbox();
  const api = useApi();
  const live = useLive<RowLive>({ nav, list, commands, actions });
  const listRef = useRef<HTMLDivElement>(null);
  const [active, setActive] = useState<SectionKey | null>("needs");
  const [iosDismissed, setIosDismissed] = useState(() => storedGet(STORAGE_IOS) === "1");
  const showIos = device.ios && !device.standalone && !iosDismissed;

  const scrollRaf = useRef<number | null>(null);
  const onScroll = () => {
    if (scrollRaf.current !== null) return;
    scrollRaf.current = requestAnimationFrame(() => {
      scrollRaf.current = null;
      const el = listRef.current;
      if (!el) return;
      const base = el.offsetTop;
      const tops: { key: SectionKey; top: number }[] = [];
      for (let i = 0; i < SECTIONS.length; i++) {
        const s = SECTIONS[i];
        const h = document.getElementById(`m-sec-${s.key}`);
        if (h) tops.push({ key: s.key, top: h.offsetTop - base });
      }
      const next = activeSection(tops, el.scrollTop);
      setActive((cur) => (cur === next ? cur : next));
    });
  };
  useEffect(
    () => () => {
      if (scrollRaf.current !== null) cancelAnimationFrame(scrollRaf.current);
    },
    [],
  );

  const jump = (k: SectionKey) => {
    list.nameSection(k);
    requestAnimationFrame(() => {
      const el = listRef.current;
      const h = document.getElementById(`m-sec-${k}`);
      if (el && h) el.scrollTo({ top: h.offsetTop - el.offsetTop, behavior: reducedMotion() ? "auto" : "smooth" });
      setActive(k);
    });
  };

  const all = SECTIONS.flatMap((s) => inbox.sec[s.key]);
  // V0.189: Select all is a sweep, so it leaves unread rows out and the settle says how many.
  const [swept, setSwept] = useState(false);
  useEffect(() => {
    if (!list.selecting) setSwept(false);
  }, [list.selecting]);
  const unreadLeft = swept ? sweptUnread(all, list.picked) : 0;
  const strip = stripHosts(useLoad(), store.hostList);
  const loadShown = stripNews(strip);
  const head = useInboxHead();
  // Decision 0049 (Pillar 2.3): the phone has no rail, so the rail's Changes count and the Settings count are one
  // badge on More, and the train's spinner sits on it too.
  const settingsNeeds = useSettingsEntry().count;
  const moreNeeds = head.changesNeeds + settingsNeeds;
  const moreLabel = [moreNeeds ? `More, ${moreNeeds} need you` : "More", head.train ?? ""].filter(Boolean).join(". ");

  return (
    <div class="m-screen">
      {list.selecting ? (
        <div class="m-ih sel">
          <button class="b44" onClick={() => (list.setSelecting(false), list.setPicked(new Set()))} aria-label="Cancel selection">
            {I.close}
          </button>
          <span class="m-nt">{list.picked.size} selected</span>
          <span class="sp" />
          <button class="m-tbtn" onClick={() => (list.setPicked(new Set(selectAllIds(all))), setSwept(true))}>
            Select all
          </button>
        </div>
      ) : (
        <div class="m-ih">
          {/* V0.103, V0.113: the rail's logo (V0.93) alone, as on the desktop rail; its alt is the name. */}
          {/* V0.status-home: the logo opens the Status screen. */}
          <button class="m-brand b44" onClick={() => nav.go({ screen: { name: "status" }, sheet: null })} aria-label="Status">
            <BrandMark size={28} lit={head.lit} />
          </button>
          {/* V0.166: with several hosts the load strip names each one, so the connection keeps only its dot (the name on
              hover and for the screen reader): a 360 px header has no room for both. */}
          {/* Decision 0031 2.6: the connection in the same words as the desktop rail's foot, through every front. */}
          {/* V0.calm-chrome: normal is not news. The phone's 360 px header shows the connection only while it is not live
              and the load strip only while a host is offline or its load changes an outcome (stripNews); the More sheet's
              Host load row opens the same sheet meanwhile. The desktop rail keeps both: they sit in its own slot and take
              no room from anything else. Either one appearing by itself only shifts the header's own items; it never
              takes the focus or moves the field the owner types in. */}
          {head.conn !== "live" && (
            <span class={`m-conn ${head.conn}${loadShown && strip.length > 1 ? " dot" : ""}`} title={head.connWords}>
              <i />
              <span class="ell">{head.connLabel}</span>
            </span>
          )}
          {/* V0.update-off-top: the phone has no rail, so the rail's update mark (above its connection foot) sits beside the
              connection here; a press opens a sheet with the sentence (no hover on a phone). */}
          <LockMark on={store.readOnly} lock={store.lock} skew={store.clockOffset} />
          <DeployMark p={bannerDeploy(store)} threads={store.threads} conn={store.conn} holdOk={MOCK_OK_HOLD} onRestartNow={restartNow} />
          <span class="sp" />
          {/* V0.166: each host's load and heavy jobs, as on the desktop rail; a tap opens the details */}
          {loadShown && <LoadStrip hosts={strip} onOpen={() => nav.go({ ...nav.at, sheet: { kind: "load" } })} />}
          <PwaControls
            push={device.push}
            pushReason={device.pushReason}
            showUnsupported={false}
            canInstall={device.canInstall}
            onBell={() => nav.go({ screen: { name: "settings", page: "device" }, sheet: null })}
            onInstall={device.onInstall}
          />
          {/* V0.train-home, Decision 0049 (Pillar 2.3): the phone has no rail, so the rail's Changes + Settings attention
              counts and merge-train spinner surface on More. */}
          <button class="b44 mmore" onClick={() => nav.go({ ...nav.at, sheet: { kind: "menu" } })} aria-label={moreLabel}>
            {I.more}
            {head.train && <span class="dbn-spin rtrain" aria-hidden="true" />}
            {moreNeeds > 0 && (
              <Badge tone="neutral" class="m-mbdg">
                {stripCount(moreNeeds)}
              </Badge>
            )}
          </button>
        </div>
      )}
      {!list.selecting && (
        // V0.lens-quiet, Decision 0049 (Pillar 2.3): shared ScopeFilterBar (SectionLens + ProjectFilter + Host toggles).
        <ScopeFilterBar
          filter={filters}
          now={now}
          rowClass="m-lens"
          openProject={inbox.openProject}
          leading={<SectionLens sec={inbox.sec} yours={inbox.moves.length} active={active} fmt={stripCount} onJump={jump} />}
        />
      )}
      {head.conn === "offline" && (
        <div class="m-cstrip" role="status">
          <span class="ell">Reconnecting…</span>
          {/* V0.stream-liveness: the desktop rail's foot is the same button while offline */}
          {onRetry && (
            <button class="m-tbtn" onClick={onRetry}>
              Retry now
            </button>
          )}
        </div>
      )}
      {showIos && !list.selecting && (
        <div class="m-iosrow">
          <span class="ell">Add Fyr to the Home Screen to get notifications.</span>
          <button class="m-tbtn" onClick={() => nav.go({ screen: { name: "settings", page: "device" }, sheet: null })}>
            How
          </button>
          <button class="b44" aria-label="Dismiss" onClick={() => (storedSet(STORAGE_IOS, "1"), setIosDismissed(true))}>
            {I.close}
          </button>
        </div>
      )}
      <div class="m-list" ref={listRef} onScroll={onScroll}>
        {!list.selecting && (
          <SetupInboxCard
            hosts={allHosts ?? store.hostList}
            projectCount={allProjects.length}
            onOpen={() => nav.go({ screen: { name: "settings", page: "hosts", focus: "overview" }, sheet: null })}
          />
        )}
        {!list.selecting && <FilterEmpty f={filters} cls="m-fempty" />}
        <InboxSections
          sec={inbox.sec}
          yours={inbox.moves.length}
          rows={inbox.rows}
          guest={inbox.guest}
          now={now}
          open={list.sectionOpen}
          expanded={list.expanded}
          unfolded={list.unfolded}
          onFold={list.onFold}
          selecting={list.selecting}
          onToggle={list.toggleSection}
          onExpand={list.onExpand}
          onSettleAll={(ids, sweep) => actions.settle(ids, true, undefined, sweep)}
          onResumeAll={(ids) => resumeHeld(commands, ids)}
          onRound={round.start}
          onOpenThread={(id) => nav.go({ screen: { name: "thread", id }, sheet: null })}
          renderRow={(t, { density, queue: a, lead, ws, leads, line }) =>
            a ? (
              <div key={t.id} ref={a.attrs.ref} class={a.attrs.class || undefined} data-id={t.id}>
                <MRow t={t} {...mrowProps({ now, list, inbox }, live, t, api)} density="compact" lead={a.lead} />
              </div>
            ) : (
              <MRow key={t.id} t={t} {...mrowProps({ now, list, inbox }, live, t, api)} density={density} lead={lead} ws={ws} leads={leads} line={line} />
            )
          }
        />
      </div>
      {list.selecting && (
        <div class="m-selbar">
          <Button variant="primary" class="m-bt p" disabled={!list.picked.size && !unreadLeft} onClick={() => (actions.settle([...list.picked], true, unreadLeft), list.setSelecting(false), list.setPicked(new Set()))}>
            Settle {list.picked.size || ""}
          </Button>
          <Button class="m-bt" disabled={!list.picked.size} onClick={() => nav.go({ ...nav.at, sheet: { kind: "snooze", ids: [...list.picked] } })}>
            Snooze…
          </Button>
          <button type="button" class="b44" disabled={!list.picked.size} aria-label="More actions" onClick={() => nav.go({ ...nav.at, sheet: { kind: "actions", ids: [...list.picked] } })}>
            {I.more}
          </button>
        </div>
      )}
    </div>
  );
}


function MSearch() {
  const { now } = useView();
  const nav = useNav();
  const { commands, actions } = useCommands();
  const { inbox, list } = useInbox();
  const api = useApi();
  const live = useLive<RowLive>({ nav, list, commands, actions });
  // The query is the app's (the desktop's search box), so the list and quietHits are computed once, in app-state.tsx.
  // The phone has no box on the inbox: the query lives while this screen does and is cleared when it goes, so the
  // inbox it goes back to is not filtered.
  const { query: q, setQuery: setQ, list: all, quietHits } = inbox.search;
  const ref = useRef<HTMLInputElement>(null);
  /* eslint-disable react-hooks/exhaustive-deps -- focuses the field when the search opens and clears the query when it closes, once each; setQ is the search's setter, passed down */
  useEffect(() => {
    ref.current?.focus();
    return () => setQ("");
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */
  const needle = q.trim().toLowerCase();
  // V0.workspace-section: the workspaces whose words match, then the threads whose own do, each with its workspace's name.
  const goalOf = useGoals().of;
  const hits = !needle ? [] : [...inbox.sec.workspaces, ...all.filter((t) => matchesQuery(t, needle))].slice(0, 200);
  const wsOf = (t: Thread) => (goalOf.get(t.id)?.finishedAt === undefined ? goalOf.get(t.id)?.title : undefined);
  const ai = useAiSearch(q, all);
  return (
    <div class="m-screen">
      <div class="m-ih m-sh">
        <form
          class="ui-search m-sfield"
          role="search"
          onSubmit={(e) => {
            e.preventDefault();
            ref.current?.blur(); // the keyboard's Search key: the answer needs the room the keyboard takes
            ai.run();
          }}
        >
          {I.search}
          <input ref={ref} type="search" enterKeyHint="search" value={q} placeholder="Search threads" aria-label="Search threads" onInput={(e) => setQ((e.target as HTMLInputElement).value)} />
          {q && (
            <button
              type="button"
              class="m-sclear"
              aria-label="Clear the search"
              onClick={() => {
                setQ("");
                ref.current?.focus();
              }}
            >
              {I.close}
            </button>
          )}
        </form>
      </div>
      <div class="m-list">
        {quietHits > 0 && <QuietGate now={now} what="search" />}
        <AiSearchPanel ai={ai} onOpen={(id) => nav.go({ screen: { name: "thread", id }, sheet: null })} />
        {needle && hits.length === 0 && !quietHits && <div class="m-empty">No title or project has “{q.trim()}”.</div>}
        {!needle && <div class="m-empty">Find a thread by its title, project or PR number, or describe it and ask AI.</div>}
        {hits.map((t) => (
          <MRow key={t.id} t={t} {...mrowProps({ now, list, inbox }, live, t, api)} density="compact" ws={wsOf(t)} leads={!!wsOf(t) && goalOf.get(t.id)?.lead === t.id} />
        ))}
      </div>
    </div>
  );
}

// ---- thread ----

function MThread(p: { t: Thread; tab: string; pr?: string }) {
  const { store, profiles, now } = useView();
  const nav = useNav();
  const { commands, actions } = useCommands();
  const { inbox } = useInbox();
  const open = useOpen();
  const t = p.t;
  const setTab = (tab: string) => nav.replace({ screen: { name: "thread", id: t.id, tab }, sheet: null });
  const { decision, dock, tabs, prs: allPrs, activePr, selectPr, openPr } = useThreadView(t, setTab, p.pr);
  const { gone, close } = useMergedElsewhere(t, decision);
  const activeDockId = decision?.id ?? gone?.id ?? (dock && showsDecision(p.tab) ? `run:${dock.o.id}` : "");
  // V0.no-interrupt (2): a question, approval or docked Run card that arrives while the owner writes a message comes
  // folded, and the composer stays under it with the focus and the keyboard; one there when the thread opens comes open.
  // Decided in the render the card arrives in, so the field is never unmounted under the owner's fingers.
  const key = `${t.id}/${activeDockId}`;
  const [fold, setFold] = useState(() => ({ key, collapsed: false, held: false }));
  let cur = fold;
  if (fold.key !== key) {
    const held = !!activeDockId && fold.key.startsWith(`${t.id}/`) && writingIn(t.id);
    cur = { key, collapsed: held, held };
    setFold(cur);
  }
  const collapsed = cur.collapsed;
  const setCollapsed = (v: boolean) => setFold({ ...cur, collapsed: v });
  const cardOpen = !!activeDockId && !collapsed;
  const [nextOffer, setNextOffer] = useState<Thread | null>(null);
  useEffect(() => {
    if (!nextOffer) return;
    const id = setTimeout(() => setNextOffer(null), 5000);
    return () => clearTimeout(id);
  }, [nextOffer]);

  const afterAnswer = (ok: boolean) => {
    if (!ok || open.fromRound()) return;
    const next = inbox.threads.needs.find((x) => x.id !== t.id);
    if (next) setNextOffer(next);
  };

  return (
    <div class={`m-screen m-thread${cardOpen ? " carding" : ""}`}>
      <div class="m-tth">
        <div class="m-tr1">
          <button class="b44" onClick={nav.back} aria-label={open.fromRound() ? "Back to your round" : "Back to the inbox"}>
            {I.back}
          </button>
          <div class="m-ttw">
            <div class="m-tt">{t.title || "Untitled"}</div>
            {t.parent && (
              <div class="m-from">
                <StartedBy parentId={t.parent} />
              </div>
            )}
          </div>
          {/* V0.thread-load-header: the desktop header's meters, without their labels and with shorter sparklines (the
              title needs the 390 px row); a tap opens the processes as a sheet */}
          <ThreadMeters t={t} />
          <button class="b44" onClick={() => nav.go({ ...nav.at, sheet: { kind: "thread-menu", ids: [t.id] } })} aria-label="Thread actions">
            {I.more}
          </button>
        </div>
        <div class="m-chips">
          {/* V0.quiet-header: the desktop header's row: the state, at most one chip that needs the owner, and the quiet
              details line that opens Details. The same components; the host offline is the line under the row here. */}
          <StateChip t={t} />
          <LeadChip t={t} />
          <AttentionChip t={t} look={PHONE_CHIPS} activePr={p.tab === "pr" ? activePr?.url : undefined} onOpenPr={openPr} onChanges={() => setTab("changes")} />
          {/* V0.heavy-queue: the desktop header's heavy-job chip. On the chip row, not beside the meters: the title needs the
              390 px first row. A tap opens its own sheet (Run now, Cancel) */}
          <ThreadHeavyChip t={t} />
          <DeskDetails
            t={t}
            profiles={profiles}
            projects={store.projects}
            multiHost={(store.hostList?.length ?? 0) > 1}
            events={open.events}
            now={now}
            run={(a, args) => void commands.run(a, [t.id], args)}
            onProject={() => nav.go({ ...nav.at, sheet: { kind: "project", ids: [t.id] } })}
            onAgent={() => nav.go({ ...nav.at, sheet: { kind: "handover", ids: [t.id] } })}
            onOpenPr={openPr}
            onChanges={() => setTab("changes")}
            onShowPreviews={() => setTab("conv")}
          />
        </div>
        {t.hostOffline && (
          <div class="m-offl" role="status" title="The host is offline. This is the last copy Fyr saw; what you send waits until it is back.">
            {offlineLine(t)}
          </div>
        )}
        {/* Decision 0049 Pillar 4: keep thread tabs and conversation/PR scrollable above the collapsible docked ActionCard. */}
        <div class="m-tabs" role="tablist">
          <SlideMark under at={p.tab} />
          {tabs.map((k) => (
            <button key={k} class={p.tab === k ? "on" : ""} role="tab" aria-selected={p.tab === k} onClick={() => setTab(k)}>
              {tabLabel(t, k)}
            </button>
          ))}
        </div>
      </div>
      <ThreadNoticeSlot
        t={t}
        now={now}
        cardOpen={cardOpen}
        arrived={
          open.arrival && open.arrival.to === t.id
            ? {
                a: open.arrival,
                onBack: () => {
                  const from = open.arrival!.from;
                  open.setArrival(null);
                  nav.replace({ screen: { name: "thread", id: from }, sheet: null });
                },
                onDismiss: () => open.setArrival(null),
              }
            : null
        }
      />
      <ActivityBar key={t.id} steps={t.plan} tasks={t.tasks} running={t.running} now={now} events={open.events} cwd={t.cwd} />
      <ThreadTabBody
        t={t}
        tab={p.tab}
        setTab={setTab}
        prs={allPrs}
        activePr={activePr}
        onSelectPr={selectPr}
        events={open.events}
        now={now}
        onAtEnd={open.onAtEnd}
        onEarlier={open.onEarlier}
        // V0.settle-request: settle, archive and snoozeUntilWait leave the open thread on phone as on desktop (U8)
        run={(a, args) => {
          if (a === "thread.settle") return actions.settle([t.id]);
          if (a === "thread.archive") return actions.archive([t.id]);
          if (a === "thread.snoozeUntilWait") return actions.snooze({ action: "thread.snoozeUntilWait", ids: [t.id], args: { rule: String(args?.rule) } });
          return commands.run(a, [t.id], args);
        }}
        send={(args) => commands.send(t.id, args)}
      />
      {decision && decision.kind === "ask" && open.card && open.card.decisionId === decision.id && (
        <MAsk d={decision} more={t.decisions.length - 1 + waitingRuns(t)} card={open.card} onCard={open.onCard} collapsed={collapsed} onCollapse={() => setCollapsed(!collapsed)} submit={() => open.submitAsk(decision).then(afterAnswer)} cancel={() => open.cancelAsk(decision)} hostId={t.hostId} />
      )}
      {decision && decision.kind !== "ask" && (
        <MAllow d={decision} more={t.decisions.length - 1 + waitingRuns(t)} t={t} host={t.host ?? ""} collapsed={collapsed} onCollapse={() => setCollapsed(!collapsed)} commit={(ok, change) => open.allow(decision, ok, change).then(afterAnswer)} onRefresh={(change) => void commands.run("change.refresh", [t.id], { change })} offer={ruleOffer(decision, recordOf(store.projects, t.projectId))} onRule={(shape, accept) => commands.run(RULE_SUGGEST_ACTION, [t.id], { id: t.projectId, shape, accept })} />
      )}
      {gone && showsDecision(p.tab) && <MergedElsewhereCard m={gone} onClose={close} collapsed={collapsed} onCollapse={() => setCollapsed(!collapsed)} />}
      {!decision && !gone && nextOffer && (
        <div class="m-abar">
          <Button
            variant="primary"
            class="m-bt p"
            onClick={() => {
              setNextOffer(null);
              open.setArrival(arrive({ id: t.id, title: t.title }, nextOffer.id, inbox.threads.needs.map((x) => x.id)));
              nav.replace({ screen: { name: "thread", id: nextOffer.id }, sheet: null });
            }}
          >
            <span class="ell">Next: {nextOffer.title} ›</span>
          </Button>
        </div>
      )}
      {/* V0.next-step-dock, Decision 0049 Pillar 4: required run request shares the collapsible docked ActionCard shell */}
      {!decision && !gone && dock && showsDecision(p.tab) && (
        <DockRun
          o={dock.o}
          t={t}
          host={t.host || undefined}
          more={dock.waiting - 1}
          collapsed={collapsed}
          onCollapse={() => setCollapsed(!collapsed)}
          onRun={(a, args) => void commands.run(a, [t.id], args)}
          onShow={(id) => showCard(id, p.tab, setTab)}
        />
      )}
      {(!decision || (collapsed && cur.held)) && !nextOffer && (
        <PhoneComposer
          key={t.id}
          t={t}
          now={now}
          onSend={(a) => sendFrom(p.tab, a, (x) => commands.send(t.id, x), setTab)}
          onStop={() => void commands.run("thread.interrupt", [t.id], { via: "phone" })}
          onRestart={() => void commands.run("thread.restart", [t.id])}
          peers={quotaPeers(t, store.threads).length}
          onHandover={(all) => nav.go({ ...nav.at, sheet: { kind: "handover", ids: [t.id], start: all ? "all" : "away" } })}
          hideScheduled={!!decision}
          onCancelWait={(rule) => void commands.run("thread.cancelWait", [t.id], { rule })}
          onSnoozeWait={(rule) => actions.snooze({ action: "thread.snoozeUntilWait", ids: [t.id], args: { rule } })}
          onCancelWake={(rule) => void commands.run("thread.cancelWake", [t.id], { rule })}
          onCancelSettle={() => void commands.run("thread.unsettle", [t.id])}
        />
      )}
    </div>
  );
}
