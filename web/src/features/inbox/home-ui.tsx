// V0.status-home: the status screen. One component for both fronts (CLAUDE.md): the desktop draws it in the thread
// pane while no thread is open, the phone as its own Status screen. On the phone (useFront) it has 44 px targets and
// one-column tiles (touch, a 360 px screen); the desktop adds its key hints (it has a keyboard).
// V0.home-next-decision: it leads with one of three states: the next decision (a card), all clear (a harbour at rest)
// or host unreachable, which must never pass for all clear.
// V0.status-today-first: then today's main numbers, without a press, and after them the hosts, the quotas and the
// versions. The whole page is one scroll on both fronts: nothing is pinned over it. The desktop's foot goes to the
// bottom of the pane when there is room, because its keys are looked for there; the phone names no keys.

import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { useApi } from "../../api/api-context.ts";
import { clearLine, homeDay, homeMode, homeMoves, hourTicks, nextWake, offLine, openAt, partlyDown, type HomeDay, type HomeMove, homeRunning } from "./home.ts";
import { StateIcon, stateClass } from "../../ui/icons.tsx";
import { type HostInfo, type HostProfiles } from "../hosts/hosts.ts";
import { HostMeters, useLoad } from "../hosts/load-ui.tsx";
import { hostRailNews, stripHosts } from "../hosts/host-load.ts";
import { QuotaCell, quotaName, useQuotas } from "../providers/quota-ui.tsx";
import { UsageBars } from "../providers/usage-ui.tsx";
import { busiestFigure, type Quota } from "../providers/quota.ts";
import { todayHours, todayRange, tokens, type HostUsage } from "../providers/usage.ts";
import { SECTIONS, type Sections } from "./inbox-order.ts";
import { type Conn } from "../../state/store.ts";
import { clockTime, longWeekday, minuteOf } from "../../ui/format.ts";
import { hostVersions } from "../hosts/updates.ts";
import type { Project } from "../../state/types/project.ts";
import type { Thread } from "../../state/types/thread.ts";
import { Button } from "../../ui/index.ts";
import { ProjectIcon } from "../projects/project-ui.tsx";
import { playbookWaitingProjects, type WaitingPlaybookProject } from "../projects/playbook.ts";
import type { ComponentChildren } from "preact";
import { useFront } from "../../app/front.ts";

interface HomeProps {
  /** what the inbox shows (its filters and quiet hours hold here too) */
  sec: Sections;
  /** V0.one-needs-count: what waits for the owner, in Your move's order */
  needs: Thread[];
  projects: Project[];
  /** slice 2b: each host's profiles, for the quota lines' names */
  profiles: HostProfiles;
  hosts: HostInfo[];
  /** the server-adjusted clock */
  now: number;
  loaded: boolean;
  /** the browser's link to Fyr: offline turns the screen to Host unreachable */
  conn: Conn;
  /** Decision 0049 (Pillar 3.2): on Desktop while the inbox list is open (`listOn === true`), drop the redundant
   *  NextDecision top-3 list and SystemStrip HostMeters/Quotas (already visible in the adjacent Inbox and Rail). */
  listOn?: boolean;
  onOpen(id: string): void;
  /** go to Your move in the list */
  onAllNeeds(): void;
  /** V0.round: start a round over Your move */
  onRound(): void;
  /** Open a project's Playbook tab when suggestions or broken probes wait */
  onOpenPlaybook?(projectId: string): void;
  /** the desktop's key hints; the phone has none */
  keys?: [string, string][];
}

