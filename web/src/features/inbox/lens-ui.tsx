// V0.lens-quiet, V0.ux-shell-routing-scope: the inbox & ChangesBoard lenses as menus, on both fronts. The project
// filter is one button beside the search field (desktop) or in the lens row (phone); it names the project when one is
// picked and includes inline search when 9 or more projects are offered. The phone's section lens is one button that
// names the section in view and opens the sections as a menu.
import type { ComponentChildren } from "preact";
import { createPortal } from "preact/compat";
import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { ContextMenu, MenuRows } from "../../ui/menu-ui.tsx";
import { BottomSheet } from "../../ui/motion-ui.tsx";
import type { MenuEntry, MenuItem } from "../../ui/menu.ts";
import { ProjectIcon } from "../projects/project-ui.tsx";
import { HostMark } from "../hosts/host-mark-ui.tsx";
import { colorVar, enterAction } from "../projects/projects.ts";
import { quietNote } from "../snooze-quiet/quiet.ts";
import { StateIcon } from "../../ui/icons.tsx";
import { SECTIONS, type SectionKey, type Sections } from "./inbox-order.ts";
import { filterProjectChips, PROJECT_FILTER_SEARCH_THRESHOLD, type FilterView } from "./filters.ts";
import { cx } from "../../ui/index.ts";
import { useFront } from "../../app/front.ts";

export { filterProjectChips, PROJECT_FILTER_SEARCH_THRESHOLD };

const CHEVRON = (
  <svg class="lchev" viewBox="0 0 12 12" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M3 4.5 6 8l3-3.5" />
  </svg>
);

const FUNNEL = (
  <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M3 5h18l-7 8v6l-4-2v-4z" />
  </svg>
);

/** A button that opens a menu under itself on desktop, or a bottom sheet with Back-layer support on phone, only on the
 *  owner's press (U26). On desktop, the keys are the menu's (menu-ui.tsx): arrows move, Enter picks, Esc closes; focus
 *  returns to the button on Esc or selection, not when clicking outside onto another element. */
