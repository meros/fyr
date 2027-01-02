// The inbox rows (V0.91 shape), shared by the desktop list and the phone list so the two stay the same.
// Each front adds only its wrapper (selection, swipes); the phone sets its own sizes in phone.css.

import type { ComponentChildren } from "preact";
import { useContext, useState } from "preact/hooks";
import { Button } from "../../ui/index.ts";
import type { Change, ChangeNeed } from "../../state/types/change.ts";
import type { Thread } from "../../state/types/thread.ts";
import { useApi } from "../../api/api-context.ts";
import { useMerge } from "../changes/merge-ui.tsx";
import { DecisionPrimary } from "../thread/decision-ui.tsx";
import { ThreadUseChip, ThreadService, rowHasTimedLoad, useRowLoad } from "../hosts/load-ui.tsx";
import type { Api } from "../../api/contract.ts";
import { waits, type HeavyEntry } from "../hosts/heavy-queue.ts";
import { ThreadHeavy } from "../hosts/heavy-queue-ui.tsx";
import { RowUndeclared, useRowUndeclared } from "../hosts/undeclared-ui.tsx";
import { RowProject, RowProjectName, StartedBy, ThreadsContext } from "../projects/project-ui.tsx";
import { ProfilesContext, UsualContext, useHosts } from "../hosts/host-pick-ui.tsx";
import { HostMark } from "../hosts/host-mark-ui.tsx";
import { rowProvider } from "../hosts/hosts.ts";
import { rowHost, usualProvider } from "../projects/usual.ts";
import { useDirectory } from "../projects/project-ui.tsx";
import { StateIcon, ThreadIcon, stateClass } from "../../ui/icons.tsx";
import { rowClockEqual as pureRowClockEqual } from "./row-clock.ts";
import { rowDetail, rowState, stateLine, stateNamesPr } from "./rows.ts";
import { relTime, whenLabel } from "../../ui/format.ts";
import { snoozeLine } from "../snooze-quiet/snooze.ts";
import { onHold } from "../snooze-quiet/hold.ts";
import { rowPrChip } from "../changes/pr.ts";
import { changeChip, needLook, pressArgs, rowNeed, rowPrs, threadPrs } from "../thread/offers.ts";
import { groupTasks, workingLine } from "../thread/tasks.ts";
import { WakeChip } from "../thread/wake-ui.tsx";
import { DeliveryChip, hasDelivery } from "../thread/delivery-ui.tsx";
import { GUEST_TEXT, type GuestWhy } from "./selection.ts";
import { goalDoneShort, goalNeedsText, workspaceLiveLabel, workspaceMetaLine, type Goal } from "../goals/goals.ts";
import { LeadMark } from "../goals/lead-ui.tsx";
import { GoalBar } from "../goals/goal-bar-ui.tsx";
import { useFront } from "../../app/front.ts";

export type RowDensity = "needs" | "compact";

