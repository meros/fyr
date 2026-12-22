// Thread pane: header with chips and tabs, the tab bodies and the PR tab. The conversation, the agents strip, the
// decision card and the composer are their own modules (the rail direction (decision 0006)).

import type { AnswerMove } from "./arrived.ts";
import { PIN_ICON } from "./row-ui.tsx";
import { useApi } from "./api-context.ts";
import { useContext, useEffect, useMemo, useRef, useState } from "preact/hooks";
import { useLatest } from "./latest.ts";
import { SlideMark } from "./motion-ui.tsx";
import { BusyCommandsContext, isCommandBusy } from "./commands.ts";
import { stepTabIndex } from "./host-tabs.ts";
import type { Decision, PullRequest, Thread } from "./types/thread.ts";
import type { FyrEvent } from "./types/events.ts";
import { previewsOf } from "./conversation.ts";
import { currentDecision } from "./decode.ts";
import { StateChip } from "./state-chip.tsx";
import { ThreadHeavyChip, ThreadMeters } from "./thread-load-ui.tsx";
import { type CardState } from "./question.ts";
import { isAvailable, unavailableReason } from "./store.ts";
import { deskThreadMenu, type ThreadAction } from "./actions.ts";
import { entryForKey, menuEntries } from "./menu.ts";
import { MenuDrop, shouldStopMenuKey } from "./menu-ui.tsx";
import { type HostProfiles } from "./hosts.ts";
import { useHosts } from "./host-pick-ui.tsx";
import { useDirectory } from "./project-ui.tsx";
import { Filmstrip } from "./preview-ui.tsx";
import { LiveViewPanel, useOpenedWithView } from "./view-ui.tsx";
import { rememberTab } from "./desk-history.ts";
import { tabLabel, composerAnswers, defaultTab, showsDecision, threadTabs } from "./view.ts";
import { ChangesView } from "./changes-ui.tsx";
import { CiNotesScope } from "./ci-notes-ui.tsx";
import { ChangeList, useViewAction } from "./offers-ui.tsx";
import { DockRun, showCard } from "./runcard-ui.tsx";
import { dockRun, waitingRuns } from "./runcard.ts";
import { prForEffect, threadPrs } from "./offers.ts";
import { AttentionChip, DESKTOP_CHIPS } from "./thread-chips.tsx";
import { DeskDetails } from "./thread-details.tsx";
import { pickPr } from "./pr.ts";
import { PrView } from "./pr-ui.tsx";
import { ThreadNoticeSlot } from "./thread-notice-ui.tsx";
import { type AnswerField, sendFrom, Composer, type SendArgs } from "./composer.tsx";
import { ActivityBar } from "./activity-bar-ui.tsx";
import { DecisionCard } from "./decision-card.tsx";
import { ruleOffer, RULE_SUGGEST_ACTION } from "./approval.ts";
import { recordOf } from "./projects.ts";
import { useGoals } from "./app-goals.tsx";
import { Conversation } from "./conversation-ui.tsx";
import { Button, cx } from "./ui/index.ts";


interface ThreadPaneProps {
  /** U15: send the answers of the open question card */
  onSubmitAsk?(d: Decision): void;
  /** V0.ask-cancel: close the open question card without an answer */
  onCancelAsk?(d: Decision): void;
  thread: Thread;
  events: FyrEvent[] | undefined;
  /** slice 2b: each host's profiles; the thread's provider is its own host's */
  profiles: HostProfiles;
  card: CardState | null;
  answerField: AnswerField | null;
  onCard(fn: (cs: CardState) => CardState): void;
  onAllow(d: Decision, allow: boolean, change?: string): void;
  onRun(action: string, args?: Record<string, unknown>): unknown;
  onSnooze(): void;
  onSend(args: SendArgs): Promise<boolean>;
  onAtEnd(atEnd: boolean): void;
  onFocusZone(): void;
  /** Loads older events; absent when the start of the thread is loaded. */
  onEarlier?: () => unknown;
  /** server-adjusted clock, for elapsed times */
  now: number;
  /** Back to the inbox: the desktop closes the thread pane with it. */
  onBack?: () => void;
  /** V0.one-action-list: runs an entry of the ⋯ menu (actions.ts, the same dispatch as the row menu); absent: no ⋯ menu. */
  onAction?(a: ThreadAction): void;
  /** V0.arrived-from: an answer moved the owner here; the bar names the thread answered and leads back to it */
  arrived?: { a: AnswerMove; onBack(): void; onDismiss(): void };
  /** V0.quota-account-out: the other threads waiting on this thread's account, and Hand over (all: with them) */
  quotaPeers?: number;
  onHandover?(all: boolean): void;
}

