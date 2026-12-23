// V0.toast-spot: where the Undo toast stands while a thread is open, on both fronts. The bottom of an open thread is
// where the owner acts next (the next-step chips with Settle, the docked card, the composer), so a toast there covered
// the next thread's Settle right after a settle. With a thread open the toast hangs just under the thread's header,
// centred on the conversation, over its oldest visible lines; with no thread open it keeps its place at the bottom.

/** The element whose top edge the toast hangs from: the open thread's conversation, or its header on a tab without
 *  one (Changes, PR), where the toast hangs from the header's bottom edge. V0.round: the same under a round's header,
 *  off the buttons of the card at the bottom. */
function anchor(root: ParentNode): { el: Element; edge: "top" | "bottom" } | null {
  const convo = root.querySelector(".th .convo, .m-thread .convo");
  if (convo) return { el: convo, edge: "top" };
  const head = root.querySelector(".th>.thh, .m-thread>.m-tth, .rdpane>.rdh, .m-round>.m-nh");
  return head ? { el: head, edge: "bottom" } : null;
}

/** The gap between the anchor's edge and the toast, in px. */
const GAP = 8;

/** Where the toast's top edge and horizontal centre go, in the coordinates of `box` (the viewport when null: the desktop
 *  toast is fixed; the phone's is absolute inside .m-app). Null when no thread is open: the toast keeps its CSS place. */
export function toastSpot(root: ParentNode, box: DOMRect | null): { top: number; centre: number } | null {
  const a = anchor(root);
  if (!a) return null;
  const r = a.el.getBoundingClientRect();
  if (!r.width) return null;
  const top = (a.edge === "top" ? r.top : r.bottom) + GAP - (box?.top ?? 0);
  return { top, centre: r.left + r.width / 2 - (box?.left ?? 0) };
}

import type { AppRoute } from "./route.ts";

/** Places `el` at the spot, or back at its CSS place. It reads the layout once, when the toast appears or the open
 *  route changes, never on an ordinary render. */
export function toastPlaceKey(route: AppRoute | null | undefined, listOn: boolean): string {
  const r = !route ? "" : route.kind === "thread" ? `thread:${route.id}` : route.kind;
  return `${r}|${listOn}`;
}

export function placeToast(el: HTMLElement, phone: boolean): void {
  const box = phone ? (el.offsetParent as HTMLElement | null)?.getBoundingClientRect() ?? null : null;
  const s = toastSpot(document, box);
  // A data attribute, not a class: the toast's class is the component's, and a render writes it whole.
  if (s) el.dataset.spot = "thread";
  else delete el.dataset.spot;
  if (!s) {
    el.style.removeProperty("top");
    el.style.removeProperty("left");
    return;
  }
  el.style.top = `${Math.round(s.top)}px`;
  // The phone's toast spans the screen (left and right 12 px), so only its top moves.
  if (!phone) el.style.left = `${Math.round(s.centre)}px`;
}
