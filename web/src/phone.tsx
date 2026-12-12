// The phone layout (760 px or less), from design/mobile (README and mobile.html).
// Screens: Inbox, Thread, New, Search; sheets slide up over a screen and are history entries.
// Desktop components are reused where the README says they carry over (the thread tab body, AgentsStrip,
// image paste); thread commands, undo and toasts are the desktop's too (#41);
// everything else here uses its own m- classes so the desktop CSS never applies.

import { storedGet, storedSet } from "./prefs.ts";
import { MSheets } from "./phone-sheets.tsx";
import { MNew } from "./phone-new.tsx";
import { MAsk, MAllow } from "./phone-cards.tsx";
import { I } from "./phone-icons.tsx";
import { Pop, SlideMark, reducedMotion } from "./motion-ui.tsx";
import { placeToast } from "./toast-spot.ts";
import { useApi } from "./api-context.ts";
import { Fragment, type ComponentChildren } from "preact";
import { QueueOrder, canReorder, queuedRows, useSlotQueue } from "./slot-queue-ui.tsx";
import { useEffect, useRef, useState } from "preact/hooks";
import type { Decision, FyrEvent, Project, Thread } from "./types.ts";
import type { HostId } from "./hostid.ts";
import { LoadStrip, useLoad } from "./load-ui.tsx";
import { HomeScreen } from "./home-ui.tsx";
import { stripHosts, stripNews } from "./host-load.ts";
import { SECTIONS, bannerDeploy, connLabel, connWords, mergedToSettle, unpinned, matchesQuery, selectAllIds, sweptUnread, undoVerb, type SectionKey, type Sections, type View } from "./store.ts";
import { DeployMark } from "./deploy-ui.tsx";
import { MOCK_OK_HOLD } from "./api.ts";
import type { ThreadCommands } from "./commands.ts";
import { currentDecision } from "./decode.ts";
import { BrandMark, StateIcon } from "./icons.tsx";
import { stateChip } from "./rows.ts";
import { StateChip } from "./state-chip.tsx";
import { snoozedHint, type SnoozeCmd } from "./snooze.ts";
import { ThreadHeavyChip, ThreadMeters } from "./thread-load-ui.tsx";
import { ThreadTabBody } from "./thread.tsx";
import { UndeclaredStrip } from "./undeclared-ui.tsx";
import { LeftoverStrip } from "./leftovers-ui.tsx";
import { InvariantCards } from "./invariants-ui.tsx";
import { AiSearchPanel, useAiSearch } from "./ai-search-ui.tsx";
import { threadPrs } from "./offers.ts";
import { AttentionChip, PHONE_CHIPS } from "./thread-chips.tsx";
import { DetailsLine, useDetailsLine } from "./thread-details.tsx";
import { WaitsStrip } from "./waits-ui.tsx";
import { pickPr } from "./pr.ts";
import { ChangesBoard } from "./board-ui.tsx";
import { liveTrain, trainMark } from "./train.ts";
import { tabLabel, defaultTab, showsDecision, threadTabs } from "./view.ts";
import { DockRun, showCard } from "./runcard-ui.tsx";
import { dockRun } from "./runcard.ts";
import { HandoverLinkBar } from "./handover-ui.tsx";
import { quotaPeers } from "./handover.ts";
import { StartedBy } from "./project-ui.tsx";
import { findProject, recordOf } from "./projects.ts";
import { ruleOffer, RULE_SUGGEST_ACTION } from "./approval.ts";
import { type NewThreadArgs } from "./new-thread.ts";
import { type CardState } from "./question.ts";
import { activeSection, stripCount } from "./mobile.ts";
import { showsBottomBar, type Nav } from "./nav.ts";
import { type PageRef } from "./settings/settings-nav.ts";
import { SetupInboxCard } from "./setup-ui.tsx";
import { SavedMark, SetContext, useSaved } from "./settings/settings-rows.tsx";
import { FilterEmpty, FilterRow, SECTION_LIMIT, isOpen, type FilterView } from "./inbox.tsx";
import { ProjectFilter, SectionLens, lensCount } from "./lens-ui.tsx";
import { HideClock, NeedsGroupHead, PIN_ICON, SectionTitle, hideUse, sectionHead } from "./row-ui.tsx";
import { needsHeads } from "./rows.ts";
import { AUTO_HIDE_SECTIONS, type HideAt } from "./inbox-autohide.ts";
import { drawnRows, type Guest } from "./selection.ts";
import { PwaControls } from "./pwa-ui.tsx";
import type { PushStatus } from "./push.ts";
import { ArrivedBar } from "./arrived-bar.tsx";
import { type AnswerMove, arrive } from "./arrived.ts";
import { offlineLine, profilesOf, threadProvider, type HostProfiles } from "./hosts.ts";
import { type ProjectPatch, ProjectEditor, archiveFor } from "./project-editor.tsx";
import { shownHereFor } from "./settings/settings-ui.tsx";
import type { Hidden } from "./hidden.ts";
import type { ArchiveInfo } from "./archived.ts";
import { linkingFor } from "./project-linking.tsx";
import { Button } from "./ui/index.ts";
import { QuietGate } from "./quiet-ui.tsx";
import { AgentsStrip } from "./agents-strip.tsx";
import { PlanStrip } from "./plan-strip.tsx";
import { planShows } from "./plan.ts";
import { PhoneComposer, sendFrom } from "./composer.tsx";
import { writingIn } from "./drafts.ts";
import { workingHint, MRow, mrowProps } from "./phone-row.tsx";
import { useLive } from "./latest.ts";
import { useOpenedWithView } from "./view-ui.tsx";


