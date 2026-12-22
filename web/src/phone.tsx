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
import { useEffect, useRef, useState } from "preact/hooks";
import type { Thread } from "./types/thread.ts";
import { Boundary } from "./boundary.tsx";
import { LoadStrip, useLoad } from "./load-ui.tsx";
import { HomeScreen } from "./home-ui.tsx";
import { RoundScreen, RoundTools } from "./round-ui.tsx";
import { useGoals } from "./app-goals.tsx";
import { GoalBody, GoalMenu } from "./goal-ui.tsx";
import { InboxViewSwitch } from "./goal-bar-ui.tsx";
import { stripHosts, stripNews } from "./host-load.ts";
import { SECTIONS, matchesQuery, selectAllIds, sweptUnread, type SectionKey } from "./inbox-order.ts";
import { bannerDeploy, connLabel, connWords } from "./store.ts";
import { undoVerb } from "./undo.ts";
import { DeployMark } from "./deploy-ui.tsx";
import { LockMark } from "./lock-mark-ui.tsx";
import { MHeader, type PhoneActions, type PhoneProps } from "./phone-header.tsx";
export { MHeader, type PhoneActions, type PhoneProps };
import { MOCK_OK_HOLD } from "./api/contract.ts";
import { currentDecision } from "./decode.ts";
import { BrandMark } from "./icons.tsx";
import { StateChip } from "./state-chip.tsx";
import { ThreadHeavyChip, ThreadMeters } from "./thread-load-ui.tsx";
import { ThreadTabBody } from "./thread.tsx";
import { ThreadNoticeSlot } from "./thread-notice-ui.tsx";
import { AiSearchPanel, useAiSearch } from "./ai-search-ui.tsx";
import { threadPrs } from "./offers.ts";
import { AttentionChip, PHONE_CHIPS } from "./thread-chips.tsx";
import { DeskDetails } from "./thread-details.tsx";
import { pickPr, resolveSelectedPr } from "./pr.ts";
import { ChangesBoard } from "./board-ui.tsx";
import { needsCount } from "./board.ts";
import { liveTrain, trainMark } from "./train.ts";
import { tabLabel, defaultTab, showsDecision, threadTabs } from "./view.ts";
import { DockRun, showCard } from "./runcard-ui.tsx";
import { dockRun, waitingRuns } from "./runcard.ts";
import { quotaPeers } from "./handover.ts";
import { StartedBy } from "./project-ui.tsx";
import { recordOf } from "./projects.ts";
import { ruleOffer, RULE_SUGGEST_ACTION } from "./approval.ts";
import { activeSection, stripCount } from "./mobile.ts";
import { showsBottomBar } from "./nav.ts";
import { SetupInboxCard } from "./setup-ui.tsx";
import { useSettingsEntry } from "./settings/settings-entry.tsx";
import { FilterEmpty, ScopeFilterBar } from "./scope-filter-ui.tsx";
import { InboxSections } from "./inbox-sections.tsx";
import { SectionLens } from "./lens-ui.tsx";
import { PwaControls } from "./pwa-ui.tsx";
import { arrive } from "./arrived.ts";
import { offlineLine } from "./hosts.ts";
import { Badge, Button } from "./ui/index.ts";
import { QuietGate } from "./quiet-ui.tsx";
import { ActivityBar } from "./activity-bar-ui.tsx";
import { PhoneComposer, sendFrom } from "./composer.tsx";
import { writingIn } from "./drafts.ts";
import { MRow, mrowProps } from "./phone-row.tsx";
import { useLive } from "./latest.ts";
import { useOpenedWithView } from "./view-ui.tsx";


