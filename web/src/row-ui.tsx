// The inbox rows (V0.91 shape), shared by the desktop list and the phone list so the two stay the same.
// Each front adds only its wrapper (selection, swipes); the phone sets its own sizes in phone.css.

import type { ComponentChildren } from "preact";
import { useContext, useMemo, useState } from "preact/hooks";
import { Button } from "./ui/index.ts";
import type { Change, ChangeNeed, Thread } from "./types.ts";
import { useApi } from "./api-context.ts";
import { useMerge } from "./merge-ui.tsx";
import { DecisionPrimary } from "./decision-ui.tsx";
import { ThreadJob, ThreadUseChip, ThreadService, ThreadSlotText, useRowLoad } from "./load-ui.tsx";
import { ThreadHeavy } from "./heavy-queue-ui.tsx";
import { RowUndeclared, useRowUndeclared } from "./undeclared-ui.tsx";
import { RowProject, RowProjectName, StartedBy } from "./project-ui.tsx";
import { ProfilesContext, UsualContext, useHosts } from "./host-pick-ui.tsx";
import { HostMark } from "./host-mark-ui.tsx";
import { rowProvider } from "./hosts.ts";
import { rowHost, usualProvider } from "./usual.ts";
import { useDirectory } from "./project-ui.tsx";
import { StateIcon, ThreadIcon, stateClass } from "./icons.tsx";
import { rowDetail, rowState, stateNamesPr } from "./rows.ts";
import { relTime, whenLabel } from "./format.ts";
import { snoozeLine } from "./snooze.ts";
import { rowPrChip } from "./pr.ts";
import { changeChip, needLook, pressArgs, rowNeed, rowPrs, threadPrs } from "./offers.ts";
import { groupTasks, workingLine } from "./tasks.ts";
import { WakeChip } from "./wake-ui.tsx";
import { GUEST_TEXT, type GuestWhy } from "./selection.ts";

/** What differs between the fronts, each for a reason. */
interface RowLook {
  /** the phone has no keyboard, so its rows name no keys */
  keys: boolean;
  /** a tap on the phone opens the row, so "started by" is not a link there */
  link: boolean;
  /** the project icon before the title: the phone's title is 15 px, so its icon is 16 (V0.135) */
  icon: number;
  /** V0.thread-load-chip: the CPU bar in the use chip; the phone's row has no room for it beside the chips (360 px) */
  bar: boolean;
}

export const DESKTOP_LOOK: RowLook = { keys: true, link: true, icon: 14, bar: true };
export const PHONE_LOOK: RowLook = { keys: false, link: false, icon: 16, bar: false };

interface BodyProps {
  t: Thread;
  now: number;
  look: RowLook;
  /** extra classes on the row, with a leading space (" sel picked") */
  extra?: string;
  /** replaces the state icon: the phone's selection box */
  lead?: ComponentChildren;
  /** before the started-by and the detail: the host on the phone */
  pre?: ComponentChildren;
  /** the desktop list's handlers and listbox attributes */
  attrs?: Record<string, unknown>;
  /** V0.192: the row is here only because it is the current thread */
  guest?: GuestWhy;
}

/** V0.196: on a section running down to its auto-close, on both fronts: using it restarts the time. */
export function hideUse(running: boolean, use: () => void): Record<string, unknown> {
  return running ? { onPointerDown: use, onPointerMove: use, onKeyDown: use } : {};
}

/** V0.48, V0.196, V0.autoclose-clock: the small clock in the header of a section that closes by itself; it restarts on use. Its duration
 *  is read once per deadline: the list re-renders on every store update, and a new animation-duration on a running
 *  animation rescales the time already gone, so the clock would drain faster than the section closes. */
export function HideClock({ at }: { at: number }) {
  const left = useMemo(() => Math.max(0, (at - Date.now()) / 1000), [at]);
  return <span key={at} class="ahc" style={{ "--ah": `${left}s` }} title="Closes by itself" aria-hidden="true" />;
}

/** V0.section-heads: what a section header shows, on both fronts: the fold chevron, the section's icon, its name and its
 *  count. `open` is left out for a header that cannot fold (Pinned), and a section with no rows has nothing
 *  to fold; the chevron's place stays, so the icons line up. The icon is decoration here: the name says the same. */