// ---- props from the app shell ----

/** The phone's place (design/mobile: screens and sheets are history entries) and how to move. */
interface PhoneNav {
  at: Nav;
  go(n: Nav): void;
  replace(n: Nav): void;
  back(): void;
}

/** The thread on screen: its timeline, the question card's state, and the answers (they need the card). */
interface PhoneOpen {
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
  allow(d: Decision, ok: boolean, change?: string): Promise<boolean>;
  /** V0.arrived-from: the answer that moved the owner to this thread, as on the desktop */
  arrival: AnswerMove | null;
  setArrival(a: AnswerMove | null): void;
}

/** V0.app-shell-tidy: the app's one search (app-state.tsx), as the desktop's search box reads it. */
interface PhoneSearch {
  query: string;
  setQuery(q: string): void;
  /** what search may reach, in the list's order: the filters' threads, no quiet ones (V0.114) */
  list: Thread[];
  /** the hits the quiet lock leaves out, so the search says why and offers the hold */
  quietHits: number;
}

/** The inbox list's own state: open and expanded sections, selection mode and the picked rows. */
interface PhoneList {
  sectionOpen: Partial<Record<SectionKey, boolean>>;
  /** A header's tap. */
  toggleSection(k: SectionKey): void;
  /** V0.186: the section named in the strip: it opens and stays open. */
  nameSection(k: SectionKey): void;
  /** V0.196: the sections that close by themselves, with their deadline (ms) */
  hideAt: HideAt;
  sectionUsed(k: SectionKey): void;
  expanded: Partial<Record<SectionKey, boolean>>;
  onExpand(k: SectionKey): void;
  picked: Set<string>;
  setPicked(s: Set<string>): void;
  selecting: boolean;
  setSelecting(b: boolean): void;
}

/** This device: push and install (V0.119: the theme is in Settings → This device). */
interface PhoneDevice {
  push: PushStatus;
  pushReason: string | null;
  ios: boolean;
  standalone: boolean;
  canInstall: boolean;
  onInstall(): void;
}

/** What the phone does differently from a plain thread command: U8 leaves the open thread after a settle, archive
 *  or snooze the host took (V0.app-shell-tidy), Mark unseen restarts the seen timer, and New starts a thread. Every
 *  other command is `commands.run`. */
export interface PhoneActions {
  /** `unreadKept`: the unread threads a Select all left out, for the toast (V0.189) */
  settle(ids: string[], bulk?: boolean, unreadKept?: number): void;
  /** V0.203: arms "settle when done", or cancels it when armed */
  settleWhenDone(id: string): void;
  archive(ids: string[]): void;
  /** a snooze choice's command (`snoozeCommand`) */
  snooze(c: SnoozeCmd): void;
  markUnseen(id: string): void;
  create(a: NewThreadArgs): Promise<string | null>;
}

export interface PhoneProps {
  nav: PhoneNav;
  /** threads, projects, hosts and the connection: the store as the screens read it (store.ts viewOf) */
  store: View;
  /** slice 2b: each host's profiles by install id; a thread's and a project's are its own host's */
  profiles: HostProfiles;
  /** the inbox's sections; the search; where a quiet project is lifted (V0.quiet-lift, its page); V0.192: rows is what the list draws (sec,
   *  with the current thread when the filters hide it), guest that row */
  inbox: { sec: Sections; rows: Sections; guest: Guest | null; search: PhoneSearch; openProject(id: string): void };
  now: number;
  /** #41: the same thread commands, undo and toasts as the desktop */
  commands: ThreadCommands;
  open: PhoneOpen;
  list: PhoneList;
  device: PhoneDevice;
  /** V0.207: every project, also those this device hides (`store` leaves them out) */
  allProjects: Project[];
  /** V0.207, V0.settings-ia: what this device hides, for the project screen's Show on this device (as the desktop's) */
  shownHere?: { hidden: Hidden; set(h: Hidden): void };
  /** the project filter (V0.23), for the menu's Filter by project sheet */
  filter: { id: string | null; set(id: string | null): void };
  /** V0.134: the host and project chips and the empty state, as the desktop shows them */
  filters: FilterView;
  projectActions: {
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
  };
  actions: PhoneActions;
  /** V0.119: a Settings screen (the app builds it with its Api): the nav (null) or a page, under this header */
  settings?(at: PageRef | null, header: (title: ComponentChildren, end?: ComponentChildren) => ComponentChildren): ComponentChildren;
  /** V0.42: the folder picker sheet, over everything */
  overlay?: ComponentChildren;
  /** V0.stream-liveness: try the connection now, skipping the backoff wait (Retry now on the Reconnecting strip) */
  onRetry?(): void;
  /** V0.118: the update status, the first line of the screen below the safe area, in the layout (never over a control) */
  status?: ComponentChildren;
}

const STORAGE_IOS = "fyr.iosRowDismissed";


// ---- shell ----