// ---- props from the app shell live in phone-header.tsx ----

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
      {s.name === "inbox" && (
        <Boundary name="The inbox">
          <MInbox {...p} />
        </Boundary>
      )}
      {s.name === "search" && (
        <Boundary name="Search">
          <MSearch {...p} />
        </Boundary>
      )}
      {s.name === "thread" && (
        <Boundary name="This thread" resetKey={s.id}>
          {p.open.thread ? (
            <MThread {...p} t={p.open.thread} tab={defaultTab(p.open.thread, s.tab, openedWithView)} pr={s.pr} />
          ) : p.open.gated ? (
            <div class="m-screen">
              <MHeader onBack={p.nav.back} title="Quiet hours" />
              <QuietGate project={recordOf(p.store.projects, p.open.gated.projectId)} now={p.now} what="thread" onProject={p.inbox.openProject} />
            </div>
          ) : (
            <div class="m-screen">
              <MHeader onBack={p.nav.back} title="Thread" />
              <div class="m-empty">{Object.keys(p.store.threads).length ? "This thread is not here anymore." : "Loading…"}</div>
            </div>
          )}
        </Boundary>
      )}
      {s.name === "goal" && (
        <Boundary name="This goal" resetKey={s.id}>
          <MGoal key={s.id} {...p} id={s.id} />
        </Boundary>
      )}
      {s.name === "new" && (
        <Boundary name="New thread">
          <MNew {...p} />
        </Boundary>
      )}
      {s.name === "changes" && (
        <div class="m-screen m-changes">
          <MHeader onBack={p.nav.back} title="Changes" />
          <Boundary name="Changes">
            <div class="m-nbody">
              <ChangesBoard phone threads={p.store.threads} projects={p.store.projects} filter={p.filters} trains={p.store.trains} visit={api.boardVisit ? () => api.boardVisit!() : undefined} onRun={(id, a, args) => void p.commands.run(a, [id], args)} onOpenThread={(id) => p.nav.go({ screen: { name: "thread", id }, sheet: null })} />
            </div>
          </Boundary>
        </div>
      )}
      {s.name === "status" && (
        // V0.status-home: the status screen, the same component the desktop shows with no thread open.
        <div class="m-screen m-statusp">
          <MHeader onBack={p.nav.back} title="Status" />
          <Boundary name="Status">
            <div class="m-nbody">
              <HomeScreen phone sec={p.inbox.threads} needs={p.inbox.moves} projects={p.store.projects} profiles={p.profiles} hosts={p.store.hostList} now={p.now} loaded={p.store.loaded} conn={p.store.connShown} onOpen={(id) => p.nav.go({ screen: { name: "thread", id }, sheet: null })} onAllNeeds={p.nav.back} onRound={p.round.start} />
            </div>
          </Boundary>
        </div>
      )}
      {s.name === "round" && (
        // V0.round: Your move one card at a time, the same component as the desktop's pane.
        <div class="m-screen m-round">
          <MHeader onBack={p.nav.back} title="Your round" right={<RoundTools v={p.round.view} phone />} />
          <Boundary name="Your round">
            <RoundScreen phone v={p.round.view} sec={p.inbox.threads} projects={p.store.projects} hosts={p.store.hostList} conn={p.store.connShown} now={p.now} />
          </Boundary>
        </div>
      )}
      {s.name === "settings" && (
        <Boundary name="Settings">
          <div class="m-screen m-settings" data-fyr-busy="">{p.settings?.(s.page ? { page: s.page, ...(s.sub ? { sub: s.sub } : {}), ...(s.host ? { host: s.host } : {}), ...(s.focus ? { focus: s.focus } : {}) } : null, (title, end) => <MHeader onBack={p.nav.back} title={title} right={end} />)}</div>
        </Boundary>
      )}
      {bottomBar && <MBottomBar {...p} />}
      <MToast {...p} bottomBar={bottomBar} />
      {p.nav.at.sheet && <MSheets {...p} sheet={p.nav.at.sheet} t={sheetThread} />}
      {p.overlay}
    </div>
  );
}

