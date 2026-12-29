// The connection to the hosts: their events, the first selection, the device cache, the earlier pages of a timeline
// and the push settings this device sends. A hook of the App in app.tsx; it takes and returns plain objects.

import { browserStorage, sessionStore, storedGet, storedJson, storedSet } from "../state/prefs.ts";
import { strings } from "../api/decode.ts";
import { applyTheme, params, PAGE, idle } from "./app-util.tsx";
import { applySkin, syncThemeColor } from "../ui/theme.ts";
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  applySnapshot,
  liveEvent,
  mergeEvents,
  openTimeline,
  resumeSeq,
  resumed,
  setConn,
  stillLoading,
  showConn,
  CONN_GRACE_MS,
  stateForCache,
  upsertThread,
  upsertThreads,
  upsertProject,
  setHosts,
  setProjectOrder,
  setProjectGroups,
  setGroupProviders,
  setProfiles,
  setDeploy,
  setStall,
  setTrains,
  setGoals,
  setStacks,
  setLiveSlots,
  type Store,
  applyThreadPatch,
  moveHostInStore,
  resolveRef,
} from "../state/store.ts";
import { moveHostKeys, moveRef, moveRefAll, rotations } from "../features/hosts/host-rotation.ts";
import { openView } from "../state/seen.ts";
import { clearSummaryNotifications, clearThreadNotification, syncPushHidden, syncPushPrefs, syncPushStatus, registerServiceWorker, watchInstall } from "../pwa/pwa.ts";
import { DEFAULT_PUSH_PREFS, PUSH_PREFS_KEY, decodePushPrefs, rememberOpen, takeOpen, type PushPrefs } from "../pwa/push.ts";
import { FILTER_KEY, projectRecords } from "../features/projects/projects.ts";
import { pushHiddenOf, type PushHidden } from "../state/hidden.ts";
import { HOSTS_OFF_KEY } from "../features/inbox/filters.ts";
import { deviceId, presenceTarget, shouldBeat, type BeatState } from "../features/hosts/presence.ts";
import { cache, cacheSaveDelay, mergeEventLists } from "../state/cache.ts";
import { AWAY_FLUSH_MS, isAway } from "./away.ts";
import { takeOpened } from "./flush-pace.ts";
import { PHONE_QUERY } from "../ui/motion-ui.tsx";
import { recordRoute } from "./desk-history.ts";
import { HOME_ROUTE } from "./route.ts";
import { workCount } from "../features/thread/markdown.ts";
import type { ThreadDTO } from "../state/types/thread.ts";
import type { useAppState } from "./app-state.tsx";
import type { useNavHistory } from "./app-history.tsx";

