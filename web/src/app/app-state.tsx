// The shell's state: the store, the filters, search and quiet hours, the sections and rows the list draws, the active
// AppRoute, and the single modal stack. The first hook of the App in app.tsx; the others take what it returns.

import { storedGet, storedJson, storedSet } from "../state/prefs.ts";
import { strings } from "../api/decode.ts";
import { type Zone, readTheme, usePhone, useViewportVars, useStaticPage } from "./app-util.tsx";
import { readSkin, type SkinId } from "../ui/theme.ts";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { Thread } from "../state/types/thread.ts";
import { useApi } from "../api/api-context.ts";
import { useThreadCommands } from "../state/commands.ts";
import { SECTIONS, flatOrder, groupOf, isUnread, matchesQuery, restKey, rowKey, sections, queuedIds, unpinned, type Arrival, type SectionKey } from "../features/inbox/inbox-order.ts";
import { initialStore, type Store, viewOf, profilesByHost, hostOfThread } from "../state/store.ts";
import { UNDO_MS } from "../state/undo.ts";
import { placeOf, steadyThreads, stillRows, trackArrivals, type FinishHold, type RowPlace } from "../features/inbox/still-list.ts";
import { markListFilter, useListAnchor } from "../features/inbox/still-list-ui.ts";
import { SECTION_OPEN_KEY, UNFOLDED_KEY, decodeUnfolded, guestOf, hiddenWhy, markedRow, decodeSectionOpen, toggledFold } from "../features/inbox/selection.ts";
import { initialTracker, type SeenTracker } from "../state/seen.ts";
import { type AnswerMove, arrivalOnOpen } from "../features/inbox/arrived.ts";
import { type CardState } from "../features/thread/question.ts";
import { useModalStack } from "./dialog-state.ts";
import { SECTION_LIMIT, isOpen, type FilterView, type Theme } from "../features/inbox/inbox.tsx";
import { useSlotQueue } from "../features/inbox/slot-queue-ui.tsx";
import { pushEnv } from "../pwa/pwa.ts";
import { unsupportedReason, type PushStatus } from "../pwa/push.ts";
import { FILTER_KEY, findProject } from "../features/projects/projects.ts";
import { HIDDEN_KEY, applyHidden, hiddenCount, decodeHidden, NOTHING_HIDDEN, type Hidden } from "../state/hidden.ts";
import { applyArchived, inboxThreads } from "../features/inbox/archived.ts";
import { HOSTS_OFF_KEY, activeFilters, applyFilters, clickHost, filterEmpty, hostKey, type FilterSel } from "../features/inbox/filters.ts";
import { finishCovers, finishing, yourMoves } from "../features/round/round.ts";
import { admitThread, isQuiet, nextQuietEnd, reachable } from "../features/snooze-quiet/quiet.ts";
import { initialEntries, type Nav } from "./nav.ts";
import { HOME_ROUTE, parseRoute, type AppRoute } from "./route.ts";
import type { PageRef } from "../settings/settings-nav.ts";
import { PHONE_UNDO_MS } from "./mobile.ts";
import { threadOpened } from "./flush-pace.ts";
import { goalAskRows, goalMatches, goalRow, goalsByThread, goalsInView, openGoals } from "../features/goals/goals.ts";

const EMPTY_THREADS: Thread[] = [];