/** A deep link `/?open=<id>&tab=pr` opens that tab on the desktop too. */
function urlTab(id: string): string | undefined {
  if (typeof location === "undefined") return undefined;
  const q = new URLSearchParams(location.search);
  const tab = q.get("tab");
  return q.get("open") === id && tab && ["view", "conv", "changes", "pr"].includes(tab) ? tab : undefined;
}

export function ThreadPane(p: ThreadPaneProps) {
  const t = p.thread;
  // #41: the tab is derived as on the phone: the one picked for this thread (or the deep link's), made valid by
  // defaultTab (no View without a view, no PR tab without a PR).
  const [pick, setPick] = useState<{ id: string; tab: string } | null>(null);
  const [selectedPr, setSelectedPr] = useState<{ id: string; url: string } | null>(null);
  const openedWithView = useOpenedWithView(t);
  const tab = defaultTab(t, pick?.id === t.id ? pick.tab : urlTab(t.id), openedWithView);
  const setTab = (tab: string) => {
    setPick({ id: t.id, tab });
    rememberTab(t.id, tab); // V0.145: Back to this thread shows this tab
  };
  useEffect(() => {
    setPick(null);
    setSelectedPr(null);
  }, [t.id]); // another thread opens on its own default
  const allPrs = threadPrs(t);
  const activePr = pickPr(allPrs, selectedPr?.id === t.id ? selectedPr.url : undefined, t.pr?.url);
  const openPr = (url: string) => {
    setSelectedPr({ id: t.id, url });
    setTab("pr");
  };
  const hs = useHosts();
  const dir = useDirectory();
  const decision = currentDecision(t);
  const dock = dockRun(t);
  const st = t.attention.state;
  const busyKeys = useContext(BusyCommandsContext);
  const retrying = isCommandBusy(busyKeys, "thread.retry", t.id);
  const pinning = isCommandBusy(busyKeys, "thread.pin", t.id) || isCommandBusy(busyKeys, "thread.unpin", t.id);
  const snoozing = isCommandBusy(busyKeys, "thread.snooze", t.id) || isCommandBusy(busyKeys, "thread.snoozeUntilWait", t.id);
  const settling = isCommandBusy(busyKeys, "thread.settle", t.id);
  const markingUnseen = isCommandBusy(busyKeys, "thread.markUnseen", t.id);
  const settleReason = unavailableReason(t, "thread.settle");
  const snoozeReason = unavailableReason(t, "thread.snooze");
  const goal = useGoals().of.get(t.id);
  const menuItems = deskThreadMenu(t, goal).map((item) =>
    item.id === "markUnseen" && markingUnseen ? { ...item, disabled: "Marking unseen…" } : item,
  );
  const tabsRef = useRef<HTMLDivElement>(null);
  const tabs = threadTabs(t);
  const onTabsKeyDown = (e: KeyboardEvent) => {
    const idx = tabs.indexOf(tab as (typeof tabs)[number]);
    const next = stepTabIndex(tabs.length, idx < 0 ? 0 : idx, e.key);
    if (next === null) return;
    e.preventDefault();
    e.stopPropagation();
    setTab(tabs[next]);
    tabsRef.current?.querySelectorAll<HTMLButtonElement>("[role=tab]")?.[next]?.focus();
  };
  return (
    <section class="th" onMouseDown={p.onFocusZone}>
      <div class="thh">
        <div class="tr">
          {p.onBack && (
            <Button class="btn back" onClick={p.onBack} aria-label="Back to the inbox">
              ‹
            </Button>
          )}
          <div class="tt" title={t.title}>
            {t.title || "Untitled"}
          </div>
          {/* V0.thread-load-header: CPU and memory with their last ten minutes; a press lists the processes */}
          <ThreadMeters t={t} />
          <div class="acts">
            {st === "failed" && (
              <Button class={cx("btn", retrying && "busy")} kbd={!retrying ? "r" : undefined} disabled={!isAvailable(t, "thread.retry") || retrying} aria-busy={retrying || undefined} title={retrying ? "Retrying…" : (unavailableReason(t, "thread.retry") ?? "Retry (r)")} onClick={() => p.onRun("thread.retry")}>
                {retrying ? "Retrying…" : "Retry"}
              </Button>
            )}
            {(() => {
              // V0.104: the owner's pin; the phone has it in the thread's ⋯ sheet.
              const act = t.pinnedAt ? "thread.unpin" : "thread.pin";
              const why = unavailableReason(t, act);
              return (
                <Button class={cx("btn pinb", t.pinnedAt && "on", pinning && "busy")} pressed={!!t.pinnedAt} aria-busy={pinning || undefined} aria-label={t.pinnedAt ? "Unpin" : "Pin"} disabled={!!why || pinning} title={pinning ? (t.pinnedAt ? "Unpinning…" : "Pinning…") : (why ?? (t.pinnedAt ? "Unpin" : "Pin: keep it on top of the list"))} onClick={() => p.onRun(act)}>
                  {PIN_ICON}
                </Button>
              );
            })()}
            <Button class={cx("btn", snoozing && "busy")} kbd={!snoozing ? "s" : undefined} disabled={!!snoozeReason || snoozing} aria-busy={snoozing || undefined} title={snoozing ? "Snoozing…" : (snoozeReason ?? "Snooze (s)")} onClick={p.onSnooze}>
              {snoozing ? "Snoozing…" : "Snooze"}
            </Button>
            <Button class={cx("btn", settling && "busy")} kbd={!settling ? "e" : undefined} disabled={!!settleReason || settling} aria-busy={settling || undefined} title={settling ? "Settling…" : (settleReason ?? (t.running ? "Settle now and stop the run (e)" : "Settle now (e)"))} onClick={() => p.onRun("thread.settle")}>
              {settling ? "Settling…" : "Settle"}
            </Button>
            {/* V0.one-action-list: the buttons above are DESK_HEADER_BUTTONS; the ⋯ menu holds the rest of the thread's actions */}
            {p.onAction && <ThreadMenu items={menuItems} onPick={p.onAction} />}
          </div>
        </div>
        <div class="chips">
          <StateChip t={t} />
          {/* V0.heavy-queue: its heavy job's state in the chip strip (matching phone .m-chips and V0.quiet-header), keeping the title row uncluttered */}
          <ThreadHeavyChip t={t} />
          {/* V0.quiet-header: the one chip that needs the owner (a PR that is ready or failing, a change that needs them,
              the host offline), or none; the same component as the phone's */}
          <AttentionChip t={t} look={DESKTOP_CHIPS} activePr={tab === "pr" ? activePr?.url : undefined} onOpenPr={openPr} onChanges={() => setTab("changes")} />
          {/* V0.quiet-header: the model and the project in one quiet line; a press opens the details (project, folder,
              agent, tokens, quota, every PR, issues, wake-up) as a popover, the phone's Details sheet as one component */}
          <DeskDetails
            t={t}
            profiles={p.profiles}
            projects={dir.projects}
            multiHost={hs.hosts.length > 1}
            events={p.events}
            now={p.now}
            run={p.onRun}
            onProject={() => dir.pickProject(t.id)}
            onOpenPr={openPr}
            onChanges={() => setTab("changes")}
            onShowPreviews={() => setTab("conv")}
          />
        </div>
        <div class="tabs" role="tablist" ref={tabsRef} onKeyDown={onTabsKeyDown}>
          <SlideMark under at={tab} />
          {tabs.map((k) => (
            <button key={k} type="button" class={tab === k ? "on" : ""} role="tab" aria-selected={tab === k} tabIndex={tab === k ? 0 : -1} onClick={() => setTab(k)}>
              {tabLabel(t, k)}
            </button>
          ))}
        </div>
      </div>
      <ThreadNoticeSlot t={t} now={p.now} arrived={p.arrived} />
      <ActivityBar key={t.id} steps={t.plan} tasks={t.tasks} running={t.running} now={p.now} events={p.events} cwd={t.cwd} />
      <ThreadTabBody
        t={t}
        tab={tab}
        setTab={setTab}
        prs={allPrs}
        activePr={activePr}
        onSelectPr={(url) => setSelectedPr({ id: t.id, url })}
        events={p.events}
        now={p.now}
        onAtEnd={p.onAtEnd}
        onEarlier={p.onEarlier}
        run={p.onRun}
        send={p.onSend}
      />
      {/* V0.next-step-dock: what waits on the owner stands in one dock; a question or approval first, then a Run card */}
      {showsDecision(tab) && !decision && dock && <DockRun o={dock.o} t={t} host={t.host || undefined} more={dock.waiting - 1} onRun={p.onRun} onShow={(id) => showCard(id, tab, setTab)} />}
      {showsDecision(tab) && decision && <DecisionCard d={decision} more={t.decisions.length - 1 + waitingRuns(t)} card={p.card} onCard={p.onCard} onAllow={p.onAllow} onRefresh={(change) => p.onRun("change.refresh", { change })} onSubmitAsk={p.onSubmitAsk} onCancelAsk={p.onCancelAsk} offer={ruleOffer(decision, recordOf(dir.projects, t.projectId))} onRule={(shape, accept) => p.onRun(RULE_SUGGEST_ACTION, { id: t.projectId, shape, accept })} pr={prForEffect(t, decision)} cwd={t.cwd} host={t.host || undefined} hostId={t.hostId} changes={t.changes} />}
      <Composer
        key={t.id}
        t={t}
        now={p.now}
        onSend={(a) => sendFrom(tab, a, p.onSend, setTab)}
        onInterrupt={(via) => p.onRun("thread.interrupt", { via })}
        onRestart={() => p.onRun("thread.restart")}
        answer={composerAnswers(tab) ? p.answerField : null}
        peers={p.quotaPeers}
        onHandover={p.onHandover}
        onCancelWait={(rule) => p.onRun("thread.cancelWait", { rule })}
        onSnoozeWait={(rule) => p.onRun("thread.snoozeUntilWait", { rule })}
        onCancelWake={(rule) => p.onRun("thread.cancelWake", { rule })}
        onCancelSettle={() => p.onRun("thread.unsettle")}
      />
    </section>
  );
}