/** V0.list-motion: a band's count. `mk` is the section's key: the list's motion rolls the number when it changes (the
 *  inner span is the number; still-list-ui.ts puts the old one beside it while they roll). */
export function Count({ mk, shown }: { mk?: string; shown: string }) {
  return (
    <span class="n" data-mk={mk ? `n:${mk}` : undefined}>
      <span>{shown}</span>
    </span>
  );
}

export function SectionTitle(p: { label: string; icon: ComponentChildren; n: number; shown: string; open?: boolean; attention?: boolean; /** V0.list-motion: the section's key */ mk?: string }) {
  const fold = p.open !== undefined && p.n > 0;
  return (
    <span class={`sti${p.n ? "" : " none"}${p.attention && p.n ? " att" : ""}`}>
      <span class={`stc${fold && p.open ? " open" : ""}`} aria-hidden="true">
        {fold && (
          <svg viewBox="0 0 12 12" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
            <path d="M4.5 2.5 8 6l-3.5 3.5" />
          </svg>
        )}
      </span>
      <span class="sticon" aria-hidden="true">
        {p.icon}
      </span>
      <span class="stl ell">{p.label}</span>
      {/* V0.lens-quiet: a section whose number is never news (Settled) shows none */}
      {p.shown && <Count mk={p.mk} shown={p.shown} />}
    </span>
  );
}

/** V0.186: a section header's toggle on both fronts, the only thing that folds a section from its header. */
/** V0.your-move, V0.settle-subgroup: the label over a group of Your move, on both fronts. */
export function NeedsGroupHead({ label, action }: { label: string; action?: ComponentChildren }) {
  return (
    <div class={`ngh${action ? " hasbtn" : ""}`} data-mk={`gh:${label}`}>
      {action ? <span>{label}</span> : label}
      {action}
    </div>
  );
}

/** V0.settle-subgroup: one-click "Settle all" on the Settle sub-group header in Your move, shared by desktop and
 *  phone. Difference: the phone uses size="sm" and m-sbtn for a 44 px touch target vs desktop's compact 24 px sbtn. */
export function SettleAllButton({ phone, onSettle }: { phone?: boolean; onSettle(): unknown }) {
  const [busy, setBusy] = useState(false);
  return (
    <Button
      size={phone ? "sm" : "xs"}
      class={phone ? "m-sbtn" : "sbtn"}
      data-action="settle-all"
      loading={busy}
      disabled={busy}
      title="Settle every thread in this Settle group"
      onClick={(e) => {
        e.stopPropagation();
        if (busy) return;
        setBusy(true);
        void Promise.resolve(onSettle()).finally(() => setBusy(false));
      }}
    >
      {busy ? "Settling…" : "Settle all"}
    </Button>
  );
}

export function sectionHead(o: { n: number; open: boolean; toggle(): void }): Record<string, unknown> {
  if (!o.n) return {};
  return {
    role: "button",
    tabIndex: 0,
    "aria-expanded": o.open,
    onClick: (e: MouseEvent) => {
      o.toggle();
      // A click leaves the keys with the list, as it did when a header took no focus; Tab and Enter still reach it.
      if (e.detail) (e.currentTarget as HTMLElement).blur();
    },
    onKeyDown: (e: KeyboardEvent) => {
      if (e.target !== e.currentTarget || (e.key !== "Enter" && e.key !== " ")) return;
      e.preventDefault();
      e.stopPropagation(); // Enter on a focused header is the header's, not "open the marked row"
      o.toggle();
    },
  };
}

/** V0.192: says why a row is in the list although the filters or a fold would hide it (Lucide "eye-off", ISC). */
function GuestTag({ why }: { why: GuestWhy }) {
  const x = GUEST_TEXT[why];
  return (
    <span class="gst" title={x.hint}>
      <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49" />
        <path d="M14.084 14.158a3 3 0 0 1-4.242-4.242" />
        <path d="M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143" />
        <path d="m2 2 20 20" />
      </svg>
      {x.tag}
    </span>
  );
}

function PrBadge({ t, short }: { t: Thread; short?: boolean }) {
  const c = changeChip(t, short); // V0.59 (8): a change that is not a PR, when no PR is open
  if (c)
    return (
      <span class={`pr chgchip ${c.cls}`} title={c.title}>
        {c.text}
      </span>
    );
  const l = rowPrChip(rowPrs(t), short);
  if (!l) return <span class="pr none" aria-label="no pull request" />;
  return (
    <span class={`pr ${l.cls}`} title={l.title}>
      {l.text}
    </span>
  );
}