export function HomeScreen(p: HomeProps) {
  const { phone } = useFront();
  const listed = useMemo(() => [...p.sec.pinned, ...SECTIONS.flatMap((s) => p.sec[s.key])], [p.sec]);
  const byId = useMemo(() => Object.fromEntries(listed.map((t) => [t.id, t])), [listed]);
  const needs = p.needs;
  const running = useMemo(() => homeRunning(listed), [listed]);
  // eslint-disable-next-line react-hooks/exhaustive-deps -- recomputed once a minute (the minute of now), not on each tick of now
  const wake = useMemo(() => nextWake(listed, p.now), [listed, minuteOf(p.now)]);
  const pbAll = useMemo(() => playbookWaitingProjects(p.projects, p.hosts), [p.projects, p.hosts]);
  const day = longWeekday(p.now);

  if (!p.loaded) {
    return (
      <div class={`home${phone ? " phone" : ""}`} aria-label="Status" aria-busy="true">
        <div class="st-body">
          <header class="st-head">
            <p class="st-day">
              {day} <span class="tnum">{clockTime(new Date(p.now).toISOString())}</span>
            </p>
          </header>
          <div class="st-loading" role="status" aria-label="Loading status">
            <span class="skel" style={{ width: "36%" }} />
            <span class="skel s" style={{ width: "56%" }} />
          </div>
        </div>
      </div>
    );
  }
  const mode = homeMode({ conn: p.conn, hosts: p.hosts, needs: needs.length });
  const down = mode === "off" ? [] : partlyDown(p.hosts, p.now);
  const pbWaiting = mode === "off" ? [] : pbAll;
  const dedup = !phone && !!p.listOn;
  return (
    <div class={`home${phone ? " phone" : ""}`} aria-label="Status" data-mode={mode}>
      <div class="st-body">
        <header class="st-head">
          <p class="st-day">
            {day} <span class="tnum">{clockTime(new Date(p.now).toISOString())}</span>
          </p>
        </header>
        {mode === "off" && <Unreachable text={offLine({ conn: p.conn, hosts: p.hosts })} />}
        {mode === "next" && !dedup && <NextDecision moves={homeMoves(needs.slice(0, 3))} total={needs.length} onOpen={p.onOpen} onAll={p.onAllNeeds} onRound={p.onRound} />}
        {(mode === "clear" || (mode === "next" && dedup)) && (
          <AllClear
            heading={needs.length ? `${needs.length} in Your move` : "Nothing needs you"}
            line={clearLine(running.length, wake?.text ?? null)}
            moving={running}
            onOpen={p.onOpen}
          >
            {needs.length > 0 && <RoundButton onRound={p.onRound} />}
          </AllClear>
        )}
        {down.length > 0 && (
          <p class="st-down" role="status">
            {down.join(" · ")}
          </p>
        )}
        <TodaySection byId={byId} projects={p.projects} hosts={p.hosts} now={p.now} onOpen={p.onOpen} />
        {pbWaiting.length > 0 && p.onOpenPlaybook && <PlaybookStatus items={pbWaiting} onOpen={p.onOpenPlaybook} />}
      </div>
      <SystemStrip hosts={p.hosts} profiles={p.profiles} keys={p.keys} hideMeters={dedup} />
    </div>
  );
}

/** How often the day's tokens are read again while only their sum shows; each minute while the details are open. */
const USAGE_EVERY_MIN = 5;

/** Today's tokens on every host that answers. One read serves the sum and the chart. `hosts` is null until the first
 *  answer, `failed` when there is none to show; a read that fails later keeps the last answer. */
function useTodayUsage(now: number, open: boolean): { can: boolean; hosts: HostUsage[] | null; failed: boolean } {
  const api = useApi();
  const apiRef = useRef(api);
  apiRef.current = api;
  const [hosts, setHosts] = useState<HostUsage[] | null>(null);
  const [failed, setFailed] = useState(false);
  const minute = minuteOf(now);
  const turn = open ? minute : Math.floor(minute / USAGE_EVERY_MIN) * USAGE_EVERY_MIN;
  useEffect(() => {
    const a = apiRef.current;
    if (!a.usage) return;
    let live = true;
    a.usage({ ...todayRange(Date.now()), group: ["hour"] })
      .then((r) => {
        if (!live) return;
        if (r.hosts.length) setHosts(r.hosts);
        setFailed(!r.hosts.length);
      })
      .catch(() => live && setFailed(true));
    return () => {
      live = false;
    };
  }, [turn]);
  return { can: !!api.usage, hosts, failed };
}