export interface ThreadRowProps {
  t: Thread;
  now: number;
  /** Visual density: "needs" (two-line with reason + inline action slot) or "compact" (one-line, default). */
  density?: RowDensity;
  /** Optional inline action slot rendered at the right of the row (defaults to NeedButton when the row has a change need). */
  action?: ComponentChildren;
  /** extra classes on the row, with a leading space (" sel picked") */
  extra?: string;
  /** replaces the state icon: the phone's selection box or queue place grip */
  lead?: ComponentChildren;
  /** before the started-by and the detail: the host on the phone */
  pre?: ComponentChildren;
  /** the desktop list's handlers and listbox attributes */
  attrs?: Record<string, unknown>;
  /** V0.192: the row is here only because it is the current thread */
  guest?: GuestWhy;
  /** V0.workspace-section: the thread's workspace, by name, on a row drawn outside its workspace's group */
  ws?: string;
  /** V0.lead-row: the thread leads its open workspace. In its group (no `ws`) the row says "Lead" instead of its title */
  leads?: boolean;
  /** V0.workspace-section: the words of a workspace's fixed row (goals.ts `groupLine`), which depend on its fold */
  line?: string;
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
export function NeedsGroupHead({ label, action, mk = label }: { label: string; action?: ComponentChildren; mk?: string }) {
  return (
    <div class={`ngh${action ? " hasbtn" : ""}`} data-mk={`gh:${mk}`}>
      {action ? <span class="ell">{label}</span> : label}
      {action}
    </div>
  );
}

/** A bulk button in a header line, shared by desktop and phone. Difference: the phone uses size="sm" and m-sbtn for a
 *  44 px touch target vs desktop's compact 24 px sbtn. */
function HeadButton({ action, label, busyLabel, title, onPress }: { action: string; label: string; busyLabel: string; title: string; onPress(): unknown }) {
  const { phone } = useFront();
  const [busy, setBusy] = useState(false);
  return (
    <Button
      size={phone ? "sm" : "xs"}
      class={phone ? "m-sbtn" : "sbtn"}
      data-action={action}
      loading={busy}
      disabled={busy}
      title={title}
      onClick={(e) => {
        e.stopPropagation();
        if (busy) return;
        setBusy(true);
        void Promise.resolve(onPress()).finally(() => setBusy(false));
      }}
    >
      {busy ? busyLabel : label}
    </Button>
  );
}

/** V0.settle-subgroup, V0.ux-inbox-vocabulary-queue: one-click "Settle all" on the Your move -> Settle sub-group and
 *  Finished section header. */
export function SettleAllButton({ title = "Settle every thread in this Settle group", onSettle }: { title?: string; onSettle(): unknown }) {
  return <HeadButton action="settle-all" label="Settle all" busyLabel="Settling…" title={title} onPress={onSettle} />;
}

/** V0.hold-and-stopped: ends one holder's hold on all its threads; each agent goes on. */
export function ResumeAllButton({ onResume }: { onResume(): unknown }) {
  return <HeadButton action="resume-all" label="Resume all" busyLabel="Resuming…" title="End the hold: every agent in this group goes on" onPress={onResume} />;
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

/** V0.delivery-row: the row's delivery slot: the change or PR chip when there is one, otherwise what the thread
 *  delivered (V0.delivered), otherwise nothing. `link`: the phone's row is one tap target, so its delivery is plain
 *  text there (as "started by" is); its details link it on both fronts. */
function DeliverySlot({ t, short, link }: { t: Thread; short?: boolean; link: boolean }) {
  const c = rowChange(t, short); // V0.59 (8): a change that is not a PR, when no PR is open
  if (c)
    return (
      <span class={`pr chgchip ${c.cls}`} title={c.title}>
        {c.text}
      </span>
    );
  const l = rowPrChip(rowPrs(t), short);
  if (l)
    return (
      <span class={`pr ${l.cls}`} title={l.title}>
        {l.text}
      </span>
    );
  return <DeliveryChip t={t} link={link} />;
}

/** The rows' shapes (V0.91, V0.135, V0.rows-quiet, V0.compact-row-title-room). A row that needs you: the project icon
 * and the title, which wraps to two lines before it is cut, with the age at the end; then its reason line, after the
 * project's name (only without an image icon or a filter) and a quiet ↳ for a thread another started; its chips after
 * that. Every other row gives the full first line to its title (cut at one line) beside the age: rows without metadata
 * stay one line of 32 px (48 px on the phone), while rows with metadata (↳, heavy work, detail, CPU/memory, PR/change/
 * wake chips) put that quiet line below the title so titles are never crushed. A provider or a host shows only when it
 * is not the usual one (usual.ts). */
/** V0.104: the pin mark (Lucide "pin", ISC). */
export const PIN_ICON = (
  <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M12 17v5" />
    <path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z" />
  </svg>
);

function RowHead({ t, leads, own }: { t: Thread; /** the lead's mark in place of the project's icon */ leads?: boolean; /** in its group: "Lead" in place of the title, which repeats the workspace's */ own?: boolean }) {
  const look = useFront();
  // V0.rows-quiet: one leading icon, the project's; the host's mark, when the row names one, sits by the age (RowHostMark).
  return (
    // The icon and the pin sit over the title's first-line indent (app.css): inside the clamped box an element would
    // become a block of its own (-webkit-box), and Safari clamps only plain text.
    <span class={`hd${t.pinnedAt ? " pinned" : ""}${t.title ? "" : " untitled"}`} style={{ "--ri": `${look.icon}px` }}>
      {leads ? (
        <span class="rpi ldmark" role="img" aria-label={own ? undefined : "Lead"} aria-hidden={own} title="Leads the workspace">
          <LeadMark size={look.icon} />
        </span>
      ) : (
        <RowProject t={t} size={look.icon} />
      )}
      {t.pinnedAt && (
        <span class="pin" title="Pinned" aria-label="Pinned" role="img">
          {PIN_ICON}
        </span>
      )}
      <span class="t" title={t.title}>
        {own ? "Lead" : t.title || "Untitled"}
      </span>
    </span>
  );
}

/** The row's age, with the host's mark before it when the row names its host. Omitted when both are empty so the title
 *  uses the full row width without reserving dead space. */
function RowAge({ host, when }: { host: string | undefined; when: string }) {
  const look = useFront();
  if (!host && !when) return null;
  return (
    <span class="age">
      {host && (
        <span class="rhm">
          <HostMark name={host} size={look.icon - 2} label />
        </span>
      )}
      {when === "0 s" ? "now" : when}
    </span>
  );
}

/** V0.135: the start of a row's second line: the project's name when the icon does not say it (`name`: a row that
 *  needs you; V0.rows-quiet: a one-line row leaves it to the icon), the provider when it is not the one the project
 *  usually runs on (V0.206, V0.rows-quiet), and ↳ for a thread another thread started. */
function RowFrom({ t, more, name, provider }: { t: Thread; more: boolean; /** a row that needs you: the project's name, and ↳ here (a one-line row puts ↳ before its cut text) */ name: boolean; provider: ReturnType<typeof rowProvider> }) {
  const look = useFront();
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
  return !!(threadPrs(t).length || rowChange(t));
}

/** V0.owner-words: a row that moves says so itself; "change open" beside it adds nothing. A change that failed or needs the
 *  owner still shows. */
function rowChange(t: Thread, short = false) {
  const c = changeChip(t, short);
  return c && (c.urgent || t.attention.section !== "working") ? c : null;
}

/** V0.ux-inbox-vocabulary-queue, V0.compact-row-title-room: unified inbox thread row shared by desktop and phone across
 *  all sections and Pinned.
 *  - `density="needs"` renders the two-line Your move layout (two-line wrapping title, reason, chips, inline action slot).
 *  - `density="compact"` renders the compact layout (SPEC U16): one-line full-width title + age on row 1, and a quiet
 *    meta line on row 2 whenever metadata exists (rows with no metadata stay a single 32 px / 48 px line), with bold
 *    title for unread Finished rows and an optional inline action slot (e.g. for pinned Your move threads). */
export function ThreadRow(p: ThreadRowProps) {
  return p.t.goal ? <GoalRow {...p} g={p.t.goal} /> : <PlainRow {...p} />;
}

/** V0.workspace-ux (decision 0054, INFORMATION.md Rule 12): a 360px/390px-safe, uniform 3-line WorkspaceRow:
 *  - Row 1: [StateIcon] + fixed 18px workspace mark + full-width title + [Age] (never 3 stacked icons eating title width).
 *  - Row 2 (subject FIRST): `<subject> · <count>` so 360px truncation never clips the subject into an orphan count.
 *  - Row 3 (uniform slot): thin GoalBar + `4/6` when points exist, else quiet single-line metadata (`acme-wm · acme-bar · 2 ready to merge`). */
const WS_MARK = <StateIcon state="workspaces" size={14} />;

/** V0.workspace-section: the workspace a row's thread is in. A long name is cut at half the line, so that what waits, after it,
 *  is read on a narrow phone too; the whole name is on hover. */
function RowWorkspace({ name, sep }: { name: string; sep: boolean }) {
  return (
    <>
      <span class="wsof" title={`In the workspace ${name}`}>
        {name}
      </span>
      {sep && " · "}
    </>
  );
}

/** V0.workspace-section: the arrow of a workspace's fixed row, the only thing that unfolds its group. It is a button of its
 *  own (Tab, Enter and Space), as the row's name opens the workspace. `none`: there is no thread to show, so no arrow. */
export function GroupFold({ title, open, none, onToggle }: { title: string; open: boolean; none?: boolean; onToggle(): void }) {
  const { phone } = useFront();
  if (none) return <span class="wsf none" aria-hidden="true" />;
  const what = `${open ? "Hide" : "Show"} the threads of ${title || "this workspace"}`;
  return (
    <button
      type="button"
      class={`wsf${open ? " open" : ""}`}
      aria-expanded={open}
      aria-label={what}
      title={phone ? undefined : what}
      onClick={(e) => {
        e.stopPropagation(); // the row opens the workspace
        onToggle();
        if (e.detail) e.currentTarget.blur(); // as sectionHead: a click leaves the keys with the list
      }}
    >
      <svg viewBox="0 0 12 12" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M4.5 2.5 8 6l-3.5 3.5" />
      </svg>
    </button>
  );
}

function GoalRow({ t, g, now, extra = "", lead, pre, attrs, guest, line: own }: ThreadRowProps & { g: Goal }) {
  const st = t.attention.state;
  const hosts = useHosts().hosts;
  const host = rowHost(t, hosts);
  const needs = own === undefined ? goalNeedsText(g) : "";
  const line = own ?? t.attention.reason;
  const allThreads = useContext(ThreadsContext);
  const { projects } = useDirectory();
  const hasPoints = g.points.length > 0;
  const liveShort = workspaceLiveLabel(g, hosts, true);
  const liveFull = workspaceLiveLabel(g, hosts, false);
  return (
    <div {...attrs} class={`rw grow${st === "done" ? " dn" : ""}${guest ? " guest" : ""}${extra}`}>
      {lead ?? (
        <span class="tile">
          <StateIcon state={st} />
        </span>
      )}
      <span class={`hd wshd${t.title ? "" : " untitled"}`} style={{ "--ri": "18px" }}>
        <span class="rpi wsmark" aria-hidden="true">
          {WS_MARK}
        </span>
        <span class="t" title={t.title}>
          {t.title || "Untitled"}
        </span>
      </span>
      <RowAge host={host} when={relTime(t.activityAt ?? t.updatedAt, now)} />
      <span class="m">
        <span class="ell">
          {guest && <GuestTag why={guest} />}
          {pre}
          {line && (needs ? <b class={stateClass(st)}>{line}</b> : line)}
        </span>
      </span>
      {/* What it asks in Your move is one thing; how far it is stands on its fixed row. */}
      {!t.goalAsk && <span class="ws-r3">
        {hasPoints ? (
          <>
            <GoalBar g={g} />
            <span class="gdone tnum">{goalDoneShort(g)}</span>
            {liveShort && (
              <span class={`ws-live-tag ell${g.liveSlot?.movedBranches ? " stale" : ""}`} title={liveFull}>
                {liveShort}
              </span>
            )}
          </>
        ) : (
          <span class="ws-meta ell" title={liveFull || undefined}>
            {workspaceMetaLine(g, allThreads, projects, hosts)}
          </span>
        )}
      </span>}
    </div>
  );
}

function PlainRow({ t, now, density = "compact", action, extra = "", lead, pre, attrs, guest, ws, leads }: ThreadRowProps) {
  const own = !!leads && !ws; // the lead in its own group
  const look = useFront();
  const st = t.attention.state;
  const isNeeds = density === "needs";
  const need = isNeeds || t.attention.section === "needs" ? rowNeed(t) : null;
  const inlineAction = action !== undefined ? action : need ? <NeedButton t={t} {...need} /> : null;
  const word = isNeeds || t.attention.section === "needs" ? rowState(t) : "";
  const said = !!need && needButton(need.change, need.need) === word;

  // Compact-row telemetry & provider (hooks stay unconditional across density switches).
  // V0.ux-inbox-vocabulary-queue: unified heavy-job queue model (legacy slots normalized at decode in host-load.ts).
  const { use, service, heavy } = useRowLoad(t.id);
  const und = useRowUndeclared(t.id, now);
  const byHost = useContext(ProfilesContext);
  const usual = usualProvider(t, useDirectory().projects, byHost, useContext(UsualContext));
  const provider = rowProvider(t, byHost, usual);
  const host = rowHost(t, useHosts().hosts);

  if (isNeeds) {
    // V0.row-calm: the chip is left out when the state word already names that PR ("Merge #4170" over "#4170 ready").
    const chip = hasChange(t) && !stateNamesPr(t);
    const wake = !!t.wakes?.length; // V0.wakeups-via-watch
    return (
      <div {...attrs} class={`rw${st === "done" ? " dn" : ""}${inlineAction ? " hasneed" : ""}${guest ? " guest" : ""}${extra}`}>
        {lead ?? (
          <span class="tile">
            <StateIcon state={st} />
          </span>
        )}
        <RowHead t={t} leads={leads} />
        <RowAge host={host} when={relTime(t.activityAt ?? t.updatedAt, now)} />
        <span class="m ell">
          {guest && <GuestTag why={guest} />}
          {!said && (
            <>
              <b class={stateClass(st)}>{word}</b> ·{" "}
            </>
          )}
          {pre}
          {ws && <RowWorkspace name={ws} sep />}
          {/* the workspace says more of where the row belongs than its project and the thread that started it */}
          <RowFrom t={t} more name={!ws} provider={provider} />
          {rowDetail(t, { keys: look.keys })}
        </span>
        {(chip || wake) && (
          <span class="cl">
            {chip && <DeliverySlot t={t} link={look.link} />}
            <WakeChip t={t} now={now} cls="pr" />
          </span>
        )}
        {/* V0.row-calm: the inline action slot sits at the right of the state line, under the age */}
        {inlineAction}
      </div>
    );
  }

  const working = t.attention.section === "working";
  const agents = groupTasks(t.tasks).running;
  // V0.ci-wait-moves & V0.chip-in-moving: a working row shows its PR chip too, so the line does not repeat the number.
  const prs = working ? threadPrs(t).map((p) => `#${p.number}`) : [];
  const detail = working
    ? workingLine(t, now).replace(/ on (#\d+)(?=\W|$)/, (m, n: string) => (prs.includes(n) ? "" : m))
    : st === "snoozed"
      ? snoozeLine(t, now)
      : t.attention.section === "needs"
        ? [said ? "" : word, rowDetail(t, { keys: look.keys })].filter(Boolean).join(" · ")
        : own
          ? stateLine(t)
          : "";
  const firstTask = working ? agents.map((x) => x.startedAt).filter(Boolean).sort()[0] : undefined;
  const when = working ? relTime(onHold(t) ? t.hold?.at : (t.runStartedAt ?? firstTask), now) : whenLabel(t.activityAt ?? t.updatedAt, now);
  const sub = working && !agents.length && !!t.subagents; // "0 sub" says nothing
  const alert = !!und || !!heavy;
  const queued = !und && !!heavy && waits(heavy);
  // V0.calm-5x: hide resting memory and calm CPU chips on inbox rows; show only when load is abnormal (hot).
  const load = !und && !!use && use.level === "hot";
  const wake = !working && !!t.wakes?.length;
  // V0.lead-row: a change of the lead's own says nothing about the workspace; one that needs the owner is a row of Your move.
  const hasChg = !leads && (hasChange(t) || hasDelivery(t)); // V0.delivery-row: the slot shows a delivery when there is no PR
  const chips = sub || load || hasChg || wake || !!inlineAction;
  const sw = wake && !!t.settledAt;
  const hasInline = !!(guest || pre || ws || provider || detail || service);
  const hasMeta = !!((t.parent && !ws && !own) || alert || chips || hasInline);
  const hasAge = !!(host || when);
  return (
    <div {...attrs} class={`one${st === "done" ? " dn" : ""}${agents.length ? " has-agents" : ""}${inlineAction ? " hasneed" : ""}${guest ? " guest" : ""}${sw ? " swake" : ""}${alert ? " has-lead" : ""}${hasMeta ? "" : " no-meta"}${hasAge ? "" : " no-age"}${extra}`}>
      {lead ?? <ThreadIcon t={t} as={queued && !working ? "waiting" : undefined} />}
      <RowHead t={t} leads={leads} own={own} />
      {hasMeta && (
        <span class="m">
          {t.parent && !ws && !own && <StartedBy parentId={t.parent} link={look.link} mark />}
          {alert && (
            <span class="ell lead">
              <RowHeavyStatus id={t.id} heavy={heavy} und={!!und} now={now} />
            </span>
          )}
          {hasInline && (
            <i class="ell">
              {guest && <GuestTag why={guest} />}
              {pre}
              {ws && <RowWorkspace name={ws} sep={!!(provider || detail)} />}
              {provider && <RowFrom t={t} more={!!detail} name={false} provider={provider} />}
              {detail}
              {service && <ThreadService text={service} />}
            </i>
          )}
          {chips && (
            <span class="cl">
              {load && use && <ThreadUseChip u={use} working={working} bar={look.bar} />}
              {sub && <span class="sb">{t.subagents ?? 0} sub</span>}
              {hasChg && <DeliverySlot t={t} short link={look.link} />}
              {wake && <WakeChip t={t} now={now} cls="pr" bare={sw} />}
              {inlineAction}
            </span>
          )}
        </span>
      )}
      <RowAge host={host} when={when} />
    </div>
  );
}

/** V0.ux-inbox-vocabulary-queue: single row status renderer for heavy work (undeclared or normalized HeavyEntry). */
function RowHeavyStatus({ id, heavy, und, now }: { id: string; heavy: HeavyEntry | null; und: boolean; now: number }) {
  if (und) return <RowUndeclared id={id} now={now} />;
  if (heavy) return <ThreadHeavy e={heavy} at={now} />;
  return null;
}

/** True when a 15 s clock tick produces the exact same rendered time strings for this row, so memoized inbox rows
 *  skip re-rendering across ticks unless their visible age, snooze, wake, working duration, or active load timer changed. */
export function rowClockEqual(t: Thread, density: RowDensity, prevNow: number, nextNow: number, api?: Pick<Api, "load">): boolean {
  return pureRowClockEqual(t, density, prevNow, nextNow, !!api && rowHasTimedLoad(api, t.id));
}

ThreadRow.displayName = "ThreadRow";

/** V0.101 (decision 0024 section 9): a Your move cause adds the beam dot and its button to the row: "Merge" for a
 *  Ready change, bound to the head the row shows (V0.97; V0.merge-label: the head is in its title, not on the button),
 *  and "Answer" for an ask, which opens the thread. */
/** The button a Your move cause shows on its row ("Merge", "Answer"), or "" when it shows only the beam dot. */
function needButton(change: Change, need: ChangeNeed): string {
  const merge = (change.offers ?? []).some((o) => o.run === "fyr" && o.effect === "pr.merge");
  // V0.workflow-scope: no Merge on a row whose PR Fyr cannot merge; the thread's card links GitHub
  const canMerge = need.cause === "ready" && merge && !!need.head && !change.pr?.missingScope;
  return need.cause === "ask" || canMerge ? needLook(need).button : "";
}

export function NeedButton({ t, change, need }: { t: Thread; change: Change; need: ChangeNeed }) {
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
        <Button size="sm" class="btn sm" title={look.line}>
          {look.button}
        </Button>
      )}
    </span>
  );
}