/** The rows' shapes (V0.91, V0.135, V0.rows-quiet). A row that needs you: the project icon and the title, which wraps
 * to two lines before it is cut, with the age at the end; then its reason line, after the project's name (only
 * without an image icon or a filter) and a quiet ↳ for a thread another started; its chips after that. Every other
 * row is one line (SPEC U16): the state slot, the project icon, the title cut at one line, what the thread does and
 * its chips, the age. A provider or a host shows only when it is not the usual one (usual.ts). */
/** V0.104: the pin mark (Lucide "pin", ISC). */
export const PIN_ICON = (
  <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M12 17v5" />
    <path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z" />
  </svg>
);

function RowHead({ t, look }: { t: Thread; look: RowLook }) {
  // V0.rows-quiet: one leading icon, the project's; the host's mark, when the row names one, sits by the age (RowHostMark).
  return (
    // The icon and the pin sit over the title's first-line indent (app.css): inside the clamped box an element would
    // become a block of its own (-webkit-box), and Safari clamps only plain text.
    <span class={`hd${t.pinnedAt ? " pinned" : ""}${t.title ? "" : " untitled"}`} style={{ "--ri": `${look.icon}px` }}>
      <RowProject t={t} size={look.icon} />
      {t.pinnedAt && (
        <span class="pin" title="Pinned" aria-label="Pinned" role="img">
          {PIN_ICON}
        </span>
      )}
      <span class="t" title={t.title}>
        {t.title || "Untitled"}
      </span>
    </span>
  );
}

/** V0.170, V0.rows-quiet: the host's mark, only on a row of another host than the default one, or of an offline host
 *  (usual.ts rowHost); it sits before the age, so a row never starts with two icons. */
function RowHostMark({ t, look }: { t: Thread; look: RowLook }) {
  const { hosts } = useHosts();
  const host = rowHost(t, hosts);
  if (!host) return null;
  return (
    <span class="rhm">
      <HostMark name={host} size={look.icon - 2} label />
    </span>
  );
}

/** The row's age, with the host's mark before it when the row names its host. */
function RowAge({ t, look, when }: { t: Thread; look: RowLook; when: string }) {
  return (
    <span class="age">
      <RowHostMark t={t} look={look} />
      {when}
    </span>
  );
}

/** V0.135: the start of a row's second line: the project's name when the icon does not say it (`name`: a row that
 *  needs you; V0.rows-quiet: a one-line row leaves it to the icon), the provider when it is not the one the project
 *  usually runs on (V0.206, V0.rows-quiet), and ↳ for a thread another thread started. */
function RowFrom({ t, look, more, name }: { t: Thread; look: RowLook; more: boolean; /** a row that needs you: the project's name, and ↳ here (a one-line row puts ↳ before its cut text) */ name: boolean }) {
  const byHost = useContext(ProfilesContext);
  const usual = usualProvider(t, useDirectory().projects, byHost, useContext(UsualContext));
  const provider = rowProvider(t, byHost, usual);
  return (
    <>
      {name && <RowProjectName t={t} sep={!!provider || !!t.parent || more} />}
      {provider && (
        <>
          <span class="rpv" title={provider.title}>
            <span class="pdot" style={provider.color ? { background: provider.color } : undefined} aria-hidden="true" />
            {provider.name}
          </span>
          {(name && t.parent) || more ? " · " : ""}
        </>
      )}
      {name && t.parent && <StartedBy parentId={t.parent} link={look.link} mark />}
    </>
  );
}

function hasChange(t: Thread): boolean {
  return !!(threadPrs(t).length || changeChip(t));
}