export function useConnection(c: Pick<ReturnType<typeof useAppState>, "api" | "rawStore" | "setStore" | "fullStore" | "hostOfId" | "deviceHidden" | "store" | "route" | "setRoute" | "setLastOpen" | "setZone" | "modalStack" | "setTracker" | "theme" | "skin" | "setTick" | "nav" | "pushSt" | "setPushSt" | "setCanInstall" | "setPendingOpen" | "setProjectFilterState" | "setHostsOffState" | "openThreadId"> & Pick<ReturnType<typeof useNavHistory>, "navReplace"> & { /** V0.round-question-context: thread whose timeline is read for a question card in the Round (never opens presence) */ roundAskThreadId?: string | null }) {
  const { api, rawStore, setStore, fullStore, hostOfId, deviceHidden, store, route, setRoute, setLastOpen, setZone, modalStack, setTracker, theme, skin, setTick, nav, pushSt, setPushSt, setCanInstall, setPendingOpen, setProjectFilterState, setHostsOffState, openThreadId, roundAskThreadId, navReplace } = c;
  const openThreadIdRef = useRef(openThreadId);
  openThreadIdRef.current = openThreadId;
  const timelineId = openThreadId ?? roundAskThreadId ?? null;
  const timelineIdRef = useRef(timelineId);
  timelineIdRef.current = timelineId;
  // ---- connection ----
  useEffect(() => {
    applyTheme(theme);
    if (theme !== "system" || typeof window.matchMedia !== "function") return;
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const onScheme = () => syncThemeColor();
    mq.addEventListener("change", onScheme);
    return () => mq.removeEventListener("change", onScheme);
  }, [theme]);

  useEffect(() => {
    applySkin(skin);
  }, [skin]);

  useEffect(() => {
    let alive = true;
    const stopSw = registerServiceWorker((id) => {
      rememberOpen(sessionStore(), id);
      setPendingOpen(id);
    });
    // A tap that arrived just before a reload for a new build (V0.15).
    const carried = takeOpen(sessionStore());
    if (carried) {
      rememberOpen(sessionStore(), carried);
      setPendingOpen(carried);
    }
    const stopInstall = watchInstall((can) => setCanInstall(can));
    // Reconcile with the host at start and whenever the app comes back to the foreground.
    void syncPushStatus(api).then((st) => alive && setPushSt(st));
    clearSummaryNotifications();
    const onVisible = () => {
      if (document.visibilityState === "visible") {
        void syncPushStatus(api).then((st) => alive && setPushSt(st));
        clearSummaryNotifications();
      }
    };
    document.addEventListener("visibilitychange", onVisible);
    // V0.38: stream messages are applied together so a burst of updates is one render, not one per message.
    // Urgent updates (live events, updates to the open thread, needs transitions, connection/project/host changes) flush
    // on the next animation frame (60 fps); background updates to non-open inbox threads coalesce over BG_FLUSH_MS
    // (180 ms, and yield briefly after a thread opens) so high-rate background traffic never starves thread switches or typing.
    // V0.idle-cpu: while the owner is away (the page hidden or its window without the focus), every AWAY_FLUSH_MS (5 s).
    const BG_FLUSH_MS = 180;
    const OPEN_YIELD_MS = 250;
    type QueueItem = { kind: "fn"; fn: (s: Store) => Store } | { kind: "threads"; list: ThreadDTO[] };
    let queue: QueueItem[] = [];
    let scheduled: "none" | "bg" | "raf" | "away" = "none";
    let flushTimer: ReturnType<typeof setTimeout> | null = null;
    let flushRaf: number | null = null;
    const cancelFlush = () => {
      if (flushTimer !== null) {
        clearTimeout(flushTimer);
        flushTimer = null;
      }
      if (flushRaf !== null) {
        if (typeof cancelAnimationFrame === "function") cancelAnimationFrame(flushRaf);
        flushRaf = null;
      }
      scheduled = "none";
    };
    const flush = () => {
      cancelFlush();
      if (!alive) {
        queue = [];
        return;
      }
      const items = queue;
      queue = [];
      if (!items.length) return;
      workCount("flushes");
      setStore((s) => {
        let acc = s;
        for (let i = 0; i < items.length; i++) {
          const it = items[i];
          acc = it.kind === "threads" ? upsertThreads(acc, it.list) : it.fn(acc);
        }
        return acc;
      });
    };
    const plan = (urgent: boolean) => {
      if (!alive) return;
      if (isAway(document) || typeof requestAnimationFrame !== "function") {
        if (scheduled === "away") return;
        cancelFlush();
        scheduled = "away";
        flushTimer = setTimeout(() => {
          flushTimer = null;
          flush();
        }, AWAY_FLUSH_MS);
        return;
      }
      if (urgent) {
        if (scheduled === "raf") return;
        cancelFlush();
        scheduled = "raf";
        flushRaf = requestAnimationFrame(frame);
        return;
      }
      if (scheduled === "raf" || scheduled === "bg") return;
      cancelFlush();
      scheduled = "bg";
      const delay = takeOpened() ? OPEN_YIELD_MS : BG_FLUSH_MS;
      flushTimer = setTimeout(() => {
        flushTimer = null;
        if (!alive) return;
        if (takeOpened()) {
          flushTimer = setTimeout(() => {
            flushTimer = null;
            flush();
          }, OPEN_YIELD_MS);
          return;
        }
        flush();
      }, delay);
    };
    /** A frame's flush, unless a thread opened since the last frame: this frame paints it, the next one flushes. */
    const frame = () => {
      flushRaf = null;
      if (!alive) return;
      if (takeOpened()) {
        flushRaf = requestAnimationFrame(frame);
        return;
      }
      flush();
    };
    const batch = (fn: (s: Store) => Store, urgent = true) => {
      if (!alive) return;
      queue.push({ kind: "fn", fn });
      plan(urgent);
    };
    const batchThread = (t: ThreadDTO, urgent: boolean) => {
      if (!alive) return;
      const tail = queue[queue.length - 1];
      if (tail && tail.kind === "threads") tail.list.push(t);
      else queue.push({ kind: "threads", list: [t] });
      plan(urgent);
    };
    // the owner comes back: what waited for the away timer is drawn now
    const onFocus = () => {
      if (queue.length) flush();
    };
    window.addEventListener("focus", onFocus);
    // V0.38: draw the device's copy at once (offline too); the network state replaces it. V0.api-http-only: read here,
    // beside where it is saved, not in api.ts; every state the Api hands over comes from the network.
    let fromNetwork = false;
    // V0.stream-liveness: whether the screens show live, and the timer that ends a drop's grace
    let shownLive = false;
    let grace: ReturnType<typeof setTimeout> | undefined;
    if (api.cache)
      void cache.state().then((stored) => {
        if (alive && stored && !fromNetwork) (flush(), setStore((s) => applySnapshot(s, { ...stored, now: new Date().toISOString() }, Date.now())));
      });
    const isUrgentThread = (id: string, nextSection?: string): boolean => {
      if (id === openThreadIdRef.current || id === timelineIdRef.current) return true;
      if (nextSection !== "needs") return false;
      // Only flush immediately when a thread ENTERS Your move (or is brand new in Your move), not on routine
      // activity/rev bumps of a thread already sitting in Your move.
      const hosts = rawRef.current.hosts;
      for (const h in hosts) {
        const cur = hosts[h as keyof typeof hosts].threads[id];
        if (cur) return cur.attention.section !== "needs";
      }
      return true;
    };
    api.start({
      state: (dto) => {
        fromNetwork = true;
        flush();
        if (alive) setStore((s) => applySnapshot(s, dto, Date.now()));
      },
      thread: (t) => {
        clearThreadNotification(t.id, t.attention.state);
        batchThread(t, isUrgentThread(t.id, t.attention.section));
      },
      // V0.38: a patch against our copy; when it does not fit, ask for the whole thread.
      threadPatch: (p) => {
        const att = (p.patch as { attention?: { state?: string; section?: string } }).attention;
        if (att?.state) clearThreadNotification(p.id, att.state);
        batch((s) => {
          const r = applyThreadPatch(s, p);
          if (r.needFull) queueMicrotask(() => void api.thread(p.host, p.id).then((t) => alive && t && setStore((x) => upsertThread(x, t))));
          return r.store;
        }, isUrgentThread(p.id, att?.section));
      },
      event: (e) => {
        // Ignore events for timelines not kept in memory (store.liveEvent is a no-op for them) so background
        // stream chatter never forces an urgent rAF flush or breaks background coalescing.
        if (!rawRef.current.events[e.subject]) return;
        batch((s) => liveEvent(s, e), e.subject === timelineIdRef.current);
      },
      project: (p) => batch((s) => upsertProject(s, p)),
      projectOrder: (ids) => batch((s) => setProjectOrder(s, ids)),
      projectGroups: (gs) => batch((s) => setProjectGroups(s, gs)),
      groupProviders: (host, gp) => batch((s) => setGroupProviders(s, host, gp)),
      profiles: (host, ps) => batch((s) => setProfiles(s, host, ps)),
      deploy: (p) => batch((s) => setDeploy(s, p)),
      stall: (host, raw) => batch((s) => setStall(s, host, raw)),
      trains: (host, raw) => batch((s) => setTrains(s, host, raw)),
      goals: (host, raw) => batch((s) => setGoals(s, host, raw)),
      stacks: (host, raw) => batch((s) => setStacks(s, host, raw)),
      liveSlots: (host, raw) => batch((s) => setLiveSlots(s, host, raw)),
      hosts: (hs) => batch((s) => setHosts(s, hs)),
      hostMarks: (m) => batch((s) => ({ ...s, hostMarks: m })), // V0.171
      conn: (c) => {
        batch((s) => setConn(s, c));
        // V0.stream-liveness: the screens show a drop from live only once it lasts CONN_GRACE_MS (Store.connShown); back
        // to live, or a connection that was never live, shows at once.
        if (c === "live") {
          clearTimeout(grace);
          grace = undefined;
          shownLive = true;
          batch(showConn);
        } else if (!shownLive) batch(showConn);
        else if (grace === undefined)
          grace = setTimeout(() => {
            grace = undefined;
            if (!alive) return;
            shownLive = false;
            flush();
            setStore(showConn);
          }, CONN_GRACE_MS);
      },
    });
    const iv = setInterval(() => setTick(Date.now()), 15_000);
    return () => {
      alive = false;
      stopSw();
      stopInstall();
      cancelFlush();
      queue = [];
      clearInterval(iv);
      clearTimeout(grace);
      document.removeEventListener("visibilitychange", onVisible);
      window.removeEventListener("focus", onFocus);
      api.stop();
    };
  }, [api, setCanInstall, setPendingOpen, setPushSt, setStore, setTick]);

  // V0.owner-words: the screen's thread may come after the first draw; then its bare id is resolved again.
  const unknownScreen = nav.screen.name === "thread" && !store.threads[nav.screen.id] ? nav.screen.id : "";
  // A link names a record by the host's own id; once the records are here it names the ref (decision 0031 C12).
  /* eslint-disable react-hooks/exhaustive-deps -- re-resolves the screen's thread ref when the store loads or the screen's thread changes; nav, navReplace (new each render) and the store are read at that moment, so a store update alone replaces no history entry */
  useEffect(() => {
    if (!store.loaded) return;
    const s = nav.screen;
    if (s.name === "thread") {
      const r = resolveRef(Object.values(store.threads), s.id);
      if (r !== s.id) navReplace({ ...nav, screen: { ...s, id: r } });
    } else if (s.name === "settings" && s.page === "projects" && s.sub && s.sub !== "new" && !s.sub.startsWith("group/") && !s.sub.startsWith("stack/")) {
      const r = resolveRef(projectRecords(store.projects), s.sub);
      if (r !== s.sub) navReplace({ ...nav, screen: { ...s, sub: r } });
    }
  }, [store.loaded, unknownScreen && resolveRef(Object.values(store.threads), unknownScreen), nav.screen.name, "id" in nav.screen ? nav.screen.id : nav.screen.name === "settings" ? (nav.screen.sub ?? "") : ""]);
  /* eslint-enable react-hooks/exhaustive-deps */

  // The filters read again what a host's rotation moved.
  const rereadFilters = () => {
    setProjectFilterState(storedGet(FILTER_KEY));
    setHostsOffState(storedJson(HOSTS_OFF_KEY, strings, []));
  };
  // Decision 0031 2.1, 2.5: a host listed with a new id and the one it had (idWas): what the device keeps under the old
  // id moves to the new one (the keys, the stored timelines, the store, the thread on screen).
  const rotationKey = rotations(fullStore.hostList).map((r) => `${r.was}>${r.now}`).join(",");
  /* eslint-disable react-hooks/exhaustive-deps -- runs once per host-id rotation (rotationKey); nav, navReplace, rereadFilters and the host list are read at that moment, and the setters are stable */
  useEffect(() => {
    if (!rotationKey) return;
    const moves = rotations(fullStore.hostList);
    for (const { was, now } of moves) {
      if (moveHostKeys(browserStorage(), was, now)) rereadFilters();
      void cache.moveHost(was, now);
      setStore((s) => moveHostInStore(s, was, now));
      setRoute((r) => ((r.kind === "thread" || r.kind === "goal") && moveRef(r.id, was, now) !== r.id ? { ...r, id: moveRef(r.id, was, now) } : r));
      setLastOpen((id) => (id ? moveRef(id, was, now) : id));
    }
    // One replace for all the rotations: each one against the same stale `nav` would overwrite the one before.
    const sc = nav.screen;
    if (sc.name === "thread" || sc.name === "goal") {
      const id = moveRefAll(sc.id, moves);
      if (id !== sc.id) navReplace({ ...nav, screen: { ...sc, id } });
    } else if (sc.name === "settings" && sc.page === "projects" && sc.sub && sc.sub !== "new" && !sc.sub.startsWith("group/") && !sc.sub.startsWith("stack/")) {
      const sub = moveRefAll(sc.sub, moves);
      if (sub !== sc.sub) navReplace({ ...nav, screen: { ...sc, sub } });
    }
  }, [rotationKey]);
  /* eslint-enable react-hooks/exhaustive-deps */

  // Initial selection, ?open= ref resolution, history seeding, and ?dialog= for screenshots.
  const didInit = useRef(false);
  // V0.owner-words: a link to a thread this device has no copy of waits for it, instead of falling to Home. A move of the
  // owner's meanwhile stands: the link then opens nothing over it.
  const link = didInit.current ? null : params.get("open");
  const linked = link && store.loaded ? resolveRef(Object.values(store.threads), link) : "";
  const startRoute = useRef(route);
  /* eslint-disable react-hooks/exhaustive-deps -- the first open runs once, when the store first loads (didInit guards it); the threads are read at that moment and the setters are stable */
  useEffect(() => {
    if (!store.loaded || didInit.current) return;
    if (link && !store.threads[linked] && stillLoading(store) && route === startRoute.current) return;
    didInit.current = true;
    if (route !== startRoute.current) return;
    const isPhone = typeof window.matchMedia === "function" && window.matchMedia(PHONE_QUERY).matches;
    const want = params.get("open") ? resolveRef(Object.values(store.threads), params.get("open")!) : null;
    const first = want && store.threads[want] ? want : null;
    if (first) {
      const tab = params.get("tab") ?? undefined;
      const nextRoute = tab ? { kind: "thread" as const, id: first, tab } : { kind: "thread" as const, id: first };
      if (!isPhone) recordRoute(nextRoute, "auto", "replace");
      setLastOpen(first);
      if (!isPhone) setRoute(nextRoute);
      setZone("thread");
      setTracker((tr) => openView(tr, first, Date.now(), document.hasFocus()));
    } else if (!isPhone) {
      // If ?open= named a missing thread, fall back to Home; otherwise seed the initial route (home, changes, settings) into history.
      const initRoute = route.kind === "thread" ? HOME_ROUTE : route;
      if (route.kind === "thread") setRoute(HOME_ROUTE);
      recordRoute(initRoute, "auto", "replace");
    }
    const d = params.get("dialog");
    if (d === "new") modalStack.openNew();
    if (d === "snooze" && first) modalStack.openSnoozeDialog([first]);
    // V0.dialogs-review (32): the dialogs of the open thread have a link too (screenshots, the layout test).
    if (d === "handover" && first) modalStack.openHandover(first);
    if (d === "picker" && first) modalStack.openPicker([first]);
  }, [store.loaded, !!store.threads[linked], stillLoading(store), route]);
  /* eslint-enable react-hooks/exhaustive-deps */

  // Threads whose timeline has older events on the host (API v0 paging), and those whose last fetch failed.
  const [earlier, setEarlier] = useState<Record<string, boolean>>({});
  const [eventsFailed, setEventsFailed] = useState<Record<string, boolean>>({});
  const earlierBusy = useRef(new Set<string>());
  const loadEarlier = (id: string): Promise<void> => {
    if (earlierBusy.current.has(id)) return Promise.resolve();
    const first = store.events[id]?.[0]?.seq;
    const host = hostOfId(id);
    if (!first || !host) return Promise.resolve();
    earlierBusy.current.add(id);
    // A page that cannot be read leaves the timeline as it is; the button is there to press again.
    return api
      .eventsBefore(host, id, first, PAGE)
      .then((r) => {
        if (!r.ok) return;
        setEarlier((m) => ({ ...m, [id]: r.data.length >= PAGE }));
        setStore((s) => mergeEvents(s, id, r.data));
      })
      .finally(() => {
        earlierBusy.current.delete(id);
      });
  };

  const rawRef = useRef(rawStore);
  rawRef.current = rawStore;
  // Load the open thread's events; after a reconnect fetch what was missed.
  const openId = openThreadId;

  // Presence (V0.20): tell the host which thread is shown while visible; V0.push-summary-batch: and that the page is.
  const beatRef = useRef<BeatState>({ last: "", visible: false, at: 0 });
  /* eslint-disable react-hooks/exhaustive-deps -- the heartbeat restarts only when the open thread changes; api is fixed for the app's life, and hostOfId (new each render) reads the store through a ref */
  useEffect(() => {
    const device = deviceId();
    const tick = () => {
      const target = presenceTarget(openId, document.visibilityState);
      const visible = document.visibilityState === "visible";
      const now = Date.now();
      if (shouldBeat(beatRef.current, target, visible, now)) {
        beatRef.current = { last: target, visible, at: now };
        const host = target ? hostOfId(target) : undefined;
        void api.presence(host ? { host, threadId: target } : null, device);
      }
    };
    tick();
    const iv = setInterval(tick, 5_000);
    document.addEventListener("visibilitychange", tick);
    window.addEventListener("pagehide", tick);
    return () => {
      clearInterval(iv);
      document.removeEventListener("visibilitychange", tick);
      window.removeEventListener("pagehide", tick);
    };
  }, [openId]);
  /* eslint-enable react-hooks/exhaustive-deps */
  /* eslint-disable react-hooks/exhaustive-deps -- fetches the active timeline (open thread, or the Round's question card) when the thread, the load or the live connection changes, not on each store update the fetch itself causes; the store is read at that moment */
  useEffect(() => {
    if (!timelineId || !store.loaded) return;
    let cancelled = false;
    // After a reconnect, from where the timeline stood when the stream dropped (review 2026-11-15).
    const after = resumeSeq(store, timelineId);
    const known = !!store.events[timelineId];
    const id = timelineId;
    // V0.event-store: the open timeline is the newest kept; the oldest beyond EVENTS_KEPT leave memory.
    setStore((s) => openTimeline(s, id));
    void (async () => {
      // V0.38: the device's copy draws at once; the host sends only what is newer.
      const stored = !known && api.cache ? await cache.events(id) : null;
      if (cancelled) return;
      if (stored?.length) setStore((s) => (s.events[id] ? s : mergeEvents(s, id, stored, true)));
      const from = known ? after : stored?.length ? stored[stored.length - 1].seq : 0;
      const host = hostOfId(id);
      // A thread the store does not keep has no host to read it from.
      if (!host && !stored?.length && stillLoading(rawRef.current)) return; // it may still come; then this runs again
      const r = host ? await api.events(host, id, from, PAGE) : null;
      if (cancelled) return;
      if (!r?.ok) {
        // Unreadable: a timeline with nothing to draw is shown empty rather than loading for ever, and marked failed.
        if (!known && !stored?.length) {
          setEventsFailed((m) => (m[id] ? m : { ...m, [id]: true }));
          setStore((s) => mergeEvents(s, id, [], true));
        }
        return;
      }
      setEventsFailed((m) => {
        if (!m[id]) return m;
        const next = { ...m };
        delete next[id];
        return next;
      });
      const evs = r.data;
      if (!known && !stored?.length) setEarlier((m) => ({ ...m, [id]: evs.length >= PAGE }));
      if (!known && stored?.length) {
        const merged = mergeEventLists(stored, evs, PAGE, evs.length >= PAGE);
        if (evs.length >= PAGE) setEarlier((m) => ({ ...m, [id]: true }));
        setStore((s) => mergeEvents(s, id, merged, true));
      } else setStore((s) => resumed(mergeEvents(s, id, evs, !known), id, from));
    })();
    return () => {
      cancelled = true;
    };
  }, [timelineId, store.loaded, store.conn === "live", store.resync, !!timelineId && !!store.threads[timelineId], stillLoading(store) && !!timelineId && !store.threads[timelineId]]);
  /* eslint-enable react-hooks/exhaustive-deps */

  // V0.38: keep the active timeline's events and the state on the device, when the browser is idle.
  const openEvents = timelineId ? store.events[timelineId] : undefined;
  useEffect(() => {
    if (!timelineId || !openEvents || !api.cache) return;
    const id = timelineId;
    const t = setTimeout(() => idle(() => void cache.saveEvents(id, openEvents.slice(-PAGE))), 2000);
    return () => clearTimeout(t);
  }, [api.cache, timelineId, openEvents]);
  // V0.idle-cpu: the state copy is the whole state of every host (thousands of threads, megabytes), and writing it
  // costs the page about a second each time. So it is written 2 s after the load, then at most every few minutes
  // while the page shows (cacheSaveDelay), and at once when the page is hidden. A pending write is not pushed back by
  // a new change: on a busy host the changes never paused for 2 s, and when they did the whole copy was written again.
  const save = useRef({ last: 0, dirty: false, timer: undefined as ReturnType<typeof setTimeout> | undefined });
  const saveState = () => {
    const sv = save.current;
    clearTimeout(sv.timer);
    sv.timer = undefined;
    if (!sv.dirty) return;
    sv.dirty = false;
    sv.last = Date.now();
    void cache.saveState(stateForCache(rawRef.current, new Date().toISOString()));
  };
  /* eslint-disable react-hooks/exhaustive-deps -- marks the copy stale when the hosts or the load change, not after every event; api.cache is fixed for the app's life */
  useEffect(() => {
    if (!store.loaded || !api.cache) return;
    const sv = save.current;
    sv.dirty = true;
    if (sv.timer === undefined) sv.timer = setTimeout(() => idle(saveState), cacheSaveDelay(sv.last, Date.now()));
  }, [rawStore.hosts, rawStore.hostList, rawStore.projectGroups, rawStore.loaded]);
  useEffect(() => {
    if (!api.cache) return;
    const hide = () => {
      if (document.visibilityState === "hidden") saveState();
    };
    document.addEventListener("visibilitychange", hide);
    window.addEventListener("pagehide", saveState);
    return () => {
      document.removeEventListener("visibilitychange", hide);
      window.removeEventListener("pagehide", saveState);
      clearTimeout(save.current.timer);
    };
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */

  // V0.207: the front leaves this device out of the pushes of what it hides. Sent again when push turns on and on a
  // reconnect, so a change made offline arrives.
  const pushHidden = useMemo(() => JSON.stringify(pushHiddenOf(fullStore.hostList, fullStore.projects, deviceHidden)), [fullStore.hostList, fullStore.projects, deviceHidden]);
  useEffect(() => {
    if (pushSt !== "on" || !fullStore.loaded || fullStore.conn === "offline" || !api.pushes) return;
    void syncPushHidden(api, JSON.parse(pushHidden) as PushHidden);
  }, [api, pushHidden, pushSt, fullStore.loaded, fullStore.conn]);

  // V0.notification-polish: what this device is told about, kept in this browser and sent to the front like the hidden
  // list: again when push turns on and on a reconnect.
  const [pushPrefs, setPushPrefsState] = useState<PushPrefs>(() => storedJson(PUSH_PREFS_KEY, decodePushPrefs, DEFAULT_PUSH_PREFS));
  const setPushPrefs = (p: PushPrefs) => {
    setPushPrefsState(p);
    storedSet(PUSH_PREFS_KEY, JSON.stringify(p)); // blocked storage: the choice holds until a reload
  };
  useEffect(() => {
    if (pushSt !== "on" || !fullStore.loaded || fullStore.conn === "offline" || !api.pushes) return;
    void syncPushPrefs(api, pushPrefs);
  }, [api, pushPrefs, pushSt, fullStore.loaded, fullStore.conn]);


  return { earlier, loadEarlier, eventsFailed, pushPrefs, setPushPrefs };
}
