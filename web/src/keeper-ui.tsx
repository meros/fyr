// Decision 0044 (Keeper) on both fronts (CLAUDE.md): the return card docked at the top of a thread's conversation, and
// the Keeper panel of the Status home (tracks, loose ends, the brief, the lane). One component each for desktop and
// phone; the phone passes `phone` for its 44 px targets (touch) and one column (a 360 px screen).
//
// U26 (never interrupt): nothing here takes the focus or moves what the owner reads. A return card that arrives while
// the thread is open does not dock under the owner: a docked card keeps its place and offers "New card" in its header
// line (same height), and with no card docked the new one waits for the next visit (its decision is on the row already).
// The Now card (V0.keeper-now) keeps its height and order while the owner points at it, touches or scrolls it, or types
// in Ask: what arrives meanwhile waits behind one line of the card's foot ("2 changes while you're here · show"), a line
// that is always there, so its words change and nothing moves. A dialog (a phone sheet) opens only from the owner's press.

import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { useApi } from "./api-context.ts";
import { openFileLink, useFileLinks } from "./file-view-ui.tsx";
import { ref as refOf } from "./hostfeed.ts";
import type { HostId } from "./hostid.ts";
import {
  GRANTS,
  cardKey,
  cardParts,
  decisionLabel,
  dockedCard,
  filterNow,
  foldedLine,
  mergeNow,
  newestAnchor,
  nowChanges,
  lanePairs,
  nowEmpty,
  orderProjects,
  proposalLabel,
  proposalSteps,
  refLabel,
  refTarget,
  sinceWords,
  stageWord,
  type Grant,
  type KeeperMsg,
  type KeeperProposal,
  type KeeperView,
  type NowException,
  type NowGoal,
  type NowItem,
  type NowModel,
  type NowProject,
  type NowSettle,
} from "./keeper.ts";
import { runningLine } from "./home.ts";
import { TOUCH_HOLD_MS } from "./needs-hold.ts";
import { storedGet, storedSet } from "./prefs.ts";
import { clockTime, relTime } from "./format.ts";
import type { ComponentChildren } from "preact";
import type { KeeperCard, KeeperDecision, KeeperLine, KeeperRef, Thread } from "./types.ts";

const FOLD_KEY = "fyr.keeper.fold:";

/** One evidence chip: it opens the exact thing (a PR, a check run, a file line, a thread, a track). A thread is named by
 *  its title (V0.keeper-now): the host's label, else the title the front holds, never the id. */
function Chip({ r, host, onOpen, onTrack, titles }: { r: KeeperRef; host: string; onOpen?: (id: string) => void; onTrack?: (id: string) => void; titles?: Record<string, Thread> }) {
  const to = refTarget(r, host);
  let label = refLabel(r);
  if (r.kind === "thread" && (!label || /^t_[0-9a-f]+$/.test(label))) label = (to?.kind === "thread" && titles?.[to.id]?.title) || "a thread";
  if (!to) return <span class="kchip off">{label}</span>;
  if (to.kind === "url")
    return (
      <a class="kchip" href={to.url} target="_blank" rel="noopener noreferrer" title={`Open ${label}`}>
        {label}
      </a>
    );
  if (to.kind === "file")
    return (
      <span class="kchip code md-path" data-path={to.path} data-line={to.line ?? ""} title={`${to.path}${to.line ? ":" + to.line : ""}`}>
        {label}
      </span>
    );
  const press = to.kind === "thread" ? onOpen : onTrack;
  if (!press) return <span class="kchip off">{label}</span>;
  return (
    <button type="button" class="kchip" onClick={() => press(to.id)} title={to.kind === "thread" ? `Open the thread ${label}` : `Show the track ${label}`}>
      {label}
    </button>
  );
}

/** One of Keeper's sentences: a fact plain, an inference with the hollow dot in muted ink. */
export function KLine({ l, host, onOpen, onTrack, titles }: { l: KeeperLine; host: string; onOpen?: (id: string) => void; onTrack?: (id: string) => void; titles?: Record<string, Thread> }) {
  return (
    <p class={`kl ${l.kind === "inferred" ? "inf" : "fact"}`}>
      {l.kind === "inferred" && <span class="kl-dot" aria-hidden="true" />}
      {l.kind === "inferred" && <span class="vh">Keeper's reading: </span>}
      <span class="kl-t">{l.text}</span>
      {(l.refs ?? []).map((r, i) => (
        <Chip key={i} r={r} host={host} onOpen={onOpen} onTrack={onTrack} titles={titles} />
      ))}
    </p>
  );
}

interface DockProps {
  t: Thread;
  run(action: string, args?: Record<string, unknown>): unknown;
  setTab(tab: string): void;
  phone?: boolean;
}

function Chev({ open, dir }: { open?: boolean; dir?: "right" | "down" }) {
  const cls = dir === "right" ? "kchev right" : open ? "kchev up" : "kchev";
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true" class={cls}>
      <path d="M4 6l4 4 4-4" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
    </svg>
  );
}