export function NeedsRowBody({ t, now, look, extra = "", lead, pre, attrs, guest }: BodyProps) {
  const st = t.attention.state;
  const need = rowNeed(t); // V0.101: the host's cause, read only
  // V0.row-calm: the chip is left out when the state word already names that PR ("Merge #4170" over "#4170 ready").
  const chip = hasChange(t) && !stateNamesPr(t);
  const wake = !!t.wakes?.length; // V0.wakeups-via-watch
  // V0.row-calm: when the button says the state word ("Merge" by "Merge"), the line starts with what it acts on.
  const word = rowState(t);
  const said = !!need && needButton(need.change, need.need) === word;
  return (
    <div {...attrs} class={`rw${st === "done" ? " dn" : ""}${need ? " hasneed" : ""}${guest ? " guest" : ""}${extra}`}>
      {lead ?? (
        <span class="tile">
          <StateIcon state={st} />
        </span>
      )}
      <RowHead t={t} look={look} />
      <RowAge t={t} look={look} when={relTime(t.activityAt ?? t.updatedAt, now)} />
      <span class="m ell">
        {guest && <GuestTag why={guest} />}
        {!said && (
          <>
            <b class={stateClass(st)}>{word}</b> ·{" "}
          </>
        )}
        {pre}
        <RowFrom t={t} look={look} more name />
        {rowDetail(t, { keys: look.keys })}
      </span>
      {(chip || wake) && (
        <span class="cl">
          {chip && <PrBadge t={t} />}
          <WakeChip t={t} now={now} cls="pr" />
        </span>
      )}
      {/* V0.row-calm: the button sits at the right of the state line, under the age, not on a line of its own */}
      {need && <NeedButton t={t} {...need} />}
    </div>
  );
}

/** V0.101 (decision 0024 section 9): a Needs you cause adds the beam dot and its button to the row: "Merge" for a
 *  Ready change, bound to the head the row shows (V0.97; V0.merge-label: the head is in its title, not on the button),
 *  and "Answer" for an ask, which opens the thread. */
/** The button a Needs you cause shows on its row ("Merge", "Answer"), or "" when it shows only the beam dot. */
function needButton(change: Change, need: ChangeNeed): string {
  const merge = (change.offers ?? []).some((o) => o.run === "fyr" && o.effect === "pr.merge");
  // V0.workflow-scope: no Merge on a row whose PR Fyr cannot merge; the thread's card links GitHub
  const canMerge = need.cause === "ready" && merge && !!need.head && !change.pr?.missingScope;
  return need.cause === "ask" || canMerge ? needLook(need).button : "";
}

function NeedButton({ t, change, need }: { t: Thread; change: Change; need: ChangeNeed }) {
  const api = useApi();
  const askMerge = useMerge();
  const look = needLook(need);
  const merge = (change.offers ?? []).find((o) => o.run === "fyr" && o.effect === "pr.merge");
  const canMerge = need.cause === "ready" && !!merge && !!need.head && !change.pr?.missingScope;
  if (!needButton(change, need)) return <span class="beamdot" aria-hidden="true" />;
  return (
    <span class="rneed">
      <span class="beamdot" aria-hidden="true" />
      {canMerge ? (
        // V0.one-decision: the row's Merge is the decision's default, the same night primary as the card's
        <DecisionPrimary
          label={look.button}
          title={look.line}
          onClick={(e) => {
            e.stopPropagation();
            // V0.dialogs-review: the row's Merge always asks first (a press in a list is easy to make by mistake), in the Merge dialog every merge asks in.
            const args = pressArgs(change.id, merge!, need.head);
            void askMerge({
              number: change.pr?.number,
              title: change.pr?.title ?? change.title,
              repo: change.pr?.repo,
              sha: need.head,
              sensitive: change.sensitive || undefined,
              run: async () => {
                const r = await api.command(t.hostId, "action.run", t.id, args);
                return r.ok ? null : (r.error ?? "The merge did not start.");
              },
            });
          }}
        />
      ) : (
        // Answer: the row's own click opens the thread
        <button class="btn sm" title={look.line}>
          {look.button}
        </button>
      )}
    </span>
  );
}