export function PhoneApp(p: PhoneProps) {
  const s = p.nav.at.screen;
  const sheetThread = p.nav.at.sheet?.ids?.length === 1 ? p.store.threads[p.nav.at.sheet.ids[0]] : undefined;
  const bottomBar = showsBottomBar(p.nav.at, p.list.selecting);
  const api = useApi(); // V0.98 (3): the board visit
  const openedWithView = useOpenedWithView(s.name === "thread" ? p.open.thread : null); // V0.no-interrupt-rest (1)
  return (
    <div class={`m-app ui-touch${bottomBar ? " has-bar" : ""}`}>
      {p.status}
      {s.name === "inbox" && <MInbox {...p} />}
      {s.name === "search" && <MSearch {...p} />}
      {s.name === "thread" && p.open.thread && <MThread {...p} t={p.open.thread} tab={defaultTab(p.open.thread, s.tab, openedWithView)} pr={s.pr} />}
      {s.name === "thread" && !p.open.thread && p.open.gated && (
        <div class="m-screen">
          <MHeader onBack={p.nav.back} title="Quiet hours" />
          <QuietGate project={recordOf(p.store.projects, p.open.gated!.projectId)} now={p.now} what="thread" onProject={p.inbox.openProject} />
        </div>
      )}
      {s.name === "thread" && !p.open.thread && !p.open.gated && (
        <div class="m-screen">
          <MHeader onBack={p.nav.back} title="Thread" />
          <div class="m-empty">{Object.keys(p.store.threads).length ? "This thread is not here anymore." : "Loading…"}</div>
        </div>
      )}
      {s.name === "new" && <MNew {...p} />}
      {s.name === "project" && <MProject {...p} id={s.id} />}
      {s.name === "changes" && (
        <div class="m-screen m-changes">
          <MHeader onBack={p.nav.back} title="Changes" />
          <div class="m-nbody">
            <ChangesBoard phone threads={p.store.threads} projects={p.store.projects} trains={p.store.trains} visit={api.boardVisit ? () => api.boardVisit!() : undefined} onRun={(id, a, args) => void p.commands.run(a, [id], args)} onOpenThread={(id) => p.nav.go({ screen: { name: "thread", id }, sheet: null })} />
          </div>
        </div>
      )}
      {s.name === "status" && (
        // V0.status-home: the status screen, the same component the desktop shows with no thread open.
        <div class="m-screen m-statusp">
          <MHeader onBack={p.nav.back} title="Status" />
          <div class="m-nbody">
            <HomeScreen phone sec={p.inbox.sec} projects={p.store.projects} profiles={p.profiles} hosts={p.store.hostList} now={p.now} loaded={p.store.loaded} conn={p.store.connShown} onOpen={(id) => p.nav.go({ screen: { name: "thread", id }, sheet: null })} onAllNeeds={p.nav.back} />
          </div>
        </div>
      )}
      {s.name === "settings" && <div class="m-screen m-settings">{p.settings?.(s.page ? { page: s.page, ...(s.sub ? { sub: s.sub } : {}), ...(s.host ? { host: s.host } : {}), ...(s.focus ? { focus: s.focus } : {}) } : null, (title, end) => <MHeader onBack={p.nav.back} title={title} right={end} />)}</div>}
      {bottomBar && <MBottomBar {...p} />}
      <MToast {...p} bottomBar={bottomBar} />
      {p.nav.at.sheet && <MSheets {...p} sheet={p.nav.at.sheet} t={sheetThread} />}
      {p.overlay}
    </div>
  );
}

export function MHeader({ onBack, title, right, close }: { onBack(): void; title: ComponentChildren; right?: ComponentChildren; close?: boolean }) {
  return (
    <div class="m-nh">
      <button class="b44" onClick={onBack} aria-label={close ? "Close" : "Back"}>
        {close ? I.close : I.back}
      </button>
      <div class="m-nt ell">{title}</div>
      <span class="sp" />
      {right}
    </div>
  );
}

function MToast(p: PhoneProps & { bottomBar: boolean }) {
  const { toast, undo } = p.commands;
  if (!toast) return null;
  let text = toast.text;
  if (toast.undo && undo && undo.threadIds.length === 1) {
    const verb = undoVerb(undo.kind);
    const title = p.store.threads[undo.threadIds[0]]?.title;
    if (title) text = `${verb} “${title}”`;
  }
  return (
    // V0.toast-spot: on a thread screen the toast hangs under the header, as on the desktop, off the chips and composer
    <Pop key={`${toast.at}:${toast.text}`} kind="toast" class={`m-toast${toast.error ? " err" : ""}${p.bottomBar ? " over-bar" : ""}`} role="status" place={(el) => placeToast(el, true)} placeKey={p.nav.at.screen.name === "thread" ? p.nav.at.screen.id : p.nav.at.screen.name}>
      <span class="ell">{text}</span>
      {toast.undo && p.commands.canUndo() && (
        <button class="tb" onClick={() => void p.commands.doUndo()}>
          {I.undo}
          Undo
        </button>
      )}
    </Pop>
  );
}

function MBottomBar(p: PhoneProps) {
  const n = p.inbox.sec.needs.length;
  const s = p.nav.at.screen.name;
  return (
    <nav class="m-bn" aria-label="Main">
      <button class={`m-bi${s === "inbox" ? " on" : ""}`} onClick={() => (s === "inbox" ? document.querySelector(".m-list")?.scrollTo({ top: 0, behavior: reducedMotion() ? "auto" : "smooth" }) : p.nav.replace({ screen: { name: "inbox" }, sheet: null }))}>
        {I.inbox}
        {n > 0 && <i class="m-bdg">{stripCount(n)}</i>}
        Inbox
      </button>
      <button class="m-bnew" onClick={() => p.nav.go({ screen: { name: "new" }, sheet: null })}>
        {I.plus}
        New
      </button>
      <button class={`m-bi${s === "search" ? " on" : ""}`} onClick={() => s !== "search" && p.nav.go({ screen: { name: "search" }, sheet: null })}>
        {I.search}
        Search
      </button>
    </nav>
  );
}