/** V0.keeper-return-cards (2): the return card, docked above the conversation; collapsible and dismissible. */
export function KeeperDock({ t, run, setTab, phone }: DockProps) {
  const live = dockedCard(t);
  // The card shown: the one there when the thread opened. A newer one waits behind "New card" (U26).
  const [shown, setShown] = useState<{ id: string; k: KeeperCard | null }>(() => ({ id: t.id, k: live }));
  const held = shown.id === t.id ? shown.k : live;
  useEffect(() => {
    if (shown.id !== t.id) setShown({ id: t.id, k: live });
  }, [t.id, shown.id, live]);
  // The card shown follows its own updates (stale) and the owner's dismiss; a newer card waits behind "New card".
  const k = !live || !held ? null : cardKey(held) === cardKey(live) ? live : held;
  const newer = !!(k && live && cardKey(live) !== cardKey(k));
  const [fold, setFold] = useState(() => storedGet(FOLD_KEY + t.id));
  const open = fold === null ? !k?.stale : fold === "open";
  const box = useRef<HTMLDivElement>(null);
  const api = useApi();
  const paths = useMemo(() => (k ? [...cardParts(k).flatMap((p) => p.lines), ...(k.decision ? [k.decision] : [])].flatMap((l) => (l.refs ?? []).filter((r) => r.path).map((r) => r.path!)) : []), [k]);
  useFileLinks(box, paths.length ? `md-path ${paths.join(" ")}` : "", t.hostId, t.id);
  if (!k) return null;
  const toggle = () => {
    const next = open ? "shut" : "open";
    storedSet(FOLD_KEY + t.id, next);
    setFold(next);
  };
  const onHead = (e: MouseEvent) => {
    if (!(e.target as HTMLElement).closest("button")) toggle();
  };
  const onFile = (e: Event) => openFileLink(e, t.hostId, t.id, api.fileUrl);
  const parts = cardParts(k);
  const d = k.decision;
  return (
    <section class={`kc${phone ? " m" : ""}${k.stale ? " stale" : ""}${open ? " open" : " shut"}`} aria-label="Keeper's return card" data-keeper-card={cardKey(k)}>
      <div class="kc-h" onClick={onHead}>
        <span class="kc-who">Keeper</span>
        {/* Folded, the line is the decision; open, the decision has its own part below. */}
        <span class={`kc-dec ell${open ? " open" : ""}`} title={d?.text}>
          {(!open && d?.text) || "Where this stands"}
        </span>
        {k.stale && <span class="kc-tag">Out of date</span>}
        {newer && (
          <button type="button" class="btn sm kc-new" onClick={() => setShown({ id: t.id, k: live })}>
            New card
          </button>
        )}
        <button type="button" class="kc-ic" aria-expanded={open} title={open ? "Fold the card" : "Show the card"} onClick={toggle}>
          <Chev open={open} />
        </button>
        <button type="button" class="kc-ic" title="Dismiss the card" aria-label="Dismiss the card" onClick={() => run("thread.dismissKeeper")}>
          <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
            <path d="M4.5 4.5l7 7M11.5 4.5l-7 7" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
          </svg>
        </button>
      </div>
      {open && (
        <div class="kc-b" ref={box} onClick={onFile} onKeyDown={onFile}>
          {parts.length > 0 && (
            <div class="kc-parts">
              {parts.map((p) => (
                <div key={p.key} class="kc-p" data-part={p.key}>
                  <div class="kc-ph">{p.head}</div>
                  {p.lines.map((l, i) => (
                    <KLine key={i} l={l} host={t.hostId} />
                  ))}
                </div>
              ))}
            </div>
          )}
          {d && (
            <div class={`kc-p kc-d${parts.length ? " sep" : ""}`} data-part="decision">
              <div class="kc-db">
                <div class="kc-ph">Your decision</div>
                <KLine l={d} host={t.hostId} />
              </div>
              <DecisionButton d={d} run={run} setTab={setTab} />
            </div>
          )}
          {k.error && (
            <div class="kc-errw">
              <p class="kc-note">Keeper wrote no lines of its own ({k.error}); these are Fyr's facts.</p>
            </div>
          )}
          <div class="kc-how">
            <span class="kc-key">
              <span>Fyr's facts</span>
              <span aria-hidden="true">·</span>
              <span class="kc-key-inf">
                <span class="kc-kdot" aria-hidden="true" />
                Keeper's reading
              </span>
            </span>
            <span class="kc-at tnum">Written {clockTime(k.at)}</span>
          </div>
        </div>
      )}
    </section>
  );
}