export function OneRowBody({ t, now, look, extra = "", lead, pre, attrs, guest }: BodyProps) {
  const st = t.attention.state;
  const working = t.attention.section === "working";
  const agents = groupTasks(t.tasks).running;
  // The project is on the first line now, so the second never falls back to it.
  // V0.ci-wait-moves: a row in Moving always says why (Waiting for CI on #846, Starting, Waiting for the machine).
  // V0.chip-in-moving: a working row shows its PR chip too, so the line does not repeat the number.
  const own = threadPrs(t).map((p) => `#${p.number}`);
  const detail = working
    ? workingLine(t, now).replace(/ on (#\d+)(?=\W|$)/, (m, n: string) => (own.includes(n) ? "" : m))
    : st === "snoozed"
      ? snoozeLine(t, now)
      : "";
  const firstTask = agents.map((x) => x.startedAt).filter(Boolean).sort()[0];
  const when = working ? relTime(t.runStartedAt ?? firstTask, now) : whenLabel(t.activityAt ?? t.updatedAt, now);
  const sub = working && !agents.length && !!t.subagents; // "0 sub" says nothing
  // One load subscription per row: its CPU and memory (V0.thread-load-chip), its job (decision 0029 S1: first on the line, which is cut at its
  // end) and its services (V0.services-not-jobs).
  const { use, job, service, heavy, slot } = useRowLoad(t.id);
  // V0.164: heavy work Fyr did not admit starts the line, in the beam ink, and says the use itself (same on both fronts).
  const und = useRowUndeclared(t.id, now);
  // V0.rows-quiet: heavy work the owner should see (undeclared, a paused job, a job the queue holds) is never cut
  const alert = !!und || (!!heavy && heavy.state !== "running") || (!heavy && !!job && job.includes(" · paused: "));
  // V0.queue-in-moving: a thread that waits for a slot is a row in Moving; its line ends with why it waits
  const queued = !und && !heavy && !job && !!slot?.startsWith("waiting");
  // V0.thread-load-chip: every row whose CLI runs shows its use: CPU and memory while it works, memory while it rests.
  const load = !und && !!use;
  // V0.wakeups-via-watch: a thread that waits on the agent's wake-up says so, apart from a finished one. On the row the chip
  // only shows: a tap on a row opens the thread (and the phone's row swipes), where the same chip cancels it.
  const wake = !working && !!t.wakes?.length;
  const chips = sub || load || hasChange(t) || wake;
  // V0.settle-keeps-wake: on a settled row the wake-up is when the thread comes back, so its chip shows the whole date
  // (without the word "wakes", which the clock says) and the title gives way; same on both fronts.
  const sw = wake && !!t.settledAt;
  return (
    <div {...attrs} class={`one${agents.length ? " has-agents" : ""}${guest ? " guest" : ""}${sw ? " swake" : ""}${extra}`}>
      {/* V0.state-glyphs: what the thread does or waits for (thinking, a command, a timer, CI), same on both fronts */}
      {/* V0.queue-in-moving: a queued row is in Moving, so it shows the waiting state also when its turn ended on the wait */}
      {lead ?? <ThreadIcon t={t} as={queued && !working ? "waiting" : undefined} />}
      <RowHead t={t} look={look} />
      {/* V0.rows-quiet (SPEC U16): one line: the title, then what the thread does and its chips, then the age */}
      <span class="m">
        {t.parent && <StartedBy parentId={t.parent} link={look.link} mark />}
        {/* V0.heavy-queue, decision 0029 S5, V0.164: heavy work that is not simply running (undeclared, paused, queued) is
            news: it leads the line in a part of its own and is never cut (V0.rows-quiet: such a row takes a second line) */}
        {alert && (
          <span class="ell lead">
            {und ? <RowUndeclared id={t.id} now={now} /> : heavy ? <ThreadHeavy e={heavy} at={now} /> : <ThreadJob text={job!} />}
          </span>
        )}
        <i class="ell">
          {guest && <GuestTag why={guest} />}
          {pre}
          <RowFrom t={t} look={look} more={!!detail || (!alert && (!!job || !!heavy))} name={false} />
          {/* a job that runs leads the text and is cut with it, as before; the host's one queue names its state */}
          {!alert && (heavy ? <ThreadHeavy e={heavy} at={now} /> : job && <ThreadJob text={job} />)}
          {!alert && (heavy || job) && detail ? " · " : ""}
          {detail}
          {!job && !und && !heavy && slot && (
            <>
              {" · "}
              <ThreadSlotText text={slot} />
            </>
          )}
          <ThreadService text={service} />
        </i>
        {chips && (
          <span class="cl">
            {load && use && <ThreadUseChip u={use} working={working} bar={look.bar} />}
            {sub && <span class="sb">{t.subagents ?? 0} sub</span>}
            {hasChange(t) && <PrBadge t={t} short />}
            {wake && <WakeChip t={t} now={now} cls="pr" bare={sw} />}
          </span>
        )}
      </span>
      <RowAge t={t} look={look} when={when} />
    </div>
  );
}

NeedsRowBody.displayName = "NeedsRowBody";
OneRowBody.displayName = "OneRowBody";

