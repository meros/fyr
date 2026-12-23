// The overlay of both fronts: a dialog with a title bar on the desktop, a bottom sheet with the title as its heading
// on the phone (AnchoredOverlay without an anchor). It opens only from the owner's own press (SPEC U26): a caller
// mounts it from a click, a key or a history entry the owner made, never from something that arrived.

import type { ComponentChildren } from "preact";
import { AnchoredOverlay } from "./AnchoredOverlay.tsx";
import { useFront } from "../app/front.ts";

export interface OverlayProps {
  /** the dialog's title bar on the desktop, the sheet's heading on the phone */
  title: string;
  /** the sheet's accessible name on the phone, when it is shorter than the heading (the heading may count threads);
   *  the desktop's dialog is named by its title */
  sheetLabel?: string;
  onClose(): void;
  /** the desktop dialog's wide size */
  wide?: boolean;
  /** more classes on the desktop dialog's panel (V0.119: "settings" keeps one size on every page) */
  cls?: string;
  /** the desktop panel's own keys, before the app's */
  onKeyDown?: (e: KeyboardEvent) => void;
  /** the phone sheet gets a history entry of its own while it is up, so Back closes it (V0.dialogs-review (4)); off
   *  for a sheet that is itself a history entry (the phone's nav sheets) */
  layer?: boolean;
  children: ComponentChildren;
}

export function Overlay({ title, sheetLabel, onClose, wide, cls, onKeyDown, layer = false, children }: OverlayProps) {
  const { phone } = useFront();
  const dialogClass = `${wide ? "wide" : ""}${cls ? ` ${cls}` : ""}`.trim() || undefined;
  return (
    <AnchoredOverlay open onClose={onClose} label={phone ? (sheetLabel ?? title) : title} title={title} dialogClass={dialogClass} onKeyDown={onKeyDown} layer={layer}>
      {children}
    </AnchoredOverlay>
  );
}
