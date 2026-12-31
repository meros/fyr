// SPEC 0.5 V0.31: Fyr's right-click menu. Opens at the pointer, stays inside the
// window, works from the keyboard, closes on a click outside, a scroll that moves what it was
// opened on, or Escape.
import type { ComponentChildren, RefObject } from "preact";
import { createPortal } from "preact/compat";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { anchorMoved, entryForKey, shouldStopMenuKey, type MenuEntry, type MenuItem } from "./menu.ts";
export { shouldStopMenuKey };
import { isTextTarget } from "../app/keys.ts";
import { useEnterExit } from "./motion-ui.tsx";
import { Button } from "./Button.tsx";
import { cx } from "./cx.ts";
import { Chevron } from "./Glyphs.tsx";

const ENTRY = "[role=menuitem]:not([aria-disabled=true])";

/** V0.menu-keeps-focus: an open menu keeps the keyboard's place when its entries change under it. An entry is drawn
 *  by its id, and a thread that changes while the menu is open swaps one for another (Mark seen becomes Mark unseen
 *  1.5 s after the thread opens, Stop run goes when the run ends): the focused button leaves the page, the focus
 *  falls to the body, and the menu's keys stop reaching it. So the menu remembers which entry had the focus and, after
 *  a render that left the focus on nothing, gives it to the entry now in that place. `ref` is the element that holds
 *  the entries; it may be empty while the menu is closed. Desktop only: the phone shows these actions in a sheet that
 *  is tapped, with no keyboard and so no focus to keep. */
export function useKeepMenuFocus(ref: RefObject<HTMLElement | null>) {
  const at = useRef(-1);
  useLayoutEffect(() => {
    const items = [...(ref.current?.querySelectorAll<HTMLElement>(ENTRY) ?? [])];
    const i = items.indexOf(document.activeElement as HTMLElement);
    if (i >= 0) at.current = i;
    else if (!items.length) at.current = -1;
    else if (at.current >= 0 && (!document.activeElement || document.activeElement === document.body)) items[Math.min(at.current, items.length - 1)].focus();
  });
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    // Attach synchronously on mount so a freshly opened portaled menu tracks focus moves before the first paint.
    const on = (e: FocusEvent) => (at.current = [...el.querySelectorAll<HTMLElement>(ENTRY)].indexOf(e.target as HTMLElement));
    const off = (e: FocusEvent) => {
      if (e.relatedTarget && !el.contains(e.relatedTarget as Node)) at.current = -1;
    };
    el.addEventListener("focusin", on);
    el.addEventListener("focusout", off);
    return () => {
      el.removeEventListener("focusin", on);
      el.removeEventListener("focusout", off);
    };
  }, [ref]);
}

function restoreMenuFocus(anchor?: Element | null, prev?: HTMLElement | null) {
  if (anchor instanceof HTMLElement && anchor.isConnected && (anchor.tabIndex >= 0 || anchor.matches("button,a[href],input,select,textarea,[tabindex]"))) {
    anchor.focus();
    return;
  }
  if (prev && prev.isConnected && prev !== document.body) prev.focus();
}