export function useAppState() {
  // #41: every component reaches the host through ApiContext; a test can provide a fake Api.
  const api = useApi();
  const [rawStore, setStore] = useState<Store>(initialStore);
  // Slice 2b: the store keeps each host's state; the lists the screens draw are selectors over the hosts (store.ts viewOf).
  const fullStore = useMemo(() => viewOf(rawStore), [rawStore]);
  const rawRef = useRef(rawStore);
  rawRef.current = rawStore;
  /** The host whose state has the thread (hidden ones too: Settings and an undo act on them); none for one not kept. */
  const hostOfId = (id: string) => hostOfThread(rawRef.current, id);
  // V0.207: what this device hides is gone from `store`, so every list on both fronts follows. Settings and the cache
  // read `fullStore`.
  const [deviceHidden, setHiddenState] = useState<Hidden>(() => storedJson(HIDDEN_KEY, decodeHidden, NOTHING_HIDDEN));
  const setHidden = (h: Hidden) => {
    setHiddenState(h);
    storedSet(HIDDEN_KEY, hiddenCount(h) ? JSON.stringify(h) : null);
  };
  // V0.project-archive: an archived project leaves every list too (pickers, filter); Settings lists it from fullStore.
  const store = useMemo(() => applyHidden(applyArchived(fullStore), deviceHidden), [fullStore, deviceHidden]);
  const threadsRef = useRef(store.threads);
  threadsRef.current = store.threads;
  /** Slice 2b: each host's profiles by install id; a thread's or a project's are its own host's. */
  const byHost = profilesByHost(rawStore);
  // Phone (design/mobile): screens and sheets are history entries.
  const phone = usePhone();
  const phoneRef = useRef(phone);
  phoneRef.current = phone;
  useViewportVars(phone);
  // Decision 0049 (Pillar 2): one discriminated AppRoute (`home | thread | changes | settings`) replaces desktop's
  // four independent main-pane state variables (`view`, `board`, `gatedThread` branch, `dialog === "settings"`).
  const [route, setRoute] = useState<AppRoute>(() => (phone ? HOME_ROUTE : parseRoute(typeof location !== "undefined" ? location.search : "")));
  const lastSettingsAtRef = useRef<PageRef>(route.kind === "settings" ? route.at : { page: "providers" });
  if (route.kind === "settings") lastSettingsAtRef.current = route.at;
  // V0.109: the list keeps no cursor of its own. The marked row is the open thread; with nothing open, the last one.
  const [lastOpen, setLastOpen] = useState<string | null>(() => (route.kind === "thread" || route.kind === "goal" ? route.id : null));
  const marked = markedRow(route.kind === "thread" || route.kind === "goal" ? route.id : null, lastOpen);
  const [zone, setZone] = useState<Zone>(() => (route.kind === "thread" ? "thread" : "list"));
  const [picked, setPicked] = useState<Set<string>>(new Set());
  // Decision 0049 (Pillar 2.2): single modal stack for `new`, `snooze`, `picker`, `handover`, `folderPicker`, `confirm`, `merge`.
  const modalStack = useModalStack();
  const [tracker, setTracker] = useState<SeenTracker>(initialTracker);
  const [cards, setCards] = useState<Record<string, CardState>>({});
  // V0.186: the owner's folds, kept per device; a reload (a new build does one by itself) must not undo them.
  // V0.fold-stored-at-press: the fold is stored in the press itself, not in an effect after the next paint.
  const [rawSectionOpen, setSectionOpenState] = useState<Partial<Record<SectionKey, boolean>>>(() => storedJson(SECTION_OPEN_KEY, decodeSectionOpen, {}));
  const sectionOpenRef = useRef(rawSectionOpen);
  const setSectionOpen = useMemo(
    () => (u: Partial<Record<SectionKey, boolean>> | ((o: Partial<Record<SectionKey, boolean>>) => Partial<Record<SectionKey, boolean>>)) => {
      const next = typeof u === "function" ? u(sectionOpenRef.current) : u;
      sectionOpenRef.current = next;
      storedSet(SECTION_OPEN_KEY, JSON.stringify(next));
      setSectionOpenState(next);
    },
    [],
  );
  // V0.workspace-section: the workspaces the owner unfolded; stored in the press, as the sections' folds are.
  const [unfolded, setUnfolded] = useState<ReadonlySet<string>>(() => storedJson(UNFOLDED_KEY, decodeUnfolded, new Set<string>()));
  const unfoldedRef = useRef(unfolded);
  const toggleFold = useMemo(
    () => (key: string) => {
      markListFilter();
      const next = toggledFold(unfoldedRef.current, key);
      unfoldedRef.current = next;
      storedSet(UNFOLDED_KEY, next.size ? JSON.stringify([...next]) : null);
      setUnfolded(next);
    },
    [],
  );
  const [query, setQueryState] = useState("");
  // V0.list-motion (7): a search, a project or a host chip changes who is in the list; the list plays it as a filter.
  const setQuery = (q: string) => (markListFilter(), setQueryState(q));
  const [help, setHelp] = useState(false);
  const searchRef = useRef<HTMLInputElement>(null);
  const [expanded, setExpanded] = useState<Partial<Record<SectionKey, boolean>>>({});
  const [theme, setTheme] = useState<Theme>(readTheme);
  const [skin, setSkin] = useState<SkinId>(readSkin);
  const [tick, setTick] = useState(Date.now());
  const [inText, setInText] = useState(false);
  useStaticPage();
  // U8: Undo of a settle or archive that left the open thread on a phone reopens it.
  const reopenRef = useRef<string | null>(null);
  const navGoRef = useRef<(n: Nav) => void>(() => {});
  const goalOf = useMemo(() => goalsByThread(store.goals), [store.goals]);
  // A goal whose threads all went with an archived project is put away with them (V0.project-archive).
  const goalsOpen = useMemo(
    () =>
      openGoals(store.goals).filter((g) => {
        const held = g.threads.flatMap((id) => store.threads[id] ?? []);
        return !held.length || held.some((t) => !t.shelvedAt);
      }),
    [store.goals, store.threads],
  );
  // V0.207: the row the owner just marked seen or unseen goes where that puts it: it no longer keeps its place.
  const [freed, setFreed] = useState<string | null>(null);
  useEffect(() => setFreed(null), [marked]);
  const cmds = useThreadCommands({
    onRun: (action, ids) => {
      if ((action === "thread.markSeen" || action === "thread.markUnseen") && ids.length === 1) setFreed(ids[0]);
    },
    undoMs: phone ? PHONE_UNDO_MS : UNDO_MS,
    hostIdOf: (id) => hostOfId(id),
    onUndone: (entry, ok) => {
      const back = reopenRef.current;
      reopenRef.current = null;
      if (ok && back && phoneRef.current && entry.threadIds.includes(back)) navGoRef.current({ screen: { name: "thread", id: back }, sheet: null });
    },
  });
  const { toast } = cmds;
  // V0.round: the open thread when it was opened from the round; leaving it goes back to the round.
  const roundFromRef = useRef<string | null>(null);
  /** V0.goals-client: the open thread was opened from this goal's page; leaving it goes back there. */
  const goalFromRef = useRef<{ thread: string; goal: string } | null>(null);
  const [nav, setNav] = useState<Nav>(() => initialEntries(location.search).at(-1)!);
  const [selecting, setSelecting] = useState(false);
  // PWA (SPEC V0.15): push bell, install prompt, and a thread to open from a notification tap.
  const [pushSt, setPushSt] = useState<PushStatus>("unsupported");
  const [canInstall, setCanInstall] = useState(false);
  const [pendingOpen, setPendingOpen] = useState<string | null>(null);
  const env = useMemo(() => pushEnv(), []);
  const pushReason = unsupportedReason(env);

  const now = tick + store.clockOffset;
  // The project filter (V0.23), remembered per device.
  const [projectFilter, setProjectFilterState] = useState<string | null>(() => storedGet(FILTER_KEY));
  const setProjectFilter = (id: string | null) => {
    markListFilter();
    setProjectFilterState(id);
    storedSet(FILTER_KEY, id || null);
  };
  // V0.169: the hosts turned off, remembered per device beside the project filter.
  const [hostsOff, setHostsOffState] = useState<string[]>(() => storedJson(HOSTS_OFF_KEY, strings, []));
  const setHostsOff = (keys: string[]) => {
    markListFilter();
    setHostsOffState(keys);
    storedSet(HOSTS_OFF_KEY, keys.length ? JSON.stringify(keys) : null);
  };
  // V0.46: quiet hours. One timer to the nearest quietUntil re-renders when a window ends.
  const [quietClock, setQuietClock] = useState(0);
  useEffect(() => {
    const next = nextQuietEnd(store.threads, store.projects, Date.now() + store.clockOffset);
    if (next === null) return;
    const t = setTimeout(() => setQuietClock((n) => n + 1), Math.min(next - (Date.now() + store.clockOffset) + 250, 2 ** 31 - 1));
    return () => clearTimeout(t);
  }, [store.threads, store.projects, store.clockOffset, quietClock]);
  // Decision 0034: the filter may name any member of a linked project; the list knows the project by one id.
  const filterProject = findProject(store.projects, projectFilter);
  const filterId = filterProject?.id ?? projectFilter;
  const filterOn = !!filterProject;
  // V0.calm-5x: when filtering to a specific project, expand active sections that were only collapsed by default
  // (respecting explicit user folds `false` and keeping Snoozed/Settled folded) so picking a project shows its threads.
  const sectionOpen = useMemo<Partial<Record<SectionKey, boolean>>>(
    () => (!filterOn ? rawSectionOpen : { stopped: true, seen: true, working: true, ...rawSectionOpen }),
    [filterOn, rawSectionOpen],
  );
  // V0.207: a hidden host or project is no filter value: it would leave a chip behind.
  const filterSel = useMemo<FilterSel>(() => {
    const gone = (key: string) => fullStore.hostList.some((h) => hostKey(h) === key) && !store.hostList.some((h) => hostKey(h) === key);
    const projectGone = !!findProject(fullStore.projects, projectFilter) && !filterOn;
    return { hostsOff: hostsOff.filter((n) => !gone(n)), project: projectGone ? null : projectFilter || null };
  }, [hostsOff, projectFilter, fullStore.hostList, fullStore.projects, store.hostList, filterOn]);
  // V0.finish-debounce: a thread that just stopped working stays in Moving a few seconds before the list shows it finished.
  const [holdClock, setHoldClock] = useState(0);
  const holdRef = useRef<{ holds: Record<string, FinishHold>; last: Record<string, Thread> | null }>({ holds: {}, last: null });
  /* eslint-disable react-hooks/exhaustive-deps -- holdClock is the timer that re-evaluates the holds against Date.now(); the memo does not read it */
  const steady = useMemo(() => {
    const r = steadyThreads(holdRef.current.holds, holdRef.current.last, store.threads, Date.now());
    holdRef.current = { holds: r.holds, last: store.threads };
    return r;
  }, [store.threads, holdClock]);
  /* eslint-enable react-hooks/exhaustive-deps */
  useEffect(() => {
    if (steady.next === null) return;
    const t = setTimeout(() => setHoldClock((n) => n + 1), Math.max(0, steady.next - Date.now()) + 50);
    return () => clearTimeout(t);
  }, [steady.next]);
  /** V0.workspace-section: each open workspace's fixed row. */
  const goalRows = useMemo<Record<string, Thread>>(() => Object.fromEntries(goalsOpen.map((g) => [g.id, goalRow(g, steady.threads)])), [goalsOpen, steady.threads]);
  // V0.project-archive: a thread shelved with its archived project is out of the inbox, its counts and search.
  const listThreads = useMemo(() => inboxThreads(steady.threads, fullStore.projects), [steady.threads, fullStore.projects]);
  // V0.134, V0.workspace-ux: host AND project (Link-aware; keeps cross-project Leads of workspaces including project P).
  const filtered = useMemo(() => applyFilters(listThreads, filterSel, store.projects, goalsOpen), [listThreads, store.projects, filterSel, goalsOpen]);
  // What search and the filter may reach: no quiet threads (V0.114).
  // eslint-disable-next-line react-hooks/exhaustive-deps -- quietClock is the timer that re-evaluates the quiet hours against Date.now(); the memo does not read it
  const searchable = useMemo(() => reachable(filtered, Date.now() + store.clockOffset), [filtered, quietClock, store.clockOffset]);
  // V0.ai-search: what AI search reads, in the list's order. Built only while searching (or on the phone's Search screen)
  // so idle SSE flushes never pay for a second full sort of every thread.
  const searchNeeded = !!query.trim() || (phone && nav.screen.name === "search");
  const searchList = useMemo(() => {
    if (!searchNeeded) return EMPTY_THREADS;
    const sec = sections(searchable);
    return SECTIONS.flatMap((s) => sec[s.key]);
  }, [searchable, searchNeeded]);
  // V0.114: search hits the lock leaves out, so the search says why.
  const quietHits = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q || filtered === searchable) return 0;
    let n = 0;
    for (const id in filtered) if (!searchable[id] && matchesQuery(filtered[id], q)) n++;
    return n;
  }, [filtered, searchable, query]);
  const found = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return searchable;
    const out: Record<string, Thread> = {};
    for (const id in searchable) {
      const t = searchable[id];
      if (matchesQuery(t, q)) out[t.id] = t;
    }
    return out;
  }, [searchable, query]);
  /** V0.workspace-section: the workspaces the list shows; a search leaves those whose words match. */
  const foldScope = useMemo(() => ({ project: filterSel.project ? filterId : null, projects: store.projects, hostsOff: filterSel.hostsOff }), [filterSel.project, filterSel.hostsOff, filterId, store.projects]);
  const inView = useMemo(() => goalsInView(searchable, goalsOpen, listThreads, foldScope), [searchable, goalsOpen, listThreads, foldScope]);
  const hits = useMemo(() => {
    const q = query.trim();
    return q ? inView.filter((g) => goalMatches(g, q)) : inView;
  }, [inView, query]);
  /** What the workspaces in view ask of their own (Close, a check), and those of them the list draws. */
  const askRows = useMemo(() => (inView.length ? goalAskRows(inView) : EMPTY_THREADS), [inView]);
  const asks = useMemo(() => (hits === inView ? askRows : goalAskRows(hits)), [hits, inView, askRows]);
  /** The threads of the list: what the search found, and behind a workspace it found its other threads. */
  const listThreadsShown = useMemo(() => {
    if (found === searchable || !hits.length) return found;
    const out = { ...found };
    for (const g of hits) for (const id of g.threads) if (searchable[id]) out[id] = searchable[id];
    return out;
  }, [found, searchable, hits]);
  /** The rows: the threads, with each workspace's fixed row and what it asks. `sections` draws its threads under it. */
  const shown = useMemo(() => {
    if (!hits.length) return listThreadsShown;
    const out = { ...listThreadsShown };
    for (const g of hits) if (goalRows[g.id]) out[g.id] = goalRows[g.id];
    for (const t of asks) out[rowKey(t)] = t;
    return out;
  }, [listThreadsShown, hits, goalRows, asks]);
  const grouping = useMemo(() => {
    const finish = finishing(asks);
    const covered = new Set<string>();
    if (finish.size) for (const id in listThreadsShown) if (finishCovers(listThreadsShown[id], goalOf, finish)) covered.add(id);
    return { covered, ...(found === searchable ? {} : { lone: new Set(Object.keys(found)) }) };
  }, [asks, listThreadsShown, goalOf, found, searchable]);
  const queue = useSlotQueue(); // V0.137
  // V0.queue-in-moving: the queued threads are in Moving; a new Set only when who is queued changes, not on each poll
  const queuedKey = [...queuedIds(queue)].sort().join(" ");
  const queued = useMemo(() => new Set(queuedKey ? queuedKey.split(" ") : []), [queuedKey]);
  const arrivalsRef = useRef<Record<string, Arrival>>({});
  // eslint-disable-next-line react-hooks/exhaustive-deps -- arrivals advance only when the listed threads or the queued ones change
  const arrivals = useMemo(() => (arrivalsRef.current = trackArrivals(arrivalsRef.current, askRows.length ? { ...listThreads, ...Object.fromEntries(askRows.map((t) => [t.id, t])) } : listThreads, Date.now() + store.clockOffset, queued)), [listThreads, askRows, queued]);
  const sec = useMemo(() => sections(shown, queue, arrivals, grouping), [shown, queue, arrivals, grouping]);
  /** The threads in their sections, for what asks about threads and not rows: the status screen, the round, n/N. */
  const secThreads = useMemo(() => {
    if (!hits.length) return sec;
    const out = { ...listThreadsShown };
    for (const t of asks) out[rowKey(t)] = t;
    return sections(out, queue, arrivals);
  }, [hits, listThreadsShown, asks, sec, queue, arrivals]);
  /** V0.one-needs-count: what waits for the owner; its length is the one number every place shows. */
  const moves = useMemo(() => yourMoves(secThreads.needs, goalOf), [secThreads, goalOf]);
  // V0.134, V0.169: the host and project filters, shared by Inbox and ChangesBoard on both fronts.
  /* eslint-disable react-hooks/exhaustive-deps -- quietClock is the timer that re-evaluates the quiet hours against Date.now(); the memo does not read it */
  const filterView = useMemo<FilterView>(() => {
    const chips = activeFilters({ threads: store.threads, projects: store.projects, hosts: store.hostList, sel: filterSel, open: sectionOpen, now: Date.now() + store.clockOffset, goals: goalsOpen });
    const locked = !!filterSel.project && chips.projects.some((c) => c.selected && isQuiet(c.project, Date.now() + store.clockOffset));
    const emptySource = inView.length ? { ...searchable, ...Object.fromEntries(inView.map((g) => [g.id, goalRows[g.id]])) } : searchable;
    return {
      ...chips,
      sel: filterSel,
      toggleHost: (key) => setHostsOff(clickHost(filterSel.hostsOff, chips.hosts, key)),
      setProject: setProjectFilter,
      clear: () => (setHostsOff([]), setProjectFilter(null)),
      // V0.114: a locked quiet project shows its gate instead.
      empty: locked ? null : filterEmpty(emptySource, filterSel, sectionOpen),
    };
  }, [store.threads, store.projects, store.hostList, filterSel, sectionOpen, searchable, quietClock, store.clockOffset, goalsOpen, inView, goalRows]);
  /* eslint-enable react-hooks/exhaustive-deps */
  const seenPeek = sectionOpen.seen === undefined ? unpinned(sec.seen).filter(isUnread).length : 0;
  const limits = useMemo(() => {
    const l: Partial<Record<SectionKey, number>> = {};
    for (const s of SECTIONS) {
      if (isOpen(s.key, sectionOpen)) l[s.key] = expanded[s.key] ? Infinity : SECTION_LIMIT[s.key];
      else if (s.key === "seen" && sectionOpen.seen === undefined) l.seen = seenPeek;
      else l[s.key] = 0;
    }
    return l;
  }, [expanded, sectionOpen, seenPeek]);
  // V0.114: a quiet thread does not open until its quiet is lifted, whatever path opened it.
  const admittedRef = useRef<string | null>(null);
  const wantId = phone ? (nav.screen.name === "thread" ? nav.screen.id : null) : (route.kind === "thread" ? route.id : null);
  // V0.fast-thread-switch: the thread that opens draws before the stream's waiting updates.
  const openedRef = useRef<string | null>(null);
  if (openedRef.current !== wantId) {
    openedRef.current = wantId;
    if (wantId) threadOpened();
  }
  const gate = admitThread(admittedRef.current, wantId, wantId ? store.threads[wantId] : undefined, Date.now() + store.clockOffset);
  const gatedRef = useRef(false);
  gatedRef.current = gate.gated;
  admittedRef.current = gate.admitted;
  const gatedThread = gate.gated && wantId ? store.threads[wantId] : undefined;
  // V0.arrived-from: after an answer moved the owner on, the next thread says where they came from until they leave it.
  const [arrival, setArrival] = useState<AnswerMove | null>(null);
  useEffect(() => setArrival((a) => arrivalOnOpen(a, wantId)), [wantId]);
  const arrivedHere = arrival && arrival.to === wantId ? arrival : null;
  // V0.192: the current thread punches through what hides it.
  const sel = marked;
  const current = sel ? (listThreads[sel] ?? goalRows[sel]) : undefined;
  const reach = (t: Thread): boolean => {
    const now = Date.now() + store.clockOffset;
    return t.goal ? t.goal.threads.some((id) => listThreads[id] && reachable({ [id]: listThreads[id] }, now)[id]) : !!reachable({ [t.id]: t }, now)[t.id];
  };
  const hidden = phone ? null : hiddenWhy(current, { shown, filtered: current?.goal && goalsInView(filtered, [current.goal], listThreads).length ? { [current.id]: current } : filtered, query, allowed: !!current && (gate.admitted === marked || reach(current)) });
  const listed = useMemo(() => (hidden && current ? { ...shown, [current.id]: current } : shown), [shown, hidden, current]);
  const rows = useMemo(() => (listed === shown ? sec : sections(listed, queue, arrivals, grouping)), [listed, shown, sec, queue, arrivals, grouping]);
  const placeRef = useRef<RowPlace | null>(null);
  if (placeRef.current?.id !== sel) placeRef.current = placeOf(rows, sel);
  const place = phone || placeRef.current?.id === freed ? null : placeRef.current;
  const guest = useMemo(() => guestOf(rows, sel, hidden, sectionOpen, phone, unfolded), [rows, sel, hidden, sectionOpen, phone, unfolded]);
  const order = useMemo(() => flatOrder(sec, limits, unfolded), [sec, limits, unfolded]);
  const listSig = useMemo(() => {
    const groups = Object.values(rows.groups).map((g) => `${g.rest.length}/${g.yours}/${g.pinned.length}/${g.members.length}`);
    return `${flatOrder(rows, limits, unfolded).join(" ")}|${SECTIONS.map((s) => sec[s.key].length).join(" ")}|${sec.pinned.length}|${groups.join(" ")}`;
  }, [rows, limits, sec, unfolded]);
  /** The band, or the workspace's row or finished line, that a row which is not drawn went into (V0.list-motion). */
  const bandOf = useMemo(() => {
    const at = new Map<string, string>();
    for (const s of SECTIONS) for (const t of rows[s.key]) at.set(rowKey(t), `sec:${s.key}`);
    return (id: string) => {
      const g = groupOf(rows, id);
      if (!g) return at.get(id) ?? null;
      if (!isOpen("workspaces", sectionOpen)) return "sec:workspaces";
      return g.rest && unfolded.has(g.goal) && !unfolded.has(restKey(g.goal)) ? `wsr:${g.goal}` : `row:${g.goal}`;
    };
  }, [rows, sectionOpen, unfolded]);
  useListAnchor(listSig, sel, bandOf);
  const allRows = useMemo(() => flatOrder(rows), [rows]);
  const walkRows = useMemo(() => (place ? flatOrder(stillRows(rows, place)) : allRows), [rows, place, allRows]);
  const openThreadId = wantId && !gate.gated ? wantId : null;
  const viewThread = openThreadId ? store.threads[openThreadId] : undefined;

  return {
    api,
    rawStore,
    setStore,
    fullStore,
    hostOfId,
    deviceHidden,
    setHidden,
    store,
    threadsRef,
    byHost,
    route,
    setRoute,
    lastSettingsAtRef,
    setLastOpen,
    sel,
    selRow: current,
    goalOf,
    unfolded,
    toggleFold,
    askRows,
    secThreads,
    moves,
    zone,
    setZone,
    picked,
    setPicked,
    modalStack,
    tracker,
    setTracker,
    cards,
    setCards,
    sectionOpen,
    setSectionOpen,
    query,
    setQuery,
    help,
    setHelp,
    searchRef,
    expanded,
    setExpanded,
    theme,
    setTheme,
    skin,
    setSkin,
    tick,
    setTick,
    inText,
    setInText,
    phone,
    phoneRef,
    reopenRef,
    navGoRef,
    cmds,
    toast,
    nav,
    setNav,
    selecting,
    setSelecting,
    pushSt,
    setPushSt,
    canInstall,
    setCanInstall,
    pendingOpen,
    setPendingOpen,
    env,
    pushReason,
    now,
    projectFilter,
    setProjectFilterState,
    setProjectFilter,
    setHostsOffState,
    filterId,
    filterOn,
    filtered,
    searchable,
    searchList,
    quietHits,
    queue,
    sec,
    filterView,
    limits,
    gate,
    gatedRef,
    gatedThread,
    arrival,
    setArrival,
    arrivedHere,
    hidden,
    listed,
    rows,
    guest,
    order,
    walkRows,
    openThreadId,
    viewThread,
    roundFromRef,
    goalFromRef,
  };
}