/** The decision's button runs the action Fyr already has: Merge opens the PR tab (its own Merge asks as always), Retry
 *  and Settle are the thread's commands (Settle with its undo), Open PR is the PR's page. Keeper never presses it. */
function DecisionButton({ d, run, setTab }: { d: KeeperDecision; run: DockProps["run"]; setTab(tab: string): void }) {
  const label = decisionLabel(d);
  switch (d.action) {
    case "merge":
    case "decision":
      return (
        <div class="kc-acts">
          <button type="button" class="btn p sm" onClick={() => setTab("pr")}>
            {label}
          </button>
        </div>
      );
    case "retry":
      return (
        <div class="kc-acts">
          <button type="button" class="btn p sm" onClick={() => run("thread.retry")}>
            {label}
          </button>
        </div>
      );
    case "settle":
      return (
        <div class="kc-acts">
          <button type="button" class="btn p sm" onClick={() => run("thread.settle")}>
            {label}
          </button>
        </div>
      );
    case "pr":
      return d.url ? (
        <div class="kc-acts">
          <a class="btn sm" href={d.url} target="_blank" rel="noopener noreferrer">
            {label}
          </a>
        </div>
      ) : null;
  }
  return null;
}

// ---------------------------------------------------------------------------------------------------------------------
// V0.keeper-now: the Now card. One component on both fronts: the phone draws it at the top of the inbox screen (under
// the project chips), the desktop in the right pane while no thread is open. The phone's differences, each for its
// reason: it folds to one line by default when nothing needs a look and caps its height at 40% of the screen (a small
// screen: the inbox must start above the fold), "N more" and Ask open a sheet on press (no room to expand in place),
// and its targets are 44 px (touch).

interface NowProps {
  /** the online hosts with a Keeper; Ask goes to the first */
  hosts: { id: HostId; name: string }[];
  /** every thread the front holds, by ref: titles and the live activity line */
  threads: Record<string, Thread>;
  /** the owner's project order (names) */
  projectOrder: string[];
  /** the inbox's picked project (its name), or null */
  project: string | null;
  now: number;
  phone?: boolean;
  /** the desktop's day line, in the card's header */
  day?: ComponentChildren;
  onOpen(id: string): void;
}

const ASKS = ["Where do things stand?", "What can I close?", "What should I do first?"];
const EXC_CAP = 3;
const UNDO_MS = 10_000;
const FRONT_KEY = "fyr.keeper.front";
const OPEN_KEY = "fyr.keeper.open";
const WRONG_KEY = "fyr.keeper.notRight";
const ANSWER_KEY = "fyr.keeper.answerShut";

/** This device as the anchor names it: `phone:<id>` or `computer:<id>`, the id random and kept on the device. */
function myFront(phone: boolean): string {
  let id = storedGet(FRONT_KEY);
  if (!id) {
    id = Math.random().toString(36).slice(2, 8);
    storedSet(FRONT_KEY, id);
  }
  return `${phone ? "phone" : "computer"}:${id}`;
}

function readSet(key: string): Set<string> {
  try {
    return new Set(JSON.parse(storedGet(key) ?? "[]") as string[]);
  } catch {
    return new Set();
  }
}

/** A sheet over the phone's screen; it opens only from the owner's press and closes on its backdrop, Esc or Close. */
function KSheet({ title, onClose, children }: { title: string; onClose(): void; children: ComponentChildren }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [onClose]);
  return (
    <div class="ksheet-bg" onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div class="ksheet" role="dialog" aria-label={title}>
        <div class="m-grab" aria-hidden="true" />
        <div class="ksheet-h">
          <b>{title}</b>
          <button type="button" class="ksheet-x" onClick={onClose}>
            Close
          </button>
        </div>
        <div class="ksheet-b">{children}</div>
      </div>
    </div>
  );
}