/** anchor: the element the menu was opened on; a scroll closes the menu only when it moves that element. */
export function ContextMenu({ x, y, items, anchor, label, cls, header, empty, onPick, onClose }: { x: number; y: number; items: MenuEntry[]; anchor?: Element | null; /** V0.lens-quiet: the menu's name for a screen reader */ label?: string; cls?: string; /** Optional top slot inside the menu (e.g. inline search input for long ProjectFilter lists) */ header?: ComponentChildren; /** Shown when `items` has no selectable entries */ empty?: ComponentChildren; onPick(it: MenuItem): void; onClose(): void }) {
  const ref = useRef<HTMLDivElement>(null);
  const prevFocus = useRef<HTMLElement | null>(typeof document !== "undefined" ? (document.activeElement as HTMLElement | null) : null);
  const [pos, setPos] = useState({ left: x, top: y, origin: "top left" });
  useKeepMenuFocus(ref);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    const flipX = x + r.width > window.innerWidth - 4;
    const flipY = y + r.height > window.innerHeight - 4;
    const left = Math.max(4, Math.min(x, window.innerWidth - r.width - 4));
    const top = flipY ? Math.max(4, y - r.height) : y;
    const origin = `${flipY ? "bottom" : "top"} ${flipX ? "right" : "left"}`;
    el.style.left = `${left}px`;
    el.style.top = `${top}px`;
    el.style.transformOrigin = origin;
    setPos({ left, top, origin });
    // When a search header is present, focus its input; otherwise open on the chosen entry or first item.
    const hdrInput = el.querySelector<HTMLElement>(".lens-srch input");
    if (hdrInput) hdrInput.focus();
    else (el.querySelector<HTMLElement>("[role=menuitem][aria-current=true]") ?? el.querySelector<HTMLElement>("[role=menuitem]:not([aria-disabled=true])"))?.focus();
  }, [x, y]);
  useEnterExit(ref, "menu");
  /* eslint-disable react-hooks/exhaustive-deps -- the menu's listeners are set once, for the menu's life; the anchor's place when it opened (top0) is what a scroll is measured against */
  useEffect(() => {
    const away = (e: Event) => {
      if (!ref.current?.contains(e.target as Node)) onClose();
    };
    const close = () => onClose();
    const top = () => (anchor?.isConnected ? anchor.getBoundingClientRect().top : null);
    const top0 = anchor ? top() : null;
    const scrolled = () => {
      if (anchorMoved(top0, top())) onClose();
    };
    document.addEventListener("mousedown", away, true);
    window.addEventListener("scroll", scrolled, true);
    window.addEventListener("blur", close);
    window.addEventListener("resize", close);
    return () => {
      document.removeEventListener("mousedown", away, true);
      window.removeEventListener("scroll", scrolled, true);
      window.removeEventListener("blur", close);
      window.removeEventListener("resize", close);
    };
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */
  const onKey = (e: KeyboardEvent) => {
    e.stopPropagation(); // the inbox keys must not act while the menu has focus
    if (isTextTarget(e.target)) return; // inline search field owns typing, Enter, ArrowDown/Up, Escape
    const list = [...(ref.current?.querySelectorAll<HTMLElement>("[role=menuitem]:not([aria-disabled=true])") ?? [])];
    const i = list.indexOf(document.activeElement as HTMLElement);
    if (e.key === "Escape") {
      e.preventDefault();
      onClose();
      restoreMenuFocus(anchor, prevFocus.current);
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const hdrInput = ref.current?.querySelector<HTMLElement>(".lens-srch input");
      if (e.key === "ArrowUp" && i === 0 && hdrInput) {
        hdrInput.focus();
        return;
      }
      const n = list.length;
      if (n) list[(i + (e.key === "ArrowDown" ? 1 : n - 1) + n) % n].focus();
    } else if (e.key === "Tab") {
      e.preventDefault();
    } else if (!e.metaKey && !e.ctrlKey && !e.altKey) {
      // A key shown beside an entry runs it: the menu shows no hint for a key that would do nothing here.
      const it = entryForKey(items, e.key);
      if (it) (e.preventDefault(), onPick(it));
    }
  };
  // V0.menu-portal: the menu is drawn in <body>, not where it was opened. The inbox and the thread header are each a
  // stacking context (z-index 1), so a menu drawn inside the inbox went under the thread pane's header.
  return createPortal(
    <div class={`ctxm${cls ? " " + cls : ""}`} ref={ref} role="menu" aria-label={label} style={{ left: `${pos.left}px`, top: `${pos.top}px`, transformOrigin: pos.origin }} onKeyDown={onKey} onContextMenu={(e) => e.preventDefault()}>
      {header}
      {items.length ? <MenuRows items={items} onPick={onPick} /> : empty}
    </div>,
    document.body,
  );
}

/** The rows of a menu, one look for the row's right-click menu and the thread header's ⋯ menu: the label, the key at
 *  the right, a line between groups, under an entry that is off the reason why, and a "More…" fold for rare actions. */
export function MenuRows({ items, onPick }: { items: MenuEntry[]; onPick(it: MenuItem): void }) {
  const [moreOpen, setMoreOpen] = useState(false);
  return (
    <>
      {items.map((it, k) =>
        "sep" in it ? (
          <div key={k} class="ctxm-sep" role="separator" />
        ) : "more" in it ? (
          moreOpen ? (
            <MenuRows key={`more-${k}`} items={it.more} onPick={onPick} />
          ) : (
            <button
              key={`more-${k}`}
              type="button"
              class="ctxm-i ctxm-more"
              role="menuitem"
              aria-expanded={false}
              onClick={(e) => {
                e.stopPropagation();
                setMoreOpen(true);
              }}
            >
              <span class="ctxm-t">
                <span class="ell">{it.label ?? "More…"}</span>
              </span>
              <span class="ctxm-e" aria-hidden="true">
                <Chevron />
              </span>
            </button>
          )
        ) : (
          <button key={it.id} class={`ctxm-i${it.on ? " on" : ""}`} role="menuitem" aria-current={it.on ? true : undefined} aria-disabled={it.disabled ? true : undefined} title={it.disabled ? undefined : it.hint} onClick={() => !it.disabled && onPick(it)}>
            {it.lead && <span class="ctxm-l">{it.lead}</span>}
            <span class="ctxm-t">
              <span class="ell">{it.label}</span>
              {(it.disabled || it.sub) && <small class="ell">{it.disabled || it.sub}</small>}
            </span>
            {it.end && <span class="ctxm-e">{it.end}</span>}
            {it.key && <kbd>{it.key}</kbd>}
          </button>
        ),
      )}
    </>
  );
}

/** Animated dropdown panel shared by ThreadMenu and MoreMenu (enter + exit via compositor-only useEnterExit).
 *  Portaled to document.body and positioned from the trigger's bounding rect (like ContextMenu/HoverCard) so
 *  overflow:hidden cards (.ui-card, .chl) never clip it and local stacking contexts (.thh z-index: 1) never trap it
 *  behind sticky thread bars (.cv-cu, .dcm-bar). */
export function MenuDrop({
  label,
  items,
  anchor,
  menuRef,
  onPick,
  onClose,
  onKeyDown,
}: {
  label: string;
  items: MenuEntry[];
  anchor: RefObject<HTMLElement | null>;
  menuRef?: RefObject<HTMLDivElement | null>;
  onPick(it: MenuItem): void;
  onClose(): void;
  onKeyDown?(e: KeyboardEvent): void;
}) {
  const innerRef = useRef<HTMLDivElement>(null);
  const ref = menuRef ?? innerRef;
  useKeepMenuFocus(ref);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ar = anchor.current?.getBoundingClientRect();
    if (ar) {
      const mr = el.getBoundingClientRect();
      const gap = 4;
      const flipY = ar.bottom + gap + mr.height > window.innerHeight - 4 && ar.top - gap - mr.height >= 4;
      const top = flipY ? ar.top - gap - mr.height : Math.max(4, Math.min(ar.bottom + gap, window.innerHeight - mr.height - 4));
      const left = Math.max(4, Math.min(ar.right - mr.width, window.innerWidth - mr.width - 4));
      const origin = `${flipY ? "bottom" : "top"} ${left + mr.width <= ar.right + 1 ? "right" : "left"}`;
      el.style.left = `${left}px`;
      el.style.top = `${top}px`;
      el.style.transformOrigin = origin;
    }
    // V0.board-menu-focus: the first entry takes the focus in the commit that draws the menu. A useEffect runs after a
    // paint (preact waits for requestAnimationFrame, or 100 ms where a tab gets no frames), so a key pressed in between
    // went to the button, and the inbox's Esc acted under the open menu.
    el.querySelector<HTMLElement>(ENTRY)?.focus();
  }, [anchor, ref]);
  useEnterExit(ref, "menu");
  /* eslint-disable react-hooks/exhaustive-deps -- the menu's listeners live for the menu's open lifetime; top0 snapshots the anchor on open */
  useEffect(() => {
    const away = (e: MouseEvent) => {
      const t = e.target as Node;
      if (!ref.current?.contains(t) && !anchor.current?.contains(t)) onClose();
    };
    const top = () => (anchor.current?.isConnected ? anchor.current.getBoundingClientRect().top : null);
    const top0 = top();
    const scrolled = () => {
      if (anchorMoved(top0, top())) onClose();
    };
    const close = () => onClose();
    document.addEventListener("mousedown", away, true);
    window.addEventListener("scroll", scrolled, true);
    window.addEventListener("resize", close);
    window.addEventListener("blur", close);
    return () => {
      document.removeEventListener("mousedown", away, true);
      window.removeEventListener("scroll", scrolled, true);
      window.removeEventListener("resize", close);
      window.removeEventListener("blur", close);
    };
  }, []);
  /* eslint-enable react-hooks/exhaustive-deps */
  return createPortal(
    <div ref={ref} class="tmenu-l" role="menu" aria-label={label} onKeyDown={onKeyDown}>
      <MenuRows items={items} onPick={onPick} />
    </div>,
    document.body,
  );
}