interface ThreadTabBodyProps {
  t: Thread;
  /** from defaultTab */
  tab: string;
  setTab(tab: string): void;
  /** V0.multi-pr: non-dismissed PRs of the thread and the one shown in the PR tab */
  prs?: PullRequest[];
  activePr?: PullRequest | null;
  onSelectPr?(url: string): void;
  events: FyrEvent[] | undefined;
  now: number;
  onAtEnd(atEnd: boolean): void;
  /** Loads older events; absent when the start of the thread is loaded. */
  onEarlier?: () => unknown;
  /** a thread command on this thread */
  run(action: string, args?: Record<string, unknown>): unknown;
  send(args: SendArgs): Promise<boolean>;
  phone?: boolean;
}

/** #41: what a thread tab shows, the same on desktop and phone: View (V0.37), Conversation with its filmstrip
 *  (V0.19), Changes (V0.25, V0.59) and PR (V0.43, V0.multi-pr). */
export function ThreadTabBody({ t, tab, setTab, prs, activePr, onSelectPr, events, now, onAtEnd, onEarlier, run, send, phone }: ThreadTabBodyProps) {
  const api = useApi();
  const previews = useMemo(() => previewsOf(events ?? [], t.hostId, api), [api, events, t.hostId]);
  const viewAction = useViewAction(run, t.cwd);
  const prList = prs ?? threadPrs(t);
  const currentPr = activePr ?? pickPr(prList, undefined, t.pr?.url);
  const runLatest = useLatest(run);
  const sendLatest = useLatest(send);
  const onAtEndLatest = useLatest(onAtEnd);
  const onEarlierLatest = useLatest(onEarlier ?? (() => undefined));
  const hasEarlier = !!onEarlier;
  const stableOnEarlier = useMemo(() => (hasEarlier ? () => onEarlierLatest() : undefined), [hasEarlier, onEarlierLatest]);
  const outKey = `${t.outbox.map((o) => o.id).join(",")}|${(t.held ?? []).map((h) => h.id).join(",")}`;
  const outbox = useMemo(() => [...t.outbox.map((o) => o.id), ...(t.held ?? []).map((h) => h.id)], [outKey]); // eslint-disable-line react-hooks/exhaustive-deps
  const reads = t.conduct.reads;
  const delivery = useMemo(() => ({ cancel: async (messageId: string) => runLatest("thread.cancelMessage", { messageId }), resend: sendLatest, reads }), [runLatest, sendLatest, reads]);
  const cards = useMemo(() => ({ t, onRun: runLatest }), [t, runLatest]);
  const strip = useMemo(() => <Filmstrip cards={previews} threadRef={t.id} phone={phone} />, [previews, t.id, phone]);
  // Conversation only shows CatchUpBlock's "N min ago" label, which changes once per minute, not every 15 s tick.
  const nowMinute = Math.floor(now / 60_000) * 60_000;
  return (
    <>
      {tab === "view" && <LiveViewPanel t={t} now={now} onPress={(text) => send({ text, from: "view" })} onAction={viewAction} />}
      {tab === "conv" && (
        <Conversation
          strip={strip}
          // V0.quota-account-out: a kept message is unread too, not read
          outbox={outbox}
          events={events}
          now={nowMinute}
          onAtEnd={onAtEndLatest}
          threadId={t.id}
          onEarlier={stableOnEarlier}
          cwd={t.cwd}
          host={t.hostId}
          delivery={delivery}
          cards={cards}
        />
      )}
      {tab === "changes" && (
        <div class="chtab">
          <ChangeList t={t} onRun={run} phone={phone} />
          <CiNotesScope changes={t.changes}>
            <ChangesView host={t.hostId} threadId={t.id} changes={t.changes} phone={phone} onSend={(text) => send({ text })} sendOff={unavailableReason(t, "thread.send")} />
          </CiNotesScope>
        </div>
      )}
      {tab === "pr" && (
        <PrTab
          t={t}
          prs={prList}
          pr={currentPr}
          onSelect={(url) => onSelectPr?.(url)}
          now={now}
          phone={phone}
          onSend={(text) => send({ text })}
          onDismiss={(url) => run("thread.dismissPR", { pr: url })}
          onChanges={() => setTab("changes")}
        />
      )}
    </>
  );
}

