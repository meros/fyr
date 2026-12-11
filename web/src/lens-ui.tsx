// V0.lens-quiet: the inbox's lenses as menus, on both fronts. The project filter is one button beside the search
// field (desktop) or in the phone's lens row; it names the project when one is picked. The phone's section lens is one
// button in place of the six-segment strip: it names the section in view and opens the sections as a menu. Only what
// needs the owner is counted loudly; the other counts are faint, and Settled shows none (it only grows).
import type { ComponentChildren } from "preact";
import { createPortal } from "preact/compat";
import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { ContextMenu, MenuRows } from "./menu-ui.tsx";
import { BottomSheet } from "./motion-ui.tsx";
import type { MenuEntry, MenuItem } from "./menu.ts";
import { ProjectIcon } from "./project-ui.tsx";
import { colorVar } from "./projects.ts";
import { quietNote } from "./quiet.ts";
import { StateIcon } from "./icons.tsx";
import { SECTIONS, type SectionKey, type Sections } from "./store.ts";
import type { FilterView } from "./inbox.tsx";
import { cx } from "./ui/index.ts";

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
function MenuButton(p: { class: string; title: string; label: string; menu: string; items(): MenuEntry[]; onPick(it: MenuItem): void; phone?: boolean; children: ComponentChildren }) {
  const btn = useRef<HTMLButtonElement>(null);
  const [at, setAt] = useState<{ x: number; y: number } | null>(null);
  // A press on the button while its menu is open closes it (the menu's mousedown outside) and must not open it again.
  const closedAt = useRef(0);
  const escRef = useRef(false);
  const close = (restoreFocus = false) => {
    closedAt.current = Date.now();
    setAt(null);
    if (restoreFocus) btn.current?.focus({ preventScroll: true });
  };
  const closeRef = useRef(close);
  closeRef.current = close;
  // V0.lens-esc-commit: the Escape listener is in place in the commit that draws the menu or the sheet. A useEffect runs
  // after a paint (preact waits for requestAnimationFrame, or 100 ms where a tab gets no frames), so an Escape pressed in
  // between was lost on the phone, whose sheet has no key handler of its own, and the sheet stayed open.
  useLayoutEffect(() => {
    if (!at) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      if (p.phone) {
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
  }, [at, p.phone]);
  const portalHost = p.phone ? (btn.current?.closest(".m-app") ?? document.body) : null;
  return (
    <>
      <button
        ref={btn}
        type="button"
        class={p.class}
        title={p.title}
        aria-label={p.label}
        aria-haspopup={p.phone ? "dialog" : "menu"}
        aria-expanded={!!at}
        onClick={() => {
          if (at || Date.now() - closedAt.current < 300) return;
          const r = btn.current!.getBoundingClientRect();
          setAt({ x: r.left, y: r.bottom + 4 });
        }}
      >
        {p.children}
      </button>
      {at &&
        (p.phone && portalHost ? (
          createPortal(
            <BottomSheet onClose={() => close(false)} label={p.menu} cls="lensm phone" layer>
              <div class="m-shh">{p.menu}</div>
              <div class="m-lens-list" role="menu" aria-label={p.menu}>
                <MenuRows items={p.items()} onPick={(it) => (close(false), p.onPick(it))} />
              </div>
            </BottomSheet>,
            portalHost,
          )
        ) : (
          <ContextMenu
            x={at.x}
            y={at.y}
            items={p.items()}
            anchor={btn.current}
            label={p.menu}
            cls={cx("lensm", p.phone && "phone")}
            onPick={(it) => (close(true), p.onPick(it))}
            onClose={() => close(escRef.current)}
          />
        ))}
    </>
  );
}

const ALL = "__all";

/** The project filter, one control on both fronts (U19, U24): a funnel while no project is picked, the project's icon
 *  and name while one is. Its menu has every project, the one picked marked, a dot on a project with a thread that
 *  waits for the owner, and a quiet project's note; the counts are in the tooltips only. */
export function ProjectFilter({ f, now, phone }: { f: FilterView; now: number; phone?: boolean }) {
  if (!f.projects.length) return null;
  const picked = f.projects.find((c) => c.selected);
  const waits = f.projects.some((c) => c.waits && !c.selected);
  const n = (x: number) => `${x.toLocaleString()} thread${x === 1 ? "" : "s"} in view`;
  const items = (): MenuEntry[] => [
    { id: ALL, label: "All projects", on: !picked },
    { sep: true },
    ...f.projects.map(({ project: p, n: k, selected, waits: w }): MenuItem => {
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
  ];
  const name = picked?.project.name;
  // V0.46: a picked project in its quiet hours says so on the button.
  const quiet = picked ? quietNote(picked.project, now) : "";
  return (
    <MenuButton
      class={cx("pfb", picked && "on", quiet && "quiet", phone && "phone")}
      title={name ? `Showing ${name}: ${n(picked!.n)}. Click to choose another project.` : "Filter by project"}
      label={name ? `Project filter: ${name}` : "Filter by project"}
      menu="Projects"
      phone={phone}
      items={items}
      onPick={(it) => {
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

/** The faint count of a section in a lens; Settled has none (it only grows, so its number is never news). */
export function lensCount(k: SectionKey, n: number, fmt: (n: number) => string): string {
  return k === "settled" || n === 0 ? "" : fmt(n);
}

/** The phone's section lens (V0.lens-quiet): one button that names the section in view. Your move's count is loud on it
 *  while another section is in view; the menu lists every section with its icon, Your move's count loud and the
 *  others' faint. An empty section is still a place to go, as its band in the list is. */
export function SectionLens({ sec, active, fmt, onJump }: { sec: Sections; active: SectionKey | null; fmt(n: number): string; onJump(k: SectionKey): void }) {
  const at = SECTIONS.find((s) => s.key === (active ?? "needs")) ?? SECTIONS[0];
  const yours = sec.needs.length;
  const items = (): MenuEntry[] =>
    SECTIONS.map((s) => {
      const n = sec[s.key].length;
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
    <MenuButton class="m-lensb" title={`${at.label}. Tap to go to another section.`} label={`Section: ${at.label}${yours ? `. Your move: ${yours}` : ""}`} menu="Sections" phone items={items} onPick={(it) => onJump(it.id as SectionKey)}>
      <StateIcon state={at.state} size={16} />
      <span class="ell">{at.label}</span>
      {at.key !== "needs" && yours > 0 && <span class="lc att">{fmt(yours)}</span>}
      {CHEVRON}
    </MenuButton>
  );
}
