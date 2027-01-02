// V0.lead-row: how a workspace's lead thread shows itself, the same on the desktop and the phone.

import { useGoals } from "../../app/app-goals.tsx";
import { useFront } from "../../app/front.ts";
import type { Thread } from "../../state/types/thread.ts";

/** V0.lead-row: the lead's mark (one above two; the shape alone tells it from a project's icon, also in grayscale). */
export function LeadMark({ size }: { size: number }) {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round" aria-hidden="true">
      <rect x="5.2" y="1.7" width="5.6" height="4.6" rx="1.2" fill="currentColor" />
      <rect x="1.2" y="10.2" width="4.6" height="4" rx="1" />
      <rect x="10.2" y="10.2" width="4.6" height="4" rx="1" />
      <path d="M8 6.3v2.1M3.5 10.2V8.4h9v1.8" />
    </svg>
  );
}

/** In the thread's own header: this thread leads its open workspace. Its name is on hover and for a screen reader; the title
 *  beside it is often the same words. */
export function LeadChip({ t }: { t: Thread }) {
  const { phone } = useFront();
  const g = useGoals().of.get(t.id);
  if (!g || g.finishedAt || g.lead !== t.id) return null;
  const what = `Leads the workspace ${g.title || "Untitled"}`;
  return (
    <span class={`${phone ? "m-chip" : "chip"} ldchip`} title={phone ? undefined : what} role="img" aria-label={what}>
      <LeadMark size={14} />
      Lead
    </span>
  );
}
