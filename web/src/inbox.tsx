// Rail and inbox list, as the rail direction (decision 0006) draws them.

import type { HostProfiles } from "./hosts.ts";
import { type ComponentChildren, type Ref } from "preact";
import { memo } from "preact/compat";
import { useLatest } from "./latest.ts";
import type { Thread } from "./types.ts";
import type { FilterSel, HostChip, ProjectChip } from "./filters.ts";
import { LoadRail } from "./load-ui.tsx";
import { LINE_ICONS } from "./lucide.ts";
import { SettingsGear } from "./settings/settings-entry.tsx";
import { HostMark } from "./host-mark-ui.tsx";
import { DESKTOP_LOOK, NeedsRowBody, OneRowBody } from "./row-ui.tsx";
import { InboxSections } from "./inbox-sections.tsx";
import { AiSearchPanel, useAiSearch } from "./ai-search-ui.tsx";
import { type Guest, type GuestWhy } from "./selection.ts";
import { SECTIONS, connLabel, connWords, type Conn, type SectionKey, type Sections } from "./store.ts";
import { BrandMark, StateIcon } from "./icons.tsx";
import { count } from "./format.ts";
import { isQuiet } from "./quiet.ts";
import { QuietGate } from "./quiet-ui.tsx";
import { ProjectFilter, lensCount } from "./lens-ui.tsx";
import { Badge, Button, Chip, IconButton, SearchInput, cx } from "./ui/index.ts";
import { mod } from "./modkey.ts";

export type Theme = "system" | "light" | "dark";

interface RailProps {
  sec: Sections;
  active: SectionKey | null;
  conn: Conn;
  /** V0.stream-liveness: try the connection now, skipping the backoff wait (the foot is a button while offline) */
  onRetry?(): void;
  /** the bell and Install controls (desktop) */
  extra?: ComponentChildren;
  onJump(k: SectionKey): void;
  /** V0.40: show or hide the thread list */
  listOn?: boolean;
  onToggleList?(): void;
  /** V0.44: each host's profiles (slice 2b); the rail's middle shows while they are given */
  profiles?: HostProfiles;
  /** V0.50: the gear opens Settings */
  onSettings?(): void;
  /** V0.64: open the Changes board; needs is how many changes need the owner */
  onChanges?(): void;
  changesNeeds?: number;
  /** V0.board-view: the board is in the main pane */
  changesOn?: boolean;
  /** V0.train-home: a merge train runs; its sentence. The Changes button carries a mark and says it on hover. */
  changesTrain?: string;
  /** V0.update-off-top: the running update's quiet mark (DeployMark), just above the connection foot */
  update?: ComponentChildren;
}

