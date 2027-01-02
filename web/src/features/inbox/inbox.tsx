// Rail and inbox list, as the rail direction (decision 0006) and orthogonal shell (decision 0049) draw them.

import type { HostProfiles } from "../hosts/hosts.ts";
import { type ComponentChildren, type Ref, type VNode } from "preact";
import { memo } from "preact/compat";
import { useLatest } from "../../app/latest.ts";
import type { Thread } from "../../state/types/thread.ts";
import type { FilterView } from "./filters.ts";
import { LoadRail } from "../hosts/load-ui.tsx";
import { LINE_ICONS } from "../../ui/lucide.ts";
import { SettingsGear } from "../../settings/settings-entry.tsx";
import { ThreadRow, rowClockEqual, type RowDensity } from "./row-ui.tsx";
import { useApi } from "../../api/api-context.ts";
import type { Api } from "../../api/contract.ts";
import { InboxSections } from "./inbox-sections.tsx";
import { AiSearchPanel, useAiSearch } from "./ai-search-ui.tsx";
import { type Guest, type GuestWhy } from "./selection.ts";
import { rowKey, rowSection, type SectionKey, type Sections } from "./inbox-order.ts";
import { connLabel, connWords, type Conn } from "../../state/store.ts";
import { BrandMark } from "../../ui/icons.tsx";
import { count } from "../../ui/format.ts";
import { QuietGate } from "../snooze-quiet/quiet-ui.tsx";
import { lensCount } from "./lens-ui.tsx";
import { FilterEmpty, FilterRow, ScopeFilterBar } from "./scope-filter-ui.tsx";
import { Badge, Button, IconButton } from "../../ui/index.ts";
import { mod } from "../../app/modkey.ts";

export { FilterEmpty, FilterRow };
export type { FilterView };
export type Theme = "system" | "light" | "dark";