/** V0.status-today-first: today's three main numbers, seen without a press, and the chart and the rest of the day in a
 *  fold under them, built only while it is open. The token number's room is held while it is read (U26). */
function TodaySection(p: { byId: Record<string, Thread>; projects: Project[]; hosts: HostInfo[]; now: number; onOpen(id: string): void }) {
  // It stays as the owner left it while the screen is shown.
  const [open, setOpen] = useState(false);
  // eslint-disable-next-line react-hooks/exhaustive-deps -- recomputed once a minute (the minute of now), not on each tick of now
  const day = useMemo(() => homeDay(p.byId, p.projects, p.now), [p.byId, p.projects, minuteOf(p.now)]);
  const usage = useTodayUsage(p.now, open);
  const total = usage.hosts && todayHours(usage.hosts, p.now).reduce((n, h) => n + h.total, 0);
  return (
    <section class="st-day1" aria-label="Today">
      <div class="st-bh">
        <span>Today</span>
      </div>
      <div class="st-sum">
        {usage.can && (
          <div class="st-num" aria-busy={total === null && !usage.failed}>
            {total !== null ? <b class="tnum">{tokens(total)}</b> : usage.failed ? <b>–</b> : <b><i class="skel" /></b>}
            <span>{total === null && usage.failed ? "tokens: no answer" : "tokens"}</span>
          </div>
        )}
        <Num n={day.merges.length} label="merged" />
        <Num n={day.open} label={day.open === 1 ? "open change" : "open changes"} />
      </div>
      <details class="st-fold" open={open} onToggle={(e) => setOpen((e.currentTarget as HTMLDetailsElement).open)}>
        <summary class="st-fh">Chart and details</summary>
        {open && (
          <div class="st-fb">
            <Today day={day} onOpen={p.onOpen} />
            {usage.hosts && <TodayTokens usage={usage.hosts} hosts={p.hosts} now={p.now} />}
          </div>
        )}
      </details>
    </section>
  );
}

/** V0.home-next-decision: the first thread of Your move as a card (its state, its title, its reason and the one thing
 *  to do, which Enter does too on the desktop), the next two as lines, and the rest as a count that opens the list. The
 *  card is a button's target only: nothing here takes the focus by itself (U26). */
function NextDecision({ moves, total, onOpen, onAll, onRound }: { moves: HomeMove[]; total: number; onOpen(id: string): void; onAll(): void; onRound(): void }) {
  const { keys } = useFront();
  const [first, ...rest] = moves;
  const t = first.thread;
  return (
    <section class="st-next" aria-label="Your move">
      <div class="st-bh">
        <span>Your move</span>
        <b class="st-cnt tnum">{total}</b>
      </div>
      <article class="st-card" data-id={t.id}>
        <div class="st-cs">
          <StateIcon state={t.attention.state} size={16} />
          <b class={stateClass(t.attention.state)}>{first.state}</b>
          {t.project && <span class="ell">{t.project}</span>}
        </div>
        <h2 class="st-ct">{t.title}</h2>
        {first.meta && <p class="st-cr">{first.meta}</p>}
        <div class="st-ca">
          <Button variant="primary" class="btn p st-go" kbd={keys ? "Enter" : undefined} onClick={() => onOpen(t.id)}>
            {first.verb}
          </Button>
          <RoundButton onRound={onRound} />
        </div>
      </article>
      {rest.map((m) => (
        <button type="button" key={m.thread.id} class="st-nl" data-id={m.thread.id} onClick={() => onOpen(m.thread.id)}>
          <StateIcon state={m.thread.attention.state} size={14} />
          <b class={`st-nls ${stateClass(m.thread.attention.state)}`}>{m.state}</b>
          <span class="st-nlt ell">{m.thread.title}</span>
          <span class="st-nlv">{m.verb}</span>
        </button>
      ))}
      {total > moves.length && (
        <button type="button" class="st-more" onClick={onAll}>
          All {total} in Your move →
        </button>
      )}
    </section>
  );
}