export function KeeperNow(p: NowProps) {
  const api = useApi();
  const [shown, setShown] = useState<NowModel | null>(null);
  const [pending, setPending] = useState<NowModel | null>(null);
  const shownRef = useRef<NowModel | null>(null);
  const show = (m: NowModel) => {
    shownRef.current = m;
    setShown(m);
    setPending(null);
  };
  const [lanes, setLanes] = useState<{ host: HostId; view: KeeperView }[]>([]);
  const holding = useRef(false);
  const touchTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const anchor = useRef<string | null>(null);
  const root = useRef<HTMLElement>(null);
  const mine = useMemo(() => myFront(!!p.phone), [p.phone]);
  const [open, setOpen] = useState<boolean | null>(() => {
    const v = storedGet(OPEN_KEY);
    return v === null ? null : v === "open";
  });
  const [more, setMore] = useState(false);
  const [askOpen, setAskOpen] = useState(false);
  const [sheet, setSheet] = useState<"more" | "ask" | null>(null);
  const [asking, setAsking] = useState(false);
  const [list, setList] = useState<string | null>(null); // "merged:<key>", "notlive:<key>", "goal:<key>"
  const [wrong, setWrong] = useState(() => readSet(WRONG_KEY));
  const hostKey = p.hosts.map((h) => h.id).join(",");
  const hostsRef = useRef(p.hosts);
  hostsRef.current = p.hosts;

  // Every online host's view, merged; fetched again with the newest anchor when a host's own is older.
  const load = async (apply: boolean) => {
    if (!api.keeper) return;
    const hs = hostsRef.current;
    const get = async (since: string | null) => (await Promise.all(hs.map(async (h) => ({ host: h.id, r: await api.keeper!(h.id, since ?? undefined) })))).flatMap((x) => (x.r.ok ? [{ host: x.host, view: x.r.data }] : []));
    let parts = await get(anchor.current);
    const a = newestAnchor(parts).at;
    if (a && a !== anchor.current) {
      anchor.current = a;
      if (parts.some((x) => (x.view.anchor || x.view.seenAt) !== a)) parts = await get(a);
    }
    const next = mergeNow(parts);
    setLanes(parts);
    const cur = shownRef.current;
    if (!cur || apply || !holding.current) show(next);
    else setPending(nowChanges(cur, next) ? next : null);
  };
  const loadRef = useRef(load);
  loadRef.current = load;
  useEffect(() => {
    void loadRef.current(true);
    const iv = setInterval(() => void loadRef.current(false), 60_000);
    // Leaving and coming back, or the page hidden and shown again, applies what waited.
    const vis = () => document.visibilityState === "visible" && void loadRef.current(true);
    document.addEventListener("visibilitychange", vis);
    return () => {
      clearInterval(iv);
      document.removeEventListener("visibilitychange", vis);
    };
  }, [hostKey, api]);

  const hold = (on: boolean) => {
    if (on) holding.current = true;
    else if (!root.current?.contains(document.activeElement)) holding.current = false;
  };
  const touchHold = () => {
    holding.current = true;
    if (touchTimer.current) clearTimeout(touchTimer.current);
    touchTimer.current = setTimeout(() => hold(false), TOUCH_HOLD_MS);
  };
  useEffect(() => () => touchTimer.current && clearTimeout(touchTimer.current), []);

  // Before the first view (or with no Keeper) the desktop's day line still heads the pane.
  if (!api.keeper || !p.hosts.length || !shown) return p.day ? <div class="kn-day">{p.day}</div> : null;
  const m = filterNow(shown, p.project);
  const projects = orderProjects(m.projects, p.projectOrder);
  const isOpen = !p.phone || (open ?? m.exceptions.length > 0);
  const setOpenStored = (v: boolean) => (storedSet(OPEN_KEY, v ? "open" : "shut"), setOpen(v));
  const markSeen = async () => {
    const at = new Date(p.now).toISOString().replace(/\.\d{3}Z$/, "Z");
    for (const h of p.hosts) await api.command(h.id, "host.keeper", undefined, { op: "seen", at, front: mine });
    anchor.current = at;
    await load(true);
  };
  const since = sinceWords(m.anchor, m.front, mine, p.now);
  const notRight = (key: string) => {
    const s = new Set(wrong);
    s.add(key);
    storedSet(WRONG_KEY, JSON.stringify([...s].slice(-200)));
    setWrong(s);
  };
  const shownX = p.phone || !more ? m.exceptions.slice(0, EXC_CAP) : m.exceptions;
  const rest = m.exceptions.length - shownX.length;
  const exc = (x: NowException) => <Exception key={`${x.host}:${x.key}`} x={x} now={p.now} hidden={wrong.has(x.key)} onWrong={() => notRight(x.key)} onOpen={p.onOpen} />;

  const body = (
    <>
      {shownX.map(exc)}
      {rest > 0 && (
        <button type="button" class="kn-more" onClick={() => (p.phone ? setSheet("more") : setMore(true))}>
          <span>
            {rest} more need{rest === 1 ? "s" : ""} a look
          </span>
          <Chev dir="right" />
        </button>
      )}
      {!p.phone && more && m.exceptions.length > EXC_CAP && (
        <button type="button" class="kn-more" onClick={() => setMore(false)}>
          <span>Show fewer</span>
          <Chev open />
        </button>
      )}
      {projects.map((pj) => (
        <ProjectBlock key={pj.key} pj={pj} threads={p.threads} list={list} setList={setList} onOpen={p.onOpen} since={m.anchor} />
      ))}
      {m.settle.length > 0 && <SettleBlock items={m.settle} onDone={() => void load(true)} onTouch={touchHold} />}
      {nowEmpty(m) && <p class="kn-empty">Nothing open — start one with {p.phone ? "+" : "c"}</p>}
    </>
  );
  const lane = lanes[0];
  const hasAsk = !!(lane && api.keeperAsk);
  const ask = hasAsk ? <AskBox host={lane.host} view={lane.view} threads={p.threads} phone={p.phone} open={!!p.phone || askOpen} onOpen={p.onOpen} onAsked={() => void load(true)} onBusy={setAsking} /> : null;

  return (
    <section
      ref={root}
      class={`kn${p.phone ? " m" : ""}${isOpen ? " open" : " shut"}`}
      aria-label="Keeper"
      onPointerEnter={(e) => e.pointerType === "mouse" && hold(true)}
      onPointerLeave={(e) => e.pointerType === "mouse" && hold(false)}
      onPointerDown={(e) => e.pointerType !== "mouse" && touchHold()}
      onScroll={touchHold}
      onWheel={touchHold}
      onFocusIn={() => hold(true)}
      onFocusOut={(e) => !root.current?.contains(e.relatedTarget as Node | null) && (holding.current = false)}
    >
      {p.day}
      <div class="kn-h">
        {p.phone && !isOpen ? (
          // The phone's folded card: one line; a press opens it (the owner's choice is kept on the device).
          <button type="button" class="kn-fold" aria-expanded={false} onClick={() => setOpenStored(true)}>
            <span class="kn-lbl">Keeper</span>
            <span class="kn-fl ell">{foldedLine(m)}</span>
            <Chev dir="right" />
          </button>
        ) : (
          <>
            <div class="kn-ht">
              <span class="kn-lbl">Keeper</span>
              <span class="kn-since ell">
                {since}
                {p.project ? ` · ${p.project} only` : ""}
              </span>
            </div>
            <div class="kn-ha">
              <button type="button" class="btn sm kn-seen" onClick={() => void markSeen()} title="Count from now: what merged and changed since this look">
                Mark seen
              </button>
              {p.phone && (
                <button type="button" class="kc-ic" aria-expanded={true} aria-label="Fold Keeper" title="Fold Keeper" onClick={() => setOpenStored(false)}>
                  <Chev open />
                </button>
              )}
            </div>
          </>
        )}
      </div>
      {isOpen && <div class="kn-b">{body}</div>}
      {isOpen && !p.phone && ask}
      {isOpen && (
        // The foot is always there: the held changes change its words, never the card's height (U26).
        <div class="kn-foot">
          {pending && !asking ? (
            <button type="button" class="kn-new" onClick={() => show(pending)}>
              {nowChanges(shown, pending)} change{nowChanges(shown, pending) === 1 ? "" : "s"} while you're here · show
            </button>
          ) : (
            <span class="sp" />
          )}
          {hasAsk &&
            (p.phone ? (
              <button type="button" class="btn sm kn-askb" onClick={() => setSheet("ask")}>
                Ask Keeper…
              </button>
            ) : (
              <button type="button" class="btn sm kn-askb" aria-expanded={askOpen} onClick={() => setAskOpen((v) => !v)}>
                {askOpen ? "Close Ask" : "Ask Keeper…"}
              </button>
            ))}
        </div>
      )}
      {sheet === "more" && (
        <KSheet title="Needs a look" onClose={() => setSheet(null)}>
          {m.exceptions.map(exc)}
        </KSheet>
      )}
      {sheet === "ask" && ask && (
        <KSheet title="Ask Keeper" onClose={() => setSheet(null)}>
          {ask}
        </KSheet>
      )}
    </section>
  );
}

