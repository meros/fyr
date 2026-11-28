// Decision 0044 (Keeper) on both fronts (CLAUDE.md): the return card docked at the top of a thread's conversation, and
// the Keeper panel of the Status home (tracks, loose ends, the brief, the lane). One component each for desktop and
// phone; the phone passes `phone` for its 44 px targets (touch) and one column (a 360 px screen).
//
// U26 (never interrupt): nothing here takes the focus or moves what the owner reads. A return card that arrives while
// the thread is open does not dock under the owner: a docked card keeps its place and offers "New card" in its header
// line (same height), and with no card docked the new one waits for the next visit (its decision is on the row already).
// The panel holds new data while the owner types in the lane or the pointer is over it, and offers "N updates".

import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { useApi } from "./api-context.ts";
import { openFileLink, useFileLinks } from "./file-view-ui.tsx";
import { ref as refOf } from "./hostfeed.ts";
import type { HostId } from "./hostid.ts";
import {
  GRANTS,
  STAGE_LABEL,
  briefDue,
  cardKey,
  cardParts,
  decisionLabel,
  dockedCard,
  proposalLabel,
  proposalSteps,
  refLabel,
  refTarget,
  trackChanged,
  type Grant,
  type KeeperMsg,
  type KeeperProposal,
  type KeeperView,
  type Track,
} from "./keeper.ts";
import { storedGet, storedSet } from "./prefs.ts";
import { clockTime } from "./format.ts";
import type { KeeperCard, KeeperDecision, KeeperLine, KeeperRef, Thread } from "./types.ts";

const FOLD_KEY = "fyr.keeper.fold:";