export function Rail(p: RailProps) {
  // Decision 0031 2.6: the connection is this browser's link to Fyr, the same words through every front; which front it
  // is goes in Settings → This device only.
  const title = connWords(p.conn);
  return (
    <nav class="rail" aria-label="Sections">
      {/* V0.93: the rendered isometric lighthouse (128 px, shown at 32) in place of the name */}
      <div class="brand" title="Fyr">
        <BrandMark size={32} lit={p.sec.needs.length > 0} />
      </div>
      {SECTIONS.map((s) => {
        const n = p.sec[s.key].length;
        const g = s.g ? ` (g${s.g})` : "";
        return (
          <button class={`ri${s.key === "needs" && n > 0 ? " att" : ""}${p.active === s.key && n > 0 ? " on" : ""}`} data-sec={s.key} title={n ? `${s.label}: ${n}${g}` : `${s.label}: none`} disabled={n === 0} onClick={() => p.onJump(s.key)}>
            <StateIcon state={s.state} />
            {/* V0.lens-quiet: Your move's count is the loud one; the others are faint, and Settled has none */}
            <span class="n">{lensCount(s.key, n, count)}</span>
            <span class="l">{s.short}</span>
            {s.g && <span class="k">g{s.g}</span>}
          </button>
        );
      })}
      {p.onToggleList && (
        <button class={`ri lt${p.listOn ? " on" : ""}`} aria-pressed={p.listOn} title={p.listOn ? "Hide the thread list (\\)" : "Show the thread list (\\)"} onClick={p.onToggleList}>
          <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <rect x="3" y="4" width="18" height="16" rx="2" />
            <path d="M9 4v16" />
          </svg>
          <span class="l">List</span>
          <span class="k">\</span>
        </button>
      )}
      {/* V0.141: the load is the rail's middle, its own scroll area (V0.quota-in-thread: the quota moved to the thread's header); the sections above and the bell,
          Changes and Settings below keep their size, so the rail never runs past the window. */}
      {p.profiles && (
        <div class="rmid">
          <LoadRail />
        </div>
      )}
      {p.extra && <div class="railx">{p.extra}</div>}
      {p.onChanges && (
        <button type="button" class={`ri rchg${p.changesOn ? " on" : ""}`} aria-current={p.changesOn ? "page" : undefined} title={p.changesTrain ?? "Changes across threads"} aria-label={`Changes${p.changesNeeds ? `, ${p.changesNeeds} need you` : ""}${p.changesTrain ? `. ${p.changesTrain}` : ""}`} onClick={p.onChanges}>
          <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" dangerouslySetInnerHTML={{ __html: LINE_ICONS["layout-dashboard"] }} />
          <span class="l">Changes</span>
          {p.changesTrain && <span class="dbn-spin rtrain" aria-hidden="true" />}
          {!!p.changesNeeds && (
            <Badge tone="neutral" class="rb">
              {p.changesNeeds}
            </Badge>
          )}
        </button>
      )}
      {p.onSettings && <SettingsGear onClick={p.onSettings} /> /* V0.settings-ia: with the one count, as Changes has */}
      {p.update && <div class="rupd">{p.update}</div>}
      {p.conn === "offline" && p.onRetry ? (
        // V0.stream-liveness: offline, the foot is the Retry now of the phone's Reconnecting strip
        <button type="button" class={`foot ${p.conn}`} title={`${title}. Press to try now.`} onClick={p.onRetry}>
          <i />
          <span class="hn">{connLabel(p.conn)}</span>
          <span class="hn rtry">Retry now</span>
        </button>
      ) : (
        <div class={`foot ${p.conn}`} title={title}>
          <i />
          <span class="hn">{connLabel(p.conn)}</span>
        </div>
      )}
    </nav>
  );
}

export { SECTION_LIMIT } from "./inbox-sections.ts";
// Moved to store.ts (V0.134: the filters read them too); re-exported for the callers here.
export { COLLAPSED_BY_DEFAULT, isOpen } from "./store.ts";

interface RowProps {
  t: Thread;
  now: number;
  sel: boolean;
  picked: boolean;
  guest?: GuestWhy;
  /** opens the row's thread; the same function on every render (useLatest), so a row's props are equal when nothing it
   *  draws changed */
  onOpen(id: string): void;
}

function rowAttrs({ t, sel, onOpen }: RowProps) {
  // V0.list-motion: the row's key and the section it is drawn in, for the list's motion (still-list-ui.ts)
  return { "data-id": t.id, "data-mk": `row:${t.id}`, "data-sec": t.attention.section, onClick: () => onOpen(t.id), role: "option", "aria-selected": sel };
}

// V0.app-state-renders: a row renders only when its thread (the store keeps a thread's object until it changes), the
// clock, its mark, its pick or its guest note changes; an update of another thread, a key in the search or a dialog
// re-renders no row.
const NeedsRow = memo(function NeedsRow(p: RowProps) {
  return <NeedsRowBody t={p.t} now={p.now} look={DESKTOP_LOOK} guest={p.guest} extra={`${p.sel ? " sel" : ""}${p.picked ? " picked" : ""}`} attrs={rowAttrs(p)} />;
});

const OneRow = memo(function OneRow(p: RowProps) {
  return <OneRowBody t={p.t} now={p.now} look={DESKTOP_LOOK} guest={p.guest} extra={`${p.sel ? " sel" : ""}${p.picked ? " picked" : ""}`} attrs={rowAttrs(p)} />;
});

const PLUS = (
  <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
    <path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" />
  </svg>
);