interface RailProps {
  sec: Sections;
  /** V0.one-needs-count: Your move's number */
  yours: number;
  active: SectionKey | null;
  conn: Conn;
  /** Decision 0049 (Pillar 2.1): lighthouse BrandMark navigates to home (matching Phone's Status tap). */
  onHome?(): void;
  homeOn?: boolean;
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
  /** V0.50, Decision 0049: the gear opens Settings in the main pane */
  onSettings?(): void;
  settingsOn?: boolean;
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

export const Rail = memo(function Rail(p: RailProps) {
  // Decision 0031 2.6: the connection is this browser's link to Fyr, the same words through every front; which front it
  // is goes in Settings → This device only.
  // V0.calm-5x: slim rail — Lighthouse (Status), Inbox (with Your move badge; toggles list when clicked while open),
  // Changes, Settings. Host load renders only when abnormal; connection footer renders only when not live (matching
  // the phone header's V0.calm-chrome rule). Keyboard shortcuts g1–g6, gw and \ remain active.
  const title = connWords(p.conn);
  const inboxActive = !!p.listOn && !p.changesOn && !p.settingsOn;
  return (
    <nav class="rail" aria-label="Primary">
      {/* V0.93, Decision 0049 (Pillar 2.1): the isometric lighthouse navigates to home/status on both fronts */}
      <button type="button" class={`brand${p.homeOn ? " on" : ""}`} aria-current={p.homeOn ? "page" : undefined} title="Fyr · Status" aria-label="Status" onClick={p.onHome}>
        <BrandMark size={32} lit={p.yours > 0} />
      </button>
      <button
        type="button"
        class={`ri${p.yours > 0 ? " att" : ""}${inboxActive ? " on" : ""}`}
        data-sec="needs"
        aria-pressed={p.listOn}
        title={p.yours ? `Inbox: ${p.yours} in Your move (g1 · \\ to toggle list)` : "Inbox (\\ to toggle list)"}
        aria-label={`Inbox${p.yours ? `, ${p.yours} in Your move` : ""}`}
        onClick={() => {
          if (!p.listOn && p.onToggleList) p.onToggleList();
          else if (p.sec.needs.length > 0 && (p.changesOn || p.settingsOn || p.active !== "needs")) p.onJump("needs");
          else if (p.onToggleList) p.onToggleList();
        }}
      >
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <polyline points="22 12 16 12 14 15 10 15 8 12 2 12" />
          <path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z" />
        </svg>
        {p.yours > 0 && <span class="n">{lensCount("needs", p.yours, count)}</span>}
        <span class="l">Inbox</span>
      </button>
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
      {/* V0.141, V0.calm-5x: host load renders only while a host is abnormal (hot, queued, undeclared, leftovers). */}
      {p.profiles && (
        <div class="rmid">
          <LoadRail profiles={p.profiles} />
        </div>
      )}
      {p.extra && <div class="railx">{p.extra}</div>}
      {p.onSettings && <SettingsGear onClick={p.onSettings} on={p.settingsOn} />}
      {p.update && <div class="rupd">{p.update}</div>}
      {p.conn !== "live" &&
        (p.conn === "offline" && p.onRetry ? (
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
        ))}
    </nav>
  );
});

export { SECTION_LIMIT } from "./inbox-sections.ts";
export { COLLAPSED_BY_DEFAULT, isOpen } from "./inbox-order.ts";

interface RowProps {
  t: Thread;
  now: number;
  api: Pick<Api, "load">;
  density: RowDensity;
  sel: boolean;
  picked: boolean;
  guest?: GuestWhy;
  onOpen(id: string): void;
  /** V0.workspace-section: see ThreadRowProps */
  lead?: VNode;
  ws?: string;
  line?: string;
  leads?: boolean;
}

function rowAttrs({ t, sel, onOpen }: Pick<RowProps, "t" | "sel" | "onOpen">) {
  return { "data-id": rowKey(t), "data-mk": `row:${rowKey(t)}`, "data-sec": rowSection(t), onClick: () => onOpen(t.id), role: "option", "aria-selected": sel };
}

const DeskRow = memo(
  function DeskRow(p: RowProps) {
    return <ThreadRow t={p.t} now={p.now} density={p.density} guest={p.guest} lead={p.lead} ws={p.ws} leads={p.leads} line={p.line} extra={`${p.sel ? " sel" : ""}${p.picked ? " picked" : ""}`} attrs={rowAttrs(p)} />;
  },
  (a, b) =>
    a.t === b.t &&
    a.density === b.density &&
    a.sel === b.sel &&
    a.picked === b.picked &&
    a.guest === b.guest &&
    a.lead === b.lead &&
    a.ws === b.ws &&
    a.leads === b.leads &&
    a.line === b.line &&
    a.onOpen === b.onOpen &&
    a.api === b.api &&
    rowClockEqual(a.t, a.density, a.now, b.now, a.api),
);

const PLUS = (
  <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true">
    <path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" />
  </svg>
);

interface InboxProps {
  /** V0.184: the handle on the list's edge (the desktop's; see app.tsx) */
  resizer?: ComponentChildren;
  /** what the filters let through: the counts */
  sec: Sections;
  /** V0.one-needs-count: Your move's number */
  yours: number;
  /** V0.192: the rows: `sec`, with the current thread in its place when the filters hide it */
  rows: Sections;
  /** V0.192: the row that is drawn only because it is the current thread */
  guest: Guest | null;
  now: number;
  selected: string | null;
  picked: Set<string>;
  open: Partial<Record<SectionKey, boolean>>;
  expanded: Partial<Record<SectionKey, boolean>>;
  /** V0.workspace-section */
  unfolded: ReadonlySet<string>;
  onFold(key: string): void;
  query: string;
  searchRef: Ref<HTMLInputElement>;
  onQuery(q: string): void;
  onClick(id: string): void;
  onToggle(k: SectionKey): void;
  /** V0.settle-subgroup, V0.ux-inbox-vocabulary-queue: "Settle all" on Your move -> Settle and Finished */
  onSettleAll?(ids: string[], sweep?: boolean): unknown;
  /** V0.hold-and-stopped */
  onResumeAll?(ids: string[]): unknown;
  /** V0.round */
  onRound?(): void;
  onExpand(k: SectionKey): void;
  onNew(): void;
  onFocusZone(): void;
  /** V0.status-home: a click on the list's empty space (no row, no header) closes the open thread */
  onBackground?(): void;
  /** Decision 0049 (Pillar 2.3): desktop bulk-selection bar actions when picked.size > 0 */
  onBulkSettle?(): void;
  onBulkSnooze?(): void;
  onBulkProject?(): void;
  onBulkArchive?(): void;
  onBulkClear?(): void;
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
  const api = useApi();
  const ai = useAiSearch(p.query, p.searchable);
  const why = (t: Thread) => (p.guest?.id === t.id ? p.guest.why : undefined);
  const onOpen = useLatest(p.onClick);
  return (
    <aside class="ib" onMouseDown={p.onFocusZone}>
      {p.resizer}
      <ScopeFilterBar
        filter={p.filter}
        now={p.now}
        rowClass="top"
        openProject={p.openProject}
        search={{
          value: p.query,
          onInput: p.onQuery,
          placeholder: "Search threads",
          label: "Search threads",
          inputRef: p.searchRef,
          kbd: mod("K"),
          kbdAlways: true,
          onKeyDown: (e) => {
            if (e.key === "Enter") ai.run(); // V0.ai-search
          },
        }}
        trailing={
          <IconButton variant="ghost" class="ibtn" onClick={p.onNew} title="New thread (c)" label="New thread">
            {PLUS}
          </IconButton>
        }
      />
      {p.quietHits > 0 && <QuietGate now={p.now} what="search" />}
      <div class={`list${p.picked.size ? " picking" : ""}`} role="listbox" aria-label="Threads" onClick={(e) => e.target === e.currentTarget && p.onBackground?.()}>
        {p.setup}
        <AiSearchPanel ai={ai} onOpen={p.onClick} />
        {!p.query.trim() && <FilterEmpty f={p.filter} cls="fempty" />}
        <InboxSections
          sec={p.sec}
          yours={p.yours}
          rows={p.rows}
          guest={p.guest}
          now={p.now}
          open={p.open}
          expanded={p.expanded}
          unfolded={p.unfolded}
          onFold={p.onFold}
          onToggle={p.onToggle}
          onExpand={p.onExpand}
          onSettleAll={p.onSettleAll}
          onResumeAll={p.onResumeAll}
          onRound={p.onRound}
          onOpenThread={p.onClick}
          renderRow={(t, { density, queue: a, lead, ws, leads, line, marked = true }) =>
            a ? (
              <ThreadRow
                key={t.id}
                t={t}
                now={p.now}
                density="compact"
                lead={a.lead}
                guest={why(t)}
                extra={`${p.selected === t.id ? " sel" : ""}${p.picked.has(t.id) ? " picked" : ""}${a.attrs.class ? " " + a.attrs.class : ""}`}
                attrs={{ ...rowAttrs({ t, sel: p.selected === t.id, onOpen }), ref: a.attrs.ref }}
              />
            ) : (
              <DeskRow key={t.id} t={t} now={p.now} api={api} density={density} lead={lead} ws={ws} leads={leads} line={line} sel={marked && p.selected === t.id} picked={p.picked.has(t.id)} guest={why(t)} onOpen={onOpen} />
            )
          }
        />
      </div>
      {p.picked.size > 0 && (
        <div class="selbar" role="region" aria-label="Bulk actions">
          <div class="selbar-h">
            <span class="selbar-n tnum">{p.picked.size} selected</span>
            {p.onBulkClear && (
              <button type="button" class="selbar-x" onClick={p.onBulkClear} title="Clear selection (Esc)">
                Clear
              </button>
            )}
          </div>
          <div class="selbar-acts">
            {p.onBulkSettle && (
              <Button variant="primary" size="sm" onClick={p.onBulkSettle} title="Settle selected (⇧E)">
                Settle
              </Button>
            )}
            {p.onBulkSnooze && (
              <Button size="sm" onClick={p.onBulkSnooze} title="Snooze selected (s)">
                Snooze…
              </Button>
            )}
            {p.onBulkProject && (
              <Button size="sm" onClick={p.onBulkProject} title="Move selected to project (p)">
                Project…
              </Button>
            )}
            {p.onBulkArchive && (
              <Button size="sm" onClick={p.onBulkArchive} title="Archive selected (#)">
                Archive
              </Button>
            )}
          </div>
        </div>
      )}
    </aside>
  );
}
