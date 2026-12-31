// Decision 0049 (Pillar 2.3): one shared ScopeFilterBar (`Search` + `ProjectFilter` + `Host` toggle pills)
// used by both Inbox and ChangesBoard across desktop and phone so host and project filtering work identically
// everywhere.

import type { ComponentChildren, Ref } from "preact";
import type { FilterView } from "./filters.ts";
import { HostMark } from "../hosts/host-mark-ui.tsx";
import { isQuiet } from "../snooze-quiet/quiet.ts";
import { QuietGate } from "../snooze-quiet/quiet-ui.tsx";
import { ProjectFilter, WorkspaceFilter } from "./lens-ui.tsx";
import { Button, Chip, SearchInput, cx } from "../../ui/index.ts";

export interface ScopeSearchProps {
  value: string;
  onInput(q: string): void;
  placeholder: string;
  label: string;
  inputRef?: Ref<HTMLInputElement>;
  kbd?: string;
  kbdAlways?: boolean;
  type?: "text" | "search";
  onKeyDown?(e: KeyboardEvent): void;
}

export interface ScopeFilterBarProps {
  /** Shared host & project filter state (Inbox and ChangesBoard). */
  filter: FilterView;
  now: number;
  /** Noun used in tooltips ("thread" in Inbox, "change" in ChangesBoard). */
  unit?: "thread" | "change";
  /** Search field config (Desktop Inbox, Desktop & Phone ChangesBoard). */
  search?: ScopeSearchProps;
  /** Leading control when no search input is shown on this row (e.g. Phone Inbox SectionLens). */
  leading?: ComponentChildren;
  /** Trailing controls on the primary row (e.g. Desktop Inbox New button, ChangesBoard Show ended/settled). */
  trailing?: ComponentChildren;
  /** When provided, renders QuietGate if the selected project is in quiet hours (Inbox). */
  openProject?(id: string): void;
  /** CSS class for the primary control row (e.g. "top", "m-lens", "sfb-row"). */
  rowClass?: string;
}

/** Shared search + ProjectFilter + Host toggle pills bar used by Inbox and ChangesBoard on both fronts. */
export function ScopeFilterBar({ filter, now, unit = "thread", search, leading, trailing, openProject, rowClass = "sfb-row" }: ScopeFilterBarProps) {
  return (
    <>
      <div class={rowClass}>
        {leading}
        {search && (
          <SearchInput
            as="label"
            class="search"
            inputRef={search.inputRef}
            type={search.type ?? "text"}
            value={search.value}
            placeholder={search.placeholder}
            label={search.label}
            spellcheck={false}
            icon={null}
            kbd={search.kbd}
            kbdAlways={search.kbdAlways}
            onInput={search.onInput}
            onKeyDown={search.onKeyDown}
          />
        )}
        <ProjectFilter f={filter} now={now} unit={unit} />
        <WorkspaceFilter f={filter} unit={unit} />
        {trailing}
      </div>
      <FilterRow f={filter} now={now} unit={unit} openProject={openProject} />
    </>
  );
}

/** Desktop and phone (V0.100, V0.134, V0.169, V0.204, V0.calm-5x): the host toggle row appears only while a host is
 *  filtered out or offline so normal multi-host views take no permanent pill bar (all host toggles live inside the
 *  ProjectFilter menu). A click turns the host back on, or shows every host again. */
export function FilterRow({ f, now, unit = "thread", openProject }: { f: FilterView; now: number; unit?: "thread" | "change"; openProject?(id: string): void }) {
  const picked = f.projects.find((c) => c.selected)?.project;
  const gate = openProject && picked && isQuiet(picked, now);
  const showHosts = f.hosts.some((h) => !h.on || (h.info && !h.info.online));
  if (!showHosts && !gate) return null;
  const n = (x: number) => `${x.toLocaleString()} ${unit}${x === 1 ? "" : "s"} in view`;
  return (
    <>
      {showHosts && (
        <div class="frows">
          <div class="hfrow" role="group" aria-label="Hosts">
            {f.hosts.map((h) => {
              const state = !h.info ? "is not in the host list" : h.info.idWas ? "has a new id" : h.info.online ? "is online" : "is offline";
              const tip = `${h.name} ${state}, ${n(h.n)}. ${h.on ? (h.last ? "It is the only host shown; click to show every host." : `Click to hide its ${unit}s.`) : `Hidden; click to show its ${unit}s.`}`;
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
      {gate && openProject && <QuietGate project={picked} now={now} what="threads" onProject={openProject} />}
    </>
  );
}

/** V0.134, V0.169: the empty state when a filter is on and none of its threads is in view. */
export function FilterEmpty({ f, cls }: { f: FilterView; cls: string }) {
  if (f.empty === null) return null;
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