// ---- inbox ----

function MInbox(p: PhoneProps) {
  const live = useLive(p);
  const queue = useSlotQueue();
  // V0.queue-in-moving: Moving draws the queue in order while the owner reorders it (their press on "Reorder queue")
  const [ordering, setOrdering] = useState(false);
  // The mode ends when no queued thread is left to draw, so a later queue never opens it by itself (V0.no-interrupt).
  const anyQueued = queuedRows(queue, p.inbox.rows.working).length > 0;
  useEffect(() => {
    if (!anyQueued) setOrdering(false);
  }, [anyQueued]);
  const listRef = useRef<HTMLDivElement>(null);
  const [active, setActive] = useState<SectionKey | null>("needs");
  const [iosDismissed, setIosDismissed] = useState(() => storedGet(STORAGE_IOS) === "1");
  const showIos = p.device.ios && !p.device.standalone && !iosDismissed;

  const onScroll = () => {
    const el = listRef.current;
    if (!el) return;
    const tops = SECTIONS.filter((s) => document.getElementById(`m-sec-${s.key}`)).map((s) => ({ key: s.key, top: document.getElementById(`m-sec-${s.key}`)!.offsetTop - el.offsetTop }));
    setActive(activeSection(tops, el.scrollTop));
    // V0.196: a touch screen has no pointing, and a drag turns into a scroll: scrolling a closing section is using it.
    const box = el.getBoundingClientRect();
    for (const k of AUTO_HIDE_SECTIONS) {
      if (p.list.hideAt[k] === undefined) continue;
      const r = document.getElementById(`m-sec-${k}`)?.getBoundingClientRect();
      if (r && r.top < box.bottom && r.bottom > box.top) p.list.sectionUsed(k);
    }
  };

  const jump = (k: SectionKey) => {
    p.list.nameSection(k);
    requestAnimationFrame(() => {
      const el = listRef.current;
      const h = document.getElementById(`m-sec-${k}`);
      if (el && h) el.scrollTo({ top: h.offsetTop - el.offsetTop, behavior: reducedMotion() ? "auto" : "smooth" });
      setActive(k);
    });
  };

  const all = SECTIONS.flatMap((s) => p.inbox.sec[s.key]);
  // V0.189: Select all is a sweep, so it leaves unread rows out and the settle says how many.
  const [swept, setSwept] = useState(false);
  useEffect(() => {
    if (!p.list.selecting) setSwept(false);
  }, [p.list.selecting]);
  const unreadLeft = swept ? sweptUnread(all, p.list.picked) : 0;
  const strip = stripHosts(useLoad(), p.store.hostList);
  const loadShown = stripNews(strip);
  const train = liveTrain(p.store.trains); // V0.train-home
  // V0.162: the button shows while a merged thread can settle; the bulk settle leaves pinned ones out and counts them.
  const { ids: mergedIds, any: canSettleMerged } = mergedToSettle(p.inbox.sec.seen);

  return (
    <div class="m-screen">
      {p.list.selecting ? (
        <div class="m-ih sel">
          <button class="b44" onClick={() => (p.list.setSelecting(false), p.list.setPicked(new Set()))} aria-label="Cancel selection">
            {I.close}
          </button>
          <span class="m-nt">{p.list.picked.size} selected</span>
          <span class="sp" />
          <button class="m-tbtn" onClick={() => (p.list.setPicked(new Set(selectAllIds(all))), setSwept(true))}>
            Select all
          </button>
        </div>
      ) : (
        <div class="m-ih">
          {/* V0.103, V0.113: the rail's logo (V0.93) alone, as on the desktop rail; its alt is the name. */}
          {/* V0.status-home: the logo opens the Status screen. */}
          <button class="m-brand b44" onClick={() => p.nav.go({ screen: { name: "status" }, sheet: null })} aria-label="Status">
            <BrandMark size={28} lit={p.inbox.sec.needs.length > 0} />
          </button>
          {/* V0.166: with several hosts the load strip names each one, so the connection keeps only its dot (the name on
              hover and for the screen reader): a 360 px header has no room for both. */}
          {/* Decision 0031 2.6: the connection in the same words as the desktop rail's foot, through every front. */}
          {/* V0.calm-chrome: normal is not news. The phone's 360 px header shows the connection only while it is not live
              and the load strip only while a host is offline or its load changes an outcome (stripNews); the More sheet's
              Host load row opens the same sheet meanwhile. The desktop rail keeps both: they sit in its own slot and take
              no room from anything else. Either one appearing by itself only shifts the header's own items; it never
              takes the focus or moves the field the owner types in. */}
          {p.store.connShown !== "live" && (
            <span class={`m-conn ${p.store.connShown}${loadShown && strip.length > 1 ? " dot" : ""}`} title={connWords(p.store.connShown)}>
              <i />
              <span class="ell">{connLabel(p.store.connShown)}</span>
            </span>
          )}
          {/* V0.update-off-top: the phone has no rail, so the rail's update mark (above its connection foot) sits beside the
              connection here; a press opens a sheet with the sentence (no hover on a phone). */}
          <DeployMark p={bannerDeploy(p.store)} threads={p.store.threads} conn={p.store.conn} phone holdOk={MOCK_OK_HOLD} />
          <span class="sp" />
          {/* V0.166: each host's load and heavy jobs, as on the desktop rail; a tap opens the details */}
          {loadShown && <LoadStrip hosts={strip} onOpen={() => p.nav.go({ ...p.nav.at, sheet: { kind: "load" } })} />}
          <PwaControls
            push={p.device.push}
            pushReason={p.device.pushReason}
            showUnsupported={false}
            canInstall={p.device.canInstall}
            onBell={() => p.nav.go({ screen: { name: "settings", page: "device" }, sheet: null })}
            onInstall={p.device.onInstall}
          />
          {/* V0.train-home: the phone has no rail, so the rail's train mark on Changes sits on More, which holds Changes. */}
          <button class="b44 mmore" onClick={() => p.nav.go({ ...p.nav.at, sheet: { kind: "menu" } })} aria-label={train ? `More. ${trainMark(train, p.store.hostList.length > 1)}` : "More"}>
            {I.more}
            {train && <span class="dbn-spin rtrain" aria-hidden="true" />}
          </button>
        </div>
      )}
      {!p.list.selecting && (
        // V0.lens-quiet: one compact row in place of the six-segment strip and the project chips, so the queue starts
        // high: the section lens (the section in view; its menu jumps) and the project filter (the one picked).
        <div class="m-lens">
          <SectionLens sec={p.inbox.sec} active={active} fmt={stripCount} onJump={jump} />
          <ProjectFilter f={p.filters} now={p.now} phone />
        </div>
      )}
      {!p.list.selecting && <FilterRow f={p.filters} now={p.now} openProject={p.inbox.openProject} />}
      {p.store.connShown === "offline" && (
        <div class="m-cstrip" role="status">
          <span class="ell">Reconnecting…</span>
          {/* V0.stream-liveness: the desktop rail's foot is the same button while offline */}
          {p.onRetry && (
            <button class="m-tbtn" onClick={p.onRetry}>
              Retry now
            </button>
          )}
        </div>
      )}
      {showIos && !p.list.selecting && (
        <div class="m-iosrow">
          <span class="ell">Add Fyr to the Home Screen to get notifications.</span>
          <button class="m-tbtn" onClick={() => p.nav.go({ screen: { name: "settings", page: "device" }, sheet: null })}>
            How
          </button>
          <button class="b44" aria-label="Dismiss" onClick={() => (storedSet(STORAGE_IOS, "1"), setIosDismissed(true))}>
            {I.close}
          </button>
        </div>
      )}
      <div class="m-list" ref={listRef} onScroll={onScroll}>
        {!p.list.selecting && (
          <SetupInboxCard
            hosts={p.store.hostList}
            projectCount={p.store.projects.length}
            phone
            onOpen={() => p.nav.go({ screen: { name: "settings", page: "setup" }, sheet: null })}
          />
        )}
        {!p.list.selecting && <FilterEmpty f={p.filters} cls="m-fempty" />}
        {p.inbox.rows.pinned.length > 0 && (
          // V0.104: the desktop's pinned block, above every section and always open.
          <section id="m-sec-pinned">
            <div class="m-sec" data-mk="sec:pinned">
              <SectionTitle label="Pinned" icon={PIN_ICON} n={p.inbox.sec.pinned.length} shown={stripCount(p.inbox.sec.pinned.length)} mk="pinned" />
            </div>
            {p.inbox.rows.pinned.map((t) => (
              <MRow key={t.id} t={t} {...mrowProps(p, live, t)} needs={t.attention.section === "needs"} />
            ))}
          </section>
        )}
        {SECTIONS.map((s) => {
          const list = unpinned(p.inbox.sec[s.key]);
          const rows = unpinned(p.inbox.rows[s.key]); // V0.192: `list` counts, `rows` draws
          const open = isOpen(s.key, p.list.sectionOpen) && rows.length > 0;
          const limit = p.list.expanded[s.key] ? rows.length : SECTION_LIMIT[s.key];
          // V0.queue-in-moving: as on the desktop (inbox.tsx), the queued threads keep their places in Moving; while the
          // owner orders the queue they are drawn in its order (QueueOrder) above the section's other rows.
          const inQueue = s.key === "working" ? queuedRows(queue, p.inbox.rows.working) : [];
          const ord = ordering && open && inQueue.length > 0;
          const reorder = s.key === "working" && open && !p.list.selecting && (ord || canReorder(queue, p.inbox.rows.working));
          const shown = drawnRows(ord ? rows.filter((t) => !inQueue.includes(t)) : rows, open, limit, p.inbox.guest);
          const hint = s.key === "working" ? workingHint(list) : s.key === "snoozed" ? snoozedHint(list, p.now) : s.key === "settled" ? "last 24 h" : "";
          const heads = s.key === "needs" ? needsHeads(shown) : {};
          const hideAt = open ? p.list.hideAt[s.key] : undefined;
          return (
            <section id={`m-sec-${s.key}`} {...hideUse(hideAt !== undefined, () => p.list.sectionUsed(s.key))}>
              <div
                class={`m-sec${(s.key === "seen" && canSettleMerged && !p.list.selecting) || reorder ? " hasbtn" : ""}`}
                data-mk={`sec:${s.key}`}
                {...sectionHead({ n: list.length, open, toggle: () => p.list.toggleSection(s.key) })}
              >
                <SectionTitle label={s.label} icon={<StateIcon state={s.state} size={16} />} n={list.length} shown={lensCount(s.key, list.length, stripCount)} open={open} attention={s.key === "needs"} mk={s.key} />
                {hideAt !== undefined && <HideClock at={hideAt} />}
                {s.key === "seen" && canSettleMerged && !p.list.selecting ? (
                  <Button
                    size="sm"
                    class="m-sbtn"
                    onClick={(e) => {
                      e.stopPropagation();
                      p.actions.settle(mergedIds, true);
                    }}
                  >
                    Settle merged
                  </Button>
                ) : reorder ? (
                  <Button
                    size="sm"
                    class={`m-sbtn${ord ? " on" : ""}`}
                    data-mk="reorder-queue"
                    aria-pressed={ord}
                    onClick={(e) => {
                      e.stopPropagation(); // the header toggles its section
                      setOrdering(!ord);
                    }}
                  >
                    {ord ? "Done" : "Reorder queue"}
                  </Button>
                ) : (
                  hint && <span class="h ell">{hint}</span>
                )}
              </div>
              {ord && (
                <QueueOrder
                  phone
                  queue={queue}
                  threads={inQueue}
                  row={(t, a) => (
                    <div key={t.id} ref={a.attrs.ref} class={a.attrs.class || undefined} data-id={t.id}>
                      <MRow t={t} {...mrowProps(p, live, t)} needs={false} lead={a.lead} />
                    </div>
                  )}
                />
              )}
              {s.key === "needs" && <InvariantCards phone now={p.now} onOpen={(id) => p.nav.go({ screen: { name: "thread", id }, sheet: null })} />}
              {shown.map((t) => (
                <Fragment key={t.id}>
                  {heads[t.id] && <NeedsGroupHead label={heads[t.id]} />}
                  <MRow t={t} {...mrowProps(p, live, t)} needs={s.key === "needs"} />
                </Fragment>
              ))}
              {open && rows.length > shown.length && (
                <Button variant="ghost" class="m-more" data-mk={`more:${s.key}`} onClick={() => p.list.onExpand(s.key)}>
                  Show all {rows.length.toLocaleString()}
                </Button>
              )}
            </section>
          );
        })}
      </div>
      {p.list.selecting && (
        <div class="m-selbar">
          <Button variant="primary" class="m-bt p" disabled={!p.list.picked.size && !unreadLeft} onClick={() => (p.actions.settle([...p.list.picked], true, unreadLeft), p.list.setSelecting(false), p.list.setPicked(new Set()))}>
            Settle {p.list.picked.size || ""}
          </Button>
          <Button class="m-bt" disabled={!p.list.picked.size} onClick={() => p.nav.go({ ...p.nav.at, sheet: { kind: "snooze", ids: [...p.list.picked] } })}>
            Snooze…
          </Button>
          <button type="button" class="b44" disabled={!p.list.picked.size} aria-label="More actions" onClick={() => p.nav.go({ ...p.nav.at, sheet: { kind: "actions", ids: [...p.list.picked] } })}>
            {I.more}
          </button>
        </div>
      )}
    </div>
  );
}


