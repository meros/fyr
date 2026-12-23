// Responsive overlay primitive: renders a positioned popover (HoverCard + usePopoverDismiss) on desktop
// when anchored, a centered DialogScrim when unanchored (modal mode), and a portaled BottomSheet on phone.
import type { ComponentChildren, RefObject } from "preact";
import { createPortal } from "preact/compat";
import { useEffect, useRef } from "preact/hooks";
import { HoverCard, usePopoverDismiss } from "./card-ui.tsx";
import { BottomSheet, DialogScrim } from "./motion-ui.tsx";
import type { Side } from "./popover.ts";
import { useFront } from "../app/front.ts";
import { CloseIcon } from "./Glyphs.tsx";

export interface AnchoredOverlayProps {
  /** Whether the overlay is visible. */
  open: boolean;
  /** Called when the overlay closes (outside click, Escape, Back layer, or anchor leaving view). */
  onClose(): void;
  /** Trigger element ref. When provided on desktop, renders a positioned HoverCard; when omitted, renders a centered DialogScrim. */
  anchor?: RefObject<HTMLElement | null>;
  /** Preferred side for desktop anchored popover (default "below"). */
  place?: Side;
  /** Accessible dialog label (aria-label). */
  label: string;
  /** Optional heading text rendered in the dialog header (.dh) on desktop modal mode or sheet header (.m-shh) on phone when sheetHeader is omitted. */
  title?: string;
  /** Optional custom header rendered at the top of the phone BottomSheet. */
  sheetHeader?: ComponentChildren;
  /** Extra CSS class on the phone BottomSheet panel. */
  sheetClass?: string;
  /** Extra CSS class on the desktop DialogScrim panel (modal mode). */
  dialogClass?: string;
  /** Extra CSS class on the scrim element. */
  scrimClass?: string;
  /** ARIA dialog role (default "dialog"). */
  role?: "dialog" | "alertdialog";
  /** Register a browser history back-layer on phone so Back closes the sheet (default true). */
  layer?: boolean;
  /** Portal an unanchored phone BottomSheet to the nearest .m-app or document.body (default false). An anchored sheet
   *  always portals (V0.lock-sheet-on-top): its anchor sits in chrome such as the phone header, whose skin may give it a
   *  backdrop-filter, and that makes the header the containing block and stacking context of the absolute .m-scrim, so a
   *  sheet left there is squeezed into the 52 px header and drawn under the list. */
  portal?: boolean;
  /** Close on Escape key when rendered as a phone BottomSheet (default false; Back layer handles phone dismiss). */
  escapeOnPhone?: boolean;
  /** Optional ref to the desktop popover/dialog or phone sheet panel element. */
  panelRef?: RefObject<HTMLDivElement | null>;
  /** Optional keydown handler on desktop modal DialogScrim. */
  onKeyDown?: (e: KeyboardEvent) => void;
  children: ComponentChildren;
}

export function AnchoredOverlay({
  open,
  onClose,
  anchor,
  place = "below",
  label,
  title,
  sheetHeader,
  sheetClass,
  dialogClass,
  scrimClass,
  role = "dialog",
  layer = true,
  portal,
  escapeOnPhone = false,
  panelRef,
  onKeyDown,
  children,
}: AnchoredOverlayProps) {
  // On the phone: renders a BottomSheet instead of a desktop popover/dialog.
  const { phone } = useFront();
  const innerPop = useRef<HTMLDivElement>(null);
  const popRef = panelRef ?? innerPop;
  const closeRef = useRef(onClose);
  closeRef.current = onClose;

  // Anchored desktop popover dismiss (click outside or Escape).
  usePopoverDismiss(open && !phone && !!anchor, anchor ? [anchor, popRef] : [popRef], () => closeRef.current());

  // Optional Escape key dismissal for phone sheets (e.g. phone action menu on external keyboards).
  useEffect(() => {
    if (!open || !phone || !escapeOnPhone) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      e.stopPropagation();
      closeRef.current();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [open, phone, escapeOnPhone]);

  if (!open) return null;

  if (phone) {
    const sheet = (
      <BottomSheet onClose={onClose} label={label} cls={sheetClass} scrimCls={scrimClass} role={role} panelRef={panelRef} layer={layer}>
        {sheetHeader !== undefined ? sheetHeader : title ? <div class="m-shh">{title}</div> : null}
        {children}
      </BottomSheet>
    );
    const shouldPortal = !!anchor || !!portal;
    if (!shouldPortal || typeof document === "undefined") return sheet;
    const host = anchor?.current?.closest(".m-app") ?? document.querySelector(".m-app") ?? document.body;
    return createPortal(sheet, host);
  }

  if (anchor) {
    return (
      <HoverCard at={() => anchor.current?.getBoundingClientRect() ?? null} place={place} interactive popRef={popRef} onGone={onClose}>
        {children}
      </HoverCard>
    );
  }

  return (
    <DialogScrim onClose={onClose} onBack={onClose} label={label} cls={dialogClass} scrimCls={scrimClass} role={role} panelRef={panelRef} onKeyDown={onKeyDown}>
      {title && (
        <div class="dh">
          <b>{title}</b>
          <button type="button" class="x" data-close onClick={onClose} aria-label="Close" title="Close (Esc)">
            <CloseIcon />
          </button>
        </div>
      )}
      {children}
    </DialogScrim>
  );
}