/** V0.round: answer Your move one card at a time. */
function RoundButton({ onRound }: { onRound(): void }) {
  const { keys } = useFront();
  return (
    <Button class="btn st-go st-round" kbd={keys ? "a" : undefined} onClick={onRound}>
      Start round
    </Button>
  );
}

/** V0.home-next-decision, V0.ux-inbox-vocabulary-queue: calm harbour status: "Nothing needs you" when clear (or
 *  "N in Your move" on Desktop when the inbox list is open beside it), one line for moving threads and next wake, and
 *  a still strip with a segment per moving thread. V0.round ends on it too, with its button as `children`. */
export function AllClear({ heading = "Nothing needs you", line, moving, onOpen, children }: { heading?: string; line: string; moving: Thread[]; onOpen(id: string): void; children?: ComponentChildren }) {
  return (
    <section class="st-clear" aria-label={heading === "Nothing needs you" ? "All clear" : "Status summary"}>
      <Harbour />
      <h2 class="st-ch">{heading}</h2>
      <p class="st-cl">{line}</p>
      {children}
      {moving.length > 0 && (
        <div class="st-strip" aria-label={`${moving.length} moving`}>
          {moving.map((t) => (
            <button type="button" key={t.id} class="st-seg" title={t.title} aria-label={t.title} onClick={() => onOpen(t.id)} />
          ))}
        </div>
      )}
    </section>
  );
}

/** Compact Status section listing active projects whose playbook has broken/unallowed probes or pending suggestions. */
function PlaybookStatus({ items, onOpen }: { items: WaitingPlaybookProject[]; onOpen(id: string): void }) {
  const total = items.reduce((n, x) => n + x.waiting, 0);
  return (
    <section class="st-pb" aria-label="Playbook">
      <div class="st-bh">
        <span>Playbook</span>
        <b class="st-cnt tnum">{total}</b>
      </div>
      {items.map((x) => (
        <button type="button" key={x.id} class={`st-pbr${x.broken ? " bad" : ""}`} onClick={() => onOpen(x.id)}>
          <ProjectIcon project={x.project} name={x.project.name} size={18} />
          <span class="st-nlt ell">{x.project.name}</span>
          <span class={`st-pbm ell${x.broken ? " bad" : ""}`}>{x.summary}</span>
          <span class="st-nlv">Review</span>
        </button>
      ))}
    </section>
  );
}

/** V0.home-next-decision: no answer from Fyr or from any host. The same harbour, but dark: the lighthouse greyed, the
 *  horizon broken, and the failed diamond with its words in signal ink, so an empty lane never reads as a calm one. */
export function Unreachable({ text }: { text: string }) {
  return (
    <section class="st-off" role="status" aria-label="Host unreachable">
      <Harbour off />
      <h2 class="st-ch">
        <StateIcon state="failed" size={18} />
        Host unreachable
      </h2>
      <p class="st-cl">{text}</p>
    </section>
  );
}

/** The harbour at rest (V0.harbour-render): Fyr's lighthouse on its islet in a calm sea, rendered with Blender
 *  (design/harbour/harbour.py) from the logo's own model. An evening for the light theme and a night with the beams lit
 *  for the dark one; CSS shows the one that fits the theme. Still: a picture, never motion. */
function Harbour({ off }: { off?: boolean }) {
  return (
    <div class={`st-hb${off ? " off" : ""}`} aria-hidden="true">
      <img class="st-hbd" src="/harbour/day.webp" alt="" width={480} height={180} decoding="async" />
      <img class="st-hbn" src="/harbour/night.webp" alt="" width={480} height={180} decoding="async" />
    </div>
  );
}