function MSearch(p: PhoneProps) {
  const live = useLive(p);
  // The query is the app's (the desktop's search box), so the list and quietHits are computed once, in app-state.tsx.
  // The phone has no box on the inbox: the query lives while this screen does and is cleared when it goes, so the
  // inbox it goes back to is not filtered.
  const { query: q, setQuery: setQ, list: all, quietHits } = p.inbox.search;
  const ref = useRef<HTMLInputElement>(null);
  /* eslint-disable react-hooks/exhaustive-deps -- focuses the field when the search opens and clears the query when it closes, once each; setQ is the search's setter, passed down */
  useEffect(() => {
    ref.current?.focus();
    return () => setQ("");
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */
  const needle = q.trim().toLowerCase();
  const hits = needle ? all.filter((t) => matchesQuery(t, needle)).slice(0, 200) : [];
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
        {quietHits > 0 && <QuietGate now={p.now} what="search" />}
        <AiSearchPanel ai={ai} onOpen={(id) => p.nav.go({ screen: { name: "thread", id }, sheet: null })} />
        {needle && hits.length === 0 && !quietHits && <div class="m-empty">No title or project has “{q.trim()}”.</div>}
        {!needle && <div class="m-empty">Find a thread by its title, project or PR number, or describe it and ask AI.</div>}
        {hits.map((t) => (
          <MRow key={t.id} t={t} {...mrowProps(p, live, t)} needs={false} />
        ))}
      </div>
    </div>
  );
}

// ---- thread ----

function MThread(p: PhoneProps & { t: Thread; tab: string; pr?: string }) {
  const t = p.t;
  const decision = currentDecision(t);
  const dock = dockRun(t);
  // V0.no-interrupt (2): a question or approval that arrives while the owner writes a message comes folded, and the
  // composer stays under it with the focus and the keyboard; one that is there when the thread opens comes open. Decided
  // in the render the decision arrives in, so the field is never unmounted under the owner's fingers.
  const key = `${t.id}/${decision?.id ?? ""}`;
  const [fold, setFold] = useState(() => ({ key, collapsed: false, held: false }));
  let cur = fold;
  if (fold.key !== key) {
    const held = !!decision && fold.key.startsWith(`${t.id}/`) && writingIn(t.id);
    cur = { key, collapsed: held, held };
    setFold(cur);
  }
  const collapsed = cur.collapsed;
  const setCollapsed = (v: boolean) => setFold({ ...cur, collapsed: v });
  const [selectedPr, setSelectedPr] = useState<{ id: string; url: string } | null>(null);
  // V0.quiet-header: a PR picked in Details is the one the PR tab shows, over one picked before from the header
  useEffect(() => {
    if (p.pr) setSelectedPr({ id: t.id, url: p.pr });
  }, [p.pr, t.id]);
  useEffect(() => setSelectedPr(null), [t.id]);
  const cardOpen = !!decision && !collapsed;
  const line = useDetailsLine(t, p.profiles, p.store.projects, (p.store.hostList?.length ?? 0) > 1);
  const setTab = (tab: string) => p.nav.replace({ screen: { name: "thread", id: t.id, tab }, sheet: null });
  const allPrs = threadPrs(t);
  const activePr = pickPr(allPrs, selectedPr?.id === t.id ? selectedPr.url : p.pr, t.pr?.url);
  const openPr = (url: string) => {
    setSelectedPr({ id: t.id, url });
    setTab("pr");
  };
  const [nextOffer, setNextOffer] = useState<Thread | null>(null);
  useEffect(() => {
    if (!nextOffer) return;
    const id = setTimeout(() => setNextOffer(null), 5000);
    return () => clearTimeout(id);
  }, [nextOffer]);

  const afterAnswer = (ok: boolean) => {
    if (!ok) return;
    const next = p.inbox.sec.needs.find((x) => x.id !== t.id);
    if (next) setNextOffer(next);
  };

  return (
    <div class={`m-screen m-thread${cardOpen ? " carding" : ""}`}>
      <div class="m-tth">
        <div class="m-tr1">
          <button class="b44" onClick={p.nav.back} aria-label="Back to the inbox">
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
          <ThreadMeters t={t} phone />
          <button class="b44" onClick={() => p.nav.go({ ...p.nav.at, sheet: { kind: "thread-menu", ids: [t.id] } })} aria-label="Thread actions">
            {I.more}
          </button>
        </div>
        <div class="m-chips">
          {/* V0.quiet-header: the desktop header's row: the state, at most one chip that needs the owner, and the quiet
              details line that opens Details. The same components; the host offline is the line under the row here. */}
          <StateChip t={t} phone />
          <AttentionChip t={t} look={PHONE_CHIPS} activePr={p.tab === "pr" ? activePr?.url : undefined} onOpenPr={openPr} onChanges={() => setTab("changes")} />
          {/* V0.heavy-queue: the desktop header's heavy-job chip. On the chip row, not beside the meters: the title needs the
              390 px first row. A tap opens its own sheet (Run now, Cancel) */}
          <ThreadHeavyChip t={t} phone />
          <button class="m-chipsd" onClick={() => p.nav.go({ ...p.nav.at, sheet: { kind: "details", ids: [t.id] } })} aria-label={`Thread details: ${line.text}${line.hot ? `, quota ${line.hot}` : ""}`}>
            <DetailsLine line={line} phone />
          </button>
        </div>
        {t.hostOffline && (
          <div class="m-offl" role="status" title="The host is offline. This is the last copy Fyr saw; what you send waits until it is back.">
            {offlineLine(t)}
          </div>
        )}
        {!cardOpen && (
          <div class="m-tabs" role="tablist">
            <SlideMark under at={p.tab} />
            {threadTabs(t).map((k) => (
              <button key={k} class={p.tab === k ? "on" : ""} role="tab" aria-selected={p.tab === k} onClick={() => setTab(k)}>
                {tabLabel(t, k)}
              </button>
            ))}
          </div>
        )}
      </div>
      {/* V0.arrived-from: shown with the card open too, since the card is what the owner answers next */}
      {p.open.arrival && p.open.arrival.to === t.id && (
        <ArrivedBar
          phone
          a={p.open.arrival}
          onBack={() => {
            const from = p.open.arrival!.from;
            p.open.setArrival(null);
            p.nav.replace({ screen: { name: "thread", id: from }, sheet: null });
          }}
          onDismiss={() => p.open.setArrival(null)}
        />
      )}
      {!cardOpen && <HandoverLinkBar t={t} phone />}
      {!cardOpen && <UndeclaredStrip id={t.id} />}
      {!cardOpen && <LeftoverStrip id={t.id} now={p.now} />}
      {planShows(t.plan, t.running) && !cardOpen && <PlanStrip key={t.id} steps={t.plan} />}
      {t.tasks.length > 0 && !cardOpen && <AgentsStrip key={t.id} tasks={t.tasks} now={p.now} events={p.open.events} cwd={t.cwd} />}
      {cardOpen ? (
        <div class="m-peekc ell">{t.summary ? `${threadProvider(t, p.profiles).name}: ${t.summary}` : `${stateChip(t).word} · ${t.project}`}</div>
      ) : (
        <ThreadTabBody
          phone
          t={t}
          tab={p.tab}
          setTab={setTab}
          prs={allPrs}
          activePr={activePr}
          onSelectPr={(url) => setSelectedPr({ id: t.id, url })}
          events={p.open.events}
          now={p.now}
          onAtEnd={p.open.onAtEnd}
          onEarlier={p.open.onEarlier}
          // V0.settle-request: the Settle chip settles as the phone's Settle does (U8: back to the list)
          run={(a, args) => (a === "thread.settle" ? p.actions.settle([t.id]) : p.commands.run(a, [t.id], args))}
          send={(args) => p.commands.send(t.id, args)}
        />
      )}
      {decision && decision.kind === "ask" && p.open.card && p.open.card.decisionId === decision.id && (
        <MAsk d={decision} card={p.open.card} onCard={p.open.onCard} collapsed={collapsed} onCollapse={() => setCollapsed(!collapsed)} submit={() => p.open.submitAsk(decision).then(afterAnswer)} cancel={() => p.open.cancelAsk(decision)} />
      )}
      {decision && decision.kind !== "ask" && (
        <MAllow d={decision} t={t} host={t.host ?? ""} collapsed={collapsed} onCollapse={() => setCollapsed(!collapsed)} commit={(ok, change) => p.open.allow(decision, ok, change).then(afterAnswer)} onRefresh={(change) => void p.commands.run("change.refresh", [t.id], { change })} offer={ruleOffer(decision, recordOf(p.store.projects, t.projectId))} onRule={(shape, accept) => p.commands.run(RULE_SUGGEST_ACTION, [t.id], { id: t.projectId, shape, accept })} />
      )}
      {!decision && nextOffer && (
        <div class="m-abar">
          <button
            class="m-bt p"
            onClick={() => {
              setNextOffer(null);
              p.open.setArrival(arrive({ id: t.id, title: t.title }, nextOffer.id, p.inbox.sec.needs.map((x) => x.id)));
              p.nav.replace({ screen: { name: "thread", id: nextOffer.id }, sheet: null });
            }}
          >
            <span class="ell">Next: {nextOffer.title} ›</span>
          </button>
        </div>
      )}
      {/* V0.next-step-dock: a run request waits in the dock above the composer, as on the desktop (DockRun) */}
      {!decision && dock && showsDecision(p.tab) && <DockRun o={dock.o} t={t} host={t.host || undefined} more={dock.waiting - 1} onRun={(a, args) => void p.commands.run(a, [t.id], args)} onShow={(id) => showCard(id, p.tab, setTab)} />}
      {!decision && !nextOffer && <WaitsStrip phone t={t} onCancel={(rule) => void p.commands.run("thread.cancelWait", [t.id], { rule })} onSnooze={(rule) => p.actions.snooze({ action: "thread.snoozeUntilWait", ids: [t.id], args: { rule } })} />}
      {(!decision || (collapsed && cur.held)) && !nextOffer && (
        <PhoneComposer
          key={t.id}
          t={t}
          now={p.now}
          onSend={(a) => sendFrom(p.tab, a, (x) => p.commands.send(t.id, x), setTab)}
          onStop={() => void p.commands.run("thread.interrupt", [t.id], { via: "phone" })}
          onRestart={() => void p.commands.run("thread.restart", [t.id])}
          peers={quotaPeers(t, p.store.threads).length}
          onHandover={(all) => p.nav.go({ ...p.nav.at, sheet: { kind: "handover", ids: [t.id], ...(all ? { all } : {}) } })}
        />
      )}
    </div>
  );
}

// ---- projects (V0.23) ----

/** The project screen (V0.55; V0.119: the same page as Settings → Projects → a project, titled with its name; Saved at
 *  the right of the header, because the phone's header carries the title). */
function MProject(p: PhoneProps & { id: string }) {
  // V0.207: Settings lists a project this device hides, so its page opens too.
  const pr = recordOf(p.allProjects, p.id);
  const group = findProject(p.allProjects, p.id);
  const effGroupId = group?.groupId ?? pr?.groupId;
  const hostGroupProv = pr?.hostId && effGroupId ? p.store.groupProvidersByHost?.[pr.hostId]?.[effGroupId] : undefined;
  const sv = useSaved();
  const offline = p.store.connShown === "offline";
  return (
    <SetContext.Provider value={{ readOnly: offline, phone: true, saved: sv.mark }}>
    <div class="m-screen m-project">
      <MHeader onBack={p.nav.back} title={pr?.name ?? "Project"} right={<SavedMark shown={sv.shown} />} />
      {offline && <div class="m-ban">No connection to Fyr. Settings show what was last read and cannot be changed until it is back.</div>}
      <div class="m-nbody">
        <div class={`set phone${offline ? " ro" : ""}`}>
        {pr ? (
          <ProjectEditor
            key={pr.id} // as the desktop has it: a switch to another host's record starts a fresh page, so no save of the last one lands here
            project={pr}
            projectGroups={p.store.projectGroups}
            groupProviders={hostGroupProv}
            onOpenGroup={(gid) => p.nav.go({ screen: { name: "settings", page: "projects", sub: `group/${gid}` }, sheet: null })}
            onNewGroup={() => p.nav.go({ screen: { name: "settings", page: "projects", sub: "group/new" }, sheet: null })}
            onSaveRecord={(id, patch) => p.projectActions.update(id, patch)}
            linking={group && linkingFor(group, p.allProjects, { ...p.projectActions, add: async (id, host, folder) => (await p.projectActions.add(id, host, folder)).error }, (id) => p.nav.replace({ screen: { name: "project", id }, sheet: null }))}
            profiles={profilesOf(pr, p.profiles)}
            now={p.now}
            onSave={(patch) => p.projectActions.update(pr.id!, patch)}
            onSetFolder={(v) => p.projectActions.setFolder(pr.id!, v)}
            archive={archiveFor(pr.id!, p.projectActions, (id) => p.nav.go({ screen: { name: "thread", id }, sheet: null }))}
            shownHere={p.shownHere && shownHereFor(group ?? pr, p.shownHere.hidden, p.shownHere.set)}
            onDelete={async () => {
              const e = await p.projectActions.delete(pr.id!);
              if (!e) p.nav.back();
              return e;
            }}
          />
        ) : (
          <div class="m-empty">{p.allProjects.length ? "This project is not here anymore." : "Loading…"}</div>
        )}
        </div>
      </div>
    </div>
    </SetContext.Provider>
  );
}