function MenuButton(p: {
  class: string;
  title: string;
  label: string;
  menu: string;
  items(): MenuEntry[];
  header?(close: (restoreFocus?: boolean) => void): ComponentChildren;
  empty?: ComponentChildren;
  onOpenChange?(open: boolean): void;
  onPick(it: MenuItem): void;
  children: ComponentChildren;
}) {
  const { phone } = useFront();
  const btn = useRef<HTMLButtonElement>(null);
  const [at, setAt] = useState<{ x: number; y: number } | null>(null);
  // A press on the button while its menu is open closes it (the menu's mousedown outside) and must not open it again.
  const closedAt = useRef(0);
  const escRef = useRef(false);
  const close = (restoreFocus = false) => {
    closedAt.current = Date.now();
    setAt(null);
    p.onOpenChange?.(false);
    if (restoreFocus) btn.current?.focus({ preventScroll: true });
  };
  const closeRef = useRef(close);
  closeRef.current = close;
  // V0.lens-esc-commit: the Escape listener is in place in the commit that draws the menu or the sheet.
  useLayoutEffect(() => {
    if (!at) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      if (phone) {
        if (e.defaultPrevented) return;
        e.preventDefault();
        e.stopPropagation();
        closeRef.current(true);
      } else {
        escRef.current = true;
        queueMicrotask(() => {
          escRef.current = false;
        });
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [at, phone]);
  const portalHost = phone ? (btn.current?.closest(".m-app") ?? document.body) : null;
  const list = at ? p.items() : [];
  const hdr = at && p.header ? p.header(close) : undefined;
  return (
    <>
      <button
        ref={btn}
        type="button"
        class={p.class}
        title={p.title}
        aria-label={p.label}
        aria-haspopup={phone ? "dialog" : "menu"}
        aria-expanded={!!at}
        onClick={() => {
          if (at || Date.now() - closedAt.current < 300) return;
          const r = btn.current!.getBoundingClientRect();
          p.onOpenChange?.(true);
          setAt({ x: r.left, y: r.bottom + 4 });
        }}
      >
        {p.children}
      </button>
      {at &&
        (phone && portalHost ? (
          createPortal(
            <BottomSheet onClose={() => close(false)} label={p.menu} cls="lensm phone" layer>
              <div class="m-shh">{p.menu}</div>
              {hdr}
              <div class="m-lens-list" role="menu" aria-label={p.menu}>
                {list.length ? <MenuRows items={list} onPick={(it) => (close(false), p.onPick(it))} /> : p.empty}
              </div>
            </BottomSheet>,
            portalHost,
          )
        ) : (
          <ContextMenu
            x={at.x}
            y={at.y}
            items={list}
            anchor={btn.current}
            label={p.menu}
            cls={cx("lensm", phone && "phone")}
            header={hdr}
            empty={p.empty}
            onPick={(it) => (close(true), p.onPick(it))}
            onClose={() => close(escRef.current)}
          />
        ))}
    </>
  );
}

const ALL = "__all";
const HOST_PREFIX = "__host:";

/** The project & host filter, one control on both fronts (U19, U24, Decision 0049 Pillar 2.3, V0.calm-5x): a funnel
 *  while no project or host is filtered, the project's icon and name while one is. Shows inline search when 9 or more
 *  projects are offered, and includes host toggles inside the menu when multiple hosts exist so the main inbox needs
 *  no permanent host pill strip. */
export function ProjectFilter({ f, now, unit = "thread" }: { f: FilterView; now: number; unit?: "thread" | "change" }) {
  const { phone } = useFront();
  const [pq, setPq] = useState("");
  if (!f.projects.length && !f.hosts.length) return null;
  const searchable = f.projects.length >= PROJECT_FILTER_SEARCH_THRESHOLD;
  const picked = f.projects.find((c) => c.selected);
  const hiddenHosts = f.hosts.filter((h) => !h.on).length;
  const waits = f.projects.some((c) => c.waits && !c.selected);
  const n = (x: number) => `${x.toLocaleString()} ${unit}${x === 1 ? "" : "s"} in view`;
  const shown = searchable ? filterProjectChips(f.projects, pq) : f.projects;
  const hasQuery = searchable && pq.trim().length > 0;
  const hostItems: MenuEntry[] =
    !hasQuery && f.hosts.length > 0
      ? [
          ...(f.projects.length ? ([{ sep: true }] as MenuEntry[]) : []),
          ...f.hosts.map((h): MenuItem => ({
            id: `${HOST_PREFIX}${h.key}`,
            label: h.name,
            on: h.on,
            hint: `${h.name}: ${n(h.n)}. ${h.on ? (h.last ? "Only host shown; click to show all." : "Click to hide.") : "Hidden; click to show."}`,
            lead: <HostMark name={h.name} size={16} />,
            end: <span class="lq tnum">{h.on ? h.n.toLocaleString() : "hidden"}</span>,
          })),
        ]
      : [];
  const items = (): MenuEntry[] => [
    ...(!hasQuery && f.projects.length ? ([{ id: ALL, label: "All projects", on: !picked }, { sep: true }] as MenuEntry[]) : []),
    ...shown.map(({ project: p, n: k, selected, waits: w }): MenuItem => {
      const note = quietNote(p, now);
      return {
        id: p.id ?? p.name,
        label: p.name,
        on: selected,
        hint: `${p.name}: ${n(k)}${note ? ` · ${note}, hidden from the inbox` : ""}`,
        lead: <ProjectIcon project={p} name={p.name} size={16} />,
        end: (note || w) && (
          <>
            {note && <span class="lq">{note}</span>}
            {w && <i class="pfd" aria-label="waits for you" />}
          </>
        ),
      };
    }),
    ...hostItems,
  ];
  const header = searchable
    ? (close: (restoreFocus?: boolean) => void) => (
        <div class="lens-srch">
          <input
            type="search"
            class="pq"
            value={pq}
            placeholder="Filter projects…"
            aria-label="Filter projects"
            onInput={(e) => setPq((e.target as HTMLInputElement).value)}
            onKeyDown={(e) => {
              e.stopPropagation();
              if (e.key === "Escape") {
                e.preventDefault();
                if (pq) setPq("");
                else close(true);
              } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault();
                const container = (e.currentTarget as HTMLElement).closest("[role=menu], .m-sheet");
                const rows = [...(container?.querySelectorAll<HTMLElement>("[role=menuitem]:not([aria-disabled=true])") ?? [])];
                if (rows.length) (e.key === "ArrowDown" ? rows[0] : rows[rows.length - 1]).focus();
              } else if (e.key === "Enter") {
                const act = enterAction(shown.map((c) => c.project), pq, false);
                if (act && "pick" in act) {
                  e.preventDefault();
                  f.setProject(act.pick.id ?? null);
                  close(!phone);
                }
              }
            }}
          />
        </div>
      )
    : undefined;
  const name = picked?.project.name;
  // V0.46: a picked project in its quiet hours says so on the button.
  const quiet = picked ? quietNote(picked.project, now) : "";
  return (
    <MenuButton
      class={cx("pfb", (picked || hiddenHosts > 0) && "on", quiet && "quiet", phone && "phone")}
      title={name ? `Showing ${name}: ${n(picked!.n)}. Click to choose another project.` : hiddenHosts > 0 ? `${hiddenHosts} host${hiddenHosts === 1 ? "" : "s"} hidden. Click to filter.` : "Filter by project or host"}
      label={name ? `Project filter: ${name}` : hiddenHosts > 0 ? `Filter (${hiddenHosts} host${hiddenHosts === 1 ? "" : "s"} hidden)` : "Filter by project"}
      menu={f.hosts.length ? "Filter" : "Projects"}
      items={items}
      header={header}
      empty={<div class="lens-empty">No project matches.</div>}
      onOpenChange={(open) => {
        if (!open) setPq("");
      }}
      onPick={(it) => {
        if (it.id.startsWith(HOST_PREFIX)) {
          f.toggleHost(it.id.slice(HOST_PREFIX.length));
          return;
        }
        const c = f.projects.find((x) => (x.project.id ?? x.project.name) === it.id);
        f.setProject(it.id === ALL || !c ? null : (c.project.id ?? null));
      }}
    >
      {picked ? (
        <span class="pfbi" style={{ "--pc": colorVar(picked.project.color, picked.project.name) }}>
          <ProjectIcon project={picked.project} name={picked.project.name} size={16} />
          <span class="ell">{picked.project.name}</span>
          {quiet && <span class="pfq">{quiet}</span>}
        </span>
      ) : (
        <>
          {FUNNEL}
          {phone && <span class="ell">All projects</span>}
        </>
      )}
      {waits && <i class="pfd" aria-label="a project waits for you" />}
      {CHEVRON}
    </MenuButton>
  );
}

const WS_FILTER_ICON = (
  <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <rect x="3" y="3" width="7" height="7" rx="1.5" />
    <rect x="14" y="3" width="7" height="7" rx="1.5" />
    <rect x="3" y="14" width="7" height="7" rx="1.5" />
    <rect x="14" y="14" width="7" height="7" rx="1.5" />
  </svg>
);

/** V0.workspace-ux: Workspace filter in ScopeFilterBar (used by ChangesBoard on both fronts). */
export function WorkspaceFilter({ f, unit = "change" }: { f: FilterView; unit?: "thread" | "change" }) {
  const { phone } = useFront();
  const list = f.workspaces ?? [];
  if (!list.length || !f.setWorkspace) return null;
  const picked = list.find((c) => c.selected);
  const waits = list.some((c) => c.waits && !c.selected);
  const n = (x: number) => `${x.toLocaleString()} ${unit}${x === 1 ? "" : "s"} in view`;
  const items = (): MenuEntry[] => [
    { id: ALL, label: "All workspaces", on: !picked },
    { sep: true },
    ...list.map(({ goal: g, n: k, selected, waits: w }): MenuItem => ({
      id: g.id,
      label: g.title || "Untitled",
      on: selected,
      hint: `${g.title || "Untitled"}: ${n(k)}`,
      end: w ? <i class="pfd" aria-label="waits for you" /> : <span class="lq tnum">{k}</span>,
    })),
  ];
  return (
    <MenuButton
      class={cx("pfb", picked && "on", phone && "phone")}
      title={picked ? `Showing workspace ${picked.goal.title}: ${n(picked.n)}. Click to choose another.` : "Filter by workspace"}
      label={picked ? `Workspace filter: ${picked.goal.title}` : "Filter by workspace"}
      menu="Workspaces"
      items={items}
      onPick={(it) => f.setWorkspace?.(it.id === ALL ? null : it.id)}
    >
      {picked ? (
        <span class="pfbi">
          {WS_FILTER_ICON}
          <span class="ell">{picked.goal.title || "Untitled"}</span>
        </span>
      ) : (
        <>
          {WS_FILTER_ICON}
          <span class="ell">Workspaces</span>
        </>
      )}
      {waits && <i class="pfd" aria-label="a workspace waits for you" />}
      {CHEVRON}
    </MenuButton>
  );
}

/** The faint count of a section in a lens; Settled has none (it only grows, so its number is never news). */
export function lensCount(k: SectionKey, n: number, fmt: (n: number) => string): string {
  return k === "settled" || n === 0 ? "" : fmt(n);
}

/** The phone's section lens (V0.lens-quiet): one button that names the section in view. Your move's count is loud on it
 *  while another section is in view; the menu lists every section with its icon, Your move's count loud and the
 *  others' faint. An empty section is still a place to go, as its band in the list is; Workspaces has neither while none is
 *  open. */
export function SectionLens({ sec, yours, active, fmt, onJump }: { sec: Sections; /** V0.one-needs-count: Your move's number */ yours: number; active: SectionKey | null; fmt(n: number): string; onJump(k: SectionKey): void }) {
  const at = SECTIONS.find((s) => s.key === (active ?? "needs")) ?? SECTIONS[0];
  const items = (): MenuEntry[] =>
    SECTIONS.filter((s) => s.key !== "workspaces" || sec.workspaces.length).map((s) => {
      const n = s.key === "needs" ? yours : sec[s.key].length;
      const c = lensCount(s.key, n, fmt);
      return {
        id: s.key,
        label: s.label,
        on: s.key === at.key,
        lead: <StateIcon state={s.state} size={16} />,
        end: c && <span class={cx("lc", s.key === "needs" && "att")}>{c}</span>,
      };
    });
  return (
    <MenuButton class="m-lensb" title={`${at.label}. Tap to go to another section.`} label={`Section: ${at.label}${yours ? `. Your move: ${yours}` : ""}`} menu="Sections" items={items} onPick={(it) => onJump(it.id as SectionKey)}>
      <StateIcon state={at.state} size={16} />
      <span class="ell">{at.label}</span>
      {at.key !== "needs" && yours > 0 && <span class="lc att">{fmt(yours)}</span>}
      {CHEVRON}
    </MenuButton>
  );
}