/** V0.board-view: a ⋯ button that opens a menu of its own entries under it (a change card's Refresh now, Done, End
 *  change…). The thread header's ⋯ (thread.tsx `ThreadMenu`) behaves the same: click or Enter opens it, the arrows move,
 *  Esc closes it and gives the focus back to the button, a click outside closes it. The phone taps the same button; its
 *  touch size is in changes.css. */
export function MoreMenu({ items, onPick, label, busy = false }: { items: MenuEntry[]; onPick(id: string): void; label: string; busy?: boolean }) {
  const [open, setOpen] = useState(false);
  const menuRef = useRef<HTMLDivElement>(null);
  const btn = useRef<HTMLButtonElement>(null);
  const run = (id: string) => {
    setOpen(false);
    onPick(id);
  };
  const onKey = (e: KeyboardEvent) => {
    if (!shouldStopMenuKey(open)) return;
    e.stopPropagation(); // the inbox keys must not act while the menu is open
    const els = [...(menuRef.current?.querySelectorAll<HTMLElement>(ENTRY) ?? [])];
    const i = els.indexOf(document.activeElement as HTMLElement);
    if (e.key === "Escape") {
      e.preventDefault();
      setOpen(false);
      btn.current?.focus();
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const n = els.length;
      els[(i + (e.key === "ArrowDown" ? 1 : n - 1) + n) % n]?.focus();
    } else if (e.key === "Tab") setOpen(false);
  };
  return (
    <div class="tmenu mmenu" onKeyDown={onKey}>
      <Button ref={btn} class={cx("btn mmenu-b", busy && "busy")} disabled={busy} aria-busy={busy || undefined} aria-haspopup="menu" aria-expanded={open} aria-label={label} title={label} onClick={() => setOpen(!open)}>
        ⋯
      </Button>
      {open && <MenuDrop label={label} items={items} anchor={btn} menuRef={menuRef} onPick={(it) => run(it.id)} onClose={() => setOpen(false)} onKeyDown={onKey} />}
    </div>
  );
}
