// The two marks every surface shares, drawn rather than typed (V0.ui-marks): the chevron (a fold, or "goes on to") and
// the × of a close button. A typed ▸, ▾, › or × takes its size, weight and height from whichever font has it, so the
// same mark looked different on every screen and platform. Summaries of a <details> draw the chevron from CSS (--chev).
import { cx } from "./cx.ts";

const line = { fill: "none", stroke: "currentColor", "stroke-linecap": "round", "stroke-linejoin": "round", "aria-hidden": "true" } as const;

/** Points right; `open` turns it down. Without `open` it means "goes on to", at a row's end; `back` points left. */
export function Chevron({ open, back, size = 12, class: className }: { open?: boolean; back?: boolean; size?: number; class?: string }) {
  return (
    <svg {...line} class={cx("ui-chev", open && "open", back && "back", className)} viewBox="0 0 12 12" width={size} height={size} stroke-width="1.6">
      <path d="M4.5 2.5 8 6l-3.5 3.5" />
    </svg>
  );
}

export function CloseIcon({ size = 14 }: { size?: number }) {
  return (
    <svg {...line} class="ui-close" viewBox="0 0 14 14" width={size} height={size} stroke-width="1.6">
      <path d="m3 3 8 8M11 3l-8 8" />
    </svg>
  );
}

export function CheckIcon({ size = 12 }: { size?: number }) {
  return (
    <svg {...line} class="ui-check" viewBox="0 0 12 12" width={size} height={size} stroke-width="2">
      <path d="m2.5 6.5 2.5 2.5 4.5-5.5" />
    </svg>
  );
}
