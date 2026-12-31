// SPEC 0.5 V0.80: the machine load in the desktop rail and a working thread's CPU in its row. One poll for the
// whole client, every 5 s while the page is visible; the host reads at most every 2 s. V0.idle-cpu-away: every 30 s
// while the owner is away (the window has no focus), at once when the focus comes back.

import { HostMark } from "./host-mark-ui.tsx";
import { activeTabId, type HostTabItem } from "./host-tabs.ts";
import { HostTabs } from "./host-tabs-ui.tsx";
import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { CardView } from "../../ui/card-ui.tsx";
import type { Api } from "../../api/contract.ts";
import { createLoadFeed } from "./load-feed.ts";
import { useApi } from "../../api/api-context.ts";
import { clockTime } from "../../ui/format.ts";
import { AWAY_POLL_MS, isAway } from "../../app/away.ts";
import { UndIcon, useUnd } from "./undeclared-ctx.tsx";
import { railUndeclared } from "./undeclared.ts";
import { hostLeftovers, leftoverRows } from "./leftovers.ts";
import { threadEntry, type HeavyEntry } from "./heavy-queue.ts";
import { HeavyQueueList } from "./heavy-queue-ui.tsx";
import { CalmLineList } from "./calm-line-ui.tsx";
import { quietNews } from "./calm-line.ts";
import { QuotaList } from "../providers/quota-ui.tsx";
import type { HostProfiles } from "./hosts.ts";
import { AnchoredOverlay } from "../../ui/AnchoredOverlay.tsx";
import { Button } from "../../ui/Button.tsx";
import { hostRailNews, loadCard, loadNews, normalizeLoad, railBudget, railLabel, railMeter, shortHostNames, slotsOf, STRIP_MAX, type LoadCard, type StripHost, threadUse, type ThreadUse, threadService, type HostLoad, type Slots } from "./host-load.ts";

const POLL_MS = 5_000;

interface LoadState {
  lastAt: number;
  timer: ReturnType<typeof setInterval> | undefined;
  feed: ReturnType<typeof createLoadFeed>;
  readOnce: boolean;
  readSubs: Set<() => void>;
  poll(): Promise<void>;
  onVisible(): void;
  tick(): void;
}

const LOAD_STATES = new WeakMap<Pick<Api, "load">, LoadState>();

function loadStateOf(api: Pick<Api, "load">): LoadState {
  let st = LOAD_STATES.get(api);
  if (st) return st;
  const feed = createLoadFeed(normalizeLoad);
  const readSubs = new Set<() => void>();
  st = {
    lastAt: 0,
    timer: undefined,
    feed,
    readOnce: false,
    readSubs,
    async poll() {
      if (typeof api?.load !== "function") return;
      if (typeof document !== "undefined" && document.visibilityState === "hidden") return;
      st!.lastAt = Date.now();
      await feed.poll(() => api.load());
      if (!st!.readOnce) {
        st!.readOnce = true;
        for (const f of [...readSubs]) f();
      }
    },
    onVisible() {
      if (document.visibilityState === "visible" && Date.now() - st!.lastAt > POLL_MS) void st!.poll();
    },
    /** The timer's poll: while the owner is away, only once the last read is AWAY_POLL_MS old. */
    tick() {
      if (isAway() && Date.now() - st!.lastAt < AWAY_POLL_MS - POLL_MS / 2) return;
      void st!.poll();
    },
  };
  LOAD_STATES.set(api, st);
  return st;
}

// V0.settings-ia: whether the load was read at least once, so a page that shows a host's load keeps its place until
// then (the section arrived after the page and pushed what was under it down).
export function useLoadRead(): boolean {
  const api = useApi();
  const st = loadStateOf(api);
  const [, bump] = useState(0);
  useEffect(() => {
    const f = () => bump((n) => n + 1);
    st.readSubs.add(f);
    return () => void st.readSubs.delete(f);
  }, [st]);
  return st.readOnce;
}

/** V0.137: the pool of one host as a reorder's receipt or the page's own move gives it, shown at once (the next poll
 *  confirms it); `refresh` reads the load now. */