interface InboxProps {
  /** V0.184: the handle on the list's edge (the desktop's; see app.tsx) */
  resizer?: ComponentChildren;
  /** V0.48, V0.196: sections that close by themselves, with their deadline (ms) */
  autoHideAt?: Partial<Record<SectionKey, number>>;
  onSectionActivity?(k: SectionKey): void;
  /** what the filters let through: the counts */
  sec: Sections;
  /** V0.192: the rows: `sec`, with the current thread in its place when the filters hide it */
  rows: Sections;
  /** V0.192: the row that is drawn only because it is the current thread */
  guest: Guest | null;
  now: number;
  selected: string | null;
  picked: Set<string>;
  open: Partial<Record<SectionKey, boolean>>;
  expanded: Partial<Record<SectionKey, boolean>>;
  query: string;
  searchRef: Ref<HTMLInputElement>;
  onQuery(q: string): void;
  onClick(id: string): void;
  onToggle(k: SectionKey): void;
  /** V0.settle-subgroup: the Your move -> Settle sub-group header's "Settle all" (the phone has the same button):
   *  these ids, the threads in that Settle sub-group. ⇧E still settles the marked row's whole section. */
  onSettleAll?(ids: string[]): unknown;
  onExpand(k: SectionKey): void;
  onNew(): void;
  onFocusZone(): void;
  /** V0.status-home: a click on the list's empty space (no row, no header) closes the open thread */
  onBackground?(): void;
  /** the bell and Install controls (phone layout, where the rail is hidden) */
  extra?: ComponentChildren;
  /** the host and project filters (V0.23, V0.134) */
  filter: FilterView;
  /** V0.quiet-lift: a project's page, where its quiet is lifted; V0.114: how many search hits the quiet hides */
  openProject(id: string): void;
  quietHits: number;
  /** V0.ai-search: what AI search may read, in list order (the same reach as the typed search) */
  searchable: Thread[];
  /** Decision 0037: optional "Set up · X of 6" card atop the inbox */
  setup?: ComponentChildren;
}

export function Inbox(p: InboxProps) {
  const ai = useAiSearch(p.query, p.searchable);
  const why = (t: Thread) => (p.guest?.id === t.id ? p.guest.why : undefined);
  const onOpen = useLatest(p.onClick);
  return (
    <aside class="ib" onMouseDown={p.onFocusZone}>
      {p.resizer}
      <div class="top">
        <SearchInput
          as="label"
          class="search"
          inputRef={p.searchRef}
          type="text"
          value={p.query}
          placeholder="Search threads"
          label="Search threads"
          spellcheck={false}
          icon={null}
          kbd={mod("K")}
          kbdAlways
          onInput={p.onQuery}
          onKeyDown={(e) => {
            if (e.key === "Enter") ai.run(); // V0.ai-search
          }}
        />
        <ProjectFilter f={p.filter} now={p.now} />
        {p.extra && <span class="phone-only">{p.extra}</span>}
        <IconButton variant="ghost" class="ibtn" onClick={p.onNew} title="New thread (c)" label="New thread">
          {PLUS}
        </IconButton>
      </div>
      <FilterRow f={p.filter} now={p.now} openProject={p.openProject} />
      {p.quietHits > 0 && <QuietGate now={p.now} what="search" />}
      <div class={`list${p.picked.size ? " picking" : ""}`} role="listbox" aria-label="Threads" onClick={(e) => e.target === e.currentTarget && p.onBackground?.()}>
        {p.setup}
        <AiSearchPanel ai={ai} onOpen={p.onClick} />
        {!p.query.trim() && <FilterEmpty f={p.filter} cls="fempty" />}
        <InboxSections
          sec={p.sec}
          rows={p.rows}
          guest={p.guest}
          now={p.now}
          open={p.open}
          expanded={p.expanded}
          autoHideAt={p.autoHideAt}
          onToggle={p.onToggle}
          onExpand={p.onExpand}
          onSectionActivity={p.onSectionActivity}
          onSettleAll={p.onSettleAll}
          onOpenThread={p.onClick}
          renderRow={(t, { needs, queue: a }) =>
            a ? (
              <OneRowBody
                key={t.id}
                t={t}
                now={p.now}
                look={DESKTOP_LOOK}
                lead={a.lead}
                guest={why(t)}
                extra={`${p.selected === t.id ? " sel" : ""}${p.picked.has(t.id) ? " picked" : ""}${a.attrs.class ? " " + a.attrs.class : ""}`}
                attrs={{ ...rowAttrs({ t, now: p.now, sel: p.selected === t.id, picked: p.picked.has(t.id), onOpen }), ref: a.attrs.ref }}
              />
            ) : needs ? (
              <NeedsRow key={t.id} t={t} now={p.now} sel={p.selected === t.id} picked={p.picked.has(t.id)} guest={why(t)} onOpen={onOpen} />
            ) : (
              <OneRow key={t.id} t={t} now={p.now} sel={p.selected === t.id} picked={p.picked.has(t.id)} guest={why(t)} onOpen={onOpen} />
            )
          }
        />
      </div>
    </aside>
  );
}

