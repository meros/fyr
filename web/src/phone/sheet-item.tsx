// A phone sheet's row and its icon, shared by the phone's sheets and the overlays both fronts draw.

import type { ComponentChildren } from "preact";
import { LINE_ICONS } from "../ui/lucide.ts";

/** A sheet row's icon, from the set the projects use: every row of a sheet leads with one, so the words line up under a mark. */
export function LineIcon({ name }: { name: string }) {
  return <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" dangerouslySetInnerHTML={{ __html: LINE_ICONS[name] }} />;
}

/** A row of a phone sheet: its icon, the label with a line under it, and what sits at its end (a time, a gesture). */
export function Item({ icon, label, sub, right, disabled, onClick }: { icon?: ComponentChildren; label: string; sub?: string; right?: string; disabled?: boolean; onClick?(): void }) {
  return (
    <button class={`m-mi${disabled ? " dis" : ""}`} disabled={disabled} onClick={onClick}>
      <span>{icon}</span>
      <span class="ell">
        {label}
        {sub && <small class="ell">{sub}</small>}
      </span>
      {right && <span class="w">{right}</span>}
    </button>
  );
}