export function patchSlots(api: Pick<Api, "load">, host: string, slots: Slots | ((s: Slots) => Slots)): void {
  loadStateOf(api).feed.patchSlots(host, slots);
}
export function refreshLoad(api: Pick<Api, "load">): void {
  void loadStateOf(api).poll();
}

export function useLoad(): HostLoad[] {
  const api = useApi();
  const st = loadStateOf(api);
  const [l, setL] = useState(() => st.feed.current());
  useEffect(() => {
    const off = st.feed.subscribe(setL);
    const { onVisible, tick } = st;
    if (st.feed.size() === 1) {
      if (Date.now() - st.lastAt > POLL_MS / 2) void st.poll();
      st.timer = setInterval(tick, POLL_MS);
      document.addEventListener("visibilitychange", onVisible);
      window.addEventListener("focus", onVisible);
    }
    return () => {
      off();
      if (st.feed.size() === 0) {
        clearInterval(st.timer);
        st.timer = undefined;
        document.removeEventListener("visibilitychange", onVisible);
        window.removeEventListener("focus", onVisible);
      }
    };
  }, [st]);
  return l;
}

/** Subscribe to a derived slice of the shared host load, re-rendering only when `eq(prev, next)` is false.
 *  Prevents every inbox row from re-rendering on every 5 s load poll when its own load/queue/undeclared state is unchanged. */
export function useLoadSelector<T>(select: (l: HostLoad[]) => T, eq: (a: T, b: T) => boolean): T {
  const api = useApi();
  const st = loadStateOf(api);
  const selRef = useRef(select);
  selRef.current = select;
  const eqRef = useRef(eq);
  eqRef.current = eq;
  const [val, setVal] = useState<T>(() => select(st.feed.current()));
  const valRef = useRef(val);
  valRef.current = val;
  // Synchronously reconcile when the caller's selector inputs (e.g. thread id) changed on render.
  const latest = select(st.feed.current());
  if (!eq(valRef.current, latest)) {
    valRef.current = latest;
    setVal(latest);
  }
  useEffect(() => {
    const onFeed = (list: HostLoad[]) => {
      const next = selRef.current(list);
      if (!eqRef.current(valRef.current, next)) {
        valRef.current = next;
        setVal(next);
      }
    };
    const off = st.feed.subscribe(onFeed);
    const { onVisible, tick } = st;
    if (st.feed.size() === 1) {
      if (Date.now() - st.lastAt > POLL_MS / 2) void st.poll();
      st.timer = setInterval(tick, POLL_MS);
      document.addEventListener("visibilitychange", onVisible);
      window.addEventListener("focus", onVisible);
    }
    return () => {
      off();
      if (st.feed.size() === 0) {
        clearInterval(st.timer);
        st.timer = undefined;
        document.removeEventListener("visibilitychange", onVisible);
        window.removeEventListener("focus", onVisible);
      }
    };
  }, [st]);
  return valRef.current;
}

/** V0.167: what the two meters are; the foot of every host's card. */
const METERS_LEGEND = "ld: the load as a share of the cores · job: heavy jobs' use of their budget";

/** V0.167: one host's load and heavy jobs as two labelled meters, the same on the desktop rail, the phone's strip and
 *  its sheet: the host's name (when given), "ld" with a bar and the load as a share of the cores (V0.152), "job" with a
 *  bar and the heavy jobs' use (V0.163; V0.164's undeclared part hatched; "+n" while jobs wait). V0.calm-chrome: the
 *  bars and figures are ink-muted at every level (their length is the reading); when the load changes an outcome the
 *  words under them say what (loadNews), in ink, never red. An offline host: its name and "offline". */