/** The thread ⋯ menu (V0.26): opens on click or Enter, arrows move, Esc closes and returns focus. V0.dialogs-review:
 *  its rows are the row menu's (menu-ui.tsx `MenuRows`, menu.ts `menuEntries`): one order, one look, a reason under
 *  an entry that is off, and a key shown beside an entry runs it while the menu is open. */
function ThreadMenu({ items, onPick }: { items: ThreadAction[]; onPick(a: ThreadAction): void }) {
  const [open, setOpen] = useState(false);
  const menuRef = useRef<HTMLDivElement>(null);
  const btn = useRef<HTMLButtonElement>(null);
  const entries = menuEntries(items);
  const run = (id: string) => {
    const a = items.find((x) => x.id === id);
    setOpen(false);
    if (a) onPick(a);
  };
  const onKey = (e: KeyboardEvent) => {
    if (!shouldStopMenuKey(open)) return;
    // The open menu owns its keys: the inbox shortcuts must not act while it is open.
    e.stopPropagation();
    const els = [...(menuRef.current?.querySelectorAll<HTMLElement>("[role=menuitem]:not([aria-disabled=true])") ?? [])];
    const i = els.indexOf(document.activeElement as HTMLElement);
    if (e.key === "Escape") {
      e.preventDefault();
      setOpen(false);
      btn.current?.focus();
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const n = els.length;
      els[(i + (e.key === "ArrowDown" ? 1 : n - 1) + n) % n]?.focus();
    } else if (e.key === "Tab") setOpen(false);
    else if (!e.metaKey && !e.ctrlKey && !e.altKey) {
      const it = entryForKey(entries, e.key);
      if (it) (e.preventDefault(), run(it.id));
    }
  };
  return (
    <div class="tmenu" onKeyDown={onKey}>
      <Button ref={btn} class="btn tmenu-b" aria-haspopup="menu" aria-expanded={open} aria-label="More actions" title="More actions" onClick={() => setOpen(!open)}>
        ⋯
      </Button>
      {open && <MenuDrop label="Thread actions" items={entries} anchor={btn} menuRef={menuRef} onPick={(it) => run(it.id)} onClose={() => setOpen(false)} onKeyDown={onKey} />}
    </div>
  );
}

/** The PR tab (V0.43, V0.multi-pr). */
function PrTab({ t, prs, pr, onSelect, now, onSend, onDismiss, onChanges, phone }: { t: Thread; prs: PullRequest[]; pr: PullRequest | null; onSelect(url: string): void; now: number; onSend(text: string): Promise<boolean>; onDismiss(url: string): unknown; onChanges(): void; phone?: boolean }) {
  if (!pr) return <div class="pane-note">No pull request is linked to this thread.</div>;
  return <PrView key={t.id} t={t} prs={prs} pr={pr} onSelect={onSelect} now={now} onSend={onSend} onDismiss={onDismiss} onChanges={onChanges} phone={phone} />;
}