const hhmm = (at: number) => clockTime(new Date(at).toISOString());

/** V0.usage-page: today's tokens, one bar per local hour from midnight to now (the hour now drawn lighter: it is still
 *  filling). One series, one hue, no legend; a bar names its hour and count on hover, and Settings → Usage has the
 *  table. The sum stands above the fold; here are the busiest hour and the hosts whose tokens are not in the sum. */
function TodayTokens({ usage, hosts, now }: { usage: HostUsage[]; hosts: HostInfo[]; now: number }) {
  const { phone } = useFront();
  const hours = todayHours(usage, now);
  const total = hours.reduce((n, h) => n + h.total, 0);
  const missing = hosts.filter((h) => !usage.some((u) => u.host === h.name)).map((h) => h.name);
  if (!total && !missing.length) return null;
  const peak = hours.reduce((a, b) => (b.total > a.total ? b : a));
  const ticks = (phone ? [0, 12] : [0, 6, 12, 18]).filter((h) => h < hours.length);
  return (
    <section class="st-blk st-tokens" aria-label="Today's tokens">
      <div class="st-bh">
        <span>Tokens per hour</span>
      </div>
      {total > 0 && (
        <p class="st-cap">
          Busiest hour {peak.at}, {tokens(peak.total)} tokens
        </p>
      )}
      {missing.length > 0 && <p class="st-cap">Not counted, no answer: {missing.join(", ")}</p>}
      {total > 0 && <UsageBars bars={hours} label={`Tokens per hour today: ${tokens(total)} so far`} ticks={ticks} cls="st-ug" />}
    </section>
  );
}

/** V0.day-chart: the day so far: four numbers (not the two that stand above the fold), then the open changes from midnight to now as a step area, with a dot
 *  on the axis for each merge. Hover (or a touch) shows the time and the open count; a dot near the pointer names the
 *  merge, and a click on it opens its thread. The phone's chart is shorter and its numbers sit two by two (a 360 px
 *  screen). */