/** One exception: a plain-verb title, the facts with PR numbers small, at most one reading (hollow dot, its age, "not
 *  right" hides it on this device), and a button that opens a thread, never a mutation. */
function Exception({ x, now, hidden, onWrong, onOpen }: { x: NowException; now: number; hidden: boolean; onWrong(): void; onOpen(id: string): void }) {
  return (
    <div class={`kn-x${x.bad ? " bad" : ""}`} data-kind={x.kind}>
      <div class="kn-xb">
        <div class="kn-xt">{x.title}</div>
        <p class="kn-xf">
          {x.text} {x.small && <small>{x.small}</small>}
        </p>
        {x.inferred && !hidden && (
          <div class="kn-infw">
            <p class="kl inf kn-inf">
              <span class="kl-dot" aria-hidden="true" />
              <span class="vh">Keeper's reading: </span>
              <span class="kl-t">{x.inferred.text}</span>
            </p>
            <div class="kn-infm">
              <span class="tnum">{relTime(x.inferred.at, now)} ago</span>
              <span aria-hidden="true">·</span>
              <button type="button" class="kn-link" onClick={onWrong}>
                not right
              </button>
            </div>
          </div>
        )}
      </div>
      <div class="kn-xa">
        <button type="button" class="btn sm" onClick={() => onOpen(x.thread)}>
          <span class="ell">{x.button}</span>
        </button>
      </div>
    </div>
  );
}