export function HostMeters({ h, name, full, offline, dots, words }: { /** V0.status-today-first: whole words for the meters, where there is room (the status page); the rail is 76 px wide */ words?: boolean; h?: HostLoad; name?: string; full?: string; offline?: boolean; /** Subtle state dots for undeclared work & leftovers (replacing RailUndeclared / RailLeftovers micro-buttons). */ dots?: boolean }) {
  const m = h && railMeter(h);
  const bud = h && railBudget(h);
  const news = h && !offline ? loadNews(h) : null;
  const quiet = h && !offline ? quietNews(h) : null;
  const hasUnd = !!(dots && !offline && h?.slots?.undeclared?.length);
  const hasLeft = !!(dots && !offline && h?.leftovers?.length);
  return (
    <span class={`hm${m ? ` ${m.level}` : ""}${offline ? " off" : ""}${news ? " busy" : ""}${words ? " words" : ""}`}>
      {(name || hasUnd || hasLeft) && (
        <span class="hmhead">
          {name && (
            // V0.170: the host's mark before its short name.
            <span class="hmn mono" title={full}>
              <HostMark name={full ?? name} size={11} />
              <span class="ell">{name}</span>
            </span>
          )}
          {(hasUnd || hasLeft) && (
            <span class="rld-dots" aria-hidden="true">
              {hasUnd && <i class="rld-dot und" title="Undeclared heavy work" />}
              {hasLeft && <i class="rld-dot lft" title="Leftover processes" />}
            </span>
          )}
        </span>
      )}
      {offline || !m ? (
        <span class="hmo mono">offline</span>
      ) : (
        <>
          <span class={`hmr ld${m.level === "hot" ? " hot" : ""}`}>
            <span class="hmk">{words ? "Load" : "ld"}</span>
            <span class="hmb">
              <i style={{ width: `${Math.round(m.share * 100)}%` }} />
            </span>
            <span class="hmv">{m.text}</span>
          </span>
          {bud && (
            <span class={`hmr job${bud.hot ? " hot" : ""}`}>
              <span class="hmk">{words ? "Heavy jobs" : "job"}</span>
              <span class="hmb">
                <i style={{ width: `${Math.round(bud.share * 100)}%` }} />
                {!!bud.und && <i class="und" style={{ width: `${Math.round(bud.und * 100)}%` }} />}
              </span>
              <span class="hmv">
                {bud.text.replace(" ", "")}
                {bud.waiting > 0 && !words /* the line below says it */ && <em>+{bud.waiting}</em>}
              </span>
            </span>
          )}
          {(quiet || news) && (
            <span class="hmw">
              {/* V0.calm-line-view: short enough for the rail's 76 px and several hosts in the phone's strip, which hide the news */}
              {quiet && (
                <span class="hmq">
                  quiet <span class="hmqu">until </span>
                  {quiet.slice("quiet until ".length)}
                </span>
              )}
              {news && <span class="hmnews">{quiet ? ` · ${news}` : news}</span>}
            </span>
          )}
        </>
      )}
    </span>
  );
}

/** V0.load-card: one host's load as a card (CardView): the same on the rail's popover and the phone's sheet. */
function LoadCardView({ c, head }: { c: LoadCard; head?: boolean }) {
  return <CardView c={c} head={!!head} />;
}

/** Reorder movable waiting jobs on one host via `host.slotOrder` with optimistic local patch. */
async function reorderHostQueue(api: Pick<Api, "load" | "command">, h: HostLoad, owners: string[]): Promise<string | null> {
  if (!h.hostId) return "This host reports no install id, so its queue cannot be reordered from here";
  const pri = (h.slots?.waiting ?? []).filter((w) => w.priority);
  const kinds = new Map((h.slots?.waiting ?? []).map((w) => [w.owner, w.kind]));
  patchSlots(api, h.host, (s) => ({ ...s, waiting: [...pri, ...owners.map((o) => ({ owner: o, kind: kinds.get(o) ?? "" }))] }));
  const r = await api.command(h.hostId, "host.slotOrder", undefined, { owners });
  const next = r.ok ? slotsOf(r.result) : null;
  if (next) patchSlots(api, h.host, next);
  refreshLoad(api);
  return r.ok ? null : (r.error ?? "The order did not change");
}