function Today({ day, onOpen }: { day: HomeDay; onOpen(id: string): void }) {
  const { phone } = useFront();
  const box = useRef<HTMLDivElement>(null);
  const [w, setW] = useState(0);
  const [hx, setHx] = useState<number | null>(null);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setW(el.clientWidth));
    ro.observe(el);
    setW(el.clientWidth);
    return () => ro.disconnect();
  }, []);
  const quiet = day.steps.length === 1 && day.steps[0].open === 0 && !day.started;
  const H = phone ? 96 : 120;
  const pad = { l: 26, r: 8, t: 10, b: 20 };
  const top = Math.max(2, day.peak);
  const span = Math.max(1, day.to - day.from);
  const x = (at: number) => pad.l + ((at - day.from) / span) * Math.max(0, w - pad.l - pad.r);
  const y = (n: number) => pad.t + (1 - n / top) * (H - pad.t - pad.b);
  const base = y(0);
  let line = "";
  day.steps.forEach((s, i) => {
    const sx = x(s.at);
    line += i === 0 ? `M${sx},${y(s.open)}` : `H${sx}V${y(s.open)}`;
  });
  line += `H${x(day.to)}`;
  const area = `${line}V${base}H${x(day.from)}Z`;
  const at = hx === null ? null : day.from + ((hx - pad.l) / Math.max(1, w - pad.l - pad.r)) * span;
  const near = hx === null ? undefined : day.merges.find((m) => Math.abs(x(m.at) - hx) <= 8);
  const point = (e: PointerEvent) => {
    const r = (e.currentTarget as SVGElement).getBoundingClientRect();
    const px = e.clientX - r.left;
    setHx(px < pad.l || px > w - pad.r ? null : px);
  };
  const tipAt = near ? near.at : at;
  const tipLeft = hx === null ? 0 : Math.min(Math.max(hx, 70), w - 70);
  return (
    <section class="st-blk st-today" aria-label="Today">
      <div class="st-bh">
        <span>Changes</span>
      </div>
      <div class="st-nums">
        <Num n={day.finished} label="finished" />
        <Num n={day.opened} label="opened" />
        <Num n={day.peak} label="most open at once" />
        <Num n={day.started} label={day.started === 1 ? "thread started" : "threads started"} />
      </div>
      {!quiet && (
        <div class="st-chart" ref={box} style={{ height: `${H}px` }}>
          {w > 0 && (
            <svg width={w} height={H} role="img" aria-label={`Open changes today: ${day.steps[0].open} at midnight, ${day.open} now, peak ${day.peak}; ${day.merges.length} merged`} onPointerMove={point} onPointerDown={point} onPointerLeave={() => setHx(null)} onClick={() => near && onOpen(near.thread)} style={{ cursor: near ? "pointer" : "default" }}>
              {[0, top].map((n) => (
                <g key={n}>
                  <line class="st-grid" x1={pad.l} x2={w - pad.r} y1={y(n)} y2={y(n)} />
                  <text class="st-ax" x={pad.l - 6} y={y(n) + 3} text-anchor="end">
                    {n}
                  </text>
                </g>
              ))}
              {hourTicks(day.from, day.to, phone ? 4 : 6).filter((t) => x(t) < w - pad.r - 16).map((t) => (
                <text key={t} class="st-ax" x={x(t)} y={H - 5} text-anchor="middle">
                  {hhmm(t)}
                </text>
              ))}
              <path class="st-area" d={area} />
              <path class="st-ln" d={line} />
              <circle class="st-now" cx={x(day.to)} cy={y(day.open)} r={3.5} />
              {day.merges.map((m) => (
                <circle key={`${m.thread}${m.at}`} class={`st-mg${near === m ? " hot" : ""}`} cx={x(m.at)} cy={base} r={near === m ? 5 : 4} />
              ))}
              {hx !== null && <line class="st-cross" x1={near ? x(near.at) : hx} x2={near ? x(near.at) : hx} y1={pad.t} y2={base} />}
            </svg>
          )}
          {hx !== null && tipAt !== null && (
            <div class="st-tip" style={{ left: `${tipLeft}px` }}>
              <span class="tnum">{hhmm(tipAt)}</span> · <b class="tnum">{openAt(day, tipAt)}</b> open
              {near && (
                <div class="ell">
                  <b class="st-k merged">Merged</b> {near.text}
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </section>
  );
}

function Num({ n, label }: { n: number; label: string }) {
  return (
    <div class="st-num">
      <b class="tnum">{n}</b>
      <span>{label}</span>
    </div>
  );
}



/** The machines and the quotas, last on the page: each host's two meters in words, every provider's quota, the versions
 *  folded (a build's id is not status, INFORMATION rule 3) and, on the desktop, its keys. When `hideMeters` is true
 *  (Desktop with inbox list + rail open), the host meters and quotas are omitted: the rail beside it has them. */
function SystemStrip({ hosts, profiles, keys, hideMeters }: { hosts: HostInfo[]; profiles: HostProfiles; keys?: [string, string][]; hideMeters?: boolean }) {
  const versions = hostVersions(hosts); // V0.versioned-releases
  const foot = (versions.length > 0 || !!keys?.length) && (
    <div class="st-meta2">
      {versions.length > 0 && (
        <details class="st-vers">
          <summary class="st-fh">{versions.length > 1 ? "Fyr versions" : "Fyr version"}</summary>
          <ul>
            {versions.map((v) => (
              <li class="st-ver" key={v}>
                {v}
              </li>
            ))}
          </ul>
        </details>
      )}
      {!!keys?.length && (
        <span class="st-keys">
          {keys.map(([k, l]) => (
            <span key={k}>
              <kbd>{k}</kbd> {l}
            </span>
          ))}
        </span>
      )}
    </div>
  );
  if (hideMeters) {
    return foot ? (
      <footer class="st-sys" aria-label="Host info and keys">
        {foot}
      </footer>
    ) : null;
  }
  return <SystemStripFull hosts={hosts} profiles={profiles} foot={foot} />;
}

function SystemStripFull({ hosts, profiles, foot }: { hosts: HostInfo[]; profiles: HostProfiles; foot: ComponentChildren }) {
  const strip = stripHosts(useLoad(), hosts);
  // One with many windows takes a whole row, so these come last and leave no hole in the grid.
  const quotas = [...useQuotas()].sort((a, b) => Number(isWide(a)) - Number(isWide(b)));
  if (!strip.length && !quotas.length && !foot) return null;
  // One host is not named, as on the rail (V0.140).
  const several = strip.length > 1;
  // V0.calm-5x: surface only abnormal hosts (offline / overloaded / queued / undeclared / leftovers) and nearly spent
  // quotas immediately; fold calm hosts and remaining quotas into a disclosure one click away without duplicating them.
  const abnormalHosts = strip.filter((h) => !h.load || hostRailNews(h.load));
  const calmHosts = strip.filter((h) => !!h.load && !hostRailNews(h.load));
  const hotQuotas = quotas.filter((q) => !!busiestFigure(q)?.hot);
  const calmQuotas = quotas.filter((q) => !busiestFigure(q)?.hot);
  const hasFolded = calmHosts.length > 0 || calmQuotas.length > 0;
  return (
    <footer class="st-sys" aria-label="Hosts and quotas">
      {abnormalHosts.length > 0 && (
        <section class="st-sysr" aria-label="Hosts needing attention">
          <div class="st-bh">{several ? "Hosts" : "Host"}</div>
          <div class="st-hosts">
            {abnormalHosts.map((h) => (
              <span class="st-host" key={h.name}>
                <HostMeters h={h.load} offline={!h.load} name={several ? h.name : undefined} full={h.name} words />
              </span>
            ))}
          </div>
        </section>
      )}
      {hotQuotas.length > 0 && (
        <section class="st-sysr" aria-label="Quotas near limit">
          <div class="st-bh">Quota near limit</div>
          <div class="st-qs">
            {hotQuotas.map((q) => (
              <span class={`st-q${isWide(q) ? " wide" : ""}`} key={`${(q.on?.[0] ?? q).hostId ?? q.host ?? ""}:${(q.on?.[0] ?? q).profile}`}>
                <QuotaCell q={q} name={quotaName(q, profiles)} />
              </span>
            ))}
          </div>
        </section>
      )}
      {hasFolded && (
        <details class="st-fold">
          <summary class="st-fh">Hosts and quotas</summary>
          <div class="st-fb">
            {calmHosts.length > 0 && (
              <section class="st-sysr" aria-label="Hosts">
                <div class="st-bh">{several ? "Hosts" : "Host"}</div>
                <div class="st-hosts">
                  {calmHosts.map((h) => (
                    <span class="st-host" key={h.name}>
                      <HostMeters h={h.load} offline={!h.load} name={several ? h.name : undefined} full={h.name} words />
                    </span>
                  ))}
                </div>
              </section>
            )}
            {calmQuotas.length > 0 && (
              <section class="st-sysr" aria-label="Quotas">
                <div class="st-bh">Quota used</div>
                <div class="st-qs">
                  {calmQuotas.map((q) => (
                    <span class={`st-q${isWide(q) ? " wide" : ""}`} key={`${(q.on?.[0] ?? q).hostId ?? q.host ?? ""}:${(q.on?.[0] ?? q).profile}`}>
                      <QuotaCell q={q} name={quotaName(q, profiles)} />
                    </span>
                  ))}
                </div>
              </section>
            )}
          </div>
        </details>
      )}
      {foot}
    </footer>
  );
}

const isWide = (q: Quota) => (q.windows?.length ?? 0) > 2;