/** The filters as the app computed them (V0.134, V0.169), shared by the desktop and the phone. */
export interface FilterView {
  hosts: HostChip[];
  projects: ProjectChip[];
  sel: FilterSel;
  /** V0.169: turn a host off, or back on; V0.204: on the only host on, turn every host back on */
  /** V0.client-refs: by the chip's key (the host's install id) */
  toggleHost(key: string): void;
  setProject(id: string | null): void;
  /** every host on and no project picked */
  clear(): void;
  /** filterEmpty: null, or the second line of the empty state */
  empty: string | null;
}

/** Desktop and phone (V0.100, V0.134, V0.169, V0.204): the host row under the search field, a small pill per host
 *  (its mark, as on every thread row, and its threads in view; the name is in the tooltip and the label); a click turns
 *  the host off (mark grey, count struck through) or back on, and a click on the only host on shows every host again.
 *  It shows only with a choice. V0.lens-quiet: the projects are one menu button (lens-ui.tsx ProjectFilter), beside the
 *  search field on the desktop and in the lens row on the phone. V0.114: picking a quiet project shows the gate here,
 *  not its threads, until the 30 s hold. */
export function FilterRow({ f, now, openProject }: { f: FilterView; now: number; openProject(id: string): void }) {
  const picked = f.projects.find((c) => c.selected)?.project;
  const gate = picked && isQuiet(picked, now);
  if (!f.hosts.length && !gate) return null;
  const n = (x: number) => `${x.toLocaleString()} thread${x === 1 ? "" : "s"} in view`;
  return (
    <>
    {f.hosts.length > 0 && (
    <div class="frows">
      <div class="hfrow" role="group" aria-label="Hosts">
        {f.hosts.map((h) => {
          // V0.170: the host's mark, as everywhere (an offline host's has a ring at its corner).
          // V0.hover-cards: one sentence per fact, not a chain of "·"
          const state = !h.info ? "is not in the host list" : h.info.idWas ? "has a new id" : h.info.online ? "is online" : "is offline";
          const tip = `${h.name} ${state}, ${n(h.n)}. ${h.on ? (h.last ? "It is the only host shown; click to show every host." : "Click to hide its threads.") : "Hidden; click to show its threads."}`;
          return (
            <Chip
              key={h.key}
              raw
              variant={h.on ? "outline" : "soft"}
              class={cx("hft", !h.on && "off")}
              aria-pressed={h.on}
              title={tip}
              aria-label={`${h.name}, ${h.on ? "shown" : "hidden"}, ${n(h.n)}`}
              onClick={() => f.toggleHost(h.key)}
            >
              <HostMark name={h.name} size={16} />
              <span class="hn">{h.n.toLocaleString()}</span>
            </Chip>
          );
        })}
      </div>
    </div>
    )}
    {gate && <QuietGate project={picked} now={now} what="threads" onProject={openProject} />}
    </>
  );
}

/** V0.134, V0.169: the list when a filter is on and none of its threads is in view (its last one left, or is in a
 *  folded section): what is picked or hidden, how many wait in folded sections, and Clear filter (every host on, no
 *  project). */
export function FilterEmpty({ f, cls }: { f: FilterView; cls: string }) {
  if (f.empty === null) return null;
  // V0.169: "for fyr", "with server hidden", "for fyr with server hidden".
  const project = f.projects.find((c) => c.selected)?.project.name;
  const off = f.hosts.filter((h) => !h.on).map((h) => h.short);
  const what = [project ? `for ${project}` : "", off.length ? `with ${off.join(", ")} hidden` : ""].filter(Boolean).join(" ");
  return (
    <div class={cls} role="status" data-mk="empty">
      <span class="fe1">No threads in view {what || "for this filter"}.</span>
      {f.empty && <span class="fe2">{f.empty}</span>}
      <Button size="sm" class="btn fe3" onClick={f.clear}>
        Clear filter
      </Button>
    </div>
  );
}