/** V0.goals-client: a goal's page, the same component as the desktop's pane under the phone's header. */
function MGoal(p: PhoneProps & { id: string }) {
  const [renaming, setRenaming] = useState(false);
  const g = useGoals().goals.find((x) => x.id === p.id);
  return (
    <div class="m-screen m-goal">
      <MHeader onBack={p.nav.back} title="Goal" right={g && <GoalMenu g={g} onRename={() => setRenaming(true)} />} />
      {g ? <GoalBody phone g={g} threads={p.store.threads} projects={p.store.projects} now={p.now} commands={p.commands} renaming={renaming} onRenamed={() => setRenaming(false)} /> : <div class="m-empty">{p.store.loaded ? "This goal is not here anymore." : "Loading…"}</div>}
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
  const n = p.inbox.moves.length;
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
  const api = useApi();
  const live = useLive(p);
  const listRef = useRef<HTMLDivElement>(null);
  const [active, setActive] = useState<SectionKey | null>("needs");
  const [iosDismissed, setIosDismissed] = useState(() => storedGet(STORAGE_IOS) === "1");
  const showIos = p.device.ios && !p.device.standalone && !iosDismissed;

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
  // Decision 0049 (Pillar 2.3): surface combined attention badge (changesNeeds + settingsCount) on Phone's More trigger.
  const changesNeeds = needsCount(p.store.threads);
  const settingsNeeds = useSettingsEntry().count;
  const moreNeeds = changesNeeds + settingsNeeds;
  const moreLabel = [moreNeeds ? `More, ${moreNeeds} need you` : "More", train ? trainMark(train, p.store.hostList.length > 1) : ""].filter(Boolean).join(". ");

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
            <BrandMark size={28} lit={p.inbox.moves.length > 0} />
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
          <LockMark on={p.store.readOnly} lock={p.store.lock} skew={p.store.clockOffset} phone />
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
          {/* V0.train-home, Decision 0049 (Pillar 2.3): the phone has no rail, so the rail's Changes + Settings attention
              counts and merge-train spinner surface on More. */}
          <button class="b44 mmore" onClick={() => p.nav.go({ ...p.nav.at, sheet: { kind: "menu" } })} aria-label={moreLabel}>
            {I.more}
            {train && <span class="dbn-spin rtrain" aria-hidden="true" />}
            {moreNeeds > 0 && (
              <Badge tone="neutral" class="m-mbdg">
                {stripCount(moreNeeds)}
              </Badge>
            )}
          </button>
        </div>
      )}
      {!p.list.selecting && (
        // V0.lens-quiet, Decision 0049 (Pillar 2.3): shared ScopeFilterBar (SectionLens + ProjectFilter + Host toggles).
        <ScopeFilterBar
          filter={p.filters}
          now={p.now}
          phone
          rowClass="m-lens"
          openProject={p.inbox.openProject}
          leading={<SectionLens sec={p.inbox.sec} yours={p.inbox.moves.length} active={active} fmt={stripCount} onJump={jump} />}
        />
      )}
      {!p.list.selecting && <InboxViewSwitch phone />}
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
            hosts={p.allHosts ?? p.store.hostList}
            projectCount={p.allProjects.length}
            phone
            onOpen={() => p.nav.go({ screen: { name: "settings", page: "hosts", focus: "overview" }, sheet: null })}
          />
        )}
        {!p.list.selecting && <FilterEmpty f={p.filters} cls="m-fempty" />}
        <InboxSections
          phone
          sec={p.inbox.sec}
          yours={p.inbox.moves.length}
          rows={p.inbox.rows}
          guest={p.inbox.guest}
          now={p.now}
          open={p.list.sectionOpen}
          expanded={p.list.expanded}
          selecting={p.list.selecting}
          onToggle={p.list.toggleSection}
          onExpand={p.list.onExpand}
          onSettleAll={(ids, sweep) => p.actions.settle(ids, true, undefined, sweep)}
          onRound={p.round.start}
          onOpenThread={(id) => p.nav.go({ screen: { name: "thread", id }, sheet: null })}
          renderRow={(t, { density, queue: a }) =>
            a ? (
              <div key={t.id} ref={a.attrs.ref} class={a.attrs.class || undefined} data-id={t.id}>
                <MRow t={t} {...mrowProps(p, live, t, api)} density="compact" lead={a.lead} />
              </div>
            ) : (
              <MRow key={t.id} t={t} {...mrowProps(p, live, t, api)} density={density} />
            )
          }
        />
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
  const api = useApi();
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
  // V0.goals-client: in Goals the hits are the inbox's own: a goal's row where its words match, else the threads.
  const folded = useGoals().view === "goals";
  const hits = !needle ? [] : (folded ? [...p.inbox.sec.pinned, ...SECTIONS.flatMap((x) => p.inbox.sec[x.key])] : all.filter((t) => matchesQuery(t, needle))).slice(0, 200);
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
          <MRow key={t.id} t={t} {...mrowProps(p, live, t, api)} density="compact" />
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
  const activeDockId = decision?.id ?? (dock && showsDecision(p.tab) ? `run:${dock.o.id}` : "");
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
  const [selectedPr, setSelectedPr] = useState<{ id: string; url: string } | null>(null);
  // V0.quiet-header: a PR picked in Details is the one the PR tab shows, over one picked before from the header
  useEffect(() => {
    setSelectedPr((prev) => resolveSelectedPr(prev, t.id, p.pr));
  }, [t.id, p.pr]);
  const cardOpen = !!activeDockId && !collapsed;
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
    if (!ok || p.open.fromRound()) return;
    const next = p.inbox.threads.needs.find((x) => x.id !== t.id);
    if (next) setNextOffer(next);
  };

  return (
    <div class={`m-screen m-thread${cardOpen ? " carding" : ""}`}>
      <div class="m-tth">
        <div class="m-tr1">
          <button class="b44" onClick={p.nav.back} aria-label={p.open.fromRound() ? "Back to your round" : "Back to the inbox"}>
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
          <DeskDetails
            phone
            t={t}
            profiles={p.profiles}
            projects={p.store.projects}
            multiHost={(p.store.hostList?.length ?? 0) > 1}
            events={p.open.events}
            now={p.now}
            run={(a, args) => void p.commands.run(a, [t.id], args)}
            onProject={() => p.nav.go({ ...p.nav.at, sheet: { kind: "project", ids: [t.id] } })}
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
          {threadTabs(t).map((k) => (
            <button key={k} class={p.tab === k ? "on" : ""} role="tab" aria-selected={p.tab === k} onClick={() => setTab(k)}>
              {tabLabel(t, k)}
            </button>
          ))}
        </div>
      </div>
      <ThreadNoticeSlot
        phone
        t={t}
        now={p.now}
        cardOpen={cardOpen}
        arrived={
          p.open.arrival && p.open.arrival.to === t.id
            ? {
                a: p.open.arrival,
                onBack: () => {
                  const from = p.open.arrival!.from;
                  p.open.setArrival(null);
                  p.nav.replace({ screen: { name: "thread", id: from }, sheet: null });
                },
                onDismiss: () => p.open.setArrival(null),
              }
            : null
        }
      />
      <ActivityBar key={t.id} steps={t.plan} tasks={t.tasks} running={t.running} now={p.now} events={p.open.events} cwd={t.cwd} />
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
        // V0.settle-request: settle, archive and snoozeUntilWait leave the open thread on phone as on desktop (U8)
        run={(a, args) => {
          if (a === "thread.settle") return p.actions.settle([t.id]);
          if (a === "thread.archive") return p.actions.archive([t.id]);
          if (a === "thread.snoozeUntilWait") return p.actions.snooze({ action: "thread.snoozeUntilWait", ids: [t.id], args: { rule: String(args?.rule) } });
          return p.commands.run(a, [t.id], args);
        }}
        send={(args) => p.commands.send(t.id, args)}
      />
      {decision && decision.kind === "ask" && p.open.card && p.open.card.decisionId === decision.id && (
        <MAsk d={decision} more={t.decisions.length - 1 + waitingRuns(t)} card={p.open.card} onCard={p.open.onCard} collapsed={collapsed} onCollapse={() => setCollapsed(!collapsed)} submit={() => p.open.submitAsk(decision).then(afterAnswer)} cancel={() => p.open.cancelAsk(decision)} hostId={t.hostId} />
      )}
      {decision && decision.kind !== "ask" && (
        <MAllow d={decision} more={t.decisions.length - 1 + waitingRuns(t)} t={t} host={t.host ?? ""} collapsed={collapsed} onCollapse={() => setCollapsed(!collapsed)} commit={(ok, change) => p.open.allow(decision, ok, change).then(afterAnswer)} onRefresh={(change) => void p.commands.run("change.refresh", [t.id], { change })} offer={ruleOffer(decision, recordOf(p.store.projects, t.projectId))} onRule={(shape, accept) => p.commands.run(RULE_SUGGEST_ACTION, [t.id], { id: t.projectId, shape, accept })} />
      )}
      {!decision && nextOffer && (
        <div class="m-abar">
          <Button
            variant="primary"
            class="m-bt p"
            onClick={() => {
              setNextOffer(null);
              p.open.setArrival(arrive({ id: t.id, title: t.title }, nextOffer.id, p.inbox.threads.needs.map((x) => x.id)));
              p.nav.replace({ screen: { name: "thread", id: nextOffer.id }, sheet: null });
            }}
          >
            <span class="ell">Next: {nextOffer.title} ›</span>
          </Button>
        </div>
      )}
      {/* V0.next-step-dock, Decision 0049 Pillar 4: required run request shares the collapsible docked ActionCard shell */}
      {!decision && dock && showsDecision(p.tab) && (
        <DockRun
          phone
          o={dock.o}
          t={t}
          host={t.host || undefined}
          more={dock.waiting - 1}
          collapsed={collapsed}
          onCollapse={() => setCollapsed(!collapsed)}
          onRun={(a, args) => void p.commands.run(a, [t.id], args)}
          onShow={(id) => showCard(id, p.tab, setTab)}
        />
      )}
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
          hideScheduled={!!decision}
          onCancelWait={(rule) => void p.commands.run("thread.cancelWait", [t.id], { rule })}
          onSnoozeWait={(rule) => p.actions.snooze({ action: "thread.snoozeUntilWait", ids: [t.id], args: { rule } })}
          onCancelWake={(rule) => void p.commands.run("thread.cancelWake", [t.id], { rule })}
          onCancelSettle={() => void p.commands.run("thread.unsettle", [t.id])}
        />
      )}
    </div>
  );
}