/** A project's block: its name, then only what the count bar cannot say (merged since the anchor, merged and not live),
 *  each a press away from its named list, and its goals of several threads with their stage and newest activity. */
function ProjectBlock({ pj, threads, list, setList, onOpen, since }: { pj: NowProject; threads: Record<string, Thread>; list: string | null; setList(v: string | null): void; onOpen(id: string): void; since: string | null }) {
  const toggle = (k: string) => setList(list === k ? null : k);
  const items = (xs: NowItem[]) => (
    <ul class="kn-list">
      {xs.map((x, i) => (
        <li key={`${x.id}:${i}`}>
          <button type="button" class="kn-th ell" onClick={() => onOpen(x.id)}>
            {threads[x.id]?.title || x.title}
          </button>
          {x.pr && <small>{x.pr}</small>}
        </li>
      ))}
    </ul>
  );
  return (
    <div class="kn-pj" data-project={pj.key}>
      <div class="kn-pjh">
        <span class="kn-pjn">{pj.name || "No project"}</span>
        {pj.merged.length > 0 && (
          <button type="button" class="kn-c" aria-expanded={list === `m:${pj.key}`} onClick={() => toggle(`m:${pj.key}`)}>
            <span>
              {pj.merged.length} merged {since ? "since you looked" : "in the last day"}
            </span>
            <Chev open={list === `m:${pj.key}`} />
          </button>
        )}
        {pj.notLive.length > 0 && (
          <button type="button" class="kn-c bad" aria-expanded={list === `n:${pj.key}`} onClick={() => toggle(`n:${pj.key}`)}>
            <span>{pj.notLive.length} not live yet</span>
            <Chev open={list === `n:${pj.key}`} />
          </button>
        )}
      </div>
      {list === `m:${pj.key}` && items(pj.merged)}
      {list === `n:${pj.key}` && items(pj.notLive)}
      {pj.goals.map((g) => (
        <Goal key={g.key} g={g} threads={threads} open={list === `g:${g.key}`} onToggle={() => toggle(`g:${g.key}`)} onOpen={onOpen} />
      ))}
    </div>
  );
}