/** One evidence chip: it opens the exact thing (a PR, a check run, a file line, a thread, a track). */
function Chip({ r, host, onOpen, onTrack }: { r: KeeperRef; host: string; onOpen?: (id: string) => void; onTrack?: (id: string) => void }) {
  const to = refTarget(r, host);
  const label = refLabel(r);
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
export function KLine({ l, host, onOpen, onTrack }: { l: KeeperLine; host: string; onOpen?: (id: string) => void; onTrack?: (id: string) => void }) {
  return (
    <p class={`kl ${l.kind === "inferred" ? "inf" : "fact"}`}>
      {l.kind === "inferred" && <span class="kl-dot" aria-hidden="true" />}
      {l.kind === "inferred" && <span class="vh">Keeper's reading: </span>}
      <span class="kl-t">{l.text}</span>
      {(l.refs ?? []).map((r, i) => (
        <Chip key={i} r={r} host={host} onOpen={onOpen} onTrack={onTrack} />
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
  const onFile = (e: Event) => openFileLink(e, t.hostId, t.id, api.fileUrl);
  const d = k.decision;
  return (
    <section class={`kc${phone ? " m" : ""}${k.stale ? " stale" : ""}`} aria-label="Keeper's return card" data-keeper-card={cardKey(k)}>
      <div class="kc-h">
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
          <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true" class={open ? "up" : ""}>
            <path d="M4 6l4 4 4-4" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>
        <button type="button" class="kc-ic" title="Dismiss the card" aria-label="Dismiss the card" onClick={() => run("thread.dismissKeeper")}>
          <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
            <path d="M4.5 4.5l7 7M11.5 4.5l-7 7" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
          </svg>
        </button>
      </div>
      {open && (
        <div class="kc-b" ref={box} onClick={onFile} onKeyDown={onFile}>
          {cardParts(k).map((p) => (
            <div key={p.key} class="kc-p" data-part={p.key}>
              <div class="kc-ph">{p.head}</div>
              {p.lines.map((l, i) => (
                <KLine key={i} l={l} host={t.hostId} />
              ))}
            </div>
          ))}
          {d && (
            <div class="kc-p kc-d" data-part="decision">
              <div class="kc-ph">Your decision</div>
              <KLine l={d} host={t.hostId} />
              <DecisionButton d={d} run={run} setTab={setTab} />
            </div>
          )}
          {k.error && <p class="kc-note">Keeper wrote no lines of its own ({k.error}); these are Fyr's facts.</p>}
          <p class="kc-how">Plain lines are Fyr's facts. Lines with a hollow dot are Keeper's reading. Written {clockTime(k.at)}.</p>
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
// The Keeper panel of the Status home (V0.keeper-tracks, V0.keeper-brief, V0.keeper-lane, V0.keeper-steer).

interface PanelProps {
  /** the hosts with a Keeper, the first is the lane's */
  hosts: { id: HostId; name: string }[];
  /** every thread the front holds, by ref, for titles */
  threads: Record<string, Thread>;
  now: number;
  phone?: boolean;
  onOpen(id: string): void;
}

const ASKS = ["Where do things stand?", "What can I close?", "What should I do first?"];
const UNDO_MS = 5000;

/** The panel: the brief, the tracks, the loose ends and the lane, for one host. */
export function KeeperPanel(p: PanelProps) {
  const api = useApi();
  const [hi, setHi] = useState(0);
  const host = p.hosts[Math.min(hi, p.hosts.length - 1)];
  const [view, setView] = useState<KeeperView | null>(null);
  const [pending, setPending] = useState<KeeperView | null>(null);
  const [briefing, setBriefing] = useState(false);
  const [openTrack, setOpenTrack] = useState<string | null>(null);
  const [menu, setMenu] = useState(false);
  const [text, setText] = useState("");
  const [asking, setAsking] = useState<string | null>(null);
  const [askErr, setAskErr] = useState("");
  const [undo, setUndo] = useState<{ label: string; steps: { action: string; id: string }[]; until: number } | null>(null);
  const holding = useRef(false);
  const root = useRef<HTMLElement>(null);
  const briefAsked = useRef(false);
  const hostId = host?.id;

  const load = async (apply: boolean) => {
    if (!hostId || !api.keeper) return;
    const r = await api.keeper(hostId);
    if (!r.ok) return;
    if (!apply && holding.current) setPending(r.data);
    else (setView(r.data), setPending(null));
  };
  const loadRef = useRef(load);
  loadRef.current = load;
  useEffect(() => {
    setView(null);
    briefAsked.current = false;
    void loadRef.current(true);
    const iv = setInterval(() => void loadRef.current(false), 60_000);
    return () => {
      clearInterval(iv);
      // Leaving the panel is the look: the brief and the dots are "since you looked" (V0.keeper-brief).
      if (hostId) void api.command(hostId, "host.keeper", undefined, { op: "seen" });
    };
  }, [hostId, api]);
  // The brief is written when it is due (a return after 30 min, the morning, the end of the day), once per visit.
  useEffect(() => {
    if (!view || !hostId || !api.keeperBrief || briefAsked.current) return;
    const due = briefDue(view.seenAt, view.brief?.at, Date.now());
    if (!due) return;
    briefAsked.current = true;
    setBriefing(true);
    void api.keeperBrief(hostId, due).then((r) => {
      setBriefing(false);
      if (r.ok) setView((v) => (v ? { ...v, brief: r.data } : v));
    });
  }, [view, hostId, api]);
  useEffect(() => {
    if (!undo) return;
    const t = setTimeout(() => setUndo(null), Math.max(0, undo.until - Date.now()));
    return () => clearTimeout(t);
  }, [undo]);

  if (!host || !api.keeper) return null;
  if (!view) return null;
  const tid = (id: string) => refOf(host.id, id);
  const title = (id: string) => p.threads[tid(id)]?.title ?? id;
  const trackById = new Map(view.tracks.map((t) => [t.id, t]));
  const live = view.tracks.filter((t) => t.stage !== "settled" || trackChanged(t, view.seenAt));
  const grant: Grant = view.grants[""] ?? "tidy";
  const hold = (on: boolean) => {
    holding.current = on;
    if (!on && pending && document.activeElement?.closest?.(".kp") == null) (setView(pending), setPending(null));
  };

  const ask = async (q: string, track?: string) => {
    q = q.trim();
    if (!q || !api.keeperAsk || asking) return;
    setAsking(q);
    setAskErr("");
    const mine: KeeperMsg = { id: `local_${Date.now()}`, from: "owner", text: q, track, at: new Date().toISOString() };
    setView((v) => (v ? { ...v, lane: [...v.lane, mine] } : v));
    setText("");
    const r = await api.keeperAsk(host.id, q, track);
    setAsking(null);
    if (!r.ok) setAskErr(r.error);
    await load(true);
  };

  const accept = async (m: KeeperMsg, pr: KeeperProposal) => {
    const steps = proposalSteps(pr, host.id, Date.now());
    const undoable: { action: string; id: string }[] = [];
    for (const s of steps) {
      if (s.kind === "open") p.onOpen(s.id);
      else if (s.kind === "create") await api.command(host.id, "thread.create", undefined, s.args);
      else if (s.kind === "host") await api.command(host.id, s.action, undefined, s.args);
      else {
        const r = await api.command(host.id, s.action, s.id, s.args);
        const back = { "thread.settle": "thread.unsettle", "thread.snooze": "thread.unsnooze", "thread.pin": "thread.unpin" }[s.action];
        if (r.ok && back) undoable.push({ action: back, id: s.id });
      }
    }
    await api.command(host.id, "host.keeper", undefined, { op: "proposal", id: pr.id, state: "accepted" });
    if (undoable.length) setUndo({ label: `${proposalLabel(pr)}: done`, steps: undoable, until: Date.now() + UNDO_MS });
    void m;
    await load(true);
  };
  const decline = async (pr: KeeperProposal) => {
    await api.command(host.id, "host.keeper", undefined, { op: "proposal", id: pr.id, state: "declined" });
    await load(true);
  };
  const runUndo = async () => {
    const u = undo;
    setUndo(null);
    if (!u) return;
    for (const s of u.steps) await api.command(host.id, s.action, s.id);
    await load(true);
  };
  const setGrant = async (g: Grant) => {
    setMenu(false);
    const r = await api.command(host.id, "host.keeper", undefined, { op: "grant", project: "", level: g });
    if (r.ok) await load(true);
  };

  return (
    <section
      ref={root}
      class={`kp st-blk${p.phone ? " m" : ""}`}
      aria-label="Keeper"
      onPointerEnter={(e) => e.pointerType === "mouse" && hold(true)}
      onPointerLeave={(e) => e.pointerType === "mouse" && hold(false)}
      onFocusIn={() => hold(true)}
      onFocusOut={(e) => !root.current?.contains(e.relatedTarget as Node | null) && hold(false)}
    >
      <div class="st-bh kp-h">
        <span>Keeper{view.brief ? ` · since ${clockTime(view.brief.since)}` : ""}</span>
        {pending && (
          <button type="button" class="kp-pill" onClick={() => (setView(pending), setPending(null))}>
            Updates
          </button>
        )}
        {p.hosts.length > 1 && (
          <select class="kp-host" value={hi} onChange={(e) => setHi(Number((e.target as HTMLSelectElement).value))} aria-label="Host">
            {p.hosts.map((h, i) => (
              <option key={h.id} value={i}>
                {h.name}
              </option>
            ))}
          </select>
        )}
        <button type="button" class="kc-ic kp-more" aria-expanded={menu} aria-label="Keeper settings" title="Keeper settings" onClick={() => setMenu(!menu)}>
          <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
            <circle cx="3.5" cy="8" r="1.3" fill="currentColor" />
            <circle cx="8" cy="8" r="1.3" fill="currentColor" />
            <circle cx="12.5" cy="8" r="1.3" fill="currentColor" />
          </svg>
        </button>
      </div>
      {menu && (
        <div class="kp-menu" role="group" aria-label="What Keeper may do">
          {GRANTS.map((g) => (
            <label key={g.id} class="kp-grant">
              <input type="radio" name={`kgrant-${host.id}`} checked={grant === g.id} onChange={() => void setGrant(g.id)} />
              <span>
                <b>{g.label}</b>
                <small>{g.hint}</small>
              </span>
            </label>
          ))}
          <p class="kp-budget">
            Today: {view.budget.used.keeper ?? 0} of {view.budget.max.keeper} return cards, {view.budget.used.keeperLane ?? 0} of {view.budget.max.keeperLane} briefs and answers. Keeper never answers a question or approves a tool for you.
          </p>
        </div>
      )}

      {(view.brief?.lines.length || briefing) && (
        <div class="kp-brief" aria-label="Brief">
          {briefing && !view.brief?.lines.length && <p class="kl fact kp-wait">Keeper is reading what changed…</p>}
          {view.brief?.lines.map((l, i) => (
            <KLine key={i} l={l} host={host.id} onOpen={p.onOpen} onTrack={setOpenTrack} />
          ))}
          {!!view.brief?.more && <p class="kp-more-l">and {view.brief.more} more tracks moved</p>}
          {view.brief?.error && <p class="kc-note">{view.brief.error}</p>}
        </div>
      )}

      {live.length > 0 && (
        <div class="kp-tracks" aria-label="Tracks">
          {live.map((tr) => (
            <TrackCard key={tr.id} tr={tr} host={host.id} open={openTrack === tr.id} changed={trackChanged(tr, view.seenAt)} title={title} onToggle={() => setOpenTrack(openTrack === tr.id ? null : tr.id)} onOpen={(id) => p.onOpen(tid(id))} onAsk={() => void ask(`Where does "${tr.title}" stand, and what is next?`, tr.id)} />
          ))}
        </div>
      )}

      {view.looseEnds.length > 0 && (
        <div class="kp-loose" aria-label="Loose ends">
          <div class="kc-ph">Loose ends</div>
          {view.looseEnds.map((le, i) => (
            <div key={i} class="kp-le">
              <KLine l={le.line} host={host.id} onOpen={p.onOpen} />
              <button type="button" class="btn sm" onClick={() => p.onOpen(tid(le.thread))}>
                Open
              </button>
            </div>
          ))}
        </div>
      )}

      <div class="kp-lane" aria-label="Ask Keeper">
        {view.lane.slice(-8).map((m) => (
          <div key={m.id} class={`kp-msg ${m.from}`}>
            {m.from === "owner" ? (
              <p class="kp-q">{m.text}</p>
            ) : (
              <>
                {(m.lines ?? []).map((l, i) => (
                  <KLine key={i} l={l} host={host.id} onOpen={p.onOpen} onTrack={setOpenTrack} />
                ))}
                {(m.tracks ?? []).map((id) => trackById.get(id)).filter((x): x is Track => !!x).map((tr) => (
                  <button key={tr.id} type="button" class="kchip" onClick={() => setOpenTrack(tr.id)}>
                    {tr.title} · {STAGE_LABEL[tr.stage]}
                  </button>
                ))}
                {m.error && <p class="kc-note">{m.error}</p>}
                {(m.proposals ?? []).map((pr) => (
                  <div key={pr.id} class={`kp-prop${pr.state ? " " + pr.state : ""}`}>
                    <p class="kl inf">
                      <span class="kl-dot" aria-hidden="true" />
                      <span class="kl-t">
                        {pr.why}
                        {pr.threads?.length ? ` (${pr.threads.map(title).join(", ")})` : ""}
                        {pr.action === "nudge" && pr.text ? `: "${pr.text}"` : ""}
                      </span>
                    </p>
                    {pr.action === "plan" && (
                      <ol class="kp-plan">
                        {(pr.plan ?? []).map((s, i) => (
                          <li key={i}>
                            <b>{s.title}</b> <span class="kp-cwd">{s.cwd}</span>
                          </li>
                        ))}
                      </ol>
                    )}
                    {pr.state ? (
                      <span class="kc-tag">{pr.state === "accepted" ? "Accepted" : "Declined"}</span>
                    ) : (
                      <div class="kc-acts">
                        <button type="button" class="btn p sm" onClick={() => void accept(m, pr)}>
                          {proposalLabel(pr)}
                        </button>
                        <button type="button" class="btn sm" onClick={() => void decline(pr)}>
                          Not now
                        </button>
                      </div>
                    )}
                  </div>
                ))}
              </>
            )}
          </div>
        ))}
        {asking && <p class="kl fact kp-wait">Keeper is reading…</p>}
        {askErr && <p class="kc-note">{askErr}</p>}
        {undo && (
          <div class="kp-undo" role="status">
            <span>{undo.label}</span>
            <button type="button" class="btn sm" onClick={() => void runUndo()}>
              Undo
            </button>
          </div>
        )}
        <div class="kp-asks">
          {ASKS.map((q) => (
            <button key={q} type="button" class="kchip" disabled={!!asking} onClick={() => void ask(q)}>
              {q}
            </button>
          ))}
        </div>
        <form
          class="kp-form"
          onSubmit={(e) => {
            e.preventDefault();
            void ask(text, openTrack ?? undefined);
          }}
        >
          <input class="kp-in" value={text} placeholder={grant === "steer" ? "Ask Keeper, or give it a goal" : "Ask Keeper"} aria-label="Ask Keeper" onInput={(e) => setText((e.target as HTMLInputElement).value)} />
          <button type="submit" class="btn sm" disabled={!text.trim() || !!asking}>
            Ask
          </button>
        </form>
      </div>
    </section>
  );
}

function TrackCard({ tr, host, open, changed, title, onToggle, onOpen, onAsk }: { tr: Track; host: string; open: boolean; changed: boolean; title(id: string): string; onToggle(): void; onOpen(id: string): void; onAsk(): void }) {
  return (
    <div class={`kt${open ? " open" : ""}`} data-track={tr.id}>
      <button type="button" class="kt-h" aria-expanded={open} onClick={onToggle}>
        {changed && <span class="kt-dot" aria-label="Changed since you looked" />}
        <span class="kt-t ell">{tr.title}</span>
        <span class={`kt-st ${tr.stage}`}>{STAGE_LABEL[tr.stage]}</span>
      </button>
      {(tr.facts ?? []).map((l, i) => (
        <KLine key={i} l={l} host={host} />
      ))}
      {tr.line && <KLine l={tr.line} host={host} />}
      {open && (
        <div class="kt-b">
          <ul class="kt-threads">
            {tr.threads.map((id) => (
              <li key={id}>
                <button type="button" class="kt-th ell" onClick={() => onOpen(id)}>
                  {title(id)}
                </button>
              </li>
            ))}
          </ul>
          <div class="kc-acts">
            <button type="button" class="btn sm" onClick={onAsk}>
              Ask about this
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