/** V0.ux-inbox-vocabulary-queue: interactive undeclared heavy work section inside the unified host popover/sheet. */
function HostUndeclaredSection({ h, onOpenThread }: { h: HostLoad; onOpenThread(id: string): void }) {
  const und = useUnd();
  const r = railUndeclared(h, und.lookup, und.now());
  if (!r) return null;
  return (
    <section class="hpsec" aria-label="Undeclared heavy work">
      <div class="hpsec-h">
        <UndIcon size={12} />
        <span>Undeclared heavy work</span>
      </div>
      <ul class="hpund-l">
        {r.entries.map((e) => (
          <li key={e.id}>
            <button type="button" class="hpund-b" onClick={() => onOpenThread(e.id)}>
              <span class="ell">{e.label}</span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}

const MAX_POPOVER_LEFTOVERS = 6;

/** V0.ux-inbox-vocabulary-queue: interactive leftover processes section with direct Keep / End actions, shared by the
 *  desktop rail popover and the phone load sheet. */
function HostLeftoversSection({ h, onOpenThread, onManage }: { h: HostLoad; onOpenThread(id: string): void; onManage(): void }) {
  const api = useApi();
  const und = useUnd();
  const [busyId, setBusyId] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const summary = hostLeftovers(h);
  if (!summary) return null;
  const rows = leftoverRows(h, und.lookup, und.now());
  const shown = rows.slice(0, MAX_POPOVER_LEFTOVERS);
  const extra = rows.length - shown.length;
  const run = async (id: string, action: "host.leftoverKeep" | "host.leftoverEnd") => {
    if (!h.hostId) {
      setErr("This host reports no install ID, so nothing can be sent to it until it updates.");
      return;
    }
    setBusyId(id);
    setErr(null);
    const args = action === "host.leftoverKeep" ? { id, hours: 24 } : { id };
    const r = await api.command(h.hostId, action, undefined, args);
    setBusyId(null);
    if (!r.ok) setErr(r.error ?? "Could not update the leftover process.");
    refreshLoad(api);
  };
  return (
    <section class="hpsec" aria-label="Leftover processes">
      <div class="hpsec-h">
        <span>Leftover processes</span>
        <span class="hpsec-c mono">{summary.count}</span>
      </div>
      {err && (
        <div class="hq-err" role="alert">
          {err}
        </div>
      )}
      <ul class="hplft-l">
        {shown.map((r) => (
          <li key={r.id} class="hplft-r">
            <div class="hplft-b">
              {r.thread ? (
                <button type="button" class="hplft-t ell" onClick={() => onOpenThread(r.thread!)}>
                  {r.title}
                </button>
              ) : (
                <span class="hplft-t ell">{r.title}</span>
              )}
              <span class="hplft-d ell">{r.desc}</span>
            </div>
            <span class="hplft-a">
              {r.canKeep && (
                <Button size="sm" class="btn sm" disabled={busyId !== null} title="Keep for 24 h, through a settle too" onClick={() => void run(r.id, "host.leftoverKeep")}>
                  Keep
                </Button>
              )}
              <Button size="sm" class="btn sm" disabled={busyId !== null} title="End now (SIGTERM, then SIGKILL after 5 s)" onClick={() => void run(r.id, "host.leftoverEnd")}>
                End
              </Button>
            </span>
          </li>
        ))}
      </ul>
      {extra > 0 && (
        <Button size="sm" class="btn sm hplft-more" onClick={onManage}>
          +{extra} more in Settings
        </Button>
      )}
    </section>
  );
}

/** V0.ux-inbox-vocabulary-queue: unified host telemetry & control body rendered identically inside Desktop Rail's
 *  AnchoredOverlay popover and Phone's BottomSheet (`LoadSheetBody`). */
function HostLoadBody({
  h,
  tabbed,
  showHead,
  renderQuotas,
  onClose,
}: {
  h: StripHost;
  tabbed?: boolean;
  showHead?: boolean;
  renderQuotas?: (host: string | undefined) => ComponentChildren;
  onClose?(): void;
}) {
  const api = useApi();
  const und = useUnd();
  const c = h.load && loadCard(h.load, { lookup: und.lookup, now: und.now() });
  const quotaBody = renderQuotas?.(h.name);
  const openThread = (id: string) => {
    onClose?.();
    und.openThread(id);
  };
  const openSettings = () => {
    onClose?.();
    und.openSettings({ page: "hosts", sub: h.name, focus: "leftovers" });
  };
  return (
    <>
      <section class={`mls${h.load ? "" : " off"}`} role={tabbed ? "tabpanel" : undefined} data-host={h.name} aria-label={h.name}>
        {showHead && (
          <div class={`mlsh${tabbed ? " tabbed" : ""}`}>
            <span class="mlsn">
              {!tabbed && <b class="mono ell">{h.name}</b>}
              {!h.load && <small>{`Offline${h.offline && clockTime(h.offline) ? ` since ${clockTime(h.offline)}` : ""}; no load until it is back`}</small>}
            </span>
            {h.load && <HostMeters h={h.load} />}
          </div>
        )}
        {c && <LoadCardView c={c} head={!showHead} />}
        {h.load && (
          <HeavyQueueList
            h={h.load}
            actions
            refresh={() => refreshLoad(api)}
            onReorder={(owners) => reorderHostQueue(api, h.load!, owners)}
          />
        )}
        {h.load && <CalmLineList h={h.load} refresh={() => refreshLoad(api)} onOpenThread={openThread} />}
        {h.load && <HostUndeclaredSection h={h.load} onOpenThread={openThread} />}
        {h.load && <HostLeftoversSection h={h.load} onOpenThread={openThread} onManage={openSettings} />}
      </section>
      {quotaBody && (
        <section class="mls hpsec" aria-label="Quota">
          <div class="hpsec-h">Provider quotas</div>
          {quotaBody}
        </section>
      )}
      <p class="lcf">{METERS_LEGEND}</p>
    </>
  );
}

/** Accessible label for a rail host meter button, including subtle undeclared and leftover counts. */
function railMeterAria(h: HostLoad, several: boolean): string {
  const parts = [railLabel(h, several)];
  const undN = h.slots?.undeclared?.length ?? 0;
  const lftN = h.leftovers?.length ?? 0;
  if (undN) parts.push(`${undN} undeclared`);
  if (lftN) parts.push(`${lftN} leftover`);
  return parts.join(". ");
}

/** The rail (desktop), V0.99, V0.167, V0.ux-inbox-vocabulary-queue: per host its two meters (HostMeters) with subtle
 *  state dots for undeclared work and leftovers. Clicking opens an interactive AnchoredOverlay popover containing host
 *  load, provider quotas, leftover processes (Keep/End), undeclared heavy work, and interactive heavy-job queue controls
 *  (reorder, Run now, Cancel) — the exact same HostLoadBody rendered in Phone's LoadSheetBody. */
export function LoadRail({ profiles }: { profiles?: HostProfiles }) {
  const list = useLoad();
  const [openHost, setOpenHost] = useState<string | null>(null);
  const anchorRef = useRef<HTMLButtonElement | null>(null);
  // V0.calm-5x: only surface hosts with abnormal load/news on the rail (matching phone's V0.calm-chrome rule).
  const active = list.filter((h) => hostRailNews(h) || h.host === openHost);
  if (!active.length) return null;
  const several = list.length > 1;
  const short = shortHostNames(list.map((h) => h.host));
  const shown = openHost ? list.find((h) => h.host === openHost) ?? null : null;
  const close = () => setOpenHost(null);
  return (
    <div class="rld">
      {active.map((h) => {
        const isOpen = shown?.host === h.host;
        return (
          <div key={h.host} class="rldw">
            <button
              ref={isOpen ? anchorRef : undefined}
              type="button"
              class={`rldr ${railMeter(h).level}${isOpen ? " on" : ""}`}
              aria-label={railMeterAria(h, several)}
              aria-haspopup="dialog"
              aria-expanded={isOpen}
              onClick={(e) => {
                anchorRef.current = e.currentTarget as HTMLButtonElement;
                setOpenHost((cur) => (cur === h.host ? null : h.host));
              }}
            >
              <HostMeters h={h} name={several ? short.get(h.host) : undefined} full={h.host} dots />
            </button>
          </div>
        );
      })}
      <AnchoredOverlay open={!!shown} anchor={anchorRef} place="right" label={shown ? `${shown.host} host load` : "Host load"} onClose={close}>
        {shown && (
          <div class="hpop">
            <HostLoadBody
              h={{ name: shown.host, load: shown }}
              renderQuotas={profiles ? (host) => <QuotaList profiles={profiles} host={several ? host : undefined} /> : undefined}
              onClose={close}
            />
          </div>
        )}
      </AnchoredOverlay>
    </div>
  );
}

/** V0.166, V0.167: the phone's load strip, in the inbox header: per host the rail's two meters (HostMeters) with its
 *  short name when there are several; an offline host as its name and "offline". One button: a tap opens the sheet. */
export function LoadStrip({ hosts, onOpen }: { hosts: StripHost[]; onOpen(): void }) {
  if (!hosts.length) return null;
  const several = hosts.length > 1;
  const short = shortHostNames(hosts.map((h) => h.name));
  // the hosts with a load first (in the owner's order), so an offline host never hides a live one behind "+n"
  const shown = [...hosts.filter((h) => h.load), ...hosts.filter((h) => !h.load)].slice(0, STRIP_MAX);
  const label = hosts.map((h) => (h.load ? railMeterAria(h.load, true) : `${h.name}: offline`)).join("; ");
  return (
    <button type="button" class="m-load" onClick={onOpen} aria-label={`Host load: ${label}. Show details`}>
      {shown.map((h) => (
        <span class={`mlh${h.load ? "" : " off"}`}>
          <HostMeters h={h.load} offline={!h.load} name={several || !h.load ? short.get(h.name) : undefined /* "offline" alone says nothing of what */} full={h.name} dots />
        </span>
      ))}
      {hosts.length > shown.length && <span class="mlmore mono">+{hosts.length - shown.length}</span>}
    </button>
  );
}

/** V0.166, V0.167, V0.load-card, V0.host-tabs, V0.ux-inbox-vocabulary-queue: the phone's load sheet. With several hosts,
 *  HostTabs at the top picks one host at a time; below it renders the exact same HostLoadBody as the desktop Rail popover. */
export function LoadSheetBody({ hosts, renderQuotas, onClose }: { hosts: StripHost[]; renderQuotas?: (host: string | undefined) => ComponentChildren; onClose?(): void }) {
  const [picked, setPicked] = useState<string | null>(null);
  const several = hosts.length > 1;
  const tabItems: HostTabItem[] = hosts.map((h) => {
    const m = h.load && railMeter(h.load);
    return {
      id: h.name,
      name: h.name,
      label: h.name,
      offline: !h.load,
      meta: m ? m.text : undefined,
      metaLevel: m ? m.level : undefined,
      title: h.load ? railLabel(h.load, true) : `${h.name}: offline`,
    };
  });
  const activeId = activeTabId(tabItems, picked);
  const shown = several ? hosts.filter((h) => h.name === activeId) : hosts;
  return (
    <div class="m-lsheet">
      {several && <HostTabs items={tabItems} active={activeId} onPick={setPicked} label="Hosts" />}
      {shown.map((h) => (
        <HostLoadBody
          key={h.name}
          h={h}
          tabbed={several}
          showHead
          renderQuotas={renderQuotas ? (host) => renderQuotas(several ? host : undefined) : undefined}
          onClose={onClose}
        />
      ))}
    </div>
  );
}

/** V0.thread-load-chip: a row's use, short: "2.6c 3.1G" while it works and "380M" while it rests (its CLI still holds
 *  memory); the title says it in full. The bar is the CPU's share of the host's cores: only the desktop draws it, because
 *  the phone's row has no room beside the chips (360 px), and only on a row of 460 px or more (rail-inbox.css). */
export function ThreadUseChip({ u, working, bar }: { u: ThreadUse; working: boolean; bar: boolean }) {
  const cpu = working ? u.cpu : null;
  const title = cpu ? `${u.cpuFull} and ${u.memFull}: what this thread and what it started use right now` : `${u.memFull}: the memory this thread and what it started hold right now`;
  return (
    <span class={`tuse ${u.level}${cpu ? "" : " rest"}`} title={title}>
      {cpu && bar && <i class="tub" style={{ "--v": `${Math.round(u.share * 100)}%` }} aria-hidden="true" />}
      {cpu && <span class={`tcpu${u.level === "hot" ? " hot" : ""}`}>{cpu}</span>}
      <span class="tmem">{u.mem}</span>
    </span>
  );
}

export interface RowLoadSlice {
  use: ThreadUse | null;
  service: string | null;
  heavy: HeavyEntry | null;
}

const EMPTY_ROW_LOAD: RowLoadSlice = Object.freeze({ use: null, service: null, heavy: null });
const rowLoadIndexCache = new WeakMap<HostLoad[], Map<string, RowLoadSlice>>();

function rowLoadIndex(list: HostLoad[]): Map<string, RowLoadSlice> {
  let map = rowLoadIndexCache.get(list);
  if (map) return map;
  map = new Map<string, RowLoadSlice>();
  const ids = new Set<string>();
  for (let i = 0; i < list.length; i++) {
    const h = list[i];
    if (h.threads) for (let j = 0; j < h.threads.length; j++) ids.add(h.threads[j].id);
    if (h.queue) for (let j = 0; j < h.queue.length; j++) if (h.queue[j].thread) ids.add(h.queue[j].thread!);
  }
  for (const id of ids) {
    const e = threadEntry(list, id)?.entry ?? null;
    const use = threadUse(list, id);
    const service = threadService(list, id);
    const heavy = e && e.state !== "unadmitted" ? e : null;
    if (use || service || heavy) map.set(id, { use, service, heavy });
  }
  rowLoadIndexCache.set(list, map);
  return map;
}

function sameUse(a: ThreadUse | null, b: ThreadUse | null): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return a.cpu === b.cpu && a.cpuFull === b.cpuFull && a.level === b.level && a.share === b.share && a.mem === b.mem && a.memFull === b.memFull;
}

function sameHeavy(a: HeavyEntry | null, b: HeavyEntry | null): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return (
    a.thread === b.thread &&
    a.state === b.state &&
    a.class === b.class &&
    a.command === b.command &&
    a.why === b.why &&
    a.place === b.place &&
    a.since === b.since &&
    a.wallSec === b.wallSec &&
    a.waitSec === b.waitSec &&
    a.mem === b.mem &&
    a.front === b.front &&
    a.inCall === b.inCall &&
    a.priority === b.priority &&
    a.late === b.late
  );
}

function sameRowLoad(a: RowLoadSlice, b: RowLoadSlice): boolean {
  return a === b || (a.service === b.service && sameUse(a.use, b.use) && sameHeavy(a.heavy, b.heavy));
}

/** True when `id` currently has an active heavy-job or undeclared status in the latest load snapshot (whose elapsed text
 *  depends on `now` on 15 s ticks). Used by memoized inbox rows so quiet rows never re-render on ticks. */
export function rowHasTimedLoad(api: Pick<Api, "load">, id: string): boolean {
  const list = LOAD_STATES.get(api)?.feed.current();
  if (!list || !list.length) return false;
  if (rowLoadIndex(list).get(id)?.heavy) return true;
  for (let i = 0; i < list.length; i++) {
    const u = list[i].slots?.undeclared;
    if (u?.length && u.some((x) => x.thread === id)) return true;
  }
  return false;
}

/** A row's load in one selector subscription: CPU/memory use, running services, and its entry in the host's unified
 *  heavy-job queue. Only re-renders this row when its own slice changes. */
export function useRowLoad(id: string): RowLoadSlice {
  return useLoadSelector((l) => (l.length ? (rowLoadIndex(l).get(id) ?? EMPTY_ROW_LOAD) : EMPTY_ROW_LOAD), sameRowLoad);
}

/** V0.services-not-jobs: the thread's running services ("service · 3.2 GB") after the rest of its line; nothing when it
 *  runs none. Desktop and phone share the row, so both show it. */
export function ThreadService({ text: s }: { text: string | null }) {
  if (!s) return null;
  return (
    <>
      {" · "}
      <span class="tslot" title="Services this thread runs (a dev stack, a dev server, containers). Fyr reserves their memory before it admits heavy jobs and never pauses them">
        {s}
      </span>
    </>
  );
}