function Goal({ g, threads, open, onToggle, onOpen }: { g: NowGoal; threads: Record<string, Thread>; open: boolean; onToggle(): void; onOpen(id: string): void }) {
  const w = g.working ? threads[g.working] : undefined;
  const activity = w ? runningLine(w) : g.activity;
  return (
    <div class="kn-g">
      <button type="button" class="kn-gh" aria-expanded={open} onClick={onToggle}>
        <span class="kn-gt">{g.title}</span>
        <span class="kn-gmeta">
          <span class="kn-stage">{stageWord(g.stage)}</span>
          <small class="tnum">
            {g.threads.length} thread{g.threads.length === 1 ? "" : "s"}
          </small>
          <Chev open={open} />
        </span>
      </button>
      {activity && (
        <p class="kn-ga ell">
          {g.working && <span class="kn-dot" aria-hidden="true" />}
          <span>{activity}</span>
        </p>
      )}
      {open && (
        <ul class="kn-list">
          {g.threads.map((t) => (
            <li key={t.id}>
              <button type="button" class="kn-th ell" onClick={() => onOpen(t.id)}>
                {threads[t.id]?.title || t.title || "a thread"}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** Ready to settle, folded: the list is frozen while it is open (what arrives does not move it), ticked from facts only;
 *  Settle N runs the owner's settle on each, with "N settled · Undo" for 10 s and no focus taken. */
function SettleBlock({ items, onDone, onTouch }: { items: NowSettle[]; onDone(): void; onTouch(): void }) {
  const api = useApi();
  const [frozen, setFrozen] = useState<NowSettle[] | null>(null);
  const [ticks, setTicks] = useState<Set<string>>(new Set());
  const [undo, setUndo] = useState<{ ids: NowSettle[]; until: number } | null>(null);
  useEffect(() => {
    if (!undo) return;
    const t = setTimeout(() => setUndo(null), Math.max(0, undo.until - Date.now()));
    return () => clearTimeout(t);
  }, [undo]);
  const ready = items.filter((x) => x.ready).length;
  const openList = () => {
    setFrozen(items);
    setTicks(new Set(items.filter((x) => x.ready).map((x) => x.thread)));
  };
  const settle = async () => {
    const done: NowSettle[] = [];
    for (const x of frozen ?? []) {
      if (!ticks.has(x.thread)) continue;
      const r = await api.command(x.host, "thread.settle", x.thread);
      if (r.ok) done.push(x);
    }
    setFrozen(null);
    if (done.length) setUndo({ ids: done, until: Date.now() + UNDO_MS });
    onDone();
  };
  const runUndo = async () => {
    const u = undo;
    setUndo(null);
    for (const x of u?.ids ?? []) await api.command(x.host, "thread.unsettle", x.thread);
    onDone();
  };
  return (
    <div class="kn-settle" onPointerDown={onTouch}>
      {!frozen ? (
        <button type="button" class="kn-more" aria-expanded={false} onClick={openList}>
          <span>{ready ? `${ready} ready to settle` : "Ready to settle"}</span>
          <Chev dir="right" />
        </button>
      ) : (
        <div class="kn-sl">
          <div class="kn-xt">Ready to settle</div>
          {frozen.map((x) => (
            <label key={x.thread} class={`kn-tick${x.ready ? "" : " off"}`}>
              <input
                type="checkbox"
                checked={ticks.has(x.thread)}
                onChange={() => {
                  const s = new Set(ticks);
                  if (s.has(x.thread)) s.delete(x.thread);
                  else s.add(x.thread);
                  setTicks(s);
                }}
              />
              <span class="kn-tl">
                <span class="kn-tt">{x.title}</span>
                <span class="kn-tr">{x.reason}</span>
              </span>
            </label>
          ))}
          <div class="kc-acts">
            <button type="button" class="btn p sm" disabled={!ticks.size} onClick={() => void settle()}>
              Settle {ticks.size}
            </button>
            <button type="button" class="btn sm" onClick={() => setFrozen(null)}>
              Not now
            </button>
          </div>
        </div>
      )}
      {undo && (
        <div class="kp-undo" role="status">
          <span>{undo.ids.length} settled</span>
          <button type="button" class="btn sm" onClick={() => void runUndo()}>
            Undo
          </button>
        </div>
      )}
    </div>
  );
}

/** Ask, not chat: one input, one answer card that stays until dismissed, its proposals as buttons with names, and
 *  Earlier for the last five questions. The desktop opens the input in place on the owner's press; the phone shows it in
 *  a sheet the owner opened. */
function AskBox({ host, view, threads, open, onOpen, onAsked, onBusy }: { host: HostId; view: KeeperView; threads: Record<string, Thread>; phone?: boolean; open: boolean; onOpen(id: string): void; onAsked(): void; onBusy(b: boolean): void }) {
  const api = useApi();
  const [text, setText] = useState("");
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState("");
  const [earlier, setEarlier] = useState(false);
  const [shut, setShut] = useState(() => storedGet(ANSWER_KEY));
  const [menu, setMenu] = useState(false);
  const pairs = lanePairs(view.lane);
  const last = pairs[pairs.length - 1];
  const showLast = last && last.a && last.a.id !== shut ? last : null;
  const grant: Grant = view.grants[""] ?? "tidy";
  const title = (id: string) => threads[refOf(host, id)]?.title ?? "a thread";
  const ask = async (q: string) => {
    q = q.trim();
    if (!q || !api.keeperAsk || busy) return;
    setBusy(q);
    onBusy(true);
    setErr("");
    setText("");
    const r = await api.keeperAsk(host, q);
    setBusy(null);
    onBusy(false);
    if (!r.ok) setErr(r.error);
    setShut(null);
    storedSet(ANSWER_KEY, null);
    onAsked();
  };
  const accept = async (pr: KeeperProposal) => {
    for (const s of proposalSteps(pr, host, Date.now())) {
      if (s.kind === "open") onOpen(s.id);
      else if (s.kind === "create") await api.command(host, "thread.create", undefined, s.args);
      else if (s.kind === "host") await api.command(host, s.action, undefined, s.args);
      else await api.command(host, s.action, s.id, s.args);
    }
    await api.command(host, "host.keeper", undefined, { op: "proposal", id: pr.id, state: "accepted" });
    onAsked();
  };
  const decline = async (pr: KeeperProposal) => {
    await api.command(host, "host.keeper", undefined, { op: "proposal", id: pr.id, state: "declined" });
    onAsked();
  };
  const setGrant = async (g: Grant) => {
    setMenu(false);
    await api.command(host, "host.keeper", undefined, { op: "grant", project: "", level: g });
    onAsked();
  };
  const answer = (pair: { q: KeeperMsg; a?: KeeperMsg }, dismiss?: () => void) => (
    <div class="kn-ans" key={pair.q.id}>
      <div class="kn-ansh">
        <p class="kp-q">{pair.q.text}</p>
        {dismiss && (
          <button type="button" class="kc-ic" aria-label="Dismiss the answer" title="Dismiss the answer" onClick={dismiss}>
            <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
              <path d="M4.5 4.5l7 7M11.5 4.5l-7 7" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
            </svg>
          </button>
        )}
      </div>
      {(pair.a?.lines ?? []).map((l, i) => (
        <KLine key={i} l={l} host={host} onOpen={onOpen} titles={threads} />
      ))}
      {pair.a?.error && <p class="kc-note">{pair.a.error}</p>}
      {(pair.a?.proposals ?? []).map((pr) => (
        <div key={pr.id} class={`kp-prop${pr.state ? " " + pr.state : ""}`}>
          <p class="kl inf">
            <span class="kl-dot" aria-hidden="true" />
            <span class="kl-t">
              {pr.why}
              {pr.threads?.length ? ` (${pr.threads.map((id, i) => pr.titles?.[i] || title(id)).join(", ")})` : ""}
              {pr.action === "nudge" && pr.text ? `: "${pr.text}"` : ""}
            </span>
          </p>
          {pr.state ? (
            <span class={`kc-tag ${pr.state}`}>{pr.state === "accepted" ? "Accepted" : "Declined"}</span>
          ) : (
            <div class="kc-acts">
              <button type="button" class="btn p sm" onClick={() => void accept(pr)}>
                {proposalLabel(pr)}
                {pr.threads?.length === 1 ? ` “${pr.titles?.[0] || title(pr.threads[0])}”` : ""}
              </button>
              <button type="button" class="btn sm" onClick={() => void decline(pr)}>
                Not now
              </button>
            </div>
          )}
        </div>
      ))}
    </div>
  );
  if (!open) {
    if (!showLast) return null;
    return <div class="kn-askrow">{answer(showLast, () => (storedSet(ANSWER_KEY, showLast.a!.id), setShut(showLast.a!.id)))}</div>;
  }
  return (
    <div class="kn-ask" aria-label="Ask Keeper">
      {showLast && answer(showLast, () => (storedSet(ANSWER_KEY, showLast.a!.id), setShut(showLast.a!.id)))}
      {busy && <p class="kl fact kp-wait">Keeper is reading…</p>}
      {err && <p class="kc-note">{err}</p>}
      <div class="kp-asks">
        {ASKS.map((q) => (
          <button key={q} type="button" class="kchip" disabled={!!busy} onClick={() => void ask(q)}>
            {q}
          </button>
        ))}
      </div>
      <form
        class="kp-form"
        onSubmit={(e) => {
          e.preventDefault();
          void ask(text);
        }}
      >
        <input class="kp-in" value={text} placeholder={grant === "steer" ? "Ask Keeper, or give it a goal" : "Ask Keeper"} aria-label="Ask Keeper" onInput={(e) => setText((e.target as HTMLInputElement).value)} />
        <button type="submit" class="btn p sm" disabled={!text.trim() || !!busy}>
          Ask
        </button>
      </form>
      <div class="kn-askm">
        {pairs.length > 1 && (
          <button type="button" class="kn-mbtn" aria-expanded={earlier} onClick={() => setEarlier(!earlier)}>
            <span>Earlier</span>
            <Chev open={earlier} />
          </button>
        )}
        <button type="button" class="kn-mbtn" aria-expanded={menu} onClick={() => setMenu(!menu)}>
          <span>What Keeper may do</span>
          <Chev open={menu} />
        </button>
      </div>
      {earlier && pairs.slice(-6, -1).reverse().map((x) => answer(x))}
      {menu && (
        <div class="kp-menu" role="group" aria-label="What Keeper may do">
          {GRANTS.map((g) => (
            <label key={g.id} class={`kp-grant${grant === g.id ? " on" : ""}`}>
              <input type="radio" name={`kgrant-${host}`} checked={grant === g.id} onChange={() => void setGrant(g.id)} />
              <span>
                <b>{g.label}</b>
                <small>{g.hint}</small>
              </span>
            </label>
          ))}
          <p class="kp-budget">
            Today: {view.budget.used.keeper ?? 0} of {view.budget.max.keeper} return cards, {view.budget.used.keeperLane ?? 0} of {view.budget.max.keeperLane} answers. Keeper never answers a question or approves a tool for you.
          </p>
        </div>
      )}
    </div>
  );
}
